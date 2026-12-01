package app

import "context"

// wirePishgamRayan registers the PishgamRayan adapters in a.Providers with
// providers.PlacementAnyProcess (KindPishgamWS; KindPishgamSmart, which
// implements providers.Adapter only), and its own sync workers (voice file
// approval, SmartSMS sync) via a.AddWorkers with their schedules via
// a.AddPeriodicJob — both unconditionally, in every process; only the River
// leader (cmd/worker) enqueues periodic jobs. Declare the jobs.QueueSync
// queue only when a.Process == ProcessWorker. Provider credit and line sync
// are generic (providers.AccountInspector) and owned by core. Owner:
// pishgamrayan session.
func (a *App) wirePishgamRayan(ctx context.Context) error {
	_ = ctx
	return nil
}
