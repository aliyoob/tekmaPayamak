package portalapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"tekmapayamak/internal/tenant"
)

func authJSON(v any) io.Reader {
	b, _ := json.Marshal(v)
	return bytes.NewReader(b)
}

func TestAuthDevelopers(t *testing.T) {
	env := newPortalEnv(t)
	owner := env.signup("09121000080", "Dev", "individual")
	other := env.signup("09121000081", "Other", "individual")

	// API keys: sandbox works at level 0, live needs level 1.
	created := owner.must(owner.do(http.MethodPost, "/api-keys", map[string]any{"name": " CI ", "live": false,
		"scopes": []string{"sms:send", "sms:send", "messages:read"}, "allowedIps": []string{"10.0.0.1", "192.168.0.0/24"}}), http.StatusCreated)
	key := created["key"].(map[string]any)
	if secret, _ := created["secret"].(string); len(secret) != 52 || secret[:8] != "sk_test_" {
		t.Fatalf("secret = %q", created["secret"])
	}
	if key["name"] != "CI" || key["live"] != false || len(key["scopes"].([]any)) != 2 || key["revokedAt"] != nil ||
		key["allowedIps"].([]any)[0] != "10.0.0.1/32" {
		t.Fatalf("key = %v", key)
	}
	if r := owner.do(http.MethodPost, "/api-keys", map[string]any{"name": "Live", "live": true, "scopes": []string{"sms:send"}}); r.status != http.StatusConflict ||
		r.code() != "kyc_required" {
		t.Fatalf("live key at level 0: %d %s", r.status, r.body)
	}
	if r := owner.do(http.MethodPost, "/api-keys", map[string]any{"name": "Bad", "live": false, "scopes": []string{"sms:send"},
		"allowedIps": []string{"10.0.0.1", "not-an-ip"}}); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("bad ip: %d %s", r.status, r.body)
	}
	if r := owner.do(http.MethodPost, "/api-keys", map[string]any{"name": "Old", "live": false, "scopes": []string{"sms:send"},
		"expiresAt": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)}); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("past expiry: %d %s", r.status, r.body)
	}
	// Level 1 opens live keys.
	if _, err := env.db.Exec(context.Background(), `UPDATE tenants SET kyc_level = 1 WHERE id = $1`, owner.tenantID()); err != nil {
		t.Fatal(err)
	}
	live := owner.must(owner.do(http.MethodPost, "/api-keys", map[string]any{"name": "Live", "live": true, "scopes": []string{"sms:send"}}), http.StatusCreated)
	if live["secret"].(string)[:8] != "sk_live_" {
		t.Fatalf("live = %v", live)
	}
	keyID := key["id"].(string)
	up := owner.must(owner.do(http.MethodPatch, "/api-keys/"+keyID, map[string]any{"name": "CI 2", "allowedIps": []string{}}), http.StatusOK)
	if up["name"] != "CI 2" || len(up["allowedIps"].([]any)) != 0 {
		t.Fatalf("updated = %v", up)
	}
	if items := listOf(owner.must(owner.do(http.MethodGet, "/api-keys", nil), http.StatusOK), "items"); len(items) != 2 {
		t.Fatalf("keys = %v", items)
	}
	// Another account's key is not found.
	otherKey := other.must(other.do(http.MethodPost, "/api-keys", map[string]any{"name": "X", "live": false, "scopes": []string{"sms:send"}}),
		http.StatusCreated)["key"].(map[string]any)["id"].(string)
	if r := owner.do(http.MethodPatch, "/api-keys/"+otherKey, map[string]any{"name": "mine"}); r.status != http.StatusNotFound {
		t.Fatalf("foreign key update: %d", r.status)
	}
	if r := owner.do(http.MethodDelete, "/api-keys/"+otherKey, nil); r.status != http.StatusNotFound {
		t.Fatalf("foreign key revoke: %d", r.status)
	}
	owner.must(owner.do(http.MethodDelete, "/api-keys/"+keyID, nil), http.StatusNoContent)
	if r := owner.do(http.MethodDelete, "/api-keys/"+keyID, nil); r.status != http.StatusConflict || r.code() != "api_key_revoked" {
		t.Fatalf("revoke twice: %d %s", r.status, r.body)
	}
	if r := owner.do(http.MethodPatch, "/api-keys/"+keyID, map[string]any{"name": "again"}); r.status != http.StatusConflict ||
		r.code() != "api_key_revoked" {
		t.Fatalf("update revoked: %d %s", r.status, r.body)
	}

	// Webhooks (test env accepts private http targets).
	if r := owner.do(http.MethodPost, "/webhooks", map[string]any{"url": "ftp://example.com/x", "events": []string{"inbound.received"}}); r.status != http.StatusUnprocessableEntity ||
		r.code() != "invalid_url" {
		t.Fatalf("bad url: %d %s", r.status, r.body)
	}
	wh := owner.must(owner.do(http.MethodPost, "/webhooks", map[string]any{"url": "http://127.0.0.1:9/hook",
		"events": []string{"message.status_changed"}, "description": "ci"}), http.StatusCreated)
	hook := wh["webhook"].(map[string]any)
	if s, _ := wh["secret"].(string); len(s) < 10 || hook["enabled"] != true || hook["description"] != "ci" {
		t.Fatalf("webhook = %v", wh)
	}
	hookID := hook["id"].(string)
	upd := owner.must(owner.do(http.MethodPatch, "/webhooks/"+hookID, map[string]any{"description": nil, "enabled": false,
		"events": []string{"message.status_changed", "inbound.received"}}), http.StatusOK)
	if upd["description"] != nil || upd["enabled"] != false || len(upd["events"].([]any)) != 2 {
		t.Fatalf("updated webhook = %v", upd)
	}
	otherHook := other.must(other.do(http.MethodPost, "/webhooks", map[string]any{"url": "http://127.0.0.1:9/o",
		"events": []string{"inbound.received"}}), http.StatusCreated)["webhook"].(map[string]any)["id"].(string)
	for _, r := range []portalResp{
		owner.do(http.MethodPatch, "/webhooks/"+otherHook, map[string]any{"enabled": false}),
		owner.do(http.MethodDelete, "/webhooks/"+otherHook, nil),
		owner.do(http.MethodGet, "/webhooks/"+otherHook+"/deliveries", nil),
	} {
		if r.status != http.StatusNotFound {
			t.Fatalf("foreign webhook: %d %s", r.status, r.body)
		}
	}
	if items := listOf(owner.must(owner.do(http.MethodGet, "/webhooks", nil), http.StatusOK), "items"); len(items) != 1 {
		t.Fatalf("webhooks = %v", items)
	}
	// Deliveries: one recorded for the other account's endpoint.
	var deliveryID string
	if err := env.db.QueryRow(context.Background(), `INSERT INTO webhook_deliveries (id, endpoint_id, tenant_id, event_id, event_type,
			payload, status, attempts, last_status_code, created_at)
		VALUES (gen_random_uuid(), $1, $2, 'evt_1', 'inbound.received', '{}', 'failed', 3, 500, now()) RETURNING id::text`,
		otherHook, other.tenantID()).Scan(&deliveryID); err != nil {
		t.Fatal(err)
	}
	if r := owner.do(http.MethodPost, "/webhook-deliveries/"+deliveryID+"/replay", nil); r.status != http.StatusNotFound {
		t.Fatalf("foreign replay: %d %s", r.status, r.body)
	}
	ds := listOf(other.must(other.do(http.MethodGet, "/webhooks/"+otherHook+"/deliveries", nil), http.StatusOK), "items")
	if len(ds) != 1 || ds[0]["status"] != "failed" || ds[0]["responseStatus"] != float64(500) || ds[0]["attempts"] != float64(3) {
		t.Fatalf("deliveries = %v", ds)
	}
	rep := other.must(other.do(http.MethodPost, "/webhook-deliveries/"+deliveryID+"/replay", nil), http.StatusAccepted)
	if rep["status"] != "pending" || rep["id"] == deliveryID {
		t.Fatalf("replay = %v", rep)
	}
	if items := listOf(owner.must(owner.do(http.MethodGet, "/webhooks/"+hookID+"/deliveries", nil), http.StatusOK), "items"); len(items) != 0 {
		t.Fatalf("own deliveries = %v", items)
	}
	owner.must(owner.do(http.MethodDelete, "/webhooks/"+hookID, nil), http.StatusNoContent)

	// API call log: calls of both accounts; each sees its own.
	store := env.app.Customers().APILogStore
	liveID := live["key"].(map[string]any)["id"].(string)
	now := time.Now().UTC()
	if err := store.Record(context.Background(), []tenant.APICall{
		{TenantID: owner.tenantID(), APIKeyID: liveID, Method: "POST", Path: "/v1/sms/send", Status: 202, DurationMs: 12, IP: "1.2.3.4", At: now.Add(-time.Minute)},
		{TenantID: owner.tenantID(), APIKeyID: liveID, Method: "POST", Path: "/v1/sms/send", Status: 422, ErrorCode: "invalid_recipients", DurationMs: 3, IP: "1.2.3.4", At: now},
		{TenantID: owner.tenantID(), APIKeyID: liveID, Method: "GET", Path: "/v1/messages", Status: 200, At: now.Add(-40 * 24 * time.Hour)},
		{TenantID: other.tenantID(), APIKeyID: otherKey, Method: "GET", Path: "/v1/account", Status: 200, At: now},
	}); err != nil {
		t.Fatal(err)
	}
	logs := listOf(owner.must(owner.do(http.MethodGet, "/api-logs", nil), http.StatusOK), "items")
	if len(logs) != 2 || logs[0]["status"] != float64(422) || logs[0]["errorCode"] != "invalid_recipients" || logs[1]["errorCode"] != nil ||
		logs[0]["keyPrefix"] != live["key"].(map[string]any)["prefix"] {
		t.Fatalf("logs = %v", logs)
	}
	errs := listOf(owner.must(owner.do(http.MethodGet, "/api-logs?errorsOnly=true", nil), http.StatusOK), "items")
	if len(errs) != 1 {
		t.Fatalf("errors only = %v", errs)
	}
	page := owner.must(owner.do(http.MethodGet, "/api-logs?limit=1", nil), http.StatusOK)
	if page["nextCursor"] == nil {
		t.Fatalf("page = %v", page)
	}
	page2 := owner.must(owner.do(http.MethodGet, "/api-logs?limit=1&cursor="+page["nextCursor"].(string), nil), http.StatusOK)
	if items := listOf(page2, "items"); len(items) != 1 || items[0]["status"] != float64(202) || page2["nextCursor"] != nil {
		t.Fatalf("page 2 = %v", page2)
	}
	if items := listOf(owner.must(owner.do(http.MethodGet, "/api-logs?apiKeyId="+otherKey, nil), http.StatusOK), "items"); len(items) != 0 {
		t.Fatalf("foreign key filter = %v", items)
	}
	if r := owner.do(http.MethodGet, "/api-logs?cursor=!!!", nil); r.status != http.StatusBadRequest {
		t.Fatalf("bad cursor: %d", r.status)
	}

	acts := authActions(t, owner)
	for _, a := range []string{"api_key.create", "api_key.update", "api_key.revoke", "webhook_endpoint.create", "webhook_endpoint.delete"} {
		if !acts[a] {
			t.Errorf("activity lacks %s: %v", a, acts)
		}
	}

	// A sender may not manage developer settings.
	if r := owner.do(http.MethodPost, "/invitations", map[string]any{"mobile": "09121000089", "role": "sender"}); r.status != http.StatusCreated {
		t.Fatalf("invite sender: %d %s", r.status, r.body)
	}
	sender := env.signup("09121000089", "Sender", "individual")
	inv := listOf(sender.me, "invitations")[0]["id"].(string)
	sender.remember(sender.must(sender.do(http.MethodPost, "/auth/invitations/"+inv+"/accept", nil), http.StatusOK))
	if r := sender.do(http.MethodGet, "/api-keys", nil); r.status != http.StatusForbidden {
		t.Fatalf("sender lists keys: %d", r.status)
	}
}
