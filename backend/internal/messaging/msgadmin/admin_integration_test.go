package msgadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/inbound"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/messaging/devcore"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/routing"
	"tekmapayamak/internal/webhooks"
)

type adminClient struct {
	t    *testing.T
	base string
}

func (c adminClient) do(method, path string, body any) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, c.base+path, &buf)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestAdminEndpoints(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	if err := devcore.Setup(ctx, pool); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	clk := clock.System{}
	jc, _ := jobs.NewInsertOnly(pool, log)
	key, _ := secretbox.GenerateKey()
	box, _ := secretbox.Parse("k1:"+key, "k1")
	core := devcore.New(pool)
	circuits := routing.NewCircuits(core.Accounts, clk, log)
	hooks := &webhooks.Service{DB: pool, Box: box, Jobs: jc, Log: log, Clock: clk, AllowPrivate: true}
	msgs := messaging.New(messaging.Deps{DB: pool, Jobs: jc, Log: log, Clock: clk, Ledger: core.Ledger, Pricer: core.Pricer,
		Tenants: core.Tenants, Lines: core.Lines, Templates: core.Templates, Accounts: core.Accounts, Settings: core.Settings,
		Circuits: circuits, Webhooks: hooks})
	inb := &inbound.Service{DB: pool, Lines: core.Lines, Accounts: core.Accounts, Messages: msgs, Log: log, Clock: clk}
	srv := &Server{Messages: msgs, Inbound: inb, Webhooks: hooks, Circuits: circuits, Accounts: core.Accounts,
		DB: pool, Log: log, Clock: clk}
	tn, err := core.Tenants.CreateTenant(ctx, pool, devcore.TenantSpec{Name: "t"})
	if err != nil {
		t.Fatal(err)
	}
	acc, err := core.Accounts.CreateAccount(ctx, pool, devcore.AccountSpec{Kind: providers.KindFake, Name: "f"})
	if err != nil {
		t.Fatal(err)
	}

	var perms []iam.Permission
	r := chi.NewRouter()
	r.Route("/admin/v1", func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// The Admin API gate sets both the admin and the audit actor.
				ctx := iam.WithAdmin(r.Context(), iam.AdminPrincipal{ID: "a", Permissions: perms})
				ctx = audit.WithActor(ctx, audit.Actor{Type: audit.ActorAdmin, ID: "a", Name: "Admin A", IP: "203.0.113.5"})
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})
		srv.Mount(r)
	})
	ts := httptest.NewServer(r)
	defer ts.Close()
	c := adminClient{t: t, base: ts.URL + "/admin/v1"}
	expect := func(code, want int, out map[string]any, what string) {
		t.Helper()
		if code != want {
			t.Fatalf("%s: status %d, want %d (%v)", what, code, want, out)
		}
	}

	perms = []iam.Permission{iam.PermMessagesRead}
	code, out := c.do(http.MethodPost, "/content-rules", map[string]any{"name": "x", "pattern": "y", "match": "keyword",
		"action": "block", "scope": "all"})
	expect(code, 403, out, "create without moderation.review")
	if out["code"] != "forbidden" {
		t.Fatalf("problem = %v", out)
	}
	perms = iam.PermissionsFor(iam.RoleSuperAdmin)

	// Content rules.
	code, out = c.do(http.MethodPost, "/content-rules", map[string]any{"name": "casino", "pattern": "کازینو", "match": "keyword",
		"action": "block", "scope": "all"})
	expect(code, 201, out, "create content rule")
	ruleID := out["id"].(string)
	code, out = c.do(http.MethodPost, "/content-rules", map[string]any{"name": "bad", "pattern": "(", "match": "regex",
		"action": "block", "scope": "all"})
	expect(code, 422, out, "bad regex")
	expectField(t, out, "pattern", "invalid_regex")
	code, out = c.do(http.MethodPatch, "/content-rules/"+ruleID, map[string]any{"enabled": false})
	expect(code, 200, out, "disable rule")
	if out["enabled"] != false || out["pattern"] != "کازینو" {
		t.Fatalf("patched rule = %v", out)
	}
	code, out = c.do(http.MethodGet, "/content-rules", nil)
	expect(code, 200, out, "list rules")
	if len(out["items"].([]any)) != 1 || out["nextCursor"] != nil {
		t.Fatalf("rules = %v", out)
	}
	code, _ = c.do(http.MethodDelete, "/content-rules/"+ruleID, nil)
	expect(code, 204, nil, "delete rule")
	code, out = c.do(http.MethodDelete, "/content-rules/"+ruleID, nil)
	expect(code, 404, out, "delete again")

	// Routing rules (PATCH null clears a condition).
	code, out = c.do(http.MethodPost, "/routing-rules", map[string]any{"name": "otp-mci", "priority": 10,
		"trafficClass": "otp", "operator": "mci", "accountIds": []string{acc.ID}})
	expect(code, 201, out, "create routing rule")
	rr := out["id"].(string)
	if out["operator"] != "mci" || out["enabled"] != true {
		t.Fatalf("rule = %v", out)
	}
	code, out = c.do(http.MethodPost, "/routing-rules", map[string]any{"name": "x", "priority": 1,
		"accountIds": []string{"01a23403-ff66-7b56-b91a-c5c84575c427"}})
	expect(code, 422, out, "unknown account")
	if out["code"] != "unknown_account" {
		t.Fatalf("problem = %v", out)
	}
	code, out = c.do(http.MethodPatch, "/routing-rules/"+rr, map[string]any{"operator": nil, "priority": 5})
	expect(code, 200, out, "patch routing rule")
	if out["operator"] != nil || out["trafficClass"] != "otp" || out["priority"].(float64) != 5 {
		t.Fatalf("patched = %v", out)
	}
	code, _ = c.do(http.MethodDelete, "/routing-rules/"+rr, nil)
	expect(code, 204, nil, "delete routing rule")

	// Circuits.
	if err := circuits.Trip(ctx, pool, routing.AccountKey(acc.ID), routing.CooldownAccountBlocked, "t"); err != nil {
		t.Fatal(err)
	}
	code, out = c.do(http.MethodGet, "/routing/circuits", nil)
	expect(code, 200, out, "circuits")
	if items := out["items"].([]any); len(items) != 1 || items[0].(map[string]any)["state"] != "open" {
		t.Fatalf("circuits = %v", out)
	}
	code, _ = c.do(http.MethodPost, "/routing/circuits/reset", map[string]any{"accountId": acc.ID, "scope": "account", "subject": ""})
	expect(code, 204, nil, "reset circuit")
	_, out = c.do(http.MethodGet, "/routing/circuits", nil)
	if out["items"].([]any)[0].(map[string]any)["state"] != "closed" {
		t.Fatalf("after reset = %v", out)
	}

	// Blacklist and opt-outs.
	code, out = c.do(http.MethodPost, "/blacklist", map[string]any{"msisdn": "0912 123 4567", "reason": "complaint"})
	expect(code, 201, out, "add blacklist")
	if out["msisdn"] != "989121234567" {
		t.Fatalf("entry = %v", out)
	}
	code, out = c.do(http.MethodPost, "/blacklist", map[string]any{"msisdn": "02112345678"})
	expect(code, 422, out, "landline blacklist")
	code, out = c.do(http.MethodGet, "/blacklist?msisdn=0912", nil)
	expect(code, 200, out, "list blacklist")
	if len(out["items"].([]any)) != 1 {
		t.Fatalf("blacklist = %v", out)
	}
	code, _ = c.do(http.MethodDelete, "/blacklist/989121234567", nil)
	expect(code, 204, nil, "remove blacklist")
	code, out = c.do(http.MethodPost, "/optouts", map[string]any{"tenantId": tn.ID, "msisdn": "09121234567"})
	expect(code, 201, out, "add optout")
	// An unknown tenant is a 422 naming the field, not a 500 from the
	// foreign key.
	unknownTenant := "01a23403-ff66-7b56-b91a-c5c84575c427"
	code, out = c.do(http.MethodPost, "/optouts", map[string]any{"tenantId": unknownTenant, "msisdn": "09121234567"})
	expect(code, 422, out, "optout for unknown tenant")
	expectField(t, out, "tenantId", "unknown_tenant")
	code, out = c.do(http.MethodGet, "/optouts?tenantId="+tn.ID, nil)
	expect(code, 200, out, "list optouts")
	if len(out["items"].([]any)) != 1 {
		t.Fatalf("optouts = %v", out)
	}
	code, _ = c.do(http.MethodDelete, "/optouts/"+tn.ID+"/989121234567", nil)
	expect(code, 204, nil, "remove optout")

	// Webhook endpoints.
	code, out = c.do(http.MethodPost, "/webhook-endpoints", map[string]any{"tenantId": tn.ID, "url": "http://127.0.0.1:9/h",
		"events": []string{"message.status_changed"}})
	expect(code, 201, out, "create endpoint")
	ep := out["endpoint"].(map[string]any)["id"].(string)
	secret := out["secret"].(string)
	code, out = c.do(http.MethodPost, "/webhook-endpoints", map[string]any{"tenantId": unknownTenant, "url": "http://127.0.0.1:9/h",
		"events": []string{"message.status_changed"}})
	expect(code, 422, out, "endpoint for unknown tenant")
	expectField(t, out, "tenantId", "unknown_tenant")
	code, out = c.do(http.MethodPost, "/webhook-endpoints", map[string]any{"tenantId": tn.ID, "url": "ftp://x",
		"events": []string{"message.status_changed"}})
	expect(code, 422, out, "bad url")
	code, out = c.do(http.MethodPatch, "/webhook-endpoints/"+ep, map[string]any{"events": []string{"message.status_changed", "inbound.received"}})
	expect(code, 200, out, "update endpoint")
	if len(out["events"].([]any)) != 2 {
		t.Fatalf("endpoint = %v", out)
	}
	code, out = c.do(http.MethodPost, "/webhook-endpoints/"+ep+"/rotate-secret", nil)
	expect(code, 200, out, "rotate")
	if out["secret"] == secret {
		t.Fatal("secret not rotated")
	}
	code, out = c.do(http.MethodGet, "/webhook-endpoints?tenantId="+tn.ID, nil)
	expect(code, 200, out, "list endpoints")
	if len(out["items"].([]any)) != 1 {
		t.Fatalf("endpoints = %v", out)
	}
	code, out = c.do(http.MethodGet, "/webhook-deliveries?status=failed", nil)
	expect(code, 200, out, "list deliveries")
	code, _ = c.do(http.MethodDelete, "/webhook-endpoints/"+ep, nil)
	expect(code, 204, nil, "delete endpoint")
	code, out = c.do(http.MethodGet, "/webhook-endpoints/"+ep, nil)
	expect(code, 404, out, "deleted endpoint")

	// Messages: empty lists, unknown ids, bad cursor.
	for _, p := range []string{"/messages", "/ambiguous-messages", "/message-requests", "/inbound-messages"} {
		code, out = c.do(http.MethodGet, p+"?tenantId="+tn.ID, nil)
		expect(code, 200, out, p)
		if len(out["items"].([]any)) != 0 {
			t.Fatalf("%s = %v", p, out)
		}
	}
	code, out = c.do(http.MethodGet, "/messages/01a23403-ff66-7b56-b91a-c5c84575c427", nil)
	expect(code, 404, out, "unknown message")
	code, out = c.do(http.MethodPost, "/message-requests/01a23403-ff66-7b56-b91a-c5c84575c427/cancel", nil)
	expect(code, 404, out, "unknown request")
	code, out = c.do(http.MethodGet, "/messages?cursor=@@@", nil)
	expect(code, 400, out, "bad cursor")
	// Query parameters outside the spec are refused, not ignored or clamped.
	for _, tc := range []struct{ path, field string }{
		{"/messages?status=BOGUS", "status"},
		{"/messages?limit=500", "limit"},
		{"/messages?limit=0", "limit"},
		{"/ambiguous-messages?limit=201", "limit"},
		{"/blacklist?limit=1000", "limit"},
		{"/webhook-deliveries?status=nope", "status"},
	} {
		code, out = c.do(http.MethodGet, tc.path, nil)
		expect(code, 400, out, tc.path)
		expectField(t, out, tc.field, "")
	}
	code, out = c.do(http.MethodGet, "/messages?limit=200", nil)
	expect(code, 200, out, "limit at the maximum")
	code, out = c.do(http.MethodPost, "/messages/01a23403-ff66-7b56-b91a-c5c84575c427/resolve", map[string]any{"decision": "failed"})
	expect(code, 404, out, "resolve unknown")

	// Every mutation above is in the audit log with its admin, once, and
	// no webhook secret is.
	for _, action := range []string{"content_rule.create", "content_rule.update", "content_rule.delete",
		"routing_rule.create", "routing_rule.update", "routing_rule.delete", "circuit.reset",
		"blacklist.add", "blacklist.remove", "optout.add", "optout.remove",
		"webhook_endpoint.create", "webhook_endpoint.update", "webhook_endpoint.rotate_secret", "webhook_endpoint.delete"} {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE action = $1 AND actor_type = 'admin'
			AND actor_id = 'a' AND ip = '203.0.113.5'`, action).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("audit %s: %d rows, want 1", action, n)
		}
	}
	var before, after string
	if err := pool.QueryRow(ctx, `SELECT coalesce(before::text, ''), coalesce(after::text, '') FROM audit_logs
		WHERE action = 'webhook_endpoint.update'`).Scan(&before, &after); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(before, `"message.status_changed"`) || !strings.Contains(after, `"inbound.received"`) {
		t.Fatalf("endpoint update audit before=%s after=%s", before, after)
	}
	var leaked int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE coalesce(before::text, '') LIKE '%whsec_%'
		OR coalesce(after::text, '') LIKE '%whsec_%'`).Scan(&leaked); err != nil {
		t.Fatal(err)
	}
	if leaked != 0 {
		t.Fatal("a webhook secret reached the audit log")
	}
	// Failed mutations write nothing.
	var bad int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE action IN ('content_rule.create', 'routing_rule.create')
		AND after::text LIKE '%"bad"%'`).Scan(&bad); err != nil {
		t.Fatal(err)
	}
	if bad != 0 {
		t.Fatal("a refused mutation was audited")
	}
}

// expectField fails unless the problem's first field error names field
// (and code, when code is not empty).
func expectField(t *testing.T, out map[string]any, field, code string) {
	t.Helper()
	errs, _ := out["errors"].([]any)
	if len(errs) == 0 {
		t.Fatalf("no field errors in %v", out)
	}
	fe, _ := errs[0].(map[string]any)
	if fe["field"] != field || (code != "" && fe["code"] != code) {
		t.Fatalf("field error = %v, want field %q code %q", fe, field, code)
	}
}
