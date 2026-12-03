package kyc

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/secretbox"
)

// JobInserter enqueues River jobs inside a transaction (a.Jobs).
type JobInserter interface {
	InsertTx(ctx context.Context, tx pgx.Tx, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error)
}

// Options tune the flow; zero fields take the defaults (plan §4.6).
type Options struct {
	// AttemptsPerDay bounds automatic level-1 (and company) submissions per
	// account and per national code in any 24 hours (default 3).
	AttemptsPerDay int
	// CacheTTL is how long a definitive inquiry answer is reused for the
	// same input (default 24h).
	CacheTTL time.Duration
	// PostalLookupsPerHour bounds lookupPostalCode per account (default 20).
	PostalLookupsPerHour int
	// LivenessPerDay bounds liveness sessions per account (default 3).
	LivenessPerDay int
	// LivenessTTL is a session's lifetime when the provider sets none
	// (default 10m).
	LivenessTTL time.Duration
	// MaxDocuments bounds the documents an account keeps (default 30).
	MaxDocuments int
	// RawRetention is how long raw provider answers are kept (default 90
	// days, plan §4.10).
	RawRetention time.Duration
	// NoAutoActivate keeps tenants in pending_kyc when they reach level 1
	// (an admin activates them); plan §4.5.
	NoAutoActivate bool
}

func (o Options) withDefaults() Options {
	if o.AttemptsPerDay <= 0 {
		o.AttemptsPerDay = 3
	}
	if o.CacheTTL <= 0 {
		o.CacheTTL = 24 * time.Hour
	}
	if o.PostalLookupsPerHour <= 0 {
		o.PostalLookupsPerHour = 20
	}
	if o.LivenessPerDay <= 0 {
		o.LivenessPerDay = 3
	}
	if o.LivenessTTL <= 0 {
		o.LivenessTTL = 10 * time.Minute
	}
	if o.MaxDocuments <= 0 {
		o.MaxDocuments = 30
	}
	if o.RawRetention <= 0 {
		o.RawRetention = 90 * 24 * time.Hour
	}
	return o
}

// FourEyes refuses a second approval by deciderID of a case first approved
// by requesterID (iam.CredentialLinkBetween in the wiring); nil = only the
// same admin is refused.
type FourEyes func(ctx context.Context, q db.Querier, requesterID, deciderID string) error

// Deps are the Service's dependencies.
type Deps struct {
	DB    *pgxpool.Pool
	Box   *secretbox.Box
	Clock clock.Clock
	Log   *slog.Logger
	Jobs  JobInserter
	// Inquirer is the inquiry adapter; nil = no automatic checks (every case
	// goes to manual review).
	Inquirer Inquirer
	// Notifier reports results to the account's members (notify.Nop in tests).
	Notifier notify.Notifier
	// OTP returns the one-time code service (commitment signature); it may
	// return nil while identity is not wired.
	OTP      func() notify.OTP
	FourEyes FourEyes
	Options  Options
}

// Service runs the customer KYC flow (docs/customer-panel-plan.md §4).
type Service struct {
	db       *pgxpool.Pool
	box      *secretbox.Box
	clock    clock.Clock
	log      *slog.Logger
	jobs     JobInserter
	inq      Inquirer
	notifier notify.Notifier
	otp      func() notify.OTP
	fourEyes FourEyes
	opts     Options

	keyMu   sync.Mutex
	hashKey []byte
}

// New returns the service.
func New(d Deps) *Service {
	s := &Service{db: d.DB, box: d.Box, clock: d.Clock, log: d.Log, jobs: d.Jobs, inq: d.Inquirer, notifier: d.Notifier,
		otp: d.OTP, fourEyes: d.FourEyes, opts: d.Options.withDefaults()}
	if s.clock == nil {
		s.clock = clock.System{}
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	if s.notifier == nil {
		s.notifier = notify.Nop{}
	}
	if s.otp == nil {
		s.otp = func() notify.OTP { return nil }
	}
	return s
}

func (s *Service) now() time.Time { return s.clock.Now().UTC() }

// Inquirer returns the configured adapter (nil when none).
func (s *Service) Inquirer() Inquirer { return s.inq }

func (s *Service) provider() string {
	if s.inq == nil {
		return "manual"
	}
	return s.inq.Kind()
}

// ---------------------------------------------------------------- keyed hash

const hashKeyName = "hash_key"

// key returns the HMAC key, creating it on first use (kyc_secrets).
func (s *Service) key(ctx context.Context) ([]byte, error) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	if s.hashKey != nil {
		return s.hashKey, nil
	}
	aad := "kyc_secrets:" + hashKeyName
	load := func() (string, error) {
		var enc string
		err := s.db.QueryRow(ctx, `SELECT value_enc FROM kyc_secrets WHERE name = $1`, hashKeyName).Scan(&enc)
		return enc, err
	}
	enc, err := load()
	if db.IsNotFound(err) {
		raw := make([]byte, 32)
		if _, rerr := rand.Read(raw); rerr != nil {
			return nil, rerr
		}
		sealed, serr := s.box.EncryptString(base64.StdEncoding.EncodeToString(raw), aad)
		if serr != nil {
			return nil, serr
		}
		if _, ierr := s.db.Exec(ctx, `INSERT INTO kyc_secrets (name, value_enc, created_at) VALUES ($1, $2, $3) ON CONFLICT (name) DO NOTHING`,
			hashKeyName, sealed, s.now()); ierr != nil {
			return nil, ierr
		}
		// A concurrent first use may have won the insert: read back.
		enc, err = load()
	}
	if err != nil {
		return nil, err
	}
	b64, err := s.box.DecryptString(enc, aad)
	if err != nil {
		return nil, err
	}
	k, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, err
	}
	s.hashKey = k
	return k, nil
}

// hash is the hex HMAC-SHA256 of the parts (domain-separated by the first).
func (s *Service) hash(ctx context.Context, parts ...string) (string, error) {
	k, err := s.key(ctx)
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, k)
	m.Write([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(m.Sum(nil)), nil
}

// NationalCodeHash is the keyed hash of a (valid) national code, the same
// for every account (duplicate detection).
func (s *Service) NationalCodeHash(ctx context.Context, code string) (string, error) {
	return s.hash(ctx, "national_code", code)
}

// ---------------------------------------------------------------- secretbox

func (s *Service) seal(v, aad string) (string, error) {
	if v == "" {
		return "", nil
	}
	return s.box.EncryptString(v, aad)
}

func (s *Service) open(enc, aad string) (string, error) {
	if enc == "" {
		return "", nil
	}
	return s.box.DecryptString(enc, aad)
}

func subjectAAD(id, field string) string { return "kyc_subjects:" + id + ":" + field }

// ---------------------------------------------------------------- profile

// profile is the kyc_profiles row of an account (zero when none).
type profile struct {
	exists             bool
	TenantID           string
	PersonID           string
	CompanyID          string
	LivenessPassedAt   time.Time
	LivenessSessionID  string
	CommitmentVersion  string
	CommitmentSignedAt time.Time
	CommitmentConsent  string
	ReviewRequestedAt  time.Time
	ReviewLevel        int
	FirstApprovalBy    string
	FirstApprovalName  string
	FirstApprovalAt    time.Time
	Reason             Reason
	StateChangedAt     time.Time
}

func (p profile) commitmentSigned() bool {
	return !p.CommitmentSignedAt.IsZero() && p.CommitmentVersion == CommitmentVersion
}

func loadProfile(ctx context.Context, q db.Querier, tenantID string, forUpdate bool) (profile, error) {
	lock := ""
	if forUpdate {
		lock = " FOR UPDATE"
	}
	var p profile
	var tid uuid.UUID
	var person, company, sess, consent, firstBy *uuid.UUID
	var live, signed, review, first *time.Time
	var version, firstName, reason *string
	var level *int16
	err := q.QueryRow(ctx, `SELECT tenant_id, person_id, company_id, liveness_passed_at, liveness_session_id, commitment_version,
			commitment_signed_at, commitment_consent_id, review_requested_at, review_level, first_approval_by, first_approval_name,
			first_approval_at, reason, state_changed_at
		FROM kyc_profiles WHERE tenant_id = $1`+lock, tenantID).Scan(&tid, &person, &company, &live, &sess, &version, &signed, &consent,
		&review, &level, &firstBy, &firstName, &first, &reason, &p.StateChangedAt)
	if db.IsNotFound(err) {
		return profile{TenantID: tenantID}, nil
	}
	if err != nil {
		return profile{}, err
	}
	p.exists, p.TenantID = true, tid.String()
	p.PersonID, p.CompanyID, p.LivenessSessionID, p.CommitmentConsent, p.FirstApprovalBy =
		uuidStr(person), uuidStr(company), uuidStr(sess), uuidStr(consent), uuidStr(firstBy)
	p.LivenessPassedAt, p.CommitmentSignedAt, p.ReviewRequestedAt, p.FirstApprovalAt = tval(live), tval(signed), tval(review), tval(first)
	p.CommitmentVersion, p.FirstApprovalName, p.Reason = sval(version), sval(firstName), Reason(sval(reason))
	if level != nil {
		p.ReviewLevel = int(*level)
	}
	p.StateChangedAt = p.StateChangedAt.UTC()
	return p, nil
}

// saveProfile upserts p.
func saveProfile(ctx context.Context, tx pgx.Tx, p profile, now time.Time) error {
	if p.StateChangedAt.IsZero() {
		p.StateChangedAt = now
	}
	var level any
	if p.ReviewLevel > 0 {
		level = p.ReviewLevel
	}
	_, err := tx.Exec(ctx, `INSERT INTO kyc_profiles (tenant_id, person_id, company_id, liveness_passed_at, liveness_session_id,
			commitment_version, commitment_signed_at, commitment_consent_id, review_requested_at, review_level, first_approval_by,
			first_approval_name, first_approval_at, reason, state_changed_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
		ON CONFLICT (tenant_id) DO UPDATE SET person_id = EXCLUDED.person_id, company_id = EXCLUDED.company_id,
			liveness_passed_at = EXCLUDED.liveness_passed_at, liveness_session_id = EXCLUDED.liveness_session_id,
			commitment_version = EXCLUDED.commitment_version, commitment_signed_at = EXCLUDED.commitment_signed_at,
			commitment_consent_id = EXCLUDED.commitment_consent_id, review_requested_at = EXCLUDED.review_requested_at,
			review_level = EXCLUDED.review_level, first_approval_by = EXCLUDED.first_approval_by,
			first_approval_name = EXCLUDED.first_approval_name, first_approval_at = EXCLUDED.first_approval_at,
			reason = EXCLUDED.reason, state_changed_at = EXCLUDED.state_changed_at, updated_at = EXCLUDED.updated_at`,
		p.TenantID, nullUUID(p.PersonID), nullUUID(p.CompanyID), nullTime(p.LivenessPassedAt), nullUUID(p.LivenessSessionID),
		nullStr(p.CommitmentVersion), nullTime(p.CommitmentSignedAt), nullUUID(p.CommitmentConsent), nullTime(p.ReviewRequestedAt),
		level, nullUUID(p.FirstApprovalBy), nullStr(p.FirstApprovalName), nullTime(p.FirstApprovalAt), nullStr(string(p.Reason)),
		p.StateChangedAt, now)
	return err
}

// clearReview ends a pending review request and four-eyes approval.
func (p *profile) clearReview() {
	p.ReviewRequestedAt, p.ReviewLevel = time.Time{}, 0
	p.FirstApprovalBy, p.FirstApprovalName, p.FirstApprovalAt = "", "", time.Time{}
}

// ---------------------------------------------------------------- subjects

// subject is a kyc_subjects row (encrypted fields stay encrypted).
type subject struct {
	ID                   string
	TenantID             string
	Kind                 string // person | company
	Role                 string
	Status               string
	Reason               Reason
	InputHash            string
	NationalCodeHash     string
	NationalCodeEnc      string
	NationalCodeMasked   string
	BirthDateEnc         string
	FullName             string
	Mobile               string
	PostalCodeEnc        string
	AddressEnc           string
	CompanyNationalID    string
	CompanyName          string
	RegistrationNumber   string
	CompanyStatus        string
	EconomicCode         string
	RegisteredAddress    string
	RegisteredPostalCode string
	SignatoryHashes      []string
	SignatoryMatch       *bool
	CheckAttempts        int
	VerifiedAt           time.Time
	CreatedBy            string
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

const subjectCols = `id, tenant_id, kind, role, status, coalesce(reason, ''), input_hash, coalesce(national_code_hash, ''),
	coalesce(national_code_enc, ''), coalesce(national_code_masked, ''), coalesce(birth_date_enc, ''), coalesce(full_name, ''),
	coalesce(mobile, ''), coalesce(postal_code_enc, ''), coalesce(address_enc, ''), coalesce(company_national_id, ''),
	coalesce(company_name, ''), coalesce(registration_number, ''), coalesce(company_status, ''), coalesce(economic_code, ''),
	coalesce(registered_address, ''), coalesce(registered_postal_code, ''), coalesce(signatory_hashes, '{}'), signatory_match,
	check_attempts, verified_at, coalesce(created_by::text, ''), created_at, updated_at`

func scanSubject(row pgx.Row) (subject, error) {
	var x subject
	var id, tid uuid.UUID
	var verified *time.Time
	var reason string
	if err := row.Scan(&id, &tid, &x.Kind, &x.Role, &x.Status, &reason, &x.InputHash, &x.NationalCodeHash, &x.NationalCodeEnc,
		&x.NationalCodeMasked, &x.BirthDateEnc, &x.FullName, &x.Mobile, &x.PostalCodeEnc, &x.AddressEnc, &x.CompanyNationalID,
		&x.CompanyName, &x.RegistrationNumber, &x.CompanyStatus, &x.EconomicCode, &x.RegisteredAddress, &x.RegisteredPostalCode,
		&x.SignatoryHashes, &x.SignatoryMatch, &x.CheckAttempts, &verified, &x.CreatedBy, &x.CreatedAt, &x.UpdatedAt); err != nil {
		if db.IsNotFound(err) {
			return subject{}, ErrNotFound
		}
		return subject{}, err
	}
	x.ID, x.TenantID, x.Reason, x.VerifiedAt = id.String(), tid.String(), Reason(reason), tval(verified)
	x.CreatedAt, x.UpdatedAt = x.CreatedAt.UTC(), x.UpdatedAt.UTC()
	return x, nil
}

func loadSubject(ctx context.Context, q db.Querier, id string, forUpdate bool) (subject, error) {
	if _, err := uuid.Parse(id); err != nil {
		return subject{}, ErrNotFound
	}
	lock := ""
	if forUpdate {
		lock = " FOR UPDATE"
	}
	return scanSubject(q.QueryRow(ctx, `SELECT `+subjectCols+` FROM kyc_subjects WHERE id = $1`+lock, id))
}

// loadOptionalSubject is loadSubject for a possibly empty id (nil, nil).
func loadOptionalSubject(ctx context.Context, q db.Querier, id string, forUpdate bool) (*subject, error) {
	if id == "" {
		return nil, nil
	}
	x, err := loadSubject(ctx, q, id, forUpdate)
	if err != nil {
		return nil, err
	}
	return &x, nil
}

func insertSubject(ctx context.Context, tx pgx.Tx, x subject) error {
	_, err := tx.Exec(ctx, `INSERT INTO kyc_subjects (id, tenant_id, kind, role, status, reason, input_hash, national_code_hash,
			national_code_enc, national_code_masked, birth_date_enc, mobile, postal_code_enc, company_national_id, economic_code,
			created_by, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $17)`,
		x.ID, x.TenantID, x.Kind, x.Role, x.Status, nullStr(string(x.Reason)), x.InputHash, nullStr(x.NationalCodeHash),
		nullStr(x.NationalCodeEnc), nullStr(x.NationalCodeMasked), nullStr(x.BirthDateEnc), nullStr(x.Mobile),
		nullStr(x.PostalCodeEnc), nullStr(x.CompanyNationalID), nullStr(x.EconomicCode), nullUUID(x.CreatedBy), x.CreatedAt)
	return err
}

// updateSubject writes the mutable fields of x.
func updateSubject(ctx context.Context, tx pgx.Tx, x subject, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE kyc_subjects SET status = $2, reason = $3, full_name = $4, address_enc = $5, company_name = $6,
			registration_number = $7, company_status = $8, economic_code = $9, registered_address = $10, registered_postal_code = $11,
			signatory_hashes = $12, signatory_match = $13, check_attempts = $14, verified_at = $15, updated_at = $16
		WHERE id = $1`,
		x.ID, x.Status, nullStr(string(x.Reason)), nullStr(x.FullName), nullStr(x.AddressEnc), nullStr(x.CompanyName),
		nullStr(x.RegistrationNumber), nullStr(x.CompanyStatus), nullStr(x.EconomicCode), nullStr(x.RegisteredAddress),
		nullStr(x.RegisteredPostalCode), x.SignatoryHashes, x.SignatoryMatch, x.CheckAttempts, nullTime(x.VerifiedAt), now)
	return err
}

// personSecrets are the decrypted inputs of a person subject.
type personSecrets struct {
	NationalCode string
	BirthDate    string // Jalali YYYY/MM/DD
	PostalCode   string
	Address      *Address
}

func (s *Service) openPerson(x subject) (personSecrets, error) {
	var out personSecrets
	var err error
	if out.NationalCode, err = s.open(x.NationalCodeEnc, subjectAAD(x.ID, "national_code")); err != nil {
		return out, err
	}
	if out.BirthDate, err = s.open(x.BirthDateEnc, subjectAAD(x.ID, "birth_date")); err != nil {
		return out, err
	}
	if out.PostalCode, err = s.open(x.PostalCodeEnc, subjectAAD(x.ID, "postal_code")); err != nil {
		return out, err
	}
	if x.AddressEnc != "" {
		raw, err := s.open(x.AddressEnc, subjectAAD(x.ID, "address"))
		if err != nil {
			return out, err
		}
		var a Address
		if err := json.Unmarshal([]byte(raw), &a); err != nil {
			return out, err
		}
		out.Address = &a
	}
	return out, nil
}

// ---------------------------------------------------------------- audit + notify

// record audits a KYC change of the tenant in tx.
func record(ctx context.Context, tx pgx.Tx, now time.Time, tenantID, action string, before, after any) error {
	return audit.Record(ctx, tx, now, audit.Entry{Action: action, EntityType: "tenant", EntityID: tenantID,
		Before: before, After: after, TenantID: tenantID})
}

// notifyEvent tells the account's members, in tx.
func (s *Service) notifyEvent(ctx context.Context, tx pgx.Tx, tenantID string, kind notify.Kind, title, body string) error {
	return s.notifier.Notify(ctx, tx, notify.Event{TenantID: tenantID, Kind: kind, Title: title, Body: body, Link: "/kyc"})
}

// ---------------------------------------------------------------- helpers

func uuidStr(u *uuid.UUID) string {
	if u == nil {
		return ""
	}
	return u.String()
}

func tval(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return t.UTC()
}

func sval(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullUUID(s string) any {
	if s == "" {
		return nil
	}
	u, err := uuid.Parse(s)
	if err != nil {
		return nil
	}
	return u
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

func isNotFound(err error) bool { return errors.Is(err, ErrNotFound) }
