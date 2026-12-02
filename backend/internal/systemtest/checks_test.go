package systemtest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"tekmapayamak/internal/webhooks"
)

// holdWant is the expected end state of one request's hold.
type holdWant struct{ amount, captured, released float64 }

// checkMoney checks the wallet, every hold and the ledger: captured
// messages are charged, rejections and cancellations released, nothing
// left held, every ledger transaction balanced, and the captured gross
// split into net revenue, VAT and levy.
func (s *system) checkMoney(op *operator, holds map[string]holdWant) {
	t := s.t
	t.Helper()
	var captured, capturedParts float64
	for _, h := range holds {
		captured += h.captured
	}
	capturedParts = captured / perPart
	wantAvailable := topUpRial - captured

	// Holds close once their captures and releases reach the amount; the
	// last releases may still be in flight right after the final statuses.
	s.waitFor("every hold closed", 30*time.Second, func() (bool, string) {
		r := op.root.do(http.MethodGet, "/tenants/"+op.tenantID+"/holds?limit=50", nil)
		got := map[string]map[string]any{}
		for _, h := range list(r.json(), "items") {
			ref, _ := h["ref"].(string)
			got[strings.TrimPrefix(ref, "message_request:")] = h
		}
		var wrong []string
		for req, w := range holds {
			h := got[req]
			if h == nil || num(h, "amount") != w.amount || num(h, "captured") != w.captured || num(h, "released") != w.released ||
				num(h, "remaining") != 0 || h["status"] != "closed" {
				wrong = append(wrong, fmt.Sprintf("%s: got %v, want %+v", req, h, w))
			}
		}
		if len(got) != len(holds) {
			wrong = append(wrong, fmt.Sprintf("%d holds, want %d (sandbox sends hold nothing)", len(got), len(holds)))
		}
		return len(wrong) == 0, strings.Join(wrong, "; ")
	})

	live := publicClient{s: s, key: op.liveKey}
	pub := live.must(live.do(http.MethodGet, "/balance", nil), http.StatusOK)
	adm := op.finance.must(op.finance.do(http.MethodGet, "/tenants/"+op.tenantID+"/wallet", nil), http.StatusOK)
	for name, w := range map[string]map[string]any{"public balance": pub, "admin wallet": adm} {
		if num(w, "available") != wantAvailable || num(w, "held") != 0 || w["currency"] != "IRR" {
			t.Fatalf("%s = %v, want available %v and nothing held", name, w, wantAvailable)
		}
	}

	// The wallet entries the Admin API lists add up to the balance.
	entries := op.finance.must(op.finance.do(http.MethodGet, "/tenants/"+op.tenantID+"/ledger-entries?limit=200", nil), http.StatusOK)
	sums := map[string]float64{}
	kinds := map[string]bool{}
	for _, e := range list(entries, "items") {
		acc, _ := e["account"].(string)
		sums[acc] += num(e, "amount")
		kind, _ := e["kind"].(string)
		kinds[kind] = true
	}
	if entries["nextCursor"] != nil || sums["available"] != wantAvailable || sums["held"] != 0 {
		t.Fatalf("ledger entries sum to %v (more pages: %v), want available %v held 0", sums, entries["nextCursor"] != nil, wantAvailable)
	}
	for _, k := range []string{"topup", "hold", "capture", "release"} {
		if !kinds[k] {
			t.Fatalf("no %s entry in the ledger: %v", k, kinds)
		}
	}

	// Double entry, straight from the books.
	ctx := context.Background()
	var unbalanced int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM (SELECT transaction_id FROM ledger_entries
		GROUP BY transaction_id HAVING sum(amount) <> 0) x`).Scan(&unbalanced); err != nil {
		t.Fatal(err)
	}
	if unbalanced != 0 {
		t.Fatalf("%d ledger transactions do not balance", unbalanced)
	}
	rows, err := s.db.Query(ctx, `SELECT account, sum(amount)::bigint FROM ledger_entries WHERE tenant_id = $1 GROUP BY account`, op.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	books := map[string]int64{}
	for rows.Next() {
		var acc string
		var sum int64
		if err := rows.Scan(&acc, &sum); err != nil {
			t.Fatal(err)
		}
		books[acc] = sum
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	abs := func(v int64) float64 { return float64(max(v, -v)) }
	if abs(books["revenue"]) != capturedParts*unitNet || abs(books["vat_payable"]) != capturedParts*unitNet*vatBP/10000 ||
		abs(books["levy_payable"]) != capturedParts*levy || float64(books["wallet_available"]) != wantAvailable || books["wallet_held"] != 0 {
		t.Fatalf("books = %v for %v captured parts", books, capturedParts)
	}
}

// checkTimelines checks message timelines and per-message accounting in
// the Admin API (GET /messages/{id}).
func (s *system) checkTimelines(op *operator, r1, r2, r3, r4, r6, r7 sent) {
	t := s.t
	t.Helper()
	type want struct {
		id, account, final, finalSource, charge string
		gross, parts                            float64
		intermediate                            string // a status the timeline must pass before the final one
	}
	for _, w := range []want{
		{r1.byPhone[pDelivered], op.pishgamAcc, "DELIVERED", "dlr.poll", "captured", perPart, 1, "SENT_TO_OPERATOR"},
		{r1.byPhone[pBlacklisted], op.pishgamAcc, "REJECTED_BLACKLIST", "dlr.poll", "released", perPart, 1, "SUBMITTED"},
		{r1.byPhone[pUndelivered], op.pishgamAcc, "UNDELIVERED", "dlr.poll", "captured", perPart, 1, "SENT_TO_OPERATOR"},
		{r2.byPhone[sDelivered], op.smppAcc, "DELIVERED", "dlr.push", "captured", 2 * perPart, 2, "SUBMITTED"},
		{r2.byPhone[sInvalid], op.smppAcc, "REJECTED_INVALID", "submit", "released", 2 * perPart, 2, "SUBMITTING"},
		{r2.byPhone[sUndelivered], op.smppAcc, "UNDELIVERED", "dlr.push", "captured", 2 * perPart, 2, "SUBMITTED"},
		{r3.byPhone[p2pOne], op.pishgamAcc, "DELIVERED", "dlr.poll", "captured", perPart, 1, "SUBMITTED"},
		{r3.byPhone[p2pFiltered], op.pishgamAcc, "REJECTED_INVALID", "submit", "released", perPart, 1, "SUBMITTING"},
		{r4.byPhone[otpRecipient], op.pishgamAcc, "DELIVERED", "dlr.poll", "captured", perPart, 1, "SUBMITTED"},
		{r6.byPhone[lostAnswer], op.pishgamAcc, "FAILED", "operator", "released", perPart, 1, "AMBIGUOUS"},
		{r7.byPhone[afterRebind], op.smppAcc, "DELIVERED", "dlr.push", "captured", 2 * perPart, 2, "SUBMITTED"},
	} {
		d := op.root.must(op.root.do(http.MethodGet, "/messages/"+w.id, nil), http.StatusOK)
		m, _ := d["message"].(map[string]any)
		events := list(d, "events")
		if m == nil || len(events) == 0 {
			t.Fatalf("message %s detail = %v", w.id, d)
		}
		if m["status"] != w.final || m["accountId"] != w.account || m["chargeState"] != w.charge ||
			num(m, "priceGross") != w.gross || num(m, "parts") != w.parts || m["finalAt"] == nil {
			t.Fatalf("message %s = %v, want %+v", w.id, m, w)
		}
		if events[0]["fromStatus"] != nil {
			t.Fatalf("message %s: first event %v has a fromStatus", w.id, events[0])
		}
		var path []string
		for _, ev := range events {
			st, _ := ev["toStatus"].(string)
			path = append(path, st)
		}
		last := events[len(events)-1]
		mid := slices.Index(path, w.intermediate)
		if last["toStatus"] != w.final || last["source"] != w.finalSource || mid < 0 || mid >= len(path)-1 {
			t.Fatalf("message %s timeline %v (last %v), want … %s … %s by %s", w.id, path, last, w.intermediate, w.final, w.finalSource)
		}
	}

	// OTP: sent from the default OTP line, its text is never returned.
	d := op.root.must(op.root.do(http.MethodGet, "/messages/"+r4.byPhone[otpRecipient], nil), http.StatusOK)
	if m := d["message"].(map[string]any); m["sender"] != lineOTP || m["trafficClass"] != "otp" || d["body"] != nil {
		t.Fatalf("OTP detail = %v", d)
	}
	// The operator's decision names the operator.
	d = op.root.must(op.root.do(http.MethodGet, "/messages/"+r6.byPhone[lostAnswer], nil), http.StatusOK)
	if evs := list(d, "events"); !strings.Contains(fmt.Sprint(evs[len(evs)-1]["detail"]), op.root.id) {
		t.Fatalf("resolution event without the operator: %v", evs[len(evs)-1])
	}
	// A provider-refused SMPP recipient carries the provider's error.
	d = op.root.must(op.root.do(http.MethodGet, "/messages/"+r2.byPhone[sInvalid], nil), http.StatusOK)
	if m := d["message"].(map[string]any); m["errorCode"] == nil {
		t.Fatalf("REJECTED_INVALID without an error code: %v", d)
	}
}

// checkAdminViews checks the messaging and SMPP admin endpoints.
func (s *system) checkAdminViews(op *operator, r1, r2 sent) {
	t := s.t
	t.Helper()
	req := op.root.must(op.root.do(http.MethodGet, "/message-requests/"+r1.requestID, nil), http.StatusOK)
	counts, _ := req["statusCounts"].(map[string]any)
	if num(req, "holdAmount") != 3*perPart || num(req, "recipients") != 3 || num(req, "rejected") != 3 || req["kind"] != "sms" || req["source"] != "api" ||
		req["clientRef"] != "order-1001" || num(counts, "DELIVERED") != 1 || num(counts, "REJECTED_BLACKLIST") != 1 || num(counts, "UNDELIVERED") != 1 {
		t.Fatalf("admin request view = %v (recipients = messages created)", req)
	}
	// Times are UTC whatever the server's zone.
	detail := op.root.must(op.root.do(http.MethodGet, "/messages/"+r1.byPhone[pDelivered], nil), http.StatusOK)
	optouts := op.root.must(op.root.do(http.MethodGet, "/optouts?tenantId="+op.tenantID, nil), http.StatusOK)
	s.requireUTC("admin message request", req, "createdAt")
	s.requireUTC("admin message", detail["message"].(map[string]any), "createdAt", "statusAt", "submittedAt", "finalAt")
	for _, ev := range list(detail, "events") {
		s.requireUTC("admin message event", ev, "at")
	}
	for _, it := range list(optouts, "items") {
		s.requireUTC("admin opt-out", it, "createdAt")
	}
	// The SMPP account carries R2's three messages, the canceled
	// advertising one (routed at intake) and the one sent after the
	// rebind; the sandbox send has no account.
	byAcc := op.root.must(op.root.do(http.MethodGet, "/messages?accountId="+op.smppAcc+"&limit=50", nil), http.StatusOK)
	if items := list(byAcc, "items"); len(items) != 5 ||
		len(slices.DeleteFunc(items, func(m map[string]any) bool { return m["requestId"] != r2.requestID })) != 3 {
		t.Fatalf("messages of the SMPP account = %v", byAcc)
	}
	inb := op.root.must(op.root.do(http.MethodGet, "/inbound-messages?tenantId="+op.tenantID, nil), http.StatusOK)
	if items := list(inb, "items"); len(items) != 2 ||
		!hasItem(inb, "items", func(it map[string]any) bool {
			return it["accountId"] == op.smppAcc && it["keyword"] == "optout" && it["from"] == optOutPhone
		}) || !hasItem(inb, "items", func(it map[string]any) bool {
		return it["accountId"] == op.pishgamAcc && it["keyword"] == nil && it["from"] == moSender
	}) {
		t.Fatalf("admin inbound = %v", inb)
	}
	for _, it := range list(inb, "items") {
		s.requireUTC("admin inbound", it, "receivedAt", "createdAt")
	}
	if amb := op.root.must(op.root.do(http.MethodGet, "/ambiguous-messages", nil), http.StatusOK); len(list(amb, "items")) != 0 {
		t.Fatalf("ambiguous messages = %v", amb)
	}
	circuits := op.root.must(op.root.do(http.MethodGet, "/routing/circuits", nil), http.StatusOK)
	if hasItem(circuits, "items", func(it map[string]any) bool { return it["state"] == "open" }) {
		t.Fatalf("a breaker opened during normal traffic: %v", circuits)
	}
	bl := op.root.must(op.root.do(http.MethodGet, "/blacklist?msisdn="+url.QueryEscape(ourBlacklist), nil), http.StatusOK)
	if !hasItem(bl, "items", func(it map[string]any) bool { return it["msisdn"] == ourBlacklist }) {
		t.Fatalf("blacklist = %v", bl)
	}
	binds := op.root.must(op.root.do(http.MethodGet, "/smpp/binds?accountId="+op.smppAcc, nil), http.StatusOK)
	if !hasItem(binds, "items", func(it map[string]any) bool {
		c, _ := it["counters"].(map[string]any)
		return it["state"] == "bound" && c != nil
	}) {
		t.Fatalf("SMPP binds = %v", binds)
	}
	// The audit trail recorded the operator's work.
	audit := op.root.must(op.root.do(http.MethodGet, "/audit-logs?limit=200", nil), http.StatusOK)
	if len(list(audit, "items")) < 10 {
		t.Fatalf("audit log has %d entries", len(list(audit, "items")))
	}
}

// checkPublicViews checks what the customer reads back.
func (s *system) checkPublicViews(op *operator, live publicClient, r1, r2, sb sent) {
	t := s.t
	t.Helper()
	m := live.must(live.do(http.MethodGet, "/messages/"+r1.byPhone[pDelivered], nil), http.StatusOK)
	if m["status"] != "DELIVERED" || m["sender"] != linePishgam || num(m, "price") != perPart || m["submittedAt"] == nil ||
		m["finalAt"] == nil || m["errorCode"] != nil || m["encoding"] != "ucs2" {
		t.Fatalf("public message = %v", m)
	}
	s.requireUTC("public message", m, "createdAt", "statusAt", "submittedAt", "finalAt")
	sandbox := publicClient{s: s, key: op.sandboxKey}
	if m := sandbox.must(sandbox.do(http.MethodGet, "/messages/"+sb.byPhone[sandboxRecipient], nil), http.StatusOK); m["sandbox"] != true ||
		m["status"] != "DELIVERED" || num(m, "price") != 0 {
		t.Fatalf("public sandbox message = %v", m)
	}
	req1 := live.must(live.do(http.MethodGet, "/message-requests/"+r1.requestID, nil), http.StatusOK)
	if num(req1, "recipients") != 3 || num(req1, "rejected") != 3 || num(req1, "totalPrice") != 3*perPart || req1["clientRef"] != "order-1001" {
		t.Fatalf("public request with rejections = %v (recipients = messages created)", req1)
	}
	s.requireUTC("public request", req1, "createdAt")
	for _, it := range list(live.must(live.do(http.MethodGet, "/inbound", nil), http.StatusOK), "items") {
		s.requireUTC("public inbound", it, "receivedAt")
	}
	m = live.must(live.do(http.MethodGet, "/messages/"+r2.byPhone[sInvalid], nil), http.StatusOK)
	if m["status"] != "REJECTED_INVALID" || m["errorCode"] == nil {
		t.Fatalf("public rejected message = %v", m)
	}
	req := live.must(live.do(http.MethodGet, "/message-requests/"+r2.requestID, nil), http.StatusOK)
	if counts, _ := req["statusCounts"].(map[string]any); num(req, "recipients") != 3 || num(counts, "DELIVERED") != 1 ||
		num(counts, "UNDELIVERED") != 1 || num(counts, "REJECTED_INVALID") != 1 {
		t.Fatalf("public request = %v", req)
	}
	// Cursor pagination: two pages hold exactly what one big page holds.
	full := live.must(live.do(http.MethodGet, "/messages?status=DELIVERED&limit=50", nil), http.StatusOK)
	page := live.must(live.do(http.MethodGet, "/messages?status=DELIVERED&limit=2", nil), http.StatusOK)
	cursor, _ := page["nextCursor"].(string)
	if len(list(page, "items")) != 2 || cursor == "" || full["nextCursor"] != nil {
		t.Fatalf("first page of delivered messages = %v", page)
	}
	next := live.must(live.do(http.MethodGet, "/messages?status=DELIVERED&limit=50&cursor="+url.QueryEscape(cursor), nil), http.StatusOK)
	var paged, whole []string
	for _, it := range append(list(page, "items"), list(next, "items")...) {
		paged = append(paged, it["id"].(string))
	}
	for _, it := range list(full, "items") {
		whole = append(whole, it["id"].(string))
	}
	if !slices.Equal(paged, whole) || len(whole) < 5 {
		t.Fatalf("paged delivered messages %v, one page %v", paged, whole)
	}
	lines := live.must(live.do(http.MethodGet, "/lines", nil), http.StatusOK)
	for _, n := range []string{linePishgam, lineOTP, lineSMPP, lineAdvertSMP} {
		if !hasItem(lines, "items", func(it map[string]any) bool { return it["number"] == n }) {
			t.Fatalf("line %s missing from /v1/lines: %v", n, lines)
		}
	}
	tpls := live.must(live.do(http.MethodGet, "/templates", nil), http.StatusOK)
	if !hasItem(tpls, "items", func(it map[string]any) bool { return it["id"] == op.otpTemplateID && it["status"] == "approved" }) {
		t.Fatalf("templates = %v", tpls)
	}
	if r := (publicClient{s: s, key: "sk_live_not-a-key"}).do(http.MethodGet, "/balance", nil); r.status != http.StatusUnauthorized {
		t.Fatalf("unknown API key = %s", r)
	}
}

// checkProviders checks what reached the simulators.
func (s *system) checkProviders(op *operator) {
	t := s.t
	t.Helper()
	// PishgamRayan: three Send calls (broadcast, p2p, the lost answer; no
	// automatic retry of an AMBIGUOUS send), the OTP by otpId, DLR and
	// inbound polling.
	if n := len(s.pishgam.RequestsTo("Send")); n != 3 {
		t.Fatalf("pishgamsim Send calls = %d, want 3", n)
	}
	otp := s.pishgam.RequestsTo("SendOtp")
	if len(otp) != 1 {
		t.Fatalf("pishgamsim SendOtp calls = %d", len(otp))
	}
	var body struct {
		OtpID            int64    `json:"otpId"`
		Parameters       []string `json:"parameters"`
		SenderNumber     string   `json:"senderNumber"`
		RecipientNumbers []string `json:"recipientNumbers"`
	}
	if err := json.Unmarshal(otp[0].Body, &body); err != nil || body.OtpID != 1026 || !slices.Equal(body.Parameters, []string{"482913"}) ||
		body.SenderNumber != lineOTP || len(body.RecipientNumbers) != 1 {
		t.Fatalf("SendOtp body = %s (%v)", otp[0].Body, err)
	}
	if len(s.pishgam.RequestsTo("GetMultipleSmsDeliveries")) == 0 || len(s.pishgam.RequestsTo("GetMessage")) == 0 {
		t.Fatal("pishgamsim was never polled for DLRs or inbound")
	}
	// The provider charged 1200 rial per accepted part: 2 (broadcast, the
	// blacklisted number is free) + 2 (p2p, the filtered text is free) + 1 (OTP).
	if spent := op.pishgamCreditAtStart - float64(s.pishgam.Credit()); spent != 5*1200 {
		t.Fatalf("pishgamsim credit spent = %v, want %v", spent, 5*1200)
	}

	// SMSC: both segments of each accepted recipient, UCS-2 with an 8-bit
	// concatenation UDH, from the SMPP line; nothing from the sandbox.
	segs := map[string][]int{}
	for _, sub := range s.smsc.Submits() {
		if sub.Dest == sandboxRecipient {
			t.Fatalf("the sandbox send reached the SMSC: %+v", sub)
		}
		seq, total := sub.Segment()
		if sub.SystemID != smscSystem || sub.Source != lineSMPP || sub.DataCoding != 8 || total != 2 {
			t.Fatalf("submit_sm = %+v", sub)
		}
		segs[sub.Dest] = append(segs[sub.Dest], seq)
	}
	for _, d := range []string{sDelivered, sUndelivered, afterRebind} {
		if got := segs[d]; len(got) != 2 || !slices.Contains(got, 1) || !slices.Contains(got, 2) {
			t.Fatalf("segments to %s = %v (all: %v)", d, got, segs)
		}
	}
	if _, ok := segs[sInvalid]; ok {
		t.Fatalf("a refused destination is recorded as accepted: %v", segs)
	}
	st := s.smsc.Stats()
	if st.Refused == 0 || st.ReceiptsAcked < 6 || st.MOAcked != 1 || st.Binds < 2 {
		t.Fatalf("smscsim stats = %+v", st)
	}
}

// checkWebhooks checks the customer's signed webhooks.
func (s *system) checkWebhooks(op *operator, finals map[string]string, canceledID, sandboxID string) {
	t := s.t
	t.Helper()
	finals = maps.Clone(finals)
	finals[canceledID] = "CANCELED"
	s.waitFor("the final status and inbound webhooks", 60*time.Second, func() (bool, string) {
		got := op.hooks.statuses()
		var missing []string
		for id, st := range finals {
			if !slices.Contains(got[id], st) {
				missing = append(missing, fmt.Sprintf("%s:%s (got %v)", id, st, got[id]))
			}
		}
		evs, _ := op.hooks.snapshot()
		inbound := 0
		for _, ev := range evs {
			if ev.Type == webhooks.EventInboundReceived {
				inbound++
			}
		}
		if inbound != 2 {
			missing = append(missing, fmt.Sprintf("%d inbound.received", inbound))
		}
		slices.Sort(missing)
		return len(missing) == 0, strings.Join(missing, ", ")
	})
	evs, bad := op.hooks.snapshot()
	if len(bad) != 0 {
		t.Fatalf("webhook deliveries failed verification: %v", bad)
	}
	for _, ev := range evs {
		if ev.Type != webhooks.EventMessageStatusChanged {
			continue
		}
		st, _ := ev.Data["status"].(string)
		if st == "ACCEPTED" || st == "QUEUED" || st == "SUBMITTING" {
			t.Fatalf("internal status %s sent to the customer: %v", st, ev.Data)
		}
		if ev.Data["requestId"] == nil || ev.Data["recipient"] == nil || ev.Data["previousStatus"] == nil {
			t.Fatalf("status webhook without request, recipient or previous status: %v", ev.Data)
		}
		if sandbox := ev.Data["messageId"] == sandboxID; ev.Data["sandbox"] != sandbox {
			t.Fatalf("status webhook with sandbox = %v: %v", ev.Data["sandbox"], ev.Data)
		}
	}
	failed := op.root.must(op.root.do(http.MethodGet, "/webhook-deliveries?tenantId="+op.tenantID+"&status=failed", nil), http.StatusOK)
	pending := op.root.must(op.root.do(http.MethodGet, "/webhook-deliveries?endpointId="+op.webhookEndpointID+"&status=pending", nil), http.StatusOK)
	ok := op.root.must(op.root.do(http.MethodGet, "/webhook-deliveries?endpointId="+op.webhookEndpointID+"&status=succeeded&limit=200", nil), http.StatusOK)
	if len(list(failed, "items")) != 0 || len(list(ok, "items")) < len(evs) {
		t.Fatalf("webhook deliveries: %d failed, %d pending, %d succeeded for %d received", len(list(failed, "items")),
			len(list(pending, "items")), len(list(ok, "items")), len(evs))
	}

	// Replay: the same event (same webhook-id, payload and signature
	// scheme) arrives again.
	first := list(ok, "items")[0]
	eventID, _ := first["eventId"].(string)
	before := op.hooks.deliveries(eventID)
	rep := op.root.must(op.root.do(http.MethodPost, "/webhook-deliveries/"+first["id"].(string)+"/replay", nil), http.StatusAccepted)
	if rep["eventId"] != eventID || rep["id"] == first["id"] {
		t.Fatalf("replay = %v of %v", rep, first)
	}
	s.waitFor("the replayed webhook", 30*time.Second, func() (bool, string) {
		n := op.hooks.deliveries(eventID)
		return n == before+1, fmt.Sprintf("%d deliveries of %s", n, eventID)
	})
	if _, bad := op.hooks.snapshot(); len(bad) != 0 {
		t.Fatalf("replayed webhook failed verification: %v", bad)
	}
}

// requireUTC fails unless every named field of obj is an RFC 3339 time in
// UTC ("Z"): API times must not depend on the server's time zone.
func (s *system) requireUTC(what string, obj map[string]any, fields ...string) {
	s.t.Helper()
	for _, f := range fields {
		v, _ := obj[f].(string)
		ts, err := time.Parse(time.RFC3339Nano, v)
		if err != nil || !strings.HasSuffix(v, "Z") || ts.IsZero() {
			s.t.Fatalf("%s: %s = %q, want an RFC 3339 time in UTC", what, f, v)
		}
	}
}

// ---- small helpers

// pngDocument is a valid 1×1 PNG (KYC uploads are sniffed).
func pngDocument(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// num reads a JSON number field (NaN-free: missing → -1).
func num(m map[string]any, key string) float64 {
	if v, ok := m[key].(float64); ok {
		return v
	}
	return -1
}

// list reads a JSON array of objects.
func list(m map[string]any, key string) []map[string]any {
	raw, _ := m[key].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, v := range raw {
		if o, ok := v.(map[string]any); ok {
			out = append(out, o)
		}
	}
	return out
}

func hasItem(m map[string]any, key string, pred func(map[string]any) bool) bool {
	return slices.ContainsFunc(list(m, key), pred)
}

func all(items []map[string]any, pred func(map[string]any) bool) bool {
	for _, it := range items {
		if !pred(it) {
			return false
		}
	}
	return true
}
