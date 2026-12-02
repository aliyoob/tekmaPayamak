package portalapi

import (
	"bytes"
	"context"
	"net/http"
	"testing"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/support"
	"tekmapayamak/internal/templates"
)

var supportPNG = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)

// TestSupportAPI covers tickets with attachments, the staff answer seen by
// the customer, closing, and another account's ids.
func TestSupportAPI(t *testing.T) {
	env := newPortalEnv(t)
	c := env.signup("09121000301", "علی", "individual")
	other := env.signup("09121000302", "Other", "individual")

	msgStatus(t, "html upload", c.upload("/tickets/attachments", "x.html", "text/html", []byte("<html><script>"), nil),
		http.StatusUnprocessableEntity, "unsupported_file")
	att := c.must(c.upload("/tickets/attachments", "screen.png", "image/png", supportPNG, nil), http.StatusCreated)
	attID := msgID(t, att, "id")
	if att["contentType"] != "image/png" || att["fileName"] != "screen.png" {
		t.Fatalf("upload = %v", att)
	}
	msgStatus(t, "attach another account's upload", other.do(http.MethodPost, "/tickets", map[string]any{"subject": "سلام",
		"category": "other", "body": "متن", "attachmentIds": []string{attID}}), http.StatusNotFound, "not_found")
	msgStatus(t, "download another account's upload", other.do(http.MethodGet, "/tickets/attachments/"+attID, nil),
		http.StatusNotFound, "not_found")

	tk := c.must(c.do(http.MethodPost, "/tickets", map[string]any{"subject": "مشکل ارسال", "category": "technical",
		"body": "پیامک نمی‌رسد", "attachmentIds": []string{attID}}), http.StatusCreated)
	tkID := msgID(t, tk, "id")
	msgs := listOf(tk, "messages")
	if tk["status"] != "open" || tk["number"].(float64) < 1001 || len(msgs) != 1 || msgs[0]["authorName"] != "علی" ||
		len(msgs[0]["attachments"].([]any)) != 1 {
		t.Fatalf("ticket = %v", tk)
	}
	dl := c.do(http.MethodGet, "/tickets/attachments/"+attID, nil)
	if dl.status != http.StatusOK || !bytes.Equal(dl.body, supportPNG) || dl.header.Get("Content-Type") != "image/png" ||
		dl.header.Get("X-Content-Type-Options") != "nosniff" || dl.header.Get("Content-Disposition") == "" {
		t.Fatalf("download: %d %v", dl.status, dl.header)
	}

	// Staff answer: shown as Tekma support, status answered.
	tickets := env.app.Contacts().Tickets
	if _, err := tickets.AdminReply(context.Background(), support.Actor{Author: support.AuthorStaff, ID: ids.NewString(), Name: "Admin X"},
		tkID, "بررسی شد", nil); err != nil {
		t.Fatal(err)
	}
	got := c.must(c.do(http.MethodGet, "/tickets/"+tkID, nil), http.StatusOK)
	msgs = listOf(got, "messages")
	if got["status"] != "answered" || len(msgs) != 2 || msgs[1]["author"] != "staff" || msgs[1]["authorName"] != support.StaffDisplayName ||
		bytes.Contains(msgJSON(t, got), []byte("Admin X")) {
		t.Fatalf("after staff answer = %v", got)
	}
	if r := c.must(c.do(http.MethodPost, "/tickets/"+tkID+"/messages", map[string]any{"body": "ممنون"}), http.StatusCreated); r["status"] != "open" {
		t.Fatalf("customer reply = %v", r)
	}
	if items := listOf(c.must(c.do(http.MethodGet, "/tickets?status=open", nil), http.StatusOK), "items"); len(items) != 1 {
		t.Fatalf("open tickets = %v", items)
	}

	// Another account.
	for _, r := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/tickets/" + tkID, nil},
		{http.MethodPost, "/tickets/" + tkID + "/messages", map[string]any{"body": "x"}},
		{http.MethodPost, "/tickets/" + tkID + "/close", nil},
		{http.MethodGet, "/tickets/attachments/" + attID, nil},
	} {
		msgStatus(t, "other "+r.method+" "+r.path, other.do(r.method, r.path, r.body), http.StatusNotFound, "not_found")
	}
	r := other.do(http.MethodGet, "/tickets", nil)
	if r.status != http.StatusOK || len(listOf(r.json(t), "items")) != 0 {
		t.Fatalf("other lists tickets: %d %s", r.status, r.body)
	}
	mustContainNone(t, "other GET /tickets", r.body, []string{tkID, "مشکل ارسال"})

	closed := c.must(c.do(http.MethodPost, "/tickets/"+tkID+"/close", nil), http.StatusOK)
	if closed["status"] != "closed" {
		t.Fatalf("close = %v", closed)
	}
	msgStatus(t, "reply to a closed ticket", c.do(http.MethodPost, "/tickets/"+tkID+"/messages", map[string]any{"body": "x"}),
		http.StatusConflict, "ticket_closed")
}

// TestLinesAPI covers the account's lines (isDefault) and line requests.
func TestLinesAPI(t *testing.T) {
	env := newPortalEnv(t)
	f := newMsgFixture(env)
	c := env.signup("09121000401", "Owner", "individual")
	other := env.signup("09121000402", "Other", "company")
	svc := f.line("50001", c.tenantID(), lines.ClassService)
	adv := f.line("90001", c.tenantID(), lines.ClassAdvertising)

	ls := listOf(c.must(c.do(http.MethodGet, "/lines", nil), http.StatusOK), "items")
	if len(ls) != 2 {
		t.Fatalf("lines = %v", ls)
	}
	for _, l := range ls {
		if (l["id"] == svc.ID) != (l["isDefault"] == true) || l["shared"] != false {
			t.Fatalf("line = %v", l)
		}
	}
	if r := other.do(http.MethodGet, "/lines", nil); bytes.Contains(r.body, []byte(svc.ID)) {
		t.Fatalf("other sees the line: %s", r.body)
	}

	dedicated := map[string]any{"kind": "dedicated", "prefix": "2000", "preferredNumber": "20001234", "note": "برای اطلاع‌رسانی"}
	msgStatus(t, "level 0", c.do(http.MethodPost, "/line-requests", dedicated), http.StatusConflict, "kyc_level_required")
	f.verify(c.tenantID(), 2)
	msgStatus(t, "3000 for an individual", c.do(http.MethodPost, "/line-requests", map[string]any{"kind": "dedicated", "prefix": "3000"}),
		http.StatusUnprocessableEntity, "company_required")
	lr := c.must(c.do(http.MethodPost, "/line-requests", dedicated), http.StatusCreated)
	lrID := msgID(t, lr, "id")
	if lr["status"] != "submitted" || lr["prefix"] != "2000" || len(lr["checklist"].([]any)) != 3 {
		t.Fatalf("line request = %v", lr)
	}
	msgStatus(t, "second open request", c.do(http.MethodPost, "/line-requests", map[string]any{"kind": "dedicated", "prefix": "5000"}),
		http.StatusConflict, "request_open")
	conv := c.must(c.do(http.MethodPost, "/line-requests", map[string]any{"kind": "service_conversion", "lineId": adv.ID}),
		http.StatusCreated)
	if conv["lineId"] != adv.ID || conv["prefix"] != "9000" || len(conv["checklist"].([]any)) != 6 {
		t.Fatalf("conversion = %v", conv)
	}
	f.verify(other.tenantID(), 2)
	msgStatus(t, "convert another account's line", other.do(http.MethodPost, "/line-requests",
		map[string]any{"kind": "service_conversion", "lineId": adv.ID}), http.StatusNotFound, "not_found")
	msgStatus(t, "cancel another account's request", other.do(http.MethodPost, "/line-requests/"+lrID+"/cancel", nil),
		http.StatusNotFound, "not_found")
	r := other.do(http.MethodGet, "/line-requests", nil)
	if r.status != http.StatusOK || len(listOf(r.json(t), "items")) != 0 {
		t.Fatalf("other lists requests: %s", r.body)
	}
	if items := listOf(c.must(c.do(http.MethodGet, "/line-requests", nil), http.StatusOK), "items"); len(items) != 2 {
		t.Fatalf("requests = %v", items)
	}
	if cn := c.must(c.do(http.MethodPost, "/line-requests/"+lrID+"/cancel", nil), http.StatusOK); cn["status"] != "canceled" {
		t.Fatalf("cancel = %v", cn)
	}
	msgStatus(t, "cancel twice", c.do(http.MethodPost, "/line-requests/"+lrID+"/cancel", nil), http.StatusConflict, "request_closed")
}

// TestDashboardAPI covers alerts, the wallet (wallet.read only) and the
// traffic summary of real sends.
func TestDashboardAPI(t *testing.T) {
	env := newPortalEnv(t)
	f := newMsgFixture(env)
	c := env.signup("09121000501", "Owner", "individual")
	d := c.must(c.do(http.MethodGet, "/dashboard", nil), http.StatusOK)
	alerts := d["alerts"].([]any)
	if len(alerts) == 0 || alerts[0] != "kyc_required" || d["wallet"] == nil || len(d["series"].([]any)) != 30 {
		t.Fatalf("new account dashboard = %v", d)
	}
	f.line("50001", c.tenantID(), lines.ClassService)
	f.verify(c.tenantID(), 1)
	f.credit(c.tenantID(), msgCredit)
	c.must(c.msgSend(map[string]any{"recipients": []string{"09121234567", "09351234567"}, "body": "سلام"}), http.StatusCreated)
	c.must(c.msgSend(map[string]any{"recipients": []string{"09121234568"}, "body": "x", "sandbox": true}), http.StatusCreated)
	d = c.must(c.do(http.MethodGet, "/dashboard", nil), http.StatusOK)
	today := d["today"].(map[string]any)
	if today["sent"] != float64(2) || today["pending"] != float64(2) || today["cost"] != float64(2*msgPerPart) {
		t.Fatalf("today = %v", today)
	}
	if rr := d["recentRequests"].([]any); len(rr) != 1 {
		t.Fatalf("recent requests (live only) = %v", rr)
	}
	if ops := d["byOperator"].([]any); len(ops) != 2 {
		t.Fatalf("by operator = %v", ops)
	}
	for _, a := range d["alerts"].([]any) {
		if a == "kyc_required" {
			t.Fatalf("verified account still alerted: %v", d["alerts"])
		}
	}
	w := d["wallet"].(map[string]any)
	if w["available"] != float64(msgCredit-2*msgPerPart) || w["held"] != float64(2*msgPerPart) {
		t.Fatalf("wallet = %v", w)
	}
	// A template rejected this week is an alert.
	tpl := c.must(c.do(http.MethodPost, "/templates", map[string]any{"kind": "text", "body": "اطلاعیه {0}"}), http.StatusCreated)
	if _, err := msgImpl[*templates.Service](t, env.app.Templates).Decide(context.Background(), msgID(t, tpl, "id"), false, "متن نامناسب", msgReviewer); err != nil {
		t.Fatal(err)
	}
	d = c.must(c.do(http.MethodGet, "/dashboard", nil), http.StatusOK)
	found := false
	for _, a := range d["alerts"].([]any) {
		found = found || a == "template_rejected"
	}
	if !found {
		t.Fatalf("alerts = %v", d["alerts"])
	}
}
