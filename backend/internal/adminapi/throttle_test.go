package adminapi

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/iam"
)

// TestLoginThrottleBehindOneAddress: every admin request reaches the API
// from one address when the panel's Next proxy is in front and
// ADMIN_TRUSTED_PROXIES is not set. Failures for other identifiers from
// that address must not lock out an admin who has not failed.
func TestLoginThrottleBehindOneAddress(t *testing.T) {
	e := newTestEnv(t)
	victim := e.bootstrapAdmin("victim@example.com")
	typo := e.bootstrapAdmin("typo@example.com")
	attacker := e.newClient()
	max := e.srv.iam.Config().IPMaxFailures
	for i := range max + 5 {
		r := attacker.do("POST", "/auth/login", map[string]any{"identifier": fmt.Sprintf("ghost-%d@example.com", i), "password": "wrong-password-x"})
		if r.status != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d %s", i, r.status, r.body)
		}
	}
	// typo@ fails once from the same (now throttled) address.
	if r := attacker.do("POST", "/auth/login", map[string]any{"identifier": typo.email, "password": "wrong-password-x"}); r.status != http.StatusUnauthorized {
		t.Fatalf("typo: %d %s", r.status, r.body)
	}

	// An admin without failures logs in through the same address.
	c := e.newClient()
	c.login(victim.email, victim.password, victim.totp)

	// Identifiers that failed recently are refused from the throttled address.
	if r := attacker.do("POST", "/auth/login", map[string]any{"identifier": "ghost-0@example.com", "password": "x"}); r.status != http.StatusTooManyRequests || r.header.Get("Retry-After") == "" {
		t.Fatalf("guessed identifier: %d %s", r.status, r.body)
	}
	if r := attacker.do("POST", "/auth/login", map[string]any{"identifier": typo.email, "password": typo.password}); r.status != http.StatusTooManyRequests {
		t.Fatalf("account with a recent failure: %d %s", r.status, r.body)
	}
	// Clearing the account's failures (a password reset, here by the
	// break-glass CLI in another process) lifts it at once.
	cli := iam.NewService(e.app.DB, e.app.Box, e.clock, nil, iam.Config{})
	tp, err := cli.ResetPassword(audit.WithActor(context.Background(), audit.Actor{Type: audit.ActorSystem, Name: "cli:reset-admin-password"}), "", typo.id)
	if err != nil {
		t.Fatal(err)
	}
	again := e.newClient()
	again.login(typo.email, tp.Password, typo.totp)
}

// TestBreakGlassResetUnlocks: `api reset-admin-password` runs in its own
// process, so the running API must take the lock state from the database
// only: after the reset the printed temporary password works at once.
func TestBreakGlassResetUnlocks(t *testing.T) {
	e := newTestEnv(t)
	u := e.bootstrapAdmin("glass@example.com")
	c := e.newClient()
	for i := range 5 {
		if r := c.do("POST", "/auth/login", map[string]any{"identifier": u.email, "password": "wrong-password-x"}); r.status != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i, r.status)
		}
	}
	if r := c.do("POST", "/auth/login", map[string]any{"identifier": u.email, "password": u.password}); r.status != http.StatusTooManyRequests {
		t.Fatalf("locked: %d %s", r.status, r.body)
	}
	cli := iam.NewService(e.app.DB, e.app.Box, e.clock, nil, iam.Config{})
	ctx := audit.WithActor(context.Background(), audit.Actor{Type: audit.ActorSystem, Name: "cli:reset-admin-password"})
	tp, err := cli.ResetPassword(ctx, "", u.id)
	if err != nil {
		t.Fatal(err)
	}
	if err := cli.ResetTOTP(ctx, "", u.id); err != nil {
		t.Fatal(err)
	}
	fresh := e.newClient()
	secret := fresh.login(u.email, tp.Password, "") // TOTP was reset: password only
	fresh.mustStatus(fresh.do("POST", "/auth/password", map[string]any{"currentPassword": tp.Password, "newPassword": "Res3t-done-K9x!"}), 204)

	// Four typos and a success leave the full budget for the next window.
	for range 4 {
		c.do("POST", "/auth/login", map[string]any{"identifier": u.email, "password": "wrong-password-x"})
	}
	ok := e.newClient()
	ok.login(u.email, "Res3t-done-K9x!", secret)
	for i := range 4 {
		if r := c.do("POST", "/auth/login", map[string]any{"identifier": u.email, "password": "wrong-password-x"}); r.status != http.StatusUnauthorized {
			t.Fatalf("attempt %d after a success: %d %s", i, r.status, r.body)
		}
	}
}

// TestChangePasswordIsThrottled: a session holder guessing the current
// password is counted like failed logins; at the limit the account locks
// and every session (this one too) is revoked.
func TestChangePasswordIsThrottled(t *testing.T) {
	e := newTestEnv(t)
	u := e.bootstrapAdmin("change@example.com")
	max := e.srv.iam.Config().MaxFailedLogins
	for i := range max - 1 {
		r := u.do("POST", "/auth/password", map[string]any{"currentPassword": "not-the-password", "newPassword": "N3w-password-here"})
		if r.status != http.StatusUnprocessableEntity || r.code(t) != "invalid_current_password" {
			t.Fatalf("attempt %d: %d %s", i, r.status, r.body)
		}
	}
	r := u.do("POST", "/auth/password", map[string]any{"currentPassword": "not-the-password", "newPassword": "N3w-password-here"})
	if r.status != http.StatusTooManyRequests || r.code(t) != "too_many_attempts" {
		t.Fatalf("at the limit: %d %s", r.status, r.body)
	}
	if secs, _ := strconv.Atoi(r.header.Get("Retry-After")); secs < 60 {
		t.Fatalf("Retry-After = %q", r.header.Get("Retry-After"))
	}
	if r := u.do("GET", "/auth/me", nil); r.status != http.StatusUnauthorized {
		t.Fatalf("session after lock: %d %s", r.status, r.body)
	}
	c := e.newClient()
	if r := c.do("POST", "/auth/login", map[string]any{"identifier": u.email, "password": u.password}); r.status != http.StatusTooManyRequests {
		t.Fatalf("login while locked: %d %s", r.status, r.body)
	}
	e.clock.Advance(e.srv.iam.Config().LockDuration + time.Second)
	c.login(u.email, u.password, u.totp)
	// The right current password still works (and resets the count).
	c.mustStatus(c.do("POST", "/auth/password", map[string]any{"currentPassword": u.password, "newPassword": "N3w-password-here"}), 204)
}

// TestTrustedProxyClientIP: behind ADMIN_TRUSTED_PROXIES the client IP of
// X-Forwarded-For is what the throttle, sessions and audit logs see; from
// any other peer the header is ignored.
func TestTrustedProxyClientIP(t *testing.T) {
	e := newTestEnv(t)
	u := e.bootstrapAdmin("proxied@example.com")
	u.totp = u.enableOwnTOTP() // the TOTP verify step below records the client IP too
	ctx := context.Background()

	// Untrusted peer: the header is ignored.
	spoof := e.newClient()
	r := spoof.do("POST", "/auth/login", map[string]any{"identifier": "nobody@example.com", "password": "x"}, "X-Forwarded-For", "198.51.100.66")
	if r.status != http.StatusUnauthorized {
		t.Fatalf("login: %d", r.status)
	}

	e.srv.trustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}
	// Each client behind the proxy has its own IP budget.
	max := e.srv.iam.Config().IPMaxFailures
	for i := range max + 1 {
		spoof.do("POST", "/auth/login", map[string]any{"identifier": fmt.Sprintf("ghost-%d@example.com", i), "password": "x"}, "X-Forwarded-For", "198.51.100.66")
	}
	if r := spoof.do("POST", "/auth/login", map[string]any{"identifier": "ghost-0@example.com", "password": "x"}, "X-Forwarded-For", "198.51.100.66"); r.status != http.StatusTooManyRequests {
		t.Fatalf("throttled client: %d", r.status)
	}
	if r := spoof.do("POST", "/auth/login", map[string]any{"identifier": "ghost-0@example.com", "password": "x"}, "X-Forwarded-For", "198.51.100.77"); r.status != http.StatusUnauthorized {
		t.Fatalf("another client behind the proxy: %d", r.status)
	}

	c := e.newClient()
	ch := c.mustStatus(c.do("POST", "/auth/login", map[string]any{"identifier": u.email, "password": u.password}, "X-Forwarded-For", "203.0.113.10"), 200)
	e.clock.Advance(31 * time.Second)
	code, _ := iam.TOTPCode(u.totp, iam.TOTPStep(e.clock.Now()))
	c.mustStatus(c.do("POST", "/auth/totp/verify", map[string]any{"challengeId": ch["challengeId"], "code": code}, "X-Forwarded-For", "203.0.113.10"), 200)
	var sessIP string
	if err := e.app.DB.QueryRow(ctx, `SELECT ip FROM admin_sessions WHERE admin_id = $1 ORDER BY created_at DESC LIMIT 1`, u.id).Scan(&sessIP); err != nil {
		t.Fatal(err)
	}
	var auditIP string
	if err := e.app.DB.QueryRow(ctx, `SELECT ip FROM audit_logs WHERE action = 'auth.login' AND actor_id = $1 ORDER BY created_at DESC LIMIT 1`, u.id).Scan(&auditIP); err != nil {
		t.Fatal(err)
	}
	if sessIP != "203.0.113.10" || auditIP != "203.0.113.10" {
		t.Fatalf("session ip %q, audit ip %q, want the forwarded client", sessIP, auditIP)
	}
}
