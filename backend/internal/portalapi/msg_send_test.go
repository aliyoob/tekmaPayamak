package portalapi

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/providers"
)

// TestMsgSending covers quote, send (KYC gates, splitting, idempotency,
// groups with placeholders), the OTP test send, templates, message and
// request reads, cancel, export and inbound, with another account's ids.
func TestMsgSending(t *testing.T) {
	env := newPortalEnv(t)
	f := newMsgFixture(env)
	c := env.signup("09121000101", "علی", "individual")
	other := env.signup("09121000102", "Other", "company")
	tid := c.tenantID()
	svc := f.line("50001", tid, lines.ClassService)
	adv := f.line("30001", tid, lines.ClassAdvertising)
	otherLine := f.line("50002", other.tenantID(), lines.ClassService)

	// Sandbox works before KYC; a real send does not.
	sb := c.must(c.msgSend(map[string]any{"recipients": []string{"09121234567"}, "body": "سلام", "sandbox": true}), http.StatusCreated)
	if sb["sandbox"] != true || sb["accepted"] != float64(1) || sb["totalPrice"] != float64(0) {
		t.Fatalf("sandbox send = %v", sb)
	}
	msgStatus(t, "live before KYC", c.msgSend(map[string]any{"recipients": []string{"09121234567"}, "body": "سلام"}),
		http.StatusConflict, "kyc_required")
	msgStatus(t, "two audiences", c.msgSend(map[string]any{"recipients": []string{"09121234567"}, "p2p": []any{}, "body": "x"}),
		http.StatusUnprocessableEntity, "validation_failed")
	msgStatus(t, "too far ahead", c.msgSend(map[string]any{"recipients": []string{"09121234567"}, "body": "x",
		"sendAt": time.Now().AddDate(0, 0, 31).UTC().Format(time.RFC3339)}), http.StatusUnprocessableEntity, "validation_failed")
	if r := c.do(http.MethodPost, "/sms/send", map[string]any{"recipients": []string{"09121234567"}, "body": "x"}); r.status != http.StatusBadRequest {
		t.Fatalf("send without Idempotency-Key: %d %s", r.status, r.body)
	}

	f.verify(tid, 1)
	f.credit(tid, msgCredit)

	// Quote equals what the send holds.
	body := map[string]any{"recipients": []string{"09121234567", "+989121234567", "02112345678", "09351234567"}, "body": "سلام دوست"}
	q := c.must(c.do(http.MethodPost, "/sms/quote", body), http.StatusOK)
	if q["recipients"] != float64(2) || q["issuesTotal"] != float64(2) || q["total"] != float64(2*msgPerPart) ||
		q["sender"] != svc.Number || q["sufficient"] != true || q["lineClass"] != "service" {
		t.Fatalf("quote = %v", q)
	}
	issues := listOf(q, "issues")
	if len(issues) != 2 || issues[0]["reason"] != "duplicate" || issues[1]["reason"] != "landline" {
		t.Fatalf("issues = %v", issues)
	}
	key := ids.NewString()
	res := c.must(c.do(http.MethodPost, "/sms/send", body, "Idempotency-Key", key), http.StatusCreated)
	if res["totalPrice"] != q["total"] || res["accepted"] != float64(2) || res["rejected"] != float64(2) || res["status"] != "queued" {
		t.Fatalf("send = %v, quote %v", res, q)
	}
	again := c.do(http.MethodPost, "/sms/send", body, "Idempotency-Key", key)
	if again.status != http.StatusCreated || again.header.Get("Idempotency-Replayed") != "true" ||
		msgFirstRequestID(t, again.json(t)) != msgFirstRequestID(t, res) {
		t.Fatalf("replay: %d %v %s", again.status, again.header, again.body)
	}
	changed := map[string]any{"recipients": []string{"09121234567"}, "body": "متن دیگر"}
	msgStatus(t, "key reused", c.do(http.MethodPost, "/sms/send", changed, "Idempotency-Key", key),
		http.StatusUnprocessableEntity, "idempotency_key_reused")
	reqID := msgFirstRequestID(t, res)

	// Advertising lines need level 2.
	advBody := map[string]any{"sender": adv.Number, "recipients": []string{"09121234567"}, "body": "تخفیف\nلغو۱۱"}
	msgStatus(t, "advertising at level 1", c.msgSend(advBody), http.StatusUnprocessableEntity, "kyc_level_required")
	msgStatus(t, "advertising quote at level 1", c.do(http.MethodPost, "/sms/quote", advBody), http.StatusUnprocessableEntity,
		"kyc_level_required")
	f.verify(tid, 2)
	c.must(c.msgSend(advBody), http.StatusCreated)

	// More than 5000 recipients (level 2: above the level 1 daily cap):
	// several requests.
	big := c.must(c.msgSend(map[string]any{"recipients": msgMobiles(100000, 5003), "body": "big"}), http.StatusCreated)
	if rids, _ := big["requestIds"].([]any); len(rids) != 2 || big["accepted"] != float64(5003) {
		t.Fatalf("split send = %v", big)
	}
	msgStatus(t, "another account's line", c.msgSend(map[string]any{"sender": otherLine.Number, "recipients": []string{"09121234567"},
		"body": "x"}), http.StatusUnprocessableEntity, "line_not_allowed")

	// Contact groups with {name}: one rendered body per contact.
	c.must(c.do(http.MethodPut, "/contact-fields", map[string]any{"items": []any{map[string]any{"key": "city", "label": "شهر"}}}),
		http.StatusOK)
	g := c.must(c.do(http.MethodPost, "/contact-groups", map[string]any{"name": "مشتریان"}), http.StatusCreated)
	gid := msgID(t, g, "id")
	for i, name := range []string{"مینا", "رضا"} {
		c.must(c.do(http.MethodPost, "/contacts", map[string]any{"mobile": msgMobiles(200, 2)[i], "name": name,
			"fields": map[string]string{"city": "تهران"}, "groupIds": []string{gid}}), http.StatusCreated)
	}
	gq := c.must(c.do(http.MethodPost, "/sms/quote", map[string]any{"groupIds": []string{gid}, "body": "سلام {name} از {city}"}),
		http.StatusOK)
	if gq["recipients"] != float64(2) {
		t.Fatalf("group quote = %v", gq)
	}
	gs := c.must(c.msgSend(map[string]any{"groupIds": []string{gid}, "body": "سلام {name} از {city}"}), http.StatusCreated)
	greq := c.must(c.do(http.MethodGet, "/message-requests/"+msgFirstRequestID(t, gs), nil), http.StatusOK)
	if greq["kind"] != "p2p" || greq["source"] != "panel" || greq["recipients"] != float64(2) {
		t.Fatalf("group request = %v", greq)
	}
	msgs := listOf(c.must(c.do(http.MethodGet, "/messages?requestId="+msgFirstRequestID(t, gs), nil), http.StatusOK), "items")
	if len(msgs) != 2 {
		t.Fatalf("group messages = %v", msgs)
	}
	var texts []string
	for _, m := range msgs {
		d := c.must(c.do(http.MethodGet, "/messages/"+msgID(t, m, "id"), nil), http.StatusOK)
		texts = append(texts, d["body"].(string))
	}
	slices.Sort(texts)
	if !slices.Equal(texts, []string{"سلام رضا از تهران", "سلام مینا از تهران"}) {
		t.Fatalf("rendered bodies = %v", texts)
	}
	msgStatus(t, "another account's group", other.do(http.MethodPost, "/sms/quote", map[string]any{"groupIds": []string{gid},
		"body": "x", "sandbox": true}), http.StatusNotFound, "not_found")

	// Templates and the OTP test send to the caller's own mobile.
	msgStatus(t, "1-based params", c.do(http.MethodPost, "/templates", map[string]any{"kind": "otp", "body": "کد {1}"}),
		http.StatusUnprocessableEntity, "validation_failed")
	tpl := c.must(c.do(http.MethodPost, "/templates", map[string]any{"kind": "otp", "title": "ورود", "body": "کد ورود شما {0}"}),
		http.StatusCreated)
	tplID := msgID(t, tpl, "id")
	if tpl["status"] != "pending" || tpl["paramCount"] != float64(1) || tpl["title"] != "ورود" {
		t.Fatalf("template = %v", tpl)
	}
	otp := map[string]any{"templateId": tplID, "params": []string{"12345"}}
	msgStatus(t, "pending template", c.do(http.MethodPost, "/sms/otp-test", otp), http.StatusUnprocessableEntity, "template_not_approved")
	f.approveTemplate(tplID)
	ot := c.must(c.do(http.MethodPost, "/sms/otp-test", otp), http.StatusCreated)
	otpMsgs := listOf(c.must(c.do(http.MethodGet, "/messages?requestId="+msgFirstRequestID(t, ot), nil), http.StatusOK), "items")
	if len(otpMsgs) != 1 || otpMsgs[0]["recipient"] != "989121000101" {
		t.Fatalf("otp test messages = %v", otpMsgs)
	}
	od := c.must(c.do(http.MethodGet, "/messages/"+msgID(t, otpMsgs[0], "id"), nil), http.StatusOK)
	if od["body"] != "کد ورود شما {0}" || strings.Contains(string(msgJSON(t, od)), "12345") {
		t.Fatalf("otp detail shows the code: %v", od)
	}
	if items := listOf(c.must(c.do(http.MethodGet, "/templates", nil), http.StatusOK), "items"); len(items) != 1 {
		t.Fatalf("templates = %v", items)
	}
	c.must(c.do(http.MethodGet, "/templates/"+tplID, nil), http.StatusOK)
	msgStatus(t, "otp test with another account's template", other.do(http.MethodPost, "/sms/otp-test",
		map[string]any{"templateId": tplID, "params": []string{"1"}, "sandbox": true}), http.StatusNotFound, "")

	// Reads: requests with counts, message timeline, export.
	reqs := listOf(c.must(c.do(http.MethodGet, "/message-requests?limit=200", nil), http.StatusOK), "items")
	if len(reqs) < 6 {
		t.Fatalf("requests = %d", len(reqs))
	}
	r1 := c.must(c.do(http.MethodGet, "/message-requests/"+reqID, nil), http.StatusOK)
	if r1["bodyPreview"] != "سلام دوست" || r1["rejected"] != float64(2) || r1["statusCounts"].(map[string]any)["QUEUED"] != float64(2) {
		t.Fatalf("request = %v", r1)
	}
	page := c.must(c.do(http.MethodGet, "/messages?limit=1&sandbox=false", nil), http.StatusOK)
	next, _ := page["nextCursor"].(string)
	if len(listOf(page, "items")) != 1 || next == "" {
		t.Fatalf("paged messages = %v", page)
	}
	c.must(c.do(http.MethodGet, "/messages?limit=1&cursor="+url.QueryEscape(next), nil), http.StatusOK)
	msgStatus(t, "bad cursor", c.do(http.MethodGet, "/messages?cursor=%25%25", nil), http.StatusBadRequest, "")
	m1 := listOf(c.must(c.do(http.MethodGet, "/messages?requestId="+reqID, nil), http.StatusOK), "items")[0]
	m1d := c.must(c.do(http.MethodGet, "/messages/"+msgID(t, m1, "id"), nil), http.StatusOK)
	if evs := listOf(m1d, "events"); len(evs) != 2 || evs[0]["from"] != nil || evs[1]["to"] != "QUEUED" || (m1d["operator"] != "mci" && m1d["operator"] != "irancell") {
		t.Fatalf("message detail = %v", m1d)
	}
	exp := c.do(http.MethodGet, "/messages/export?requestId="+reqID, nil)
	if exp.status != http.StatusOK || !bytes.HasPrefix(exp.body, []byte("\xef\xbb\xbf")) ||
		!strings.HasPrefix(exp.header.Get("Content-Type"), "text/csv") || bytes.Count(exp.body, []byte("\n")) != 3 ||
		!bytes.Contains(exp.body, []byte("سلام دوست")) {
		t.Fatalf("export: %d %v %q", exp.status, exp.header, exp.body)
	}

	// Cancel a scheduled request; nothing left → 409.
	later := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	sch := c.must(c.msgSend(map[string]any{"recipients": []string{"09121230000"}, "body": "بعدا", "sendAt": later}), http.StatusCreated)
	if sch["status"] != "scheduled" {
		t.Fatalf("scheduled = %v", sch)
	}
	schID := msgFirstRequestID(t, sch)
	msgStatus(t, "cancel another account's request", other.do(http.MethodPost, "/message-requests/"+schID+"/cancel", nil),
		http.StatusNotFound, "not_found")
	cr := c.must(c.do(http.MethodPost, "/message-requests/"+schID+"/cancel", nil), http.StatusOK)
	if cr["canceledAt"] == nil || cr["statusCounts"].(map[string]any)["CANCELED"] != float64(1) {
		t.Fatalf("canceled = %v", cr)
	}
	msgStatus(t, "cancel twice", c.do(http.MethodPost, "/message-requests/"+schID+"/cancel", nil), http.StatusConflict, "not_cancelable")

	// Inbound to the account's line (an opt-out among them).
	inb := env.app.Messaging().Inbound
	for i, text := range []string{"سلام", "لغو ۱۱"} {
		if _, err := inb.Store(context.Background(), providers.InboundMessage{AccountID: f.account, Line: svc.Number,
			From: "989121112233", Text: text, ReceivedAt: time.Now().Add(time.Duration(i) * time.Second), ProviderRef: ids.NewString()}); err != nil {
			t.Fatal(err)
		}
	}
	in := listOf(c.must(c.do(http.MethodGet, "/inbound?line="+svc.Number, nil), http.StatusOK), "items")
	if len(in) != 2 || in[0]["optOut"] != true || in[1]["optOut"] != false || in[0]["from"] != "989121112233" {
		t.Fatalf("inbound = %v", in)
	}

	// The other account sees none of it.
	for _, path := range []string{"/messages/" + msgID(t, m1, "id"), "/message-requests/" + reqID, "/templates/" + tplID} {
		msgStatus(t, "other GET "+path, other.do(http.MethodGet, path, nil), http.StatusNotFound, "not_found")
	}
	needles := []string{reqID, msgID(t, m1, "id"), tplID, "989121112233", "سلام دوست"}
	for _, path := range []string{"/messages", "/message-requests", "/inbound", "/templates", "/messages/export",
		"/messages?requestId=" + reqID, "/messages/export?requestId=" + reqID} {
		r := other.do(http.MethodGet, path, nil)
		if r.status != http.StatusOK {
			t.Fatalf("other GET %s: %d %s", path, r.status, r.body)
		}
		mustContainNone(t, "other GET "+path, r.body, needles)
	}
}
