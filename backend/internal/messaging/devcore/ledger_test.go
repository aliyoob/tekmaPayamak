package devcore

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
)

// newPool returns a migrated test database with the devcore tables.
func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	if err := Setup(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestLedgerConformance(t *testing.T) {
	RunLedgerSuite(t, func(t *testing.T) LedgerEnv {
		pool := newPool(t)
		l := Ledger{}
		return LedgerEnv{Pool: pool, Ledger: l, Credit: func(ctx context.Context, tenantID string, amount money.Rial) error {
			return l.Credit(ctx, pool, tenantID, amount)
		}}
	})
}

func TestLedgerDevcoreExtras(t *testing.T) {
	pool := newPool(t)
	ctx := context.Background()
	l := Ledger{}
	tx := func(fn func(tx pgx.Tx) error) error { return db.WithTx(ctx, pool, fn) }

	t.Run("setup is idempotent and concurrent-safe", func(t *testing.T) {
		errs := make(chan error, 3)
		for range 3 {
			go func() { errs <- Setup(ctx, pool) }()
		}
		for range 3 {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
	})

	t.Run("totals track postings", func(t *testing.T) {
		tn := ids.NewString()
		if err := l.Credit(ctx, pool, tn, 5_000); err != nil {
			t.Fatal(err)
		}
		var h string
		c := billing.Charge{Net: 1_000, VAT: 100, Levy: 40}
		err := tx(func(tx pgx.Tx) error {
			var err error
			if h, err = l.Hold(ctx, tx, billing.HoldRequest{TenantID: tn, Amount: 3_000, Ref: "r"}); err != nil {
				return err
			}
			if err := l.Capture(ctx, tx, h, c, "m1"); err != nil {
				return err
			}
			if err := l.Capture(ctx, tx, h, c, "m2"); err != nil {
				return err
			}
			return l.Refund(ctx, tx, tn, c, "m1:refund")
		})
		if err != nil {
			t.Fatal(err)
		}
		got, err := l.Totals(ctx, pool, tn)
		if err != nil {
			t.Fatal(err)
		}
		want := Totals{Available: 2_000 + 1_140, Held: 3_000 - 2_280, Revenue: 1_000, VAT: 100, Levy: 40}
		if got != want {
			t.Fatalf("Totals = %+v, want %+v", got, want)
		}
		hs, err := l.HoldState(ctx, pool, h)
		if err != nil {
			t.Fatal(err)
		}
		if hs.Amount != 3_000 || hs.Captured != 2_280 || hs.Released != 0 || hs.Closed || hs.Remaining() != 720 || hs.TenantID != tn {
			t.Fatalf("HoldState = %+v", hs)
		}
		if _, err := l.HoldState(ctx, pool, ids.NewString()); !errors.Is(err, billing.ErrHoldNotFound) {
			t.Fatalf("HoldState unknown = %v", err)
		}
		if got, err := l.Totals(ctx, pool, ids.NewString()); err != nil || got != (Totals{}) {
			t.Fatalf("Totals unknown tenant = %+v, %v", got, err)
		}
	})

	t.Run("hold replay keeps the original ExpiresAt", func(t *testing.T) {
		tn := ids.NewString()
		if err := l.Credit(ctx, pool, tn, 1_000); err != nil {
			t.Fatal(err)
		}
		exp := time.Date(2030, 1, 2, 3, 4, 5, 6000, time.UTC)
		var first, second string
		if err := tx(func(tx pgx.Tx) (err error) {
			first, err = l.Hold(ctx, tx, billing.HoldRequest{TenantID: tn, Amount: 100, Ref: "r", ExpiresAt: exp})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := tx(func(tx pgx.Tx) (err error) {
			second, err = l.Hold(ctx, tx, billing.HoldRequest{TenantID: tn, Amount: 100, Ref: "r", ExpiresAt: exp.Add(48 * time.Hour)})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		hs, err := l.HoldState(ctx, pool, first)
		if err != nil {
			t.Fatal(err)
		}
		if second != first || !hs.ExpiresAt.Equal(exp) {
			t.Fatalf("replay = %s (first %s), ExpiresAt %v want %v", second, first, hs.ExpiresAt, exp)
		}
	})

	t.Run("expire holds", func(t *testing.T) {
		tn := ids.NewString()
		if err := l.Credit(ctx, pool, tn, 1_000); err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		var expired, future, forever string
		if err := tx(func(tx pgx.Tx) (err error) {
			if expired, err = l.Hold(ctx, tx, billing.HoldRequest{TenantID: tn, Amount: 300, Ref: "a", ExpiresAt: now.Add(-time.Minute)}); err != nil {
				return err
			}
			if future, err = l.Hold(ctx, tx, billing.HoldRequest{TenantID: tn, Amount: 200, Ref: "b", ExpiresAt: now.Add(time.Hour)}); err != nil {
				return err
			}
			forever, err = l.Hold(ctx, tx, billing.HoldRequest{TenantID: tn, Amount: 100, Ref: "c"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := tx(func(tx pgx.Tx) error {
			return l.Capture(ctx, tx, expired, billing.Charge{Net: 100}, "m")
		}); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := tx(func(tx pgx.Tx) (err error) {
			n, err = l.ExpireHolds(ctx, tx, now)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if n < 1 {
			t.Fatalf("ExpireHolds closed %d holds", n)
		}
		for id, closed := range map[string]bool{expired: true, future: false, forever: false} {
			hs, err := l.HoldState(ctx, pool, id)
			if err != nil {
				t.Fatal(err)
			}
			if hs.Closed != closed {
				t.Errorf("hold %s closed = %v, want %v", id, hs.Closed, closed)
			}
		}
		if err := tx(func(tx pgx.Tx) error {
			return l.Capture(ctx, tx, expired, billing.Charge{Net: 1}, "late")
		}); !errors.Is(err, billing.ErrHoldClosed) {
			t.Fatalf("Capture after expiry = %v, want ErrHoldClosed", err)
		}
		b, err := l.Balance(ctx, pool, tn)
		if err != nil {
			t.Fatal(err)
		}
		if b.Available != 1_000-100-200-100 || b.Held != 300 {
			t.Fatalf("balance after expiry = %+v", b)
		}
	})

	t.Run("credit validates", func(t *testing.T) {
		if err := l.Credit(ctx, pool, "", 5); !errors.Is(err, billing.ErrInvalidRequest) {
			t.Fatalf("Credit empty tenant = %v", err)
		}
		if err := l.Credit(ctx, pool, ids.NewString(), 0); !errors.Is(err, billing.ErrInvalidRequest) {
			t.Fatalf("Credit 0 = %v", err)
		}
	})
}
