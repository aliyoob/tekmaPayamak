package provideraccounts

import (
	"context"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"tekmapayamak/internal/providers"
)

// BalanceSyncArgs reads every active account's upstream credit
// (providers.AccountInspector / AccountSummarizer) and records it
// (RecordBalance → provider_balance_snapshots). It runs where HTTP
// adapters live (jobs.QueueSync, worked by cmd/worker).
type BalanceSyncArgs struct{}

// Kind implements river.JobArgs.
func (BalanceSyncArgs) Kind() string { return "core.provider_balance_sync" }

// BalanceSyncWorker works BalanceSyncArgs.
type BalanceSyncWorker struct {
	river.WorkerDefaults[BalanceSyncArgs]
	Accounts *Service
	Manager  *providers.Manager
	Log      *slog.Logger
}

// Work syncs balances; per-account failures are logged and skipped.
func (w *BalanceSyncWorker) Work(ctx context.Context, _ *river.Job[BalanceSyncArgs]) error {
	return w.Accounts.SyncBalances(ctx, w.Manager, w.Log)
}

// Timeout bounds one run.
func (w *BalanceSyncWorker) Timeout(*river.Job[BalanceSyncArgs]) time.Duration {
	return 10 * time.Minute
}
