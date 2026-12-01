package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
)

// MaxRefLen bounds every ledger ref (HoldRequest.Ref and friends).
const MaxRefLen = 200

// Ledger account names (ledger_entries.account).
const (
	AccWalletAvailable = "wallet_available"
	AccWalletHeld      = "wallet_held"
	AccRevenue         = "revenue"
	AccVATPayable      = "vat_payable"
	AccLevyPayable     = "levy_payable"
	AccCash            = "cash"
	AccAdjustments     = "adjustments"
)

// Transaction kinds (ledger_transactions.kind = core.yaml LedgerEntry.kind).
const (
	KindTopup      = "topup"
	KindAdjustment = "adjustment"
	KindHold       = "hold"
	KindCapture    = "capture"
	KindRelease    = "release"
	KindRefund     = "refund"
)

// hold_operations.kind values (the per-(hold, kind) ref scopes).
const (
	opCapture          = "capture"
	opRelease          = "release"
	opReleaseRemaining = "release_remaining"
)

// PGLedger is the PostgreSQL implementation of Ledger (see the contract
// for the rules). Zero value is not usable; use NewLedger.
type PGLedger struct {
	clock clock.Clock
}

var _ Ledger = (*PGLedger)(nil)

// NewLedger returns the ledger.
func NewLedger(clk clock.Clock) *PGLedger { return &PGLedger{clock: clk} }

func (l *PGLedger) now() time.Time { return l.clock.Now().UTC() }

type entry struct {
	account string
	amount  money.Rial
}

// lockWallet creates the tenant's wallet row if needed and locks it until
// the end of tx, returning its balances.
func lockWallet(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, now time.Time) (Balance, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO wallets (tenant_id, updated_at) VALUES ($1, $2) ON CONFLICT (tenant_id) DO NOTHING`,
		tenantID, now); err != nil {
		return Balance{}, fmt.Errorf("billing: wallet: %w", err)
	}
	var b Balance
	var avail, held int64
	if err := tx.QueryRow(ctx, `SELECT available, held FROM wallets WHERE tenant_id = $1 FOR UPDATE`, tenantID).Scan(&avail, &held); err != nil {
		return Balance{}, fmt.Errorf("billing: lock wallet: %w", err)
	}
	b.Available, b.Held = money.Rial(avail), money.Rial(held)
	return b, nil
}

// post writes one balanced transaction and applies its wallet entries to
// the (locked) wallet row. It returns the transaction id.
func post(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, kind, ref string, holdID *uuid.UUID, memo string, now time.Time, entries ...entry) (uuid.UUID, error) {
	txID := ids.New()
	var sum, dAvail, dHeld money.Rial
	for _, e := range entries {
		sum += e.amount
		switch e.account {
		case AccWalletAvailable:
			dAvail += e.amount
		case AccWalletHeld:
			dHeld += e.amount
		}
	}
	if sum != 0 {
		return uuid.Nil, fmt.Errorf("billing: unbalanced %s transaction (%d)", kind, sum)
	}
	var memoArg any
	if memo != "" {
		memoArg = memo
	}
	var refArg any
	if ref != "" {
		refArg = ref
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ledger_transactions (id, tenant_id, kind, ref, hold_id, memo, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, txID, tenantID, kind, refArg, holdID, memoArg, now); err != nil {
		return uuid.Nil, fmt.Errorf("billing: transaction: %w", err)
	}
	for _, e := range entries {
		if e.amount == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ledger_entries (id, transaction_id, tenant_id, account, amount, created_at)
			VALUES ($1, $2, $3, $4, $5, $6)`, ids.New(), txID, tenantID, e.account, int64(e.amount), now); err != nil {
			return uuid.Nil, fmt.Errorf("billing: entry: %w", err)
		}
	}
	if dAvail != 0 || dHeld != 0 {
		if _, err := tx.Exec(ctx, `UPDATE wallets SET available = available + $2, held = held + $3, updated_at = $4 WHERE tenant_id = $1`,
			tenantID, int64(dAvail), int64(dHeld), now); err != nil {
			return uuid.Nil, fmt.Errorf("billing: wallet update: %w", err)
		}
	}
	return txID, nil
}

func validRef(ref string) bool { return ref != "" && len(ref) <= MaxRefLen }

func validCharge(c Charge) bool {
	return c.Net >= 0 && c.VAT >= 0 && c.Levy >= 0 && c.Gross() > 0
}

// Hold implements Ledger.
func (l *PGLedger) Hold(ctx context.Context, tx pgx.Tx, req HoldRequest) (string, error) {
	tid, err := uuid.Parse(req.TenantID)
	if err != nil || req.Amount <= 0 || !validRef(req.Ref) {
		return "", ErrInvalidRequest
	}
	now := l.now()
	bal, err := lockWallet(ctx, tx, tid, now)
	if err != nil {
		return "", err
	}
	var existing uuid.UUID
	var amount int64
	err = tx.QueryRow(ctx, `SELECT id, amount FROM holds WHERE tenant_id = $1 AND ref = $2`, tid, req.Ref).Scan(&existing, &amount)
	switch {
	case err == nil:
		if money.Rial(amount) != req.Amount {
			return "", ErrRefConflict
		}
		return existing.String(), nil
	case !db.IsNotFound(err):
		return "", err
	}
	if bal.Available < req.Amount {
		return "", ErrInsufficientFunds
	}
	id := ids.New()
	var expires any
	if !req.ExpiresAt.IsZero() {
		expires = req.ExpiresAt.UTC()
	}
	if _, err := tx.Exec(ctx, `INSERT INTO holds (id, tenant_id, ref, amount, status, expires_at, created_at)
		VALUES ($1, $2, $3, $4, 'open', $5, $6)`, id, tid, req.Ref, int64(req.Amount), expires, now); err != nil {
		return "", fmt.Errorf("billing: hold: %w", err)
	}
	if _, err := post(ctx, tx, tid, KindHold, req.Ref, &id, "", now,
		entry{AccWalletAvailable, -req.Amount}, entry{AccWalletHeld, req.Amount}); err != nil {
		return "", err
	}
	return id.String(), nil
}

type holdRow struct {
	id       uuid.UUID
	tenantID uuid.UUID
	amount   money.Rial
	captured money.Rial
	released money.Rial
	open     bool
}

func (h holdRow) remaining() money.Rial { return h.amount - h.captured - h.released }

// lockHold resolves the hold's tenant, locks the wallet then the hold.
func (l *PGLedger) lockHold(ctx context.Context, tx pgx.Tx, holdID string, now time.Time) (holdRow, error) {
	hid, err := uuid.Parse(holdID)
	if err != nil {
		return holdRow{}, ErrHoldNotFound
	}
	var tid uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT tenant_id FROM holds WHERE id = $1`, hid).Scan(&tid); err != nil {
		if db.IsNotFound(err) {
			return holdRow{}, ErrHoldNotFound
		}
		return holdRow{}, err
	}
	if _, err := lockWallet(ctx, tx, tid, now); err != nil {
		return holdRow{}, err
	}
	h := holdRow{id: hid, tenantID: tid}
	var amount, captured, released int64
	var status string
	if err := tx.QueryRow(ctx, `SELECT amount, captured, released, status FROM holds WHERE id = $1 FOR UPDATE`, hid).
		Scan(&amount, &captured, &released, &status); err != nil {
		return holdRow{}, err
	}
	h.amount, h.captured, h.released, h.open = money.Rial(amount), money.Rial(captured), money.Rial(released), status == "open"
	return h, nil
}

// replayed checks an applied (hold, kind, ref). It returns (true, nil) for
// an identical replay, (true, ErrRefConflict) for a different one and
// (false, nil) when the ref was not applied.
func replayed(ctx context.Context, tx pgx.Tx, hid uuid.UUID, kind, ref string, amount money.Rial, c Charge) (bool, error) {
	var a, n, v, lv int64
	err := tx.QueryRow(ctx, `SELECT amount, net, vat, levy FROM hold_operations WHERE hold_id = $1 AND kind = $2 AND ref = $3`,
		hid, kind, ref).Scan(&a, &n, &v, &lv)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if kind == opReleaseRemaining {
		return true, nil
	}
	if money.Rial(a) != amount || money.Rial(n) != c.Net || money.Rial(v) != c.VAT || money.Rial(lv) != c.Levy {
		return true, ErrRefConflict
	}
	return true, nil
}

// settle applies a capture or release of amount to an open hold, closing
// it when fully used, and records the operation.
func settle(ctx context.Context, tx pgx.Tx, h holdRow, op, ref string, amount money.Rial, c Charge, txID uuid.UUID, now time.Time) error {
	captured, released := h.captured, h.released
	if op == opCapture {
		captured += amount
	} else {
		released += amount
	}
	closed := captured+released == h.amount || op == opReleaseRemaining
	var closedAt any
	status := "open"
	if closed {
		status, closedAt = "closed", now
	}
	if _, err := tx.Exec(ctx, `UPDATE holds SET captured = $2, released = $3, status = $4, closed_at = coalesce(closed_at, $5)
		WHERE id = $1`, h.id, int64(captured), int64(released), status, closedAt); err != nil {
		return fmt.Errorf("billing: hold update: %w", err)
	}
	var txArg any
	if txID != uuid.Nil {
		txArg = txID
	}
	if _, err := tx.Exec(ctx, `INSERT INTO hold_operations (hold_id, kind, ref, amount, net, vat, levy, transaction_id, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		h.id, op, ref, int64(amount), int64(c.Net), int64(c.VAT), int64(c.Levy), txArg, now); err != nil {
		return fmt.Errorf("billing: hold operation: %w", err)
	}
	return nil
}

// Capture implements Ledger.
func (l *PGLedger) Capture(ctx context.Context, tx pgx.Tx, holdID string, c Charge, ref string) error {
	if holdID == "" || !validRef(ref) || !validCharge(c) {
		return ErrInvalidRequest
	}
	now := l.now()
	h, err := l.lockHold(ctx, tx, holdID, now)
	if err != nil {
		return err
	}
	if done, err := replayed(ctx, tx, h.id, opCapture, ref, c.Gross(), c); done {
		return err
	} else if err != nil {
		return err
	}
	if !h.open {
		return ErrHoldClosed
	}
	if c.Gross() > h.remaining() {
		return ErrHoldExceeded
	}
	txID, err := post(ctx, tx, h.tenantID, KindCapture, ref, &h.id, "", now,
		entry{AccWalletHeld, -c.Gross()}, entry{AccRevenue, c.Net}, entry{AccVATPayable, c.VAT}, entry{AccLevyPayable, c.Levy})
	if err != nil {
		return err
	}
	return settle(ctx, tx, h, opCapture, ref, c.Gross(), c, txID, now)
}

// Release implements Ledger.
func (l *PGLedger) Release(ctx context.Context, tx pgx.Tx, holdID string, amount money.Rial, ref string) error {
	if holdID == "" || !validRef(ref) || amount <= 0 {
		return ErrInvalidRequest
	}
	now := l.now()
	h, err := l.lockHold(ctx, tx, holdID, now)
	if err != nil {
		return err
	}
	if done, err := replayed(ctx, tx, h.id, opRelease, ref, amount, Charge{}); done {
		return err
	} else if err != nil {
		return err
	}
	if !h.open {
		return ErrHoldClosed
	}
	if amount > h.remaining() {
		return ErrHoldExceeded
	}
	txID, err := post(ctx, tx, h.tenantID, KindRelease, ref, &h.id, "", now,
		entry{AccWalletHeld, -amount}, entry{AccWalletAvailable, amount})
	if err != nil {
		return err
	}
	return settle(ctx, tx, h, opRelease, ref, amount, Charge{}, txID, now)
}

// ReleaseRemaining implements Ledger.
func (l *PGLedger) ReleaseRemaining(ctx context.Context, tx pgx.Tx, holdID string, ref string) error {
	if holdID == "" || !validRef(ref) {
		return ErrInvalidRequest
	}
	now := l.now()
	h, err := l.lockHold(ctx, tx, holdID, now)
	if err != nil {
		return err
	}
	if done, err := replayed(ctx, tx, h.id, opReleaseRemaining, ref, 0, Charge{}); done || err != nil {
		return err
	}
	if !h.open {
		return nil
	}
	rem := h.remaining()
	txID := uuid.Nil
	if rem > 0 {
		txID, err = post(ctx, tx, h.tenantID, KindRelease, ref, &h.id, "release remaining", now,
			entry{AccWalletHeld, -rem}, entry{AccWalletAvailable, rem})
		if err != nil {
			return err
		}
	}
	return settle(ctx, tx, h, opReleaseRemaining, ref, rem, Charge{}, txID, now)
}

// Refund implements Ledger.
func (l *PGLedger) Refund(ctx context.Context, tx pgx.Tx, tenantID string, c Charge, ref string) error {
	tid, err := uuid.Parse(tenantID)
	if err != nil || !validRef(ref) || !validCharge(c) {
		return ErrInvalidRequest
	}
	now := l.now()
	if _, err := lockWallet(ctx, tx, tid, now); err != nil {
		return err
	}
	var n, v, lv int64
	err = tx.QueryRow(ctx, `SELECT net, vat, levy FROM refunds WHERE tenant_id = $1 AND ref = $2`, tid, ref).Scan(&n, &v, &lv)
	switch {
	case err == nil:
		if money.Rial(n) != c.Net || money.Rial(v) != c.VAT || money.Rial(lv) != c.Levy {
			return ErrRefConflict
		}
		return nil
	case !db.IsNotFound(err):
		return err
	}
	txID, err := post(ctx, tx, tid, KindRefund, ref, nil, "", now,
		entry{AccWalletAvailable, c.Gross()}, entry{AccRevenue, -c.Net}, entry{AccVATPayable, -c.VAT}, entry{AccLevyPayable, -c.Levy})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO refunds (tenant_id, ref, net, vat, levy, transaction_id, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, tid, ref, int64(c.Net), int64(c.VAT), int64(c.Levy), txID, now)
	return err
}

// Balance implements Ledger.
func (l *PGLedger) Balance(ctx context.Context, q db.Querier, tenantID string) (Balance, error) {
	tid, err := uuid.Parse(tenantID)
	if err != nil {
		return Balance{}, ErrInvalidRequest
	}
	var avail, held int64
	err = q.QueryRow(ctx, `SELECT available, held FROM wallets WHERE tenant_id = $1`, tid).Scan(&avail, &held)
	if db.IsNotFound(err) {
		return Balance{}, nil
	}
	if err != nil {
		return Balance{}, err
	}
	return Balance{Available: money.Rial(avail), Held: money.Rial(held)}, nil
}

// Credit posts an approved top-up (kind topup, counter-account cash) or a
// positive adjustment (kind adjustment, counter-account adjustments) of
// amount > 0 to the tenant's Available. ref (topup:<id> / adjustment:<id>)
// is unique per (tenant, kind); a replay returns the original transaction.
func (l *PGLedger) Credit(ctx context.Context, tx pgx.Tx, tenantID, kind string, amount money.Rial, ref, memo string) (string, error) {
	return l.adminPosting(ctx, tx, tenantID, kind, amount, ref, memo)
}

// Debit posts a negative adjustment of amount > 0 (ErrInsufficientFunds
// when Available is smaller).
func (l *PGLedger) Debit(ctx context.Context, tx pgx.Tx, tenantID string, amount money.Rial, ref, memo string) (string, error) {
	return l.adminPosting(ctx, tx, tenantID, KindAdjustment, -amount, ref, memo)
}

func (l *PGLedger) adminPosting(ctx context.Context, tx pgx.Tx, tenantID, kind string, delta money.Rial, ref, memo string) (string, error) {
	tid, err := uuid.Parse(tenantID)
	if err != nil || delta == 0 || !validRef(ref) || (kind != KindTopup && kind != KindAdjustment) || (kind == KindTopup && delta < 0) {
		return "", ErrInvalidRequest
	}
	now := l.now()
	bal, err := lockWallet(ctx, tx, tid, now)
	if err != nil {
		return "", err
	}
	var existing uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM ledger_transactions WHERE tenant_id = $1 AND kind = $2 AND ref = $3`, tid, kind, ref).Scan(&existing)
	if err == nil {
		return existing.String(), nil
	}
	if !db.IsNotFound(err) {
		return "", err
	}
	if delta < 0 && bal.Available < -delta {
		return "", ErrInsufficientFunds
	}
	counter := AccCash
	if kind == KindAdjustment {
		counter = AccAdjustments
	}
	txID, err := post(ctx, tx, tid, kind, ref, nil, memo, now, entry{AccWalletAvailable, delta}, entry{counter, -delta})
	if err != nil {
		return "", err
	}
	return txID.String(), nil
}

// ExpireHolds releases what remains on open holds whose ExpiresAt has
// passed (ReleaseRemaining with ref "expiry"), each in its own
// transaction, at most limit per call. It returns how many it closed.
func (l *PGLedger) ExpireHolds(ctx context.Context, begin func(context.Context) (pgx.Tx, error), q db.Querier, limit int) (int, error) {
	rows, err := q.Query(ctx, `SELECT id FROM holds WHERE status = 'open' AND expires_at IS NOT NULL AND expires_at <= $1
		ORDER BY expires_at LIMIT $2`, l.now(), limit)
	if err != nil {
		return 0, err
	}
	idsDue, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range idsDue {
		tx, err := begin(ctx)
		if err != nil {
			return n, err
		}
		err = l.ReleaseRemaining(ctx, tx, id.String(), "expiry")
		if err == nil {
			err = tx.Commit(ctx)
		}
		if err != nil {
			_ = tx.Rollback(ctx)
			if errors.Is(err, ErrHoldNotFound) {
				continue
			}
			return n, err
		}
		n++
	}
	return n, nil
}
