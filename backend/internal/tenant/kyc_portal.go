package tenant

// Helpers of the portal KYC flow (internal/kyc). They run inside the
// caller's transaction and do not audit: the kyc module records one audit
// entry per transition with the context it has (checks, reviewer, reason).

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
)

// Document review states (tenant_kyc_documents.status).
const (
	DocumentPending  = "pending"
	DocumentAccepted = "accepted"
	DocumentRejected = "rejected"
)

// ErrInvalidKYCLevel is returned by ApplyKYC for a level outside 0..2 or a
// verified status below level 1.
var ErrInvalidKYCLevel = errors.New("tenant: invalid kyc level")

// KYCDocument is a KYC document with its review state.
type KYCDocument struct {
	Document
	Status     string // DocumentPending | DocumentAccepted | DocumentRejected
	Reason     string // reason code of a rejection
	ReviewedBy string
	ReviewedAt time.Time
	ExpiresAt  time.Time
}

const kycDocCols = docCols + `, status, coalesce(reason, ''), coalesce(reviewed_by::text, ''), reviewed_at, expires_at`

func scanKYCDoc(row pgx.Row) (KYCDocument, error) {
	var d KYCDocument
	var id, tid uuid.UUID
	var typ string
	var reviewedAt, expiresAt *time.Time
	if err := row.Scan(&id, &tid, &typ, &d.FileName, &d.ContentType, &d.Size, &d.SHA256, &d.Note, &d.UploadedBy, &d.CreatedAt,
		&d.Status, &d.Reason, &d.ReviewedBy, &reviewedAt, &expiresAt); err != nil {
		if db.IsNotFound(err) {
			return KYCDocument{}, ErrDocumentNotFound
		}
		return KYCDocument{}, err
	}
	d.ID, d.TenantID, d.Type, d.CreatedAt = id.String(), tid.String(), DocumentType(typ), d.CreatedAt.UTC()
	if reviewedAt != nil {
		d.ReviewedAt = reviewedAt.UTC()
	}
	if expiresAt != nil {
		d.ExpiresAt = expiresAt.UTC()
	}
	return d, nil
}

// ListKYCDocuments returns the tenant's documents with their review state,
// newest first (at most limit; limit <= 0 = all).
func ListKYCDocuments(ctx context.Context, q db.Querier, tenantID string, limit int) ([]KYCDocument, error) {
	tid, err := parseID(tenantID)
	if err != nil {
		return nil, err
	}
	var lim any
	if limit > 0 {
		lim = limit
	}
	rows, err := q.Query(ctx, `SELECT `+kycDocCols+` FROM tenant_kyc_documents WHERE tenant_id = $1 ORDER BY id DESC LIMIT $2`, tid, lim)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (KYCDocument, error) { return scanKYCDoc(r) })
}

// GetKYCDocument returns one document of the tenant (ErrDocumentNotFound
// for an unknown id or another tenant's document). forUpdate locks it.
func GetKYCDocument(ctx context.Context, q db.Querier, tenantID, docID string, forUpdate bool) (KYCDocument, error) {
	tid, err := parseID(tenantID)
	if err != nil {
		return KYCDocument{}, ErrDocumentNotFound
	}
	did, err := uuid.Parse(docID)
	if err != nil {
		return KYCDocument{}, ErrDocumentNotFound
	}
	lock := ""
	if forUpdate {
		lock = " FOR UPDATE"
	}
	return scanKYCDoc(q.QueryRow(ctx, `SELECT `+kycDocCols+` FROM tenant_kyc_documents WHERE id = $1 AND tenant_id = $2`+lock, did, tid))
}

// KYCDocumentContent returns a document of the tenant with its content.
// It does not audit; callers record the view.
func KYCDocumentContent(ctx context.Context, q db.Querier, tenantID, docID string) (KYCDocument, []byte, error) {
	d, err := GetKYCDocument(ctx, q, tenantID, docID, false)
	if err != nil {
		return KYCDocument{}, nil, err
	}
	var content []byte
	if err := q.QueryRow(ctx, `SELECT content FROM tenant_kyc_documents WHERE id = $1`, d.ID).Scan(&content); err != nil {
		return KYCDocument{}, nil, err
	}
	return d, content, nil
}

// InsertKYCDocument stores a validated document as pending, without
// changing the tenant's KYC status (the portal flow decides that).
func InsertKYCDocument(ctx context.Context, tx pgx.Tx, tenantID string, in UploadInput, now time.Time) (KYCDocument, error) {
	tid, err := parseID(tenantID)
	if err != nil {
		return KYCDocument{}, err
	}
	id := ids.New()
	if _, err := tx.Exec(ctx, `INSERT INTO tenant_kyc_documents (id, tenant_id, type, file_name, content_type, size, sha256,
			content, note, uploaded_by, created_at, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 'pending')`,
		id, tid, string(in.Type), in.FileName, in.ContentType, int64(len(in.Content)), in.SHA256, in.Content,
		nullStr(in.Note), in.UploadedBy, now); err != nil {
		return KYCDocument{}, err
	}
	return GetKYCDocument(ctx, tx, tenantID, id.String(), false)
}

// DeleteKYCDocumentTx removes a document of the tenant and returns it.
func DeleteKYCDocumentTx(ctx context.Context, tx pgx.Tx, tenantID, docID string) (KYCDocument, error) {
	d, err := GetKYCDocument(ctx, tx, tenantID, docID, true)
	if err != nil {
		return KYCDocument{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM tenant_kyc_documents WHERE id = $1`, d.ID); err != nil {
		return KYCDocument{}, err
	}
	return d, nil
}

// SetKYCDocumentStatus records an admin's decision on a document (status
// DocumentAccepted or DocumentRejected with a reason code).
func SetKYCDocumentStatus(ctx context.Context, tx pgx.Tx, tenantID, docID, status, reason, reviewerID string, now time.Time) (KYCDocument, error) {
	if status != DocumentAccepted && status != DocumentRejected && status != DocumentPending {
		return KYCDocument{}, fmt.Errorf("%w: document status %q", ErrInvalidInput, status)
	}
	d, err := GetKYCDocument(ctx, tx, tenantID, docID, true)
	if err != nil {
		return KYCDocument{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE tenant_kyc_documents SET status = $2, reason = $3, reviewed_by = $4, reviewed_at = $5 WHERE id = $1`,
		d.ID, status, nullStr(reason), nullUUID(reviewerID), now); err != nil {
		return KYCDocument{}, err
	}
	return GetKYCDocument(ctx, tx, tenantID, docID, false)
}

// LockKYC locks the tenant row in tx and returns it (ErrNotFound).
func LockKYC(ctx context.Context, tx pgx.Tx, tenantID string) (Record, error) {
	uid, err := parseID(tenantID)
	if err != nil {
		return Record{}, err
	}
	return scanTenant(tx.QueryRow(ctx, `SELECT `+tenantCols+` FROM tenants WHERE id = $1 FOR UPDATE`, uid))
}

// ReadRecord returns the tenant without locking (ErrNotFound).
func ReadRecord(ctx context.Context, q db.Querier, tenantID string) (Record, error) {
	uid, err := parseID(tenantID)
	if err != nil {
		return Record{}, err
	}
	return scanTenant(q.QueryRow(ctx, `SELECT `+tenantCols+` FROM tenants WHERE id = $1`, uid))
}

// KYCChange is a KYC transition of the portal flow. Nil pointers keep the
// current value; a non-nil empty string clears a text column.
type KYCChange struct {
	Status *KYCStatus
	Level  *int
	// LegalName, EconomicCode, RegisteredAddress and PostalCode feed
	// invoices.
	LegalName         *string
	EconomicCode      *string
	RegisteredAddress *string
	PostalCode        *string
	// Note is the reason shown to admins (kyc_note); ReviewedBy is the
	// deciding admin ("" for automatic decisions, which also leaves
	// kyc_reviewed_at unchanged).
	Note       *string
	ReviewedBy string
	// Activate moves a pending_kyc tenant to active when the result is
	// verified (tenant.CheckStatusChange still applies).
	Activate bool
}

// ApplyKYC applies ch to the tenant locked in tx (lock it with LockKYC
// first) and returns the tenant before and after. A verified status needs
// level >= 1 (ErrInvalidKYCLevel); an active tenant must stay verified
// (ErrKYCRequired, as tenant.CheckStatusChange).
func ApplyKYC(ctx context.Context, tx pgx.Tx, tenantID string, ch KYCChange, now time.Time) (before, after Record, err error) {
	if before, err = ReadRecord(ctx, tx, tenantID); err != nil {
		return Record{}, Record{}, err
	}
	kyc, level, status := before.KYCStatus, before.KYCLevel, before.Status
	if ch.Status != nil {
		if !ch.Status.Valid() {
			return Record{}, Record{}, fmt.Errorf("%w: kyc status %q", ErrInvalidInput, *ch.Status)
		}
		kyc = *ch.Status
	}
	if ch.Level != nil {
		level = *ch.Level
	}
	if level < 0 || level > 2 || (kyc == KYCVerified && level < 1) {
		return Record{}, Record{}, ErrInvalidKYCLevel
	}
	if ch.Activate && kyc == KYCVerified && status == StatusPendingKYC {
		status = StatusActive
	}
	if err := CheckStatusChange(status, kyc); err != nil {
		return Record{}, Record{}, err
	}
	set := []string{"kyc_status = $2", "kyc_level = $3", "status = $4", "updated_at = $5"}
	args := []any{before.ID, string(kyc), level, string(status), now}
	text := func(col string, v *string) {
		if v == nil {
			return
		}
		args = append(args, nullStr(*v))
		set = append(set, fmt.Sprintf("%s = $%d", col, len(args)))
	}
	text("legal_name", ch.LegalName)
	text("economic_code", ch.EconomicCode)
	text("registered_address", ch.RegisteredAddress)
	text("postal_code", ch.PostalCode)
	text("kyc_note", ch.Note)
	if ch.ReviewedBy != "" {
		args = append(args, nullUUID(ch.ReviewedBy))
		set = append(set, fmt.Sprintf("kyc_reviewed_by = $%d, kyc_reviewed_at = $5", len(args)))
	}
	q := `UPDATE tenants SET `
	for i, s := range set {
		if i > 0 {
			q += ", "
		}
		q += s
	}
	if _, err := tx.Exec(ctx, q+` WHERE id = $1`, args...); err != nil {
		return Record{}, Record{}, err
	}
	after, err = ReadRecord(ctx, tx, tenantID)
	return before, after, err
}
