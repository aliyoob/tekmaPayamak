package portalapi

// Generated stubs: the area owner replaces this file with real handlers.

import (
	"context"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/customers"
	"tekmapayamak/internal/portalapi/portalgen"
)

// authArea holds the services of the auth, account, team, notifications
// and developers operations.
type authArea struct{}

// newAuthArea builds the area and sets s.sessions.
func newAuthArea(s *Server, a *app.App) (*authArea, error) {
	_ = a
	s.sessions = stubSessions{}
	return &authArea{}, nil
}

type stubSessions struct{}

func (stubSessions) Authenticate(context.Context, string) (customers.Authenticated, error) {
	return customers.Authenticated{}, customers.ErrSessionInvalid
}

// ResendEmailVerification: POST /auth/email/resend — Send the email verification link again
func (s *Server) ResendEmailVerification(_ context.Context, _ portalgen.ResendEmailVerificationRequestObject) (portalgen.ResendEmailVerificationResponseObject, error) {
	return nil, errNotImplemented
}

// VerifyEmail: POST /auth/email/verify — Confirm an email address with the token from the verification link
func (s *Server) VerifyEmail(_ context.Context, _ portalgen.VerifyEmailRequestObject) (portalgen.VerifyEmailResponseObject, error) {
	return nil, errNotImplemented
}

// AcceptInvitation: POST /auth/invitations/{invitationId}/accept — Join the account of an invitation sent to the user's mobile
func (s *Server) AcceptInvitation(_ context.Context, _ portalgen.AcceptInvitationRequestObject) (portalgen.AcceptInvitationResponseObject, error) {
	return nil, errNotImplemented
}

// DeclineInvitation: POST /auth/invitations/{invitationId}/decline — Decline an invitation sent to the user's mobile
func (s *Server) DeclineInvitation(_ context.Context, _ portalgen.DeclineInvitationRequestObject) (portalgen.DeclineInvitationResponseObject, error) {
	return nil, errNotImplemented
}

// Login: POST /auth/login — Log in with mobile and password
func (s *Server) Login(_ context.Context, _ portalgen.LoginRequestObject) (portalgen.LoginResponseObject, error) {
	return nil, errNotImplemented
}

// LoginWithOtp: POST /auth/login/otp — Log in with a login code from /auth/otp
func (s *Server) LoginWithOtp(_ context.Context, _ portalgen.LoginWithOtpRequestObject) (portalgen.LoginWithOtpResponseObject, error) {
	return nil, errNotImplemented
}

// LoginWithTotp: POST /auth/login/totp — Complete a login with the authenticator code
func (s *Server) LoginWithTotp(_ context.Context, _ portalgen.LoginWithTotpRequestObject) (portalgen.LoginWithTotpResponseObject, error) {
	return nil, errNotImplemented
}

// Logout: POST /auth/logout — End the current session
func (s *Server) Logout(_ context.Context, _ portalgen.LogoutRequestObject) (portalgen.LogoutResponseObject, error) {
	return nil, errNotImplemented
}

// GetMe: GET /auth/me — The current user, active account, role, permissions and CSRF token
func (s *Server) GetMe(_ context.Context, _ portalgen.GetMeRequestObject) (portalgen.GetMeResponseObject, error) {
	return nil, errNotImplemented
}

// StartOtp: POST /auth/otp — Send a one-time code to a mobile
func (s *Server) StartOtp(_ context.Context, _ portalgen.StartOtpRequestObject) (portalgen.StartOtpResponseObject, error) {
	return nil, errNotImplemented
}

// ChangePassword: POST /auth/password — Change the password
func (s *Server) ChangePassword(_ context.Context, _ portalgen.ChangePasswordRequestObject) (portalgen.ChangePasswordResponseObject, error) {
	return nil, errNotImplemented
}

// ResetPassword: POST /auth/password/reset — Set a new password with a reset code
func (s *Server) ResetPassword(_ context.Context, _ portalgen.ResetPasswordRequestObject) (portalgen.ResetPasswordResponseObject, error) {
	return nil, errNotImplemented
}

// UpdateProfile: PATCH /auth/profile — Change the user's name or email
func (s *Server) UpdateProfile(_ context.Context, _ portalgen.UpdateProfileRequestObject) (portalgen.UpdateProfileResponseObject, error) {
	return nil, errNotImplemented
}

// ListSessions: GET /auth/sessions — The user's active sessions (devices)
func (s *Server) ListSessions(_ context.Context, _ portalgen.ListSessionsRequestObject) (portalgen.ListSessionsResponseObject, error) {
	return nil, errNotImplemented
}

// RevokeSession: DELETE /auth/sessions/{sessionId} — End one of the user's sessions
func (s *Server) RevokeSession(_ context.Context, _ portalgen.RevokeSessionRequestObject) (portalgen.RevokeSessionResponseObject, error) {
	return nil, errNotImplemented
}

// Signup: POST /auth/signup — Create the user and its customer account with a signup code
func (s *Server) Signup(_ context.Context, _ portalgen.SignupRequestObject) (portalgen.SignupResponseObject, error) {
	return nil, errNotImplemented
}

// SwitchAccount: POST /auth/switch-account — Make another account of the user the active one
func (s *Server) SwitchAccount(_ context.Context, _ portalgen.SwitchAccountRequestObject) (portalgen.SwitchAccountResponseObject, error) {
	return nil, errNotImplemented
}

// ConfirmTotp: POST /auth/totp/confirm — Turn on two-step verification with the first code
func (s *Server) ConfirmTotp(_ context.Context, _ portalgen.ConfirmTotpRequestObject) (portalgen.ConfirmTotpResponseObject, error) {
	return nil, errNotImplemented
}

// DisableTotp: POST /auth/totp/disable — Turn off two-step verification
func (s *Server) DisableTotp(_ context.Context, _ portalgen.DisableTotpRequestObject) (portalgen.DisableTotpResponseObject, error) {
	return nil, errNotImplemented
}

// SetupTotp: POST /auth/totp/setup — Start turning on two-step verification
func (s *Server) SetupTotp(_ context.Context, _ portalgen.SetupTotpRequestObject) (portalgen.SetupTotpResponseObject, error) {
	return nil, errNotImplemented
}

// GetAccount: GET /account — The active customer account
func (s *Server) GetAccount(_ context.Context, _ portalgen.GetAccountRequestObject) (portalgen.GetAccountResponseObject, error) {
	return nil, errNotImplemented
}

// UpdateAccount: PATCH /account — Rename the account
func (s *Server) UpdateAccount(_ context.Context, _ portalgen.UpdateAccountRequestObject) (portalgen.UpdateAccountResponseObject, error) {
	return nil, errNotImplemented
}

// ListActivity: GET /account/activity — Who did what in this account
func (s *Server) ListActivity(_ context.Context, _ portalgen.ListActivityRequestObject) (portalgen.ListActivityResponseObject, error) {
	return nil, errNotImplemented
}

// ListInvitations: GET /invitations — Pending invitations of the account
func (s *Server) ListInvitations(_ context.Context, _ portalgen.ListInvitationsRequestObject) (portalgen.ListInvitationsResponseObject, error) {
	return nil, errNotImplemented
}

// CreateInvitation: POST /invitations — Invite a mobile to the account
func (s *Server) CreateInvitation(_ context.Context, _ portalgen.CreateInvitationRequestObject) (portalgen.CreateInvitationResponseObject, error) {
	return nil, errNotImplemented
}

// RevokeInvitation: DELETE /invitations/{invitationId} — Revoke a pending invitation
func (s *Server) RevokeInvitation(_ context.Context, _ portalgen.RevokeInvitationRequestObject) (portalgen.RevokeInvitationResponseObject, error) {
	return nil, errNotImplemented
}

// ListMembers: GET /members — Members of the account
func (s *Server) ListMembers(_ context.Context, _ portalgen.ListMembersRequestObject) (portalgen.ListMembersResponseObject, error) {
	return nil, errNotImplemented
}

// RemoveMember: DELETE /members/{userId} — Remove a member
func (s *Server) RemoveMember(_ context.Context, _ portalgen.RemoveMemberRequestObject) (portalgen.RemoveMemberResponseObject, error) {
	return nil, errNotImplemented
}

// UpdateMember: PATCH /members/{userId} — Change a member's role
func (s *Server) UpdateMember(_ context.Context, _ portalgen.UpdateMemberRequestObject) (portalgen.UpdateMemberResponseObject, error) {
	return nil, errNotImplemented
}

// GetNotificationPreferences: GET /notification-preferences — Which events reach the user by SMS and email
func (s *Server) GetNotificationPreferences(_ context.Context, _ portalgen.GetNotificationPreferencesRequestObject) (portalgen.GetNotificationPreferencesResponseObject, error) {
	return nil, errNotImplemented
}

// UpdateNotificationPreferences: PUT /notification-preferences — Save the preferences
func (s *Server) UpdateNotificationPreferences(_ context.Context, _ portalgen.UpdateNotificationPreferencesRequestObject) (portalgen.UpdateNotificationPreferencesResponseObject, error) {
	return nil, errNotImplemented
}

// ListNotifications: GET /notifications — In-panel notifications of the user in the active account
func (s *Server) ListNotifications(_ context.Context, _ portalgen.ListNotificationsRequestObject) (portalgen.ListNotificationsResponseObject, error) {
	return nil, errNotImplemented
}

// MarkNotificationsRead: POST /notifications/read — Mark notifications read (`ids`, or all when omitted)
func (s *Server) MarkNotificationsRead(_ context.Context, _ portalgen.MarkNotificationsReadRequestObject) (portalgen.MarkNotificationsReadResponseObject, error) {
	return nil, errNotImplemented
}

// ListApiKeys: GET /api-keys — Public API keys
func (s *Server) ListApiKeys(_ context.Context, _ portalgen.ListApiKeysRequestObject) (portalgen.ListApiKeysResponseObject, error) {
	return nil, errNotImplemented
}

// CreateApiKey: POST /api-keys — Create a key; the secret is shown once
func (s *Server) CreateApiKey(_ context.Context, _ portalgen.CreateApiKeyRequestObject) (portalgen.CreateApiKeyResponseObject, error) {
	return nil, errNotImplemented
}

// RevokeApiKey: DELETE /api-keys/{apiKeyId} — Revoke a key (cannot be undone)
func (s *Server) RevokeApiKey(_ context.Context, _ portalgen.RevokeApiKeyRequestObject) (portalgen.RevokeApiKeyResponseObject, error) {
	return nil, errNotImplemented
}

// UpdateApiKey: PATCH /api-keys/{apiKeyId} — Rename a key or change its scopes and IP allowlist
func (s *Server) UpdateApiKey(_ context.Context, _ portalgen.UpdateApiKeyRequestObject) (portalgen.UpdateApiKeyResponseObject, error) {
	return nil, errNotImplemented
}

// ListApiLogs: GET /api-logs — Public API calls made with the account's keys (last 30 days)
func (s *Server) ListApiLogs(_ context.Context, _ portalgen.ListApiLogsRequestObject) (portalgen.ListApiLogsResponseObject, error) {
	return nil, errNotImplemented
}

// ReplayWebhookDelivery: POST /webhook-deliveries/{deliveryId}/replay — Send a delivery again
func (s *Server) ReplayWebhookDelivery(_ context.Context, _ portalgen.ReplayWebhookDeliveryRequestObject) (portalgen.ReplayWebhookDeliveryResponseObject, error) {
	return nil, errNotImplemented
}

// ListWebhooks: GET /webhooks — Webhook endpoints
func (s *Server) ListWebhooks(_ context.Context, _ portalgen.ListWebhooksRequestObject) (portalgen.ListWebhooksResponseObject, error) {
	return nil, errNotImplemented
}

// CreateWebhook: POST /webhooks — Add an endpoint; the signing secret is shown once
func (s *Server) CreateWebhook(_ context.Context, _ portalgen.CreateWebhookRequestObject) (portalgen.CreateWebhookResponseObject, error) {
	return nil, errNotImplemented
}

// DeleteWebhook: DELETE /webhooks/{webhookId} — Delete an endpoint
func (s *Server) DeleteWebhook(_ context.Context, _ portalgen.DeleteWebhookRequestObject) (portalgen.DeleteWebhookResponseObject, error) {
	return nil, errNotImplemented
}

// UpdateWebhook: PATCH /webhooks/{webhookId} — Change an endpoint's URL, events or enabled state
func (s *Server) UpdateWebhook(_ context.Context, _ portalgen.UpdateWebhookRequestObject) (portalgen.UpdateWebhookResponseObject, error) {
	return nil, errNotImplemented
}

// ListWebhookDeliveries: GET /webhooks/{webhookId}/deliveries — Delivery log of an endpoint
func (s *Server) ListWebhookDeliveries(_ context.Context, _ portalgen.ListWebhookDeliveriesRequestObject) (portalgen.ListWebhookDeliveriesResponseObject, error) {
	return nil, errNotImplemented
}
