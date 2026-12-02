package adminapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"tekmapayamak/internal/iam"
)

func TestLoginFlowEndToEnd(t *testing.T) {
	e := newTestEnv(t)
	e.requireTOTP(true) // the mandatory-TOTP flow: enroll at first login
	a, tp, err := e.srv.iam.CreateAdmin(context.Background(), iam.CreateAdminInput{Name: "Root", Email: "root@example.com", Roles: []iam.Role{iam.RoleSuperAdmin}}, "")
	if err != nil {
		t.Fatal(err)
	}
	c := e.newClient()

	// No session yet.
	if r := c.do("GET", "/auth/me", nil); r.status != 401 || r.code(t) != "unauthorized" {
		t.Fatalf("me without session: %d %s", r.status, r.body)
	}
	// Wrong password and unknown account look the same.
	for _, id := range []string{"root@example.com", "nobody@example.com"} {
		r := c.do("POST", "/auth/login", map[string]any{"identifier": id, "password": "wrong-password-1"})
		if r.status != 401 || r.code(t) != "invalid_credentials" {
			t.Fatalf("%s: %d %s", id, r.status, r.body)
		}
	}

	ch := c.mustStatus(c.do("POST", "/auth/login", map[string]any{"identifier": "ROOT@example.com", "password": tp.Password}), 200)
	if ch["next"] != "totp_enroll" {
		t.Fatalf("next = %v", ch["next"])
	}
	cid := ch["challengeId"].(string)
	// Verify before enrolling: no pending secret → invalid_code.
	if r := c.do("POST", "/auth/totp/verify", map[string]any{"challengeId": cid, "code": "123456"}); r.status != 401 || r.code(t) != "invalid_code" {
		t.Fatalf("verify before enroll: %d %s", r.status, r.body)
	}
	en := c.mustStatus(c.do("POST", "/auth/totp/enroll", map[string]any{"challengeId": cid}), 200)
	secret := en["secret"].(string)
	if !strings.HasPrefix(en["otpauthUrl"].(string), "otpauth://totp/") {
		t.Fatalf("otpauthUrl = %v", en["otpauthUrl"])
	}
	// Malformed code fails schema validation.
	if r := c.do("POST", "/auth/totp/verify", map[string]any{"challengeId": cid, "code": "12ab56"}); r.status != 422 {
		t.Fatalf("bad code pattern: %d %s", r.status, r.body)
	}
	e.clock.Advance(31 * time.Second)
	code, _ := iam.TOTPCode(secret, iam.TOTPStep(e.clock.Now()))
	r := c.do("POST", "/auth/totp/verify", map[string]any{"challengeId": cid, "code": code})
	me := c.mustStatus(r, 200)
	if me["mustChangePassword"] != true {
		t.Fatalf("mustChangePassword = %v", me["mustChangePassword"])
	}
	cookie := r.header.Get("Set-Cookie")
	for _, want := range []string{SessionCookie + "=", "HttpOnly", "SameSite=Strict", "Path=/admin/v1"} {
		if !strings.Contains(cookie, want) {
			t.Fatalf("cookie %q lacks %q", cookie, want)
		}
	}
	// The challenge is single use.
	if r := c.do("POST", "/auth/totp/verify", map[string]any{"challengeId": cid, "code": code}); r.status != 401 || r.code(t) != "challenge_expired" {
		t.Fatalf("challenge reuse: %d %s", r.status, r.body)
	}
	c.csrf = me["csrfToken"].(string)

	// Temporary password: everything outside /auth is blocked.
	if r := c.do("GET", "/admins", nil); r.status != 403 || r.code(t) != "password_change_required" {
		t.Fatalf("admins before change: %d %s", r.status, r.body)
	}
	// CSRF is enforced on non-GET requests.
	saved := c.csrf
	c.csrf = ""
	if r := c.do("POST", "/auth/password", map[string]any{"currentPassword": tp.Password, "newPassword": "N3w-secure-pass"}); r.status != 403 || r.code(t) != "csrf_failed" {
		t.Fatalf("no csrf: %d %s", r.status, r.body)
	}
	c.csrf = saved
	if r := c.do("POST", "/auth/password", map[string]any{"currentPassword": "nope-nope-nope1", "newPassword": "N3w-secure-pass"}); r.status != 422 || r.code(t) != "invalid_current_password" {
		t.Fatalf("wrong current: %d %s", r.status, r.body)
	}
	if r := c.do("POST", "/auth/password", map[string]any{"currentPassword": tp.Password, "newPassword": "aaaaaaaaaaaaaaaa"}); r.status != 422 || r.code(t) != "weak_password" {
		t.Fatalf("weak: %d %s", r.status, r.body)
	}
	if r := c.do("POST", "/auth/password", map[string]any{"currentPassword": tp.Password, "newPassword": tp.Password}); r.status != 422 || r.code(t) != "password_reused" {
		t.Fatalf("reused: %d %s", r.status, r.body)
	}
	c.mustStatus(c.do("POST", "/auth/password", map[string]any{"currentPassword": tp.Password, "newPassword": "N3w-secure-pass"}), 204)

	me = c.mustStatus(c.do("GET", "/auth/me", nil), 200)
	if me["mustChangePassword"] != false || me["admin"].(map[string]any)["id"] != a.ID {
		t.Fatalf("me after change: %v", me)
	}
	if perms := me["permissions"].([]any); len(perms) != len(iam.AllPermissions()) {
		t.Fatalf("super admin has %d permissions", len(perms))
	}
	c.mustStatus(c.do("GET", "/admins", nil), 200)

	// Second login with the new password goes straight to totp_verify.
	c2 := e.newClient()
	c2.login("root@example.com", "N3w-secure-pass", secret)
	me2 := c2.mustStatus(c2.do("GET", "/auth/me", nil), 200)
	if me2["mustChangePassword"] != false {
		t.Fatal("second session must not require a password change")
	}

	c.mustStatus(c.do("POST", "/auth/logout", nil), 204)
	if r := c.do("GET", "/auth/me", nil); r.status != 401 {
		t.Fatalf("me after logout: %d", r.status)
	}
	c2.mustStatus(c2.do("GET", "/auth/me", nil), 200)
}

func TestLoginLockoutAndRateLimit(t *testing.T) {
	e := newTestEnv(t)
	u := e.bootstrapAdmin("lock@example.com")
	c := e.newClient()
	for i := range 5 {
		r := c.do("POST", "/auth/login", map[string]any{"identifier": u.email, "password": "wrong-password-x"})
		if r.status != 401 {
			t.Fatalf("attempt %d: %d %s", i, r.status, r.body)
		}
	}
	r := c.do("POST", "/auth/login", map[string]any{"identifier": u.email, "password": u.password})
	if r.status != http.StatusTooManyRequests || r.code(t) != "too_many_attempts" || r.header.Get("Retry-After") == "" {
		t.Fatalf("locked: %d %v %s", r.status, r.header, r.body)
	}
	// The admin list shows the lock; an admin unlocks it.
	other := e.bootstrapAdmin("unlocker@example.com")
	a := other.mustStatus(other.do("GET", "/admins/"+u.id, nil), 200)
	if a["status"] != "locked" {
		t.Fatalf("status = %v", a["status"])
	}
	other.mustStatus(other.do("PATCH", "/admins/"+u.id, map[string]any{"status": "active"}), 200)
	// The database is the source of truth: the unlock applies at once.
	u2 := e.newClient()
	u2.login(u.email, u.password, u.totp)

	// Unknown identifiers are throttled the same way.
	for range 5 {
		c.do("POST", "/auth/login", map[string]any{"identifier": "ghost@example.com", "password": "wrong-password-x"})
	}
	if r := c.do("POST", "/auth/login", map[string]any{"identifier": "ghost@example.com", "password": "wrong-password-x"}); r.status != 429 {
		t.Fatalf("ghost: %d", r.status)
	}
}

func TestTOTPWrongCodeAndReplay(t *testing.T) {
	e := newTestEnv(t)
	e.requireTOTP(true)
	u := e.bootstrapAdmin("totp@example.com")
	c := e.newClient()
	ch := c.mustStatus(c.do("POST", "/auth/login", map[string]any{"identifier": u.email, "password": u.password}), 200)
	if ch["next"] != "totp_verify" {
		t.Fatalf("next = %v", ch["next"])
	}
	cid := ch["challengeId"].(string)
	if r := c.do("POST", "/auth/totp/enroll", map[string]any{"challengeId": cid}); r.status != 409 || r.code(t) != "enrollment_not_required" {
		t.Fatalf("enroll on verify challenge: %d %s", r.status, r.body)
	}
	if r := c.do("POST", "/auth/totp/verify", map[string]any{"challengeId": cid, "code": "000000"}); r.status != 401 || r.code(t) != "invalid_code" {
		t.Fatalf("wrong code: %d %s", r.status, r.body)
	}
	// The code used by the last login (same step) is refused as a replay.
	code, _ := iam.TOTPCode(u.totp, iam.TOTPStep(e.clock.Now()))
	if r := c.do("POST", "/auth/totp/verify", map[string]any{"challengeId": cid, "code": code}); r.status != 401 {
		t.Fatalf("replayed code accepted: %d", r.status)
	}
	if r := c.do("POST", "/auth/totp/verify", map[string]any{"challengeId": "nope", "code": "123456"}); r.status != 401 || r.code(t) != "challenge_expired" {
		t.Fatalf("unknown challenge: %d %s", r.status, r.body)
	}
	// Expired challenge.
	ch = c.mustStatus(c.do("POST", "/auth/login", map[string]any{"identifier": u.email, "password": u.password}), 200)
	e.clock.Advance(6 * time.Minute)
	code, _ = iam.TOTPCode(u.totp, iam.TOTPStep(e.clock.Now()))
	if r := c.do("POST", "/auth/totp/verify", map[string]any{"challengeId": ch["challengeId"], "code": code}); r.status != 401 || r.code(t) != "challenge_expired" {
		t.Fatalf("expired challenge: %d %s", r.status, r.body)
	}
}

func TestTemporaryPasswordExpires(t *testing.T) {
	e := newTestEnv(t)
	_, tp, err := e.srv.iam.CreateAdmin(context.Background(), iam.CreateAdminInput{Name: "Late", Email: "late@example.com", Roles: []iam.Role{iam.RoleSupport}}, "")
	if err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(73 * time.Hour)
	c := e.newClient()
	if r := c.do("POST", "/auth/login", map[string]any{"identifier": "late@example.com", "password": tp.Password}); r.status != 401 || r.code(t) != "temporary_password_expired" {
		t.Fatalf("%d %s", r.status, r.body)
	}
}

func TestAdminManagement(t *testing.T) {
	e := newTestEnv(t)
	root := e.bootstrapAdmin("root@example.com")

	// Validation.
	if r := root.do("POST", "/admins", map[string]any{"name": "X", "email": "x@example.com", "roles": []string{"finance"}, "bogus": 1}); r.status != 400 || r.code(t) != "invalid_json" {
		t.Fatalf("unknown field: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/admins", map[string]any{"email": "x@example.com", "roles": []string{"finance"}}); r.status != 422 {
		t.Fatalf("missing name: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/admins", map[string]any{"name": "Xy", "email": "not-an-email", "roles": []string{"finance"}}); r.status != 422 {
		t.Fatalf("bad email: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/admins", map[string]any{"name": "Xy", "email": "x@example.com", "roles": []string{"king"}}); r.status != 422 {
		t.Fatalf("bad role: %d %s", r.status, r.body)
	}
	if r := root.do("POST", "/admins", "{not json"); r.status != 400 || r.code(t) != "invalid_json" {
		t.Fatalf("malformed: %d %s", r.status, r.body)
	}

	created := root.mustStatus(root.do("POST", "/admins", map[string]any{"name": "Fin", "email": "fin@example.com", "mobile": "0912 123 4567", "roles": []string{"finance"}}), 201)
	fin := created["admin"].(map[string]any)
	if fin["mobile"] != "989121234567" || fin["mustChangePassword"] != true || fin["totpEnrolled"] != false {
		t.Fatalf("created admin: %v", fin)
	}
	if r := root.do("POST", "/admins", map[string]any{"name": "Dup", "email": "FIN@example.com", "roles": []string{"finance"}}); r.status != 409 || r.code(t) != "admin_exists" {
		t.Fatalf("duplicate: %d %s", r.status, r.body)
	}
	finID := fin["id"].(string)
	finUser := e.loginAndSetPassword(finID, "fin@example.com", created["temporaryPassword"].(string))

	// Finance cannot manage admins.
	if r := finUser.do("GET", "/admins", nil); r.status != 403 || r.code(t) != "forbidden" || !strings.Contains(r.json(t)["detail"].(string), "admins.read") {
		t.Fatalf("finance listing admins: %d %s", r.status, r.body)
	}

	list := root.mustStatus(root.do("GET", "/admins?limit=1", nil), 200)
	if len(list["items"].([]any)) != 1 || list["nextCursor"] == nil {
		t.Fatalf("page 1: %v", list)
	}
	list2 := root.mustStatus(root.do("GET", "/admins?limit=1&cursor="+pathEsc(list["nextCursor"].(string)), nil), 200)
	if len(list2["items"].([]any)) != 1 {
		t.Fatalf("page 2: %v", list2)
	}
	if r := root.do("GET", "/admins?limit=500", nil); r.status != 400 {
		t.Fatalf("limit 500: %d", r.status)
	}
	if r := root.do("GET", "/admins?cursor=@@@", nil); r.status != 400 {
		t.Fatalf("bad cursor: %d", r.status)
	}
	search := root.mustStatus(root.do("GET", "/admins?q=fin", nil), 200)
	if len(search["items"].([]any)) != 1 {
		t.Fatalf("search: %v", search)
	}
	if r := root.do("GET", "/admins/not-a-uuid", nil); r.status != 400 {
		t.Fatalf("bad id: %d", r.status)
	}
	if r := root.do("GET", "/admins/01900000-0000-7000-8000-000000000000", nil); r.status != 404 {
		t.Fatalf("unknown id: %d", r.status)
	}

	// Self changes are refused.
	if r := root.do("PATCH", "/admins/"+root.id, map[string]any{"roles": []string{"finance"}}); r.status != 409 || r.code(t) != "self_change_forbidden" {
		t.Fatalf("self roles: %d %s", r.status, r.body)
	}
	if r := root.do("PATCH", "/admins/"+root.id, map[string]any{"status": "disabled"}); r.status != 409 {
		t.Fatalf("self disable: %d", r.status)
	}
	if r := root.do("POST", "/admins/"+root.id+"/reset-password", nil); r.status != 409 {
		t.Fatalf("self reset: %d", r.status)
	}
	if r := root.do("POST", "/admins/"+root.id+"/reset-totp", nil); r.status != 409 {
		t.Fatalf("self totp reset: %d", r.status)
	}

	// Patch: clear mobile, change roles (revokes the target's sessions).
	upd := root.mustStatus(root.do("PATCH", "/admins/"+finID, map[string]any{"mobile": nil, "roles": []string{"finance", "read_only"}, "name": "Finance Two"}), 200)
	if upd["mobile"] != nil || upd["name"] != "Finance Two" || len(upd["roles"].([]any)) != 2 {
		t.Fatalf("patched: %v", upd)
	}
	if r := finUser.do("GET", "/auth/me", nil); r.status != 401 {
		t.Fatalf("session survived role change: %d", r.status)
	}

	// Reset password → temporary password, mustChangePassword, sessions revoked.
	rp := root.mustStatus(root.do("POST", "/admins/"+finID+"/reset-password", nil), 200)
	if rp["temporaryPassword"] == "" || rp["expiresAt"] == nil {
		t.Fatalf("reset: %v", rp)
	}
	fc := e.newClient()
	fc.login("fin@example.com", rp["temporaryPassword"].(string), finUser.totp)
	if r := fc.do("GET", "/tenants", nil); r.status != 403 || r.code(t) != "password_change_required" {
		t.Fatalf("after reset: %d %s", r.status, r.body)
	}

	// Reset TOTP → two-step verification is off: the next login needs only
	// the password (requireAdminTotp is off).
	root.mustStatus(root.do("POST", "/admins/"+finID+"/reset-totp", nil), 204)
	if r := fc.do("GET", "/auth/me", nil); r.status != 401 {
		t.Fatalf("session survived totp reset: %d", r.status)
	}
	ch := fc.mustStatus(fc.do("POST", "/auth/login", map[string]any{"identifier": "fin@example.com", "password": rp["temporaryPassword"]}), 200)
	if ch["next"] != "done" {
		t.Fatalf("after totp reset next = %v", ch["next"])
	}

	// Disable → login refused like a wrong password.
	root.mustStatus(root.do("PATCH", "/admins/"+finID, map[string]any{"status": "disabled"}), 200)
	if r := fc.do("POST", "/auth/login", map[string]any{"identifier": "fin@example.com", "password": rp["temporaryPassword"]}); r.status != 401 || r.code(t) != "invalid_credentials" {
		t.Fatalf("disabled login: %d %s", r.status, r.body)
	}

	roles := root.mustStatus(root.do("GET", "/roles", nil), 200)
	if n := len(roles["items"].([]any)); n != 6 {
		t.Fatalf("%d roles", n)
	}

	logs := root.mustStatus(root.do("GET", "/audit-logs?entityType=admin&entityId="+finID, nil), 200)
	actions := map[string]bool{}
	for _, it := range logs["items"].([]any) {
		actions[it.(map[string]any)["action"].(string)] = true
	}
	for _, want := range []string{"admin.create", "admin.update", "admin.reset_password", "admin.reset_totp", "auth.login"} {
		if !actions[want] {
			t.Errorf("audit lacks %s (have %v)", want, actions)
		}
	}
	all := root.mustStatus(root.do("GET", "/audit-logs?limit=2&actorId="+root.id+"&action=admin.update&from=2000-01-01T00:00:00Z", nil), 200)
	if len(all["items"].([]any)) == 0 {
		t.Fatalf("filtered audit: %v", all)
	}
}
