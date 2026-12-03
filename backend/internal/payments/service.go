package payments

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/logx"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/tenant"
)

// Errors (problem codes in the comments).
var (
	ErrNotFound           = errors.New("payments: not found")                    // 404 not_found
	ErrGatewayUnavailable = errors.New("payments: online payment unavailable")   // 409 gateway_unavailable
	ErrKYCRequired        = errors.New("payments: kyc level 1 required")         // 409 kyc_required
	ErrAmountOutOfRange   = errors.New("payments: amount out of range")          // 422 amount_out_of_range
	ErrDailyLimit         = errors.New("payments: daily top-up limit")           // 422 daily_topup_limit
	ErrIdempotencyReused  = errors.New("payments: idempotency key reused")       // 422 idempotency_key_reused
	ErrInvalidInput       = errors.New("payments: invalid input")                // 422 validation_failed
	ErrReceiptNotFound    = errors.New("payments: receipt not found")            // 422 validation_failed (receiptFileId)
	ErrUnsupportedFile    = errors.New("payments: unsupported file")             // 422 unsupported_file
	ErrFileTooLarge       = errors.New("payments: file too large")               // 413 payload_too_large
	ErrInvalidCursor      = errors.New("payments: invalid cursor")               // 400 invalid_request
	ErrTooMany            = errors.New("payments: too many requests")            // 429 rate_limited (see LimitError)
	errNoInvoiceBuyer     = errors.New("payments: no buyer resolver configured") // wiring bug
)

// GatewayError is a gateway failure seen by the customer (502 gateway_error).
type GatewayError struct{ Err *Error }

func (e *GatewayError) Error() string { return "payments: " + e.Err.Error() }
func (e *GatewayError) Unwrap() error { return e.Err }

// LimitError is a used-up allowance (429 rate_limited with Retry-After).
type LimitError struct{ RetryAfter time.Duration }

func (e *LimitError) Error() string {
	return "payments: rate limited, retry after " + e.RetryAfter.String()
}
func (e *LimitError) Unwrap() error { return ErrTooMany }

// Payment statuses (payments.status, PaymentStatus).
const (
	PaymentPending  = "pending"
	PaymentPaid     = "paid"
	PaymentFailed   = "failed"
	PaymentCanceled = "canceled"
	PaymentExpired  = "expired"
)

// Party is a seller or buyer of an invoice.
type Party struct {
	Name         string `json:"name"`
	NationalID   string `json:"nationalId,omitempty"`
	EconomicCode string `json:"economicCode,omitempty"`
	Address      string `json:"address,omitempty"`
	PostalCode   string `json:"postalCode,omitempty"`
}

// BuyerFunc resolves the invoice buyer of an account (kyc.Service.Buyer).
type BuyerFunc func(ctx context.Context, q db.Querier, tenantID string) (Party, error)

// Options tune the flow; zero fields take the defaults.
type Options struct {
	// MinAmount / MaxAmount bound one online top-up (default 100,000 and
	// 500,000,000 rial: 10 thousand to 50 million toman).
	MinAmount money.Rial
	MaxAmount money.Rial
	// NewAccountDailyCap bounds the online top-ups per Tehran day of an
	// account younger than NewAccountAge (default 5,000,000 rial for 30
	// days, plan §10).
	NewAccountDailyCap money.Rial
	NewAccountAge      time.Duration
	// LowBalance is the threshold of Wallet.lowBalance (default 500,000).
	LowBalance money.Rial
	// CreatesPerHour bounds createPayment per account (default 10).
	CreatesPerHour int
	// ReconcileAfter is when the reconciliation job first verifies an open
	// payment (default 1m); PendingTTL is when it expires one the gateway
	// never settled (default 30m, the PSPs' window).
	ReconcileAfter time.Duration
	PendingTTL     time.Duration
	// Seller is the invoice seller. Placeholder until the company's legal
	// data lives in settings.
	Seller Party
}

func (o Options) withDefaults() Options {
	if o.MinAmount <= 0 {
		o.MinAmount = 100_000
	}
	if o.MaxAmount <= 0 {
		o.MaxAmount = 500_000_000
	}
	if o.NewAccountDailyCap <= 0 {
		o.NewAccountDailyCap = 5_000_000
	}
	if o.NewAccountAge <= 0 {
		o.NewAccountAge = 30 * 24 * time.Hour
	}
	if o.LowBalance <= 0 {
		o.LowBalance = 500_000
	}
	if o.CreatesPerHour <= 0 {
		o.CreatesPerHour = 10
	}
	if o.ReconcileAfter <= 0 {
		o.ReconcileAfter = time.Minute
	}
	if o.PendingTTL <= 0 {
		o.PendingTTL = 30 * time.Minute
	}
	if o.Seller.Name == "" {
		o.Seller = Party{Name: "تکما پیامک"}
	}
	return o
}

// Deps are the Service's dependencies.
type Deps struct {
	DB     *pgxpool.Pool
	Box    *secretbox.Box
	Clock  clock.Clock
	Log    *slog.Logger
	Ledger *billing.PGLedger
	Wallet *billing.Wallet
	// Gateway is nil when online top-up is disabled (PAYMENT_GATEWAY="").
	Gateway  Gateway
	Notifier notify.Notifier
	Buyer    BuyerFunc
	// PortalOrigin builds the gateway return URL
	// (<origin>/wallet/payments/{id}/return).
	PortalOrigin string
	Options      Options
}

// Service runs online payments, invoices and customer top-ups.
type Service struct {
	db       *pgxpool.Pool
	box      *secretbox.Box
	clock    clock.Clock
	log      *slog.Logger
	ledger   *billing.PGLedger
	wallet   *billing.Wallet
	gw       Gateway
	notifier notify.Notifier
	buyer    BuyerFunc
	origin   string
	opts     Options
}

// New returns the service.
func New(d Deps) *Service {
	s := &Service{db: d.DB, box: d.Box, clock: d.Clock, log: d.Log, ledger: d.Ledger, wallet: d.Wallet, gw: d.Gateway,
		notifier: d.Notifier, buyer: d.Buyer, origin: strings.TrimRight(d.PortalOrigin, "/"), opts: d.Options.withDefaults()}
	if s.clock == nil {
		s.clock = clock.System{}
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	if s.notifier == nil {
		s.notifier = notify.Nop{}
	}
	if s.ledger == nil {
		s.ledger = billing.NewLedger(s.clock)
	}
	if s.wallet == nil {
		s.wallet = billing.NewWallet(d.DB, s.clock, s.ledger)
	}
	return s
}

func (s *Service) now() time.Time { return s.clock.Now().UTC() }

// Options returns the effective options (top-up bounds for the panel).
func (s *Service) Options() Options { return s.opts }

// Gateway returns the configured gateway (nil when disabled).
func (s *Service) Gateway() Gateway { return s.gw }

// ---------------------------------------------------------------- wallet

// WalletInfo is an account's wallet as the portal shows it.
type WalletInfo struct {
	billing.Balance
	TopupMin   money.Rial
	TopupMax   money.Rial
	LowBalance bool
}

// Wallet returns the balance and the top-up bounds.
func (s *Service) Wallet(ctx context.Context, tenantID string) (WalletInfo, error) {
	b, err := s.ledger.Balance(ctx, s.db, tenantID)
	if err != nil {
		return WalletInfo{}, err
	}
	return WalletInfo{Balance: b, TopupMin: s.opts.MinAmount, TopupMax: s.opts.MaxAmount, LowBalance: b.Available < s.opts.LowBalance}, nil
}

// ---------------------------------------------------------------- payments

// Payment is one online payment.
type Payment struct {
	ID          string
	TenantID    string
	Amount      money.Rial
	Gateway     string
	Status      string
	RedirectURL string // while pending
	RefNumber   string
	CardMasked  string
	FailureCode string
	InvoiceID   string
	CreatedAt   time.Time
	PaidAt      time.Time
	token       string
	requestHash string
}

const paymentCols = `id, tenant_id, amount, gateway, status, coalesce(redirect_url, ''), coalesce(ref_number, ''), coalesce(card_masked, ''),
	coalesce(failure_code, ''), coalesce(invoice_id::text, ''), created_at, paid_at, coalesce(token, ''), request_hash`

func scanPayment(row pgx.Row) (Payment, error) {
	var p Payment
	var id, tid uuid.UUID
	var amount int64
	var paid *time.Time
	if err := row.Scan(&id, &tid, &amount, &p.Gateway, &p.Status, &p.RedirectURL, &p.RefNumber, &p.CardMasked, &p.FailureCode,
		&p.InvoiceID, &p.CreatedAt, &paid, &p.token, &p.requestHash); err != nil {
		if db.IsNotFound(err) {
			return Payment{}, ErrNotFound
		}
		return Payment{}, err
	}
	p.ID, p.TenantID, p.Amount, p.CreatedAt = id.String(), tid.String(), money.Rial(amount), p.CreatedAt.UTC()
	if paid != nil {
		p.PaidAt = paid.UTC()
	}
	if p.Status != PaymentPending {
		p.RedirectURL = ""
	}
	return p, nil
}

// loadPayment returns a payment of the tenant ("" = any tenant, for jobs
// and admins).
func loadPayment(ctx context.Context, q db.Querier, tenantID, id string, forUpdate bool) (Payment, error) {
	pid, err := uuid.Parse(id)
	if err != nil {
		return Payment{}, ErrNotFound
	}
	var tid any
	if tenantID != "" {
		u, err := uuid.Parse(tenantID)
		if err != nil {
			return Payment{}, ErrNotFound
		}
		tid = u
	}
	lock := ""
	if forUpdate {
		lock = " FOR UPDATE"
	}
	return scanPayment(q.QueryRow(ctx, `SELECT `+paymentCols+` FROM payments WHERE id = $1 AND ($2::uuid IS NULL OR tenant_id = $2)`+lock, pid, tid))
}

// Get returns one payment of the tenant.
func (s *Service) Get(ctx context.Context, tenantID, id string) (Payment, error) {
	return loadPayment(ctx, s.db, tenantID, id, false)
}

// PaymentFilter narrows List ("" fields = any).
type PaymentFilter struct {
	TenantID string
	Status   string
}

// List returns payments newest first; after is the previous page's last id.
func (s *Service) List(ctx context.Context, f PaymentFilter, limit int, after string) ([]Payment, string, error) {
	var afterID, tid any
	if after != "" {
		u, err := uuid.Parse(after)
		if err != nil {
			return nil, "", ErrInvalidCursor
		}
		afterID = u
	}
	if f.TenantID != "" {
		u, err := uuid.Parse(f.TenantID)
		if err != nil {
			return nil, "", ErrNotFound
		}
		tid = u
	}
	var status any
	if f.Status != "" {
		status = f.Status
	}
	rows, err := s.db.Query(ctx, `SELECT `+paymentCols+` FROM payments
		WHERE ($1::uuid IS NULL OR tenant_id = $1) AND ($2::text IS NULL OR status = $2) AND ($3::uuid IS NULL OR id < $3)
		ORDER BY id DESC LIMIT $4`, tid, status, afterID, limit+1)
	if err != nil {
		return nil, "", err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Payment, error) { return scanPayment(r) })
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

// CreateInput starts an online top-up.
type CreateInput struct {
	TenantID       string
	UserID         string
	Amount         money.Rial
	IdempotencyKey string
	IP             string
}

func requestHash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// Create starts an online top-up: it checks the account (KYC level 1),
// the amount and the new-account daily cap, records the payment and asks
// the gateway for its page. A repeated Idempotency-Key within 24 hours
// returns the original payment (ErrIdempotencyReused with another amount).
func (s *Service) Create(ctx context.Context, in CreateInput) (Payment, error) {
	if s.gw == nil {
		return Payment{}, ErrGatewayUnavailable
	}
	if in.Amount < s.opts.MinAmount || in.Amount > s.opts.MaxAmount {
		return Payment{}, ErrAmountOutOfRange
	}
	key := strings.TrimSpace(in.IdempotencyKey)
	if key == "" {
		return Payment{}, ErrInvalidInput
	}
	hash := requestHash("createPayment", strconv.FormatInt(int64(in.Amount), 10))
	now := s.now()
	id := ids.NewString()
	var mobile string
	var replay *Payment
	err := db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		t, err := tenant.LockKYC(ctx, tx, in.TenantID)
		if errors.Is(err, tenant.ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if old, err := scanPayment(tx.QueryRow(ctx, `SELECT `+paymentCols+` FROM payments WHERE tenant_id = $1 AND idempotency_key = $2
				AND created_at > $3`, t.ID, key, now.Add(-24*time.Hour))); err == nil {
			if old.requestHash != hash {
				return ErrIdempotencyReused
			}
			replay = &old
			return nil
		} else if !errors.Is(err, ErrNotFound) {
			return err
		}
		if t.KYCLevel < 1 || t.KYCStatus != tenant.KYCVerified {
			return ErrKYCRequired
		}
		var n int
		var oldest *time.Time
		if err := tx.QueryRow(ctx, `SELECT count(*), min(created_at) FROM payments WHERE tenant_id = $1 AND created_at > $2`,
			t.ID, now.Add(-time.Hour)).Scan(&n, &oldest); err != nil {
			return err
		}
		if n >= s.opts.CreatesPerHour {
			retry := time.Minute
			if oldest != nil {
				retry = oldest.Add(time.Hour).Sub(now)
			}
			return &LimitError{RetryAfter: retry}
		}
		if now.Sub(t.CreatedAt) < s.opts.NewAccountAge {
			var today int64
			if err := tx.QueryRow(ctx, `SELECT coalesce(sum(amount), 0) FROM payments WHERE tenant_id = $1 AND created_at >= $2
				AND (status = 'paid' OR (status = 'pending' AND created_at > $3))`,
				t.ID, tehranDayStart(now), now.Add(-s.opts.PendingTTL)).Scan(&today); err != nil {
				return err
			}
			if money.Rial(today)+in.Amount > s.opts.NewAccountDailyCap {
				return ErrDailyLimit
			}
		}
		// Reusing an expired key (older than 24h) starts afresh.
		if _, err := tx.Exec(ctx, `UPDATE payments SET idempotency_key = idempotency_key || ':' || id::text
			WHERE tenant_id = $1 AND idempotency_key = $2`, t.ID, key); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payments (id, tenant_id, user_id, amount, gateway, status, idempotency_key, request_hash,
				ip, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, 'pending', $6, $7, $8, $9, $9)`,
			id, t.ID, nullUUID(in.UserID), int64(in.Amount), s.gw.Name(), key, hash, nullStr(in.IP), now); err != nil {
			return err
		}
		mobile = t.ContactMobile
		return audit.Record(ctx, tx, now, audit.Entry{Action: "payment.create", EntityType: "payment", EntityID: id, TenantID: t.ID,
			After: map[string]any{"amount": in.Amount, "gateway": s.gw.Name()}})
	})
	if db.IsUniqueViolation(err, "payments_idempotency_key") {
		// A concurrent request with the same key won: answer with its payment.
		p, lerr := scanPayment(s.db.QueryRow(ctx, `SELECT `+paymentCols+` FROM payments WHERE tenant_id = $1 AND idempotency_key = $2`,
			in.TenantID, key))
		if lerr != nil {
			return Payment{}, lerr
		}
		if p.requestHash != hash {
			return Payment{}, ErrIdempotencyReused
		}
		return p, nil
	}
	if err != nil {
		return Payment{}, err
	}
	if replay != nil {
		return *replay, nil
	}

	created, gerr := s.gw.Create(ctx, CreateRequest{PaymentID: id, Amount: in.Amount,
		CallbackURL: s.origin + "/wallet/payments/" + id + "/return", Description: "شارژ کیف پول تکما پیامک", Mobile: mobile})
	if gerr != nil {
		e := AsError(gerr)
		s.log.WarnContext(ctx, "payment gateway refused to start a payment", "payment_id", id, "code", e.Code, "class", e.Class,
			"mobile", logx.MaskMSISDN(mobile))
		if _, err := s.db.Exec(ctx, `UPDATE payments SET status = 'failed', failure_code = 'gateway_error', closed_at = $2, updated_at = $2
			WHERE id = $1 AND status = 'pending'`, id, s.now()); err != nil {
			return Payment{}, err
		}
		return Payment{}, &GatewayError{Err: e}
	}
	if _, err := s.db.Exec(ctx, `UPDATE payments SET token = $2, redirect_url = $3, updated_at = $4 WHERE id = $1`,
		id, created.Token, created.RedirectURL, s.now()); err != nil {
		return Payment{}, err
	}
	return loadPayment(ctx, s.db, in.TenantID, id, false)
}

// tehranDayStart is the start (UTC) of now's day in Tehran.
func tehranDayStart(now time.Time) time.Time {
	lt := now.In(jalali.Tehran())
	return time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, lt.Location()).UTC()
}

// Verify confirms a payment with the gateway (never trusting the browser's
// return parameters) and, when paid, credits the wallet exactly once with
// its invoice, audit entry and notification. A final payment is returned
// as it is; one the gateway has not settled stays pending. A temporary
// gateway failure is a *GatewayError (the reconciliation job retries).
func (s *Service) Verify(ctx context.Context, tenantID, id string) (Payment, error) {
	p, err := loadPayment(ctx, s.db, tenantID, id, false)
	if err != nil {
		return Payment{}, err
	}
	if p.Status != PaymentPending || p.token == "" {
		return p, nil
	}
	if s.gw == nil || s.gw.Name() != p.Gateway {
		return p, nil
	}
	res, gerr := s.gw.Verify(ctx, VerifyRequest{Token: p.token, Amount: p.Amount})
	if gerr != nil {
		e := AsError(gerr)
		if e.Class == ClassTemporary {
			if _, err := s.db.Exec(ctx, `UPDATE payments SET verify_attempts = verify_attempts + 1, last_checked_at = $2, updated_at = $2
				WHERE id = $1`, p.ID, s.now()); err != nil {
				return Payment{}, err
			}
			return Payment{}, &GatewayError{Err: e}
		}
		res = Result{Status: StatusFailed, FailureCode: e.Code}
	}
	return s.apply(ctx, p.TenantID, p.ID, res)
}

// apply records the gateway's answer for a pending payment in one
// transaction (the payment row lock makes concurrent verifies and
// callbacks credit once; the ledger ref is the second guard).
func (s *Service) apply(ctx context.Context, tenantID, id string, res Result) (Payment, error) {
	now := s.now()
	var out Payment
	err := db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		p, err := loadPayment(ctx, tx, tenantID, id, true)
		if err != nil {
			return err
		}
		out = p
		if p.Status != PaymentPending {
			return nil
		}
		switch res.Status {
		case StatusPending:
			_, err := tx.Exec(ctx, `UPDATE payments SET verify_attempts = verify_attempts + 1, last_checked_at = $2, updated_at = $2
				WHERE id = $1`, p.ID, now)
			return err
		case StatusPaid:
			if res.Amount != 0 && res.Amount != p.Amount {
				s.log.ErrorContext(ctx, "payment verified with another amount; needs a manual refund", "payment_id", p.ID,
					"amount", p.Amount, "paid", res.Amount)
				return s.close(ctx, tx, p, PaymentFailed, "amount_mismatch", res, now, &out)
			}
			return s.markPaid(ctx, tx, p, res, now, &out)
		case StatusCanceled:
			return s.close(ctx, tx, p, PaymentCanceled, orStr(res.FailureCode, "canceled"), res, now, &out)
		default:
			return s.close(ctx, tx, p, PaymentFailed, orStr(res.FailureCode, "failed"), res, now, &out)
		}
	})
	if err != nil {
		return Payment{}, err
	}
	return out, nil
}

func orStr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func (s *Service) close(ctx context.Context, tx pgx.Tx, p Payment, status, code string, res Result, now time.Time, out *Payment) error {
	if _, err := tx.Exec(ctx, `UPDATE payments SET status = $2, failure_code = $3, ref_number = coalesce($4, ref_number),
			card_masked = coalesce($5, card_masked), closed_at = $6, last_checked_at = $6, updated_at = $6 WHERE id = $1`,
		p.ID, status, code, nullStr(res.RefNumber), nullStr(res.CardMasked), now); err != nil {
		return err
	}
	if err := audit.Record(ctx, tx, now, audit.Entry{Action: "payment." + status, EntityType: "payment", EntityID: p.ID,
		TenantID: p.TenantID, After: map[string]any{"status": status, "failureCode": code}}); err != nil {
		return err
	}
	np, err := loadPayment(ctx, tx, "", p.ID, false)
	*out = np
	return err
}

func (s *Service) markPaid(ctx context.Context, tx pgx.Tx, p Payment, res Result, now time.Time, out *Payment) error {
	txID, err := s.ledger.CreditOnline(ctx, tx, p.TenantID, p.Amount, "payment:"+p.ID, "شارژ آنلاین ("+p.Gateway+")")
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE payments SET status = 'paid', ref_number = $2, card_masked = $3, ledger_transaction_id = $4,
			paid_at = $5, closed_at = $5, last_checked_at = $5, updated_at = $5 WHERE id = $1`,
		p.ID, nullStr(res.RefNumber), nullStr(res.CardMasked), txID, now); err != nil {
		return err
	}
	p.RefNumber = res.RefNumber
	inv, err := s.issueInvoice(ctx, tx, p, now)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE payments SET invoice_id = $2 WHERE id = $1`, p.ID, inv); err != nil {
		return err
	}
	if err := audit.Record(ctx, tx, now, audit.Entry{Action: "payment.paid", EntityType: "payment", EntityID: p.ID, TenantID: p.TenantID,
		After: map[string]any{"amount": p.Amount, "refNumber": res.RefNumber, "ledgerTransactionId": txID, "invoiceId": inv}}); err != nil {
		return err
	}
	if err := s.notifier.Notify(ctx, tx, notify.Event{TenantID: p.TenantID, Kind: notify.KindPaymentPaid,
		Title: "کیف پول شارژ شد", Body: "پرداخت آنلاین " + tomanText(p.Amount) + " تأیید و به کیف پول شما اضافه شد.",
		Link: "/wallet/payments/" + p.ID}); err != nil {
		return err
	}
	np, err := loadPayment(ctx, tx, "", p.ID, false)
	*out = np
	return err
}

// tomanText renders an amount in toman with Persian digits ("۱۲۵٬۰۰۰ تومان").
func tomanText(r money.Rial) string {
	digits := strconv.FormatInt(r.Toman(), 10)
	var b strings.Builder
	for i, c := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteRune('٬')
		}
		b.WriteRune('۰' + (c - '0'))
	}
	return b.String() + " تومان"
}

// TomanText is tomanText for the fake gateway page.
func TomanText(r money.Rial) string { return tomanText(r) }

// Reconcile verifies open payments older than ReconcileAfter (customers who
// closed the browser) and expires those the gateway never settled within
// PendingTTL. It returns how many payments it looked at.
func (s *Service) Reconcile(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = 100
	}
	now := s.now()
	rows, err := s.db.Query(ctx, `SELECT id::text, tenant_id::text, created_at, coalesce(token, '') = '', gateway FROM payments
		WHERE status = 'pending' AND created_at < $1 AND (last_checked_at IS NULL OR last_checked_at < $2)
		ORDER BY created_at LIMIT $3`, now.Add(-s.opts.ReconcileAfter), now.Add(-s.opts.ReconcileAfter/2), limit)
	if err != nil {
		return 0, err
	}
	type due struct {
		id, tenantID, gateway string
		created               time.Time
		noToken               bool
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
		var d due
		err := r.Scan(&d.id, &d.tenantID, &d.created, &d.noToken, &d.gateway)
		return d, err
	})
	if err != nil {
		return 0, err
	}
	for _, d := range list {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		expired := now.Sub(d.created) >= s.opts.PendingTTL
		if !d.noToken && s.gw != nil && s.gw.Name() == d.gateway {
			p, err := s.Verify(ctx, d.tenantID, d.id)
			var ge *GatewayError
			switch {
			case errors.As(err, &ge):
				s.log.WarnContext(ctx, "reconcile: gateway unavailable", "payment_id", d.id, "code", ge.Err.Code)
				continue // never expire a payment we could not ask about
			case err != nil:
				return 0, err
			case p.Status != PaymentPending:
				continue
			}
		}
		if expired {
			if err := s.expire(ctx, d.id, now); err != nil {
				return 0, err
			}
		}
	}
	return len(list), nil
}

func (s *Service) expire(ctx context.Context, id string, now time.Time) error {
	return db.WithTx(ctx, s.db, func(tx pgx.Tx) error {
		p, err := loadPayment(ctx, tx, "", id, true)
		if err != nil || p.Status != PaymentPending {
			return err
		}
		var out Payment
		return s.close(ctx, tx, p, PaymentExpired, "expired", Result{}, now, &out)
	})
}

// ReconcileArgs is the periodic reconciliation job.
type ReconcileArgs struct{}

// Kind implements river.JobArgs.
func (ReconcileArgs) Kind() string { return "payments.reconcile" }

// QueuePayments is the queue of the reconciliation job (cmd/worker).
const QueuePayments = "payments"

// ReconcileWorker works ReconcileArgs.
type ReconcileWorker struct {
	river.WorkerDefaults[ReconcileArgs]
	S *Service
}

// Work reconciles one batch.
func (w *ReconcileWorker) Work(ctx context.Context, _ *river.Job[ReconcileArgs]) error {
	_, err := w.S.Reconcile(ctx, 200)
	return err
}

// Timeout bounds one run.
func (w *ReconcileWorker) Timeout(*river.Job[ReconcileArgs]) time.Duration { return 2 * time.Minute }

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
