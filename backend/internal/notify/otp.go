package notify

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/logx"
	"tekmapayamak/internal/platform/msisdn"
)

// CodeLength is the number of digits of a one-time code.
const CodeLength = 5

// validPurpose reports whether p is a defined Purpose.
func validPurpose(p Purpose) bool {
	switch p {
	case PurposeSignup, PurposeLogin, PurposeReset, PurposeCommitment:
		return true
	}
	return false
}

// newCode returns a uniformly random CodeLength-digit code.
func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(100_000))
	if err != nil {
		return "", fmt.Errorf("notify: code: %w", err)
	}
	return fmt.Sprintf("%0*d", CodeLength, n.Int64()), nil
}

// codeHash binds a code to its challenge and purpose, so a stored hash is
// useless for any other challenge.
func codeHash(challengeID string, purpose Purpose, code string) string {
	sum := sha256.Sum256([]byte(challengeID + "|" + string(purpose) + "|" + code))
	return hex.EncodeToString(sum[:])
}

// codeText is the SMS that carries a code. The code is the first run of
// digits in the text (the portal's dev tools and WebOTP-like autofill rely
// on it).
func codeText(p Purpose, code string) string {
	var what string
	switch p {
	case PurposeSignup:
		what = "کد ثبت‌نام شما در تکما پیامک"
	case PurposeLogin:
		what = "کد ورود شما به تکما پیامک"
	case PurposeReset:
		what = "کد بازیابی رمز تکما پیامک"
	default:
		what = "کد امضای تعهدنامه تکما پیامک"
	}
	return what + ": " + code + "\nاین کد را به هیچ‌کس ندهید."
}

// advisoryLock serializes the limit checks of one key until tx ends.
func advisoryLock(ctx context.Context, tx pgx.Tx, key string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, key)
	return err
}

// Start implements OTP. Limits (checked in this order, each a
// *RateLimitError): one code per mobile and purpose per ResendAfter,
// MobileHourly codes per mobile per hour (all purposes), IPHourly codes per
// client IP per hour. Challenges started with send = false count the same.
// In dev/test a sent code is also recorded in the dev outbox. When the SMS
// cannot be sent the challenge is dropped (it does not count) and the error
// returned.
func (s *Service) Start(ctx context.Context, purpose Purpose, mobile, ip string, send bool) (Challenge, error) {
	if !validPurpose(purpose) {
		return Challenge{}, fmt.Errorf("notify: unknown purpose %q", purpose)
	}
	m, err := msisdn.Normalize(mobile)
	if err != nil {
		return Challenge{}, ErrInvalidMobile
	}
	if send && s.sms == nil && !s.cfg.DevOutbox {
		return Challenge{}, ErrNoSMSSender
	}
	code, err := newCode()
	if err != nil {
		return Challenge{}, err
	}
	id := uuid.New() // random (v4): the challenge id is handed to the client
	now := s.now()
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := advisoryLock(ctx, tx, "notify.otp.mobile:"+m); err != nil {
			return err
		}
		if ip != "" {
			if err := advisoryLock(ctx, tx, "notify.otp.ip:"+ip); err != nil {
				return err
			}
		}
		if err := s.checkLimits(ctx, tx, purpose, m, ip, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO notify_otp_challenges (id, purpose, msisdn, ip, code_hash, sent, created_at, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			id, string(purpose), m, nullStr(ip), codeHash(id.String(), purpose, code), send, now, now.Add(s.cfg.CodeTTL)); err != nil {
			return err
		}
		if send && s.cfg.DevOutbox {
			return s.recordOutbox(ctx, tx, "sms", m, "", codeText(purpose, code), now)
		}
		return nil
	})
	if err != nil {
		return Challenge{}, err
	}
	if send && s.sms != nil {
		if err := s.sms.SendSMS(ctx, m, codeText(purpose, code), "otp:"+id.String()); err != nil {
			s.log.ErrorContext(ctx, "one-time code SMS failed", logx.MSISDN("mobile", m), "purpose", string(purpose), "err", err)
			if _, derr := s.pool.Exec(context.WithoutCancel(ctx), `DELETE FROM notify_otp_challenges WHERE id = $1`, id); derr != nil {
				s.log.ErrorContext(ctx, "dropping an unsent challenge", "err", derr)
			}
			return Challenge{}, fmt.Errorf("notify: send code: %w", err)
		}
	}
	return Challenge{ID: id.String(), ExpiresIn: s.cfg.CodeTTL, ResendIn: s.cfg.ResendAfter, CodeLength: CodeLength}, nil
}

// checkLimits returns a *RateLimitError when a new code for m (purpose)
// from ip would exceed a limit at now.
func (s *Service) checkLimits(ctx context.Context, q db.Querier, purpose Purpose, m, ip string, now time.Time) error {
	var last *time.Time
	if err := q.QueryRow(ctx, `SELECT max(created_at) FROM notify_otp_challenges
		WHERE msisdn = $1 AND purpose = $2 AND created_at > $3`, m, string(purpose), now.Add(-s.cfg.ResendAfter)).Scan(&last); err != nil {
		return err
	}
	if last != nil {
		return &RateLimitError{RetryAfter: retryAfter(last.Add(s.cfg.ResendAfter), now)}
	}
	hourAgo := now.Add(-time.Hour)
	count := func(sql string, arg string) (int, *time.Time, error) {
		var n int
		var oldest *time.Time
		err := q.QueryRow(ctx, sql, arg, hourAgo).Scan(&n, &oldest)
		return n, oldest, err
	}
	n, oldest, err := count(`SELECT count(*), min(created_at) FROM notify_otp_challenges WHERE msisdn = $1 AND created_at > $2`, m)
	if err != nil {
		return err
	}
	if n >= s.cfg.MobileHourly && oldest != nil {
		return &RateLimitError{RetryAfter: retryAfter(oldest.Add(time.Hour), now)}
	}
	if ip == "" {
		return nil
	}
	n, oldest, err = count(`SELECT count(*), min(created_at) FROM notify_otp_challenges WHERE ip = $1 AND created_at > $2`, ip)
	if err != nil {
		return err
	}
	if n >= s.cfg.IPHourly && oldest != nil {
		// The IP's window ends when its oldest code in it is an hour old.
		return &RateLimitError{RetryAfter: retryAfter(oldest.Add(time.Hour), now)}
	}
	return nil
}

// retryAfter is until - now, at least one second.
func retryAfter(until, now time.Time) time.Duration {
	return max(until.Sub(now), time.Second)
}

// Verify implements OTP. Errors: ErrChallengeExpired (unknown, expired,
// consumed or another purpose's challenge), ErrInvalidCode (wrong code, or
// a challenge started with send = false; the attempt is counted) and, once
// MaxAttempts wrong codes were tried, *RateLimitError until a new code may
// be requested (the challenge stays locked until it expires).
func (s *Service) Verify(ctx context.Context, challengeID string, purpose Purpose, code string) (string, error) {
	id, err := uuid.Parse(challengeID)
	if err != nil {
		return "", ErrChallengeExpired
	}
	now := s.now()
	var (
		mobile string
		wrong  bool
	)
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var (
			p, hash         string
			sent            bool
			attempts        int
			created, expiry time.Time
			consumed        *time.Time
		)
		err := tx.QueryRow(ctx, `SELECT purpose, msisdn, code_hash, sent, attempts, created_at, expires_at, consumed_at
			FROM notify_otp_challenges WHERE id = $1 FOR UPDATE`, id).
			Scan(&p, &mobile, &hash, &sent, &attempts, &created, &expiry, &consumed)
		if db.IsNotFound(err) {
			return ErrChallengeExpired
		}
		if err != nil {
			return err
		}
		if Purpose(p) != purpose || consumed != nil || !expiry.After(now) {
			return ErrChallengeExpired
		}
		if attempts >= s.cfg.MaxAttempts {
			return &RateLimitError{RetryAfter: retryAfter(created.Add(s.cfg.ResendAfter), now)}
		}
		ok := sent && len(code) == CodeLength &&
			subtle.ConstantTimeCompare([]byte(codeHash(id.String(), purpose, code)), []byte(hash)) == 1
		if !ok {
			wrong = true
			_, err := tx.Exec(ctx, `UPDATE notify_otp_challenges SET attempts = attempts + 1 WHERE id = $1`, id)
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE notify_otp_challenges SET consumed_at = $2 WHERE id = $1`, id, now)
		return err
	})
	if err != nil {
		return "", err
	}
	if wrong {
		return "", ErrInvalidCode
	}
	return mobile, nil
}

// recordOutbox stores a dev outbox entry (dev/test only).
func (s *Service) recordOutbox(ctx context.Context, q db.Querier, channel, to, subject, body string, now time.Time) error {
	_, err := q.Exec(ctx, `INSERT INTO notify_dev_outbox (id, channel, recipient, subject, body, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)`, ids.New(), channel, to, nullStr(subject), body, now)
	return err
}

// OutboxItem is one dev outbox entry.
type OutboxItem struct {
	Channel   string
	To        string
	Subject   string
	Body      string
	CreatedAt time.Time
}

// DevOutbox lists the dev outbox newest first, for recipient to ("" = all),
// at most limit items. It returns nothing unless Config.DevOutbox is set.
func (s *Service) DevOutbox(ctx context.Context, to string, limit int) ([]OutboxItem, error) {
	if !s.cfg.DevOutbox {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT channel, recipient, coalesce(subject, ''), body, created_at FROM notify_dev_outbox
		WHERE ($1::text IS NULL OR recipient = $1) ORDER BY id DESC LIMIT $2`, nullStr(to), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (OutboxItem, error) {
		var it OutboxItem
		err := r.Scan(&it.Channel, &it.To, &it.Subject, &it.Body, &it.CreatedAt)
		it.CreatedAt = it.CreatedAt.UTC()
		return it, err
	})
}
