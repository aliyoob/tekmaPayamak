package publicapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"tekmapayamak/internal/tenant"
)

// A call made with an API key through the real router lands in the
// account's API call log (written off the request path).
func TestAPICallLogEndToEnd(t *testing.T) {
	a := e2eApp(t)
	cs := a.Customers()
	ctx := context.Background()
	rec, err := cs.Tenants.Create(ctx, tenant.CreateInput{Name: "Log", Type: tenant.TypeCompany, ContactMobile: "989121231000"})
	if err != nil {
		t.Fatal(err)
	}
	_, raw, err := cs.Tenants.CreateAPIKey(ctx, rec.ID, tenant.APIKeyInput{Name: "k", Scopes: []tenant.Scope{tenant.ScopeAccount}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewRouter(a))
	t.Cleanup(srv.Close)
	c := client{t: t, base: srv.URL, key: raw}
	if resp, _ := c.do(http.MethodGet, "/v1/balance", nil, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("balance: %d", resp.StatusCode)
	}
	if resp, _ := c.do(http.MethodGet, "/v1/messages", nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("messages without scope: %d", resp.StatusCode)
	}
	waitFor(t, "api call log", 5*time.Second, func() bool {
		calls, _, err := cs.APILogStore.ListAPICalls(ctx, rec.ID, tenant.APILogFilter{}, 10, "")
		return err == nil && len(calls) == 2 && calls[0].Status == http.StatusForbidden && calls[0].ErrorCode != "" &&
			calls[1].Path == "/v1/balance" && calls[1].KeyPrefix != ""
	})
}
