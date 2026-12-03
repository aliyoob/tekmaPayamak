package publicapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/tenant"
)

type memRecorder struct {
	mu    sync.Mutex
	calls []tenant.APICall
}

func (m *memRecorder) Record(c tenant.APICall) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, c)
}

func TestRecordCalls(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC))
	rec := &memRecorder{}
	h := recordCalls(rec, clk)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clk.Advance(25 * time.Millisecond)
		if strings.HasSuffix(r.URL.Path, "/fail") {
			httpx.WriteError(w, r, nil, httpx.Unprocessable("invalid_recipients", "No acceptable recipient"))
			return
		}
		httpx.WriteJSON(w, http.StatusAccepted, map[string]string{"secret": "never stored"})
	}))
	serve := func(path string, withKey bool) {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"to":"09121234567"}`))
		ctx := req.Context()
		if withKey {
			ctx = tenant.WithAPIKey(ctx, tenant.APIKeyPrincipal{TenantID: "t1", KeyID: "k1"})
			ctx = audit.WithActor(ctx, audit.Actor{Type: audit.ActorAPIKey, ID: "k1", IP: "5.6.7.8"})
		}
		h.ServeHTTP(httptest.NewRecorder(), req.WithContext(ctx))
	}
	serve("/v1/messages/989121234567/fail", true)
	serve("/v1/sms/send", true)
	serve("/v1/sms/send", false) // not authenticated: not logged

	if len(rec.calls) != 2 {
		t.Fatalf("calls = %+v", rec.calls)
	}
	fail, ok := rec.calls[0], rec.calls[1]
	if fail.Status != 422 || fail.ErrorCode != "invalid_recipients" || fail.TenantID != "t1" || fail.APIKeyID != "k1" ||
		fail.IP != "5.6.7.8" || fail.DurationMs != 25 || fail.Method != http.MethodPost {
		t.Fatalf("failed call = %+v", fail)
	}
	if strings.Contains(fail.Path, "1234567") {
		t.Fatalf("phone number in the logged path: %q", fail.Path)
	}
	if ok.Status != 202 || ok.ErrorCode != "" || ok.Path != "/v1/sms/send" {
		t.Fatalf("ok call = %+v", ok)
	}
	// Without a recorder the handler is used as is.
	base := &countHandler{}
	recordCalls(nil, clk)(base).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/v1/account", nil))
	if base.n != 1 {
		t.Fatal("handler not called without a recorder")
	}
}

func TestProblemCode(t *testing.T) {
	if c := problemCode("application/problem+json; charset=utf-8", []byte(`{"code":"x"}`)); c != "x" {
		t.Fatalf("code = %q", c)
	}
	if c := problemCode("application/json", []byte(`{"code":"x"}`)); c != "" {
		t.Fatalf("non-problem code = %q", c)
	}
	if c := problemCode("application/problem+json", []byte(`{"code":`)); c != "" {
		t.Fatalf("truncated code = %q", c)
	}
}

type countHandler struct{ n int }

func (c *countHandler) ServeHTTP(http.ResponseWriter, *http.Request) { c.n++ }
