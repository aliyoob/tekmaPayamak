package adminapi

import (
	"context"
	"strings"
	"testing"
	"time"

	"tekmapayamak/internal/iam"
)

// TestOptionalTOTP covers two-step verification as an opt-in per admin:
// password-only login by default, turning it on and off from the account,
// and the requireAdminTotp setting that makes it mandatory.
func TestOptionalTOTP(t *testing.T) {
	e := newTestEnv(t)
	_, tp, err := e.srv.iam.CreateAdmin(context.Background(), iam.CreateAdminInput{Name: "Opt", Email: "opt@example.com", Roles: []iam.Role{iam.RoleSuperAdmin}}, "")
	if err != nil {
		t.Fatal(err)
	}

	// Default: the password alone starts the session.
	c := e.newClient()
	r := c.do("POST", "/auth/login", map[string]any{"identifier": "opt@example.com", "password": tp.Password})
	res := c.mustStatus(r, 200)
	if res["next"] != "done" || res["challengeId"] != nil || res["expiresAt"] != nil {
		t.Fatalf("login = %v", res)
	}
	if !strings.Contains(r.header.Get("Set-Cookie"), SessionCookie+"=") {
		t.Fatalf("no session cookie: %v", r.header)
	}
	me := res["me"].(map[string]any)
	if me["mustChangePassword"] != true || me["admin"].(map[string]any)["totpEnrolled"] != false {
		t.Fatalf("me = %v", me)
	}
	c.csrf = me["csrfToken"].(string)
	adminID := me["admin"].(map[string]any)["id"]
	c.mustStatus(c.do("POST", "/auth/password", map[string]any{"currentPassword": tp.Password, "newPassword": "Opt-in-secure-9"}), 204)
	const pw = "Opt-in-secure-9"

	// Turning it off or confirming before anything is set up.
	if r := c.do("POST", "/auth/totp/disable", map[string]any{"currentPassword": pw}); r.status != 409 || r.code(t) != "totp_not_enabled" {
		t.Fatalf("disable when off: %d %s", r.status, r.body)
	}
	if r := c.do("POST", "/auth/totp/confirm", map[string]any{"code": "123456"}); r.status != 409 || r.code(t) != "totp_setup_not_started" {
		t.Fatalf("confirm before setup: %d %s", r.status, r.body)
	}
	// The self-service endpoints need a session and the CSRF token.
	anon := e.newClient()
	if r := anon.do("POST", "/auth/totp/setup", nil); r.status != 401 {
		t.Fatalf("setup without session: %d %s", r.status, r.body)
	}
	saved := c.csrf
	c.csrf = ""
	if r := c.do("POST", "/auth/totp/setup", nil); r.status != 403 || r.code(t) != "csrf_failed" {
		t.Fatalf("setup without csrf: %d %s", r.status, r.body)
	}
	c.csrf = saved

	// Turn it on: a wrong code keeps the session (422), the right one enables.
	en := c.mustStatus(c.do("POST", "/auth/totp/setup", nil), 200)
	secret := en["secret"].(string)
	if !strings.HasPrefix(en["otpauthUrl"].(string), "otpauth://totp/") {
		t.Fatalf("otpauthUrl = %v", en["otpauthUrl"])
	}
	if r := c.do("POST", "/auth/totp/confirm", map[string]any{"code": "000000"}); r.status != 422 || r.code(t) != "invalid_code" {
		t.Fatalf("wrong code: %d %s", r.status, r.body)
	}
	c.mustStatus(c.do("GET", "/auth/me", nil), 200) // still logged in
	e.clock.Advance(31 * time.Second)
	code, _ := iam.TOTPCode(secret, iam.TOTPStep(e.clock.Now()))
	c.mustStatus(c.do("POST", "/auth/totp/confirm", map[string]any{"code": code}), 204)
	if me := c.mustStatus(c.do("GET", "/auth/me", nil), 200); me["admin"].(map[string]any)["totpEnrolled"] != true {
		t.Fatalf("after confirm: %v", me)
	}
	if r := c.do("POST", "/auth/totp/setup", nil); r.status != 409 || r.code(t) != "totp_already_enabled" {
		t.Fatalf("setup when on: %d %s", r.status, r.body)
	}

	// From now on login asks for the code.
	c2 := e.newClient()
	ch := c2.mustStatus(c2.do("POST", "/auth/login", map[string]any{"identifier": "opt@example.com", "password": pw}), 200)
	if ch["next"] != "totp_verify" || ch["me"] != nil {
		t.Fatalf("login with totp on = %v", ch)
	}
	e.clock.Advance(31 * time.Second)
	code, _ = iam.TOTPCode(secret, iam.TOTPStep(e.clock.Now()))
	c2.mustStatus(c2.do("POST", "/auth/totp/verify", map[string]any{"challengeId": ch["challengeId"], "code": code}), 200)

	// Turning it off needs the password, and is refused while settings make
	// it mandatory.
	if r := c.do("POST", "/auth/totp/disable", map[string]any{"currentPassword": "not-my-password-1"}); r.status != 422 || r.code(t) != "invalid_current_password" {
		t.Fatalf("disable with wrong password: %d %s", r.status, r.body)
	}
	e.requireTOTP(true)
	if r := c.do("POST", "/auth/totp/disable", map[string]any{"currentPassword": pw}); r.status != 409 || r.code(t) != "totp_required" {
		t.Fatalf("disable while required: %d %s", r.status, r.body)
	}
	e.requireTOTP(false)
	c.mustStatus(c.do("POST", "/auth/totp/disable", map[string]any{"currentPassword": pw}), 204)
	c3 := e.newClient()
	if res := c3.mustStatus(c3.do("POST", "/auth/login", map[string]any{"identifier": "opt@example.com", "password": pw}), 200); res["next"] != "done" {
		t.Fatalf("login after disable = %v", res)
	}

	// The setting forces enrollment at the next login for admins without it.
	e.requireTOTP(true)
	c4 := e.newClient()
	if res := c4.mustStatus(c4.do("POST", "/auth/login", map[string]any{"identifier": "opt@example.com", "password": pw}), 200); res["next"] != "totp_enroll" {
		t.Fatalf("login with totp required = %v", res)
	}
	e.requireTOTP(false)

	// The setting round-trips through the settings API.
	st := c.mustStatus(c.do("GET", "/settings", nil), 200)
	st["requireAdminTotp"] = true
	if put := c.mustStatus(c.do("PUT", "/settings", st), 200); put["requireAdminTotp"] != true {
		t.Fatalf("settings put = %v", put)
	}
	st["requireAdminTotp"] = false
	c.mustStatus(c.do("PUT", "/settings", st), 200)

	// Each change is in the audit log.
	var n int
	if err := e.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM audit_logs
		WHERE action IN ('admin.totp_enable', 'admin.totp_disable') AND entity_id = $1`, adminID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("%d totp audit entries, want 2", n)
	}
}
