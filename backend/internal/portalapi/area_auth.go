package portalapi

// The auth area: the auth, account, team, notifications and developers
// operations (identity agent). Handlers live in auth_*.go; this file holds
// the area, its constructor, error mapping and the Me view.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/oapi-codegen/nullable"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/customers"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/portalapi/portalgen"
	"tekmapayamak/internal/tenant"
	"tekmapayamak/internal/webhooks"
)

// authArea holds the services of the auth, account, team, notifications
// and developers operations.
type authArea struct {
	users   *customers.Service
	notify  *notify.Service
	otp     notify.OTP
	tenants *tenant.Service
	apiLogs *tenant.APILogStore
	// hooks is messaging's webhooks service (nil when messaging is not
	// wired: the webhook operations then answer 503).
	hooks *webhooks.Service
}

// newAuthArea builds the area from the identity services wired in
// wire_customers.go, sets s.sessions and, in dev/test, mounts the dev
// outbox (GET /portal/v1/_dev/outbox).
func newAuthArea(s *Server, a *app.App) (*authArea, error) {
	cs := a.Customers()
	if cs == nil || cs.Users == nil || cs.Notify == nil || cs.Tenants == nil {
		return nil, errors.New("portalapi: identity services are not wired (wireCustomers)")
	}
	area := &authArea{users: cs.Users, notify: cs.Notify, otp: cs.OTP, tenants: cs.Tenants, apiLogs: cs.APILogStore}
	if ms := a.Messaging(); ms != nil {
		area.hooks = ms.Webhooks
	}
	s.sessions = cs.Users
	if a.Cfg.Env == config.EnvDev || a.Cfg.Env == config.EnvTest {
		s.extraRoutes = append(s.extraRoutes, func(r chi.Router) { r.Get("/_dev/outbox", s.authDevOutbox) })
	}
	return area, nil
}

// ---------------------------------------------------------------- errors

func authProblem(status int, code, title string) *httpx.Error {
	return &httpx.Error{Status: status, Code: code, Title: title}
}

// authDetail is the part of a module error after its "pkg: sentinel: "
// prefix (the human hint of a validation error), or "".
func authDetail(err error) string {
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 && i+2 < len(msg) {
		return msg[i+2:]
	}
	return ""
}

// authErr maps customers, notify and tenant errors to problems with the
// codes the spec documents; other errors pass through (500).
func authErr(ctx context.Context, err error) error {
	var crl *customers.RateLimitError
	var nrl *notify.RateLimitError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &crl):
		return tooMany(ctx, "too_many_attempts", crl.RetryAfter)
	case errors.As(err, &nrl):
		return tooMany(ctx, "too_many_attempts", nrl.RetryAfter)
	case errors.Is(err, customers.ErrNotFound), errors.Is(err, tenant.ErrNotFound), errors.Is(err, tenant.ErrAPIKeyNotFound),
		errors.Is(err, webhooks.ErrNotFound):
		return httpx.NotFound("resource")
	case errors.Is(err, customers.ErrSessionInvalid):
		return httpx.Unauthorized()
	case errors.Is(err, customers.ErrInvalidCredentials):
		return authProblem(http.StatusUnauthorized, "invalid_credentials", "Invalid mobile or password")
	case errors.Is(err, customers.ErrChallengeExpired), errors.Is(err, notify.ErrChallengeExpired):
		return authProblem(http.StatusUnauthorized, "challenge_expired", "The code expired; request a new one")
	case errors.Is(err, customers.ErrInvalidCode), errors.Is(err, notify.ErrInvalidCode):
		return authProblem(http.StatusUnauthorized, "invalid_code", "Wrong code")
	case errors.Is(err, customers.ErrMobileRegistered):
		return authProblem(http.StatusConflict, "mobile_registered", "This mobile already has an account; log in instead")
	case errors.Is(err, customers.ErrWeakPassword):
		e := authProblem(http.StatusUnprocessableEntity, "weak_password", "Password too weak")
		e.Detail = authDetail(err)
		return e
	case errors.Is(err, customers.ErrInvalidMobile), errors.Is(err, notify.ErrInvalidMobile):
		return authProblem(http.StatusUnprocessableEntity, "invalid_mobile", "Not an Iranian mobile number")
	case errors.Is(err, customers.ErrInvalidInput), errors.Is(err, tenant.ErrInvalidInput), errors.Is(err, webhooks.ErrInvalidInput),
		errors.Is(err, webhooks.ErrInvalidEvents):
		e := httpx.Unprocessable("validation_failed", "Validation failed")
		e.Detail = authDetail(err)
		return e
	case errors.Is(err, customers.ErrTOTPEnabled):
		return httpx.Conflict("totp_enabled", "Two-step verification is already on")
	case errors.Is(err, customers.ErrNoPendingTOTP):
		return httpx.Conflict("no_pending_totp", "Start the setup first")
	case errors.Is(err, customers.ErrTOTPNotEnabled):
		return httpx.Conflict("totp_not_enabled", "Two-step verification is off")
	case errors.Is(err, customers.ErrTokenExpired):
		return authProblem(http.StatusGone, "token_expired", "The link expired or was used")
	case errors.Is(err, customers.ErrNoEmail):
		return httpx.Conflict("no_email", "No email address is set")
	case errors.Is(err, customers.ErrEmailVerified):
		return httpx.Conflict("email_verified", "The email is already verified")
	case errors.Is(err, customers.ErrAlreadyMember):
		return httpx.Conflict("already_member", "This mobile is already a member")
	case errors.Is(err, customers.ErrAlreadyInvited):
		return httpx.Conflict("already_invited", "This mobile already has a pending invitation")
	case errors.Is(err, customers.ErrInvitationExpired):
		return authProblem(http.StatusGone, "invitation_expired", "The invitation expired")
	case errors.Is(err, customers.ErrOwnerImmutable):
		return httpx.Conflict("owner_immutable", "The owner cannot be changed or removed")
	case errors.Is(err, customers.ErrSelfChange):
		return httpx.Conflict("self_change", "You cannot change your own role")
	case errors.Is(err, tenant.ErrAPIKeyRevoked):
		return httpx.Conflict("api_key_revoked", "The API key is revoked")
	case errors.Is(err, webhooks.ErrInvalidURL):
		e := authProblem(http.StatusUnprocessableEntity, "invalid_url", "Webhook URL not accepted")
		e.Detail = authDetail(err)
		return e
	case errors.Is(err, webhooks.ErrEndpointDisabled):
		return httpx.Conflict("endpoint_disabled", "The webhook endpoint is disabled")
	case errors.Is(err, webhooks.ErrInvalidCursor), errors.Is(err, notify.ErrBadCursor), errors.Is(err, tenant.ErrBadCursor):
		return badCursor()
	}
	return err
}

// authSession is the session of a request that passed the gate (every
// operation without `security: []`).
func authSession(ctx context.Context) (*customers.Authenticated, error) {
	if a := reqInfoFrom(ctx).auth; a != nil {
		return a, nil
	}
	return nil, httpx.Unauthorized()
}

// ---------------------------------------------------------------- views

func authUUID(id string) openapi_types.UUID {
	u, _ := uuid.Parse(id)
	return u
}

func authNullStr(v string) nullable.Nullable[string] {
	if v == "" {
		return nullable.NewNullNullable[string]()
	}
	return nullable.NewNullableWithValue(v)
}

func authNullTime(t time.Time) nullable.Nullable[time.Time] {
	if t.IsZero() {
		return nullable.NewNullNullable[time.Time]()
	}
	return nullable.NewNullableWithValue(t.UTC())
}

func authNoCursor() nullable.Nullable[string] { return nullable.NewNullNullable[string]() }

// authCursor wraps a module's next cursor ("" = last page).
func authCursor(next string) nullable.Nullable[string] {
	if c := encodeCursor(next); c != nil {
		return nullable.NewNullableWithValue(*c)
	}
	return authNoCursor()
}

// account is the Account view of tenantID with its effective limits.
func (s *Server) account(ctx context.Context, tenantID string) (portalgen.Account, error) {
	rec, err := s.auth.tenants.GetRecord(ctx, s.pool, tenantID)
	if err != nil {
		return portalgen.Account{}, err
	}
	t, err := s.auth.tenants.Get(ctx, s.pool, tenantID)
	if err != nil {
		return portalgen.Account{}, err
	}
	return portalgen.Account{
		Id: authUUID(rec.ID), Name: rec.Name, Type: portalgen.AccountType(rec.Type), Status: portalgen.AccountStatus(rec.Status),
		KycStatus: portalgen.KycStatus(rec.KYCStatus), KycLevel: rec.KYCLevel, LegalName: authNullStr(rec.LegalName),
		CanSend: t.CanSend(), DailyMessageLimit: t.DailyMessageLimit, MaxTps: t.MaxTPS, CreatedAt: rec.CreatedAt.UTC(),
	}, nil
}

func authPermissions(r customers.Role) []portalgen.Permission {
	out := []portalgen.Permission{}
	for _, p := range customers.RolePermissions[r] {
		out = append(out, portalgen.Permission(p))
	}
	return out
}

// me builds the session view of userID acting in tenantID ("" = none) with
// the session's CSRF token. The role is read from the membership.
func (s *Server) me(ctx context.Context, userID, tenantID, csrf string) (portalgen.Me, error) {
	u, err := s.auth.users.GetUser(ctx, s.pool, userID)
	if err != nil {
		return portalgen.Me{}, err
	}
	ms, err := s.auth.users.Memberships(ctx, s.pool, userID)
	if err != nil {
		return portalgen.Me{}, err
	}
	invs, err := s.auth.users.PendingInvitationsFor(ctx, s.pool, u.Mobile)
	if err != nil {
		return portalgen.Me{}, err
	}
	out := portalgen.Me{
		User: portalgen.User{Id: authUUID(u.ID), Name: u.Name, Mobile: u.Mobile, Email: authNullStr(u.Email),
			EmailVerified: u.EmailVerified, TotpEnabled: u.TOTPEnabled, CreatedAt: u.CreatedAt},
		Account:     nullable.NewNullNullable[portalgen.Account](),
		Accounts:    []portalgen.AccountMembership{},
		Role:        nullable.NewNullNullable[portalgen.Role](),
		Permissions: []portalgen.Permission{},
		CsrfToken:   csrf,
		Invitations: []portalgen.PendingInvitation{},
	}
	var role customers.Role
	for _, m := range ms {
		out.Accounts = append(out.Accounts, portalgen.AccountMembership{AccountId: authUUID(m.TenantID), Name: m.TenantName,
			Role: portalgen.Role(m.Role), Type: portalgen.AccountType(m.TenantType), KycLevel: m.KYCLevel,
			Status: portalgen.AccountStatus(m.Status)})
		if m.TenantID == tenantID {
			role = m.Role
		}
	}
	if tenantID != "" && role != "" {
		acc, err := s.account(ctx, tenantID)
		if err != nil {
			return portalgen.Me{}, err
		}
		out.Account = nullable.NewNullableWithValue(acc)
		out.Role = nullable.NewNullableWithValue(portalgen.Role(role))
		out.Permissions = authPermissions(role)
	}
	for _, inv := range invs {
		out.Invitations = append(out.Invitations, portalgen.PendingInvitation{Id: authUUID(inv.ID), AccountName: inv.AccountName,
			Role: portalgen.Role(inv.Role), InvitedBy: inv.InvitedBy, ExpiresAt: inv.ExpiresAt})
	}
	return out, nil
}

// meOf is the Me of the request's session.
func (s *Server) meOf(ctx context.Context) (portalgen.Me, error) {
	a, err := authSession(ctx)
	if err != nil {
		return portalgen.Me{}, err
	}
	return s.me(ctx, a.Principal.UserID, a.Principal.TenantID, a.CSRFToken)
}

// startSession sets the cookie of a session that just opened (a
// remember session's cookie lasts until its idle expiry, otherwise it is a
// browser-session cookie) and returns its Me.
func (s *Server) startSession(ctx context.Context, sess customers.Session) (portalgen.Me, error) {
	var expires time.Time
	if sess.Remember {
		expires = sess.IdleExpiresAt
	}
	me, err := s.me(ctx, sess.UserID, sess.TenantID, sess.CSRFToken)
	if err != nil {
		return portalgen.Me{}, err
	}
	s.setSessionCookie(ctx, sess.Token, expires)
	return me, nil
}
