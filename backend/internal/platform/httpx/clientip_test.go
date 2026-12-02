package httpx

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}
	tests := []struct {
		name    string
		remote  string
		xff     []string
		trusted []netip.Prefix
		want    string
	}{
		{"no trusted proxies ignores XFF", "203.0.113.7:5000", []string{"198.51.100.1"}, nil, "203.0.113.7"},
		{"untrusted peer ignores XFF", "203.0.113.7:5000", []string{"198.51.100.1"}, trusted, "203.0.113.7"},
		{"trusted peer, one hop", "10.0.0.5:5000", []string{"198.51.100.1"}, trusted, "198.51.100.1"},
		{"rightmost untrusted wins over a spoofed left entry", "10.0.0.5:5000", []string{"1.2.3.4, 198.51.100.1"}, trusted, "198.51.100.1"},
		{"skips trusted hops", "127.0.0.1:5000", []string{"198.51.100.1, 10.0.0.9"}, trusted, "198.51.100.1"},
		{"several headers are one list", "10.0.0.5:5000", []string{"1.2.3.4", "198.51.100.1"}, trusted, "198.51.100.1"},
		{"every hop trusted: leftmost", "10.0.0.5:5000", []string{"10.0.0.1, 10.0.0.2"}, trusted, "10.0.0.1"},
		{"no header: peer", "10.0.0.5:5000", nil, trusted, "10.0.0.5"},
		{"garbage stops at the last trusted hop", "10.0.0.5:5000", []string{"198.51.100.1, not-an-ip"}, trusted, "10.0.0.5"},
		{"ip:port hop", "10.0.0.5:5000", []string{"198.51.100.1:443"}, trusted, "198.51.100.1"},
		{"ipv6 hop", "[::1]:5000", []string{"[2001:db8::1]:443"}, trusted, "2001:db8::1"},
		{"mapped ipv4 peer", "[::ffff:10.0.0.5]:5000", []string{"198.51.100.1"}, trusted, "198.51.100.1"},
		{"empty entries ignored", "10.0.0.5:5000", []string{"198.51.100.1, , "}, trusted, "198.51.100.1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tc.remote
			for _, h := range tc.xff {
				r.Header.Add("X-Forwarded-For", h)
			}
			if got := ClientIP(r, tc.trusted); got.String() != tc.want {
				t.Fatalf("ClientIP = %s, want %s", got, tc.want)
			}
		})
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "garbage"
	if got := ClientIP(r, trusted); got.IsValid() {
		t.Fatalf("unparsable peer = %s, want the zero Addr", got)
	}
}

func TestLogPath(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/admin/v1/blacklist/989121234567", "/admin/v1/blacklist/98912****567"},
		{"/admin/v1/optouts/0190a0b2-7c1d-7e2f-8a3b-4c5d6e7f8091/09121234567", "/admin/v1/optouts/0190a0b2-7c1d-7e2f-8a3b-4c5d6e7f8091/0912****567"},
		{"/admin/v1/blacklist/+98 912 123 4567", "/admin/v1/blacklist/+98 912 *** *567"},
		{"/admin/v1/blacklist/۰۹۱۲۱۲۳۴۵۶۷", "/admin/v1/blacklist/۰۹۱۲****۵۶۷"},
		{"/admin/v1/messages/0190a0b2-7c1d-7e2f-8a3b-4c5d6e7f8091", "/admin/v1/messages/0190a0b2-7c1d-7e2f-8a3b-4c5d6e7f8091"},
		{"/v1/messages", "/v1/messages"},
		{"/admin/v1/lines/1234567", "/admin/v1/lines/1234567"},
	}
	for _, tc := range tests {
		if got := LogPath(tc.in); got != tc.want {
			t.Errorf("LogPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestAccessLogMasksPhoneNumbers: DELETE /blacklist/{msisdn} and
// /optouts/{tenantId}/{msisdn} carry the number in the path; neither the
// access log nor the 5xx error log may hold it in full.
func TestAccessLogMasksPhoneNumbers(t *testing.T) {
	var buf syncBuffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	h := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, r, log, Internal(nil))
	}))
	for i := len(StandardMiddleware(log)) - 1; i >= 0; i-- {
		h = StandardMiddleware(log)[i](h)
	}
	for _, path := range []string{"/admin/v1/blacklist/989121234567", "/admin/v1/optouts/0190a0b2-7c1d-7e2f-8a3b-4c5d6e7f8091/989121234567"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, path, nil))
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status %d", rec.Code)
		}
	}
	out := buf.String()
	if strings.Contains(out, "989121234567") {
		t.Fatalf("full phone number logged:\n%s", out)
	}
	if !strings.Contains(out, "98912****567") {
		t.Fatalf("masked path missing:\n%s", out)
	}
}
