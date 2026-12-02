package httpx

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"tekmapayamak/internal/platform/logx"
)

// ClientIP returns the address of the client that sent r.
//
// Without trusted proxies (or when the TCP peer is not one of them) it is
// the TCP peer: X-Forwarded-For is then ignored, since any client can set
// it. When the peer is in trusted, X-Forwarded-For is read from the right
// (the entry the closest proxy appended) and the first address that is not
// itself a trusted proxy is the client; when every entry is trusted the
// left-most one is used. An entry that is not an IP address (or an
// IP:port) stops the walk at the last trusted hop, so a malformed header
// never yields an address the client chose. Each trusted proxy must
// append the address it received the request from (nginx:
// `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for`).
//
// The zero Addr means the peer address could not be parsed.
func ClientIP(r *http.Request, trusted []netip.Prefix) netip.Addr {
	peer := parseHop(r.RemoteAddr)
	if !peer.IsValid() || !isTrusted(peer, trusted) {
		return peer
	}
	var hops []string
	for _, h := range r.Header.Values("X-Forwarded-For") {
		hops = append(hops, strings.Split(h, ",")...)
	}
	last := peer
	for i := len(hops) - 1; i >= 0; i-- {
		hop := strings.TrimSpace(hops[i])
		if hop == "" {
			continue
		}
		a := parseHop(hop)
		if !a.IsValid() {
			return last
		}
		if !isTrusted(a, trusted) {
			return a
		}
		last = a
	}
	return last
}

// parseHop parses "ip", "ip:port", "[ipv6]" or "[ipv6]:port" (zone
// dropped, IPv4-mapped IPv6 unmapped).
func parseHop(s string) netip.Addr {
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	s = strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}
	}
	return a.WithZone("").Unmap()
}

func isTrusted(a netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// LogPath is a request path safe to log: every path segment that holds
// eight or more digits (a phone number in any shape, e.g.
// DELETE /admin/v1/blacklist/989121234567) is masked with
// logx.MaskMSISDN. UUID segments (resource ids) are kept as they are.
func LogPath(path string) string {
	if !hasDigitRun(path) {
		return path
	}
	segs := strings.Split(path, "/")
	for i, seg := range segs {
		if digitCount(seg) < 8 {
			continue
		}
		if _, err := uuid.Parse(seg); err == nil && len(seg) == 36 {
			continue
		}
		segs[i] = logx.MaskMSISDN(seg)
	}
	return strings.Join(segs, "/")
}

// hasDigitRun is a fast pre-check: does path hold eight digits at all?
func hasDigitRun(path string) bool { return digitCount(path) >= 8 }

func digitCount(s string) int {
	n := 0
	for _, c := range s {
		if unicode.IsDigit(c) {
			n++
		}
	}
	return n
}
