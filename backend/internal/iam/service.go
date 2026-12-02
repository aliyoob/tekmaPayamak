package iam

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/settings"
)

// Errors returned by Service. The Admin API maps each to the problem code
// in its comment.
var (
	ErrNotFound               = errors.New("iam: admin not found")                // 404 not_found
	ErrAdminExists            = errors.New("iam: admin exists")                   // 409 admin_exists
	ErrSelfChange             = errors.New("iam: change not allowed on yourself") // 409 self_change_forbidden
	ErrInvalidCredentials     = errors.New("iam: invalid credentials")            // 401 invalid_credentials
	ErrTempPasswordExpired    = errors.New("iam: temporary password expired")     // 401 temporary_password_expired
	ErrInvalidCode            = errors.New("iam: invalid code")                   // 401 invalid_code
	ErrChallengeExpired       = errors.New("iam: challenge expired")              // 401 challenge_expired
	ErrEnrollmentNotRequired  = errors.New("iam: enrollment not required")        // 409 enrollment_not_required
	ErrSessionInvalid         = errors.New("iam: session invalid")                // 401 unauthorized
	ErrInvalidCurrentPassword = errors.New("iam: invalid current password")       // 422 invalid_current_password
	ErrWeakPassword           = errors.New("iam: weak password")                  // 422 weak_password
	ErrPasswordReused         = errors.New("iam: password reused")                // 422 password_reused
	ErrInvalidInput           = errors.New("iam: invalid input")                  // 422 validation_failed
	ErrTOTPAlreadyEnabled     = errors.New("iam: totp already enabled")           // 409 totp_already_enabled
	ErrTOTPNotEnabled         = errors.New("iam: totp not enabled")               // 409 totp_not_enabled
	ErrTOTPSetupNotStarted    = errors.New("iam: totp setup not started")         // 409 totp_setup_not_started
	ErrTOTPRequired           = errors.New("iam: totp required by settings")      // 409 totp_required
)

// RateLimitError is returned when login attempts are throttled (429
// too_many_attempts with Retry-After).
type RateLimitError struct{ RetryAfter time.Duration }

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("iam: too many attempts, retry after %s", e.RetryAfter.Round(time.Second))
}

// AdminStatus is the admin account state (AdminStatus in core.yaml).
type AdminStatus string

const (
	AdminActive   AdminStatus = "active"
	AdminDisabled AdminStatus = "disabled"
	AdminLocked   AdminStatus = "locked" // temporarily, after failed logins
)

// Admin is the admin user view (core.yaml Admin).
type Admin struct {
	ID                 string
	Name               string
	Email              string
	Mobile             string // canonical 989…; "" when unset
	Roles              []Role
	Status             AdminStatus // effective: an expired lock reads as active
	TOTPEnrolled       bool
	MustChangePassword bool
	LastLoginAt        time.Time // zero = never
	CreatedAt          time.Time
	CreatedBy          string
}

// Permissions returns the admin's effective permissions.
func (a Admin) Permissions() []Permission { return PermissionsFor(a.Roles...) }

// Config tunes Service. Zero fields take the defaults in DefaultConfig.
type Config struct {
	Issuer               string        // TOTP issuer label
	ChallengeTTL         time.Duration // login challenge lifetime
	SessionIdle          time.Duration // session ends after this long without requests
	SessionAbsolute      time.Duration // session ends this long after login regardless
	TempPasswordTTL      time.Duration
	MaxFailedLogins      int // consecutive failures (password or TOTP) before the account locks
	LockDuration         time.Duration
	MaxChallengeAttempts int // wrong TOTP codes per challenge
	IPMaxFailures        int // failures per client IP per IPWindow (in-memory)
	IPWindow             time.Duration
}

// DefaultConfig returns the production defaults.
func DefaultConfig() Config {
	return Config{
		Issuer:               "tekmaPayamak",
		ChallengeTTL:         5 * time.Minute,
		SessionIdle:          2 * time.Hour,
		SessionAbsolute:      12 * time.Hour,
		TempPasswordTTL:      72 * time.Hour,
		MaxFailedLogins:      5,
		LockDuration:         15 * time.Minute,
		MaxChallengeAttempts: 5,
		IPMaxFailures:        30,
		IPWindow:             15 * time.Minute,
	}
}

// Service implements admin users, login (password, plus TOTP when the
// admin turned it on or settings.RequireAdminTOTP makes it mandatory),
// sessions and credential management. Create one per process (it holds in-memory login
// throttles).
type Service struct {
	pool  *pgxpool.Pool
	box   *secretbox.Box
	clock clock.Clock
	log   *slog.Logger
	cfg   Config

	ipLimit    *limiter
	identLimit *limiter
}

// NewService returns a Service. cfg zero fields take DefaultConfig values.
func NewService(pool *pgxpool.Pool, box *secretbox.Box, clk clock.Clock, log *slog.Logger, cfg Config) *Service {
	d := DefaultConfig()
	if cfg.Issuer == "" {
		cfg.Issuer = d.Issuer
	}
	if cfg.ChallengeTTL == 0 {
		cfg.ChallengeTTL = d.ChallengeTTL
	}
	if cfg.SessionIdle == 0 {
		cfg.SessionIdle = d.SessionIdle
	}
	if cfg.SessionAbsolute == 0 {
		cfg.SessionAbsolute = d.SessionAbsolute
	}
	if cfg.TempPasswordTTL == 0 {
		cfg.TempPasswordTTL = d.TempPasswordTTL
	}
	if cfg.MaxFailedLogins == 0 {
		cfg.MaxFailedLogins = d.MaxFailedLogins
	}
	if cfg.LockDuration == 0 {
		cfg.LockDuration = d.LockDuration
	}
	if cfg.MaxChallengeAttempts == 0 {
		cfg.MaxChallengeAttempts = d.MaxChallengeAttempts
	}
	if cfg.IPMaxFailures == 0 {
		cfg.IPMaxFailures = d.IPMaxFailures
	}
	if cfg.IPWindow == 0 {
		cfg.IPWindow = d.IPWindow
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{
		pool: pool, box: box, clock: clk, log: log, cfg: cfg,
		ipLimit:    newLimiter(cfg.IPMaxFailures, cfg.IPWindow),
		identLimit: newLimiter(cfg.MaxFailedLogins, cfg.LockDuration),
	}
}

// Config returns the effective configuration.
func (s *Service) Config() Config { return s.cfg }

func (s *Service) now() time.Time { return s.clock.Now().UTC() }

// ---------------------------------------------------------------- reads

const adminCols = `id, name, email, coalesce(mobile, ''), roles, status, locked_until, totp_secret_enc IS NOT NULL,
	must_change_password, last_login_at, coalesce(created_by::text, ''), created_at`

func (s *Service) scanAdmin(row pgx.Row) (Admin, error) {
	var a Admin
	var id uuid.UUID
	var roles []string
	var status string
	var lockedUntil, lastLogin *time.Time
	if err := row.Scan(&id, &a.Name, &a.Email, &a.Mobile, &roles, &status, &lockedUntil, &a.TOTPEnrolled,
		&a.MustChangePassword, &lastLogin, &a.CreatedBy, &a.CreatedAt); err != nil {
		if db.IsNotFound(err) {
			return Admin{}, ErrNotFound
		}
		return Admin{}, err
	}
	a.ID = id.String()
	for _, r := range roles {
		a.Roles = append(a.Roles, Role(r))
	}
	a.Status = effectiveStatus(AdminStatus(status), lockedUntil, s.now())
	if lastLogin != nil {
		a.LastLoginAt = lastLogin.UTC()
	}
	a.CreatedAt = a.CreatedAt.UTC()
	return a, nil
}

func effectiveStatus(st AdminStatus, lockedUntil *time.Time, now time.Time) AdminStatus {
	if st == AdminLocked && (lockedUntil == nil || !lockedUntil.After(now)) {
		return AdminActive
	}
	return st
}

// GetAdmin returns the admin with id, or ErrNotFound.
func (s *Service) GetAdmin(ctx context.Context, q db.Querier, id string) (Admin, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return Admin{}, ErrNotFound
	}
	return s.scanAdmin(q.QueryRow(ctx, `SELECT `+adminCols+` FROM admin_users WHERE id = $1`, uid))
}

// GetAdminByEmail returns the admin with email (case-insensitive).
func (s *Service) GetAdminByEmail(ctx context.Context, q db.Querier, email string) (Admin, error) {
	return s.scanAdmin(q.QueryRow(ctx, `SELECT `+adminCols+` FROM admin_users WHERE lower(email) = lower($1)`, strings.TrimSpace(email)))
}

// ListAdmins returns admins, newest first, optionally filtered by a
// case-insensitive name/email substring. after is the last id of the
// previous page.
func (s *Service) ListAdmins(ctx context.Context, q db.Querier, search string, limit int, after string) ([]Admin, string, error) {
	var afterID *uuid.UUID
	if after != "" {
		u, err := uuid.Parse(after)
		if err != nil {
			return nil, "", ErrInvalidInput
		}
		afterID = &u
	}
	var pattern any
	if search = strings.TrimSpace(search); search != "" {
		pattern = "%" + escapeLike(search) + "%"
	}
	rows, err := q.Query(ctx, `SELECT `+adminCols+` FROM admin_users
		WHERE ($1::text IS NULL OR name ILIKE $1 OR email ILIKE $1)
		  AND ($2::uuid IS NULL OR id < $2)
		ORDER BY id DESC LIMIT $3`, pattern, afterID, limit+1)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []Admin
	for rows.Next() {
		a, err := s.scanAdmin(rows)
		if err != nil {
			return nil, "", err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = out[limit-1].ID
	}
	return out, next, nil
}

// escapeLike escapes LIKE wildcards in s.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// HasIssuedCredential reports whether issuerID created adminID's account
// or reset its password.
func (s *Service) HasIssuedCredential(ctx context.Context, q db.Querier, issuerID, adminID string) (bool, error) {
	iss, err1 := uuid.Parse(issuerID)
	adm, err2 := uuid.Parse(adminID)
	if err1 != nil || err2 != nil {
		return false, nil
	}
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM admin_credential_issuers WHERE admin_id = $1 AND issuer_id = $2)`,
		adm, iss).Scan(&ok)
	return ok, err
}

// CredentialLink is why two admins are not independent for the four-eyes
// rule ("" = independent).
type CredentialLink string

const (
	// LinkSameAdmin: requester and decider are one admin.
	LinkSameAdmin CredentialLink = "same_admin"
	// LinkRequesterIssued: the requester created the decider's account or
	// reset its password, directly or through admins it issued.
	LinkRequesterIssued CredentialLink = "requester_issued_decider"
	// LinkDeciderIssued: the decider created the requester's account or
	// reset its password, directly or through admins it issued.
	LinkDeciderIssued CredentialLink = "decider_issued_requester"
	// LinkSharedIssuer: one admin issued (directly or through others) the
	// credentials of both.
	LinkSharedIssuer CredentialLink = "shared_issuer"
)

// CredentialLinkBetween reports whether requesterID and deciderID are not
// independent for the four-eyes rule. Whoever issues an admin's temporary
// password (CreateAdmin or ResetPassword by another admin) could have
// completed that admin's first login and controls the account, and
// everything that account issued in turn. Two admins are linked when they
// are the same admin or when the sets {admin} ∪ {everyone who issued its
// credentials, transitively} of both intersect; that covers the requester
// or decider issuing the other's credentials and a common issuer (two
// accounts created by one admin), also through chains. Admins created or
// reset by the CLI (no issuer) are linked to nobody, which is how an
// operator provisions independent approvers until temporary passwords are
// delivered out of band. Ids that are not UUIDs are never linked (except
// when equal).
func (s *Service) CredentialLinkBetween(ctx context.Context, q db.Querier, requesterID, deciderID string) (CredentialLink, error) {
	if requesterID == deciderID {
		return LinkSameAdmin, nil
	}
	req, err1 := uuid.Parse(requesterID)
	dec, err2 := uuid.Parse(deciderID)
	if err1 != nil || err2 != nil {
		return "", nil
	}
	// UNION (not UNION ALL) ends the recursion on cycles (A issued B, B
	// later reset A's password).
	var reqIssued, decIssued, shared bool
	err := q.QueryRow(ctx, `
		WITH RECURSIVE chain(side, admin_id) AS (
			SELECT side, admin_id FROM (VALUES ('r', $1::uuid), ('d', $2::uuid)) AS v(side, admin_id)
			UNION
			SELECT c.side, i.issuer_id FROM chain c JOIN admin_credential_issuers i ON i.admin_id = c.admin_id
		)
		SELECT EXISTS (SELECT 1 FROM chain WHERE side = 'd' AND admin_id = $1),
		       EXISTS (SELECT 1 FROM chain WHERE side = 'r' AND admin_id = $2),
		       EXISTS (SELECT 1 FROM chain r JOIN chain d ON d.admin_id = r.admin_id WHERE r.side = 'r' AND d.side = 'd')`,
		req, dec).Scan(&reqIssued, &decIssued, &shared)
	switch {
	case err != nil:
		return "", err
	case reqIssued:
		return LinkRequesterIssued, nil
	case decIssued:
		return LinkDeciderIssued, nil
	case shared:
		return LinkSharedIssuer, nil
	}
	return "", nil
}

// ---------------------------------------------------------------- admin management

// NormalizeEmail trims and validates an email address.
func NormalizeEmail(e string) (string, error) {
	e = strings.TrimSpace(e)
	a, err := mail.ParseAddress(e)
	if err != nil || a.Address != e || !strings.Contains(e, "@") || len(e) > 254 {
		return "", fmt.Errorf("%w: invalid email", ErrInvalidInput)
	}
	return e, nil
}

// CreateAdminInput is a new admin. Email must be valid; Mobile is any
// Iranian form or "".
type CreateAdminInput struct {
	Name   string
	Email  string
	Mobile string
	Roles  []Role
}

// TemporaryPassword is a password issued by another admin (or the CLI),
// shown once.
type TemporaryPassword struct {
	Password  string
	ExpiresAt time.Time
}

// CreateAdmin creates an admin with a temporary password. issuerID is the
// creating admin ("" for the bootstrap CLI) and is recorded for the
// four-eyes rule.
func (s *Service) CreateAdmin(ctx context.Context, in CreateAdminInput, issuerID string) (Admin, TemporaryPassword, error) {
	email, err := NormalizeEmail(in.Email)
	if err != nil {
		return Admin{}, TemporaryPassword{}, err
	}
	mobile, err := normalizeMobile(in.Mobile)
	if err != nil {
		return Admin{}, TemporaryPassword{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Admin{}, TemporaryPassword{}, fmt.Errorf("%w: name is required", ErrInvalidInput)
	}
	roles, err := normalizeRoles(in.Roles)
	if err != nil {
		return Admin{}, TemporaryPassword{}, err
	}
	pw, err := GenerateTemporaryPassword()
	if err != nil {
		return Admin{}, TemporaryPassword{}, err
	}
	hash, err := HashPassword(pw)
	if err != nil {
		return Admin{}, TemporaryPassword{}, err
	}
	now := s.now()
	tp := TemporaryPassword{Password: pw, ExpiresAt: now.Add(s.cfg.TempPasswordTTL)}
	id := ids.New()
	var issuer any
	if issuerID != "" {
		u, err := uuid.Parse(issuerID)
		if err != nil {
			return Admin{}, TemporaryPassword{}, fmt.Errorf("%w: issuer", ErrInvalidInput)
		}
		issuer = u
	}
	var out Admin
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO admin_users (id, name, email, mobile, roles, status, password_hash, must_change_password,
			                         temp_password_expires_at, created_by, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, 'active', $6, true, $7, $8, $9, $9)`,
			id, name, email, nullIfEmpty(mobile), rolesToStrings(roles), hash, tp.ExpiresAt, issuer, now)
		if db.IsUniqueViolation(err, "") {
			return ErrAdminExists
		}
		if err != nil {
			return err
		}
		if issuer != nil {
			if _, err := tx.Exec(ctx, `INSERT INTO admin_credential_issuers (admin_id, issuer_id, kind, issued_at)
				VALUES ($1, $2, 'create', $3)`, id, issuer, now); err != nil {
				return err
			}
		}
		out, err = s.GetAdmin(ctx, tx, id.String())
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "admin.create", EntityType: "admin", EntityID: out.ID, After: adminAudit(out)})
	})
	if err != nil {
		return Admin{}, TemporaryPassword{}, err
	}
	return out, tp, nil
}

// AdminPatch is a three-state update: nil = unchanged. Mobile: non-nil
// pointer to "" clears it.
type AdminPatch struct {
	Name   *string
	Mobile *string
	Roles  []Role // nil = unchanged
	Status *AdminStatus
}

// UpdateAdmin applies p to admin id on behalf of actorID. An admin cannot
// change their own roles or disable themselves (ErrSelfChange). Setting
// status active on a locked admin unlocks it. Disabling or changing roles
// revokes the target's sessions.
func (s *Service) UpdateAdmin(ctx context.Context, actorID, id string, p AdminPatch) (Admin, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return Admin{}, ErrNotFound
	}
	now := s.now()
	var out Admin
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		before, err := s.scanAdmin(tx.QueryRow(ctx, `SELECT `+adminCols+` FROM admin_users WHERE id = $1 FOR UPDATE`, uid))
		if err != nil {
			return err
		}
		self := actorID == before.ID
		set := []string{"updated_at = $2"}
		args := []any{uid, now}
		add := func(expr string, v any) {
			args = append(args, v)
			set = append(set, fmt.Sprintf(expr, len(args)))
		}
		revoke := false
		if p.Name != nil {
			n := strings.TrimSpace(*p.Name)
			if n == "" {
				return fmt.Errorf("%w: name is required", ErrInvalidInput)
			}
			add("name = $%d", n)
		}
		if p.Mobile != nil {
			m, err := normalizeMobile(*p.Mobile)
			if err != nil {
				return err
			}
			add("mobile = $%d", nullIfEmpty(m))
		}
		if p.Roles != nil {
			roles, err := normalizeRoles(p.Roles)
			if err != nil {
				return err
			}
			if !sameRoles(roles, before.Roles) {
				if self {
					return ErrSelfChange
				}
				add("roles = $%d", rolesToStrings(roles))
				revoke = true
			}
		}
		if p.Status != nil {
			switch *p.Status {
			case AdminActive:
				set = append(set, "status = 'active'", "failed_logins = 0", "locked_until = NULL")
			case AdminDisabled:
				if before.Status != AdminDisabled {
					if self {
						return ErrSelfChange
					}
					revoke = true
				}
				set = append(set, "status = 'disabled'")
			default:
				return fmt.Errorf("%w: status", ErrInvalidInput)
			}
		}
		_, err = tx.Exec(ctx, `UPDATE admin_users SET `+strings.Join(set, ", ")+` WHERE id = $1`, args...)
		if db.IsUniqueViolation(err, "") {
			return ErrAdminExists
		}
		if err != nil {
			return err
		}
		if revoke {
			if err := revokeSessions(ctx, tx, uid, "", now); err != nil {
				return err
			}
		}
		out, err = s.GetAdmin(ctx, tx, id)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "admin.update", EntityType: "admin", EntityID: id,
			Before: adminAudit(before), After: adminAudit(out)})
	})
	return out, err
}

// ResetPassword issues a new temporary password for admin id on behalf of
// actorID ("" = break-glass CLI, which records no issuer). The old
// password stops working, sessions are revoked, mustChangePassword is set
// and a lock is cleared; TOTP is kept.
func (s *Service) ResetPassword(ctx context.Context, actorID, id string) (TemporaryPassword, error) {
	if actorID != "" && actorID == id {
		return TemporaryPassword{}, ErrSelfChange
	}
	uid, err := uuid.Parse(id)
	if err != nil {
		return TemporaryPassword{}, ErrNotFound
	}
	pw, err := GenerateTemporaryPassword()
	if err != nil {
		return TemporaryPassword{}, err
	}
	hash, err := HashPassword(pw)
	if err != nil {
		return TemporaryPassword{}, err
	}
	now := s.now()
	tp := TemporaryPassword{Password: pw, ExpiresAt: now.Add(s.cfg.TempPasswordTTL)}
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var oldHash string
		if err := tx.QueryRow(ctx, `SELECT password_hash FROM admin_users WHERE id = $1 FOR UPDATE`, uid).Scan(&oldHash); err != nil {
			if db.IsNotFound(err) {
				return ErrNotFound
			}
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO admin_password_history (admin_id, password_hash, created_at) VALUES ($1, $2, $3)`,
			uid, oldHash, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE admin_users SET password_hash = $2, must_change_password = true,
				temp_password_expires_at = $3, failed_logins = 0, locked_until = NULL,
				status = CASE WHEN status = 'locked' THEN 'active' ELSE status END, updated_at = $4
			WHERE id = $1`, uid, hash, tp.ExpiresAt, now); err != nil {
			return err
		}
		if actorID != "" {
			if _, err := tx.Exec(ctx, `INSERT INTO admin_credential_issuers (admin_id, issuer_id, kind, issued_at)
				VALUES ($1, $2, 'reset', $3)`, uid, actorID, now); err != nil {
				return err
			}
		}
		if err := revokeSessions(ctx, tx, uid, "", now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "admin.reset_password", EntityType: "admin", EntityID: id,
			After: map[string]any{"mustChangePassword": true, "temporaryPasswordExpiresAt": tp.ExpiresAt}})
	})
	if err != nil {
		return TemporaryPassword{}, err
	}
	return tp, nil
}

// ResetTOTP turns admin id's TOTP off (lost device) and revokes their
// sessions: they log in with the password alone, or enroll at the next
// login when settings.RequireAdminTOTP is on. actorID "" = CLI.
func (s *Service) ResetTOTP(ctx context.Context, actorID, id string) error {
	if actorID != "" && actorID == id {
		return ErrSelfChange
	}
	uid, err := uuid.Parse(id)
	if err != nil {
		return ErrNotFound
	}
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE admin_users SET totp_secret_enc = NULL, totp_enrolled_at = NULL, totp_last_step = 0,
			totp_pending_secret_enc = NULL, updated_at = $2 WHERE id = $1`, uid, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if err := revokeSessions(ctx, tx, uid, "", now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "admin.reset_totp", EntityType: "admin", EntityID: id,
			After: map[string]any{"totpEnrolled": false}})
	})
}

// ---------------------------------------------------------------- login

// ChallengeNext is what follows a successful password check.
type ChallengeNext string

const (
	// NextDone: no second factor; Login opened the session.
	NextDone       ChallengeNext = "done"
	NextTOTPVerify ChallengeNext = "totp_verify"
	NextTOTPEnroll ChallengeNext = "totp_enroll"
)

// LoginResult is the outcome of a password check (core.yaml
// LoginChallenge): a session when Next is NextDone, otherwise an open
// TOTP challenge.
type LoginResult struct {
	Next      ChallengeNext
	Challenge Challenge // NextTOTPVerify, NextTOTPEnroll
	Session   Session   // NextDone
	Admin     Admin     // NextDone
}

// totpRequired reports whether settings make TOTP mandatory for admins.
func (s *Service) totpRequired(ctx context.Context) (bool, error) {
	st, err := settings.Load(ctx, s.pool)
	if err != nil {
		return false, err
	}
	return st.RequireAdminTOTP, nil
}

// Challenge is an open login challenge (core.yaml LoginChallenge).
type Challenge struct {
	ID        string // opaque, give to the client
	Next      ChallengeNext
	ExpiresAt time.Time
}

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

func identKey(identifier string) string {
	return "ident:" + strings.ToLower(strings.TrimSpace(identifier))
}
func ipKey(ip string) string { return "ip:" + ip }

// noteFailure counts one failed step for the client IP and, for an
// unknown identifier, for its identKey (an existing account counts its
// failures in admin_users.failed_logins instead).
func (s *Service) noteFailure(ip, unknownKey string) {
	now := s.now()
	if ip != "" {
		s.ipLimit.fail(ipKey(ip), now)
	}
	if unknownKey != "" {
		s.identLimit.fail(unknownKey, now)
	}
}

// ipGate returns a *RateLimitError when ip has used up its failures and
// the identifier being tried has failed recently (failedRecently: the
// account's failed_logins, or the in-memory count of an unknown
// identifier). A client IP over its limit therefore keeps out the
// identifiers it was guessing, but never an account without failures: one
// IP (a NAT, or the admin panel's proxy when ADMIN_TRUSTED_PROXIES is not
// set) cannot lock every admin out, and clearing an account's failures in
// the database (a successful login, a password reset, also by the
// break-glass CLI in another process) lifts it at once.
func (s *Service) ipGate(ip string, failedRecently bool, now time.Time) error {
	if ip == "" || !failedRecently {
		return nil
	}
	if d, blocked := s.ipLimit.blocked(ipKey(ip), now); blocked {
		return &RateLimitError{RetryAfter: d}
	}
	return nil
}

// Login verifies identifier (email or mobile) and password. An admin with
// TOTP gets a NextTOTPVerify challenge; one without it is logged in at once
// (NextDone, a session), unless settings.RequireAdminTOTP is on, which
// opens a NextTOTPEnroll challenge. userAgent is stored with a session.
// Errors: ErrInvalidCredentials (unknown, disabled or wrong password —
// indistinguishable), ErrTempPasswordExpired, *RateLimitError.
//
// Throttling: the database is the source of truth for existing accounts.
// An account locks after MaxFailedLogins consecutive failures (password,
// TOTP code or current password) for LockDuration; ResetPassword, an
// unlock (UpdateAdmin status active) and a successful login clear it, also
// from another process (the break-glass CLI). An unknown identifier is
// refused the same way by an in-memory counter, so a 429 does not reveal
// whether an account exists. A client IP with IPMaxFailures failures in
// IPWindow is refused only for identifiers that failed recently (see
// ipGate).
func (s *Service) Login(ctx context.Context, identifier, password, ip, userAgent string) (LoginResult, error) {
	now := s.now()
	var (
		id          uuid.UUID
		email       string
		hash        string
		status      string
		lockedUntil *time.Time
		mustChange  bool
		tempExpires *time.Time
		enrolled    bool
		failed      int
	)
	where := `lower(email) = lower($1)`
	arg := strings.TrimSpace(identifier)
	if !strings.Contains(arg, "@") {
		if m, err := msisdn.Normalize(arg); err == nil {
			where, arg = `mobile = $1`, m
		}
	}
	err := s.pool.QueryRow(ctx, `SELECT id, email, password_hash, status, locked_until, must_change_password,
			temp_password_expires_at, totp_secret_enc IS NOT NULL, failed_logins
		FROM admin_users WHERE `+where, arg).
		Scan(&id, &email, &hash, &status, &lockedUntil, &mustChange, &tempExpires, &enrolled, &failed)
	if db.IsNotFound(err) {
		key := identKey(identifier)
		if d, blocked := s.identLimit.blocked(key, now); blocked {
			return LoginResult{}, &RateLimitError{RetryAfter: d}
		}
		if err := s.ipGate(ip, s.identLimit.failures(key, now) > 0, now); err != nil {
			return LoginResult{}, err
		}
		_, _ = VerifyPassword(password, dummyHash)
		s.noteFailure(ip, key)
		return LoginResult{}, ErrInvalidCredentials
	}
	if err != nil {
		return LoginResult{}, err
	}
	if status == string(AdminLocked) && lockedUntil != nil && lockedUntil.After(now) {
		return LoginResult{}, &RateLimitError{RetryAfter: lockedUntil.Sub(now)}
	}
	if err := s.ipGate(ip, failed > 0, now); err != nil {
		return LoginResult{}, err
	}
	ok, err := VerifyPassword(password, hash)
	if err != nil {
		return LoginResult{}, err
	}
	if !ok {
		s.noteFailure(ip, "")
		if _, err := s.recordFailure(ctx, s.pool, id, now); err != nil {
			return LoginResult{}, err
		}
		return LoginResult{}, ErrInvalidCredentials
	}
	if status == string(AdminDisabled) {
		s.noteFailure(ip, "")
		return LoginResult{}, ErrInvalidCredentials
	}
	if mustChange && tempExpires != nil && !tempExpires.After(now) {
		return LoginResult{}, ErrTempPasswordExpired
	}
	if !enrolled {
		required, err := s.totpRequired(ctx)
		if err != nil {
			return LoginResult{}, err
		}
		if !required {
			sess, admin, err := s.loginWithoutTOTP(ctx, id, mustChange, ip, userAgent, now)
			if err != nil {
				return LoginResult{}, err
			}
			return LoginResult{Next: NextDone, Session: sess, Admin: admin}, nil
		}
	}
	tok, err := randomToken()
	if err != nil {
		return LoginResult{}, err
	}
	ch := Challenge{ID: tok, Next: NextTOTPVerify, ExpiresAt: now.Add(s.cfg.ChallengeTTL)}
	if !enrolled {
		ch.Next = NextTOTPEnroll
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM admin_login_challenges WHERE expires_at < $1`, now.Add(-24*time.Hour)); err != nil {
		return LoginResult{}, err
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO admin_login_challenges (id, admin_id, next, temp_password, ip, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, hashToken(tok), id, string(ch.Next), mustChange, nullIfEmpty(ip), now, ch.ExpiresAt); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Next: ch.Next, Challenge: ch}, nil
}

// loginWithoutTOTP opens a session for an admin whose password was just
// verified and who needs no second factor, clearing failed attempts as a
// successful TOTP verify does.
func (s *Service) loginWithoutTOTP(ctx context.Context, id uuid.UUID, mustChange bool, ip, userAgent string, now time.Time) (Session, Admin, error) {
	var (
		sess  Session
		admin Admin
	)
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM admin_users WHERE id = $1 FOR UPDATE`, id).Scan(&status); err != nil {
			return err
		}
		if status == string(AdminDisabled) {
			return ErrInvalidCredentials // disabled since the password check
		}
		if _, err := tx.Exec(ctx, `UPDATE admin_users SET failed_logins = 0, locked_until = NULL,
			status = CASE WHEN status = 'locked' THEN 'active' ELSE status END, last_login_at = $2, updated_at = $2
			WHERE id = $1`, id, now); err != nil {
			return err
		}
		var err error
		sess, admin, err = s.openSession(ctx, tx, id, mustChange, ip, userAgent, "auth.login", now)
		return err
	})
	return sess, admin, err
}

// openSession starts a session for adminID in tx and records action in
// the audit log with the admin as actor.
func (s *Service) openSession(ctx context.Context, tx pgx.Tx, adminID uuid.UUID, mustChange bool, ip, userAgent, action string, now time.Time) (Session, Admin, error) {
	tok, err := randomToken()
	if err != nil {
		return Session{}, Admin{}, err
	}
	csrf, err := randomToken()
	if err != nil {
		return Session{}, Admin{}, err
	}
	sess := Session{
		ID: ids.NewString(), Token: tok, AdminID: adminID.String(), CSRFToken: csrf,
		MustChangePassword: mustChange,
		CreatedAt:          now, ExpiresAt: now.Add(s.cfg.SessionAbsolute),
	}
	if _, err := tx.Exec(ctx, `INSERT INTO admin_sessions (id, token_hash, admin_id, csrf_token, must_change_password,
			ip, user_agent, created_at, last_seen_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8, $9)`,
		sess.ID, hashToken(tok), adminID, csrf, sess.MustChangePassword, nullIfEmpty(ip), nullIfEmpty(truncate(userAgent, 500)),
		now, sess.ExpiresAt); err != nil {
		return Session{}, Admin{}, err
	}
	admin, err := s.GetAdmin(ctx, tx, adminID.String())
	if err != nil {
		return Session{}, Admin{}, err
	}
	actx := audit.WithActor(ctx, audit.Actor{Type: audit.ActorAdmin, ID: admin.ID, Name: admin.Name,
		IP: audit.ActorFrom(ctx).IP, RequestID: audit.ActorFrom(ctx).RequestID})
	if err := audit.Record(actx, tx, now, audit.Entry{Action: action, EntityType: "admin", EntityID: admin.ID}); err != nil {
		return Session{}, Admin{}, err
	}
	return sess, admin, nil
}

// recordFailure counts one failed credential check (password, TOTP code or
// current password) for admin id and locks the account when the threshold
// is reached; locked reports that it did.
func (s *Service) recordFailure(ctx context.Context, q db.Querier, id uuid.UUID, now time.Time) (locked bool, err error) {
	var failed int
	if err := q.QueryRow(ctx, `UPDATE admin_users SET failed_logins = failed_logins + 1, updated_at = $2
		WHERE id = $1 RETURNING failed_logins`, id, now).Scan(&failed); err != nil {
		return false, err
	}
	if failed < s.cfg.MaxFailedLogins {
		return false, nil
	}
	tag, err := q.Exec(ctx, `UPDATE admin_users SET status = 'locked', locked_until = $2, failed_logins = 0
		WHERE id = $1 AND status <> 'disabled'`, id, now.Add(s.cfg.LockDuration))
	if err != nil {
		return false, err
	}
	lctx := audit.WithActor(ctx, audit.Actor{Type: audit.ActorSystem, IP: audit.ActorFrom(ctx).IP, RequestID: audit.ActorFrom(ctx).RequestID})
	if err := audit.Record(lctx, q, now, audit.Entry{Action: "admin.lock", EntityType: "admin", EntityID: id.String(),
		After: map[string]any{"status": "locked", "lockedUntil": now.Add(s.cfg.LockDuration)}}); err != nil {
		return false, err
	}
	s.log.WarnContext(ctx, "admin account locked after failed credential checks", "admin_id", id.String())
	return tag.RowsAffected() > 0, nil
}

type challengeRow struct {
	hash          string
	adminID       uuid.UUID
	next          ChallengeNext
	pendingSecret *string
	tempPassword  bool
	attempts      int
	expiresAt     time.Time
	consumedAt    *time.Time
}

func (s *Service) loadChallenge(ctx context.Context, q db.Querier, challengeID string, forUpdate bool) (challengeRow, error) {
	var c challengeRow
	if challengeID == "" || len(challengeID) > 200 {
		return c, ErrChallengeExpired
	}
	sql := `SELECT id, admin_id, next, pending_secret_enc, temp_password, attempts, expires_at, consumed_at
		FROM admin_login_challenges WHERE id = $1`
	if forUpdate {
		sql += ` FOR UPDATE`
	}
	var next string
	err := q.QueryRow(ctx, sql, hashToken(challengeID)).Scan(&c.hash, &c.adminID, &next, &c.pendingSecret,
		&c.tempPassword, &c.attempts, &c.expiresAt, &c.consumedAt)
	if db.IsNotFound(err) {
		return c, ErrChallengeExpired
	}
	if err != nil {
		return c, err
	}
	c.next = ChallengeNext(next)
	if c.consumedAt != nil || !c.expiresAt.After(s.now()) || c.attempts >= s.cfg.MaxChallengeAttempts {
		return c, ErrChallengeExpired
	}
	return c, nil
}

// TOTPEnrollment is a new TOTP secret to scan.
type TOTPEnrollment struct {
	Secret     string
	OTPAuthURL string
}

// EnrollTOTP creates (or replaces) the pending TOTP secret of an enroll
// challenge. ErrEnrollmentNotRequired for a verify challenge.
func (s *Service) EnrollTOTP(ctx context.Context, challengeID string) (TOTPEnrollment, error) {
	var out TOTPEnrollment
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		c, err := s.loadChallenge(ctx, tx, challengeID, true)
		if err != nil {
			return err
		}
		if c.next != NextTOTPEnroll {
			return ErrEnrollmentNotRequired
		}
		var email string
		if err := tx.QueryRow(ctx, `SELECT email FROM admin_users WHERE id = $1`, c.adminID).Scan(&email); err != nil {
			return err
		}
		secret, err := NewTOTPSecret()
		if err != nil {
			return err
		}
		enc, err := s.box.EncryptString(secret, "admin_login_challenges:"+c.hash)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE admin_login_challenges SET pending_secret_enc = $2 WHERE id = $1`, c.hash, enc); err != nil {
			return err
		}
		out = TOTPEnrollment{Secret: secret, OTPAuthURL: TOTPURL(s.cfg.Issuer, email, secret)}
		return nil
	})
	return out, err
}

// Session is an authenticated admin session.
type Session struct {
	ID                 string
	Token              string // cookie value; only set when the session opens (Login, VerifyTOTP)
	AdminID            string
	CSRFToken          string
	MustChangePassword bool
	CreatedAt          time.Time
	ExpiresAt          time.Time // absolute expiry
}

// VerifyTOTP completes a login: it checks code against the enrolled (or,
// for an enroll challenge, the pending) secret and opens a session.
// Errors: ErrChallengeExpired, ErrInvalidCode, *RateLimitError.
func (s *Service) VerifyTOTP(ctx context.Context, challengeID, code, ip, userAgent string) (Session, Admin, error) {
	now := s.now()
	var (
		sess    Session
		admin   Admin
		invalid bool
	)
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		c, err := s.loadChallenge(ctx, tx, challengeID, true)
		if err != nil {
			return err
		}
		var (
			status      string
			lockedUntil *time.Time
			secretEnc   *string
			lastStep    int64
			mustChange  bool
			failed      int
		)
		if err := tx.QueryRow(ctx, `SELECT status, locked_until, totp_secret_enc, totp_last_step, must_change_password, failed_logins
			FROM admin_users WHERE id = $1 FOR UPDATE`, c.adminID).Scan(&status, &lockedUntil, &secretEnc, &lastStep, &mustChange, &failed); err != nil {
			return err
		}
		if status == string(AdminDisabled) {
			return ErrChallengeExpired
		}
		if status == string(AdminLocked) && lockedUntil != nil && lockedUntil.After(now) {
			return &RateLimitError{RetryAfter: lockedUntil.Sub(now)}
		}
		if err := s.ipGate(ip, failed > 0, now); err != nil {
			return err
		}
		var secret string
		switch c.next {
		case NextTOTPEnroll:
			if c.pendingSecret != nil {
				secret, err = s.box.DecryptString(*c.pendingSecret, "admin_login_challenges:"+c.hash)
				if err != nil {
					return err
				}
			}
		default:
			if secretEnc == nil {
				return ErrChallengeExpired // TOTP was reset after the challenge opened
			}
			secret, err = s.box.DecryptString(*secretEnc, "admin_users:"+c.adminID.String()+":totp")
			if err != nil {
				return err
			}
		}
		step, ok := int64(0), false
		if secret != "" {
			step, ok = verifyTOTP(secret, code, now, lastStep)
		}
		if !ok {
			invalid = true
			if _, err := tx.Exec(ctx, `UPDATE admin_login_challenges SET attempts = attempts + 1 WHERE id = $1`, c.hash); err != nil {
				return err
			}
			_, err := s.recordFailure(ctx, tx, c.adminID, now)
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE admin_login_challenges SET consumed_at = $2 WHERE id = $1`, c.hash, now); err != nil {
			return err
		}
		set := `totp_last_step = $2, failed_logins = 0, locked_until = NULL,
			status = CASE WHEN status = 'locked' THEN 'active' ELSE status END, last_login_at = $3, updated_at = $3`
		args := []any{c.adminID, step, now}
		if c.next == NextTOTPEnroll {
			enc, err := s.box.EncryptString(secret, "admin_users:"+c.adminID.String()+":totp")
			if err != nil {
				return err
			}
			set += `, totp_secret_enc = $4, totp_enrolled_at = $3`
			args = append(args, enc)
		}
		if _, err := tx.Exec(ctx, `UPDATE admin_users SET `+set+` WHERE id = $1`, args...); err != nil {
			return err
		}
		action := "auth.login"
		if c.next == NextTOTPEnroll {
			action = "auth.login_totp_enrolled"
		}
		sess, admin, err = s.openSession(ctx, tx, c.adminID, c.tempPassword && mustChange, ip, userAgent, action, now)
		return err
	})
	if err != nil {
		return Session{}, Admin{}, err
	}
	if invalid {
		s.noteFailure(ip, "")
		return Session{}, Admin{}, ErrInvalidCode
	}
	return sess, admin, nil
}

// Principal is an authenticated session with its admin.
type Principal struct {
	Session Session
	Admin   Admin
}

// AdminPrincipal returns the iam.AdminPrincipal for the request context.
func (p Principal) AdminPrincipal() AdminPrincipal {
	return AdminPrincipal{ID: p.Admin.ID, Name: p.Admin.Name, Permissions: p.Admin.Permissions()}
}

// Authenticate resolves a session cookie value. It returns
// ErrSessionInvalid for an unknown, revoked, idle-expired or expired
// session, or one whose admin is disabled.
func (s *Service) Authenticate(ctx context.Context, token string) (Principal, error) {
	if token == "" || len(token) > 200 {
		return Principal{}, ErrSessionInvalid
	}
	now := s.now()
	var (
		p        Principal
		sid      uuid.UUID
		lastSeen time.Time
	)
	err := s.pool.QueryRow(ctx, `SELECT id, admin_id::text, csrf_token, must_change_password, created_at, expires_at, last_seen_at
		FROM admin_sessions WHERE token_hash = $1 AND revoked_at IS NULL`, hashToken(token)).
		Scan(&sid, &p.Session.AdminID, &p.Session.CSRFToken, &p.Session.MustChangePassword,
			&p.Session.CreatedAt, &p.Session.ExpiresAt, &lastSeen)
	if db.IsNotFound(err) {
		return Principal{}, ErrSessionInvalid
	}
	if err != nil {
		return Principal{}, err
	}
	if !p.Session.ExpiresAt.After(now) || !lastSeen.Add(s.cfg.SessionIdle).After(now) {
		return Principal{}, ErrSessionInvalid
	}
	p.Session.ID = sid.String()
	p.Admin, err = s.GetAdmin(ctx, s.pool, p.Session.AdminID)
	if errors.Is(err, ErrNotFound) {
		return Principal{}, ErrSessionInvalid
	}
	if err != nil {
		return Principal{}, err
	}
	if p.Admin.Status == AdminDisabled {
		return Principal{}, ErrSessionInvalid
	}
	if now.Sub(lastSeen) > time.Minute {
		if _, err := s.pool.Exec(ctx, `UPDATE admin_sessions SET last_seen_at = $2 WHERE id = $1`, sid, now); err != nil {
			return Principal{}, err
		}
	}
	return p, nil
}

// CheckCSRF reports whether token matches the session's CSRF token.
func CheckCSRF(sess Session, token string) bool {
	return token != "" && subtle.ConstantTimeCompare([]byte(sess.CSRFToken), []byte(token)) == 1
}

// Logout revokes session id.
func (s *Service) Logout(ctx context.Context, sessionID string) error {
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var adminID string
		err := tx.QueryRow(ctx, `UPDATE admin_sessions SET revoked_at = $2 WHERE id = $1 AND revoked_at IS NULL
			RETURNING admin_id::text`, sessionID, now).Scan(&adminID)
		if db.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "auth.logout", EntityType: "admin", EntityID: adminID})
	})
}

// ChangePassword changes the session admin's own password, clears
// mustChangePassword and revokes the admin's other sessions.
//
// A wrong current password counts as a failed credential check like a
// failed login: after MaxFailedLogins of them the account locks for
// LockDuration, every session of the admin (this one included) is revoked
// and *RateLimitError is returned; a locked account answers
// *RateLimitError without checking the password. So a stolen session
// cannot be used to guess the password without limit.
func (s *Service) ChangePassword(ctx context.Context, sess Session, current, next string) error {
	now := s.now()
	uid, err := uuid.Parse(sess.AdminID)
	if err != nil {
		return ErrSessionInvalid
	}
	var (
		newHash string
		wrong   bool
		locked  bool
	)
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var (
			hash, email, status string
			lockedUntil         *time.Time
		)
		if err := tx.QueryRow(ctx, `SELECT password_hash, email, status, locked_until FROM admin_users WHERE id = $1 FOR UPDATE`,
			uid).Scan(&hash, &email, &status, &lockedUntil); err != nil {
			return err
		}
		if status == string(AdminLocked) && lockedUntil != nil && lockedUntil.After(now) {
			return &RateLimitError{RetryAfter: lockedUntil.Sub(now)}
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
		if err := CheckPasswordStrength(next, email); err != nil {
			return err
		}
		if next == current {
			return ErrPasswordReused
		}
		rows, err := tx.Query(ctx, `SELECT password_hash FROM admin_password_history WHERE admin_id = $1
			ORDER BY created_at DESC LIMIT 5`, uid)
		if err != nil {
			return err
		}
		old, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, h := range old {
			if same, _ := VerifyPassword(next, h); same {
				return ErrPasswordReused
			}
		}
		if newHash, err = HashPassword(next); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO admin_password_history (admin_id, password_hash, created_at) VALUES ($1, $2, $3)`,
			uid, hash, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE admin_users SET password_hash = $2, must_change_password = false,
			temp_password_expires_at = NULL, failed_logins = 0, updated_at = $3 WHERE id = $1`, uid, newHash, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE admin_sessions SET must_change_password = false WHERE id = $1`, sess.ID); err != nil {
			return err
		}
		if err := revokeSessions(ctx, tx, uid, sess.ID, now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "admin.change_password", EntityType: "admin", EntityID: sess.AdminID})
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

// revokeSessions revokes every live session of admin except keep.
func revokeSessions(ctx context.Context, q db.Querier, adminID uuid.UUID, keep string, now time.Time) error {
	var keepID any
	if keep != "" {
		keepID = keep
	}
	_, err := q.Exec(ctx, `UPDATE admin_sessions SET revoked_at = $2
		WHERE admin_id = $1 AND revoked_at IS NULL AND ($3::uuid IS NULL OR id <> $3)`, adminID, now, keepID)
	return err
}

// ---------------------------------------------------------------- helpers

func normalizeMobile(m string) (string, error) {
	m = strings.TrimSpace(m)
	if m == "" {
		return "", nil
	}
	c, err := msisdn.Normalize(m)
	if err != nil {
		return "", fmt.Errorf("%w: mobile is not a valid Iranian mobile number", ErrInvalidInput)
	}
	return c, nil
}

func normalizeRoles(in []Role) ([]Role, error) {
	if len(in) == 0 {
		return nil, fmt.Errorf("%w: at least one role is required", ErrInvalidInput)
	}
	var out []Role
	for _, r := range in {
		if !r.Valid() {
			return nil, fmt.Errorf("%w: unknown role %q", ErrInvalidInput, r)
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out, nil
}

func sameRoles(a, b []Role) bool {
	if len(a) != len(b) {
		return false
	}
	for _, r := range a {
		if !slices.Contains(b, r) {
			return false
		}
	}
	return true
}

func rolesToStrings(rs []Role) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = string(r)
	}
	return out
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// adminAudit is the audited view of an admin (no credentials).
func adminAudit(a Admin) map[string]any {
	return map[string]any{
		"name": a.Name, "email": a.Email, "mobile": a.Mobile, "roles": a.Roles, "status": a.Status,
		"totpEnrolled": a.TOTPEnrolled, "mustChangePassword": a.MustChangePassword,
	}
}
