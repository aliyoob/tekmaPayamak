package customers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/tenant"
)

// Session is a portal login.
type Session struct {
	ID     string
	UserID string
	// TenantID is the active account ("" when the user belongs to none).
	TenantID string
	// Token is the cookie value; only set when the session opens.
	Token     string
	CSRFToken string
	Remember  bool
	IP        string
	UserAgent string
	CreatedAt time.Time
	// LastSeenAt and IdleExpiresAt: the session ends at IdleExpiresAt
	// unless a request slides it (or at ExpiresAt, whichever is first).
	LastSeenAt    time.Time
	IdleExpiresAt time.Time
	ExpiresAt     time.Time
}

// idle is the idle timeout of a session.
func (s *Service) idle(remember bool) time.Duration {
	if remember {
		return s.cfg.RememberIdle
	}
	return s.cfg.SessionIdle
}

// idleExpiry is when a session last seen at lastSeen ends.
func (s *Service) idleExpiry(remember bool, lastSeen, expires time.Time) time.Time {
	t := lastSeen.Add(s.idle(remember))
	if expires.Before(t) {
		return expires
	}
	return t
}

// ---------------------------------------------------------------- signup

// SignupInput is a new user with its account. Mobile must have been
// verified with a signup code by the caller.
type SignupInput struct {
	Mobile      string
	Name        string
	Password    string
	AccountType tenant.Type
	// AccountName names the account; "" = Name.
	AccountName string
	IP          string
	UserAgent   string
}

// validName trims n and checks it has min..max characters.
func validName(n string, min, max int) (string, bool) {
	n = strings.TrimSpace(n)
	c := utf8.RuneCountInString(n)
	return n, c >= min && c <= max && !strings.ContainsRune(n, 0)
}

// Signup creates the user, a customer account in pending_kyc (KYC level 0,
// contact mobile = the user's) with the user as its owner, and a session.
// Errors: ErrMobileRegistered, ErrWeakPassword, ErrInvalidMobile,
// ErrInvalidInput.
//
// The user row is inserted first and its transaction held open while the
// tenant is created (tenant.Service.Create commits on its own), so a
// concurrent signup of the same mobile waits on the user's unique key and
// fails before creating an account. If the transaction fails after the
// tenant was created, the orphan tenant is closed.
func (s *Service) Signup(ctx context.Context, in SignupInput) (Session, error) {
	m, err := msisdn.Normalize(in.Mobile)
	if err != nil {
		return Session{}, ErrInvalidMobile
	}
	name, ok := validName(in.Name, 2, 100)
	if !ok {
		return Session{}, fmt.Errorf("%w: name must be 2 to 100 characters", ErrInvalidInput)
	}
	accountName := name
	if in.AccountName != "" {
		if accountName, ok = validName(in.AccountName, 2, 150); !ok {
			return Session{}, fmt.Errorf("%w: account name must be 2 to 150 characters", ErrInvalidInput)
		}
	}
	if in.AccountType != tenant.TypeIndividual && in.AccountType != tenant.TypeCompany {
		return Session{}, fmt.Errorf("%w: account type", ErrInvalidInput)
	}
	if err := CheckPasswordStrength(in.Password, m); err != nil {
		return Session{}, err
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		return Session{}, err
	}
	now := s.now()
	uid := ids.New()
	var (
		sess   Session
		record tenant.Record
	)
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO customer_users (id, mobile, name, password_hash, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $5)`, uid, m, name, hash, now)
		if db.IsUniqueViolation(err, "customer_users_mobile_key") {
			return ErrMobileRegistered
		}
		if err != nil {
			return err
		}
		if s.tenants == nil {
			return errors.New("customers: no tenant service")
		}
		record, err = s.tenants.Create(asCustomer(ctx, uid.String(), name, ""), tenant.CreateInput{
			Name: accountName, Type: in.AccountType, ContactName: name, ContactMobile: m,
		})
		if err != nil {
			return fmt.Errorf("customers: create account: %w", err)
		}
		tid, err := uuid.Parse(record.ID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO customer_memberships (tenant_id, user_id, role, created_at, updated_at)
			VALUES ($1, $2, 'owner', $3, $3)`, tid, uid, now); err != nil {
			return err
		}
		actx := asCustomer(ctx, uid.String(), name, record.ID)
		if sess, err = s.openSession(actx, tx, uid, record.ID, false, in.IP, in.UserAgent, now); err != nil {
			return err
		}
		return audit.Record(actx, tx, now, audit.Entry{Action: "customer.signup", EntityType: "customer_user", EntityID: uid.String(),
			After: map[string]any{"name": name, "accountId": record.ID, "accountType": in.AccountType, "role": RoleOwner}})
	})
	if err != nil {
		if record.ID != "" {
			if _, cerr := s.tenants.SetStatus(context.WithoutCancel(ctx), record.ID, tenant.StatusClosed, "signup failed"); cerr != nil {
				s.log.ErrorContext(ctx, "closing the account of a failed signup", "tenant_id", record.ID, "err", cerr)
			}
		}
		return Session{}, err
	}
	return sess, nil
}

// ---------------------------------------------------------------- sessions

// openSession starts a session of userID in tx with tenantID active ("" =
// none) and audits auth.login with the actor in ctx.
func (s *Service) openSession(ctx context.Context, tx pgx.Tx, userID uuid.UUID, tenantID string, remember bool, ip, userAgent string, now time.Time) (Session, error) {
	tok, err := randomToken()
	if err != nil {
		return Session{}, err
	}
	csrf, err := randomToken()
	if err != nil {
		return Session{}, err
	}
	sess := Session{
		ID: ids.NewString(), UserID: userID.String(), TenantID: tenantID, Token: tok, CSRFToken: csrf, Remember: remember,
		IP: ip, UserAgent: truncate(userAgent, 300), CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(s.cfg.SessionAbsolute),
	}
	sess.IdleExpiresAt = s.idleExpiry(remember, now, sess.ExpiresAt)
	var tid any
	if tenantID != "" {
		tid = tenantID
	}
	if _, err := tx.Exec(ctx, `INSERT INTO customer_sessions (id, token_hash, user_id, tenant_id, csrf_token, remember, ip,
			user_agent, created_at, last_seen_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9, $10)`,
		sess.ID, hashToken(tok), userID, tid, csrf, remember, nullStr(ip), nullStr(sess.UserAgent), now, sess.ExpiresAt); err != nil {
		return Session{}, err
	}
	return sess, nil
}

// defaultTenant picks the account a new session starts in: the one of the
// user's latest session if still a member, else an owned one, else the
// oldest membership ("" when none).
func defaultTenant(ctx context.Context, q db.Querier, userID uuid.UUID) (string, error) {
	var tid uuid.UUID
	err := q.QueryRow(ctx, `SELECT m.tenant_id FROM customer_memberships m WHERE m.user_id = $1
		ORDER BY (m.tenant_id IS NOT DISTINCT FROM (SELECT s.tenant_id FROM customer_sessions s
		          WHERE s.user_id = $1 AND s.tenant_id IS NOT NULL ORDER BY s.id DESC LIMIT 1)) DESC,
		         (m.role = 'owner') DESC, m.created_at, m.tenant_id
		LIMIT 1`, userID).Scan(&tid)
	if db.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return tid.String(), nil
}

// Authenticate implements SessionAuthenticator: it resolves a cookie value
// to the session's principal, sliding the idle timeout (at most once a
// minute). A session whose active account the user left acts in no
// account. ErrSessionInvalid for an unknown, revoked or expired session.
func (s *Service) Authenticate(ctx context.Context, token string) (Authenticated, error) {
	if token == "" || len(token) > 200 {
		return Authenticated{}, ErrSessionInvalid
	}
	now := s.now()
	var (
		sid, uid           uuid.UUID
		tenantID, csrf     string
		remember           bool
		lastSeen, expires  time.Time
		name, mobile, role string
	)
	err := s.pool.QueryRow(ctx, `SELECT s.id, s.user_id, coalesce(s.tenant_id::text, ''), s.csrf_token, s.remember,
			s.last_seen_at, s.expires_at, u.name, u.mobile, coalesce(m.role, '')
		FROM customer_sessions s
		JOIN customer_users u ON u.id = s.user_id
		LEFT JOIN customer_memberships m ON m.tenant_id = s.tenant_id AND m.user_id = s.user_id
		WHERE s.token_hash = $1 AND s.revoked_at IS NULL`, hashToken(token)).
		Scan(&sid, &uid, &tenantID, &csrf, &remember, &lastSeen, &expires, &name, &mobile, &role)
	if db.IsNotFound(err) {
		return Authenticated{}, ErrSessionInvalid
	}
	if err != nil {
		return Authenticated{}, err
	}
	if !s.idleExpiry(remember, lastSeen, expires).After(now) {
		return Authenticated{}, ErrSessionInvalid
	}
	if role == "" {
		tenantID = ""
	}
	if now.Sub(lastSeen) > time.Minute {
		if _, err := s.pool.Exec(ctx, `UPDATE customer_sessions SET last_seen_at = $2 WHERE id = $1`, sid, now); err != nil {
			return Authenticated{}, err
		}
	}
	return Authenticated{
		Principal: Principal{UserID: uid.String(), UserName: name, Mobile: mobile, SessionID: sid.String(),
			TenantID: tenantID, Role: Role(role)},
		CSRFToken: csrf,
	}, nil
}

// GetSession returns the live session id of userID (ErrNotFound when it
// is revoked or expired).
func (s *Service) GetSession(ctx context.Context, userID, sessionID string) (Session, error) {
	list, err := s.ListSessions(ctx, userID)
	if err != nil {
		return Session{}, err
	}
	for _, ss := range list {
		if ss.ID == sessionID {
			return ss, nil
		}
	}
	return Session{}, ErrNotFound
}

// ListSessions returns userID's live sessions, newest first (at most 100).
func (s *Service) ListSessions(ctx context.Context, userID string) ([]Session, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, ErrNotFound
	}
	now := s.now()
	rows, err := s.pool.Query(ctx, `SELECT id, coalesce(tenant_id::text, ''), remember, coalesce(ip, ''), coalesce(user_agent, ''),
			created_at, last_seen_at, expires_at
		FROM customer_sessions WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > $2
		ORDER BY id DESC LIMIT 200`, uid, now)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Session, error) {
		var ss Session
		var id uuid.UUID
		if err := r.Scan(&id, &ss.TenantID, &ss.Remember, &ss.IP, &ss.UserAgent, &ss.CreatedAt, &ss.LastSeenAt, &ss.ExpiresAt); err != nil {
			return ss, err
		}
		ss.ID, ss.UserID = id.String(), userID
		ss.CreatedAt, ss.LastSeenAt, ss.ExpiresAt = ss.CreatedAt.UTC(), ss.LastSeenAt.UTC(), ss.ExpiresAt.UTC()
		ss.IdleExpiresAt = s.idleExpiry(ss.Remember, ss.LastSeenAt, ss.ExpiresAt)
		return ss, nil
	})
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, ss := range all {
		if ss.IdleExpiresAt.After(now) && len(out) < 100 {
			out = append(out, ss)
		}
	}
	return out, nil
}

// RevokeSession ends sessionID of userID (ErrNotFound for another user's,
// a revoked or an expired session).
func (s *Service) RevokeSession(ctx context.Context, userID, sessionID string) error {
	if _, err := s.GetSession(ctx, userID, sessionID); err != nil {
		return err
	}
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE customer_sessions SET revoked_at = $3 WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL`,
			sessionID, userID, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "session.revoke", EntityType: "customer_session", EntityID: sessionID})
	})
}

// Logout revokes sessionID (a no-op for an already revoked one).
func (s *Service) Logout(ctx context.Context, sessionID string) error {
	sid, err := uuid.Parse(sessionID)
	if err != nil {
		return nil
	}
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var userID string
		err := tx.QueryRow(ctx, `UPDATE customer_sessions SET revoked_at = $2 WHERE id = $1 AND revoked_at IS NULL
			RETURNING user_id::text`, sid, now).Scan(&userID)
		if db.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "auth.logout", EntityType: "customer_user", EntityID: userID})
	})
}

// SwitchAccount makes tenantID the active account of sessionID (userID
// must be a member: ErrNotFound otherwise).
func (s *Service) SwitchAccount(ctx context.Context, userID, sessionID, tenantID string) error {
	role, err := s.RoleIn(ctx, s.pool, tenantID, userID)
	if err != nil {
		return err
	}
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE customer_sessions SET tenant_id = $3 WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL`,
			sessionID, userID, tenantID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrSessionInvalid
		}
		a := audit.ActorFrom(ctx)
		actx := asCustomer(ctx, userID, a.Name, tenantID)
		return audit.Record(actx, tx, now, audit.Entry{Action: "auth.switch_account", EntityType: "customer_user", EntityID: userID,
			After: map[string]any{"accountId": tenantID, "role": role}})
	})
}

// revokeSessions revokes every live session of userID except keep ("" =
// none); with tenantID set, only the sessions active in that account.
func revokeSessions(ctx context.Context, q db.Querier, userID uuid.UUID, keep, tenantID string, now time.Time) error {
	_, err := q.Exec(ctx, `UPDATE customer_sessions SET revoked_at = $2
		WHERE user_id = $1 AND revoked_at IS NULL AND ($3::uuid IS NULL OR id <> $3) AND ($4::uuid IS NULL OR tenant_id = $4)`,
		userID, now, nullStr(keep), nullStr(tenantID))
	return err
}

// ---------------------------------------------------------------- login

// Next steps of a login.
const (
	NextDone = "done" // logged in: LoginResult.Session is open
	NextTOTP = "totp" // send the authenticator code with ChallengeID
)

// LoginResult is the outcome of a credential check.
type LoginResult struct {
	Next        string
	ChallengeID string  // NextTOTP
	Session     Session // NextDone
}

// loginUser is what a login needs of a user.
type loginUser struct {
	id          uuid.UUID
	name        string
	hash        string
	lockedUntil *time.Time
	failed      int
	totp        bool
}

func (s *Service) loadLoginUser(ctx context.Context, q db.Querier, mobile string) (loginUser, error) {
	var u loginUser
	err := q.QueryRow(ctx, `SELECT id, name, password_hash, locked_until, failed_logins, totp_secret_enc IS NOT NULL
		FROM customer_users WHERE mobile = $1`, mobile).Scan(&u.id, &u.name, &u.hash, &u.lockedUntil, &u.failed, &u.totp)
	if db.IsNotFound(err) {
		return u, ErrNotFound
	}
	return u, err
}

// Login checks mobile and password. A user with two-step verification on
// gets a NextTOTP challenge; otherwise a session opens (remember: 7-day
// idle timeout). Errors: ErrInvalidCredentials (unknown mobile or wrong
// password, indistinguishable), *RateLimitError (the user is locked after
// MaxFailedLogins failures for LockDuration; an unknown mobile is
// throttled the same way in memory; a client IP over IPMaxFailures is
// refused for mobiles that failed recently).
func (s *Service) Login(ctx context.Context, mobile, password string, remember bool, ip, userAgent string) (LoginResult, error) {
	now := s.now()
	m, err := msisdn.Normalize(mobile)
	var u loginUser
	if err != nil {
		m, err = strings.TrimSpace(mobile), ErrNotFound
	} else {
		u, err = s.loadLoginUser(ctx, s.pool, m)
	}
	if errors.Is(err, ErrNotFound) {
		key := identKey(m)
		if d, blocked := s.identLimit.blocked(key, now); blocked {
			return LoginResult{}, &RateLimitError{RetryAfter: d}
		}
		if err := s.ipGate(ip, s.identLimit.failures(key, now) > 0, now); err != nil {
			return LoginResult{}, err
		}
		_, _ = verifyPassword(password, dummyHash())
		s.noteFailure(ip, key, now)
		return LoginResult{}, ErrInvalidCredentials
	}
	if err != nil {
		return LoginResult{}, err
	}
	if err := lockedFor(u.lockedUntil, now); err != nil {
		return LoginResult{}, err
	}
	if err := s.ipGate(ip, u.failed > 0, now); err != nil {
		return LoginResult{}, err
	}
	ok, err := verifyPassword(password, u.hash)
	if err != nil {
		return LoginResult{}, err
	}
	if !ok {
		s.noteFailure(ip, "", now)
		if _, err := s.recordFailure(ctx, s.pool, u.id, now); err != nil {
			return LoginResult{}, err
		}
		return LoginResult{}, ErrInvalidCredentials
	}
	return s.afterFirstFactor(ctx, u, "password", remember, ip, userAgent, now)
}

// LoginWithVerifiedMobile logs in the user of mobile, which the caller
// verified with a login code. A login code proves the phone, so it also
// clears a password lock; two-step verification still applies (NextTOTP).
// ErrInvalidCredentials when no user has the mobile.
func (s *Service) LoginWithVerifiedMobile(ctx context.Context, mobile string, remember bool, ip, userAgent string) (LoginResult, error) {
	m, err := msisdn.Normalize(mobile)
	if err != nil {
		return LoginResult{}, ErrInvalidCredentials
	}
	u, err := s.loadLoginUser(ctx, s.pool, m)
	if errors.Is(err, ErrNotFound) {
		return LoginResult{}, ErrInvalidCredentials
	}
	if err != nil {
		return LoginResult{}, err
	}
	u.lockedUntil = nil
	return s.afterFirstFactor(ctx, u, "otp", remember, ip, userAgent, s.now())
}

// afterFirstFactor opens a TOTP challenge for a user with two-step
// verification, or completes the login.
func (s *Service) afterFirstFactor(ctx context.Context, u loginUser, method string, remember bool, ip, userAgent string, now time.Time) (LoginResult, error) {
	if !u.totp {
		sess, err := s.completeLogin(ctx, u.id, method, remember, ip, userAgent, 0, now)
		if err != nil {
			return LoginResult{}, err
		}
		return LoginResult{Next: NextDone, Session: sess}, nil
	}
	id := uuid.New() // random (v4): handed to the client
	if _, err := s.pool.Exec(ctx, `DELETE FROM customer_login_challenges WHERE expires_at < $1`, now.Add(-24*time.Hour)); err != nil {
		return LoginResult{}, err
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO customer_login_challenges (id, user_id, remember, method, ip, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, u.id, remember, method, nullStr(ip), now, now.Add(s.cfg.ChallengeTTL)); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Next: NextTOTP, ChallengeID: id.String()}, nil
}

// completeLogin clears failed attempts, opens a session in the default
// account and audits auth.login; a login from a device (user agent) the
// user never used before is notified (KindLoginNewDevice). totpStep > 0
// records the TOTP step used.
func (s *Service) completeLogin(ctx context.Context, uid uuid.UUID, method string, remember bool, ip, userAgent string, totpStep int64, now time.Time) (Session, error) {
	var sess Session
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var name string
		set := `failed_logins = 0, locked_until = NULL, last_login_at = $2, updated_at = $2`
		args := []any{uid, now}
		if totpStep > 0 {
			set += `, totp_last_step = $3`
			args = append(args, totpStep)
		}
		if err := tx.QueryRow(ctx, `UPDATE customer_users SET `+set+` WHERE id = $1 RETURNING name`, args...).Scan(&name); err != nil {
			return err
		}
		tid, err := defaultTenant(ctx, tx, uid)
		if err != nil {
			return err
		}
		var known bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_sessions WHERE user_id = $1 AND user_agent IS NOT DISTINCT FROM $2)`,
			uid, nullStr(truncate(userAgent, 300))).Scan(&known); err != nil {
			return err
		}
		actx := asCustomer(ctx, uid.String(), name, tid)
		if sess, err = s.openSession(actx, tx, uid, tid, remember, ip, userAgent, now); err != nil {
			return err
		}
		if err := audit.Record(actx, tx, now, audit.Entry{Action: "auth.login", EntityType: "customer_user", EntityID: uid.String(),
			After: map[string]any{"method": method, "twoStep": totpStep > 0, "remember": remember}}); err != nil {
			return err
		}
		if !known && tid != "" && s.msg != nil {
			body := "ورودی تازه به حساب کاربری شما انجام شد"
			if ip != "" {
				body += " (IP " + ip + ")"
			}
			body += ". اگر شما نبودید، رمز عبور را عوض کنید و نشست‌های دیگر را ببندید."
			if err := s.msg.Notify(actx, tx, notify.Event{TenantID: tid, UserID: uid.String(), Kind: notify.KindLoginNewDevice,
				Title: "ورود از دستگاه تازه", Body: body, Link: "/settings/security"}); err != nil {
				return err
			}
		}
		return nil
	})
	return sess, err
}

// VerifyTOTPLogin completes a login with the authenticator code of
// challengeID. Errors: ErrChallengeExpired, ErrInvalidCode (the attempt
// counts as a failed credential check), *RateLimitError (the user is
// locked, or the challenge had MaxChallengeAttempts wrong codes).
func (s *Service) VerifyTOTPLogin(ctx context.Context, challengeID, code, ip, userAgent string) (Session, error) {
	cid, err := uuid.Parse(challengeID)
	if err != nil {
		return Session{}, ErrChallengeExpired
	}
	now := s.now()
	var (
		uid      uuid.UUID
		remember bool
		method   string
		step     int64
		wrong    bool
	)
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var (
			attempts  int
			expires   time.Time
			consumed  *time.Time
			secretEnc *string
			lastStep  int64
			locked    *time.Time
			failed    int
		)
		err := tx.QueryRow(ctx, `SELECT user_id, remember, method, attempts, expires_at, consumed_at
			FROM customer_login_challenges WHERE id = $1 FOR UPDATE`, cid).Scan(&uid, &remember, &method, &attempts, &expires, &consumed)
		if db.IsNotFound(err) {
			return ErrChallengeExpired
		}
		if err != nil {
			return err
		}
		if consumed != nil || !expires.After(now) {
			return ErrChallengeExpired
		}
		if err := tx.QueryRow(ctx, `SELECT totp_secret_enc, totp_last_step, locked_until, failed_logins
			FROM customer_users WHERE id = $1 FOR UPDATE`, uid).Scan(&secretEnc, &lastStep, &locked, &failed); err != nil {
			return err
		}
		if err := lockedFor(locked, now); err != nil {
			return err
		}
		if attempts >= s.cfg.MaxChallengeAttempts {
			return &RateLimitError{RetryAfter: max(expires.Sub(now), time.Second)}
		}
		if err := s.ipGate(ip, failed > 0, now); err != nil {
			return err
		}
		if secretEnc == nil {
			return ErrChallengeExpired // two-step was turned off meanwhile
		}
		secret, err := s.box.DecryptString(*secretEnc, activeTOTPAAD(uid))
		if err != nil {
			return err
		}
		var ok bool
		if step, ok = verifyTOTP(secret, code, now, lastStep); !ok {
			wrong = true
			if _, err := tx.Exec(ctx, `UPDATE customer_login_challenges SET attempts = attempts + 1 WHERE id = $1`, cid); err != nil {
				return err
			}
			_, err := s.recordFailure(ctx, tx, uid, now)
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE customer_login_challenges SET consumed_at = $2 WHERE id = $1`, cid, now)
		return err
	})
	if err != nil {
		return Session{}, err
	}
	if wrong {
		s.noteFailure(ip, "", now)
		return Session{}, ErrInvalidCode
	}
	return s.completeLogin(ctx, uid, method, remember, ip, userAgent, step, now)
}

// ---------------------------------------------------------------- passwords

// ResetPassword sets a new password for the user of mobile, which the
// caller verified with a reset code. It clears a lock and revokes every
// session of the user. Errors: ErrWeakPassword, ErrInvalidCredentials (no
// user has the mobile).
func (s *Service) ResetPassword(ctx context.Context, mobile, newPassword string) error {
	m, err := msisdn.Normalize(mobile)
	if err != nil {
		return ErrInvalidCredentials
	}
	if err := CheckPasswordStrength(newPassword, m); err != nil {
		return err
	}
	hash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var (
			uid  uuid.UUID
			name string
		)
		err := tx.QueryRow(ctx, `UPDATE customer_users SET password_hash = $2, failed_logins = 0, locked_until = NULL, updated_at = $3
			WHERE mobile = $1 RETURNING id, name`, m, hash, now).Scan(&uid, &name)
		if db.IsNotFound(err) {
			return ErrInvalidCredentials
		}
		if err != nil {
			return err
		}
		if err := revokeSessions(ctx, tx, uid, "", "", now); err != nil {
			return err
		}
		return audit.Record(asCustomer(ctx, uid.String(), name, ""), tx, now, audit.Entry{Action: "customer.password_reset",
			EntityType: "customer_user", EntityID: uid.String()})
	})
}

// checkCurrentPassword verifies the current password of a locked-for-update
// user row in tx; a wrong one counts as a failed credential check and, when
// it locks the user, revokes every session. It returns wrong/locked
// outcomes for the caller to turn into errors after commit.
func (s *Service) checkCurrentPassword(ctx context.Context, tx pgx.Tx, uid uuid.UUID, current string, now time.Time) (hash, mobile string, wrong, locked bool, err error) {
	var lockedUntil *time.Time
	if err = tx.QueryRow(ctx, `SELECT password_hash, mobile, locked_until FROM customer_users WHERE id = $1 FOR UPDATE`, uid).
		Scan(&hash, &mobile, &lockedUntil); err != nil {
		if db.IsNotFound(err) {
			err = ErrSessionInvalid
		}
		return
	}
	if err = lockedFor(lockedUntil, now); err != nil {
		return
	}
	ok, verr := verifyPassword(current, hash)
	if verr != nil {
		err = verr
		return
	}
	if ok {
		return
	}
	wrong = true
	if locked, err = s.recordFailure(ctx, tx, uid, now); err != nil {
		return
	}
	if locked {
		err = revokeSessions(ctx, tx, uid, "", "", now)
	}
	return
}

// ChangePassword changes userID's password and revokes the user's other
// sessions (keepSessionID stays). A wrong current password counts as a
// failed login (ErrInvalidCredentials; after MaxFailedLogins the user
// locks, every session ends and *RateLimitError is returned). Errors also:
// ErrWeakPassword.
func (s *Service) ChangePassword(ctx context.Context, userID, keepSessionID, current, next string) error {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return ErrSessionInvalid
	}
	now := s.now()
	var wrong, locked bool
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		_, mobile, w, l, err := s.checkCurrentPassword(ctx, tx, uid, current, now)
		wrong, locked = w, l
		if err != nil || wrong {
			return err
		}
		if err := CheckPasswordStrength(next, mobile); err != nil {
			return err
		}
		if next == current {
			return fmt.Errorf("%w: must differ from the current password", ErrWeakPassword)
		}
		hash, err := hashPassword(next)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE customer_users SET password_hash = $2, failed_logins = 0, updated_at = $3 WHERE id = $1`,
			uid, hash, now); err != nil {
			return err
		}
		if err := revokeSessions(ctx, tx, uid, keepSessionID, "", now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "customer.password_change", EntityType: "customer_user", EntityID: userID})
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
