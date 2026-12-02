package customers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/tenant"
)

// Errors returned by Service. The portal API maps each to the problem code
// in its comment.
var (
	ErrNotFound           = errors.New("customers: not found")                  // 404 not_found
	ErrInvalidCredentials = errors.New("customers: invalid credentials")        // 401 invalid_credentials
	ErrMobileRegistered   = errors.New("customers: mobile already registered")  // 409 mobile_registered
	ErrWeakPassword       = errors.New("customers: weak password")              // 422 weak_password
	ErrInvalidInput       = errors.New("customers: invalid input")              // 422 validation_failed
	ErrInvalidMobile      = errors.New("customers: not an Iranian mobile")      // 422 invalid_mobile
	ErrChallengeExpired   = errors.New("customers: challenge expired")          // 401 challenge_expired
	ErrInvalidCode        = errors.New("customers: invalid code")               // 401 invalid_code (login), 422 (TOTP confirm)
	ErrTOTPEnabled        = errors.New("customers: two-step already on")        // 409 totp_enabled
	ErrNoPendingTOTP      = errors.New("customers: no pending two-step setup")  // 409 no_pending_totp
	ErrTOTPNotEnabled     = errors.New("customers: two-step is off")            // 409 totp_not_enabled
	ErrTokenExpired       = errors.New("customers: token expired or used")      // 410 token_expired
	ErrNoEmail            = errors.New("customers: no email")                   // 409 no_email
	ErrEmailVerified      = errors.New("customers: email already verified")     // 409 email_verified
	ErrAlreadyMember      = errors.New("customers: already a member")           // 409 already_member
	ErrAlreadyInvited     = errors.New("customers: already invited")            // 409 already_invited
	ErrInvitationExpired  = errors.New("customers: invitation expired")         // 410 invitation_expired
	ErrOwnerImmutable     = errors.New("customers: the owner cannot change")    // 409 owner_immutable
	ErrSelfChange         = errors.New("customers: change not allowed on self") // 409 self_change
)

// RateLimitError is returned when logins or codes are throttled (429
// too_many_attempts / rate_limited with Retry-After).
type RateLimitError struct{ RetryAfter time.Duration }

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("customers: too many attempts, retry after %s", e.RetryAfter.Round(time.Second))
}

// TenantCreator is what signup needs from tenants (tenant.Service): the
// account is created in the signup's own transaction.
type TenantCreator interface {
	CreateTx(ctx context.Context, tx pgx.Tx, in tenant.CreateInput) (tenant.Record, error)
}

// Messenger sends what the identity flows tell people, inside the
// transaction of the change (notify.Service implements it).
type Messenger interface {
	notify.Notifier
	// QueueSMS enqueues a system SMS to a mobile (an invitation).
	QueueSMS(ctx context.Context, tx pgx.Tx, to, body string) error
	// QueueEmail enqueues a system email (an email verification link).
	QueueEmail(ctx context.Context, tx pgx.Tx, to, subject, body string) error
}

// Config tunes Service. Zero fields take the defaults of DefaultConfig.
type Config struct {
	Issuer string // TOTP issuer label
	// SessionIdle ends a session without requests for this long; remember
	// sessions use RememberIdle. SessionAbsolute ends any session.
	SessionIdle     time.Duration
	RememberIdle    time.Duration
	SessionAbsolute time.Duration
	// ChallengeTTL is the lifetime of the TOTP step of a login.
	ChallengeTTL         time.Duration
	MaxFailedLogins      int // consecutive failed credential checks before the user locks
	LockDuration         time.Duration
	MaxChallengeAttempts int // wrong TOTP codes per login challenge
	IPMaxFailures        int // failures per client IP per IPWindow (in memory)
	IPWindow             time.Duration
	InvitationTTL        time.Duration
	EmailTokenTTL        time.Duration
	EmailResendInterval  time.Duration
	// PortalOrigin builds links (email verification, invitations).
	PortalOrigin string
}

// DefaultConfig returns the plan's values (§5).
func DefaultConfig() Config {
	return Config{
		Issuer:               "tekmaPayamak",
		SessionIdle:          12 * time.Hour,
		RememberIdle:         7 * 24 * time.Hour,
		SessionAbsolute:      30 * 24 * time.Hour,
		ChallengeTTL:         5 * time.Minute,
		MaxFailedLogins:      5,
		LockDuration:         15 * time.Minute,
		MaxChallengeAttempts: 5,
		IPMaxFailures:        30,
		IPWindow:             15 * time.Minute,
		InvitationTTL:        7 * 24 * time.Hour,
		EmailTokenTTL:        24 * time.Hour,
		EmailResendInterval:  time.Minute,
	}
}

func (c Config) withDefaults() Config {
	d := DefaultConfig()
	set := func(v *time.Duration, def time.Duration) {
		if *v <= 0 {
			*v = def
		}
	}
	if c.Issuer == "" {
		c.Issuer = d.Issuer
	}
	set(&c.SessionIdle, d.SessionIdle)
	set(&c.RememberIdle, d.RememberIdle)
	set(&c.SessionAbsolute, d.SessionAbsolute)
	set(&c.ChallengeTTL, d.ChallengeTTL)
	set(&c.LockDuration, d.LockDuration)
	set(&c.IPWindow, d.IPWindow)
	set(&c.InvitationTTL, d.InvitationTTL)
	set(&c.EmailTokenTTL, d.EmailTokenTTL)
	set(&c.EmailResendInterval, d.EmailResendInterval)
	if c.MaxFailedLogins <= 0 {
		c.MaxFailedLogins = d.MaxFailedLogins
	}
	if c.MaxChallengeAttempts <= 0 {
		c.MaxChallengeAttempts = d.MaxChallengeAttempts
	}
	if c.IPMaxFailures <= 0 {
		c.IPMaxFailures = d.IPMaxFailures
	}
	c.PortalOrigin = strings.TrimRight(c.PortalOrigin, "/")
	return c
}

// Service implements customer users, signup and login (password or
// one-time code, plus TOTP), sessions (SessionAuthenticator), profile,
// invitations and members, and notify.Directory. Create one per process
// (it holds in-memory login throttles).
type Service struct {
	pool    *pgxpool.Pool
	box     *secretbox.Box
	clock   clock.Clock
	log     *slog.Logger
	cfg     Config
	tenants TenantCreator
	msg     Messenger

	ipLimit    *limiter
	identLimit *limiter
}

var (
	_ SessionAuthenticator = (*Service)(nil)
	_ notify.Directory     = (*Service)(nil)
)

// Deps are the collaborators of Service.
type Deps struct {
	Pool    *pgxpool.Pool
	Box     *secretbox.Box
	Clock   clock.Clock
	Log     *slog.Logger
	Tenants TenantCreator
	// Messenger may be nil (nothing is sent; unit tests).
	Messenger Messenger
}

// NewService returns a Service.
func NewService(d Deps, cfg Config) *Service {
	cfg = cfg.withDefaults()
	if d.Clock == nil {
		d.Clock = clock.System{}
	}
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{
		pool: d.Pool, box: d.Box, clock: d.Clock, log: d.Log, cfg: cfg, tenants: d.Tenants, msg: d.Messenger,
		ipLimit:    newLimiter(cfg.IPMaxFailures, cfg.IPWindow),
		identLimit: newLimiter(cfg.MaxFailedLogins, cfg.LockDuration),
	}
}

// Config returns the effective configuration.
func (s *Service) Config() Config { return s.cfg }

func (s *Service) now() time.Time { return s.clock.Now().UTC().Truncate(time.Microsecond) }

// ---------------------------------------------------------------- views

// User is a portal user (User in the portal spec).
type User struct {
	ID            string
	Name          string
	Mobile        string // canonical 989…
	Email         string // "" when unset
	EmailVerified bool
	TOTPEnabled   bool
	CreatedAt     time.Time
}

const userCols = `id, name, mobile, coalesce(email, ''), email_verified_at IS NOT NULL, totp_secret_enc IS NOT NULL, created_at`

func scanUser(row pgx.Row) (User, error) {
	var u User
	var id uuid.UUID
	if err := row.Scan(&id, &u.Name, &u.Mobile, &u.Email, &u.EmailVerified, &u.TOTPEnabled, &u.CreatedAt); err != nil {
		if db.IsNotFound(err) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	u.ID, u.CreatedAt = id.String(), u.CreatedAt.UTC()
	return u, nil
}

// GetUser returns the user with id, or ErrNotFound.
func (s *Service) GetUser(ctx context.Context, q db.Querier, id string) (User, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return User{}, ErrNotFound
	}
	return scanUser(q.QueryRow(ctx, `SELECT `+userCols+` FROM customer_users WHERE id = $1`, uid))
}

// MobileRegistered reports whether a user has the canonical mobile m.
func (s *Service) MobileRegistered(ctx context.Context, m string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_users WHERE mobile = $1)`, m).Scan(&ok)
	return ok, err
}

// UserIDByMobile returns the id of the user with mobile (any input form),
// or ErrNotFound.
func (s *Service) UserIDByMobile(ctx context.Context, q db.Querier, mobile string) (string, error) {
	m, err := msisdn.Normalize(mobile)
	if err != nil {
		return "", ErrNotFound
	}
	var id uuid.UUID
	err = q.QueryRow(ctx, `SELECT id FROM customer_users WHERE mobile = $1`, m).Scan(&id)
	if db.IsNotFound(err) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

// Membership is one account of a user (AccountMembership in the spec).
type Membership struct {
	TenantID   string
	TenantName string
	TenantType tenant.Type
	KYCLevel   int
	Status     tenant.Status
	Role       Role
	JoinedAt   time.Time
}

// Memberships returns the accounts of userID, owned ones first, then by
// join time.
func (s *Service) Memberships(ctx context.Context, q db.Querier, userID string) ([]Membership, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, ErrNotFound
	}
	rows, err := q.Query(ctx, `SELECT m.tenant_id, t.name, t.type, t.kyc_level, t.status, m.role, m.created_at
		FROM customer_memberships m JOIN tenants t ON t.id = m.tenant_id
		WHERE m.user_id = $1 ORDER BY (m.role = 'owner') DESC, m.created_at, m.tenant_id`, uid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Membership, error) {
		var m Membership
		var tid uuid.UUID
		var typ, status, role string
		if err := r.Scan(&tid, &m.TenantName, &typ, &m.KYCLevel, &status, &role, &m.JoinedAt); err != nil {
			return m, err
		}
		m.TenantID, m.TenantType, m.Status, m.Role, m.JoinedAt = tid.String(), tenant.Type(typ), tenant.Status(status), Role(role), m.JoinedAt.UTC()
		return m, nil
	})
}

// RoleIn returns userID's role in tenantID, or ErrNotFound.
func (s *Service) RoleIn(ctx context.Context, q db.Querier, tenantID, userID string) (Role, error) {
	tid, err1 := uuid.Parse(tenantID)
	uid, err2 := uuid.Parse(userID)
	if err1 != nil || err2 != nil {
		return "", ErrNotFound
	}
	var role string
	err := q.QueryRow(ctx, `SELECT role FROM customer_memberships WHERE tenant_id = $1 AND user_id = $2`, tid, uid).Scan(&role)
	if db.IsNotFound(err) {
		return "", ErrNotFound
	}
	return Role(role), err
}

// ---------------------------------------------------------------- helpers

func hashToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func nullStr(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func truncate(v string, n int) string {
	if len(v) > n {
		return v[:n]
	}
	return v
}

// asCustomer returns ctx with a customer audit actor for userID acting in
// tenantID, keeping the request's IP and id (pre-session operations such
// as signup and login, whose gate actor is the system).
func asCustomer(ctx context.Context, userID, name, tenantID string) context.Context {
	a := audit.ActorFrom(ctx)
	return audit.WithActor(ctx, audit.Actor{Type: audit.ActorCustomer, ID: userID, Name: name, IP: a.IP,
		RequestID: a.RequestID, TenantID: tenantID})
}

func identKey(mobile string) string { return "mobile:" + mobile }
func ipKey(ip string) string        { return "ip:" + ip }

// noteFailure counts one failed step for the client IP and, for an unknown
// mobile, for its identKey (an existing user counts its failures in
// customer_users.failed_logins instead).
func (s *Service) noteFailure(ip, unknownKey string, now time.Time) {
	if ip != "" {
		s.ipLimit.fail(ipKey(ip), now)
	}
	if unknownKey != "" {
		s.identLimit.fail(unknownKey, now)
	}
}

// ipGate refuses a client IP that used up its failures, but only for a
// mobile that failed recently (see iam.Service.ipGate): one IP (a NAT)
// cannot lock out users without failures.
func (s *Service) ipGate(ip string, failedRecently bool, now time.Time) error {
	if ip == "" || !failedRecently {
		return nil
	}
	if d, blocked := s.ipLimit.blocked(ipKey(ip), now); blocked {
		return &RateLimitError{RetryAfter: d}
	}
	return nil
}

// recordFailure counts one failed credential check (password, TOTP code or
// current password) of user id and locks the user when the threshold is
// reached; locked reports that it did.
func (s *Service) recordFailure(ctx context.Context, q db.Querier, id uuid.UUID, now time.Time) (locked bool, err error) {
	var failed int
	if err := q.QueryRow(ctx, `UPDATE customer_users SET failed_logins = failed_logins + 1, updated_at = $2
		WHERE id = $1 RETURNING failed_logins`, id, now).Scan(&failed); err != nil {
		return false, err
	}
	if failed < s.cfg.MaxFailedLogins {
		return false, nil
	}
	until := now.Add(s.cfg.LockDuration)
	if _, err := q.Exec(ctx, `UPDATE customer_users SET locked_until = $2, failed_logins = 0 WHERE id = $1`, id, until); err != nil {
		return false, err
	}
	a := audit.ActorFrom(ctx)
	lctx := audit.WithActor(ctx, audit.Actor{Type: audit.ActorSystem, IP: a.IP, RequestID: a.RequestID})
	if err := audit.Record(lctx, q, now, audit.Entry{Action: "customer.lock", EntityType: "customer_user", EntityID: id.String(),
		After: map[string]any{"lockedUntil": until}}); err != nil {
		return false, err
	}
	s.log.WarnContext(ctx, "customer user locked after failed credential checks", "user_id", id.String())
	return true, nil
}

// lockedFor returns a *RateLimitError while lockedUntil is in the future.
func lockedFor(lockedUntil *time.Time, now time.Time) error {
	if lockedUntil != nil && lockedUntil.After(now) {
		return &RateLimitError{RetryAfter: lockedUntil.Sub(now)}
	}
	return nil
}
