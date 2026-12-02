package portalapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"tekmapayamak/internal/customers"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/tenant"
)

// authPassword is the password every auth test user signs up with (the
// harness's signup uses it too).
const authPassword = "Strong-Pass-1404!"

// authStartCode starts a one-time code for mobile and returns the
// challenge id and the code from the dev outbox.
func (e *portalEnv) authStartCode(mobile, purpose string) (string, string) {
	e.t.Helper()
	c := e.newClient()
	ch := c.must(c.do(http.MethodPost, "/auth/otp", map[string]any{"mobile": mobile, "purpose": purpose}), http.StatusAccepted)
	if ch["codeLength"] != float64(5) || ch["expiresInSeconds"] != float64(120) || ch["resendInSeconds"] != float64(60) {
		e.t.Fatalf("challenge = %v", ch)
	}
	return ch["challengeId"].(string), e.outboxCode(mobile)
}

// authLogin logs in with a password and returns the client.
func (e *portalEnv) authLogin(mobile, password string) *portalClient {
	e.t.Helper()
	c := e.newClient()
	res := c.must(c.do(http.MethodPost, "/auth/login", map[string]any{"mobile": mobile, "password": password}), http.StatusOK)
	if res["next"] != "done" {
		e.t.Fatalf("login next = %v", res["next"])
	}
	c.remember(res["me"].(map[string]any))
	return c
}

func authCode(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	code, err := iam.TOTPCode(secret, iam.TOTPStep(at))
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func TestAuthSignupMeLogout(t *testing.T) {
	env := newPortalEnv(t)
	c := env.signup("0912 100 0001", "زهرا احمدی", "individual")

	me := c.must(c.do(http.MethodGet, "/auth/me", nil), http.StatusOK)
	user := me["user"].(map[string]any)
	if user["mobile"] != "989121000001" || user["name"] != "زهرا احمدی" || user["totpEnabled"] != false || user["email"] != nil {
		t.Fatalf("user = %v", user)
	}
	acc := me["account"].(map[string]any)
	if acc["status"] != "pending_kyc" || acc["kycLevel"] != float64(0) || acc["kycStatus"] != "not_submitted" ||
		acc["canSend"] != false || acc["name"] != "زهرا احمدی" || acc["type"] != "individual" || acc["legalName"] != nil {
		t.Fatalf("account = %v", acc)
	}
	if me["role"] != "owner" || len(me["permissions"].([]any)) != 14 || me["csrfToken"] == "" {
		t.Fatalf("role %v permissions %v", me["role"], me["permissions"])
	}
	if ms := listOf(me, "accounts"); len(ms) != 1 || ms[0]["role"] != "owner" || ms[0]["accountId"] != acc["id"] {
		t.Fatalf("accounts = %v", ms)
	}

	// Non-GET requests need the CSRF token.
	csrf := c.csrf
	c.csrf = ""
	if r := c.do(http.MethodPost, "/auth/logout", nil); r.status != http.StatusForbidden || r.code() != "csrf_failed" {
		t.Fatalf("logout without csrf: %d %s", r.status, r.body)
	}
	c.csrf = csrf
	r := c.do(http.MethodPost, "/auth/logout", nil)
	c.must(r, http.StatusNoContent)
	if !strings.Contains(r.header.Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("logout cookie = %q", r.header.Get("Set-Cookie"))
	}
	if r := c.do(http.MethodGet, "/auth/me", nil); r.status != http.StatusUnauthorized {
		t.Fatalf("me after logout: %d", r.status)
	}

	// A company account with its own name.
	co := env.signup("09121000002", "Reza", "company")
	if co.me["account"].(map[string]any)["type"] != "company" {
		t.Fatalf("company = %v", co.me["account"])
	}
	cl := env.newClient()
	ch, code := env.authStartCode("09121000003", "signup")
	me = cl.must(cl.do(http.MethodPost, "/auth/signup", map[string]any{"challengeId": ch, "code": code, "name": "Sara",
		"password": authPassword, "accountType": "company", "accountName": "Tekma Co", "acceptTerms": true}), http.StatusCreated)
	if me["account"].(map[string]any)["name"] != "Tekma Co" {
		t.Fatalf("account name = %v", me["account"])
	}
}

func TestAuthSignupErrors(t *testing.T) {
	env := newPortalEnv(t)
	// A user that signed up earlier (directly, so its mobile has no code yet).
	if _, err := env.app.Customers().Users.Signup(context.Background(), customers.SignupInput{Mobile: "09121000010", Name: "Ali",
		Password: authPassword, AccountType: tenant.TypeIndividual}); err != nil {
		t.Fatal(err)
	}
	c := env.newClient()
	body := func(ch, code string) map[string]any {
		return map[string]any{"challengeId": ch, "code": code, "name": "Ali", "password": authPassword,
			"accountType": "individual", "acceptTerms": true}
	}

	// The mobile already has a user (the code is still needed first).
	ch, code := env.authStartCode("09121000010", "signup")
	if r := c.do(http.MethodPost, "/auth/signup", body(ch, code)); r.status != http.StatusConflict || r.code() != "mobile_registered" {
		t.Fatalf("registered: %d %s", r.status, r.body)
	}
	// A second code within a minute is refused.
	if r := c.do(http.MethodPost, "/auth/otp", map[string]any{"mobile": "09121000010", "purpose": "signup"}); r.status != http.StatusTooManyRequests ||
		r.code() != "rate_limited" || r.header.Get("Retry-After") == "" {
		t.Fatalf("resend: %d %s", r.status, r.body)
	}
	// A landline is not a mobile.
	if r := c.do(http.MethodPost, "/auth/otp", map[string]any{"mobile": "02188776655", "purpose": "signup"}); r.status != http.StatusUnprocessableEntity ||
		r.code() != "invalid_mobile" {
		t.Fatalf("landline: %d %s", r.status, r.body)
	}

	// Wrong code, weak password (checked before the code is used), then
	// the challenge locks after 5 wrong codes.
	ch, code = env.authStartCode("09121000011", "signup")
	wrong := "00000"
	if code == wrong {
		wrong = "11111"
	}
	weak := body(ch, code)
	weak["password"] = "abcdefgh"
	if r := c.do(http.MethodPost, "/auth/signup", weak); r.status != http.StatusUnprocessableEntity || r.code() != "weak_password" {
		t.Fatalf("weak: %d %s", r.status, r.body)
	}
	for i := range 5 {
		if r := c.do(http.MethodPost, "/auth/signup", body(ch, wrong)); r.status != http.StatusUnauthorized || r.code() != "invalid_code" {
			t.Fatalf("wrong code %d: %d %s", i, r.status, r.body)
		}
	}
	if r := c.do(http.MethodPost, "/auth/signup", body(ch, code)); r.status != http.StatusTooManyRequests || r.code() != "too_many_attempts" {
		t.Fatalf("locked challenge: %d %s", r.status, r.body)
	}
	// A login code does not sign up.
	if r := c.do(http.MethodPost, "/auth/signup", body("0193a1b2-c3d4-4e5f-8a9b-0c1d2e3f4a5b", "12345")); r.status != http.StatusUnauthorized ||
		r.code() != "challenge_expired" {
		t.Fatalf("unknown challenge: %d %s", r.status, r.body)
	}
	// Terms must be accepted (spec validation).
	nt := body(ch, code)
	nt["acceptTerms"] = false
	if r := c.do(http.MethodPost, "/auth/signup", nt); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("terms: %d %s", r.status, r.body)
	}
}

func TestAuthLogin(t *testing.T) {
	env := newPortalEnv(t)
	owner := env.signup("09121000020", "Owner", "individual")
	env.signup("09121000021", "Locked", "individual")

	// Password login: wrong password and unknown mobile look the same.
	c := env.newClient()
	for _, m := range []string{"09121000020", "09129999999", "not-a-mobile"} {
		if r := c.do(http.MethodPost, "/auth/login", map[string]any{"mobile": m, "password": "Wrong-pass-1"}); r.status != http.StatusUnauthorized ||
			r.code() != "invalid_credentials" {
			t.Fatalf("login %s: %d %s", m, r.status, r.body)
		}
	}
	res := c.must(c.do(http.MethodPost, "/auth/login", map[string]any{"mobile": "+98 912 100 0020", "password": authPassword,
		"remember": true}), http.StatusOK)
	if res["next"] != "done" || res["me"].(map[string]any)["account"].(map[string]any)["id"] != owner.tenantID() {
		t.Fatalf("login = %v", res)
	}
	if ck := c.lastCookie(t); ck == nil || ck.Expires.IsZero() || !ck.HttpOnly || ck.SameSite != http.SameSiteStrictMode {
		t.Fatalf("remember cookie = %+v", ck)
	}

	// Five failures lock the user for 15 minutes (429), even with the
	// right password.
	for i := range 5 {
		if r := c.do(http.MethodPost, "/auth/login", map[string]any{"mobile": "09121000021", "password": "Wrong-pass-1"}); r.status != http.StatusUnauthorized {
			t.Fatalf("failure %d: %d %s", i, r.status, r.body)
		}
	}
	r := c.do(http.MethodPost, "/auth/login", map[string]any{"mobile": "09121000021", "password": authPassword})
	if r.status != http.StatusTooManyRequests || r.code() != "too_many_attempts" || r.header.Get("Retry-After") == "" {
		t.Fatalf("locked: %d %s", r.status, r.body)
	}
	// A login code proves the phone and opens the session anyway.
	ch, code := env.authStartCode("09121000021", "login")
	lc := env.newClient()
	res = lc.must(lc.do(http.MethodPost, "/auth/login/otp", map[string]any{"challengeId": ch, "code": code}), http.StatusOK)
	if res["next"] != "done" {
		t.Fatalf("otp login = %v", res)
	}
	lc.remember(res["me"].(map[string]any))
	lc.must(lc.do(http.MethodGet, "/auth/me", nil), http.StatusOK)

	// An unknown mobile gets a challenge too, but no code was sent and
	// none verifies.
	uc := env.newClient()
	ch2 := uc.must(uc.do(http.MethodPost, "/auth/otp", map[string]any{"mobile": "09121000029", "purpose": "login"}), http.StatusAccepted)
	if r := uc.do(http.MethodGet, "/_dev/outbox?mobile=09121000029", nil); len(listOf(r.json(t), "items")) != 0 {
		t.Fatalf("outbox of an unknown mobile: %s", r.body)
	}
	if r := uc.do(http.MethodPost, "/auth/login/otp", map[string]any{"challengeId": ch2["challengeId"], "code": "12345"}); r.status != http.StatusUnauthorized ||
		r.code() != "invalid_code" {
		t.Fatalf("unknown mobile otp: %d %s", r.status, r.body)
	}
	// A signup code does not log in.
	sch, scode := env.authStartCode("09121000028", "signup")
	if r := uc.do(http.MethodPost, "/auth/login/otp", map[string]any{"challengeId": sch, "code": scode}); r.status != http.StatusUnauthorized ||
		r.code() != "challenge_expired" {
		t.Fatalf("signup code as login: %d %s", r.status, r.body)
	}
}

func TestAuthTwoStep(t *testing.T) {
	env := newPortalEnv(t)
	c := env.signup("09121000030", "Two Step", "individual")

	if r := c.do(http.MethodPost, "/auth/totp/confirm", map[string]any{"code": "123456"}); r.status != http.StatusConflict || r.code() != "no_pending_totp" {
		t.Fatalf("confirm before setup: %d %s", r.status, r.body)
	}
	setup := c.must(c.do(http.MethodPost, "/auth/totp/setup", nil), http.StatusOK)
	secret := setup["secret"].(string)
	if !strings.HasPrefix(setup["otpauthUrl"].(string), "otpauth://totp/") {
		t.Fatalf("setup = %v", setup)
	}
	if r := c.do(http.MethodPost, "/auth/totp/confirm", map[string]any{"code": "000000"}); r.status != http.StatusUnprocessableEntity ||
		r.code() != "invalid_code" {
		t.Fatalf("wrong confirm: %d %s", r.status, r.body)
	}
	// The previous step's code (one step of skew) turns it on, so the
	// current step's code is still unused for the login below.
	c.must(c.do(http.MethodPost, "/auth/totp/confirm", map[string]any{"code": authCode(t, secret, time.Now().Add(-30*time.Second))}),
		http.StatusNoContent)
	if r := c.do(http.MethodPost, "/auth/totp/setup", nil); r.status != http.StatusConflict || r.code() != "totp_enabled" {
		t.Fatalf("setup when on: %d %s", r.status, r.body)
	}

	// Password login now asks for the code.
	lc := env.newClient()
	res := lc.must(lc.do(http.MethodPost, "/auth/login", map[string]any{"mobile": "09121000030", "password": authPassword}), http.StatusOK)
	if res["next"] != "totp" || res["challengeId"] == nil || res["me"] != nil {
		t.Fatalf("login = %v", res)
	}
	if r := lc.do(http.MethodPost, "/auth/login/totp", map[string]any{"challengeId": res["challengeId"], "code": "000000"}); r.status != http.StatusUnauthorized ||
		r.code() != "invalid_code" {
		t.Fatalf("wrong totp: %d %s", r.status, r.body)
	}
	me := lc.must(lc.do(http.MethodPost, "/auth/login/totp", map[string]any{"challengeId": res["challengeId"],
		"code": authCode(t, secret, time.Now().Add(30*time.Second))}), http.StatusOK)
	if me["user"].(map[string]any)["totpEnabled"] != true {
		t.Fatalf("me = %v", me)
	}
	lc.remember(me)
	// A used challenge is gone.
	if r := lc.do(http.MethodPost, "/auth/login/totp", map[string]any{"challengeId": res["challengeId"], "code": "000000"}); r.status != http.StatusUnauthorized ||
		r.code() != "challenge_expired" {
		t.Fatalf("reused challenge: %d %s", r.status, r.body)
	}
	// A login code also asks for the second step.
	ch, code := env.authStartCode("09121000030", "login")
	oc := env.newClient()
	res = oc.must(oc.do(http.MethodPost, "/auth/login/otp", map[string]any{"challengeId": ch, "code": code}), http.StatusOK)
	if res["next"] != "totp" {
		t.Fatalf("otp login with totp = %v", res)
	}

	// Turning it off needs the password.
	if r := lc.do(http.MethodPost, "/auth/totp/disable", map[string]any{"password": "Wrong-pass-1"}); r.status != http.StatusUnauthorized ||
		r.code() != "invalid_credentials" {
		t.Fatalf("disable wrong password: %d %s", r.status, r.body)
	}
	lc.must(lc.do(http.MethodPost, "/auth/totp/disable", map[string]any{"password": authPassword}), http.StatusNoContent)
	if r := lc.do(http.MethodPost, "/auth/totp/disable", map[string]any{"password": authPassword}); r.status != http.StatusConflict ||
		r.code() != "totp_not_enabled" {
		t.Fatalf("disable when off: %d %s", r.status, r.body)
	}
	env.authLogin("09121000030", authPassword)
}

func TestAuthPasswords(t *testing.T) {
	env := newPortalEnv(t)
	first := env.signup("09121000040", "Pass", "individual")
	second := env.authLogin("09121000040", authPassword)

	// Change: wrong current password, weak new one, then success, which
	// ends the other sessions only.
	if r := first.do(http.MethodPost, "/auth/password", map[string]any{"currentPassword": "nope", "newPassword": "Another-Pass-1"}); r.status != http.StatusUnauthorized ||
		r.code() != "invalid_credentials" {
		t.Fatalf("wrong current: %d %s", r.status, r.body)
	}
	if r := first.do(http.MethodPost, "/auth/password", map[string]any{"currentPassword": authPassword, "newPassword": "aaaaaaaa"}); r.status != http.StatusUnprocessableEntity ||
		r.code() != "weak_password" {
		t.Fatalf("weak: %d %s", r.status, r.body)
	}
	first.must(first.do(http.MethodPost, "/auth/password", map[string]any{"currentPassword": authPassword, "newPassword": "Another-Pass-1"}),
		http.StatusNoContent)
	first.must(first.do(http.MethodGet, "/auth/me", nil), http.StatusOK)
	if r := second.do(http.MethodGet, "/auth/me", nil); r.status != http.StatusUnauthorized {
		t.Fatalf("other session after change: %d", r.status)
	}

	// Reset with a code ends every session; the new password works.
	ch, code := env.authStartCode("09121000040", "reset")
	c := env.newClient()
	if r := c.do(http.MethodPost, "/auth/password/reset", map[string]any{"challengeId": ch, "code": code, "newPassword": "12345678"}); r.status != http.StatusUnprocessableEntity ||
		r.code() != "weak_password" {
		t.Fatalf("weak reset: %d %s", r.status, r.body)
	}
	c.must(c.do(http.MethodPost, "/auth/password/reset", map[string]any{"challengeId": ch, "code": code, "newPassword": "Third-Pass-1404"}),
		http.StatusNoContent)
	if r := first.do(http.MethodGet, "/auth/me", nil); r.status != http.StatusUnauthorized {
		t.Fatalf("session after reset: %d", r.status)
	}
	if r := c.do(http.MethodPost, "/auth/password/reset", map[string]any{"challengeId": ch, "code": code, "newPassword": "Fourth-Pass-1404"}); r.status != http.StatusUnauthorized ||
		r.code() != "challenge_expired" {
		t.Fatalf("reused reset code: %d %s", r.status, r.body)
	}
	env.authLogin("09121000040", "Third-Pass-1404")
}

func TestAuthSessionsAndProfile(t *testing.T) {
	env := newPortalEnv(t)
	a := env.signup("09121000050", "Sessions", "individual")
	b := env.authLogin("09121000050", authPassword)
	other := env.signup("09121000051", "Other", "individual")

	list := listOf(a.must(a.do(http.MethodGet, "/auth/sessions", nil), http.StatusOK), "items")
	if len(list) != 2 {
		t.Fatalf("sessions = %v", list)
	}
	var otherSession string
	for _, s := range list {
		if s["current"] == false {
			otherSession = s["id"].(string)
		} else if s["ip"] != "127.0.0.1" {
			t.Fatalf("current session = %v", s)
		}
	}
	// Another user's session is not found.
	theirs := listOf(other.must(other.do(http.MethodGet, "/auth/sessions", nil), http.StatusOK), "items")[0]["id"].(string)
	if r := a.do(http.MethodDelete, "/auth/sessions/"+theirs, nil); r.status != http.StatusNotFound {
		t.Fatalf("revoke another user's session: %d", r.status)
	}
	a.must(a.do(http.MethodDelete, "/auth/sessions/"+otherSession, nil), http.StatusNoContent)
	if r := b.do(http.MethodGet, "/auth/me", nil); r.status != http.StatusUnauthorized {
		t.Fatalf("revoked session: %d", r.status)
	}
	// Switching to an account the user is not a member of: 404.
	if r := a.do(http.MethodPost, "/auth/switch-account", map[string]any{"accountId": other.tenantID()}); r.status != http.StatusNotFound {
		t.Fatalf("switch to a foreign account: %d %s", r.status, r.body)
	}
	a.must(a.do(http.MethodPost, "/auth/switch-account", map[string]any{"accountId": a.tenantID()}), http.StatusOK)

	// Profile: name and an email that is verified through the link.
	me := a.must(a.do(http.MethodPatch, "/auth/profile", map[string]any{"name": "New Name", "email": "user@Example.com"}), http.StatusOK)
	u := me["user"].(map[string]any)
	if u["name"] != "New Name" || u["email"] != "user@example.com" || u["emailVerified"] != false {
		t.Fatalf("profile = %v", u)
	}
	if r := a.do(http.MethodPost, "/auth/email/resend", nil); r.status != http.StatusTooManyRequests || r.code() != "rate_limited" {
		t.Fatalf("resend within a minute: %d %s", r.status, r.body)
	}
	token := authOutboxToken(t, env, "user@example.com")
	pub := env.newClient()
	if r := pub.do(http.MethodPost, "/auth/email/verify", map[string]any{"token": "unknown-token-123"}); r.status != http.StatusNotFound {
		t.Fatalf("unknown token: %d", r.status)
	}
	pub.must(pub.do(http.MethodPost, "/auth/email/verify", map[string]any{"token": token}), http.StatusNoContent)
	if r := pub.do(http.MethodPost, "/auth/email/verify", map[string]any{"token": token}); r.status != http.StatusGone || r.code() != "token_expired" {
		t.Fatalf("used token: %d %s", r.status, r.body)
	}
	me = a.must(a.do(http.MethodGet, "/auth/me", nil), http.StatusOK)
	if me["user"].(map[string]any)["emailVerified"] != true {
		t.Fatalf("not verified: %v", me["user"])
	}
	if r := a.do(http.MethodPost, "/auth/email/resend", nil); r.status != http.StatusConflict || r.code() != "email_verified" {
		t.Fatalf("resend verified: %d %s", r.status, r.body)
	}
	me = a.must(a.do(http.MethodPatch, "/auth/profile", map[string]any{"email": nil}), http.StatusOK)
	if me["user"].(map[string]any)["email"] != nil {
		t.Fatalf("email not removed: %v", me["user"])
	}
	if r := a.do(http.MethodPost, "/auth/email/resend", nil); r.status != http.StatusConflict || r.code() != "no_email" {
		t.Fatalf("resend without email: %d %s", r.status, r.body)
	}
}

// authOutboxToken returns the verification token of the latest email to
// address in the dev outbox.
func authOutboxToken(t *testing.T, env *portalEnv, address string) string {
	t.Helper()
	c := env.newClient()
	items := listOf(c.must(c.do(http.MethodGet, "/_dev/outbox?email="+address, nil), http.StatusOK), "items")
	if len(items) == 0 {
		t.Fatalf("no email to %s", address)
	}
	body := items[0]["body"].(string)
	_, rest, ok := strings.Cut(body, "token=")
	if !ok {
		t.Fatalf("no link in %q", body)
	}
	tok, _, _ := strings.Cut(rest, "\n")
	return strings.TrimSpace(tok)
}

// lastCookie returns the portal session cookie the jar holds.
func (c *portalClient) lastCookie(t *testing.T) *http.Cookie {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, c.env.http.URL+basePath+"/auth/me", nil)
	res, err := c.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	for _, ck := range res.Cookies() {
		if ck.Name == SessionCookie {
			return ck
		}
	}
	return nil
}
