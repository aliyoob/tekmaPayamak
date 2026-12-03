package billing

// Helpers of the customer portal's wallet flows (internal/payments,
// internal/portalapi): online top-ups credited from a verified gateway
// payment, receipts and bank-transfer top-ups submitted by customers (in
// the caller's transaction), and a tenant's effective price list.

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
)

// KindTopupOnline is the ledger transaction kind of an online (payment
// gateway) top-up; its ref is "payment:<payment id>", unique per tenant
// (migration *_payments_init.sql).
const KindTopupOnline = "topup_online"

// CreditOnline credits a verified gateway payment of amount > 0 to the
// tenant's Available (kind topup_online, counter-account cash) in tx. A
// replay of ref returns the original transaction id and posts nothing; the
// same ref with another amount is ErrRefConflict.
func (l *PGLedger) CreditOnline(ctx context.Context, tx pgx.Tx, tenantID string, amount money.Rial, ref, memo string) (string, error) {
	tid, err := uuid.Parse(tenantID)
	if err != nil || amount <= 0 || !validRef(ref) {
		return "", ErrInvalidRequest
	}
	now := l.now()
	if _, err := lockWallet(ctx, tx, tid, now); err != nil {
		return "", err
	}
	var existing uuid.UUID
	var credited int64
	err = tx.QueryRow(ctx, `SELECT t.id, coalesce((SELECT e.amount FROM ledger_entries e WHERE e.transaction_id = t.id
			AND e.account = 'wallet_available'), 0)
		FROM ledger_transactions t WHERE t.tenant_id = $1 AND t.kind = $2 AND t.ref = $3`, tid, KindTopupOnline, ref).Scan(&existing, &credited)
	if err == nil {
		if money.Rial(credited) != amount {
			return "", ErrRefConflict
		}
		return existing.String(), nil
	}
	if !db.IsNotFound(err) {
		return "", err
	}
	txID, err := post(ctx, tx, tid, KindTopupOnline, ref, nil, memo, now, entry{AccWalletAvailable, amount}, entry{AccCash, -amount})
	if err != nil {
		return "", err
	}
	return txID.String(), nil
}

// StoreReceiptTx saves an (already validated) receipt file in tx, uploaded
// by a customer user, and audits it.
func (w *Wallet) StoreReceiptTx(ctx context.Context, tx pgx.Tx, name, contentType string, content []byte, sha, uploaderID string) (File, error) {
	now := w.now()
	f := File{ID: ids.NewString(), FileName: name, ContentType: contentType, Size: int64(len(content)), SHA256: sha, CreatedAt: now}
	if _, err := tx.Exec(ctx, `INSERT INTO billing_files (id, file_name, content_type, size, sha256, content, uploaded_by, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, f.ID, name, contentType, f.Size, sha, content, uploaderID, now); err != nil {
		return File{}, err
	}
	return f, audit.Record(ctx, tx, now, audit.Entry{Action: "topup.receipt_upload", EntityType: "file", EntityID: f.ID, After: f})
}

// CreateTopupTx registers a pending top-up in tx (no idempotency: the
// caller keeps its own key) and attaches its receipt. The top-up then
// follows the admin flow: DecideTopup by an admin, which cannot be the
// customer who requested it.
func (w *Wallet) CreateTopupTx(ctx context.Context, tx pgx.Tx, in TopupInput) (Topup, error) {
	in.Reference = strings.TrimSpace(in.Reference)
	if in.Amount <= 0 {
		return Topup{}, ErrInvalidRequest
	}
	if (in.Method == MethodBankTransfer || in.Method == MethodPOS) && in.Reference == "" {
		return Topup{}, ErrReferenceRequired
	}
	now := w.now()
	var receipt any
	if in.ReceiptFileID != "" {
		fid, err := uuid.Parse(in.ReceiptFileID)
		if err != nil {
			return Topup{}, ErrFileNotFound
		}
		var attached *time.Time
		if err := tx.QueryRow(ctx, `SELECT attached_at FROM billing_files WHERE id = $1 FOR UPDATE`, fid).Scan(&attached); err != nil {
			if db.IsNotFound(err) {
				return Topup{}, ErrFileNotFound
			}
			return Topup{}, err
		}
		if attached != nil {
			return Topup{}, ErrReceiptInUse
		}
		if _, err := tx.Exec(ctx, `UPDATE billing_files SET attached_at = $2 WHERE id = $1`, fid, now); err != nil {
			return Topup{}, err
		}
		receipt = fid
	}
	id := ids.New()
	// A savepoint keeps the caller's transaction usable after a duplicate
	// reference.
	sp, err := tx.Begin(ctx)
	if err != nil {
		return Topup{}, err
	}
	_, err = sp.Exec(ctx, `INSERT INTO topups (id, tenant_id, amount, method, reference, receipt_file_id, note, status, created_by, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending', $8, $9)`,
		id, in.TenantID, int64(in.Amount), string(in.Method), nullStr(in.Reference), receipt, nullStr(in.Note), in.CreatedBy, now)
	if err != nil {
		_ = sp.Rollback(ctx)
		if db.IsUniqueViolation(err, "topups_reference_key") {
			return Topup{}, ErrDuplicateReference
		}
		return Topup{}, err
	}
	if err := sp.Commit(ctx); err != nil {
		return Topup{}, err
	}
	out, err := w.GetTopup(ctx, tx, id.String())
	if err != nil {
		return Topup{}, err
	}
	return out, audit.Record(ctx, tx, now, audit.Entry{Action: "topup.create", EntityType: "topup", EntityID: out.ID, After: out,
		TenantID: in.TenantID})
}

// TenantPriceRow is one price of a tenant with its taxes per unit.
type TenantPriceRow struct {
	Item
	VAT   money.Rial // VAT of one unit (half away from zero)
	Levy  money.Rial // per-part levy (SMS channels), 0 for voice
	Total money.Rial // Unit + VAT + Levy
}

// TenantPriceList is the price list in effect for a tenant now.
type TenantPriceList struct {
	ID             string
	Name           string
	VATBasisPoints int
	LevyPerPart    money.Rial
	Items          []TenantPriceRow
}

// TenantPrices returns the tenant's effective price list (its override,
// else the default list) at at (zero = now), with VAT and the levy per
// unit. ErrNoPrice when no list or version is in effect.
func (p *Pricing) TenantPrices(ctx context.Context, q db.Querier, tenantID string, at time.Time) (TenantPriceList, error) {
	if at.IsZero() {
		at = p.now()
	}
	t, err := p.tenants.Get(ctx, q, tenantID)
	if err != nil {
		return TenantPriceList{}, err
	}
	listID := t.PriceListID
	if listID == "" {
		var id uuid.UUID
		err := q.QueryRow(ctx, `SELECT id FROM price_lists WHERE is_default`).Scan(&id)
		if db.IsNotFound(err) {
			return TenantPriceList{}, ErrNoPrice
		}
		if err != nil {
			return TenantPriceList{}, err
		}
		listID = id.String()
	}
	pl, err := p.GetPriceList(ctx, q, listID, at)
	if errors.Is(err, ErrPriceListNotFound) {
		return TenantPriceList{}, ErrNoPrice
	}
	if err != nil {
		return TenantPriceList{}, err
	}
	if pl.Effective == nil {
		return TenantPriceList{}, ErrNoPrice
	}
	bp, levy, err := p.taxAt(ctx, q, at)
	if err != nil {
		return TenantPriceList{}, err
	}
	out := TenantPriceList{ID: pl.ID, Name: pl.Name, VATBasisPoints: bp, LevyPerPart: levy, Items: make([]TenantPriceRow, 0, len(pl.Effective.Items))}
	for _, it := range pl.Effective.Items {
		vat, err := it.Unit.ApplyBasisPoints(int64(bp))
		if err != nil {
			return TenantPriceList{}, err
		}
		var l money.Rial
		if isSMSChannel(it.Channel) {
			l = levy
		}
		out.Items = append(out.Items, TenantPriceRow{Item: it, VAT: vat, Levy: l, Total: it.Unit + vat + l})
	}
	return out, nil
}
