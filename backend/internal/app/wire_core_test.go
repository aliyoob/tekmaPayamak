package app

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/platform/secretbox"
)

// TestWireCore checks that wireCore fills every core contract field and
// that the hold expiry job runs in a worker process.
func TestWireCore(t *testing.T) {
	a := workerTestApp(t, ProcessWorker, 45*time.Second)
	key, _ := secretbox.GenerateKey()
	box, err := secretbox.Parse("k1:"+key, "k1")
	if err != nil {
		t.Fatal(err)
	}
	a.Box = box
	ctx := context.Background()
	if err := a.wireCore(ctx); err != nil {
		t.Fatal(err)
	}
	if a.Ledger == nil || a.Pricer == nil || a.Tenants == nil || a.Lines == nil || a.Templates == nil ||
		a.ProviderAccounts == nil || a.Settings == nil {
		t.Fatal("wireCore left a contract field nil")
	}
	if len(a.periodic) != 3 {
		t.Fatalf("%d periodic jobs", len(a.periodic))
	}
	if _, ok := a.queues[jobs.QueueSync]; !ok {
		t.Fatal("sync queue not declared in the worker process")
	}
	st, err := a.Settings.Get(ctx, a.DB)
	if err != nil || st.DefaultMaxTPS != 50 {
		t.Fatalf("settings: %+v %v", st, err)
	}

	// An expired hold is released by core.hold_expiry (RunOnStart).
	l := a.Ledger.(*billing.PGLedger)
	tn := ids.NewString()
	var hold string
	if err := db.WithTx(ctx, a.DB, func(tx pgx.Tx) error {
		// wallets.tenant_id references tenants (cross-module FK).
		if _, err := tx.Exec(ctx, `INSERT INTO tenants (id, name, type, contact_mobile, created_at, updated_at)
			VALUES ($1, 'wire core', 'company', '989120000000', now(), now())`, tn); err != nil {
			return err
		}
		if _, err := l.Credit(ctx, tx, tn, billing.KindTopup, 100, "topup:x", ""); err != nil {
			return err
		}
		hold, err = l.Hold(ctx, tx, billing.HoldRequest{TenantID: tn, Amount: 60, Ref: "r", ExpiresAt: time.Now().Add(-time.Second)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.StartWorkers(ctx); err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	deadline := time.Now().Add(30 * time.Second)
	for {
		b, err := a.Ledger.Balance(ctx, a.DB, tn)
		if err != nil {
			t.Fatal(err)
		}
		if b.Available == 100 && b.Held == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("hold %s not expired by the job: %+v", hold, b)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
