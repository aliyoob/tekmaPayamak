package customers

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/platform/db"
)

// ---------------------------------------------------------------- profile

// NormalizeEmail trims and validates an email address (lower-cased domain).
func NormalizeEmail(e string) (string, error) {
	e = strings.TrimSpace(e)
	a, err := mail.ParseAddress(e)
	if err != nil || a.Address != e || len(e) > 200 {
		return "", fmt.Errorf("%w: invalid email", ErrInvalidInput)
	}
	local, domain, ok := strings.Cut(e, "@")
	if !ok || local == "" || domain == "" {
		return "", fmt.Errorf("%w: invalid email", ErrInvalidInput)
	}
	return local + "@" + strings.ToLower(domain), nil
}

// EmailChange is the three-state email of a profile update: Set false =
// unchanged; Set with Value "" = remove the email.
type EmailChange struct {
	Set   bool
	Value string
}

// UpdateProfile changes userID's name (nil = unchanged) and email. A new
// email is unverified and gets a verification link by email. Errors:
// ErrInvalidInput.
func (s *Service) UpdateProfile(ctx context.Context, userID string, name *string, email EmailChange) (User, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return User{}, ErrSessionInvalid
	}
	var newName, newEmail string
	if name != nil {
		var ok bool
		if newName, ok = validName(*name, 2, 100); !ok {
			return User{}, fmt.Errorf("%w: name must be 2 to 100 characters", ErrInvalidInput)
		}
	}
	if email.Set && email.Value != "" {
		if newEmail, err = NormalizeEmail(email.Value); err != nil {
			return User{}, err
		}
	}
	now := s.now()
	var out User
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		before, err := scanUser(tx.QueryRow(ctx, `SELECT `+userCols+` FROM customer_users WHERE id = $1 FOR UPDATE`, uid))
		if err != nil {
			return err
		}
		set := []string{"updated_at = $2"}
		args := []any{uid, now}
		if name != nil && newName != before.Name {
			args = append(args, newName)
			set = append(set, fmt.Sprintf("name = $%d", len(args)))
		}
		sendLink := false
		if email.Set && !strings.EqualFold(newEmail, before.Email) {
			args = append(args, nullStr(newEmail))
			set = append(set, fmt.Sprintf("email = $%d", len(args)), "email_verified_at = NULL")
			sendLink = newEmail != ""
		}
		if len(set) == 1 {
			out = before
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_users SET `+strings.Join(set, ", ")+` WHERE id = $1`, args...); err != nil {
			return err
		}
		if out, err = s.GetUser(ctx, tx, userID); err != nil {
			return err
		}
		if sendLink {
			if err := s.sendEmailLink(ctx, tx, uid, out.Email, now); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "customer.profile_update", EntityType: "customer_user", EntityID: userID,
			Before: map[string]any{"name": before.Name, "email": before.Email},
			After:  map[string]any{"name": out.Name, "email": out.Email}})
	})
	return out, err
}

// sendEmailLink stores a verification token for email and enqueues the
// email carrying PortalOrigin/verify-email?token=….
func (s *Service) sendEmailLink(ctx context.Context, tx pgx.Tx, uid uuid.UUID, email string, now time.Time) error {
	tok, err := randomToken()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO customer_email_tokens (token_hash, user_id, email, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5)`, hashToken(tok), uid, email, now, now.Add(s.cfg.EmailTokenTTL)); err != nil {
		return err
	}
	if s.msg == nil {
		return nil
	}
	link := s.cfg.PortalOrigin + "/verify-email?token=" + url.QueryEscape(tok)
	body := "برای تأیید نشانی ایمیل خود در تکما پیامک این پیوند را باز کنید:\n\n" + link +
		"\n\nاین پیوند تا ۲۴ ساعت معتبر است. اگر شما این درخواست را نداده‌اید، این ایمیل را نادیده بگیرید."
	return s.msg.QueueEmail(ctx, tx, email, "تأیید ایمیل تکما پیامک", body)
}

// ResendEmailVerification sends a new verification link for userID's
// email. Errors: ErrNoEmail, ErrEmailVerified, *RateLimitError (once per
// EmailResendInterval).
func (s *Service) ResendEmailVerification(ctx context.Context, userID string) error {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return ErrSessionInvalid
	}
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		u, err := scanUser(tx.QueryRow(ctx, `SELECT `+userCols+` FROM customer_users WHERE id = $1 FOR UPDATE`, uid))
		if err != nil {
			return err
		}
		switch {
		case u.Email == "":
			return ErrNoEmail
		case u.EmailVerified:
			return ErrEmailVerified
		}
		var last *time.Time
		if err := tx.QueryRow(ctx, `SELECT max(created_at) FROM customer_email_tokens WHERE user_id = $1`, uid).Scan(&last); err != nil {
			return err
		}
		if last != nil && last.Add(s.cfg.EmailResendInterval).After(now) {
			return &RateLimitError{RetryAfter: max(last.Add(s.cfg.EmailResendInterval).Sub(now), time.Second)}
		}
		if err := s.sendEmailLink(ctx, tx, uid, u.Email, now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "customer.email_resend", EntityType: "customer_user", EntityID: userID})
	})
}

// VerifyEmail confirms the email of a verification link. Errors:
// ErrNotFound (unknown token), ErrTokenExpired (expired or used, or the
// user changed the email since).
func (s *Service) VerifyEmail(ctx context.Context, token string) error {
	if token == "" || len(token) > 200 {
		return ErrNotFound
	}
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var (
			uid           uuid.UUID
			email         string
			expires       time.Time
			used          *time.Time
			current, name string
		)
		err := tx.QueryRow(ctx, `SELECT t.user_id, t.email, t.expires_at, t.used_at, coalesce(u.email, ''), u.name
			FROM customer_email_tokens t JOIN customer_users u ON u.id = t.user_id
			WHERE t.token_hash = $1 FOR UPDATE`, hashToken(token)).Scan(&uid, &email, &expires, &used, &current, &name)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if used != nil || !expires.After(now) || !strings.EqualFold(email, current) {
			return ErrTokenExpired
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_email_tokens SET used_at = $2 WHERE token_hash = $1`, hashToken(token), now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_users SET email_verified_at = $2, updated_at = $2 WHERE id = $1`, uid, now); err != nil {
			return err
		}
		return audit.Record(asCustomer(ctx, uid.String(), name, ""), tx, now, audit.Entry{Action: "customer.email_verify",
			EntityType: "customer_user", EntityID: uid.String(), After: map[string]any{"email": email}})
	})
}

// ---------------------------------------------------------------- TOTP

// TOTP parameters are RFC 6238's defaults (iam's): 6 digits, 30-second
// steps, one step of clock skew either way; each code works once.
const totpSkew = 1

func pendingTOTPAAD(id uuid.UUID) string { return "customer_users:" + id.String() + ":totp_pending" }
func activeTOTPAAD(id uuid.UUID) string  { return "customer_users:" + id.String() + ":totp" }

// verifyTOTP checks code against secret at now, accepting totpSkew steps
// either way but only steps after lastStep. It returns the matched step.
func verifyTOTP(secret, code string, now time.Time, lastStep int64) (int64, bool) {
	if len(code) != 6 {
		return 0, false
	}
	cur := iam.TOTPStep(now)
	matched, ok := int64(0), false
	for d := int64(-totpSkew); d <= totpSkew; d++ {
		step := cur + d
		want, err := iam.TOTPCode(secret, step)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 && step > lastStep && !ok {
			matched, ok = step, true
		}
	}
	return matched, ok
}

// TOTPEnrollment is a new secret to scan.
type TOTPEnrollment struct {
	Secret     string
	OTPAuthURL string
}

// SetupTOTP stores a new pending secret for userID (replacing an
// unconfirmed one) and returns it; it is active after ConfirmTOTP.
// ErrTOTPEnabled when two-step verification is already on.
func (s *Service) SetupTOTP(ctx context.Context, userID string) (TOTPEnrollment, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return TOTPEnrollment{}, ErrSessionInvalid
	}
	now := s.now()
	var out TOTPEnrollment
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var mobile string
		var enabled bool
		if err := tx.QueryRow(ctx, `SELECT mobile, totp_secret_enc IS NOT NULL FROM customer_users WHERE id = $1 FOR UPDATE`, uid).
			Scan(&mobile, &enabled); err != nil {
			if db.IsNotFound(err) {
				return ErrSessionInvalid
			}
			return err
		}
		if enabled {
			return ErrTOTPEnabled
		}
		secret, err := iam.NewTOTPSecret()
		if err != nil {
			return err
		}
		enc, err := s.box.EncryptString(secret, pendingTOTPAAD(uid))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_users SET totp_pending_secret_enc = $2, updated_at = $3 WHERE id = $1`,
			uid, enc, now); err != nil {
			return err
		}
		out = TOTPEnrollment{Secret: secret, OTPAuthURL: iam.TOTPURL(s.cfg.Issuer, mobile, secret)}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "customer.totp_setup", EntityType: "customer_user", EntityID: userID})
	})
	return out, err
}

// ConfirmTOTP turns two-step verification on when code matches the
// pending secret. Errors: ErrNoPendingTOTP, ErrTOTPEnabled, ErrInvalidCode.
func (s *Service) ConfirmTOTP(ctx context.Context, userID, code string) error {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return ErrSessionInvalid
	}
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var (
			enabled  bool
			pending  *string
			lastStep int64
		)
		if err := tx.QueryRow(ctx, `SELECT totp_secret_enc IS NOT NULL, totp_pending_secret_enc, totp_last_step
			FROM customer_users WHERE id = $1 FOR UPDATE`, uid).Scan(&enabled, &pending, &lastStep); err != nil {
			if db.IsNotFound(err) {
				return ErrSessionInvalid
			}
			return err
		}
		switch {
		case enabled:
			return ErrTOTPEnabled
		case pending == nil:
			return ErrNoPendingTOTP
		}
		secret, err := s.box.DecryptString(*pending, pendingTOTPAAD(uid))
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
		if _, err := tx.Exec(ctx, `UPDATE customer_users SET totp_secret_enc = $2, totp_enabled_at = $3, totp_last_step = $4,
			totp_pending_secret_enc = NULL, updated_at = $3 WHERE id = $1`, uid, enc, now, step); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "customer.totp_enable", EntityType: "customer_user", EntityID: userID,
			After: map[string]any{"totpEnabled": true}})
	})
}

// DisableTOTP turns two-step verification off after checking the current
// password (a wrong one counts like a failed login: ErrInvalidCredentials,
// or *RateLimitError once the user locks). ErrTOTPNotEnabled when off.
func (s *Service) DisableTOTP(ctx context.Context, userID, password string) error {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return ErrSessionInvalid
	}
	now := s.now()
	var wrong, locked bool
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var enabled bool
		if err := tx.QueryRow(ctx, `SELECT totp_secret_enc IS NOT NULL FROM customer_users WHERE id = $1`, uid).Scan(&enabled); err != nil {
			if db.IsNotFound(err) {
				return ErrSessionInvalid
			}
			return err
		}
		if !enabled {
			return ErrTOTPNotEnabled
		}
		_, _, w, l, err := s.checkCurrentPassword(ctx, tx, uid, password, now)
		wrong, locked = w, l
		if err != nil || wrong {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_users SET totp_secret_enc = NULL, totp_pending_secret_enc = NULL, totp_enabled_at = NULL,
			failed_logins = 0, updated_at = $2 WHERE id = $1`, uid, now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "customer.totp_disable", EntityType: "customer_user", EntityID: userID,
			After: map[string]any{"totpEnabled": false}})
	})
	switch {
	case err != nil:
		return err
	case locked:
		return &RateLimitError{RetryAfter: s.cfg.LockDuration}
	case wrong:
		return ErrInvalidCredentials
	}
	return nil
}
