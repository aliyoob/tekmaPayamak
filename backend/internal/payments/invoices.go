package payments

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/money"
)

// Invoice is the invoice of a paid top-up (plan §8.4).
type Invoice struct {
	ID          string
	Number      string // <Jalali year>-<6 digits>, gapless per year
	Kind        string // prepayment
	Amount      money.Rial
	Description string
	PaymentID   string
	RefNumber   string
	Seller      Party
	Buyer       Party
	IssuedAt    time.Time
}

const invoiceDescription = "پیش‌پرداخت شارژ کیف پول (پرداخت آنلاین)؛ مالیات بر ارزش افزوده و عوارض هنگام مصرف هر پیامک محاسبه می‌شود."

func invoiceAAD(id string) string { return "invoices:" + id + ":buyer_national_id" }

// issueInvoice creates the invoice of paid payment p in tx: the next
// gapless number of the Jalali year (the counter row stays locked until tx
// ends) and the buyer snapshot from the account's KYC.
func (s *Service) issueInvoice(ctx context.Context, tx pgx.Tx, p Payment, now time.Time) (string, error) {
	if s.buyer == nil {
		return "", errNoInvoiceBuyer
	}
	buyer, err := s.buyer(ctx, tx, p.TenantID)
	if err != nil {
		return "", err
	}
	year := jalali.FromTime(now).Year
	var n int64
	if err := tx.QueryRow(ctx, `INSERT INTO invoice_counters (year, last) VALUES ($1, 1)
		ON CONFLICT (year) DO UPDATE SET last = invoice_counters.last + 1 RETURNING last`, year).Scan(&n); err != nil {
		return "", err
	}
	id := ids.NewString()
	var nidEnc string
	if buyer.NationalID != "" {
		if nidEnc, err = s.box.EncryptString(buyer.NationalID, invoiceAAD(id)); err != nil {
			return "", err
		}
	}
	seller, err := json.Marshal(s.opts.Seller)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO invoices (id, number, tenant_id, payment_id, kind, amount, description, ref_number, seller,
			buyer_name, buyer_national_id_enc, buyer_economic_code, buyer_address, buyer_postal_code, issued_at)
		VALUES ($1, $2, $3, $4, 'prepayment', $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
		id, fmt.Sprintf("%d-%06d", year, n), p.TenantID, p.ID, int64(p.Amount), invoiceDescription, nullStr(p.RefNumber), seller,
		buyer.Name, nullStr(nidEnc), nullStr(buyer.EconomicCode), nullStr(buyer.Address), nullStr(buyer.PostalCode), now)
	return id, err
}

const invoiceCols = `id, number, kind, amount, description, coalesce(payment_id::text, ''), coalesce(ref_number, ''), seller,
	buyer_name, coalesce(buyer_national_id_enc, ''), coalesce(buyer_economic_code, ''), coalesce(buyer_address, ''),
	coalesce(buyer_postal_code, ''), issued_at`

func (s *Service) scanInvoice(row pgx.Row) (Invoice, error) {
	var inv Invoice
	var id uuid.UUID
	var amount int64
	var seller []byte
	var nidEnc string
	if err := row.Scan(&id, &inv.Number, &inv.Kind, &amount, &inv.Description, &inv.PaymentID, &inv.RefNumber, &seller,
		&inv.Buyer.Name, &nidEnc, &inv.Buyer.EconomicCode, &inv.Buyer.Address, &inv.Buyer.PostalCode, &inv.IssuedAt); err != nil {
		if db.IsNotFound(err) {
			return Invoice{}, ErrNotFound
		}
		return Invoice{}, err
	}
	inv.ID, inv.Amount, inv.IssuedAt = id.String(), money.Rial(amount), inv.IssuedAt.UTC()
	if err := json.Unmarshal(seller, &inv.Seller); err != nil {
		return Invoice{}, err
	}
	if nidEnc != "" {
		nid, err := s.box.DecryptString(nidEnc, invoiceAAD(inv.ID))
		if err != nil {
			return Invoice{}, err
		}
		inv.Buyer.NationalID = nid
	}
	return inv, nil
}

// GetInvoice returns one invoice of the tenant.
func (s *Service) GetInvoice(ctx context.Context, tenantID, id string) (Invoice, error) {
	iid, err := uuid.Parse(id)
	if err != nil {
		return Invoice{}, ErrNotFound
	}
	tid, err := uuid.Parse(tenantID)
	if err != nil {
		return Invoice{}, ErrNotFound
	}
	return s.scanInvoice(s.db.QueryRow(ctx, `SELECT `+invoiceCols+` FROM invoices WHERE id = $1 AND tenant_id = $2`, iid, tid))
}

// ListInvoices returns the tenant's invoices newest first.
func (s *Service) ListInvoices(ctx context.Context, tenantID string, limit int, after string) ([]Invoice, string, error) {
	tid, err := uuid.Parse(tenantID)
	if err != nil {
		return nil, "", ErrNotFound
	}
	var afterID any
	if after != "" {
		u, err := uuid.Parse(after)
		if err != nil {
			return nil, "", ErrInvalidCursor
		}
		afterID = u
	}
	rows, err := s.db.Query(ctx, `SELECT `+invoiceCols+` FROM invoices WHERE tenant_id = $1 AND ($2::uuid IS NULL OR id < $2)
		ORDER BY id DESC LIMIT $3`, tid, afterID, limit+1)
	if err != nil {
		return nil, "", err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Invoice, error) { return s.scanInvoice(r) })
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
