package publicapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/tenant"
)

func TestBearer(t *testing.T) {
	for in, want := range map[string]string{"Bearer sk_live_x": "sk_live_x", "bearer  sk_test_y ": "sk_test_y", "Basic abc": "", "Bearer": ""} {
		got, ok := bearer(in)
		if got != want || ok != (want != "") {
			t.Errorf("bearer(%q) = %q, %v", in, got, ok)
		}
	}
}

func TestLimiter(t *testing.T) {
	clk := clock.NewFake(time.Unix(0, 0))
	l := newLimiter(RateLimit{Rate: 2, Burst: 3}, clk)
	for i := range 3 {
		if _, _, ok := l.take("k"); !ok {
			t.Fatalf("request %d refused within burst", i)
		}
	}
	_, wait, ok := l.take("k")
	if ok || wait <= 0 || wait > time.Second {
		t.Fatalf("over burst: ok=%v wait=%v", ok, wait)
	}
	if _, _, ok := l.take("other"); !ok {
		t.Fatal("keys must have separate buckets")
	}
	clk.Advance(time.Second) // 2 tokens back
	if rem, _, ok := l.take("k"); !ok || rem != 1 {
		t.Fatalf("refill: ok=%v remaining=%d", ok, rem)
	}
}

type fakeDir struct{ err error }

func (fakeDir) Get(context.Context, db.Querier, string) (tenant.Tenant, error) {
	return tenant.Tenant{}, nil
}
func (d fakeDir) AuthenticateAPIKey(_ context.Context, raw string, _ netip.Addr) (tenant.APIKeyPrincipal, error) {
	if d.err != nil {
		return tenant.APIKeyPrincipal{}, d.err
	}
	return tenant.APIKeyPrincipal{TenantID: "t", KeyID: "k", Live: raw[:8] == "sk_live_"}, nil
}

func TestAuthenticate(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, found := tenant.APIKeyFrom(r.Context()); !found {
			t.Error("principal missing")
		}
	})
	tests := []struct {
		dir    tenant.Directory
		header string
		want   int
	}{
		{fakeDir{}, "Bearer sk_live_abc", 200},
		{fakeDir{}, "", 401},
		{fakeDir{}, "Bearer pk_live_abc", 401},
		{fakeDir{err: tenant.ErrInvalidAPIKey}, "Bearer sk_test_abc", 401},
		{fakeDir{err: tenant.ErrIPNotAllowed}, "Bearer sk_test_abc", 403},
	}
	for _, tt := range tests {
		rr := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/v1/balance", nil)
		if tt.header != "" {
			r.Header.Set("Authorization", tt.header)
		}
		authenticate(tt.dir, nil)(ok).ServeHTTP(rr, r)
		if rr.Code != tt.want {
			t.Errorf("%q: status %d, want %d", tt.header, rr.Code, tt.want)
		}
	}
}
