package devcore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
)

// Ledger implements billing.Ledger on the devcore_wallets, devcore_holds,
// devcore_hold_ops and devcore_refunds tables, following the contract's
// idempotency, hold-lifecycle, check-order and locking rules exactly.
//
// A wallet row (created on demand with zero balance) keeps the tenant's
// Available plus running Revenue, VAT and Levy totals (what Capture posted
// minus what Refund reversed), so tests can assert the postings. Held is
// derived from the open holds.
type Ledger struct{}

var _ billing.Ledger = Ledger{}

// maxRefLen is the longest ref the contract allows (HoldRequest.Ref).
const maxRefLen = 200

// Hold operation kinds: the scope of a ref is (hold, kind).
const (
	opCapture          = "capture"
	opRelease          = "release"
	opReleaseRemaining = "release_remaining"
)

// ExpiryRef is the ref ExpireHolds passes to ReleaseRemaining, matching
// core's expiry job.
const ExpiryRef = "expiry"

func validRef(ref string) bool { return ref != "" && len(ref) <= maxRefLen }

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{billing.ErrInvalidRequest}, args...)...)
}

// gross validates a Charge (no negative component) and returns Gross() > 0.
func gross(c billing.Charge) (money.Rial, error) {
	if c.Net < 0 || c.VAT < 0 || c.Levy < 0 {
		return 0, invalidf("negative charge component")
	}
	g, err := c.Net.Add(c.VAT)
	if err == nil {
		g, err = g.Add(c.Levy)
	}
	if err != nil {
		return 0, invalidf("charge overflows")
	}
	if g <= 0 {
		return 0, invalidf("charge gross must be > 0")
	}
	return g, nil
}

// lockWallet creates tenantID's wallet row when missing and locks it FOR
// UPDATE until the caller's transaction ends. It returns Available.
func lockWallet(ctx context.Context, tx pgx.Tx, tenantID string) (money.Rial, error) {
	if _, err := tx.Exec(ctx,
		`INSERT INTO devcore_wallets (tenant_id) VALUES ($1) ON CONFLICT (tenant_id) DO NOTHING`, tenantID); err != nil {
		return 0, fmt.Errorf("devcore: ledger: create wallet: %w", err)
	}
	var avail int64
	if err := tx.QueryRow(ctx,
		`SELECT available FROM devcore_wallets WHERE tenant_id = $1 FOR UPDATE`, tenantID).Scan(&avail); err != nil {
		return 0, fmt.Errorf("devcore: ledger: lock wallet: %w", err)
	}
	return money.Rial(avail), nil
}

// Hold implements billing.Ledger.
func (Ledger) Hold(ctx context.Context, tx pgx.Tx, req billing.HoldRequest) (string, error) {
	switch {
	case req.TenantID == "":
		return "", invalidf("empty tenant id")
	case !validRef(req.Ref):
		return "", invalidf("ref must be 1..%d bytes", maxRefLen)
	case req.Amount <= 0:
		return "", invalidf("hold amount must be > 0")
	}
	avail, err := lockWallet(ctx, tx, req.TenantID)
	if err != nil {
		return "", err
	}

	// Replay: only TenantID (the scope) and Amount are compared; the
	// original hold, ExpiresAt included, is kept.
	var (
		id     string
		amount int64
	)
	err = tx.QueryRow(ctx, `SELECT id::text, amount FROM devcore_holds WHERE tenant_id = $1 AND ref = $2`,
		req.TenantID, req.Ref).Scan(&id, &amount)
	switch {
	case err == nil:
		if money.Rial(amount) != req.Amount {
			return "", fmt.Errorf("%w: hold ref %q", billing.ErrRefConflict, req.Ref)
		}
		return id, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return "", fmt.Errorf("devcore: ledger: find hold: %w", err)
	}

	if avail < req.Amount {
		return "", billing.ErrInsufficientFunds
	}
	var expires *time.Time
	if !req.ExpiresAt.IsZero() {
		t := req.ExpiresAt.UTC()
		expires = &t
	}
	id = ids.NewString()
	if _, err := tx.Exec(ctx,
		`INSERT INTO devcore_holds (id, tenant_id, ref, amount, expires_at) VALUES ($1, $2, $3, $4, $5)`,
		id, req.TenantID, req.Ref, int64(req.Amount), expires); err != nil {
		return "", fmt.Errorf("devcore: ledger: insert hold: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE devcore_wallets SET available = available - $2 WHERE tenant_id = $1`,
		req.TenantID, int64(req.Amount)); err != nil {
		return "", fmt.Errorf("devcore: ledger: reserve: %w", err)
	}
	return id, nil
}

// holdRow is a locked hold.
type holdRow struct {
	id, tenantID               string
	amount, captured, released money.Rial
	closed                     bool
}

func (h holdRow) remaining() money.Rial { return h.amount - h.captured - h.released }

// lockHold finds holdID, locks its tenant's wallet and then the hold row
// (always in that order, so hold operations and Hold never deadlock).
func lockHold(ctx context.Context, tx pgx.Tx, holdID string) (holdRow, error) {
	if !validUUID(holdID) {
		return holdRow{}, billing.ErrHoldNotFound
	}
	var tenantID string
	err := tx.QueryRow(ctx, `SELECT tenant_id FROM devcore_holds WHERE id = $1`, holdID).Scan(&tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return holdRow{}, billing.ErrHoldNotFound
	}
	if err != nil {
		return holdRow{}, fmt.Errorf("devcore: ledger: find hold: %w", err)
	}
	if _, err := lockWallet(ctx, tx, tenantID); err != nil {
		return holdRow{}, err
	}
	h := holdRow{id: holdID, tenantID: tenantID}
	var amount, captured, released int64
	if err := tx.QueryRow(ctx,
		`SELECT amount, captured, released, closed FROM devcore_holds WHERE id = $1 FOR UPDATE`, holdID).
		Scan(&amount, &captured, &released, &h.closed); err != nil {
		return holdRow{}, fmt.Errorf("devcore: ledger: lock hold: %w", err)
	}
	h.amount, h.captured, h.released = money.Rial(amount), money.Rial(captured), money.Rial(released)
	return h, nil
}

// holdOp is one applied hold operation.
type holdOp struct {
	amount, net, vat, levy money.Rial
}

// findOp returns the operation applied with ref in scope (hold, kind).
func findOp(ctx context.Context, tx pgx.Tx, holdID, kind, ref string) (holdOp, bool, error) {
	var amount, net, vat, levy int64
	err := tx.QueryRow(ctx,
		`SELECT amount, net, vat, levy FROM devcore_hold_ops WHERE hold_id = $1 AND kind = $2 AND ref = $3`,
		holdID, kind, ref).Scan(&amount, &net, &vat, &levy)
	if errors.Is(err, pgx.ErrNoRows) {
		return holdOp{}, false, nil
	}
	if err != nil {
		return holdOp{}, false, fmt.Errorf("devcore: ledger: find %s: %w", kind, err)
	}
	return holdOp{money.Rial(amount), money.Rial(net), money.Rial(vat), money.Rial(levy)}, true, nil
}

// settle records op and moves amount off the hold (captured or released),
// closing it when captures plus releases reach its amount.
func settle(ctx context.Context, tx pgx.Tx, h holdRow, kind, ref string, op holdOp) error {
	if _, err := tx.Exec(ctx,
		`INSERT INTO devcore_hold_ops (hold_id, kind, ref, amount, net, vat, levy) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		h.id, kind, ref, int64(op.amount), int64(op.net), int64(op.vat), int64(op.levy)); err != nil {
		return fmt.Errorf("devcore: ledger: record %s: %w", kind, err)
	}
	col := "released"
	if kind == opCapture {
		col = "captured"
	}
	if _, err := tx.Exec(ctx,
		`UPDATE devcore_holds SET `+col+` = `+col+` + $2,
		        closed = (captured + released + $2 = amount) OR $3
		 WHERE id = $1`,
		h.id, int64(op.amount), kind == opReleaseRemaining); err != nil {
		return fmt.Errorf("devcore: ledger: update hold: %w", err)
	}
	return nil
}

// Capture implements billing.Ledger.
func (Ledger) Capture(ctx context.Context, tx pgx.Tx, holdID string, c billing.Charge, ref string) error {
	if holdID == "" || !validRef(ref) {
		return invalidf("capture needs a hold id and a 1..%d byte ref", maxRefLen)
	}
	g, err := gross(c)
	if err != nil {
		return err
	}
	h, err := lockHold(ctx, tx, holdID)
	if err != nil {
		return err
	}
	if prev, ok, err := findOp(ctx, tx, holdID, opCapture, ref); err != nil {
		return err
	} else if ok {
		if prev.net == c.Net && prev.vat == c.VAT && prev.levy == c.Levy {
			return nil
		}
		return fmt.Errorf("%w: capture ref %q on hold %s", billing.ErrRefConflict, ref, holdID)
	}
	if h.closed {
		return billing.ErrHoldClosed
	}
	if g > h.remaining() {
		return billing.ErrHoldExceeded
	}
	if err := settle(ctx, tx, h, opCapture, ref, holdOp{amount: g, net: c.Net, vat: c.VAT, levy: c.Levy}); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE devcore_wallets SET revenue = revenue + $2, vat = vat + $3, levy = levy + $4 WHERE tenant_id = $1`,
		h.tenantID, int64(c.Net), int64(c.VAT), int64(c.Levy)); err != nil {
		return fmt.Errorf("devcore: ledger: post capture: %w", err)
	}
	return nil
}

// Release implements billing.Ledger.
func (Ledger) Release(ctx context.Context, tx pgx.Tx, holdID string, amount money.Rial, ref string) error {
	if holdID == "" || !validRef(ref) {
		return invalidf("release needs a hold id and a 1..%d byte ref", maxRefLen)
	}
	if amount <= 0 {
		return invalidf("release amount must be > 0")
	}
	h, err := lockHold(ctx, tx, holdID)
	if err != nil {
		return err
	}
	if prev, ok, err := findOp(ctx, tx, holdID, opRelease, ref); err != nil {
		return err
	} else if ok {
		if prev.amount == amount {
			return nil
		}
		return fmt.Errorf("%w: release ref %q on hold %s", billing.ErrRefConflict, ref, holdID)
	}
	if h.closed {
		return billing.ErrHoldClosed
	}
	if amount > h.remaining() {
		return billing.ErrHoldExceeded
	}
	if err := settle(ctx, tx, h, opRelease, ref, holdOp{amount: amount}); err != nil {
		return err
	}
	return credit(ctx, tx, h.tenantID, amount)
}

// ReleaseRemaining implements billing.Ledger. On a closed hold it is a
// no-op returning nil.
func (Ledger) ReleaseRemaining(ctx context.Context, tx pgx.Tx, holdID string, ref string) error {
	if holdID == "" || !validRef(ref) {
		return invalidf("release remaining needs a hold id and a 1..%d byte ref", maxRefLen)
	}
	h, err := lockHold(ctx, tx, holdID)
	if err != nil {
		return err
	}
	if _, ok, err := findOp(ctx, tx, holdID, opReleaseRemaining, ref); err != nil || ok {
		return err // a replay has no arguments to differ: always the original nil
	}
	if h.closed {
		return nil
	}
	rem := h.remaining()
	if err := settle(ctx, tx, h, opReleaseRemaining, ref, holdOp{amount: rem}); err != nil {
		return err
	}
	return credit(ctx, tx, h.tenantID, rem)
}

// Refund implements billing.Ledger.
func (Ledger) Refund(ctx context.Context, tx pgx.Tx, tenantID string, c billing.Charge, ref string) error {
	if tenantID == "" || !validRef(ref) {
		return invalidf("refund needs a tenant id and a 1..%d byte ref", maxRefLen)
	}
	g, err := gross(c)
	if err != nil {
		return err
	}
	if _, err := lockWallet(ctx, tx, tenantID); err != nil {
		return err
	}
	var net, vat, levy int64
	err = tx.QueryRow(ctx, `SELECT net, vat, levy FROM devcore_refunds WHERE tenant_id = $1 AND ref = $2`,
		tenantID, ref).Scan(&net, &vat, &levy)
	switch {
	case err == nil:
		if money.Rial(net) == c.Net && money.Rial(vat) == c.VAT && money.Rial(levy) == c.Levy {
			return nil
		}
		return fmt.Errorf("%w: refund ref %q", billing.ErrRefConflict, ref)
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("devcore: ledger: find refund: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO devcore_refunds (tenant_id, ref, net, vat, levy) VALUES ($1, $2, $3, $4, $5)`,
		tenantID, ref, int64(c.Net), int64(c.VAT), int64(c.Levy)); err != nil {
		return fmt.Errorf("devcore: ledger: record refund: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE devcore_wallets
		    SET available = available + $2, revenue = revenue - $3, vat = vat - $4, levy = levy - $5
		  WHERE tenant_id = $1`,
		tenantID, int64(g), int64(c.Net), int64(c.VAT), int64(c.Levy)); err != nil {
		return fmt.Errorf("devcore: ledger: post refund: %w", err)
	}
	return nil
}

// credit adds amount to the (already locked) wallet's Available.
func credit(ctx context.Context, tx pgx.Tx, tenantID string, amount money.Rial) error {
	if _, err := tx.Exec(ctx,
		`UPDATE devcore_wallets SET available = available + $2 WHERE tenant_id = $1`, tenantID, int64(amount)); err != nil {
		return fmt.Errorf("devcore: ledger: credit: %w", err)
	}
	return nil
}

// Balance implements billing.Ledger. An unknown tenant has a zero balance.
func (Ledger) Balance(ctx context.Context, q db.Querier, tenantID string) (billing.Balance, error) {
	var avail, held int64
	err := q.QueryRow(ctx, `
		SELECT COALESCE((SELECT available FROM devcore_wallets WHERE tenant_id = $1), 0),
		       COALESCE((SELECT sum(amount - captured - released) FROM devcore_holds
		                  WHERE tenant_id = $1 AND NOT closed), 0)::bigint`, tenantID).Scan(&avail, &held)
	if err != nil {
		return billing.Balance{}, fmt.Errorf("devcore: ledger: balance: %w", err)
	}
	return billing.Balance{Available: money.Rial(avail), Held: money.Rial(held)}, nil
}

// ExpireHolds releases what remains on every open hold whose non-zero
// ExpiresAt is at or before now (ReleaseRemaining with ExpiryRef), like
// core's expiry job. Holds are processed in tenant order to keep lock
// order consistent. It returns the number of holds it closed.
func (l Ledger) ExpireHolds(ctx context.Context, tx pgx.Tx, now time.Time) (int, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text FROM devcore_holds
		 WHERE NOT closed AND expires_at IS NOT NULL AND expires_at <= $1
		 ORDER BY tenant_id, id`, now.UTC())
	if err != nil {
		return 0, fmt.Errorf("devcore: ledger: expired holds: %w", err)
	}
	holds, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, fmt.Errorf("devcore: ledger: expired holds: %w", err)
	}
	for _, id := range holds {
		if err := l.ReleaseRemaining(ctx, tx, id, ExpiryRef); err != nil {
			return 0, err
		}
	}
	return len(holds), nil
}

// Credit adds amount (> 0) to tenantID's Available, creating the wallet
// when missing: the dev/test stand-in for an approved top-up.
func (Ledger) Credit(ctx context.Context, q db.Querier, tenantID string, amount money.Rial) error {
	if tenantID == "" || amount <= 0 {
		return invalidf("credit needs a tenant id and an amount > 0")
	}
	if _, err := q.Exec(ctx, `
		INSERT INTO devcore_wallets (tenant_id, available) VALUES ($1, $2)
		ON CONFLICT (tenant_id) DO UPDATE SET available = devcore_wallets.available + EXCLUDED.available`,
		tenantID, int64(amount)); err != nil {
		return fmt.Errorf("devcore: ledger: credit: %w", err)
	}
	return nil
}

// Totals is a tenant's wallet with the running posting totals.
type Totals struct {
	Available money.Rial
	Held      money.Rial
	Revenue   money.Rial // captured Net minus refunded Net
	VAT       money.Rial // captured VAT minus refunded VAT
	Levy      money.Rial // captured Levy minus refunded Levy
}

// Totals returns tenantID's wallet and posting totals (all zero for an
// unknown tenant).
func (l Ledger) Totals(ctx context.Context, q db.Querier, tenantID string) (Totals, error) {
	b, err := l.Balance(ctx, q, tenantID)
	if err != nil {
		return Totals{}, err
	}
	var rev, vat, levy int64
	err = q.QueryRow(ctx, `SELECT revenue, vat, levy FROM devcore_wallets WHERE tenant_id = $1`, tenantID).
		Scan(&rev, &vat, &levy)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Totals{}, fmt.Errorf("devcore: ledger: totals: %w", err)
	}
	return Totals{Available: b.Available, Held: b.Held,
		Revenue: money.Rial(rev), VAT: money.Rial(vat), Levy: money.Rial(levy)}, nil
}

// HoldInfo is the state of one hold.
type HoldInfo struct {
	TenantID  string
	Amount    money.Rial
	Captured  money.Rial
	Released  money.Rial
	Closed    bool
	ExpiresAt time.Time // zero = never expires
}

// Remaining is what is still reserved on the hold.
func (h HoldInfo) Remaining() money.Rial { return h.Amount - h.Captured - h.Released }

// HoldState returns the state of holdID, or billing.ErrHoldNotFound.
func (Ledger) HoldState(ctx context.Context, q db.Querier, holdID string) (HoldInfo, error) {
	if !validUUID(holdID) {
		return HoldInfo{}, billing.ErrHoldNotFound
	}
	var (
		h                          HoldInfo
		amount, captured, released int64
		expires                    *time.Time
	)
	err := q.QueryRow(ctx,
		`SELECT tenant_id, amount, captured, released, closed, expires_at FROM devcore_holds WHERE id = $1`, holdID).
		Scan(&h.TenantID, &amount, &captured, &released, &h.Closed, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return HoldInfo{}, billing.ErrHoldNotFound
	}
	if err != nil {
		return HoldInfo{}, fmt.Errorf("devcore: ledger: hold state: %w", err)
	}
	h.Amount, h.Captured, h.Released = money.Rial(amount), money.Rial(captured), money.Rial(released)
	if expires != nil {
		h.ExpiresAt = expires.UTC()
	}
	return h, nil
}
