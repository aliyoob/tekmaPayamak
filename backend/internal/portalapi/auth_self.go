package portalapi

// The signed-in user's own settings (auth tag): profile and email,
// password, account switch, sessions, two-step verification and the
// invitations addressed to the user's mobile.

import (
	"context"
	"errors"
	"time"

	"tekmapayamak/internal/customers"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/portalapi/portalgen"
)

// UpdateProfile: PATCH /auth/profile — Change the user's name or email
func (s *Server) UpdateProfile(ctx context.Context, req portalgen.UpdateProfileRequestObject) (portalgen.UpdateProfileResponseObject, error) {
	a, err := authSession(ctx)
	if err != nil {
		return nil, err
	}
	var email customers.EmailChange
	if req.Body.Email.IsSpecified() {
		email.Set = true
		if !req.Body.Email.IsNull() {
			email.Value = string(req.Body.Email.MustGet())
		}
	}
	if _, err := s.auth.users.UpdateProfile(ctx, a.Principal.UserID, req.Body.Name, email); err != nil {
		return nil, authErr(ctx, err)
	}
	me, err := s.meOf(ctx)
	if err != nil {
		return nil, err
	}
	return portalgen.UpdateProfile200JSONResponse(me), nil
}

// ResendEmailVerification: POST /auth/email/resend — Send the email verification link again
func (s *Server) ResendEmailVerification(ctx context.Context, _ portalgen.ResendEmailVerificationRequestObject) (portalgen.ResendEmailVerificationResponseObject, error) {
	a, err := authSession(ctx)
	if err != nil {
		return nil, err
	}
	err = s.auth.users.ResendEmailVerification(ctx, a.Principal.UserID)
	var rl *customers.RateLimitError
	if errors.As(err, &rl) {
		return nil, tooMany(ctx, "rate_limited", rl.RetryAfter)
	}
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.ResendEmailVerification204Response{}, nil
}

// ChangePassword: POST /auth/password — Change the password
func (s *Server) ChangePassword(ctx context.Context, req portalgen.ChangePasswordRequestObject) (portalgen.ChangePasswordResponseObject, error) {
	a, err := authSession(ctx)
	if err != nil {
		return nil, err
	}
	err = s.auth.users.ChangePassword(ctx, a.Principal.UserID, a.Principal.SessionID, req.Body.CurrentPassword, req.Body.NewPassword)
	var rl *customers.RateLimitError
	if errors.As(err, &rl) {
		// The user locked: every session (this one too) is gone.
		s.setSessionCookie(ctx, "", time.Time{})
	}
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.ChangePassword204Response{}, nil
}

// SwitchAccount: POST /auth/switch-account — Make another account of the user the active one
func (s *Server) SwitchAccount(ctx context.Context, req portalgen.SwitchAccountRequestObject) (portalgen.SwitchAccountResponseObject, error) {
	a, err := authSession(ctx)
	if err != nil {
		return nil, err
	}
	tid := req.Body.AccountId.String()
	if err := s.auth.users.SwitchAccount(ctx, a.Principal.UserID, a.Principal.SessionID, tid); err != nil {
		return nil, authErr(ctx, err)
	}
	me, err := s.me(ctx, a.Principal.UserID, tid, a.CSRFToken)
	if err != nil {
		return nil, err
	}
	return portalgen.SwitchAccount200JSONResponse(me), nil
}

// ListSessions: GET /auth/sessions — The user's active sessions (devices)
func (s *Server) ListSessions(ctx context.Context, _ portalgen.ListSessionsRequestObject) (portalgen.ListSessionsResponseObject, error) {
	a, err := authSession(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.auth.users.ListSessions(ctx, a.Principal.UserID)
	if err != nil {
		return nil, err
	}
	out := portalgen.ListSessions200JSONResponse{Items: []portalgen.Session{}, NextCursor: authNoCursor()}
	for _, ss := range list {
		out.Items = append(out.Items, portalgen.Session{Id: authUUID(ss.ID), Current: ss.ID == a.Principal.SessionID, Ip: ss.IP,
			UserAgent: ss.UserAgent, Remember: ss.Remember, CreatedAt: ss.CreatedAt, LastSeenAt: ss.LastSeenAt})
	}
	return out, nil
}

// RevokeSession: DELETE /auth/sessions/{sessionId} — End one of the user's sessions
func (s *Server) RevokeSession(ctx context.Context, req portalgen.RevokeSessionRequestObject) (portalgen.RevokeSessionResponseObject, error) {
	a, err := authSession(ctx)
	if err != nil {
		return nil, err
	}
	id := req.SessionId.String()
	if err := s.auth.users.RevokeSession(ctx, a.Principal.UserID, id); err != nil {
		return nil, authErr(ctx, err)
	}
	if id == a.Principal.SessionID {
		s.setSessionCookie(ctx, "", time.Time{})
	}
	return portalgen.RevokeSession204Response{}, nil
}

// SetupTotp: POST /auth/totp/setup — Start turning on two-step verification
func (s *Server) SetupTotp(ctx context.Context, _ portalgen.SetupTotpRequestObject) (portalgen.SetupTotpResponseObject, error) {
	a, err := authSession(ctx)
	if err != nil {
		return nil, err
	}
	en, err := s.auth.users.SetupTOTP(ctx, a.Principal.UserID)
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.SetupTotp200JSONResponse{Secret: en.Secret, OtpauthUrl: en.OTPAuthURL}, nil
}

// ConfirmTotp: POST /auth/totp/confirm — Turn on two-step verification with the first code
func (s *Server) ConfirmTotp(ctx context.Context, req portalgen.ConfirmTotpRequestObject) (portalgen.ConfirmTotpResponseObject, error) {
	a, err := authSession(ctx)
	if err != nil {
		return nil, err
	}
	err = s.auth.users.ConfirmTOTP(ctx, a.Principal.UserID, req.Body.Code)
	if errors.Is(err, customers.ErrInvalidCode) {
		return nil, httpx.Unprocessable("invalid_code", "Wrong code")
	}
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.ConfirmTotp204Response{}, nil
}

// DisableTotp: POST /auth/totp/disable — Turn off two-step verification
func (s *Server) DisableTotp(ctx context.Context, req portalgen.DisableTotpRequestObject) (portalgen.DisableTotpResponseObject, error) {
	a, err := authSession(ctx)
	if err != nil {
		return nil, err
	}
	err = s.auth.users.DisableTOTP(ctx, a.Principal.UserID, req.Body.Password)
	var rl *customers.RateLimitError
	if errors.As(err, &rl) {
		s.setSessionCookie(ctx, "", time.Time{})
	}
	if err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.DisableTotp204Response{}, nil
}

// AcceptInvitation: POST /auth/invitations/{invitationId}/accept — Join the account of an invitation sent to the user's mobile
func (s *Server) AcceptInvitation(ctx context.Context, req portalgen.AcceptInvitationRequestObject) (portalgen.AcceptInvitationResponseObject, error) {
	a, err := authSession(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := s.auth.users.AcceptInvitation(ctx, a.Principal.UserID, a.Principal.SessionID, req.InvitationId.String())
	if err != nil {
		return nil, authErr(ctx, err)
	}
	me, err := s.me(ctx, a.Principal.UserID, tid, a.CSRFToken)
	if err != nil {
		return nil, err
	}
	return portalgen.AcceptInvitation200JSONResponse(me), nil
}

// DeclineInvitation: POST /auth/invitations/{invitationId}/decline — Decline an invitation sent to the user's mobile
func (s *Server) DeclineInvitation(ctx context.Context, req portalgen.DeclineInvitationRequestObject) (portalgen.DeclineInvitationResponseObject, error) {
	a, err := authSession(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.auth.users.DeclineInvitation(ctx, a.Principal.UserID, req.InvitationId.String()); err != nil {
		return nil, authErr(ctx, err)
	}
	return portalgen.DeclineInvitation204Response{}, nil
}
