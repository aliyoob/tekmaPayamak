package adminapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/oapi-codegen/nullable"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"tekmapayamak/internal/adminapi/coreapi"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/httpx"
)

func unauthorizedCode(code, title string) *httpx.Error {
	return &httpx.Error{Status: http.StatusUnauthorized, Code: code, Title: title}
}

// iamError maps iam errors to problems.
func iamError(ctx context.Context, err error) error {
	var rl *iam.RateLimitError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &rl):
		return tooManyAttempts(ctx, "too_many_attempts", rl.RetryAfter)
	case errors.Is(err, iam.ErrInvalidCredentials):
		return unauthorizedCode("invalid_credentials", "Invalid credentials")
	case errors.Is(err, iam.ErrTempPasswordExpired):
		return unauthorizedCode("temporary_password_expired", "Temporary password expired")
	case errors.Is(err, iam.ErrInvalidCode):
		return unauthorizedCode("invalid_code", "Invalid code")
	case errors.Is(err, iam.ErrChallengeExpired):
		return unauthorizedCode("challenge_expired", "Login challenge expired")
	case errors.Is(err, iam.ErrSessionInvalid):
		return httpx.Unauthorized()
	case errors.Is(err, iam.ErrEnrollmentNotRequired):
		return httpx.Conflict("enrollment_not_required", "TOTP enrollment not required")
	case errors.Is(err, iam.ErrNotFound):
		return httpx.NotFound("admin")
	case errors.Is(err, iam.ErrAdminExists):
		return httpx.Conflict("admin_exists", "An admin with this email or mobile exists")
	case errors.Is(err, iam.ErrSelfChange):
		return httpx.Conflict("self_change_forbidden", "Not allowed on your own account")
	case errors.Is(err, iam.ErrInvalidCurrentPassword):
		return httpx.Unprocessable("invalid_current_password", "Current password is wrong")
	case errors.Is(err, iam.ErrWeakPassword):
		e := httpx.Unprocessable("weak_password", "Password too weak")
		e.Detail = "use at least 12 characters with letters and digits or symbols; avoid common passwords and your email name"
		return e
	case errors.Is(err, iam.ErrPasswordReused):
		return httpx.Unprocessable("password_reused", "Password was used before")
	case errors.Is(err, iam.ErrTOTPAlreadyEnabled):
		return httpx.Conflict("totp_already_enabled", "Two-step verification is already on")
	case errors.Is(err, iam.ErrTOTPNotEnabled):
		return httpx.Conflict("totp_not_enabled", "Two-step verification is not on")
	case errors.Is(err, iam.ErrTOTPSetupNotStarted):
		return httpx.Conflict("totp_setup_not_started", "Start the setup first")
	case errors.Is(err, iam.ErrTOTPRequired):
		return httpx.Conflict("totp_required", "Settings make two-step verification mandatory")
	case errors.Is(err, iam.ErrInvalidInput):
		return validationFailed(httpx.FieldError{Code: "invalid_value", Message: "invalid input"})
	}
	return err
}

func (s *Server) Login(ctx context.Context, req coreapi.LoginRequestObject) (coreapi.LoginResponseObject, error) {
	ri := reqInfoFrom(ctx)
	ua := ""
	if ri.r != nil {
		ua = ri.r.UserAgent()
	}
	res, err := s.iam.Login(ctx, req.Body.Identifier, req.Body.Password, ri.ip, ua)
	if err != nil {
		return nil, iamError(ctx, err)
	}
	if res.Next == iam.NextDone {
		s.setSessionCookie(ctx, res.Session.Token, res.Session.ExpiresAt)
		me := meView(res.Admin, res.Session)
		return coreapi.Login200JSONResponse{Body: coreapi.LoginChallenge{Next: coreapi.LoginChallengeNextDone, Me: &me}}, nil
	}
	id, exp := res.Challenge.ID, res.Challenge.ExpiresAt
	return coreapi.Login200JSONResponse{Body: coreapi.LoginChallenge{Next: coreapi.LoginChallengeNext(res.Next),
		ChallengeId: &id, ExpiresAt: &exp}}, nil
}

func (s *Server) EnrollTotp(ctx context.Context, req coreapi.EnrollTotpRequestObject) (coreapi.EnrollTotpResponseObject, error) {
	en, err := s.iam.EnrollTOTP(ctx, req.Body.ChallengeId)
	if err != nil {
		return nil, iamError(ctx, err)
	}
	return coreapi.EnrollTotp200JSONResponse{OtpauthUrl: en.OTPAuthURL, Secret: en.Secret}, nil
}

func (s *Server) VerifyTotp(ctx context.Context, req coreapi.VerifyTotpRequestObject) (coreapi.VerifyTotpResponseObject, error) {
	ri := reqInfoFrom(ctx)
	ua := ""
	if ri.r != nil {
		ua = ri.r.UserAgent()
	}
	sess, admin, err := s.iam.VerifyTOTP(ctx, req.Body.ChallengeId, req.Body.Code, ri.ip, ua)
	if err != nil {
		return nil, iamError(ctx, err)
	}
	s.setSessionCookie(ctx, sess.Token, sess.ExpiresAt)
	return coreapi.VerifyTotp200JSONResponse{Body: meView(admin, sess)}, nil
}

// SetupOwnTotp starts turning two-step verification on for the session's
// admin.
func (s *Server) SetupOwnTotp(ctx context.Context, _ coreapi.SetupOwnTotpRequestObject) (coreapi.SetupOwnTotpResponseObject, error) {
	en, err := s.iam.SetupOwnTOTP(ctx, principalFrom(ctx).Admin.ID)
	if err != nil {
		return nil, iamError(ctx, err)
	}
	return coreapi.SetupOwnTotp200JSONResponse{OtpauthUrl: en.OTPAuthURL, Secret: en.Secret}, nil
}

// ConfirmOwnTotp turns two-step verification on with the first code. A
// wrong code is 422 (not 401) so the panel keeps the session.
func (s *Server) ConfirmOwnTotp(ctx context.Context, req coreapi.ConfirmOwnTotpRequestObject) (coreapi.ConfirmOwnTotpResponseObject, error) {
	err := s.iam.ConfirmOwnTOTP(ctx, principalFrom(ctx).Admin.ID, req.Body.Code)
	if errors.Is(err, iam.ErrInvalidCode) {
		return nil, httpx.Unprocessable("invalid_code", "Invalid code")
	}
	if err != nil {
		return nil, iamError(ctx, err)
	}
	return coreapi.ConfirmOwnTotp204Response{}, nil
}

// DisableOwnTotp turns two-step verification off after checking the
// current password.
func (s *Server) DisableOwnTotp(ctx context.Context, req coreapi.DisableOwnTotpRequestObject) (coreapi.DisableOwnTotpResponseObject, error) {
	if err := s.iam.DisableOwnTOTP(ctx, principalFrom(ctx).Session, req.Body.CurrentPassword); err != nil {
		return nil, iamError(ctx, err)
	}
	return coreapi.DisableOwnTotp204Response{}, nil
}

func (s *Server) Logout(ctx context.Context, _ coreapi.LogoutRequestObject) (coreapi.LogoutResponseObject, error) {
	p := principalFrom(ctx)
	if err := s.iam.Logout(ctx, p.Session.ID); err != nil {
		return nil, err
	}
	s.setSessionCookie(ctx, "", time.Time{})
	return coreapi.Logout204Response{}, nil
}

func (s *Server) GetMe(ctx context.Context, _ coreapi.GetMeRequestObject) (coreapi.GetMeResponseObject, error) {
	p := principalFrom(ctx)
	return coreapi.GetMe200JSONResponse(meView(p.Admin, p.Session)), nil
}

func (s *Server) ChangePassword(ctx context.Context, req coreapi.ChangePasswordRequestObject) (coreapi.ChangePasswordResponseObject, error) {
	p := principalFrom(ctx)
	if err := s.iam.ChangePassword(ctx, p.Session, req.Body.CurrentPassword, req.Body.NewPassword); err != nil {
		return nil, iamError(ctx, err)
	}
	return coreapi.ChangePassword204Response{}, nil
}

func meView(a iam.Admin, sess iam.Session) coreapi.Me {
	perms := a.Permissions()
	out := coreapi.Me{
		Admin:              adminView(a),
		CsrfToken:          sess.CSRFToken,
		MustChangePassword: sess.MustChangePassword,
		Permissions:        make([]coreapi.Permission, len(perms)),
	}
	for i, p := range perms {
		out.Permissions[i] = coreapi.Permission(p)
	}
	return out
}

func adminView(a iam.Admin) coreapi.Admin {
	out := coreapi.Admin{
		Id:                 mustUUID(a.ID),
		Name:               a.Name,
		Email:              openapi_types.Email(a.Email),
		Roles:              make([]coreapi.RoleName, len(a.Roles)),
		Status:             coreapi.AdminStatus(a.Status),
		TotpEnrolled:       a.TOTPEnrolled,
		MustChangePassword: a.MustChangePassword,
		CreatedAt:          a.CreatedAt,
		Mobile:             nullString(a.Mobile),
		LastLoginAt:        nullTime(a.LastLoginAt),
	}
	for i, r := range a.Roles {
		out.Roles[i] = coreapi.RoleName(r)
	}
	return out
}

// nullString is null for "".
func nullString(s string) nullable.Nullable[string] {
	if s == "" {
		return nullable.NewNullNullable[string]()
	}
	return nullable.NewNullableWithValue(s)
}

// nullTime is null for the zero time.
func nullTime(t time.Time) nullable.Nullable[time.Time] {
	if t.IsZero() {
		return nullable.NewNullNullable[time.Time]()
	}
	return nullable.NewNullableWithValue(t.UTC())
}

func nullInt64(v int64, ok bool) nullable.Nullable[int64] {
	if !ok {
		return nullable.NewNullNullable[int64]()
	}
	return nullable.NewNullableWithValue(v)
}

func nullInt(v int, ok bool) nullable.Nullable[int] {
	if !ok {
		return nullable.NewNullNullable[int]()
	}
	return nullable.NewNullableWithValue(v)
}

func nullUUID(id string) nullable.Nullable[openapi_types.UUID] {
	if id == "" {
		return nullable.NewNullNullable[openapi_types.UUID]()
	}
	return nullable.NewNullableWithValue(mustUUID(id))
}
