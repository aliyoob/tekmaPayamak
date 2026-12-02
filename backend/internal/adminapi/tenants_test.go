package adminapi

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/tenant"
)

var (
	pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)
	pdfBytes = []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n")
)

func TestTenantsAndKYC(t *testing.T) {
	e := newTestEnv(t)
	root := e.bootstrapAdmin("root@example.com")

	if r := root.do("POST", "/tenants", map[string]any{"name": "Acme", "type": "company", "contactMobile": "12345"}); r.status != 422 {
		t.Fatalf("bad mobile: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/tenants", map[string]any{"name": "Acme", "type": "company", "contactMobile": "09121234567", "nationalId": "12"}); r.status != 422 {
		t.Fatalf("bad national id: %d %s", r.status, r.body)
	}
	created := root.mustStatus(root.do("POST", "/tenants", map[string]any{
		"name": "Acme", "type": "company", "contactMobile": "+98 912 123 4567", "nationalId": "10101234567",
		"contactEmail": "ops@acme.ir", "dailyMessageLimit": 1000, "note": "first",
	}), 201)
	id := created["id"].(string)
	if created["status"] != "pending_kyc" || created["kycStatus"] != "not_submitted" || created["contactMobile"] != "989121234567" ||
		created["refundUndelivered"] != false || created["maxTps"] != nil || created["dailyMessageLimit"].(float64) != 1000 {
		t.Fatalf("created: %v", created)
	}
	if r := root.do("POST", "/tenants", map[string]any{"name": "Other", "type": "company", "contactMobile": "09121234567", "nationalId": "10101234567"}); r.status != 409 || r.code(t) != "tenant_exists" {
		t.Fatalf("dup: %d %s", r.status, r.body)
	}
	// Directory view resolves defaults.
	dt, err := e.srv.core.tenants.Get(context.Background(), e.app.DB, id)
	if err != nil || dt.DailyMessageLimit != 1000 || dt.MaxTPS != 50 || dt.CanSend() {
		t.Fatalf("directory: %+v %v", dt, err)
	}

	got := root.mustStatus(root.do("GET", "/tenants/"+id, nil), 200)
	if got["name"] != "Acme" {
		t.Fatalf("get: %v", got)
	}
	// PATCH three states.
	upd := root.mustStatus(root.do("PATCH", "/tenants/"+id, map[string]any{"dailyMessageLimit": nil, "maxTps": 7, "note": nil, "refundUndelivered": true}), 200)
	if upd["dailyMessageLimit"] != nil || upd["maxTps"].(float64) != 7 || upd["note"] != nil || upd["refundUndelivered"] != true || upd["name"] != "Acme" {
		t.Fatalf("patched: %v", upd)
	}
	if r := root.do("PATCH", "/tenants/"+id, map[string]any{"name": nil}); r.status != 400 {
		t.Fatalf("null on non-nullable: %d %s", r.status, r.body)
	}
	if r := root.do("PATCH", "/tenants/"+id, map[string]any{"status": "active"}); r.status != 400 || r.code(t) != "invalid_json" {
		t.Fatalf("status via patch: %d %s", r.status, r.body)
	}

	// Activation needs verified KYC.
	if r := root.do("POST", "/tenants/"+id+"/status", map[string]any{"status": "active", "reason": "go live"}); r.status != 409 || r.code(t) != "kyc_required" {
		t.Fatalf("activate early: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/tenants/"+id+"/kyc/decision", map[string]any{"decision": "approve"}); r.status != 409 || r.code(t) != "invalid_kyc_transition" {
		t.Fatalf("approve not_submitted: %d %s", r.status, r.body)
	}

	// Upload rules.
	if r := root.upload("/tenants/"+id+"/kyc/documents", "x.txt", []byte("hello world"), map[string]string{"type": "other"}); r.status != 422 || r.code(t) != "unsupported_file_type" {
		t.Fatalf("txt: %d %s", r.status, r.body)
	}
	if r := root.upload("/tenants/"+id+"/kyc/documents", "x.png", pngBytes, map[string]string{"type": "passport"}); r.status != 422 {
		t.Fatalf("bad type: %d %s", r.status, r.body)
	}
	big := append(bytes.Clone(pdfBytes), bytes.Repeat([]byte("a"), maxUploadFile)...)
	if r := root.upload("/tenants/"+id+"/kyc/documents", "big.pdf", big, map[string]string{"type": "other"}); r.status != 413 || r.code(t) != "file_too_large" {
		t.Fatalf("big: %d %s", r.status, r.body)
	}
	doc := root.mustStatus(root.upload("/tenants/"+id+"/kyc/documents", "card.png", pngBytes, map[string]string{"type": "national_card", "note": "front"}), 201)
	if doc["contentType"] != "image/png" || doc["fileName"] != "card.png" || doc["size"].(float64) != float64(len(pngBytes)) || doc["uploadedBy"] != root.id {
		t.Fatalf("doc: %v", doc)
	}
	doc2 := root.mustStatus(root.upload("/tenants/"+id+"/kyc/documents", "../reg.pdf", pdfBytes, map[string]string{"type": "company_registration"}), 201)
	if doc2["fileName"] != "reg.pdf" {
		t.Fatalf("file name not cleaned: %v", doc2["fileName"])
	}
	tn := root.mustStatus(root.do("GET", "/tenants/"+id, nil), 200)
	if tn["kycStatus"] != "pending" {
		t.Fatalf("kyc after upload: %v", tn["kycStatus"])
	}
	docs := root.mustStatus(root.do("GET", "/tenants/"+id+"/kyc/documents", nil), 200)
	if len(docs["items"].([]any)) != 2 || docs["nextCursor"] != nil {
		t.Fatalf("docs: %v", docs)
	}
	dl := root.do("GET", "/tenants/"+id+"/kyc/documents/"+doc2["id"].(string), nil)
	if dl.status != 200 || dl.header.Get("Content-Type") != "application/pdf" || !bytes.Equal(dl.body, pdfBytes) ||
		!strings.Contains(dl.header.Get("Content-Disposition"), `attachment; filename=reg.pdf`) {
		t.Fatalf("download: %d %v", dl.status, dl.header)
	}
	if r := root.do("GET", "/tenants/"+id+"/kyc/documents/01900000-0000-7000-8000-000000000000", nil); r.status != 404 {
		t.Fatalf("unknown doc: %d", r.status)
	}
	root.mustStatus(root.do("DELETE", "/tenants/"+id+"/kyc/documents/"+doc2["id"].(string), nil), 204)

	// Review: reject needs a note; reject; resubmit; approve activates.
	if r := root.do("POST", "/tenants/"+id+"/kyc/decision", map[string]any{"decision": "reject", "note": "x"}); r.status != 422 || r.code(t) != "note_required" {
		t.Fatalf("reject without note: %d %s", r.status, r.body)
	}
	rej := root.mustStatus(root.do("POST", "/tenants/"+id+"/kyc/decision", map[string]any{"decision": "reject", "note": "blurry image"}), 200)
	if rej["kycStatus"] != "rejected" || rej["kycNote"] != "blurry image" || rej["kycReviewedBy"] != root.id {
		t.Fatalf("rejected: %v", rej)
	}
	root.mustStatus(root.upload("/tenants/"+id+"/kyc/documents", "card2.jpg", append([]byte("\xff\xd8\xff\xe0"), make([]byte, 40)...), map[string]string{"type": "national_card"}), 201)
	app := root.mustStatus(root.do("POST", "/tenants/"+id+"/kyc/decision", map[string]any{"decision": "approve"}), 200)
	if app["kycStatus"] != "verified" || app["status"] != "active" {
		t.Fatalf("approved: %v", app)
	}
	dt, _ = e.srv.core.tenants.Get(context.Background(), e.app.DB, id)
	if !dt.CanSend() {
		t.Fatal("approved tenant cannot send")
	}
	if r := root.upload("/tenants/"+id+"/kyc/documents", "late.png", pngBytes, map[string]string{"type": "other"}); r.status != 409 || r.code(t) != "kyc_already_verified" {
		t.Fatalf("upload after verify: %d %s", r.status, r.body)
	}
	if r := root.do("DELETE", "/tenants/"+id+"/kyc/documents/"+doc["id"].(string), nil); r.status != 409 {
		t.Fatalf("delete after verify: %d", r.status)
	}
	// Status changes.
	sus := root.mustStatus(root.do("POST", "/tenants/"+id+"/status", map[string]any{"status": "suspended", "reason": "unpaid invoice"}), 200)
	if sus["status"] != "suspended" {
		t.Fatalf("suspend: %v", sus)
	}
	root.mustStatus(root.do("POST", "/tenants/"+id+"/status", map[string]any{"status": "active", "reason": "paid"}), 200)
	// Revocation suspends an active tenant.
	rev := root.mustStatus(root.do("POST", "/tenants/"+id+"/kyc/decision", map[string]any{"decision": "reject", "note": "forged documents"}), 200)
	if rev["kycStatus"] != "rejected" || rev["status"] != "suspended" {
		t.Fatalf("revoked: %v", rev)
	}
	// The DB refuses an active tenant without verified KYC.
	if _, err := e.app.DB.Exec(context.Background(), `UPDATE tenants SET status = 'active' WHERE id = $1`, id); err == nil {
		t.Fatal("DB accepted active without verified KYC")
	}

	// Listing and search.
	root.mustStatus(root.do("POST", "/tenants", map[string]any{"name": "Beta Shop", "type": "individual", "contactMobile": "09351112233"}), 201)
	for q, want := range map[string]int{"acme": 1, "beta": 1, "09351112233": 1, "1010123": 1, "zzz": 0} {
		l := root.mustStatus(root.do("GET", "/tenants?q="+q, nil), 200)
		if n := len(l["items"].([]any)); n != want {
			t.Errorf("q=%s: %d items", q, n)
		}
	}
	l := root.mustStatus(root.do("GET", "/tenants?kycStatus=rejected&status=suspended", nil), 200)
	if len(l["items"].([]any)) != 1 {
		t.Fatalf("filtered: %v", l)
	}
	p1 := root.mustStatus(root.do("GET", "/tenants?limit=1", nil), 200)
	p2 := root.mustStatus(root.do("GET", "/tenants?limit=1&cursor="+pathEsc(p1["nextCursor"].(string)), nil), 200)
	if p2["items"].([]any)[0].(map[string]any)["id"] == p1["items"].([]any)[0].(map[string]any)["id"] || p2["nextCursor"] != nil {
		t.Fatalf("pages: %v / %v", p1, p2)
	}

	// Compliance may review KYC but not edit tenants.
	comp := e.bootstrapAdmin("comp@example.com", iam.RoleCompliance)
	if r := comp.do("PATCH", "/tenants/"+id, map[string]any{"name": "Hacked"}); r.status != 403 {
		t.Fatalf("compliance patch: %d", r.status)
	}
	comp.mustStatus(comp.do("GET", "/tenants/"+id+"/kyc/documents/"+doc["id"].(string), nil), 200)
	sup := e.bootstrapAdmin("support@example.com", iam.RoleSupport)
	if r := sup.do("GET", "/tenants/"+id+"/kyc/documents/"+doc["id"].(string), nil); r.status != 403 {
		t.Fatalf("support download: %d", r.status)
	}
}

func TestAPIKeys(t *testing.T) {
	e := newTestEnv(t)
	root := e.bootstrapAdmin("root@example.com")
	tn := root.mustStatus(root.do("POST", "/tenants", map[string]any{"name": "Keys Co", "type": "company", "contactMobile": "09121234567"}), 201)
	tid := tn["id"].(string)

	if r := root.do("POST", "/tenants/"+tid+"/api-keys", map[string]any{"name": "k", "scopes": []string{"sms:fly"}}); r.status != 422 {
		t.Fatalf("bad scope: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/tenants/"+tid+"/api-keys", map[string]any{"name": "k", "scopes": []string{"sms:send"}, "allowedIps": []string{"10.0.0.1", "nope"}}); r.status != 422 ||
		r.json(t)["errors"].([]any)[0].(map[string]any)["field"] != "allowedIps.1" {
		t.Fatalf("bad ip: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/tenants/01900000-0000-7000-8000-000000000000/api-keys", map[string]any{"name": "k", "scopes": []string{"sms:send"}}); r.status != 404 {
		t.Fatalf("unknown tenant: %d", r.status)
	}
	live := root.mustStatus(root.do("POST", "/tenants/"+tid+"/api-keys", map[string]any{
		"name": "server", "scopes": []string{"sms:send", "messages:read"}, "allowedIps": []string{"203.0.113.7", "198.51.100.0/24"},
	}), 201)
	secret := live["secret"].(string)
	key := live["apiKey"].(map[string]any)
	if !strings.HasPrefix(secret, "sk_live_") || len(secret) != len("sk_live_")+44 || key["live"] != true ||
		!strings.HasPrefix(secret, key["prefix"].(string)) || len(key["allowedIps"].([]any)) != 2 {
		t.Fatalf("live key: %v", live)
	}
	test := root.mustStatus(root.do("POST", "/tenants/"+tid+"/api-keys", map[string]any{"name": "sandbox", "scopes": []string{"sms:send"}, "live": false}), 201)
	testSecret := test["secret"].(string)
	if !strings.HasPrefix(testSecret, "sk_test_") {
		t.Fatalf("test key: %v", test)
	}

	ctx := context.Background()
	dir := e.srv.core.tenants
	p, err := dir.AuthenticateAPIKey(ctx, secret, netip.MustParseAddr("198.51.100.20"))
	if err != nil || p.TenantID != tid || !p.Live || !p.Has(tenant.ScopeSMSSend) || !p.Has(tenant.ScopeRead) || p.Has(tenant.ScopeOTPSend) {
		t.Fatalf("auth live: %+v %v", p, err)
	}
	if _, err := dir.AuthenticateAPIKey(ctx, secret, netip.MustParseAddr("192.0.2.1")); !errors.Is(err, tenant.ErrIPNotAllowed) {
		t.Fatalf("ip: %v", err)
	}
	if p, err := dir.AuthenticateAPIKey(ctx, testSecret, netip.MustParseAddr("192.0.2.1")); err != nil || p.Live {
		t.Fatalf("auth test: %+v %v", p, err)
	}
	// Change the last character to one it is not, so the bad key never
	// equals the real one (a fixed "x" did whenever the secret ended in x).
	flipped := secret[:len(secret)-1] + "x"
	if strings.HasSuffix(secret, "x") {
		flipped = secret[:len(secret)-1] + "y"
	}
	for _, bad := range []string{"", "sk_live_", flipped, strings.Replace(secret, "sk_live_", "sk_test_", 1), "pk_live_" + secret[8:]} {
		if _, err := dir.AuthenticateAPIKey(ctx, bad, netip.MustParseAddr("203.0.113.7")); !errors.Is(err, tenant.ErrInvalidAPIKey) {
			t.Errorf("%q: %v", bad, err)
		}
	}

	keyID := key["id"].(string)
	upd := root.mustStatus(root.do("PATCH", "/api-keys/"+keyID, map[string]any{"allowedIps": []string{}, "expiresAt": e.clock.Now().Add(10 * time.Minute).Format(time.RFC3339), "name": "server2"}), 200)
	if len(upd["allowedIps"].([]any)) != 0 || upd["expiresAt"] == nil || upd["name"] != "server2" {
		t.Fatalf("updated: %v", upd)
	}
	if _, err := dir.AuthenticateAPIKey(ctx, secret, netip.MustParseAddr("192.0.2.1")); err != nil {
		t.Fatalf("after clearing ips: %v", err)
	}
	e.clock.Advance(20 * time.Minute)
	if _, err := dir.AuthenticateAPIKey(ctx, secret, netip.MustParseAddr("192.0.2.1")); !errors.Is(err, tenant.ErrInvalidAPIKey) {
		t.Fatalf("expired: %v", err)
	}
	upd = root.mustStatus(root.do("PATCH", "/api-keys/"+keyID, map[string]any{"expiresAt": nil}), 200)
	if upd["expiresAt"] != nil {
		t.Fatalf("expiry not cleared: %v", upd)
	}
	if _, err := dir.AuthenticateAPIKey(ctx, secret, netip.MustParseAddr("192.0.2.1")); err != nil {
		t.Fatalf("after clearing expiry: %v", err)
	}

	list := root.mustStatus(root.do("GET", "/tenants/"+tid+"/api-keys", nil), 200)
	items := list["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["lastUsedAt"] == nil && items[1].(map[string]any)["lastUsedAt"] == nil {
		t.Fatalf("list: %v", list)
	}
	for _, it := range items {
		if strings.Contains(string(mustJSON(it)), secret[20:]) {
			t.Fatal("secret leaked in list")
		}
	}
	root.mustStatus(root.do("DELETE", "/api-keys/"+keyID, nil), 204)
	root.mustStatus(root.do("DELETE", "/api-keys/"+keyID, nil), 204)
	if _, err := dir.AuthenticateAPIKey(ctx, secret, netip.MustParseAddr("192.0.2.1")); !errors.Is(err, tenant.ErrInvalidAPIKey) {
		t.Fatalf("revoked: %v", err)
	}
	if r := root.do("PATCH", "/api-keys/"+keyID, map[string]any{"name": "again"}); r.status != 409 || r.code(t) != "api_key_revoked" {
		t.Fatalf("patch revoked: %d %s", r.status, r.body)
	}
	if r := root.do("DELETE", "/api-keys/01900000-0000-7000-8000-000000000000", nil); r.status != 404 {
		t.Fatalf("unknown key: %d", r.status)
	}
}
