package billing_test

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/billing/billingtest"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/tenant"
)

// newTenantRow inserts a minimal tenants row: billing's tenant_id columns
// reference tenants (cross-module foreign keys).
func newTenantRow(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	id := ids.NewString()
	if _, err := pool.Exec(t.Context(), `INSERT INTO tenants (id, name, type, contact_mobile, created_at, updated_at)
		VALUES ($1, $2, 'company', '989120000000', now(), now())`, id, "tenant "+id); err != nil {
		t.Fatal(err)
	}
	return id
}

// newAccountRow inserts a minimal provider_accounts row (provider_costs
// references it).
func newAccountRow(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	id := ids.NewString()
	if _, err := pool.Exec(t.Context(), `INSERT INTO provider_accounts (id, kind, name, status, config, config_updated_at, created_at, updated_at)
		VALUES ($1, 'fake', $2, 'active', '{"kind":"fake"}', now(), now(), now())`, id, "account "+id); err != nil {
		t.Fatal(err)
	}
	return id
}

func fund(t *testing.T, pool *pgxpool.Pool, l *billing.PGLedger, funds money.Rial) string {
	t.Helper()
	tn := newTenantRow(t, pool)
	if funds == 0 {
		return tn
	}
	err := db.WithTx(t.Context(), pool, func(tx pgx.Tx) error {
		_, err := l.Credit(t.Context(), tx, tn, billing.KindTopup, funds, "topup:"+ids.NewString(), "test funds")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return tn
}

func TestPGLedgerConformance(t *testing.T) {
	pool := dbtest.New(t)
	l := billing.NewLedger(clock.System{})
	billingtest.Run(t, billingtest.Harness{
		Ledger:    l,
		NewTenant: func(t *testing.T, funds money.Rial) string { return fund(t, pool, l, funds) },
		Do: func(t *testing.T, fn func(pgx.Tx) error) error {
			return db.WithTx(t.Context(), pool, fn)
		},
		HoldExpiresAt: func(t *testing.T, holdID string) time.Time {
			var exp *time.Time
			if err := pool.QueryRow(t.Context(), `SELECT expires_at FROM holds WHERE id = $1`, holdID).Scan(&exp); err != nil {
				t.Fatal(err)
			}
			if exp == nil {
				return time.Time{}
			}
			return exp.UTC()
		},
	})
	checkInvariants(t, pool)
}

// checkInvariants verifies the double-entry rules over everything posted.
func checkInvariants(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	var unbalanced int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT transaction_id FROM ledger_entries GROUP BY transaction_id
		HAVING sum(amount) <> 0) x`).Scan(&unbalanced); err != nil {
		t.Fatal(err)
	}
	if unbalanced != 0 {
		t.Errorf("%d unbalanced transactions", unbalanced)
	}
	var mismatched int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM wallets w WHERE
		w.available <> coalesce((SELECT sum(amount) FROM ledger_entries e WHERE e.tenant_id = w.tenant_id AND e.account = 'wallet_available'), 0)
		OR w.held <> coalesce((SELECT sum(amount) FROM ledger_entries e WHERE e.tenant_id = w.tenant_id AND e.account = 'wallet_held'), 0)
		OR w.held <> coalesce((SELECT sum(amount - captured - released) FROM holds h WHERE h.tenant_id = w.tenant_id AND h.status = 'open'), 0)`).
		Scan(&mismatched); err != nil {
		t.Fatal(err)
	}
	if mismatched != 0 {
		t.Errorf("%d wallets disagree with their ledger entries or holds", mismatched)
	}
}

func TestLedgerConcurrencyAndRollback(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	l := billing.NewLedger(clock.System{})
	tn := fund(t, pool, l, 1000)

	// 20 concurrent holds of 100 on a wallet of 1000: exactly 10 succeed.
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, short := 0, 0
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
				_, err := l.Hold(ctx, tx, billing.HoldRequest{TenantID: tn, Amount: 100, Ref: "c:" + string(rune('a'+i))})
				return err
			})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, billing.ErrInsufficientFunds):
				short++
			default:
				t.Errorf("hold: %v", err)
			}
		}()
	}
	wg.Wait()
	if ok != 10 || short != 10 {
		t.Fatalf("ok=%d short=%d", ok, short)
	}
	b, _ := l.Balance(ctx, pool, tn)
	if b.Available != 0 || b.Held != 1000 {
		t.Fatalf("balance %+v", b)
	}
	// Concurrent replays of one ref create one hold.
	tn2 := fund(t, pool, l, 500)
	idsSeen := make(chan string, 10)
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
				id, err := l.Hold(ctx, tx, billing.HoldRequest{TenantID: tn2, Amount: 50, Ref: "same"})
				if err == nil {
					idsSeen <- id
				}
				return err
			})
		}()
	}
	wg.Wait()
	close(idsSeen)
	first := ""
	for id := range idsSeen {
		if first == "" {
			first = id
		}
		if id != first {
			t.Fatal("concurrent replays created different holds")
		}
	}
	if b, _ := l.Balance(ctx, pool, tn2); b.Held != 50 {
		t.Fatalf("held %d", b.Held)
	}
	// A rolled-back transaction leaves nothing; the ref can be applied again.
	_ = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if _, err := l.Hold(ctx, tx, billing.HoldRequest{TenantID: tn2, Amount: 10, Ref: "rb"}); err != nil {
			return err
		}
		return errors.New("rollback")
	})
	if b, _ := l.Balance(ctx, pool, tn2); b.Held != 50 {
		t.Fatalf("rollback leaked: %+v", b)
	}
	// Admin postings: replay returns the same transaction; debits never overdraw.
	var tx1, tx2 string
	_ = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		tx1, _ = l.Credit(ctx, tx, tn2, billing.KindAdjustment, 25, "adjustment:x", "goodwill")
		tx2, _ = l.Credit(ctx, tx, tn2, billing.KindAdjustment, 25, "adjustment:x", "goodwill")
		return nil
	})
	if tx1 == "" || tx1 != tx2 {
		t.Fatalf("credit replay: %q %q", tx1, tx2)
	}
	err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := l.Debit(ctx, tx, tn2, 10_000, "adjustment:y", "too much")
		return err
	})
	if !errors.Is(err, billing.ErrInsufficientFunds) {
		t.Fatalf("overdraw: %v", err)
	}
	// Ledger rows are append-only.
	if _, err := pool.Exec(ctx, `UPDATE ledger_entries SET amount = amount + 1`); err == nil {
		t.Fatal("ledger_entries accepted an update")
	}
	// The database refuses an unbalanced transaction at commit.
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		id := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO ledger_transactions (id, tenant_id, kind, created_at) VALUES ($1, $2, 'adjustment', now())`, id, tn2); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO ledger_entries (id, transaction_id, tenant_id, account, amount, created_at)
			VALUES ($1, $2, $3, 'revenue', 5, now())`, ids.New(), id, tn2)
		return err
	})
	if err == nil {
		t.Fatal("unbalanced transaction committed")
	}
	checkInvariants(t, pool)
}

func TestHoldExpiry(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	clk := clock.NewFake(time.Now().UTC())
	l := billing.NewLedger(clk)
	tn := fund(t, pool, l, 1000)
	var expiring, forever string
	_ = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		expiring, _ = l.Hold(ctx, tx, billing.HoldRequest{TenantID: tn, Amount: 300, Ref: "e", ExpiresAt: clk.Now().Add(time.Minute)})
		forever, _ = l.Hold(ctx, tx, billing.HoldRequest{TenantID: tn, Amount: 200, Ref: "f"})
		return nil
	})
	_ = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return l.Capture(ctx, tx, expiring, billing.Charge{Net: 100}, "c")
	})
	if n, err := l.ExpireHolds(ctx, pool.Begin, pool, 100); err != nil || n != 0 {
		t.Fatalf("early expiry: %d %v", n, err)
	}
	clk.Advance(2 * time.Minute)
	if n, err := l.ExpireHolds(ctx, pool.Begin, pool, 100); err != nil || n != 1 {
		t.Fatalf("expiry: %d %v", n, err)
	}
	b, _ := l.Balance(ctx, pool, tn)
	if b.Available != 700 || b.Held != 200 {
		t.Fatalf("after expiry %+v", b)
	}
	err := db.WithTx(ctx, pool, func(tx pgx.Tx) error { return l.Capture(ctx, tx, expiring, billing.Charge{Net: 1}, "late") })
	if !errors.Is(err, billing.ErrHoldClosed) {
		t.Fatalf("capture after expiry: %v", err)
	}
	_ = forever
	checkInvariants(t, pool)
}

// fixedTenant is a tenant.Directory with one tenant.
type fixedTenant struct{ t tenant.Tenant }

func (f fixedTenant) Get(_ context.Context, _ db.Querier, id string) (tenant.Tenant, error) {
	if id != f.t.ID {
		return tenant.Tenant{}, tenant.ErrNotFound
	}
	return f.t, nil
}
func (fixedTenant) AuthenticateAPIKey(context.Context, string, netip.Addr) (tenant.APIKeyPrincipal, error) {
	return tenant.APIKeyPrincipal{}, tenant.ErrInvalidAPIKey
}
