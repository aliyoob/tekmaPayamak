package devcore

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
)

// LedgerEnv is what RunLedgerSuite needs from an implementation: the pool
// its tables live in (a fully migrated database), the ledger, and a way to
// fund a tenant. For every tenant id the suite uses it first inserts a
// tenants row (the real ledger's tables reference tenants), then calls
// Credit once; amount is always > 0.
type LedgerEnv struct {
	Pool   *pgxpool.Pool
	Ledger billing.Ledger
	Credit func(ctx context.Context, tenantID string, amount money.Rial) error
}

// RunLedgerSuite runs the billing.Ledger conformance tests (the contract in
// internal/billing/contract.go: ref idempotency per scope, the Hold replay
// rule, hold lifecycle and check order, refunds, transactional behaviour,
// no overdraft under concurrency) against the environment newEnv returns.
// newEnv is called once; every subtest uses fresh tenant ids (UUIDv7
// strings). Messaging's devcore.Ledger runs it, and so does core's
// billing.PGLedger (internal/billing/devcore_suite_test.go).
func RunLedgerSuite(t *testing.T, newEnv func(t *testing.T) LedgerEnv) {
	t.Helper()
	env := newEnv(t)
	s := &ledgerSuite{env: env}

	t.Run("hold reserves funds", s.holdReserves)
	t.Run("hold insufficient funds", s.holdInsufficient)
	t.Run("hold invalid request", s.holdInvalid)
	t.Run("hold replay", s.holdReplay)
	t.Run("capture", s.capture)
	t.Run("release", s.release)
	t.Run("ref scope is hold and kind", s.refScope)
	t.Run("invalid hold operations", s.invalidOps)
	t.Run("exceeded", s.exceeded)
	t.Run("auto close on full settlement", s.autoClose)
	t.Run("release remaining", s.releaseRemaining)
	t.Run("refund", s.refund)
	t.Run("rollback undoes posting", s.rollback)
	t.Run("concurrent holds never overdraw", s.concurrentHolds)
}

type ledgerSuite struct{ env LedgerEnv }

func (s *ledgerSuite) tenant(t *testing.T, funds money.Rial) string {
	t.Helper()
	id := ids.NewString()
	// A tenants row first: the real ledger's tables reference it.
	if err := shadowTenant(context.Background(), s.env.Pool, id, "ledger suite"); err != nil {
		t.Fatal(err)
	}
	if err := s.env.Credit(context.Background(), id, funds); err != nil {
		t.Fatalf("credit: %v", err)
	}
	return id
}

// tx runs fn in its own transaction (rolled back when fn fails).
func (s *ledgerSuite) tx(fn func(tx pgx.Tx) error) error {
	return db.WithTx(context.Background(), s.env.Pool, fn)
}

func (s *ledgerSuite) hold(req billing.HoldRequest) (id string, err error) {
	err = s.tx(func(tx pgx.Tx) error {
		id, err = s.env.Ledger.Hold(context.Background(), tx, req)
		return err
	})
	return id, err
}

func (s *ledgerSuite) mustHold(t *testing.T, tenantID string, amount money.Rial, ref string) string {
	t.Helper()
	id, err := s.hold(billing.HoldRequest{TenantID: tenantID, Amount: amount, Ref: ref})
	if err != nil {
		t.Fatalf("Hold(%s, %d) = %v", ref, amount, err)
	}
	return id
}

func (s *ledgerSuite) capture(t *testing.T) {
	tn := s.tenant(t, 10_000)
	h := s.mustHold(t, tn, 5_000, "req-1")
	c := billing.Charge{Net: 1000, VAT: 100, Levy: 40}
	if err := s.captureOp(h, c, "msg-1"); err != nil {
		t.Fatalf("Capture = %v", err)
	}
	s.wantBalance(t, tn, 5_000, 5_000-1_140)
	// Replay with the same split: no-op.
	if err := s.captureOp(h, c, "msg-1"); err != nil {
		t.Fatalf("Capture replay = %v", err)
	}
	s.wantBalance(t, tn, 5_000, 5_000-1_140)
	// Same ref, same gross, different split: conflict.
	if err := s.captureOp(h, billing.Charge{Net: 1040, VAT: 100}, "msg-1"); !errors.Is(err, billing.ErrRefConflict) {
		t.Fatalf("Capture conflicting split = %v, want ErrRefConflict", err)
	}
	if err := s.captureOp(h, billing.Charge{Net: 2000}, "msg-1"); !errors.Is(err, billing.ErrRefConflict) {
		t.Fatalf("Capture conflicting amount = %v, want ErrRefConflict", err)
	}
	// Levy-only and VAT-free charges are fine.
	if err := s.captureOp(h, billing.Charge{Levy: 40}, "msg-2"); err != nil {
		t.Fatalf("Capture levy only = %v", err)
	}
	s.wantBalance(t, tn, 5_000, 5_000-1_180)
}

func (s *ledgerSuite) captureOp(holdID string, c billing.Charge, ref string) error {
	return s.tx(func(tx pgx.Tx) error { return s.env.Ledger.Capture(context.Background(), tx, holdID, c, ref) })
}

func (s *ledgerSuite) releaseOp(holdID string, amount money.Rial, ref string) error {
	return s.tx(func(tx pgx.Tx) error { return s.env.Ledger.Release(context.Background(), tx, holdID, amount, ref) })
}

func (s *ledgerSuite) releaseRemainingOp(holdID, ref string) error {
	return s.tx(func(tx pgx.Tx) error { return s.env.Ledger.ReleaseRemaining(context.Background(), tx, holdID, ref) })
}

func (s *ledgerSuite) refundOp(tenantID string, c billing.Charge, ref string) error {
	return s.tx(func(tx pgx.Tx) error { return s.env.Ledger.Refund(context.Background(), tx, tenantID, c, ref) })
}

func (s *ledgerSuite) wantBalance(t *testing.T, tenantID string, available, held money.Rial) {
	t.Helper()
	b, err := s.env.Ledger.Balance(context.Background(), s.env.Pool, tenantID)
	if err != nil {
		t.Fatalf("Balance = %v", err)
	}
	if b.Available != available || b.Held != held {
		t.Fatalf("balance = available %d held %d, want available %d held %d", b.Available, b.Held, available, held)
	}
}

func (s *ledgerSuite) holdReserves(t *testing.T) {
	tn := s.tenant(t, 1_000)
	s.wantBalance(t, tn, 1_000, 0)
	s.mustHold(t, tn, 300, "a")
	s.wantBalance(t, tn, 700, 300)
	s.mustHold(t, tn, 700, "b") // exactly the rest
	s.wantBalance(t, tn, 0, 1_000)
}

func (s *ledgerSuite) holdInsufficient(t *testing.T) {
	tn := s.tenant(t, 100)
	if _, err := s.hold(billing.HoldRequest{TenantID: tn, Amount: 101, Ref: "big"}); !errors.Is(err, billing.ErrInsufficientFunds) {
		t.Fatalf("Hold over available = %v, want ErrInsufficientFunds", err)
	}
	s.wantBalance(t, tn, 100, 0)
	// All or nothing: the failed ref is unused and can be retried later.
	if err := s.env.Credit(context.Background(), tn, 1); err != nil {
		t.Fatal(err)
	}
	s.mustHold(t, tn, 101, "big")
	s.wantBalance(t, tn, 0, 101)
}

func (s *ledgerSuite) holdInvalid(t *testing.T) {
	tn := s.tenant(t, 1_000)
	for name, req := range map[string]billing.HoldRequest{
		"zero amount":     {TenantID: tn, Amount: 0, Ref: "x"},
		"negative amount": {TenantID: tn, Amount: -5, Ref: "x"},
		"empty tenant":    {TenantID: "", Amount: 5, Ref: "x"},
		"empty ref":       {TenantID: tn, Amount: 5, Ref: ""},
		"ref too long":    {TenantID: tn, Amount: 5, Ref: strings.Repeat("r", 201)},
	} {
		if _, err := s.hold(req); !errors.Is(err, billing.ErrInvalidRequest) {
			t.Errorf("%s: Hold = %v, want ErrInvalidRequest", name, err)
		}
	}
	s.mustHold(t, tn, 5, strings.Repeat("r", 200)) // 200 bytes is allowed
	s.wantBalance(t, tn, 995, 5)
}

func (s *ledgerSuite) holdReplay(t *testing.T) {
	tn := s.tenant(t, 1_000)
	exp := time.Now().Add(time.Hour).UTC().Truncate(time.Microsecond)
	id, err := s.hold(billing.HoldRequest{TenantID: tn, Amount: 400, Ref: "req", ExpiresAt: exp})
	if err != nil {
		t.Fatal(err)
	}
	// Same tenant + amount: the original hold, nothing reserved twice,
	// whatever ExpiresAt the retry computed.
	for _, e := range []time.Time{exp, exp.Add(time.Hour), {}} {
		got, err := s.hold(billing.HoldRequest{TenantID: tn, Amount: 400, Ref: "req", ExpiresAt: e})
		if err != nil || got != id {
			t.Fatalf("Hold replay (ExpiresAt %v) = %q, %v; want %q", e, got, err, id)
		}
	}
	s.wantBalance(t, tn, 600, 400)
	// Different amount: conflict.
	if _, err := s.hold(billing.HoldRequest{TenantID: tn, Amount: 401, Ref: "req"}); !errors.Is(err, billing.ErrRefConflict) {
		t.Fatalf("Hold conflicting amount = %v, want ErrRefConflict", err)
	}
	// A replay succeeds even when the wallet could not fund a new hold.
	s.mustHold(t, tn, 600, "rest")
	if got, err := s.hold(billing.HoldRequest{TenantID: tn, Amount: 400, Ref: "req"}); err != nil || got != id {
		t.Fatalf("Hold replay with empty wallet = %q, %v; want %q", got, err, id)
	}
	// The ref is scoped per tenant: another tenant gets its own hold.
	other := s.tenant(t, 1_000)
	got, err := s.hold(billing.HoldRequest{TenantID: other, Amount: 400, Ref: "req"})
	if err != nil || got == id {
		t.Fatalf("Hold same ref other tenant = %q, %v; want a new hold", got, err)
	}
	s.wantBalance(t, other, 600, 400)
	// A replay that stays the same after a settlement still returns the id.
	if err := s.releaseRemainingOp(id, "close"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.hold(billing.HoldRequest{TenantID: tn, Amount: 400, Ref: "req"}); err != nil || got != id {
		t.Fatalf("Hold replay of a closed hold = %q, %v; want %q", got, err, id)
	}
	s.wantBalance(t, tn, 400, 600)
}

func (s *ledgerSuite) release(t *testing.T) {
	tn := s.tenant(t, 1_000)
	h := s.mustHold(t, tn, 600, "req")
	if err := s.releaseOp(h, 200, "msg-1"); err != nil {
		t.Fatalf("Release = %v", err)
	}
	s.wantBalance(t, tn, 600, 400)
	if err := s.releaseOp(h, 200, "msg-1"); err != nil {
		t.Fatalf("Release replay = %v", err)
	}
	s.wantBalance(t, tn, 600, 400)
	if err := s.releaseOp(h, 201, "msg-1"); !errors.Is(err, billing.ErrRefConflict) {
		t.Fatalf("Release conflicting amount = %v, want ErrRefConflict", err)
	}
	if err := s.releaseOp(h, 0, "msg-2"); !errors.Is(err, billing.ErrInvalidRequest) {
		t.Fatalf("Release 0 = %v, want ErrInvalidRequest", err)
	}
	if err := s.releaseOp(h, -1, "msg-2"); !errors.Is(err, billing.ErrInvalidRequest) {
		t.Fatalf("Release -1 = %v, want ErrInvalidRequest", err)
	}
}

func (s *ledgerSuite) refScope(t *testing.T) {
	tn := s.tenant(t, 2_000)
	h1 := s.mustHold(t, tn, 1_000, "r1")
	h2 := s.mustHold(t, tn, 1_000, "r2")
	// One ref, used once per kind on one hold, and again on another hold.
	if err := s.captureOp(h1, billing.Charge{Net: 300}, "msg"); err != nil {
		t.Fatal(err)
	}
	if err := s.releaseOp(h1, 300, "msg"); err != nil {
		t.Fatalf("Release with a ref Capture used = %v", err)
	}
	if err := s.captureOp(h2, billing.Charge{Net: 500}, "msg"); err != nil {
		t.Fatalf("Capture with a ref used on another hold = %v", err)
	}
	if err := s.releaseRemainingOp(h1, "msg"); err != nil {
		t.Fatalf("ReleaseRemaining with a ref Capture/Release used = %v", err)
	}
	s.wantBalance(t, tn, 0+300+400, 500)
}

func (s *ledgerSuite) invalidOps(t *testing.T) {
	tn := s.tenant(t, 1_000)
	h := s.mustHold(t, tn, 500, "req")
	unknown := ids.NewString()
	c := billing.Charge{Net: 10}
	// ErrInvalidRequest is checked before the hold is looked up.
	if err := s.captureOp(unknown, c, ""); !errors.Is(err, billing.ErrInvalidRequest) {
		t.Errorf("Capture unknown hold, empty ref = %v, want ErrInvalidRequest", err)
	}
	if err := s.captureOp(unknown, billing.Charge{}, "x"); !errors.Is(err, billing.ErrInvalidRequest) {
		t.Errorf("Capture unknown hold, zero charge = %v, want ErrInvalidRequest", err)
	}
	if err := s.captureOp(h, billing.Charge{Net: 50, VAT: -1}, "x"); !errors.Is(err, billing.ErrInvalidRequest) {
		t.Errorf("Capture negative component = %v, want ErrInvalidRequest", err)
	}
	if err := s.captureOp(h, c, strings.Repeat("r", 201)); !errors.Is(err, billing.ErrInvalidRequest) {
		t.Errorf("Capture long ref = %v, want ErrInvalidRequest", err)
	}
	if err := s.releaseRemainingOp(h, ""); !errors.Is(err, billing.ErrInvalidRequest) {
		t.Errorf("ReleaseRemaining empty ref = %v, want ErrInvalidRequest", err)
	}
	for _, id := range []string{unknown, "not-a-hold-id"} {
		if err := s.captureOp(id, c, "x"); !errors.Is(err, billing.ErrHoldNotFound) {
			t.Errorf("Capture(%q) = %v, want ErrHoldNotFound", id, err)
		}
		if err := s.releaseOp(id, 10, "x"); !errors.Is(err, billing.ErrHoldNotFound) {
			t.Errorf("Release(%q) = %v, want ErrHoldNotFound", id, err)
		}
		if err := s.releaseRemainingOp(id, "x"); !errors.Is(err, billing.ErrHoldNotFound) {
			t.Errorf("ReleaseRemaining(%q) = %v, want ErrHoldNotFound", id, err)
		}
	}
	if err := s.refundOp(tn, c, ""); !errors.Is(err, billing.ErrInvalidRequest) {
		t.Errorf("Refund empty ref = %v, want ErrInvalidRequest", err)
	}
	if err := s.refundOp("", c, "x"); !errors.Is(err, billing.ErrInvalidRequest) {
		t.Errorf("Refund empty tenant = %v, want ErrInvalidRequest", err)
	}
	if err := s.refundOp(tn, billing.Charge{Net: 10, Levy: -1}, "x"); !errors.Is(err, billing.ErrInvalidRequest) {
		t.Errorf("Refund negative component = %v, want ErrInvalidRequest", err)
	}
	if err := s.refundOp(tn, billing.Charge{}, "x"); !errors.Is(err, billing.ErrInvalidRequest) {
		t.Errorf("Refund zero = %v, want ErrInvalidRequest", err)
	}
	s.wantBalance(t, tn, 500, 500)
}

func (s *ledgerSuite) exceeded(t *testing.T) {
	tn := s.tenant(t, 1_000)
	h := s.mustHold(t, tn, 500, "req")
	if err := s.captureOp(h, billing.Charge{Net: 400, VAT: 101}, "c1"); !errors.Is(err, billing.ErrHoldExceeded) {
		t.Fatalf("Capture over hold = %v, want ErrHoldExceeded", err)
	}
	if err := s.captureOp(h, billing.Charge{Net: 300}, "c1"); err != nil {
		t.Fatal(err)
	}
	if err := s.releaseOp(h, 201, "r1"); !errors.Is(err, billing.ErrHoldExceeded) {
		t.Fatalf("Release over remaining = %v, want ErrHoldExceeded", err)
	}
	// Nothing was posted by the failed calls.
	s.wantBalance(t, tn, 500, 200)
	// The refs of failed calls stay unused.
	if err := s.releaseOp(h, 100, "r1"); err != nil {
		t.Fatalf("Release reusing a failed ref = %v", err)
	}
	s.wantBalance(t, tn, 600, 100)
}

func (s *ledgerSuite) autoClose(t *testing.T) {
	tn := s.tenant(t, 1_000)
	h := s.mustHold(t, tn, 500, "req")
	if err := s.captureOp(h, billing.Charge{Net: 300}, "c1"); err != nil {
		t.Fatal(err)
	}
	if err := s.releaseOp(h, 200, "r1"); err != nil {
		t.Fatal(err)
	}
	s.wantBalance(t, tn, 700, 0)
	// Closed by full settlement.
	if err := s.captureOp(h, billing.Charge{Net: 1}, "c2"); !errors.Is(err, billing.ErrHoldClosed) {
		t.Fatalf("Capture on closed hold = %v, want ErrHoldClosed", err)
	}
	if err := s.releaseOp(h, 1, "r2"); !errors.Is(err, billing.ErrHoldClosed) {
		t.Fatalf("Release on closed hold = %v, want ErrHoldClosed", err)
	}
	// Closed is checked before exceeded.
	if err := s.captureOp(h, billing.Charge{Net: 10_000}, "c3"); !errors.Is(err, billing.ErrHoldClosed) {
		t.Fatalf("oversized Capture on closed hold = %v, want ErrHoldClosed", err)
	}
	// Replays of applied refs still return their original nil...
	if err := s.captureOp(h, billing.Charge{Net: 300}, "c1"); err != nil {
		t.Fatalf("Capture replay on closed hold = %v", err)
	}
	if err := s.releaseOp(h, 200, "r1"); err != nil {
		t.Fatalf("Release replay on closed hold = %v", err)
	}
	// ...and a conflicting replay is still a conflict (checked before closed).
	if err := s.releaseOp(h, 199, "r1"); !errors.Is(err, billing.ErrRefConflict) {
		t.Fatalf("conflicting Release replay on closed hold = %v, want ErrRefConflict", err)
	}
	// ReleaseRemaining on a closed hold is a no-op.
	if err := s.releaseRemainingOp(h, "rr"); err != nil {
		t.Fatalf("ReleaseRemaining on closed hold = %v", err)
	}
	s.wantBalance(t, tn, 700, 0)
}

func (s *ledgerSuite) releaseRemaining(t *testing.T) {
	tn := s.tenant(t, 1_000)
	h := s.mustHold(t, tn, 800, "req")
	if err := s.captureOp(h, billing.Charge{Net: 250, VAT: 25, Levy: 25}, "c1"); err != nil {
		t.Fatal(err)
	}
	if err := s.releaseRemainingOp(h, "done"); err != nil {
		t.Fatalf("ReleaseRemaining = %v", err)
	}
	s.wantBalance(t, tn, 700, 0)
	if err := s.releaseRemainingOp(h, "done"); err != nil {
		t.Fatalf("ReleaseRemaining replay = %v", err)
	}
	if err := s.releaseRemainingOp(h, "again"); err != nil {
		t.Fatalf("ReleaseRemaining new ref on closed hold = %v", err)
	}
	if err := s.captureOp(h, billing.Charge{Net: 1}, "c2"); !errors.Is(err, billing.ErrHoldClosed) {
		t.Fatalf("Capture after ReleaseRemaining = %v, want ErrHoldClosed", err)
	}
	s.wantBalance(t, tn, 700, 0)
	// A hold nothing was taken from returns everything.
	h2 := s.mustHold(t, tn, 700, "req2")
	if err := s.releaseRemainingOp(h2, "done"); err != nil {
		t.Fatal(err)
	}
	s.wantBalance(t, tn, 700, 0)
}

func (s *ledgerSuite) refund(t *testing.T) {
	tn := s.tenant(t, 1_000)
	h := s.mustHold(t, tn, 1_000, "req")
	c := billing.Charge{Net: 500, VAT: 50, Levy: 40}
	if err := s.captureOp(h, c, "m1"); err != nil {
		t.Fatal(err)
	}
	s.wantBalance(t, tn, 0, 410)
	if err := s.refundOp(tn, c, "m1:refund"); err != nil {
		t.Fatalf("Refund = %v", err)
	}
	s.wantBalance(t, tn, 590, 410)
	if err := s.refundOp(tn, c, "m1:refund"); err != nil {
		t.Fatalf("Refund replay = %v", err)
	}
	s.wantBalance(t, tn, 590, 410)
	if err := s.refundOp(tn, billing.Charge{Net: 550, Levy: 40}, "m1:refund"); !errors.Is(err, billing.ErrRefConflict) {
		t.Fatalf("Refund conflicting split = %v, want ErrRefConflict", err)
	}
	// Works after the hold closed too.
	if err := s.releaseRemainingOp(h, "close"); err != nil {
		t.Fatal(err)
	}
	if err := s.refundOp(tn, billing.Charge{Net: 10}, "late"); err != nil {
		t.Fatalf("Refund after hold closed = %v", err)
	}
	s.wantBalance(t, tn, 1_010, 0)
	// The refund ref scope is the tenant.
	other := s.tenant(t, 1)
	if err := s.refundOp(other, c, "m1:refund"); err != nil {
		t.Fatalf("Refund same ref other tenant = %v", err)
	}
	s.wantBalance(t, other, 591, 0)
}

func (s *ledgerSuite) rollback(t *testing.T) {
	tn := s.tenant(t, 1_000)
	ctx := context.Background()
	boom := errors.New("rollback")
	err := s.tx(func(tx pgx.Tx) error {
		if _, err := s.env.Ledger.Hold(ctx, tx, billing.HoldRequest{TenantID: tn, Amount: 300, Ref: "req"}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("tx = %v", err)
	}
	s.wantBalance(t, tn, 1_000, 0)
	// The same ref applies afresh after a rollback, even with new arguments.
	h := s.mustHold(t, tn, 400, "req")
	s.wantBalance(t, tn, 600, 400)

	err = s.tx(func(tx pgx.Tx) error {
		if err := s.env.Ledger.Capture(ctx, tx, h, billing.Charge{Net: 100}, "m1"); err != nil {
			return err
		}
		if err := s.env.Ledger.Release(ctx, tx, h, 100, "m2"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("tx = %v", err)
	}
	s.wantBalance(t, tn, 600, 400)
	if err := s.captureOp(h, billing.Charge{Net: 200}, "m1"); err != nil {
		t.Fatalf("Capture with a rolled-back ref = %v", err)
	}
	s.wantBalance(t, tn, 600, 200)
}

func (s *ledgerSuite) concurrentHolds(t *testing.T) {
	tn := s.tenant(t, 1_000)
	const workers = 10
	var (
		wg           sync.WaitGroup
		mu           sync.Mutex
		ok, refused  int
		unexpected   []error
		start        = make(chan struct{})
		holdAmount   = money.Rial(150)
		expectedHold = 6 // floor(1000 / 150)
	)
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := s.hold(billing.HoldRequest{TenantID: tn, Amount: holdAmount, Ref: "c-" + string(rune('a'+i))})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, billing.ErrInsufficientFunds):
				refused++
			default:
				unexpected = append(unexpected, err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if len(unexpected) > 0 {
		t.Fatalf("unexpected errors: %v", unexpected)
	}
	if ok != expectedHold || refused != workers-expectedHold {
		t.Fatalf("holds ok=%d refused=%d, want %d/%d", ok, refused, expectedHold, workers-expectedHold)
	}
	s.wantBalance(t, tn, 1_000-money.Rial(expectedHold)*holdAmount, money.Rial(expectedHold)*holdAmount)
}
