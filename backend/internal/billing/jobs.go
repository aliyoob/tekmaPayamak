package billing

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
)

// HoldExpiryArgs is the periodic job that releases expired holds
// (ReleaseRemaining with ref "expiry"). Safe in any working process: it
// only touches the database, and rerunning it is harmless (refs are
// idempotent), so it does not need river.JobCompleteTx.
type HoldExpiryArgs struct{}

// Kind implements river.JobArgs.
func (HoldExpiryArgs) Kind() string { return "core.hold_expiry" }

// HoldExpiryWorker works HoldExpiryArgs.
type HoldExpiryWorker struct {
	river.WorkerDefaults[HoldExpiryArgs]
	Pool   *pgxpool.Pool
	Ledger *PGLedger
}

// Work releases up to 1000 expired holds per run.
func (w *HoldExpiryWorker) Work(ctx context.Context, _ *river.Job[HoldExpiryArgs]) error {
	_, err := w.Ledger.ExpireHolds(ctx, func(ctx context.Context) (pgx.Tx, error) { return w.Pool.Begin(ctx) }, w.Pool, 1000)
	return err
}

// Timeout bounds one run.
func (w *HoldExpiryWorker) Timeout(*river.Job[HoldExpiryArgs]) time.Duration { return 2 * time.Minute }

// ReceiptCleanupArgs deletes top-up receipts not attached within 24h.
type ReceiptCleanupArgs struct{}

// Kind implements river.JobArgs.
func (ReceiptCleanupArgs) Kind() string { return "core.receipt_cleanup" }

// ReceiptCleanupWorker works ReceiptCleanupArgs.
type ReceiptCleanupWorker struct {
	river.WorkerDefaults[ReceiptCleanupArgs]
	Wallet *Wallet
}

// Work deletes stale receipts.
func (w *ReceiptCleanupWorker) Work(ctx context.Context, _ *river.Job[ReceiptCleanupArgs]) error {
	_, err := w.Wallet.DeleteStaleReceipts(ctx, 24*time.Hour)
	return err
}
