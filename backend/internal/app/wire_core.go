package app

import (
	"context"
	"time"

	"github.com/riverqueue/river"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/settings"
	"tekmapayamak/internal/templates"
	"tekmapayamak/internal/tenant"
)

// Periodic job schedule of the core jobs.
const (
	holdExpiryInterval     = time.Minute
	receiptCleanupInterval = time.Hour
	balanceSyncInterval    = 15 * time.Minute
)

// syncQueueWorkers sizes jobs.QueueSync in cmd/worker.
const syncQueueWorkers = 2

// wireCore wires core modules: iam, audit, tenant, lines, billing,
// templates, provideraccounts, settings. Owner: core session. It sets the
// contract fields (a.Ledger, a.Pricer, a.Tenants, a.Lines, a.Templates,
// a.ProviderAccounts, a.Settings) with the PostgreSQL implementations.
// The Admin API (internal/adminapi) builds its own instances of the same
// services from the App's infrastructure, so it does not depend on these
// fields; both read the same tables. Provider account config from the
// admin API is stored as sent (with "kind"), after
// a.Providers.CheckConfig (422 invalid_config; works for gateway kinds
// too, it builds nothing) and a.Cfg.ProviderBaseURLAllowed for baseUrl
// (422 base_url_not_allowed).
//
// Jobs (registered unconditionally; see the package doc):
//   - core.hold_expiry (every minute, jobs.QueueControl): ReleaseRemaining
//     with ref "expiry" on open holds whose ExpiresAt has passed;
//   - core.receipt_cleanup (hourly, jobs.QueueControl): deletes top-up
//     receipts not attached within 24h;
//   - core.provider_balance_sync (every 15 minutes, jobs.QueueSync, which
//     only cmd/worker works): upstream credit of every active account via
//     providers.AccountInspector / AccountSummarizer → RecordBalance and
//     provider_balance_snapshots. Accounts whose kind is gateway-only
//     (SMPP) are skipped there.
//
// Line inventory sync is the admin operation syncProviderLines (it
// creates inactive lines that an admin activates), not a periodic job.
func (a *App) wireCore(ctx context.Context) error {
	_ = ctx
	st := settings.NewStore(a.Clock)
	tenants := tenant.NewService(a.DB, a.Clock, st)
	ledger := billing.NewLedger(a.Clock)
	wallet := billing.NewWallet(a.DB, a.Clock, ledger)
	accounts := provideraccounts.NewService(a.DB, a.Box, a.Clock, a.Providers.CheckConfig, a.Cfg.ProviderBaseURLAllowed)

	a.Settings = st
	a.Tenants = tenants
	a.Lines = lines.NewService(a.DB, a.Clock)
	a.Templates = templates.NewService(a.DB, a.Clock)
	a.ProviderAccounts = accounts
	a.Ledger = ledger
	a.Pricer = billing.NewPricing(a.DB, a.Clock, tenants)

	a.AddWorkers(func(w *river.Workers) error {
		if err := river.AddWorkerSafely(w, &billing.HoldExpiryWorker{Pool: a.DB, Ledger: ledger}); err != nil {
			return err
		}
		if err := river.AddWorkerSafely(w, &billing.ReceiptCleanupWorker{Wallet: wallet}); err != nil {
			return err
		}
		return river.AddWorkerSafely(w, &provideraccounts.BalanceSyncWorker{Accounts: accounts, Manager: a.ProviderManager, Log: a.Log})
	})
	a.AddPeriodicJob(river.NewPeriodicJob(river.PeriodicInterval(holdExpiryInterval),
		func() (river.JobArgs, *river.InsertOpts) {
			return billing.HoldExpiryArgs{}, &river.InsertOpts{Queue: jobs.QueueControl, Priority: jobs.PriorityBackground}
		}, &river.PeriodicJobOpts{ID: "core.hold_expiry", RunOnStart: true}))
	a.AddPeriodicJob(river.NewPeriodicJob(river.PeriodicInterval(receiptCleanupInterval),
		func() (river.JobArgs, *river.InsertOpts) {
			return billing.ReceiptCleanupArgs{}, &river.InsertOpts{Queue: jobs.QueueControl, Priority: jobs.PriorityBackground}
		}, &river.PeriodicJobOpts{ID: "core.receipt_cleanup"}))
	a.AddPeriodicJob(river.NewPeriodicJob(river.PeriodicInterval(balanceSyncInterval),
		func() (river.JobArgs, *river.InsertOpts) {
			return provideraccounts.BalanceSyncArgs{}, &river.InsertOpts{Queue: jobs.QueueSync, Priority: jobs.PriorityBackground}
		}, &river.PeriodicJobOpts{ID: "core.provider_balance_sync", RunOnStart: true}))
	if a.Process == ProcessWorker {
		a.AddQueue(jobs.QueueSync, syncQueueWorkers)
	}
	return nil
}
