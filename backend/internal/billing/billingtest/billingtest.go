// Package billingtest is a conformance suite for billing.Ledger
// implementations: core's PostgreSQL ledger and any fake another module
// builds against the contract (e.g. messaging's in-memory ledger) run the
// same checks, so the two cannot disagree at integration.
//
// Usage from a test:
//
//	billingtest.Run(t, billingtest.Harness{
//		Ledger:        myLedger,
//		NewTenant:     func(t *testing.T, funds money.Rial) string { … },
//		Do:            func(t *testing.T, fn func(pgx.Tx) error) error { return fn(nil) },
//		HoldExpiresAt: func(t *testing.T, holdID string) time.Time { … },
//	})
//
// The suite covers ref idempotency per scope (Hold per tenant; Capture,
// Release, ReleaseRemaining per hold and kind; Refund per tenant),
// ErrRefConflict, the Hold replay rule (only TenantID and Amount are
// compared; a replay with another ExpiresAt returns the original hold id
// and keeps the original ExpiresAt), the hold lifecycle (partial
// operations, automatic close on full settlement, ReleaseRemaining,
// ErrHoldClosed, ErrHoldExceeded), the documented order of checks and the
// wallet balances after every step.
package billingtest

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/platform/money"
)

// Harness adapts a Ledger implementation to the suite.
type Harness struct {
	Ledger billing.Ledger
	// NewTenant returns the id (a UUID string) of a new tenant whose
	// wallet holds funds as Available and nothing Held.
	NewTenant func(t *testing.T, funds money.Rial) string
	// Do runs fn in a transaction: it commits when fn returns nil and
	// rolls back otherwise, returning fn's error. In-memory fakes call
	// fn(nil).
	Do func(t *testing.T, fn func(tx pgx.Tx) error) error
	// HoldExpiresAt returns the stored ExpiresAt of a hold (zero = never).
	HoldExpiresAt func(t *testing.T, holdID string) time.Time
}

// unknownHold is a well-formed id no implementation should know.
const unknownHold = "01900000-0000-7000-8000-00000000dead"

// Run runs the conformance suite as subtests of t.
func Run(t *testing.T, h Harness) {
	s := suite{h: h}
	t.Run("HoldMovesFunds", s.holdMovesFunds)
	t.Run("InsufficientFunds", s.insufficientFunds)
	t.Run("InvalidRequests", s.invalidRequests)
	t.Run("HoldReplay", s.holdReplay)
	t.Run("Capture", s.capture)
	t.Run("Release", s.release)
	t.Run("ReleaseRemaining", s.releaseRemaining)
	t.Run("FullSettlementCloses", s.fullSettlementCloses)
	t.Run("UnknownHold", s.unknownHold)
	t.Run("CheckOrder", s.checkOrder)
	t.Run("Refund", s.refund)
	t.Run("RefScopes", s.refScopes)
}

type suite struct{ h Harness }

func (s suite) do(t *testing.T, fn func(tx pgx.Tx) error) error {
	t.Helper()
	return s.h.Do(t, fn)
}

func (s suite) hold(t *testing.T, tenant string, amount money.Rial, ref string, exp time.Time) (string, error) {
	t.Helper()
	var id string
	err := s.do(t, func(tx pgx.Tx) error {
		var err error
		id, err = s.h.Ledger.Hold(t.Context(), tx, billing.HoldRequest{TenantID: tenant, Amount: amount, Ref: ref, ExpiresAt: exp})
		return err
	})
	return id, err
}

func (s suite) mustHold(t *testing.T, tenant string, amount money.Rial, ref string) string {
	t.Helper()
	id, err := s.hold(t, tenant, amount, ref, time.Time{})
	if err != nil || id == "" {
		t.Fatalf("Hold(%d, %q) = %q, %v", amount, ref, id, err)
	}
	return id
}

func (s suite) capture(t *testing.T) {
	tn := s.h.NewTenant(t, 1000)
	hid := s.mustHold(t, tn, 600, "req:1")
	c := billing.Charge{Net: 100, VAT: 10, Levy: 40} // gross 150
	s.mustErr(t, nil, s.cap(t, hid, c, "m1:capture"))
	s.balance(t, tn, 400, 450)
	// Identical replay: no-op.
	s.mustErr(t, nil, s.cap(t, hid, c, "m1:capture"))
	s.balance(t, tn, 400, 450)
	// Same ref, other split or amount: conflict.
	s.mustErr(t, billing.ErrRefConflict, s.cap(t, hid, billing.Charge{Net: 110, VAT: 0, Levy: 40}, "m1:capture"))
	s.mustErr(t, billing.ErrRefConflict, s.cap(t, hid, billing.Charge{Net: 100, VAT: 10, Levy: 41}, "m1:capture"))
	// More than remains: nothing posted.
	s.mustErr(t, billing.ErrHoldExceeded, s.cap(t, hid, billing.Charge{Net: 451}, "m2:capture"))
	s.balance(t, tn, 400, 450)
	s.mustErr(t, nil, s.cap(t, hid, billing.Charge{Net: 450}, "m2:capture"))
	s.balance(t, tn, 400, 0)
	// The hold closed by full settlement.
	s.mustErr(t, billing.ErrHoldClosed, s.cap(t, hid, billing.Charge{Net: 1}, "m3:capture"))
	// A replay of an applied ref still succeeds after the close.
	s.mustErr(t, nil, s.cap(t, hid, c, "m1:capture"))
	s.balance(t, tn, 400, 0)
}

func (s suite) cap(t *testing.T, hid string, c billing.Charge, ref string) error {
	t.Helper()
	return s.do(t, func(tx pgx.Tx) error { return s.h.Ledger.Capture(t.Context(), tx, hid, c, ref) })
}

func (s suite) rel(t *testing.T, hid string, a money.Rial, ref string) error {
	t.Helper()
	return s.do(t, func(tx pgx.Tx) error { return s.h.Ledger.Release(t.Context(), tx, hid, a, ref) })
}

func (s suite) relRem(t *testing.T, hid, ref string) error {
	t.Helper()
	return s.do(t, func(tx pgx.Tx) error { return s.h.Ledger.ReleaseRemaining(t.Context(), tx, hid, ref) })
}

func (s suite) refundCall(t *testing.T, tn string, c billing.Charge, ref string) error {
	t.Helper()
	return s.do(t, func(tx pgx.Tx) error { return s.h.Ledger.Refund(t.Context(), tx, tn, c, ref) })
}

func (s suite) mustErr(t *testing.T, want, got error) {
	t.Helper()
	if want == nil && got != nil || want != nil && !errors.Is(got, want) {
		t.Fatalf("error = %v, want %v", got, want)
	}
}

func (s suite) balance(t *testing.T, tn string, avail, held money.Rial) {
	t.Helper()
	var b billing.Balance
	if err := s.do(t, func(tx pgx.Tx) error {
		var err error
		b, err = s.h.Ledger.Balance(t.Context(), tx, tn)
		return err
	}); err != nil {
		t.Fatalf("Balance: %v", err)
	}
	if b.Available != avail || b.Held != held {
		t.Fatalf("balance = %d available / %d held, want %d / %d", b.Available, b.Held, avail, held)
	}
}

func (s suite) holdMovesFunds(t *testing.T) {
	tn := s.h.NewTenant(t, 1000)
	s.balance(t, tn, 1000, 0)
	s.mustHold(t, tn, 300, "req:a")
	s.balance(t, tn, 700, 300)
	s.mustHold(t, tn, 700, "req:b")
	s.balance(t, tn, 0, 1000)
}

func (s suite) insufficientFunds(t *testing.T) {
	tn := s.h.NewTenant(t, 100)
	_, err := s.hold(t, tn, 101, "req:big", time.Time{})
	s.mustErr(t, billing.ErrInsufficientFunds, err)
	s.balance(t, tn, 100, 0)
	// The failed ref was not consumed.
	s.mustHold(t, tn, 100, "req:big")
	s.balance(t, tn, 0, 100)
}

func (s suite) invalidRequests(t *testing.T) {
	tn := s.h.NewTenant(t, 1000)
	for _, req := range []billing.HoldRequest{
		{TenantID: tn, Amount: 0, Ref: "r"},
		{TenantID: tn, Amount: -5, Ref: "r"},
		{TenantID: tn, Amount: 5, Ref: ""},
		{TenantID: "", Amount: 5, Ref: "r"},
	} {
		err := s.do(t, func(tx pgx.Tx) error { _, err := s.h.Ledger.Hold(t.Context(), tx, req); return err })
		s.mustErr(t, billing.ErrInvalidRequest, err)
	}
	hid := s.mustHold(t, tn, 500, "req:inv")
	s.mustErr(t, billing.ErrInvalidRequest, s.cap(t, hid, billing.Charge{Net: 10}, ""))
	s.mustErr(t, billing.ErrInvalidRequest, s.cap(t, hid, billing.Charge{}, "c"))
	s.mustErr(t, billing.ErrInvalidRequest, s.cap(t, hid, billing.Charge{Net: 20, VAT: -1}, "c"))
	s.mustErr(t, billing.ErrInvalidRequest, s.rel(t, hid, 0, "r"))
	s.mustErr(t, billing.ErrInvalidRequest, s.rel(t, hid, 10, ""))
	s.mustErr(t, billing.ErrInvalidRequest, s.relRem(t, hid, ""))
	s.mustErr(t, billing.ErrInvalidRequest, s.refundCall(t, tn, billing.Charge{}, "f"))
	s.mustErr(t, billing.ErrInvalidRequest, s.refundCall(t, tn, billing.Charge{Net: 5}, ""))
	s.mustErr(t, billing.ErrInvalidRequest, s.refundCall(t, "", billing.Charge{Net: 5}, "f"))
	s.balance(t, tn, 500, 500)
}

func (s suite) holdReplay(t *testing.T) {
	tn := s.h.NewTenant(t, 1000)
	exp := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	hid, err := s.hold(t, tn, 400, "req:replay", exp)
	if err != nil {
		t.Fatal(err)
	}
	// Identical replay → same id, nothing more reserved.
	again, err := s.hold(t, tn, 400, "req:replay", exp)
	if err != nil || again != hid {
		t.Fatalf("replay = %q, %v; want %q", again, err, hid)
	}
	s.balance(t, tn, 600, 400)
	// Replay with another ExpiresAt: original hold and ExpiresAt kept.
	again, err = s.hold(t, tn, 400, "req:replay", exp.Add(24*time.Hour))
	if err != nil || again != hid {
		t.Fatalf("replay with other ExpiresAt = %q, %v; want %q", again, err, hid)
	}
	if got := s.h.HoldExpiresAt(t, hid); !got.Equal(exp) {
		t.Fatalf("ExpiresAt after replay = %v, want the original %v", got, exp)
	}
	again, err = s.hold(t, tn, 400, "req:replay", time.Time{})
	if err != nil || again != hid || !s.h.HoldExpiresAt(t, hid).Equal(exp) {
		t.Fatalf("replay with zero ExpiresAt = %q, %v", again, err)
	}
	// Same ref, other amount → conflict.
	_, err = s.hold(t, tn, 401, "req:replay", exp)
	s.mustErr(t, billing.ErrRefConflict, err)
	s.balance(t, tn, 600, 400)
	// A replay succeeds even when funds are now short and the hold closed.
	s.mustHold(t, tn, 600, "req:drain")
	s.mustErr(t, nil, s.relRem(t, hid, "close"))
	again, err = s.hold(t, tn, 400, "req:replay", exp)
	if err != nil || again != hid {
		t.Fatalf("replay after close = %q, %v", again, err)
	}
	s.balance(t, tn, 400, 600)
}

func (s suite) release(t *testing.T) {
	tn := s.h.NewTenant(t, 1000)
	hid := s.mustHold(t, tn, 500, "req:rel")
	s.mustErr(t, nil, s.rel(t, hid, 200, "m1:release"))
	s.balance(t, tn, 700, 300)
	s.mustErr(t, nil, s.rel(t, hid, 200, "m1:release"))
	s.balance(t, tn, 700, 300)
	s.mustErr(t, billing.ErrRefConflict, s.rel(t, hid, 201, "m1:release"))
	s.mustErr(t, billing.ErrHoldExceeded, s.rel(t, hid, 301, "m2:release"))
	s.balance(t, tn, 700, 300)
	// Capture and Release refs are separate scopes: the same string works for both.
	s.mustErr(t, nil, s.cap(t, hid, billing.Charge{Net: 100}, "m1:release"))
	s.balance(t, tn, 700, 200)
	s.mustErr(t, nil, s.rel(t, hid, 200, "m3:release"))
	s.balance(t, tn, 900, 0)
	s.mustErr(t, billing.ErrHoldClosed, s.rel(t, hid, 1, "m4:release"))
	s.mustErr(t, nil, s.rel(t, hid, 200, "m1:release"))
}

func (s suite) releaseRemaining(t *testing.T) {
	tn := s.h.NewTenant(t, 1000)
	hid := s.mustHold(t, tn, 500, "req:rr")
	s.mustErr(t, nil, s.cap(t, hid, billing.Charge{Net: 120}, "m1:capture"))
	s.mustErr(t, nil, s.relRem(t, hid, "done"))
	s.balance(t, tn, 880, 0)
	s.mustErr(t, nil, s.relRem(t, hid, "done"))
	s.mustErr(t, nil, s.relRem(t, hid, "expiry"))
	s.balance(t, tn, 880, 0)
	s.mustErr(t, billing.ErrHoldClosed, s.cap(t, hid, billing.Charge{Net: 1}, "m2:capture"))
	s.mustErr(t, billing.ErrHoldClosed, s.rel(t, hid, 1, "m2:release"))
	// Replays of operations applied before the close still succeed.
	s.mustErr(t, nil, s.cap(t, hid, billing.Charge{Net: 120}, "m1:capture"))
	s.balance(t, tn, 880, 0)
}

func (s suite) fullSettlementCloses(t *testing.T) {
	tn := s.h.NewTenant(t, 300)
	hid := s.mustHold(t, tn, 300, "req:full")
	s.mustErr(t, nil, s.cap(t, hid, billing.Charge{Net: 200, VAT: 20}, "c1"))
	s.mustErr(t, nil, s.rel(t, hid, 80, "r1"))
	s.balance(t, tn, 80, 0)
	s.mustErr(t, billing.ErrHoldClosed, s.rel(t, hid, 1, "r2"))
	s.mustErr(t, nil, s.relRem(t, hid, "rr"))
	s.balance(t, tn, 80, 0)
}

func (s suite) unknownHold(t *testing.T) {
	s.mustErr(t, billing.ErrHoldNotFound, s.cap(t, unknownHold, billing.Charge{Net: 1}, "c"))
	s.mustErr(t, billing.ErrHoldNotFound, s.rel(t, unknownHold, 1, "r"))
	s.mustErr(t, billing.ErrHoldNotFound, s.relRem(t, unknownHold, "rr"))
}

func (s suite) checkOrder(t *testing.T) {
	// ErrInvalidRequest before ErrHoldNotFound.
	s.mustErr(t, billing.ErrInvalidRequest, s.cap(t, unknownHold, billing.Charge{}, "c"))
	s.mustErr(t, billing.ErrInvalidRequest, s.rel(t, unknownHold, 0, "r"))
	// A replayed ref (nil or conflict) before ErrHoldClosed and ErrHoldExceeded.
	tn := s.h.NewTenant(t, 100)
	hid := s.mustHold(t, tn, 100, "req:order")
	s.mustErr(t, nil, s.cap(t, hid, billing.Charge{Net: 100}, "all"))
	s.mustErr(t, billing.ErrRefConflict, s.cap(t, hid, billing.Charge{Net: 500}, "all"))
	s.mustErr(t, billing.ErrHoldClosed, s.cap(t, hid, billing.Charge{Net: 500}, "fresh"))
}

func (s suite) refund(t *testing.T) {
	tn := s.h.NewTenant(t, 1000)
	hid := s.mustHold(t, tn, 300, "req:ref")
	c := billing.Charge{Net: 200, VAT: 20, Levy: 80}
	s.mustErr(t, nil, s.cap(t, hid, c, "m1:capture"))
	s.balance(t, tn, 700, 0)
	s.mustErr(t, nil, s.refundCall(t, tn, billing.Charge{Net: 100, VAT: 10, Levy: 40}, "m1:refund"))
	s.balance(t, tn, 850, 0)
	s.mustErr(t, nil, s.refundCall(t, tn, billing.Charge{Net: 100, VAT: 10, Levy: 40}, "m1:refund"))
	s.balance(t, tn, 850, 0)
	s.mustErr(t, billing.ErrRefConflict, s.refundCall(t, tn, billing.Charge{Net: 100, VAT: 10, Levy: 41}, "m1:refund"))
	// Refund works without any open hold and is scoped per tenant.
	other := s.h.NewTenant(t, 0)
	s.mustErr(t, nil, s.refundCall(t, other, billing.Charge{Net: 5}, "m1:refund"))
	s.balance(t, other, 5, 0)
	s.balance(t, tn, 850, 0)
}

func (s suite) refScopes(t *testing.T) {
	a := s.h.NewTenant(t, 500)
	b := s.h.NewTenant(t, 500)
	ha := s.mustHold(t, a, 100, "same-ref")
	hb := s.mustHold(t, b, 200, "same-ref")
	if ha == hb {
		t.Fatal("hold refs must be scoped per tenant")
	}
	s.balance(t, a, 400, 100)
	s.balance(t, b, 300, 200)
	// Capture refs are scoped per hold.
	hc := s.mustHold(t, a, 100, "other-ref")
	s.mustErr(t, nil, s.cap(t, ha, billing.Charge{Net: 50}, "cap"))
	s.mustErr(t, nil, s.cap(t, hc, billing.Charge{Net: 60}, "cap"))
	s.balance(t, a, 300, 90)
}
