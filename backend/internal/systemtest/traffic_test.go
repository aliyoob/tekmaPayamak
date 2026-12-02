package systemtest

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"tekmapayamak/internal/platform/smsparts"
)

// sent is one accepted send: request id and message ids by recipient.
type sent struct {
	requestID string
	byPhone   map[string]string
}

func parseSent(t *testing.T, body map[string]any) sent {
	t.Helper()
	out := sent{byPhone: map[string]string{}}
	out.requestID, _ = body["requestId"].(string)
	for _, m := range list(body, "messages") {
		phone, _ := m["recipient"].(string)
		id, _ := m["id"].(string)
		out.byPhone[phone] = id
	}
	if out.requestID == "" || len(out.byPhone) == 0 {
		t.Fatalf("send result without request or messages: %v", body)
	}
	return out
}

// customerTraffic is the customer's side, through the Public API.
func (s *system) customerTraffic(op *operator) {
	t := s.t
	t.Helper()
	live := publicClient{s: s, key: op.liveKey}
	sandbox := publicClient{s: s, key: op.sandboxKey}

	// 1. Broadcast on the PishgamRayan line with an Idempotency-Key:
	// intake rejects a duplicate, an invalid number and our blacklist.
	r1Body := map[string]any{"sender": linePishgam, "body": "سلام از تکما", "clientRef": "order-1001",
		"recipients": []string{"09121000001", "+98 912 100 0002", "0912-100-0003", "989121000001", "12345", "09127777777"}}
	resp := live.do(http.MethodPost, "/sms", r1Body, "Idempotency-Key", "order-1001")
	out := live.must(resp, http.StatusAccepted)
	r1 := parseSent(t, out)
	if num(out, "accepted") != 3 || num(out, "totalParts") != 3 || num(out, "totalPrice") != 3*perPart || out["status"] != "queued" || out["sandbox"] != false {
		t.Fatalf("pishgam send = %v", out)
	}
	wantRejected := map[float64]string{3: "duplicate", 4: "invalid_number", 5: "blacklisted"}
	if rej := list(out, "rejected"); len(rej) != len(wantRejected) || !all(rej, func(r map[string]any) bool { return wantRejected[num(r, "index")] == r["reason"] }) {
		t.Fatalf("pishgam send rejected = %v", out["rejected"])
	}
	if resp.header.Get("RateLimit-Limit") == "" {
		t.Fatal("Public API answered without RateLimit headers")
	}
	replay := live.do(http.MethodPost, "/sms", r1Body, "Idempotency-Key", "order-1001")
	if replay.status != http.StatusAccepted || replay.header.Get("Idempotency-Replayed") != "true" || replay.json()["requestId"] != r1.requestID {
		t.Fatalf("idempotent replay = %s (%v)", replay, replay.header)
	}
	changed := map[string]any{"sender": linePishgam, "body": "متن دیگر", "recipients": []string{"09121000001"}}
	if r := live.do(http.MethodPost, "/sms", changed, "Idempotency-Key", "order-1001"); r.status != http.StatusUnprocessableEntity || r.code() != "idempotency_key_reused" {
		t.Fatalf("reused Idempotency-Key = %s", r)
	}

	// 2. A two-part Persian text on the SMPP line.
	long := "مشتری گرامی، سفارش شماره ۱۲۳۴۵ شما ثبت شد و تا پایان هفته به نشانی ثبت‌شده ارسال می‌شود. با سپاس از خرید شما"
	if n := smsparts.Count(long).Parts; n != 2 {
		t.Fatalf("scenario text has %d parts, want 2", n)
	}
	out = live.must(live.do(http.MethodPost, "/sms", map[string]any{"sender": lineSMPP, "body": long,
		"recipients": []string{"09122000001", "09122000002", "09122000003"}}), http.StatusAccepted)
	r2 := parseSent(t, out)
	if num(out, "accepted") != 3 || num(out, "totalParts") != 6 || num(out, "totalPrice") != 6*perPart {
		t.Fatalf("smpp send = %v", out)
	}

	// 3. P2P on the PishgamRayan line; pishgamsim filters one text.
	out = live.must(live.do(http.MethodPost, "/sms/p2p", map[string]any{"sender": linePishgam, "messages": []map[string]any{
		{"recipient": "09123000001", "body": "سفارش ۱۲۳ شما ارسال شد"},
		{"recipient": "09123000002", "body": "کد تخفیف شما: TK-98"},
		{"recipient": "09123000003", "body": "این متن فیلترشده است"},
	}}), http.StatusAccepted)
	r3 := parseSent(t, out)
	if num(out, "accepted") != 3 || num(out, "totalPrice") != 3*perPart {
		t.Fatalf("p2p send = %v", out)
	}

	// 4. OTP with the approved template from the default OTP line.
	out = live.must(live.do(http.MethodPost, "/otp", map[string]any{"templateId": op.otpTemplateID, "recipient": "09124000001",
		"params": []string{"482913"}}), http.StatusAccepted)
	r4 := parseSent(t, out)
	if num(out, "accepted") != 1 || num(out, "totalPrice") != perPart {
		t.Fatalf("otp send = %v", out)
	}

	// 5. Sandbox key: simulated in-process, never reaches the SMSC, free.
	out = sandbox.must(sandbox.do(http.MethodPost, "/sms", map[string]any{"sender": lineSMPP, "body": "پیام آزمایشی",
		"recipients": []string{"09126000001"}}), http.StatusAccepted)
	sb := parseSent(t, out)
	if out["sandbox"] != true || num(out, "totalPrice") != 0 || !all(list(out, "messages"), func(m map[string]any) bool { return num(m, "price") == 0 }) {
		t.Fatalf("sandbox send = %v (sandbox prices are 0)", out)
	}

	// 6. Inbound: an MO on the PishgamRayan line (polled) and a «لغو11»
	// on the SMPP line (pushed over the bind).
	s.pishgam.AddInbound(linePishgam, "09121112233", "سلام، سفارشم کی می‌رسد؟", time.Now())
	s.smsc.InjectMO(smscSystem, "09125556677", lineSMPP, "لغو11")

	// Every message reaches its final status.
	want := map[string]string{ // message id → final status
		r1.byPhone[pDelivered]: "DELIVERED", r1.byPhone[pBlacklisted]: "REJECTED_BLACKLIST", r1.byPhone[pUndelivered]: "UNDELIVERED",
		r2.byPhone[sDelivered]: "DELIVERED", r2.byPhone[sInvalid]: "REJECTED_INVALID", r2.byPhone[sUndelivered]: "UNDELIVERED",
		r3.byPhone[p2pOne]: "DELIVERED", r3.byPhone[p2pTwo]: "DELIVERED", r3.byPhone[p2pFiltered]: "REJECTED_INVALID",
		r4.byPhone[otpRecipient]: "DELIVERED", sb.byPhone[sandboxRecipient]: "DELIVERED",
	}
	if len(want) != 11 {
		t.Fatalf("message ids missing from the send results: %v", want)
	}
	s.waitFor("every message's final status", 90*time.Second, func() (bool, string) {
		r := op.root.do(http.MethodGet, "/messages?tenantId="+op.tenantID+"&limit=100", nil)
		got := map[string]string{}
		for _, m := range list(r.json(), "items") {
			id, _ := m["id"].(string)
			got[id], _ = m["status"].(string)
		}
		var wrong []string
		for id, st := range want {
			if got[id] != st {
				wrong = append(wrong, fmt.Sprintf("%s=%s (want %s)", id, got[id], st))
			}
		}
		slices.Sort(wrong)
		return len(wrong) == 0, strings.Join(wrong, ", ")
	})

	// Inbound reached the customer (Public API) and the opt-out was
	// recorded for the tenant.
	s.waitFor("both inbound messages", 60*time.Second, func() (bool, string) {
		r := live.do(http.MethodGet, "/inbound", nil)
		b := r.json()
		ok := hasItem(b, "items", func(it map[string]any) bool {
			return it["line"] == linePishgam && it["from"] == moSender && it["text"] == "سلام، سفارشم کی می‌رسد؟"
		}) && hasItem(b, "items", func(it map[string]any) bool {
			return it["line"] == lineSMPP && it["from"] == optOutPhone && it["text"] == "لغو11"
		})
		return ok, r.String()
	})
	optouts := op.root.must(op.root.do(http.MethodGet, "/optouts?tenantId="+op.tenantID, nil), http.StatusOK)
	if !hasItem(optouts, "items", func(it map[string]any) bool { return it["msisdn"] == optOutPhone && it["source"] == "keyword" }) {
		t.Fatalf("opt-outs = %v", optouts)
	}

	// 7. Advertising after the opt-out: the opted-out number is rejected
	// at intake; the scheduled rest is canceled and its hold released.
	sendAt := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	out = live.must(live.do(http.MethodPost, "/sms", map[string]any{"sender": lineAdvertSMP, "body": "جشنواره تخفیف پاییزه",
		"recipients": []string{"09125556677", "09125000001"}, "sendAt": sendAt}), http.StatusAccepted)
	r5 := parseSent(t, out)
	if num(out, "accepted") != 1 || num(out, "totalPrice") != perPart || (out["status"] != "scheduled" && out["status"] != "deferred") ||
		!hasItem(out, "rejected", func(it map[string]any) bool { return num(it, "index") == 0 && it["reason"] == "opted_out" }) {
		t.Fatalf("advertising send after opt-out = %v", out)
	}
	bal := live.must(live.do(http.MethodGet, "/balance", nil), http.StatusOK)
	if num(bal, "held") != perPart {
		t.Fatalf("balance with the scheduled send held = %v", bal)
	}
	cancel := live.must(live.do(http.MethodDelete, "/message-requests/"+r5.requestID, nil), http.StatusOK)
	if num(cancel, "canceled") != 1 {
		t.Fatalf("cancel = %v", cancel)
	}
	if m := live.must(live.do(http.MethodGet, "/messages/"+r5.byPhone[advertOK], nil), http.StatusOK); m["status"] != "CANCELED" {
		t.Fatalf("canceled message = %v", m)
	}

	// 8. A lost answer: PishgamRayan's gateway times out after taking the
	// Send. The message is AMBIGUOUS and its price stays held until the
	// operator decides (through the admin session, CSRF included).
	s.pishgam.FailNextHTTP("Send", http.StatusGatewayTimeout, "<html><body>504 Gateway Time-out</body></html>")
	out = live.must(live.do(http.MethodPost, "/sms", map[string]any{"sender": linePishgam, "body": "یادآوری: نوبت شما فردا ساعت ۱۰ است",
		"recipients": []string{"09121000009"}}), http.StatusAccepted)
	r6 := parseSent(t, out)
	ambID := r6.byPhone[lostAnswer]
	s.waitFor("the AMBIGUOUS message in the operator's queue", 30*time.Second, func() (bool, string) {
		r := op.root.do(http.MethodGet, "/ambiguous-messages", nil)
		return hasItem(r.json(), "items", func(it map[string]any) bool { return it["id"] == ambID && it["chargeState"] == "held" }), r.String()
	})
	if bal := live.must(live.do(http.MethodGet, "/balance", nil), http.StatusOK); num(bal, "held") != perPart {
		t.Fatalf("balance with an AMBIGUOUS message = %v", bal)
	}
	res := op.root.must(op.root.do(http.MethodPost, "/messages/"+ambID+"/resolve", map[string]any{"decision": "failed",
		"note": "در گزارش ارسال پیشگام نیست"}), http.StatusOK)
	if res["status"] != "FAILED" || res["chargeState"] != "released" {
		t.Fatalf("resolved message = %v", res)
	}
	if r := op.root.do(http.MethodPost, "/messages/"+ambID+"/resolve", map[string]any{"decision": "failed"}); r.status != http.StatusConflict || r.code() != "not_ambiguous" {
		t.Fatalf("second resolution = %s", r)
	}
	want[ambID] = "FAILED"

	// 9. The operator rebinds the SMPP account; the gateway drops and
	// re-opens the bind and traffic flows over the new one.
	bindsBefore := s.smsc.Stats().Binds
	op.root.must(op.root.do(http.MethodPost, "/provider-accounts/"+op.smppAcc+"/smpp/rebind", nil), http.StatusAccepted)
	s.waitFor("the SMPP rebind", 30*time.Second, func() (bool, string) {
		st := s.smsc.Stats()
		return st.Binds > bindsBefore && len(s.smsc.Binds(smscSystem)) > 0, fmt.Sprintf("%+v", st)
	})
	// Mounted (smpp, messaging) admin routes are audited like core's.
	var rebindAudits int
	if err := s.api.DB.QueryRow(context.Background(), `SELECT count(*) FROM audit_logs WHERE action = 'smpp.rebind_request'
		AND entity_id = $1 AND actor_type = 'admin' AND actor_id = $2`, op.smppAcc, op.root.id).Scan(&rebindAudits); err != nil {
		t.Fatal(err)
	}
	if rebindAudits != 1 {
		t.Fatalf("rebind audit rows = %d, want 1", rebindAudits)
	}
	out = live.must(live.do(http.MethodPost, "/sms", map[string]any{"sender": lineSMPP, "body": long,
		"recipients": []string{"09122000004"}}), http.StatusAccepted)
	r7 := parseSent(t, out)
	want[r7.byPhone[afterRebind]] = "DELIVERED"
	s.waitFor("delivery over the new bind", 30*time.Second, func() (bool, string) {
		m := live.do(http.MethodGet, "/messages/"+r7.byPhone[afterRebind], nil)
		return m.json()["status"] == "DELIVERED", m.String()
	})

	s.checkMoney(op, map[string]holdWant{
		r1.requestID: {amount: 3 * perPart, captured: 2 * perPart, released: perPart},
		r2.requestID: {amount: 6 * perPart, captured: 4 * perPart, released: 2 * perPart},
		r3.requestID: {amount: 3 * perPart, captured: 2 * perPart, released: perPart},
		r4.requestID: {amount: perPart, captured: perPart},
		r5.requestID: {amount: perPart, released: perPart},
		r6.requestID: {amount: perPart, released: perPart},
		r7.requestID: {amount: 2 * perPart, captured: 2 * perPart},
	})
	s.checkTimelines(op, r1, r2, r3, r4, r6, r7)
	s.checkAdminViews(op, r1, r2)
	s.checkPublicViews(op, live, r1, r2, sb)
	s.checkProviders(op)
	s.checkWebhooks(op, want, r5.byPhone[advertOK], sb.byPhone[sandboxRecipient])
}

// operatorControls checks that operator decisions in cmd/api reach
// intake and the gateway: a suspended tenant cannot send, and a disabled
// SMPP account is no route any more and loses its bind.
func (s *system) operatorControls(op *operator) {
	t := s.t
	t.Helper()
	live := publicClient{s: s, key: op.liveKey}
	before := live.must(live.do(http.MethodGet, "/balance", nil), http.StatusOK)
	sms := map[string]any{"sender": lineSMPP, "body": "اطلاعیه", "recipients": []string{"09122000009"}}

	op.root.must(op.root.do(http.MethodPost, "/tenants/"+op.tenantID+"/status", map[string]any{"status": "suspended", "reason": "بدهی معوق"}), http.StatusOK)
	if r := live.do(http.MethodPost, "/sms", sms); r.status != http.StatusForbidden || r.code() != "tenant_inactive" {
		t.Fatalf("send while suspended = %s", r)
	}
	op.root.must(op.root.do(http.MethodPost, "/tenants/"+op.tenantID+"/status", map[string]any{"status": "active", "reason": "تسویه شد"}), http.StatusOK)

	acc := op.root.must(op.root.do(http.MethodPatch, "/provider-accounts/"+op.smppAcc, map[string]any{"status": "disabled"}), http.StatusOK)
	if acc["status"] != "disabled" {
		t.Fatalf("disabled account = %v", acc)
	}
	if r := live.do(http.MethodPost, "/sms", sms); r.status != http.StatusUnprocessableEntity || r.code() != "no_route" {
		t.Fatalf("send through a disabled account = %s", r)
	}
	if after := live.must(live.do(http.MethodGet, "/balance", nil), http.StatusOK); num(after, "available") != num(before, "available") || num(after, "held") != 0 {
		t.Fatalf("refused sends moved money: %v → %v", before, after)
	}
	s.waitFor("the gateway to unbind the disabled account", 45*time.Second, func() (bool, string) {
		return len(s.smsc.Binds(smscSystem)) == 0, fmt.Sprintf("smscsim binds %v", s.smsc.Binds(smscSystem))
	})
	s.waitFor("the bind status to leave bound", 30*time.Second, func() (bool, string) {
		r := op.root.do(http.MethodGet, "/smpp/binds?accountId="+op.smppAcc, nil)
		return !hasItem(r.json(), "items", func(it map[string]any) bool { return it["state"] == "bound" && it["stale"] == false }), r.String()
	})
}
