package portalapi

// Pre-session auth operations (security: []) and the session itself:
// one-time codes, signup, login (password, code, TOTP), password reset,
// email verification, logout and me.

import (
	"context"
	"errors"
	"time"

	"tekmapayamak/internal/customers"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/portalapi/portalgen"
	"tekmapayamak/internal/tenant"
)

// StartOtp: POST /auth/otp — Send a one-time code to a mobile. For login
// and reset of a mobile without a user nothing is sent, but the answer and
// the limits are the same (no enumeration).
func (s *Server) StartOtp(ctx context.Context, req portalgen.StartOtpRequestObject) (portalgen.StartOtpResponseObject, error) {
	m, err := msisdn.Normalize(req.Body.Mobile)
	if err != nil {
		return nil, authErr(ctx, customers.ErrInvalidMobile)
	}
	purpose := notify.Purpose(req.Body.Purpose)
	send := true
	if purpose == notify.PurposeLogin || purpose == notify.PurposeReset {
		if send, err = s.auth.users.MobileRegistered(ctx, m); err != nil {
			return nil, err
		}
	}
	ch, err := s.auth.otp.Start(ctx, purpose, m, reqInfoFrom(ctx).ip, send)
	var rl *notify.RateLimitError
	if errors.As(err, &rl) {
		return nil, tooMany(ctx, "rate_limited", rl.RetryAfter)
	}
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.StartOtp202JSONResponse{ChallengeId: authUUID(ch.ID), ExpiresInSeconds: int(ch.ExpiresIn.Seconds()),
		ResendInSeconds: int(ch.ResendIn.Seconds()), CodeLength: ch.CodeLength}, nil
}

// Signup: POST /auth/signup — Create the user and its customer account with a signup code
func (s *Server) Signup(ctx context.Context, req portalgen.SignupRequestObject) (portalgen.SignupResponseObject, error) {
	b := req.Body
	// Check what can be checked before the code is consumed.
	if err := customers.CheckPasswordStrength(b.Password, ""); err != nil {
		return nil, authErr(ctx, err)
	}
	mobile, err := s.auth.otp.Verify(ctx, b.ChallengeId.String(), notify.PurposeSignup, b.Code)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	info := reqInfoFrom(ctx)
	sess, err := s.auth.users.Signup(ctx, customers.SignupInput{Mobile: mobile, Name: b.Name, Password: b.Password,
		AccountType: tenant.Type(b.AccountType), AccountName: strOrEmpty(b.AccountName), IP: info.ip, UserAgent: info.userAgent})
	if err != nil {
		return nil, authErr(ctx, err)
	}
	me, err := s.startSession(ctx, sess)
	if err != nil {
		return nil, err
	}
	return portalgen.Signup201JSONResponse{Body: me}, nil
}

// loginResult answers a login step: the session (and its cookie) or the
// TOTP challenge.
func (s *Server) loginResult(ctx context.Context, res customers.LoginResult) (portalgen.LoginResult, error) {
	if res.Next == customers.NextTOTP {
		id := authUUID(res.ChallengeID)
		return portalgen.LoginResult{Next: portalgen.LoginResultNextTotp, ChallengeId: &id}, nil
	}
	me, err := s.startSession(ctx, res.Session)
	if err != nil {
		return portalgen.LoginResult{}, err
	}
	return portalgen.LoginResult{Next: portalgen.LoginResultNextDone, Me: &me}, nil
}

// Login: POST /auth/login — Log in with mobile and password
func (s *Server) Login(ctx context.Context, req portalgen.LoginRequestObject) (portalgen.LoginResponseObject, error) {
	info := reqInfoFrom(ctx)
	res, err := s.auth.users.Login(ctx, req.Body.Mobile, req.Body.Password, req.Body.Remember != nil && *req.Body.Remember,
		info.ip, info.userAgent)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	out, err := s.loginResult(ctx, res)
	if err != nil {
		return nil, err
	}
	return portalgen.Login200JSONResponse{Body: out}, nil
}

// LoginWithOtp: POST /auth/login/otp — Log in with a login code from /auth/otp
func (s *Server) LoginWithOtp(ctx context.Context, req portalgen.LoginWithOtpRequestObject) (portalgen.LoginWithOtpResponseObject, error) {
	mobile, err := s.auth.otp.Verify(ctx, req.Body.ChallengeId.String(), notify.PurposeLogin, req.Body.Code)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	info := reqInfoFrom(ctx)
	res, err := s.auth.users.LoginWithVerifiedMobile(ctx, mobile, req.Body.Remember != nil && *req.Body.Remember, info.ip, info.userAgent)
	if errors.Is(err, customers.ErrInvalidCredentials) {
		err = customers.ErrInvalidCode // the user went away meanwhile: like a wrong code
	}
	if err != nil {
		return nil, authErr(ctx, err)
	}
	out, err := s.loginResult(ctx, res)
	if err != nil {
		return nil, err
	}
	return portalgen.LoginWithOtp200JSONResponse{Body: out}, nil
}

// LoginWithTotp: POST /auth/login/totp — Complete a login with the authenticator code
func (s *Server) LoginWithTotp(ctx context.Context, req portalgen.LoginWithTotpRequestObject) (portalgen.LoginWithTotpResponseObject, error) {
	info := reqInfoFrom(ctx)
	sess, err := s.auth.users.VerifyTOTPLogin(ctx, req.Body.ChallengeId.String(), req.Body.Code, info.ip, info.userAgent)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	me, err := s.startSession(ctx, sess)
	if err != nil {
		return nil, err
	}
	return portalgen.LoginWithTotp200JSONResponse{Body: me}, nil
}

// ResetPassword: POST /auth/password/reset — Set a new password with a reset code
func (s *Server) ResetPassword(ctx context.Context, req portalgen.ResetPasswordRequestObject) (portalgen.ResetPasswordResponseObject, error) {
	if err := customers.CheckPasswordStrength(req.Body.NewPassword, ""); err != nil {
		return nil, authErr(ctx, err)
	}
	mobile, err := s.auth.otp.Verify(ctx, req.Body.ChallengeId.String(), notify.PurposeReset, req.Body.Code)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	err = s.auth.users.ResetPassword(ctx, mobile, req.Body.NewPassword)
	if errors.Is(err, customers.ErrInvalidCredentials) {
		err = customers.ErrInvalidCode
	}
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.ResetPassword204Response{}, nil
}

// VerifyEmail: POST /auth/email/verify — Confirm an email address with the token from the verification link
func (s *Server) VerifyEmail(ctx context.Context, req portalgen.VerifyEmailRequestObject) (portalgen.VerifyEmailResponseObject, error) {
	if err := s.auth.users.VerifyEmail(ctx, req.Body.Token); err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.VerifyEmail204Response{}, nil
}

// Logout: POST /auth/logout — End the current session
func (s *Server) Logout(ctx context.Context, _ portalgen.LogoutRequestObject) (portalgen.LogoutResponseObject, error) {
	a, err := authSession(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.auth.users.Logout(ctx, a.Principal.SessionID); err != nil {
		return nil, err
	}
	s.setSessionCookie(ctx, "", time.Time{})
	return portalgen.Logout204Response{}, nil
}

// GetMe: GET /auth/me — The current user, active account, role, permissions and CSRF token.
// A remember session's cookie is renewed to its (slid) idle expiry.
func (s *Server) GetMe(ctx context.Context, _ portalgen.GetMeRequestObject) (portalgen.GetMeResponseObject, error) {
	a, err := authSession(ctx)
	if err != nil {
		return nil, err
	}
	me, err := s.meOf(ctx)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	if sess, err := s.auth.users.GetSession(ctx, a.Principal.UserID, a.Principal.SessionID); err == nil && sess.Remember {
		if tok := reqInfoFrom(ctx).token; tok != "" {
			s.setSessionCookie(ctx, tok, sess.IdleExpiresAt)
		}
	}
	return portalgen.GetMe200JSONResponse(me), nil
}
