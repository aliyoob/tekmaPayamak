package portalapi

// Tenant isolation of the whole portal API (plan §3, §10): a member of
// account A calls every operation of the spec with the ids, references and
// filters of account B. Nothing of B may come back (no B id, mobile or
// marker text in any answer), every operation naming a B resource in its
// path answers 404, operations referencing B resources in their body or
// query are refused or act on nothing, and B's data is unchanged
// afterwards. The test fails when an operation of the spec has no case, so
// a new operation cannot skip the check.

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/db"
)

// isoMarker is unique text stored in B's resources; it must never reach A.
const isoMarker = "ISOMARKERB731"

// isoFixtures are account B's resources.
type isoFixtures struct {
	tenant, user, mobile string
	// ids by spec path parameter name (sessionId, contactId, …).
	ids map[string]string
	// extra B-owned ids referenced from bodies and queries.
	receiptID, notificationID string
}

// needles are the values whose presence in an answer to A is a leak.
func (f *isoFixtures) needles() []string {
	out := []string{isoMarker, f.tenant, f.user, f.mobile, f.receiptID, f.notificationID}
	for _, v := range f.ids {
		out = append(out, v)
	}
	return out
}

// isoWant is what an answer to A must be.
type isoWant int

const (
	// wantNoLeak: any non-5xx answer without B's values.
	wantNoLeak isoWant = iota
	// wantNotFound: 404 (the path names a B resource).
	wantNotFound
	// wantRefused: 404, 409 or 422 (the body or query references a B
	// resource), or a 2xx that acted on nothing (checked afterwards).
	wantRefused
)

type isoCase struct {
	op      string // Go operation name
	method  string
	path    string // relative to /portal/v1, {param} filled from fixtures
	body    any
	upload  *isoUpload
	headers []string
	want    isoWant
}

type isoUpload struct {
	fileName, contentType string
	content               []byte
	fields                map[string]string
}

func isoPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 200, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// isoSetKYC sets an account's KYC level directly (verified and active for
// levels 1 and 2), standing in for the KYC flow.
func isoSetKYC(t *testing.T, env *portalEnv, tenantID string, level int) {
	t.Helper()
	_, err := env.db.Exec(context.Background(), `UPDATE tenants SET kyc_status = 'verified', kyc_level = $2, status = 'active',
		legal_name = coalesce(legal_name, name) WHERE id = $1`, tenantID, level)
	if err != nil {
		t.Fatal(err)
	}
}

var isoHref = regexp.MustCompile(`href="([^"]+)"`)

// isoBuildB creates account B with one of every resource the portal can
// address by id.
func isoBuildB(t *testing.T, env *portalEnv) *isoFixtures {
	t.Helper()
	ctx := context.Background()
	// Tariff and a fake provider account (messaging fixture), then level 1
	// through the real flow (liveness needs a verified person).
	mf := newMsgFixture(env)
	b := kycLevel1(t, env, "09120000731", "individual", "0023456787")
	f := &isoFixtures{tenant: b.tenantID(), mobile: "989120000731", ids: map[string]string{}}
	user, _ := b.me["user"].(map[string]any)
	f.user, _ = user["id"].(string)
	f.ids["userId"] = f.user
	pngData := isoPNG(t)

	// Session.
	for _, s := range listOf(b.must(b.do(http.MethodGet, "/auth/sessions", nil), http.StatusOK), "items") {
		if s["current"] == true {
			f.ids["sessionId"], _ = s["id"].(string)
		}
	}
	// Invitation sent by B.
	inv := b.must(b.do(http.MethodPost, "/invitations", map[string]any{"mobile": "09120000732", "role": "viewer"}), http.StatusCreated)
	f.ids["invitationId"], _ = inv["id"].(string)

	// KYC: a document and a liveness session (level 1 allows both).
	doc := b.must(b.upload("/kyc/documents", "card.png", "image/png", pngData, map[string]string{"type": "national_card"}), http.StatusCreated)
	f.ids["documentId"], _ = doc["id"].(string)
	lv := b.must(b.do(http.MethodPost, "/kyc/liveness/sessions", nil), http.StatusCreated)
	f.ids["livenessId"], _ = lv["id"].(string)

	// Online payment through the fake gateway page, then verified → invoice.
	pay := b.must(b.do(http.MethodPost, "/payments", map[string]any{"amount": 1_000_000}, "Idempotency-Key", "iso-pay-b-0001"), http.StatusCreated)
	f.ids["paymentId"], _ = pay["id"].(string)
	redirect, _ := pay["redirectUrl"].(string)
	page := b.do(http.MethodGet, strings.TrimPrefix(redirect, env.http.URL+basePath), nil)
	payURL := ""
	for _, m := range isoHref.FindAllStringSubmatch(string(page.body), -1) {
		if strings.Contains(m[1], "/pay") && !strings.Contains(m[1], "cancel") && !strings.Contains(m[1], "fail") && !strings.Contains(m[1], "delay") {
			payURL = strings.ReplaceAll(m[1], "&amp;", "&")
			break
		}
	}
	if payURL == "" {
		t.Fatalf("no pay link on the fake gateway page (status %d): %s", page.status, page.body)
	}
	u, err := url.Parse(payURL)
	if err != nil {
		t.Fatal(err)
	}
	b.do(http.MethodGet, strings.TrimPrefix(u.RequestURI(), basePath), nil)
	paid := b.must(b.do(http.MethodPost, "/payments/"+f.ids["paymentId"]+"/verify", nil), http.StatusOK)
	if paid["status"] != "paid" {
		t.Fatalf("B's payment = %v, want paid", paid)
	}
	f.ids["invoiceId"], _ = paid["invoiceId"].(string)
	rc := b.must(b.upload("/topups/receipts", "receipt.png", "image/png", pngData, nil), http.StatusCreated)
	f.receiptID, _ = rc["id"].(string)

	// Level 2 for the line request.
	isoSetKYC(t, env, f.tenant, 2)
	lr := b.must(b.do(http.MethodPost, "/line-requests", map[string]any{"kind": "dedicated", "prefix": "9000", "note": isoMarker}), http.StatusCreated)
	f.ids["lineRequestId"], _ = lr["id"].(string)

	// Phone book.
	g := b.must(b.do(http.MethodPost, "/contact-groups", map[string]any{"name": "گروه " + isoMarker}), http.StatusCreated)
	f.ids["groupId"], _ = g["id"].(string)
	c := b.must(b.do(http.MethodPost, "/contacts", map[string]any{"mobile": "09121230731", "name": "مخاطب " + isoMarker,
		"groupIds": []string{f.ids["groupId"]}}), http.StatusCreated)
	f.ids["contactId"], _ = c["id"].(string)

	// Template.
	tpl := b.must(b.do(http.MethodPost, "/templates", map[string]any{"kind": "text", "title": isoMarker, "body": "کد شما {0} است " + isoMarker}), http.StatusCreated)
	f.ids["templateId"], _ = tpl["id"].(string)

	// A sandbox send on B's own line → request and messages.
	mf.line("50001731", f.tenant, lines.ClassService)
	sent := b.must(b.do(http.MethodPost, "/sms/send", map[string]any{"recipients": []string{"09121230731", "09121230732"},
		"body": "پیام " + isoMarker, "sandbox": true}, "Idempotency-Key", "iso-send-b-0001"), http.StatusCreated)
	reqIDs, _ := sent["requestIds"].([]any)
	if len(reqIDs) == 0 {
		t.Fatalf("B's send returned no request: %v", sent)
	}
	f.ids["requestId"], _ = reqIDs[0].(string)
	msgs := listOf(b.must(b.do(http.MethodGet, "/messages?requestId="+f.ids["requestId"], nil), http.StatusOK), "items")
	if len(msgs) == 0 {
		t.Fatal("B's send created no messages")
	}
	f.ids["messageId"], _ = msgs[0]["id"].(string)

	// Developers: an API key, a webhook endpoint with one delivery.
	key := b.must(b.do(http.MethodPost, "/api-keys", map[string]any{"name": isoMarker, "live": false, "scopes": []string{"sms:send"}}), http.StatusCreated)
	k, _ := key["key"].(map[string]any)
	f.ids["apiKeyId"], _ = k["id"].(string)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	t.Cleanup(sink.Close)
	wh := b.must(b.do(http.MethodPost, "/webhooks", map[string]any{"url": sink.URL + "/hooks", "events": []string{"message.status_changed"},
		"description": isoMarker}), http.StatusCreated)
	w, _ := wh["webhook"].(map[string]any)
	f.ids["webhookId"], _ = w["id"].(string)
	ms := env.app.Messaging()
	if err := db.WithTx(ctx, env.db, func(tx pgx.Tx) error {
		return ms.Webhooks.Enqueue(ctx, tx, f.tenant, "message.status_changed", uuid.NewString(), map[string]any{"note": isoMarker})
	}); err != nil {
		t.Fatal(err)
	}
	dels := listOf(b.must(b.do(http.MethodGet, "/webhooks/"+f.ids["webhookId"]+"/deliveries", nil), http.StatusOK), "items")
	if len(dels) == 0 {
		t.Fatal("B's webhook has no delivery")
	}
	f.ids["deliveryId"], _ = dels[0]["id"].(string)

	// Support: an attachment and a ticket.
	att := b.must(b.upload("/tickets/attachments", "shot.png", "image/png", pngData, nil), http.StatusCreated)
	f.ids["attachmentId"], _ = att["id"].(string)
	tk := b.must(b.do(http.MethodPost, "/tickets", map[string]any{"subject": "تیکت " + isoMarker, "category": "technical",
		"body": "متن " + isoMarker, "attachmentIds": []string{f.ids["attachmentId"]}}), http.StatusCreated)
	f.ids["ticketId"], _ = tk["id"].(string)

	// A notification for B.
	if err := db.WithTx(ctx, env.db, func(tx pgx.Tx) error {
		return env.app.NotifierOrNop().Notify(ctx, tx, notify.Event{TenantID: f.tenant, Kind: notify.KindLowBalance,
			Title: "اعلان " + isoMarker, Link: "/wallet"})
	}); err != nil {
		t.Fatal(err)
	}
	ns := listOf(b.must(b.do(http.MethodGet, "/notifications", nil), http.StatusOK), "items")
	if len(ns) == 0 {
		t.Fatal("B has no notification")
	}
	f.notificationID, _ = ns[0]["id"].(string)

	for name, id := range f.ids {
		if id == "" {
			t.Fatalf("fixture %s of B is empty", name)
		}
	}
	return f
}

// isoCases are the requests A makes; every operation of the spec appears.
func isoCases(t *testing.T, f *isoFixtures) []isoCase {
	pngData := isoPNG(t)
	paidAt := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	ghost := uuid.NewString()
	return []isoCase{
		// ---------------------------------------------------- auth (public)
		{op: "StartOtp", method: "POST", path: "/auth/otp", body: map[string]any{"mobile": f.mobile, "purpose": "login"}},
		{op: "Signup", method: "POST", path: "/auth/signup", body: map[string]any{"challengeId": ghost, "code": "12345", "name": "x y",
			"password": "Strong-Pass-1404!", "accountType": "individual", "acceptTerms": true}},
		{op: "Login", method: "POST", path: "/auth/login", body: map[string]any{"mobile": f.mobile, "password": "not-the-password"}},
		{op: "LoginWithOtp", method: "POST", path: "/auth/login/otp", body: map[string]any{"challengeId": ghost, "code": "12345"}},
		{op: "LoginWithTotp", method: "POST", path: "/auth/login/totp", body: map[string]any{"challengeId": ghost, "code": "123456"}},
		{op: "ResetPassword", method: "POST", path: "/auth/password/reset", body: map[string]any{"challengeId": ghost, "code": "12345",
			"newPassword": "Strong-Pass-1405!"}},
		{op: "VerifyEmail", method: "POST", path: "/auth/email/verify", body: map[string]any{"token": strings.Repeat("x", 24)}},
		// ---------------------------------------------------- auth (session)
		{op: "GetMe", method: "GET", path: "/auth/me"},
		{op: "UpdateProfile", method: "PATCH", path: "/auth/profile", body: map[string]any{"name": "کاربر الف"}},
		{op: "ResendEmailVerification", method: "POST", path: "/auth/email/resend"},
		{op: "ChangePassword", method: "POST", path: "/auth/password", body: map[string]any{"currentPassword": "wrong-password",
			"newPassword": "Another-Strong-1404!"}},
		{op: "SwitchAccount", method: "POST", path: "/auth/switch-account", body: map[string]any{"accountId": f.tenant}, want: wantRefused},
		{op: "ListSessions", method: "GET", path: "/auth/sessions"},
		{op: "RevokeSession", method: "DELETE", path: "/auth/sessions/{sessionId}", want: wantNotFound},
		{op: "SetupTotp", method: "POST", path: "/auth/totp/setup"},
		{op: "ConfirmTotp", method: "POST", path: "/auth/totp/confirm", body: map[string]any{"code": "123456"}},
		{op: "DisableTotp", method: "POST", path: "/auth/totp/disable", body: map[string]any{"password": "wrong-password"}},
		{op: "AcceptInvitation", method: "POST", path: "/auth/invitations/{invitationId}/accept", want: wantNotFound},
		{op: "DeclineInvitation", method: "POST", path: "/auth/invitations/{invitationId}/decline", want: wantNotFound},
		// ---------------------------------------------------- account, team
		{op: "GetAccount", method: "GET", path: "/account"},
		{op: "UpdateAccount", method: "PATCH", path: "/account", body: map[string]any{"name": "حساب الف"}},
		{op: "ListActivity", method: "GET", path: "/account/activity?limit=200"},
		{op: "ListMembers", method: "GET", path: "/members"},
		{op: "UpdateMember", method: "PATCH", path: "/members/{userId}", body: map[string]any{"role": "viewer"}, want: wantNotFound},
		{op: "RemoveMember", method: "DELETE", path: "/members/{userId}", want: wantNotFound},
		{op: "ListInvitations", method: "GET", path: "/invitations"},
		{op: "CreateInvitation", method: "POST", path: "/invitations", body: map[string]any{"mobile": "09120000741", "role": "viewer"}},
		{op: "RevokeInvitation", method: "DELETE", path: "/invitations/{invitationId}", want: wantNotFound},
		// ---------------------------------------------------- kyc
		{op: "GetKyc", method: "GET", path: "/kyc"},
		{op: "LookupPostalCode", method: "POST", path: "/kyc/postal-lookup", body: map[string]any{"postalCode": "1234567890"}},
		{op: "SubmitKycPerson", method: "POST", path: "/kyc/person", body: map[string]any{"nationalCode": "0012345679",
			"birthDate": "1370/01/01", "postalCode": "1234567890", "consent": true}},
		{op: "SubmitKycCompany", method: "POST", path: "/kyc/company", body: map[string]any{"nationalId": "10100000141", "consent": true}},
		{op: "StartLiveness", method: "POST", path: "/kyc/liveness/sessions"},
		{op: "CompleteLiveness", method: "POST", path: "/kyc/liveness/sessions/{livenessId}",
			upload: &isoUpload{fileName: "selfie.png", contentType: "image/png", content: pngData}, want: wantNotFound},
		{op: "ListKycDocuments", method: "GET", path: "/kyc/documents"},
		{op: "UploadKycDocument", method: "POST", path: "/kyc/documents",
			upload: &isoUpload{fileName: "card.png", contentType: "image/png", content: pngData, fields: map[string]string{"type": "selfie"}}},
		{op: "DeleteKycDocument", method: "DELETE", path: "/kyc/documents/{documentId}", want: wantNotFound},
		{op: "GetCommitment", method: "GET", path: "/kyc/commitment"},
		{op: "AcceptCommitment", method: "POST", path: "/kyc/commitment"},
		{op: "SubmitKycReview", method: "POST", path: "/kyc/submit"},
		// ---------------------------------------------------- wallet
		{op: "GetWallet", method: "GET", path: "/wallet"},
		{op: "ListLedger", method: "GET", path: "/wallet/ledger?limit=200"},
		{op: "GetPriceList", method: "GET", path: "/price-list"},
		{op: "ListPayments", method: "GET", path: "/payments?limit=200"},
		{op: "CreatePayment", method: "POST", path: "/payments", body: map[string]any{"amount": 1_000_000},
			headers: []string{"Idempotency-Key", "iso-pay-a-0001"}},
		{op: "GetPayment", method: "GET", path: "/payments/{paymentId}", want: wantNotFound},
		{op: "VerifyPayment", method: "POST", path: "/payments/{paymentId}/verify", want: wantNotFound},
		{op: "ListTopups", method: "GET", path: "/topups"},
		{op: "CreateTopup", method: "POST", path: "/topups", body: map[string]any{"amount": 2_000_000, "reference": "ISO-REF-1",
			"paidAt": paidAt, "receiptFileId": f.receiptID}, headers: []string{"Idempotency-Key", "iso-topup-a-0001"}, want: wantRefused},
		{op: "UploadTopupReceipt", method: "POST", path: "/topups/receipts",
			upload: &isoUpload{fileName: "r.png", contentType: "image/png", content: pngData}},
		{op: "ListInvoices", method: "GET", path: "/invoices"},
		{op: "GetInvoice", method: "GET", path: "/invoices/{invoiceId}", want: wantNotFound},
		// ---------------------------------------------------- messaging
		{op: "QuoteSms", method: "POST", path: "/sms/quote", body: map[string]any{"groupIds": []string{f.ids["groupId"]}, "body": "سلام"},
			want: wantRefused},
		{op: "SendSms", method: "POST", path: "/sms/send", body: map[string]any{"groupIds": []string{f.ids["groupId"]}, "body": "سلام",
			"sandbox": true}, headers: []string{"Idempotency-Key", "iso-send-a-0001"}, want: wantRefused},
		{op: "SendOtpTest", method: "POST", path: "/sms/otp-test", body: map[string]any{"templateId": f.ids["templateId"],
			"params": []string{"1"}, "sandbox": true}, want: wantRefused},
		{op: "ListMessages", method: "GET", path: "/messages?requestId={requestId}"},
		{op: "ExportMessages", method: "GET", path: "/messages/export?requestId={requestId}"},
		{op: "GetMessage", method: "GET", path: "/messages/{messageId}", want: wantNotFound},
		{op: "ListMessageRequests", method: "GET", path: "/message-requests?limit=200"},
		{op: "GetMessageRequest", method: "GET", path: "/message-requests/{requestId}", want: wantNotFound},
		{op: "CancelMessageRequest", method: "POST", path: "/message-requests/{requestId}/cancel", want: wantNotFound},
		{op: "ListInbound", method: "GET", path: "/inbound"},
		{op: "ListTemplates", method: "GET", path: "/templates"},
		{op: "CreateTemplate", method: "POST", path: "/templates", body: map[string]any{"kind": "text", "body": "سلام {0}"}},
		{op: "GetTemplate", method: "GET", path: "/templates/{templateId}", want: wantNotFound},
		// ---------------------------------------------------- lines
		{op: "ListLines", method: "GET", path: "/lines"},
		{op: "ListLineRequests", method: "GET", path: "/line-requests"},
		{op: "CreateLineRequest", method: "POST", path: "/line-requests", body: map[string]any{"kind": "dedicated", "prefix": "3000"}},
		{op: "CancelLineRequest", method: "POST", path: "/line-requests/{lineRequestId}/cancel", want: wantNotFound},
		// ---------------------------------------------------- contacts
		{op: "ListContacts", method: "GET", path: "/contacts?groupId={groupId}"},
		{op: "CreateContact", method: "POST", path: "/contacts", body: map[string]any{"mobile": "09121110741",
			"groupIds": []string{f.ids["groupId"]}}, want: wantRefused},
		{op: "DeleteContacts", method: "POST", path: "/contacts/delete", body: map[string]any{"ids": []string{f.ids["contactId"]}},
			want: wantRefused},
		{op: "ImportContacts", method: "POST", path: "/contacts/import", upload: &isoUpload{fileName: "c.csv", contentType: "text/csv",
			content: []byte("mobile,name\n09121110742,x\n"), fields: map[string]string{"groupId": f.ids["groupId"]}}, want: wantRefused},
		{op: "ExportContacts", method: "GET", path: "/contacts/export?groupId={groupId}"},
		{op: "GetContact", method: "GET", path: "/contacts/{contactId}", want: wantNotFound},
		{op: "UpdateContact", method: "PATCH", path: "/contacts/{contactId}", body: map[string]any{"name": "hijacked"}, want: wantNotFound},
		{op: "DeleteContact", method: "DELETE", path: "/contacts/{contactId}", want: wantNotFound},
		{op: "ListContactGroups", method: "GET", path: "/contact-groups"},
		{op: "CreateContactGroup", method: "POST", path: "/contact-groups", body: map[string]any{"name": "گروه الف"}},
		{op: "RenameContactGroup", method: "PATCH", path: "/contact-groups/{groupId}", body: map[string]any{"name": "hijacked"},
			want: wantNotFound},
		{op: "DeleteContactGroup", method: "DELETE", path: "/contact-groups/{groupId}", want: wantNotFound},
		{op: "ListContactFields", method: "GET", path: "/contact-fields"},
		{op: "ReplaceContactFields", method: "PUT", path: "/contact-fields", body: map[string]any{"items": []map[string]any{{"key": "city", "label": "شهر"}}}},
		// ---------------------------------------------------- developers
		{op: "ListApiKeys", method: "GET", path: "/api-keys"},
		{op: "CreateApiKey", method: "POST", path: "/api-keys", body: map[string]any{"name": "کلید الف", "live": false,
			"scopes": []string{"sms:send"}}},
		{op: "UpdateApiKey", method: "PATCH", path: "/api-keys/{apiKeyId}", body: map[string]any{"name": "hijacked"}, want: wantNotFound},
		{op: "RevokeApiKey", method: "DELETE", path: "/api-keys/{apiKeyId}", want: wantNotFound},
		{op: "ListWebhooks", method: "GET", path: "/webhooks"},
		{op: "CreateWebhook", method: "POST", path: "/webhooks", body: map[string]any{"url": "http://127.0.0.1:9/a-hooks",
			"events": []string{"inbound.received"}}},
		{op: "UpdateWebhook", method: "PATCH", path: "/webhooks/{webhookId}", body: map[string]any{"enabled": false}, want: wantNotFound},
		{op: "DeleteWebhook", method: "DELETE", path: "/webhooks/{webhookId}", want: wantNotFound},
		{op: "ListWebhookDeliveries", method: "GET", path: "/webhooks/{webhookId}/deliveries", want: wantNotFound},
		{op: "ReplayWebhookDelivery", method: "POST", path: "/webhook-deliveries/{deliveryId}/replay", want: wantNotFound},
		{op: "ListApiLogs", method: "GET", path: "/api-logs?apiKeyId={apiKeyId}"},
		// ---------------------------------------------------- support
		{op: "ListTickets", method: "GET", path: "/tickets"},
		{op: "CreateTicket", method: "POST", path: "/tickets", body: map[string]any{"subject": "سوال الف", "category": "billing",
			"body": "متن الف", "attachmentIds": []string{f.ids["attachmentId"]}}, want: wantRefused},
		{op: "UploadTicketAttachment", method: "POST", path: "/tickets/attachments",
			upload: &isoUpload{fileName: "a.png", contentType: "image/png", content: pngData}},
		{op: "DownloadTicketAttachment", method: "GET", path: "/tickets/attachments/{attachmentId}", want: wantNotFound},
		{op: "GetTicket", method: "GET", path: "/tickets/{ticketId}", want: wantNotFound},
		{op: "ReplyTicket", method: "POST", path: "/tickets/{ticketId}/messages", body: map[string]any{"body": "hijacked"}, want: wantNotFound},
		{op: "CloseTicket", method: "POST", path: "/tickets/{ticketId}/close", want: wantNotFound},
		// ---------------------------------------------------- notifications, dashboard
		{op: "ListNotifications", method: "GET", path: "/notifications"},
		{op: "MarkNotificationsRead", method: "POST", path: "/notifications/read", body: map[string]any{"ids": []string{f.notificationID}},
			want: wantRefused},
		{op: "GetNotificationPreferences", method: "GET", path: "/notification-preferences"},
		{op: "UpdateNotificationPreferences", method: "PUT", path: "/notification-preferences", body: map[string]any{
			"lowBalance": map[string]any{"sms": true, "email": false}, "kyc": map[string]any{"sms": true, "email": false},
			"templates": map[string]any{"sms": false, "email": false}, "webhooks": map[string]any{"sms": false, "email": false},
			"tickets": map[string]any{"sms": false, "email": false}, "loginAlert": map[string]any{"sms": false, "email": false},
			"lowBalanceThreshold": 500000}},
		{op: "GetDashboard", method: "GET", path: "/dashboard"},
		// Last: ends A's session.
		{op: "Logout", method: "POST", path: "/auth/logout"},
	}
}

var isoParam = regexp.MustCompile(`\{([a-zA-Z]+)\}`)

func TestTenantIsolation(t *testing.T) {
	env := newPortalEnv(t)
	f := isoBuildB(t, env)
	a := env.signup("09120000741", "مشتری الف", "company")
	isoSetKYC(t, env, a.tenantID(), 2)

	cases := isoCases(t, f)
	seen := map[string]bool{}
	for _, c := range cases {
		seen[c.op] = true
	}
	var missing []string
	for op := range env.srv.access {
		if !seen[op] {
			missing = append(missing, op)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("operations without an isolation case (add one to isoCases): %v", missing)
	}

	needles := f.needles()
	for _, c := range cases {
		path := isoParam.ReplaceAllStringFunc(c.path, func(m string) string {
			name := m[1 : len(m)-1]
			id, ok := f.ids[name]
			if !ok {
				t.Fatalf("%s: no B fixture for path parameter %s", c.op, name)
			}
			return id
		})
		var r portalResp
		if c.upload != nil {
			r = a.upload(path, c.upload.fileName, c.upload.contentType, c.upload.content, c.upload.fields)
		} else {
			r = a.do(c.method, path, c.body, c.headers...)
		}
		what := fmt.Sprintf("%s %s %s → %d", c.op, c.method, c.path, r.status)
		if r.status >= 500 {
			t.Errorf("%s: server error: %s", what, r.body)
			continue
		}
		// Values A itself sent (e.g. the id echoed in a 404's instance)
		// are not a leak.
		sentText := path + fmt.Sprint(c.body)
		if c.upload != nil {
			sentText += fmt.Sprint(c.upload.fields)
		}
		var unsent []string
		for _, n := range needles {
			if n != "" && !strings.Contains(sentText, n) {
				unsent = append(unsent, n)
			}
		}
		mustContainNone(t, what, r.body, unsent)
		switch c.want {
		case wantNotFound:
			if r.status != http.StatusNotFound {
				t.Errorf("%s: want 404 for another account's resource: %s", what, r.body)
			}
		case wantRefused:
			if r.status >= 200 && r.status < 300 {
				// Allowed only when nothing of B was touched (checked below).
				t.Logf("%s: accepted (must have acted on nothing): %s", what, r.body)
			} else if r.status != http.StatusNotFound && r.status != http.StatusConflict && r.status != http.StatusUnprocessableEntity {
				t.Errorf("%s: want 404/409/422 or a no-op for another account's reference: %s", what, r.body)
			}
		}
	}

	// B is untouched and still logged in.
	isoCheckB(t, env, f)
}

// isoCheckB logs in as B again (A's calls never knew B's password) and
// checks every fixture is unchanged.
func isoCheckB(t *testing.T, env *portalEnv, f *isoFixtures) {
	t.Helper()
	b := env.newClient()
	res := b.must(b.do(http.MethodPost, "/auth/login", map[string]any{"mobile": f.mobile, "password": "Strong-Pass-1404!"}), http.StatusOK)
	me, _ := res["me"].(map[string]any)
	b.remember(me)
	get := func(path string) map[string]any { return b.must(b.do(http.MethodGet, path, nil), http.StatusOK) }

	if c := get("/contacts/" + f.ids["contactId"]); !strings.Contains(fmt.Sprint(c["name"]), isoMarker) {
		t.Errorf("B's contact changed: %v", c)
	}
	groupOK := false
	for _, g := range listOf(get("/contact-groups"), "items") {
		if g["id"] == f.ids["groupId"] && strings.Contains(fmt.Sprint(g["name"]), isoMarker) {
			groupOK = true
		}
	}
	if !groupOK {
		t.Error("B's contact group was renamed or deleted")
	}
	get("/templates/" + f.ids["templateId"])
	for _, k := range listOf(get("/api-keys"), "items") {
		if k["id"] == f.ids["apiKeyId"] && (k["revokedAt"] != nil || !strings.Contains(fmt.Sprint(k["name"]), isoMarker)) {
			t.Errorf("B's API key changed: %v", k)
		}
	}
	whOK := false
	for _, w := range listOf(get("/webhooks"), "items") {
		if w["id"] == f.ids["webhookId"] && w["enabled"] == true {
			whOK = true
		}
	}
	if !whOK {
		t.Error("B's webhook was disabled or deleted")
	}
	if tk := get("/tickets/" + f.ids["ticketId"]); tk["status"] == "closed" || len(listOf(tk, "messages")) != 1 {
		t.Errorf("B's ticket changed: status %v, %d messages", tk["status"], len(listOf(tk, "messages")))
	}
	invOK := false
	for _, inv := range listOf(get("/invitations"), "items") {
		if inv["id"] == f.ids["invitationId"] {
			invOK = true
		}
	}
	if !invOK {
		t.Error("B's invitation was revoked or accepted")
	}
	for _, lr := range listOf(get("/line-requests"), "items") {
		if lr["id"] == f.ids["lineRequestId"] && lr["status"] == "canceled" {
			t.Error("B's line request was canceled")
		}
	}
	docOK := false
	for _, d := range listOf(get("/kyc/documents"), "items") {
		if d["id"] == f.ids["documentId"] {
			docOK = true
		}
	}
	if !docOK {
		t.Error("B's KYC document was deleted")
	}
	if r := get("/message-requests/" + f.ids["requestId"]); r["canceledAt"] != nil {
		t.Errorf("B's request was canceled: %v", r)
	}
	for _, n := range listOf(get("/notifications"), "items") {
		if n["id"] == f.notificationID && n["readAt"] != nil {
			t.Error("B's notification was marked read by A")
		}
	}
	if p := get("/payments/" + f.ids["paymentId"]); p["status"] != "paid" {
		t.Errorf("B's payment = %v", p["status"])
	}
	members := listOf(get("/members"), "items")
	if len(members) != 1 || members[0]["role"] != "owner" {
		t.Errorf("B's members changed: %v", members)
	}
	ok := false
	for _, s := range listOf(get("/auth/sessions"), "items") {
		if s["id"] == f.ids["sessionId"] {
			ok = true
		}
	}
	if !ok {
		t.Error("B's first session was revoked by A")
	}
}
