package tenant

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/settings"
)

// Errors of the admin operations (codes as in core.yaml).
var (
	ErrExists               = errors.New("tenant: national id exists")     // 409 tenant_exists
	ErrInvalidKYCTransition = errors.New("tenant: invalid kyc transition") // 409 invalid_kyc_transition
	ErrKYCDocumentsMissing  = errors.New("tenant: no kyc documents")       // 409 kyc_documents_missing
	ErrKYCAlreadyVerified   = errors.New("tenant: kyc already verified")   // 409 kyc_already_verified
	ErrNoteRequired         = errors.New("tenant: note required")          // 422 note_required
	ErrDocumentNotFound     = errors.New("tenant: kyc document not found") // 404
	ErrAPIKeyNotFound       = errors.New("tenant: api key not found")      // 404
	ErrAPIKeyRevoked        = errors.New("tenant: api key revoked")        // 409 api_key_revoked
	ErrInvalidInput         = errors.New("tenant: invalid input")          // 422 validation_failed
)

// Type of tenant.
type Type string

const (
	TypeIndividual Type = "individual"
	TypeCompany    Type = "company"
)

// Record is the full admin view of a tenant (core.yaml Tenant). Optional
// fields are "" / nil when unset.
type Record struct {
	ID                string
	Name              string
	Type              Type
	NationalID        string
	ContactName       string
	ContactMobile     string
	ContactEmail      string
	Status            Status
	KYCStatus         KYCStatus
	KYCLevel          int
	LegalName         string
	EconomicCode      string
	RegisteredAddress string
	PostalCode        string
	KYCNote           string
	KYCReviewedAt     time.Time
	KYCReviewedBy     string
	PriceListID       string
	DailyMessageLimit *int64
	MaxTPS            *int
	RefundUndelivered bool
	Note              string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// Service implements Directory and the admin operations on tenants, KYC
// documents and API keys.
type Service struct {
	pool     *pgxpool.Pool
	clock    clock.Clock
	settings settings.Reader
}

var _ Directory = (*Service)(nil)

// NewService returns a Service. st resolves the default limits.
func NewService(pool *pgxpool.Pool, clk clock.Clock, st settings.Reader) *Service {
	return &Service{pool: pool, clock: clk, settings: st}
}

func (s *Service) now() time.Time { return s.clock.Now().UTC() }

const tenantCols = `id, name, type, coalesce(national_id, ''), coalesce(contact_name, ''), contact_mobile,
	coalesce(contact_email, ''), status, kyc_status, coalesce(kyc_note, ''), kyc_reviewed_at,
	coalesce(kyc_reviewed_by::text, ''), coalesce(price_list_id::text, ''), daily_message_limit, max_tps,
	refund_undelivered, coalesce(note, ''), created_at, updated_at, kyc_level, coalesce(legal_name, ''),
	coalesce(economic_code, ''), coalesce(registered_address, ''), coalesce(postal_code, '')`

func scanTenant(row pgx.Row) (Record, error) {
	var r Record
	var id uuid.UUID
	var typ, status, kyc string
	var reviewedAt *time.Time
	if err := row.Scan(&id, &r.Name, &typ, &r.NationalID, &r.ContactName, &r.ContactMobile, &r.ContactEmail,
		&status, &kyc, &r.KYCNote, &reviewedAt, &r.KYCReviewedBy, &r.PriceListID, &r.DailyMessageLimit, &r.MaxTPS,
		&r.RefundUndelivered, &r.Note, &r.CreatedAt, &r.UpdatedAt, &r.KYCLevel, &r.LegalName, &r.EconomicCode,
		&r.RegisteredAddress, &r.PostalCode); err != nil {
		if db.IsNotFound(err) {
			return Record{}, ErrNotFound
		}
		return Record{}, err
	}
	r.ID, r.Type, r.Status, r.KYCStatus = id.String(), Type(typ), Status(status), KYCStatus(kyc)
	if reviewedAt != nil {
		r.KYCReviewedAt = reviewedAt.UTC()
	}
	r.CreatedAt, r.UpdatedAt = r.CreatedAt.UTC(), r.UpdatedAt.UTC()
	return r, nil
}

func parseID(id string) (uuid.UUID, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, ErrNotFound
	}
	return u, nil
}

// GetRecord returns the tenant, or ErrNotFound.
func (s *Service) GetRecord(ctx context.Context, q db.Querier, id string) (Record, error) {
	uid, err := parseID(id)
	if err != nil {
		return Record{}, err
	}
	return scanTenant(q.QueryRow(ctx, `SELECT `+tenantCols+` FROM tenants WHERE id = $1`, uid))
}

func (s *Service) lockRecord(ctx context.Context, tx pgx.Tx, id string) (Record, error) {
	uid, err := parseID(id)
	if err != nil {
		return Record{}, err
	}
	return scanTenant(tx.QueryRow(ctx, `SELECT `+tenantCols+` FROM tenants WHERE id = $1 FOR UPDATE`, uid))
}

// Exists reports whether tenant id exists.
func (s *Service) Exists(ctx context.Context, q db.Querier, id string) (bool, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return false, nil
	}
	var ok bool
	err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tenants WHERE id = $1)`, uid).Scan(&ok)
	return ok, err
}

// Get implements Directory: the tenant with effective limits.
func (s *Service) Get(ctx context.Context, q db.Querier, tenantID string) (Tenant, error) {
	r, err := s.GetRecord(ctx, q, tenantID)
	if err != nil {
		return Tenant{}, err
	}
	t := Tenant{
		ID: r.ID, Name: r.Name, Status: r.Status, KYCStatus: r.KYCStatus, KYCLevel: r.KYCLevel,
		PriceListID: r.PriceListID, RefundUndelivered: r.RefundUndelivered,
	}
	if r.DailyMessageLimit != nil {
		t.DailyMessageLimit = *r.DailyMessageLimit
	}
	if r.MaxTPS != nil {
		t.MaxTPS = *r.MaxTPS
	}
	if t.DailyMessageLimit == 0 || t.MaxTPS == 0 {
		st, err := s.settings.Get(ctx, q)
		if err != nil {
			return Tenant{}, err
		}
		if t.DailyMessageLimit == 0 {
			t.DailyMessageLimit = st.DefaultDailyMessageLimit
			if r.KYCLevel < 2 && t.DailyMessageLimit > Level1DailyLimit {
				t.DailyMessageLimit = Level1DailyLimit
			}
		}
		if t.MaxTPS == 0 {
			t.MaxTPS = st.DefaultMaxTPS
		}
	}
	return t, nil
}

// Filter narrows List; zero fields are ignored.
type Filter struct {
	Search    string // name substring, national id prefix or contact mobile
	Status    Status
	KYCStatus KYCStatus
}

// List returns tenants newest first. after is the previous page's last id.
func (s *Service) List(ctx context.Context, q db.Querier, f Filter, mobileSearch string, limit int, after string) ([]Record, string, error) {
	var afterID *uuid.UUID
	if after != "" {
		u, err := uuid.Parse(after)
		if err != nil {
			return nil, "", ErrInvalidInput
		}
		afterID = &u
	}
	var like, prefix, mobile any
	if q := strings.TrimSpace(f.Search); q != "" {
		like = "%" + escapeLike(q) + "%"
		prefix = escapeLike(q) + "%"
	}
	if mobileSearch != "" {
		mobile = mobileSearch
	}
	rows, err := q.Query(ctx, `SELECT `+tenantCols+` FROM tenants
		WHERE ($1::text IS NULL OR name ILIKE $1 OR national_id LIKE $2 OR contact_mobile LIKE $2
		       OR ($3::text IS NOT NULL AND contact_mobile = $3))
		  AND ($4::text IS NULL OR status = $4)
		  AND ($5::text IS NULL OR kyc_status = $5)
		  AND ($6::uuid IS NULL OR id < $6)
		ORDER BY id DESC LIMIT $7`,
		like, prefix, mobile, nullStr(string(f.Status)), nullStr(string(f.KYCStatus)), afterID, limit+1)
	if err != nil {
		return nil, "", err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Record, error) { return scanTenant(r) })
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = out[limit-1].ID
	}
	return out, next, nil
}

// CreateInput is a new tenant. Inputs are already normalized by the
// caller (canonical mobile, valid email, existing price list).
type CreateInput struct {
	Name              string
	Type              Type
	NationalID        string
	ContactName       string
	ContactMobile     string
	ContactEmail      string
	PriceListID       string
	DailyMessageLimit *int64
	MaxTPS            *int
	RefundUndelivered bool
	Note              string
	CreatedBy         string
}

// Create inserts a tenant in pending_kyc / not_submitted in its own
// transaction (see CreateTx).
func (s *Service) Create(ctx context.Context, in CreateInput) (Record, error) {
	var out Record
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		out, err = s.CreateTx(ctx, tx, in)
		return err
	})
	return out, err
}

// CreateTx inserts a tenant in pending_kyc / not_submitted with tx and
// audits tenant.create (actor from ctx), so a caller can create the tenant
// atomically with its own rows (portal signup: user, account, membership,
// session). ErrExists for a duplicate national id.
func (s *Service) CreateTx(ctx context.Context, tx pgx.Tx, in CreateInput) (Record, error) {
	now := s.now()
	id := ids.New()
	_, err := tx.Exec(ctx, `INSERT INTO tenants (id, name, type, national_id, contact_name, contact_mobile, contact_email,
			price_list_id, daily_message_limit, max_tps, refund_undelivered, note, created_by, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $14)`,
		id, strings.TrimSpace(in.Name), string(in.Type), nullStr(in.NationalID), nullStr(in.ContactName), in.ContactMobile,
		nullStr(in.ContactEmail), nullUUID(in.PriceListID), in.DailyMessageLimit, in.MaxTPS, in.RefundUndelivered,
		nullStr(in.Note), nullUUID(in.CreatedBy), now)
	if db.IsUniqueViolation(err, "tenants_national_id_key") {
		return Record{}, ErrExists
	}
	if err != nil {
		return Record{}, err
	}
	out, err := s.GetRecord(ctx, tx, id.String())
	if err != nil {
		return Record{}, err
	}
	if err := audit.Record(ctx, tx, now, audit.Entry{Action: "tenant.create", EntityType: "tenant", EntityID: out.ID, After: out}); err != nil {
		return Record{}, err
	}
	return out, nil
}

// Optional is a three-state PATCH value: Set false = unchanged; Set with
// Null = clear; otherwise Value.
type Optional[T any] struct {
	Set   bool
	Null  bool
	Value T
}

// Patch is a tenant update; zero Optionals are unchanged.
type Patch struct {
	Name              Optional[string]
	NationalID        Optional[string]
	ContactName       Optional[string]
	ContactMobile     Optional[string]
	ContactEmail      Optional[string]
	PriceListID       Optional[string]
	DailyMessageLimit Optional[int64]
	MaxTPS            Optional[int]
	RefundUndelivered Optional[bool]
	Note              Optional[string]
}

// Update applies p (status and KYC change only through their operations).
func (s *Service) Update(ctx context.Context, id string, p Patch) (Record, error) {
	now := s.now()
	var out Record
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		before, err := s.lockRecord(ctx, tx, id)
		if err != nil {
			return err
		}
		set := []string{"updated_at = $2"}
		args := []any{before.ID, now}
		col := func(name string, set_ bool, null bool, v any) {
			if !set_ {
				return
			}
			if null {
				v = nil
			}
			args = append(args, v)
			set = append(set, fmt.Sprintf("%s = $%d", name, len(args)))
		}
		col("name", p.Name.Set, false, strings.TrimSpace(p.Name.Value))
		col("national_id", p.NationalID.Set, p.NationalID.Null, nullStr(p.NationalID.Value))
		col("contact_name", p.ContactName.Set, p.ContactName.Null, nullStr(p.ContactName.Value))
		col("contact_mobile", p.ContactMobile.Set, false, p.ContactMobile.Value)
		col("contact_email", p.ContactEmail.Set, p.ContactEmail.Null, nullStr(p.ContactEmail.Value))
		col("price_list_id", p.PriceListID.Set, p.PriceListID.Null, nullUUID(p.PriceListID.Value))
		col("daily_message_limit", p.DailyMessageLimit.Set, p.DailyMessageLimit.Null, p.DailyMessageLimit.Value)
		col("max_tps", p.MaxTPS.Set, p.MaxTPS.Null, p.MaxTPS.Value)
		col("refund_undelivered", p.RefundUndelivered.Set, false, p.RefundUndelivered.Value)
		col("note", p.Note.Set, p.Note.Null, nullStr(p.Note.Value))
		_, err = tx.Exec(ctx, `UPDATE tenants SET `+strings.Join(set, ", ")+` WHERE id = $1`, args...)
		if db.IsUniqueViolation(err, "tenants_national_id_key") {
			return ErrExists
		}
		if err != nil {
			return err
		}
		if out, err = s.GetRecord(ctx, tx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "tenant.update", EntityType: "tenant", EntityID: id, Before: before, After: out})
	})
	return out, err
}

// SetStatus changes the status (CheckStatusChange: active needs verified
// KYC → ErrKYCRequired). reason is audited.
func (s *Service) SetStatus(ctx context.Context, id string, to Status, reason string) (Record, error) {
	now := s.now()
	var out Record
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		before, err := s.lockRecord(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := CheckStatusChange(to, before.KYCStatus); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tenants SET status = $2, updated_at = $3 WHERE id = $1`, before.ID, string(to), now); err != nil {
			return err
		}
		if out, err = s.GetRecord(ctx, tx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "tenant.set_status", EntityType: "tenant", EntityID: id,
			Before: map[string]any{"status": before.Status}, After: map[string]any{"status": out.Status, "reason": reason}})
	})
	return out, err
}

// ---------------------------------------------------------------- KYC

// DocumentType is a KYC document kind (KycDocumentType).
type DocumentType string

// Document is KYC document metadata.
type Document struct {
	ID          string
	TenantID    string
	Type        DocumentType
	FileName    string
	ContentType string
	Size        int64
	SHA256      string
	Note        string
	UploadedBy  string
	CreatedAt   time.Time
}

const docCols = `id, tenant_id, type, file_name, content_type, size, sha256, coalesce(note, ''), uploaded_by::text, created_at`

func scanDoc(row pgx.Row) (Document, error) {
	var d Document
	var id, tid uuid.UUID
	var typ string
	if err := row.Scan(&id, &tid, &typ, &d.FileName, &d.ContentType, &d.Size, &d.SHA256, &d.Note, &d.UploadedBy, &d.CreatedAt); err != nil {
		if db.IsNotFound(err) {
			return Document{}, ErrDocumentNotFound
		}
		return Document{}, err
	}
	d.ID, d.TenantID, d.Type, d.CreatedAt = id.String(), tid.String(), DocumentType(typ), d.CreatedAt.UTC()
	return d, nil
}

// ListDocuments returns the tenant's documents, newest first (ErrNotFound
// for an unknown tenant).
func (s *Service) ListDocuments(ctx context.Context, q db.Querier, tenantID string) ([]Document, error) {
	if _, err := s.GetRecord(ctx, q, tenantID); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT `+docCols+` FROM tenant_kyc_documents WHERE tenant_id = $1 ORDER BY id DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Document, error) { return scanDoc(r) })
}

// UploadInput is a validated KYC file.
type UploadInput struct {
	Type        DocumentType
	FileName    string
	ContentType string
	Content     []byte
	SHA256      string
	Note        string
	UploadedBy  string
}

// UploadDocument stores a document and submits KYC: not_submitted or
// rejected → pending. ErrKYCAlreadyVerified when KYC is verified.
func (s *Service) UploadDocument(ctx context.Context, tenantID string, in UploadInput) (Document, error) {
	now := s.now()
	var out Document
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		t, err := s.lockRecord(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		if t.KYCStatus == KYCVerified {
			return ErrKYCAlreadyVerified
		}
		id := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO tenant_kyc_documents (id, tenant_id, type, file_name, content_type, size, sha256,
				content, note, uploaded_by, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			id, t.ID, string(in.Type), in.FileName, in.ContentType, int64(len(in.Content)), in.SHA256, in.Content,
			nullStr(in.Note), in.UploadedBy, now); err != nil {
			return err
		}
		if t.KYCStatus != KYCPending {
			if _, err := tx.Exec(ctx, `UPDATE tenants SET kyc_status = 'pending', updated_at = $2 WHERE id = $1`, t.ID, now); err != nil {
				return err
			}
		}
		if out, err = scanDoc(tx.QueryRow(ctx, `SELECT `+docCols+` FROM tenant_kyc_documents WHERE id = $1`, id)); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "tenant.kyc_upload", EntityType: "tenant", EntityID: t.ID,
			Before: map[string]any{"kycStatus": t.KYCStatus}, After: map[string]any{"kycStatus": KYCPending, "document": out}})
	})
	return out, err
}

// DocumentContent returns a document with its content and audits the
// download.
func (s *Service) DocumentContent(ctx context.Context, tenantID, docID string) (Document, []byte, error) {
	tid, err := parseID(tenantID)
	if err != nil {
		return Document{}, nil, err
	}
	did, err := uuid.Parse(docID)
	if err != nil {
		return Document{}, nil, ErrDocumentNotFound
	}
	var d Document
	var content []byte
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := s.GetRecord(ctx, tx, tenantID); err != nil {
			return err
		}
		if d, err = scanDoc(tx.QueryRow(ctx, `SELECT `+docCols+` FROM tenant_kyc_documents WHERE id = $1 AND tenant_id = $2`, did, tid)); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT content FROM tenant_kyc_documents WHERE id = $1`, did).Scan(&content); err != nil {
			return err
		}
		return audit.Record(ctx, tx, s.now(), audit.Entry{Action: "tenant.kyc_download", EntityType: "tenant", EntityID: d.TenantID,
			After: map[string]any{"documentId": d.ID, "fileName": d.FileName}})
	})
	return d, content, err
}

// DeleteDocument removes a document (not once KYC is verified). Removing
// the last document of a pending tenant returns KYC to not_submitted.
func (s *Service) DeleteDocument(ctx context.Context, tenantID, docID string) error {
	did, err := uuid.Parse(docID)
	if err != nil {
		return ErrDocumentNotFound
	}
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		t, err := s.lockRecord(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		d, err := scanDoc(tx.QueryRow(ctx, `SELECT `+docCols+` FROM tenant_kyc_documents WHERE id = $1 AND tenant_id = $2`, did, t.ID))
		if err != nil {
			return err
		}
		if t.KYCStatus == KYCVerified {
			return ErrKYCAlreadyVerified
		}
		if _, err := tx.Exec(ctx, `DELETE FROM tenant_kyc_documents WHERE id = $1`, did); err != nil {
			return err
		}
		after := map[string]any{"deletedDocument": d}
		if t.KYCStatus == KYCPending {
			var left int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM tenant_kyc_documents WHERE tenant_id = $1`, t.ID).Scan(&left); err != nil {
				return err
			}
			if left == 0 {
				if _, err := tx.Exec(ctx, `UPDATE tenants SET kyc_status = 'not_submitted', updated_at = $2 WHERE id = $1`, t.ID, now); err != nil {
					return err
				}
				after["kycStatus"] = KYCNotSubmitted
			}
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "tenant.kyc_delete", EntityType: "tenant", EntityID: t.ID, After: after})
	})
}

// ReviewKYC approves or rejects KYC (core.yaml reviewTenantKyc):
//   - approve from pending → verified; pending_kyc tenants become active;
//   - reject from pending → rejected;
//   - reject from verified (revocation) → rejected; active → suspended.
//
// reject needs a note of 3+ characters (ErrNoteRequired); other
// transitions → ErrInvalidKYCTransition; approving with no documents →
// ErrKYCDocumentsMissing.
func (s *Service) ReviewKYC(ctx context.Context, tenantID string, approve bool, note, reviewerID string) (Record, error) {
	note = strings.TrimSpace(note)
	if !approve && len([]rune(note)) < 3 {
		return Record{}, ErrNoteRequired
	}
	now := s.now()
	var out Record
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		t, err := s.lockRecord(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		kyc, status := t.KYCStatus, t.Status
		switch {
		case approve && t.KYCStatus == KYCPending:
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM tenant_kyc_documents WHERE tenant_id = $1`, t.ID).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return ErrKYCDocumentsMissing
			}
			kyc = KYCVerified
			if status == StatusPendingKYC {
				status = StatusActive
			}
		case !approve && t.KYCStatus == KYCPending:
			kyc = KYCRejected
		case !approve && t.KYCStatus == KYCVerified:
			kyc = KYCRejected
			if status == StatusActive {
				status = StatusSuspended
			}
		default:
			return ErrInvalidKYCTransition
		}
		if err := CheckStatusChange(status, kyc); err != nil {
			return err
		}
		// An admin approval here (documents reviewed) is the full level 2; a
		// revocation drops the level.
		if _, err := tx.Exec(ctx, `UPDATE tenants SET kyc_status = $2, status = $3, kyc_note = $4, kyc_reviewed_at = $5,
				kyc_reviewed_by = $6, updated_at = $5,
				kyc_level = CASE WHEN $2 = 'verified' THEN GREATEST(kyc_level, 2) WHEN $2 = 'rejected' THEN 0 ELSE kyc_level END
			WHERE id = $1`,
			t.ID, string(kyc), string(status), nullStr(note), now, nullUUID(reviewerID)); err != nil {
			return err
		}
		if out, err = s.GetRecord(ctx, tx, t.ID); err != nil {
			return err
		}
		action := "tenant.kyc_reject"
		if approve {
			action = "tenant.kyc_approve"
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: action, EntityType: "tenant", EntityID: t.ID,
			Before: map[string]any{"kycStatus": t.KYCStatus, "status": t.Status},
			After:  map[string]any{"kycStatus": kyc, "status": status, "note": note}})
	})
	return out, err
}

// ---------------------------------------------------------------- helpers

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

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
