package publicapi

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/tenant"
)

// authenticate resolves "Authorization: Bearer sk_live_…|sk_test_…" to a
// tenant.APIKeyPrincipal (tenant.WithAPIKey). Keys are never accepted in
// the URL. The client IP, which a key's IP allowlist checks, is
// httpx.ClientIP: the TCP peer, or the X-Forwarded-For client when the
// peer is one of trusted (PUBLIC_TRUSTED_PROXIES).
func authenticate(dir tenant.Directory, log *slog.Logger, trusted []netip.Prefix) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, ok := bearer(r.Header.Get("Authorization"))
			if !ok || !(strings.HasPrefix(raw, "sk_live_") || strings.HasPrefix(raw, "sk_test_")) {
				w.Header().Set("WWW-Authenticate", `Bearer realm="tekmapayamak"`)
				httpx.WriteError(w, r, log, httpx.Unauthorized())
				return
			}
			ip := httpx.ClientIP(r, trusted)
			p, err := dir.AuthenticateAPIKey(r.Context(), raw, ip)
			switch {
			case errors.Is(err, tenant.ErrIPNotAllowed):
				httpx.WriteError(w, r, log, &httpx.Error{Status: http.StatusForbidden, Code: "ip_not_allowed",
					Title: "Client IP is not allowed for this API key"})
				return
			case errors.Is(err, tenant.ErrInvalidAPIKey):
				w.Header().Set("WWW-Authenticate", `Bearer realm="tekmapayamak", error="invalid_token"`)
				httpx.WriteError(w, r, log, httpx.Unauthorized())
				return
			case err != nil:
				httpx.WriteError(w, r, log, httpx.Internal(err))
				return
			}
			ctx := tenant.WithAPIKey(r.Context(), p)
			// Mutations made for the key (e.g. a cancel) are audited as it.
			ctx = audit.WithActor(ctx, audit.Actor{Type: audit.ActorAPIKey, ID: p.KeyID, IP: addrString(ip),
				RequestID: httpx.RequestID(r.Context())})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func bearer(h string) (string, bool) {
	scheme, token, ok := strings.Cut(strings.TrimSpace(h), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

// RateLimit is the per-API-key token bucket: Rate requests per second,
// bursts up to Burst.
type RateLimit struct {
	Rate  float64
	Burst int
}

// DefaultRateLimit applies to every key (in-process; ADR 0001 §3 — Redis
// joins when several API instances run behind a load balancer).
var DefaultRateLimit = RateLimit{Rate: 20, Burst: 40}

type bucket struct {
	tokens float64
	last   time.Time
}

type limiter struct {
	cfg   RateLimit
	clock clock.Clock
	mu    sync.Mutex
	keys  map[string]*bucket
	swept time.Time
}

func newLimiter(cfg RateLimit, c clock.Clock) *limiter {
	if c == nil {
		c = clock.System{}
	}
	return &limiter{cfg: cfg, clock: c, keys: map[string]*bucket{}}
}

// take spends one token of key; it returns the remaining tokens and, when
// refused, how long until a token is available.
func (l *limiter) take(key string) (remaining int, wait time.Duration, ok bool) {
	now := l.clock.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.swept) > time.Minute { // drop idle buckets
		for k, b := range l.keys {
			if now.Sub(b.last) > 10*time.Minute {
				delete(l.keys, k)
			}
		}
		l.swept = now
	}
	b := l.keys[key]
	if b == nil {
		b = &bucket{tokens: float64(l.cfg.Burst), last: now}
		l.keys[key] = b
	}
	b.tokens = math.Min(float64(l.cfg.Burst), b.tokens+now.Sub(b.last).Seconds()*l.cfg.Rate)
	b.last = now
	if b.tokens < 1 {
		return 0, time.Duration((1 - b.tokens) / l.cfg.Rate * float64(time.Second)), false
	}
	b.tokens--
	return int(b.tokens), 0, true
}

func (l *limiter) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := tenant.APIKeyFrom(r.Context())
		if !ok || l.cfg.Rate <= 0 {
			next.ServeHTTP(w, r)
			return
		}
		remaining, wait, allowed := l.take(p.KeyID)
		h := w.Header()
		h.Set("RateLimit-Limit", strconv.Itoa(l.cfg.Burst))
		h.Set("RateLimit-Remaining", strconv.Itoa(remaining))
		reset := int(math.Ceil(wait.Seconds()))
		if allowed {
			reset = int(math.Ceil(float64(l.cfg.Burst-remaining) / l.cfg.Rate))
		}
		h.Set("RateLimit-Reset", strconv.Itoa(reset))
		if !allowed {
			h.Set("Retry-After", strconv.Itoa(max(1, reset)))
			httpx.WriteError(w, r, nil, httpx.TooManyRequests(wait))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// addrString is a's text form, "" for the zero Addr.
func addrString(a netip.Addr) string {
	if !a.IsValid() {
		return ""
	}
	return a.String()
}
