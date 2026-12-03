package billing

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
)

// Errors of the wallet admin operations.
var (
	ErrTopupNotFound      = errors.New("billing: top-up not found")         // 404
	ErrAdjustmentNotFound = errors.New("billing: adjustment not found")     // 404
	ErrFileNotFound       = errors.New("billing: file not found")           // 404 / 422 on receiptFileId
	ErrAlreadyDecided     = errors.New("billing: already decided")          // 409 already_decided
	ErrDuplicateReference = errors.New("billing: duplicate reference")      // 409 duplicate_reference
	ErrReferenceRequired  = errors.New("billing: reference required")       // 422 reference_required
	ErrNoteRequired       = errors.New("billing: note required")            // 422 note_required
	ErrIdempotencyReused  = errors.New("billing: idempotency key reused")   // 422 idempotency_key_reused
	ErrReceiptInUse       = errors.New("billing: receipt already attached") // 422 validation_failed (receiptFileId)
)

// ApprovalStatus of a top-up or adjustment.
type ApprovalStatus string

const (
	ApprovalPending  ApprovalStatus = "pending"
	ApprovalApproved ApprovalStatus = "approved"
	ApprovalRejected ApprovalStatus = "rejected"
)

// Wallet is the admin service for wallets, top-ups, adjustments, receipts,
// ledger entries and holds. Money moves through the embedded ledger.
type Wallet struct {
	pool   *pgxpool.Pool
	clock  clock.Clock
	ledger *PGLedger
	// OnTopupDecided, when set, runs inside the transaction that approves
	// or rejects a top-up (after the posting and the audit entry), e.g. to
	// notify the customer. An error rolls the decision back.
	OnTopupDecided func(ctx context.Context, tx pgx.Tx, t Topup) error
}

// NewWallet returns the wallet admin service.
func NewWallet(pool *pgxpool.Pool, clk clock.Clock, ledger *PGLedger) *Wallet {
	return &Wallet{pool: pool, clock: clk, ledger: ledger}
}

func (w *Wallet) now() time.Time { return w.clock.Now().UTC() }

// ---------------------------------------------------------------- reads

// LedgerEntry is one wallet-side ledger entry (core.yaml LedgerEntry).
type LedgerEntry struct {
	ID            string
	TransactionID string
	Account       string // available | held
	Amount        money.Rial
	Kind          string
	Ref           string
	Memo          string
	CreatedAt     time.Time
}

// ListEntries returns the tenant's wallet entries newest first in
// [from, to).
func (w *Wallet) ListEntries(ctx context.Context, q db.Querier, tenantID string, from, to time.Time, limit int, after string) ([]LedgerEntry, string, error) {
	tid, err := uuid.Parse(tenantID)
	if err != nil {
		return nil, "", ErrInvalidRequest
	}
	var afterID any
	if after != "" {
		u, err := uuid.Parse(after)
		if err != nil {
			return nil, "", ErrInvalidRequest
		}
		afterID = u
	}
	rows, err := q.Query(ctx, `SELECT e.id, e.transaction_id, e.account, e.amount, t.kind, coalesce(t.ref, ''), coalesce(t.memo, ''), e.created_at
		FROM ledger_entries e JOIN ledger_transactions t ON t.id = e.transaction_id
		WHERE e.tenant_id = $1 AND e.account IN ('wallet_available', 'wallet_held')
		  AND ($2::timestamptz IS NULL OR e.created_at >= $2) AND ($3::timestamptz IS NULL OR e.created_at < $3)
		  AND ($4::uuid IS NULL OR e.id < $4)
		ORDER BY e.id DESC LIMIT $5`, tid, nullTime(from), nullTime(to), afterID, limit+1)
	if err != nil {
		return nil, "", err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (LedgerEntry, error) {
		var e LedgerEntry
		var id, txID uuid.UUID
		var amount int64
		err := r.Scan(&id, &txID, &e.Account, &amount, &e.Kind, &e.Ref, &e.Memo, &e.CreatedAt)
		e.ID, e.TransactionID, e.Amount, e.CreatedAt = id.String(), txID.String(), money.Rial(amount), e.CreatedAt.UTC()
		e.Account = strings.TrimPrefix(e.Account, "wallet_")
		return e, err
	})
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

// HoldView is a hold for the admin panel (core.yaml Hold).
type HoldView struct {
	ID        string
	TenantID  string
	Ref       string
	Amount    money.Rial
	Captured  money.Rial
	Released  money.Rial
	Open      bool
	ExpiresAt time.Time
	CreatedAt time.Time
	ClosedAt  time.Time
}

// Remaining is amount − captured − released.
func (h HoldView) Remaining() money.Rial { return h.Amount - h.Captured - h.Released }

// GetHold returns one hold.
func (w *Wallet) GetHold(ctx context.Context, q db.Querier, holdID string) (HoldView, error) {
	hid, err := uuid.Parse(holdID)
	if err != nil {
		return HoldView{}, ErrHoldNotFound
	}
	rows, err := q.Query(ctx, `SELECT `+holdCols+` FROM holds WHERE id = $1`, hid)
	if err != nil {
		return HoldView{}, err
	}
	h, err := pgx.CollectExactlyOneRow(rows, scanHold)
	if db.IsNotFound(err) {
		return HoldView{}, ErrHoldNotFound
	}
	return h, err
}

const holdCols = `id, tenant_id, ref, amount, captured, released, status, expires_at, created_at, closed_at`

func scanHold(r pgx.CollectableRow) (HoldView, error) {
	var h HoldView
	var id, tid uuid.UUID
	var amount, captured, released int64
	var status string
	var expires, closed *time.Time
	err := r.Scan(&id, &tid, &h.Ref, &amount, &captured, &released, &status, &expires, &h.CreatedAt, &closed)
	h.ID, h.TenantID = id.String(), tid.String()
	h.Amount, h.Captured, h.Released, h.Open = money.Rial(amount), money.Rial(captured), money.Rial(released), status == "open"
	if expires != nil {
		h.ExpiresAt = expires.UTC()
	}
	if closed != nil {
		h.ClosedAt = closed.UTC()
	}
	h.CreatedAt = h.CreatedAt.UTC()
	return h, err
}

// ListHolds returns the tenant's holds newest first; status "" = all.
func (w *Wallet) ListHolds(ctx context.Context, q db.Querier, tenantID, status string, limit int, after string) ([]HoldView, string, error) {
	tid, err := uuid.Parse(tenantID)
	if err != nil {
		return nil, "", ErrInvalidRequest
	}
	var afterID any
	if after != "" {
		u, err := uuid.Parse(after)
		if err != nil {
			return nil, "", ErrInvalidRequest
		}
		afterID = u
	}
	rows, err := q.Query(ctx, `SELECT `+holdCols+` FROM holds WHERE tenant_id = $1 AND ($2::text IS NULL OR status = $2)
		AND ($3::uuid IS NULL OR id < $3) ORDER BY id DESC LIMIT $4`, tid, nullStr(status), afterID, limit+1)
	if err != nil {
		return nil, "", err
	}
	out, err := pgx.CollectRows(rows, scanHold)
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

// ---------------------------------------------------------------- files

// File is a stored receipt.
type File struct {
	ID          string
	FileName    string
	ContentType string
	Size        int64
	SHA256      string
	CreatedAt   time.Time
}

// StoreReceipt saves an (already validated) receipt file.
func (w *Wallet) StoreReceipt(ctx context.Context, name, contentType string, content []byte, sha string, adminID string) (File, error) {
	now := w.now()
	f := File{ID: ids.NewString(), FileName: name, ContentType: contentType, Size: int64(len(content)), SHA256: sha, CreatedAt: now}
	err := db.WithTx(ctx, w.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO billing_files (id, file_name, content_type, size, sha256, content, uploaded_by, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, f.ID, name, contentType, f.Size, sha, content, adminID, now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "topup.receipt_upload", EntityType: "file", EntityID: f.ID, After: f})
	})
	return f, err
}

// TopupReceipt returns a top-up's receipt (ErrFileNotFound when it has
// none).
func (w *Wallet) TopupReceipt(ctx context.Context, q db.Querier, topupID string) (File, []byte, error) {
	tp, err := w.GetTopup(ctx, q, topupID)
	if err != nil {
		return File{}, nil, err
	}
	if tp.ReceiptFileID == "" {
		return File{}, nil, ErrFileNotFound
	}
	var f File
	var id uuid.UUID
	var content []byte
	err = q.QueryRow(ctx, `SELECT id, file_name, content_type, size, sha256, created_at, content FROM billing_files WHERE id = $1`,
		tp.ReceiptFileID).Scan(&id, &f.FileName, &f.ContentType, &f.Size, &f.SHA256, &f.CreatedAt, &content)
	if db.IsNotFound(err) {
		return File{}, nil, ErrFileNotFound
	}
	f.ID = id.String()
	return f, content, err
}

// DeleteStaleReceipts deletes receipts not attached within maxAge.
func (w *Wallet) DeleteStaleReceipts(ctx context.Context, maxAge time.Duration) (int64, error) {
	tag, err := w.pool.Exec(ctx, `DELETE FROM billing_files WHERE attached_at IS NULL AND created_at < $1`, w.now().Add(-maxAge))
	return tag.RowsAffected(), err
}

// ---------------------------------------------------------------- idempotency

// IdemKey identifies an idempotent admin request.
type IdemKey struct {
	AdminID     string
	Operation   string
	Key         string
	RequestHash string
}

// idempotencyTTL is how long a key replays its response.
const idempotencyTTL = 24 * time.Hour

// claim records k in tx or returns the stored response of an earlier
// request with the same key (ErrIdempotencyReused when its body
// differed). A concurrent request with the same key waits for this
// transaction (unique index) and then sees its response.
func (w *Wallet) claim(ctx context.Context, tx pgx.Tx, k IdemKey) (json.RawMessage, error) {
	now := w.now()
	if _, err := tx.Exec(ctx, `DELETE FROM admin_idempotency_keys WHERE admin_id = $1 AND operation = $2 AND key = $3 AND created_at < $4`,
		k.AdminID, k.Operation, k.Key, now.Add(-idempotencyTTL)); err != nil {
		return nil, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO admin_idempotency_keys (admin_id, operation, key, request_hash, created_at)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, k.AdminID, k.Operation, k.Key, k.RequestHash, now)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 1 {
		return nil, nil
	}
	var hash string
	var resp []byte
	if err := tx.QueryRow(ctx, `SELECT request_hash, response FROM admin_idempotency_keys WHERE admin_id = $1 AND operation = $2 AND key = $3`,
		k.AdminID, k.Operation, k.Key).Scan(&hash, &resp); err != nil {
		return nil, err
	}
	if hash != k.RequestHash || resp == nil {
		return nil, ErrIdempotencyReused
	}
	return resp, nil
}

func (w *Wallet) storeResponse(ctx context.Context, tx pgx.Tx, k IdemKey, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE admin_idempotency_keys SET response = $4 WHERE admin_id = $1 AND operation = $2 AND key = $3`,
		k.AdminID, k.Operation, k.Key, raw)
	return err
}

// ---------------------------------------------------------------- top-ups

// TopupMethod of a manual top-up.
type TopupMethod string

const (
	MethodBankTransfer TopupMethod = "bank_transfer"
	MethodPOS          TopupMethod = "pos"
	MethodCash         TopupMethod = "cash"
	MethodOther        TopupMethod = "other"
)

// Topup is a manual top-up (core.yaml Topup).
type Topup struct {
	ID                  string         `json:"id"`
	TenantID            string         `json:"tenantId"`
	Amount              money.Rial     `json:"amount"`
	Method              TopupMethod    `json:"method"`
	Reference           string         `json:"reference,omitempty"`
	ReceiptFileID       string         `json:"receiptFileId,omitempty"`
	Note                string         `json:"note,omitempty"`
	Status              ApprovalStatus `json:"status"`
	CreatedBy           string         `json:"createdBy"`
	DecidedBy           string         `json:"decidedBy,omitempty"`
	DecidedAt           time.Time      `json:"decidedAt"`
	DecisionNote        string         `json:"decisionNote,omitempty"`
	LedgerTransactionID string         `json:"ledgerTransactionId,omitempty"`
	CreatedAt           time.Time      `json:"createdAt"`
}

const topupCols = `id, tenant_id, amount, method, coalesce(reference, ''), coalesce(receipt_file_id::text, ''), coalesce(note, ''),
	status, created_by::text, coalesce(decided_by::text, ''), decided_at, coalesce(decision_note, ''),
	coalesce(ledger_transaction_id::text, ''), created_at`

func scanTopup(row pgx.Row) (Topup, error) {
	var t Topup
	var id, tid uuid.UUID
	var amount int64
	var method, status string
	var decidedAt *time.Time
	if err := row.Scan(&id, &tid, &amount, &method, &t.Reference, &t.ReceiptFileID, &t.Note, &status, &t.CreatedBy,
		&t.DecidedBy, &decidedAt, &t.DecisionNote, &t.LedgerTransactionID, &t.CreatedAt); err != nil {
		if db.IsNotFound(err) {
			return Topup{}, ErrTopupNotFound
		}
		return Topup{}, err
	}
	t.ID, t.TenantID, t.Amount, t.Method, t.Status = id.String(), tid.String(), money.Rial(amount), TopupMethod(method), ApprovalStatus(status)
	if decidedAt != nil {
		t.DecidedAt = decidedAt.UTC()
	}
	t.CreatedAt = t.CreatedAt.UTC()
	return t, nil
}

// GetTopup returns a top-up.
func (w *Wallet) GetTopup(ctx context.Context, q db.Querier, id string) (Topup, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return Topup{}, ErrTopupNotFound
	}
	return scanTopup(q.QueryRow(ctx, `SELECT `+topupCols+` FROM topups WHERE id = $1`, uid))
}

// ListTopups returns top-ups newest first; empty filters are ignored.
func (w *Wallet) ListTopups(ctx context.Context, q db.Querier, tenantID, status string, limit int, after string) ([]Topup, string, error) {
	var afterID any
	if after != "" {
		u, err := uuid.Parse(after)
		if err != nil {
			return nil, "", ErrInvalidRequest
		}
		afterID = u
	}
	rows, err := q.Query(ctx, `SELECT `+topupCols+` FROM topups
		WHERE ($1::uuid IS NULL OR tenant_id = $1) AND ($2::text IS NULL OR status = $2) AND ($3::uuid IS NULL OR id < $3)
		ORDER BY id DESC LIMIT $4`, nullUUID(tenantID), nullStr(status), afterID, limit+1)
	if err != nil {
		return nil, "", err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Topup, error) { return scanTopup(r) })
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

// TopupInput is a new top-up (the caller checked the tenant exists).
type TopupInput struct {
	TenantID      string
	Amount        money.Rial
	Method        TopupMethod
	Reference     string
	ReceiptFileID string
	Note          string
	CreatedBy     string
}

// CreateTopup registers a pending top-up idempotently. replay is the
// stored response of an earlier request with the same key.
func (w *Wallet) CreateTopup(ctx context.Context, in TopupInput, k IdemKey) (Topup, json.RawMessage, error) {
	in.Reference = strings.TrimSpace(in.Reference)
	if in.Amount <= 0 {
		return Topup{}, nil, ErrInvalidRequest
	}
	if (in.Method == MethodBankTransfer || in.Method == MethodPOS) && in.Reference == "" {
		return Topup{}, nil, ErrReferenceRequired
	}
	now := w.now()
	var out Topup
	var replay json.RawMessage
	err := db.WithTx(ctx, w.pool, func(tx pgx.Tx) error {
		var err error
		if replay, err = w.claim(ctx, tx, k); err != nil || replay != nil {
			return err
		}
		var receipt any
		if in.ReceiptFileID != "" {
			fid, err := uuid.Parse(in.ReceiptFileID)
			if err != nil {
				return ErrFileNotFound
			}
			var attached *time.Time
			if err := tx.QueryRow(ctx, `SELECT attached_at FROM billing_files WHERE id = $1 FOR UPDATE`, fid).Scan(&attached); err != nil {
				if db.IsNotFound(err) {
					return ErrFileNotFound
				}
				return err
			}
			if attached != nil {
				return ErrReceiptInUse
			}
			if _, err := tx.Exec(ctx, `UPDATE billing_files SET attached_at = $2 WHERE id = $1`, fid, now); err != nil {
				return err
			}
			receipt = fid
		}
		id := ids.New()
		_, err = tx.Exec(ctx, `INSERT INTO topups (id, tenant_id, amount, method, reference, receipt_file_id, note, status, created_by, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending', $8, $9)`,
			id, in.TenantID, int64(in.Amount), string(in.Method), nullStr(in.Reference), receipt, nullStr(in.Note), in.CreatedBy, now)
		if db.IsUniqueViolation(err, "topups_reference_key") {
			return ErrDuplicateReference
		}
		if err != nil {
			return err
		}
		if out, err = w.GetTopup(ctx, tx, id.String()); err != nil {
			return err
		}
		if err := w.storeResponse(ctx, tx, k, out); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "topup.create", EntityType: "topup", EntityID: out.ID, After: out})
	})
	return out, replay, err
}

// FourEyes refuses a decision by deciderID on a request made by
// requesterID (409 four_eyes_violation in the Admin API).
type FourEyes func(ctx context.Context, q db.Querier, requesterID, deciderID string) error

// DecideTopup approves (crediting the wallet, ledger ref topup:<id>) or
// rejects a pending top-up. check runs after the top-up is locked.
func (w *Wallet) DecideTopup(ctx context.Context, id string, approve bool, note, deciderID string, check FourEyes) (Topup, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return Topup{}, ErrTopupNotFound
	}
	note = strings.TrimSpace(note)
	now := w.now()
	var out Topup
	err = db.WithTx(ctx, w.pool, func(tx pgx.Tx) error {
		t, err := scanTopup(tx.QueryRow(ctx, `SELECT `+topupCols+` FROM topups WHERE id = $1 FOR UPDATE`, uid))
		if err != nil {
			return err
		}
		if err := check(ctx, tx, t.CreatedBy, deciderID); err != nil {
			return err
		}
		if t.Status != ApprovalPending {
			return ErrAlreadyDecided
		}
		if !approve && len([]rune(note)) < 3 {
			return ErrNoteRequired
		}
		status := ApprovalRejected
		var txID any
		if approve {
			status = ApprovalApproved
			id, err := w.ledger.Credit(ctx, tx, t.TenantID, KindTopup, t.Amount, "topup:"+t.ID, "top-up "+string(t.Method))
			if err != nil {
				return err
			}
			txID = id
		}
		if _, err := tx.Exec(ctx, `UPDATE topups SET status = $2, decided_by = $3, decided_at = $4, decision_note = $5,
			ledger_transaction_id = $6 WHERE id = $1`, uid, string(status), deciderID, now, nullStr(note), txID); err != nil {
			return err
		}
		if out, err = w.GetTopup(ctx, tx, id); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, now, audit.Entry{Action: "topup." + map[bool]string{true: "approve", false: "reject"}[approve],
			EntityType: "topup", EntityID: id, Before: t, After: out, TenantID: t.TenantID}); err != nil {
			return err
		}
		if w.OnTopupDecided != nil {
			return w.OnTopupDecided(ctx, tx, out)
		}
		return nil
	})
	return out, err
}

// ---------------------------------------------------------------- adjustments

// Adjustment is a manual credit/debit request (core.yaml Adjustment).
type Adjustment struct {
	ID                  string         `json:"id"`
	TenantID            string         `json:"tenantId"`
	Amount              money.Rial     `json:"amount"`
	Reason              string         `json:"reason"`
	Status              ApprovalStatus `json:"status"`
	CreatedBy           string         `json:"createdBy"`
	DecidedBy           string         `json:"decidedBy,omitempty"`
	DecidedAt           time.Time      `json:"decidedAt"`
	DecisionNote        string         `json:"decisionNote,omitempty"`
	LedgerTransactionID string         `json:"ledgerTransactionId,omitempty"`
	CreatedAt           time.Time      `json:"createdAt"`
}

const adjCols = `id, tenant_id, amount, reason, status, created_by::text, coalesce(decided_by::text, ''), decided_at,
	coalesce(decision_note, ''), coalesce(ledger_transaction_id::text, ''), created_at`

func scanAdj(row pgx.Row) (Adjustment, error) {
	var a Adjustment
	var id, tid uuid.UUID
	var amount int64
	var status string
	var decidedAt *time.Time
	if err := row.Scan(&id, &tid, &amount, &a.Reason, &status, &a.CreatedBy, &a.DecidedBy, &decidedAt, &a.DecisionNote,
		&a.LedgerTransactionID, &a.CreatedAt); err != nil {
		if db.IsNotFound(err) {
			return Adjustment{}, ErrAdjustmentNotFound
		}
		return Adjustment{}, err
	}
	a.ID, a.TenantID, a.Amount, a.Status = id.String(), tid.String(), money.Rial(amount), ApprovalStatus(status)
	if decidedAt != nil {
		a.DecidedAt = decidedAt.UTC()
	}
	a.CreatedAt = a.CreatedAt.UTC()
	return a, nil
}

// GetAdjustment returns an adjustment.
func (w *Wallet) GetAdjustment(ctx context.Context, q db.Querier, id string) (Adjustment, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return Adjustment{}, ErrAdjustmentNotFound
	}
	return scanAdj(q.QueryRow(ctx, `SELECT `+adjCols+` FROM adjustments WHERE id = $1`, uid))
}

// ListAdjustments returns adjustments newest first.
func (w *Wallet) ListAdjustments(ctx context.Context, q db.Querier, tenantID, status string, limit int, after string) ([]Adjustment, string, error) {
	var afterID any
	if after != "" {
		u, err := uuid.Parse(after)
		if err != nil {
			return nil, "", ErrInvalidRequest
		}
		afterID = u
	}
	rows, err := q.Query(ctx, `SELECT `+adjCols+` FROM adjustments
		WHERE ($1::uuid IS NULL OR tenant_id = $1) AND ($2::text IS NULL OR status = $2) AND ($3::uuid IS NULL OR id < $3)
		ORDER BY id DESC LIMIT $4`, nullUUID(tenantID), nullStr(status), afterID, limit+1)
	if err != nil {
		return nil, "", err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Adjustment, error) { return scanAdj(r) })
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

// CreateAdjustment registers a pending adjustment idempotently.
func (w *Wallet) CreateAdjustment(ctx context.Context, tenantID string, amount money.Rial, reason, adminID string, k IdemKey) (Adjustment, json.RawMessage, error) {
	if amount == 0 {
		return Adjustment{}, nil, ErrInvalidRequest
	}
	now := w.now()
	var out Adjustment
	var replay json.RawMessage
	err := db.WithTx(ctx, w.pool, func(tx pgx.Tx) error {
		var err error
		if replay, err = w.claim(ctx, tx, k); err != nil || replay != nil {
			return err
		}
		id := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO adjustments (id, tenant_id, amount, reason, status, created_by, created_at)
			VALUES ($1, $2, $3, $4, 'pending', $5, $6)`, id, tenantID, int64(amount), strings.TrimSpace(reason), adminID, now); err != nil {
			return err
		}
		if out, err = w.GetAdjustment(ctx, tx, id.String()); err != nil {
			return err
		}
		if err := w.storeResponse(ctx, tx, k, out); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "adjustment.create", EntityType: "adjustment", EntityID: out.ID, After: out})
	})
	return out, replay, err
}

// DecideAdjustment approves (posting ref adjustment:<id>; a debit larger
// than Available → ErrInsufficientFunds, the request stays pending) or
// rejects a pending adjustment.
func (w *Wallet) DecideAdjustment(ctx context.Context, id string, approve bool, note, deciderID string, check FourEyes) (Adjustment, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return Adjustment{}, ErrAdjustmentNotFound
	}
	note = strings.TrimSpace(note)
	now := w.now()
	var out Adjustment
	err = db.WithTx(ctx, w.pool, func(tx pgx.Tx) error {
		a, err := scanAdj(tx.QueryRow(ctx, `SELECT `+adjCols+` FROM adjustments WHERE id = $1 FOR UPDATE`, uid))
		if err != nil {
			return err
		}
		if err := check(ctx, tx, a.CreatedBy, deciderID); err != nil {
			return err
		}
		if a.Status != ApprovalPending {
			return ErrAlreadyDecided
		}
		if !approve && len([]rune(note)) < 3 {
			return ErrNoteRequired
		}
		status := ApprovalRejected
		var txID any
		if approve {
			status = ApprovalApproved
			ref := "adjustment:" + a.ID
			var id string
			if a.Amount > 0 {
				id, err = w.ledger.Credit(ctx, tx, a.TenantID, KindAdjustment, a.Amount, ref, a.Reason)
			} else {
				id, err = w.ledger.Debit(ctx, tx, a.TenantID, -a.Amount, ref, a.Reason)
			}
			if err != nil {
				return err
			}
			txID = id
		}
		if _, err := tx.Exec(ctx, `UPDATE adjustments SET status = $2, decided_by = $3, decided_at = $4, decision_note = $5,
			ledger_transaction_id = $6 WHERE id = $1`, uid, string(status), deciderID, now, nullStr(note), txID); err != nil {
			return err
		}
		if out, err = w.GetAdjustment(ctx, tx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "adjustment." + map[bool]string{true: "approve", false: "reject"}[approve],
			EntityType: "adjustment", EntityID: id, Before: a, After: out})
	})
	return out, err
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC()
}
