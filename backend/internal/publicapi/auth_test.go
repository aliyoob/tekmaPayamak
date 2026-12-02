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

type fakeDir struct {
	err error
	ip  *netip.Addr // records the client IP it was asked about
}

func (fakeDir) Get(context.Context, db.Querier, string) (tenant.Tenant, error) {
	return tenant.Tenant{}, nil
}
func (d fakeDir) AuthenticateAPIKey(_ context.Context, raw string, ip netip.Addr) (tenant.APIKeyPrincipal, error) {
	if d.ip != nil {
		*d.ip = ip
	}
	if d.err != nil {
		return tenant.APIKeyPrincipal{}, d.err
	}
	return tenant.APIKeyPrincipal{TenantID: "t", KeyID: "k", Live: raw[:8] == "sk_live_"}, nil
}

// TestAuthenticateClientIP: the key's IP allowlist sees the X-Forwarded-For
// client only behind a trusted proxy (PUBLIC_TRUSTED_PROXIES).
func TestAuthenticateClientIP(t *testing.T) {
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	lb := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	for _, tc := range []struct {
		name    string
		remote  string
		trusted []netip.Prefix
		want    string
	}{
		{"direct client may not claim an address", "203.0.113.9:4000", lb, "203.0.113.9"},
		{"no trusted proxies configured", "10.0.0.2:4000", nil, "10.0.0.2"},
		{"behind the load balancer", "10.0.0.2:4000", lb, "198.51.100.20"},
	} {
		var got netip.Addr
		r := httptest.NewRequest(http.MethodGet, "/v1/balance", nil)
		r.RemoteAddr = tc.remote
		r.Header.Set("Authorization", "Bearer sk_live_abc")
		r.Header.Set("X-Forwarded-For", "1.1.1.1, 198.51.100.20")
		authenticate(fakeDir{ip: &got}, nil, tc.trusted)(ok).ServeHTTP(httptest.NewRecorder(), r)
		if got.String() != tc.want {
			t.Errorf("%s: client IP %s, want %s", tc.name, got, tc.want)
		}
	}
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
		authenticate(tt.dir, nil, nil)(ok).ServeHTTP(rr, r)
		if rr.Code != tt.want {
			t.Errorf("%q: status %d, want %d", tt.header, rr.Code, tt.want)
		}
	}
}
