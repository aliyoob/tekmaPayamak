package billing_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/messaging/devcore"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
)

// TestPGLedgerMessagingConformance runs messaging's ledger conformance
// suite (devcore.RunLedgerSuite: the ledger behaviour the messaging
// pipeline relies on — per-(hold, kind) ref scope, the Hold replay rule,
// auto-close on full settlement, ErrHoldClosed on a closed hold, the order
// of checks, refunds, rollback and no overdraft under concurrency) against
// the real PostgreSQL ledger, next to core's own billingtest suite, so the
// stand-in messaging was developed against and the ledger it runs on in
// every environment cannot disagree.
func TestPGLedgerMessagingConformance(t *testing.T) {
	devcore.RunLedgerSuite(t, func(t *testing.T) devcore.LedgerEnv {
		pool := dbtest.New(t)
		l := billing.NewLedger(clock.System{})
		t.Cleanup(func() { checkInvariants(t, pool) })
		return devcore.LedgerEnv{
			Pool:   pool,
			Ledger: l,
			// Credit is called before a tenant id is first used (and may be
			// called again for it): it makes sure the tenants row exists
			// (billing's tenant_id columns reference tenants), then posts an
			// approved top-up with a fresh ref.
			Credit: func(ctx context.Context, tenantID string, amount money.Rial) error {
				return db.WithTx(ctx, pool, func(tx pgx.Tx) error {
					if _, err := tx.Exec(ctx, `INSERT INTO tenants (id, name, type, contact_mobile, created_at, updated_at)
						VALUES ($1, $2, 'company', '989120000000', now(), now()) ON CONFLICT (id) DO NOTHING`,
						tenantID, "conformance "+tenantID); err != nil {
						return err
					}
					_, err := l.Credit(ctx, tx, tenantID, billing.KindTopup, amount, "topup:"+ids.NewString(), "conformance funds")
					return err
				})
			},
		}
	})
}
