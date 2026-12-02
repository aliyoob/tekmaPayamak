package iam

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/db"
)

// Two-step verification is optional per admin: an admin turns it on from
// their own account (SetupOwnTOTP, then ConfirmOwnTOTP with the first
// code) and off again with their password (DisableOwnTOTP), unless
// settings.RequireAdminTOTP makes it mandatory. Another admin's TOTP is
// cleared with ResetTOTP.

func pendingTOTPAAD(id uuid.UUID) string { return "admin_users:" + id.String() + ":totp_pending" }

func activeTOTPAAD(id uuid.UUID) string { return "admin_users:" + id.String() + ":totp" }

// SetupOwnTOTP starts turning TOTP on for adminID: it stores a new pending
// secret (replacing an unconfirmed one) and returns it to scan. Nothing
// changes for login until ConfirmOwnTOTP. ErrTOTPAlreadyEnabled when on.
func (s *Service) SetupOwnTOTP(ctx context.Context, adminID string) (TOTPEnrollment, error) {
	uid, err := uuid.Parse(adminID)
	if err != nil {
		return TOTPEnrollment{}, ErrSessionInvalid
	}
	now := s.now()
	var out TOTPEnrollment
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var (
			email    string
			enrolled bool
		)
		if err := tx.QueryRow(ctx, `SELECT email, totp_secret_enc IS NOT NULL FROM admin_users WHERE id = $1 FOR UPDATE`,
			uid).Scan(&email, &enrolled); err != nil {
			if db.IsNotFound(err) {
				return ErrSessionInvalid
			}
			return err
		}
		if enrolled {
			return ErrTOTPAlreadyEnabled
		}
		secret, err := NewTOTPSecret()
		if err != nil {
			return err
		}
		enc, err := s.box.EncryptString(secret, pendingTOTPAAD(uid))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE admin_users SET totp_pending_secret_enc = $2, updated_at = $3 WHERE id = $1`,
			uid, enc, now); err != nil {
			return err
		}
		out = TOTPEnrollment{Secret: secret, OTPAuthURL: TOTPURL(s.cfg.Issuer, email, secret)}
		return nil
	})
	return out, err
}

// ConfirmOwnTOTP turns TOTP on for adminID when code matches the pending
// secret from SetupOwnTOTP; every later login then asks for a code.
// Errors: ErrTOTPSetupNotStarted, ErrTOTPAlreadyEnabled, ErrInvalidCode.
func (s *Service) ConfirmOwnTOTP(ctx context.Context, adminID, code string) error {
	uid, err := uuid.Parse(adminID)
	if err != nil {
		return ErrSessionInvalid
	}
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var (
			enrolled   bool
			pendingEnc *string
			lastStep   int64
		)
		if err := tx.QueryRow(ctx, `SELECT totp_secret_enc IS NOT NULL, totp_pending_secret_enc, totp_last_step
			FROM admin_users WHERE id = $1 FOR UPDATE`, uid).Scan(&enrolled, &pendingEnc, &lastStep); err != nil {
			if db.IsNotFound(err) {
				return ErrSessionInvalid
			}
			return err
		}
		switch {
		case enrolled:
			return ErrTOTPAlreadyEnabled
		case pendingEnc == nil:
			return ErrTOTPSetupNotStarted
		}
		secret, err := s.box.DecryptString(*pendingEnc, pendingTOTPAAD(uid))
		if err != nil {
			return err
		}
		step, ok := verifyTOTP(secret, code, now, lastStep)
		if !ok {
			return ErrInvalidCode
		}
		enc, err := s.box.EncryptString(secret, activeTOTPAAD(uid))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE admin_users SET totp_secret_enc = $2, totp_enrolled_at = $3, totp_last_step = $4,
			totp_pending_secret_enc = NULL, updated_at = $3 WHERE id = $1`, uid, enc, now, step); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "admin.totp_enable", EntityType: "admin", EntityID: adminID,
			After: map[string]any{"totpEnrolled": true}})
	})
}

// DisableOwnTOTP turns TOTP off for the session's admin after checking the
// current password; a wrong one counts as a failed login (as in
// ChangePassword: the account locks after MaxFailedLogins and its sessions
// are revoked). Errors: ErrTOTPNotEnabled, ErrTOTPRequired,
// ErrInvalidCurrentPassword, *RateLimitError.
func (s *Service) DisableOwnTOTP(ctx context.Context, sess Session, current string) error {
	uid, err := uuid.Parse(sess.AdminID)
	if err != nil {
		return ErrSessionInvalid
	}
	required, err := s.totpRequired(ctx)
	if err != nil {
		return err
	}
	now := s.now()
	var wrong, locked bool
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var (
			hash, status string
			lockedUntil  *time.Time
			enrolled     bool
		)
		if err := tx.QueryRow(ctx, `SELECT password_hash, status, locked_until, totp_secret_enc IS NOT NULL
			FROM admin_users WHERE id = $1 FOR UPDATE`, uid).Scan(&hash, &status, &lockedUntil, &enrolled); err != nil {
			if db.IsNotFound(err) {
				return ErrSessionInvalid
			}
			return err
		}
		if status == string(AdminLocked) && lockedUntil != nil && lockedUntil.After(now) {
			return &RateLimitError{RetryAfter: lockedUntil.Sub(now)}
		}
		switch {
		case !enrolled:
			return ErrTOTPNotEnabled
		case required:
			return ErrTOTPRequired
		}
		ok, err := VerifyPassword(current, hash)
		if err != nil {
			return err
		}
		if !ok {
			// Commit the failure count (the caller gets the error below).
			wrong = true
			if locked, err = s.recordFailure(ctx, tx, uid, now); err != nil {
				return err
			}
			if locked {
				return revokeSessions(ctx, tx, uid, "", now)
			}
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE admin_users SET totp_secret_enc = NULL, totp_enrolled_at = NULL, totp_last_step = 0,
			totp_pending_secret_enc = NULL, failed_logins = 0, updated_at = $2 WHERE id = $1`, uid, now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "admin.totp_disable", EntityType: "admin", EntityID: sess.AdminID,
			After: map[string]any{"totpEnrolled": false}})
	})
	switch {
	case err != nil:
		return err
	case locked:
		return &RateLimitError{RetryAfter: s.cfg.LockDuration}
	case wrong:
		return ErrInvalidCurrentPassword
	}
	return nil
}
