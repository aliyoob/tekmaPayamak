package payments

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/tenant"
)

// MaxReceiptSize bounds a receipt file (10 MiB).
const MaxReceiptSize = 10 << 20

// receiptsPerHour bounds receipt uploads per account.
const receiptsPerHour = 20

// maxTopupAmount bounds one bank-transfer top-up (10 billion rial).
const maxTopupAmount money.Rial = 10_000_000_000

// receiptTypes are the accepted receipt files (billing_files constraint).
var receiptTypes = map[string]bool{"image/jpeg": true, "image/png": true, "application/pdf": true}

// SniffReceipt returns the content type of a receipt detected from its
// bytes, or ErrUnsupportedFile / ErrFileTooLarge.
func SniffReceipt(content []byte) (string, error) {
	if len(content) == 0 {
		return "", ErrUnsupportedFile
	}
	if len(content) > MaxReceiptSize {
		return "", ErrFileTooLarge
	}
	ct := http.DetectContentType(content)
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	if !receiptTypes[ct] || bytes.HasPrefix(content, []byte("<")) {
		return "", ErrUnsupportedFile
	}
	return ct, nil
}

// UploadReceipt stores a transfer receipt of the account (attach it with
// CreateTopup within 24 hours; billing deletes unattached receipts).
func (s *Service) UploadReceipt(ctx context.Context, tenantID, userID, name string, content []byte) (billing.File, error) {
	ct, err := SniffReceipt(content)
	if err != nil {
		return billing.File{}, err
	}
	sum := sha256.Sum256(content)
	now := s.now()
	var out billing.File
	err = db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tenant.LockKYC(ctx, tx, tenantID); err != nil {
			if errors.Is(err, tenant.ErrNotFound) {
				return ErrNotFound
			}
			return err
		}
		var n int
		var oldest *time.Time
		if err := tx.QueryRow(ctx, `SELECT count(*), min(created_at) FROM customer_receipts WHERE tenant_id = $1 AND created_at > $2`,
			tenantID, now.Add(-time.Hour)).Scan(&n, &oldest); err != nil {
			return err
		}
		if n >= receiptsPerHour {
			retry := time.Minute
			if oldest != nil {
				retry = oldest.Add(time.Hour).Sub(now)
			}
			return &LimitError{RetryAfter: retry}
		}
		f, err := s.wallet.StoreReceiptTx(ctx, tx, name, ct, content, hex.EncodeToString(sum[:]), userID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO customer_receipts (file_id, tenant_id, user_id, created_at) VALUES ($1, $2, $3, $4)`,
			f.ID, tenantID, userID, now); err != nil {
			return err
		}
		out = f
		return nil
	})
	return out, err
}

// TopupInput is a bank transfer reported by a customer.
type TopupInput struct {
	TenantID       string
	UserID         string
	Amount         money.Rial
	Reference      string
	PaidAt         time.Time
	ReceiptFileID  string
	IdempotencyKey string
}

// Topup is a bank-transfer top-up as the portal shows it.
type Topup struct {
	ID        string
	Amount    money.Rial
	Reference string
	PaidAt    time.Time
	Status    string // pending | approved | rejected
	Note      string // the reviewer's note
	CreatedAt time.Time
}

func toTopup(t billing.Topup, paidAt *time.Time) Topup {
	out := Topup{ID: t.ID, Amount: t.Amount, Reference: t.Reference, PaidAt: t.CreatedAt, Status: string(t.Status),
		Note: t.DecisionNote, CreatedAt: t.CreatedAt}
	if paidAt != nil {
		out.PaidAt = paidAt.UTC()
	}
	return out
}

// CreateTopup reports a bank transfer with its receipt: a pending billing
// top-up that admins approve or reject (four-eyes: the deciding admin is
// never the requester). The same Idempotency-Key within 24 hours returns
// the original top-up (ErrIdempotencyReused with another body).
// billing.ErrDuplicateReference when the reference is already used.
func (s *Service) CreateTopup(ctx context.Context, in TopupInput) (Topup, error) {
	now := s.now()
	ref := strings.TrimSpace(in.Reference)
	switch {
	case in.Amount <= 0 || in.Amount > maxTopupAmount, len(ref) < 3, in.PaidAt.IsZero(),
		in.PaidAt.After(now.Add(10 * time.Minute)), in.PaidAt.Before(now.Add(-90 * 24 * time.Hour)):
		return Topup{}, ErrInvalidInput
	}
	key := strings.TrimSpace(in.IdempotencyKey)
	if key == "" {
		return Topup{}, ErrInvalidInput
	}
	hash := requestHash("createTopup", strconv.FormatInt(int64(in.Amount), 10), ref, in.PaidAt.UTC().Format(time.RFC3339), in.ReceiptFileID)
	fid, err := uuid.Parse(in.ReceiptFileID)
	if err != nil {
		return Topup{}, ErrReceiptNotFound
	}
	var out Topup
	err = db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tenant.LockKYC(ctx, tx, in.TenantID); err != nil {
			if errors.Is(err, tenant.ErrNotFound) {
				return ErrNotFound
			}
			return err
		}
		var oldID uuid.UUID
		var oldHash string
		var oldAt time.Time
		err := tx.QueryRow(ctx, `SELECT topup_id, request_hash, created_at FROM customer_topups WHERE tenant_id = $1 AND idempotency_key = $2`,
			in.TenantID, key).Scan(&oldID, &oldHash, &oldAt)
		switch {
		case err == nil && now.Sub(oldAt) < 24*time.Hour:
			if oldHash != hash {
				return ErrIdempotencyReused
			}
			out, err = s.getTopup(ctx, tx, in.TenantID, oldID.String())
			return err
		case err == nil:
			if _, err := tx.Exec(ctx, `UPDATE customer_topups SET idempotency_key = idempotency_key || ':' || topup_id::text
				WHERE tenant_id = $1 AND idempotency_key = $2`, in.TenantID, key); err != nil {
				return err
			}
		case !db.IsNotFound(err):
			return err
		}
		var owned bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_receipts WHERE file_id = $1 AND tenant_id = $2)`,
			fid, in.TenantID).Scan(&owned); err != nil {
			return err
		}
		if !owned {
			return ErrReceiptNotFound
		}
		t, err := s.wallet.CreateTopupTx(ctx, tx, billing.TopupInput{TenantID: in.TenantID, Amount: in.Amount,
			Method: billing.MethodBankTransfer, Reference: ref, ReceiptFileID: fid.String(),
			Note: "ثبت مشتری در پنل؛ تاریخ واریز " + in.PaidAt.UTC().Format(time.RFC3339), CreatedBy: in.UserID})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO customer_topups (topup_id, tenant_id, user_id, paid_at, idempotency_key, request_hash, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, t.ID, in.TenantID, in.UserID, in.PaidAt.UTC(), key, hash, now); err != nil {
			return err
		}
		paid := in.PaidAt.UTC()
		out = toTopup(t, &paid)
		return nil
	})
	if db.IsUniqueViolation(err, "customer_topups_idempotency_key") {
		// A concurrent request with the same key won.
		return s.CreateTopup(ctx, in)
	}
	if errors.Is(err, billing.ErrFileNotFound) || errors.Is(err, billing.ErrReceiptInUse) {
		return Topup{}, ErrReceiptNotFound
	}
	return out, err
}

func (s *Service) getTopup(ctx context.Context, q db.Querier, tenantID, id string) (Topup, error) {
	t, err := s.wallet.GetTopup(ctx, q, id)
	if errors.Is(err, billing.ErrTopupNotFound) || (err == nil && t.TenantID != tenantID) {
		return Topup{}, ErrNotFound
	}
	if err != nil {
		return Topup{}, err
	}
	var paid *time.Time
	if err := q.QueryRow(ctx, `SELECT paid_at FROM customer_topups WHERE topup_id = $1`, id).Scan(&paid); err != nil && !db.IsNotFound(err) {
		return Topup{}, err
	}
	return toTopup(t, paid), nil
}

// ListTopups returns the account's top-ups (its own and those an admin
// registered for it), newest first.
func (s *Service) ListTopups(ctx context.Context, tenantID string, limit int, after string) ([]Topup, string, error) {
	if _, err := uuid.Parse(tenantID); err != nil {
		return nil, "", ErrNotFound
	}
	if after != "" {
		if _, err := uuid.Parse(after); err != nil {
			return nil, "", ErrInvalidCursor
		}
	}
	list, next, err := s.wallet.ListTopups(ctx, s.db, tenantID, "", limit, after)
	if err != nil {
		return nil, "", err
	}
	ids := make([]uuid.UUID, 0, len(list))
	for _, t := range list {
		ids = append(ids, uuid.MustParse(t.ID))
	}
	paid := map[string]time.Time{}
	rows, err := s.db.Query(ctx, `SELECT topup_id::text, paid_at FROM customer_topups WHERE topup_id = ANY($1)`, ids)
	if err != nil {
		return nil, "", err
	}
	for rows.Next() {
		var id string
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			rows.Close()
			return nil, "", err
		}
		paid[id] = at
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	out := make([]Topup, len(list))
	for i, t := range list {
		var p *time.Time
		if at, ok := paid[t.ID]; ok {
			p = &at
		}
		out[i] = toTopup(t, p)
	}
	return out, next, nil
}
