package messaging

import (
	"context"
	"log/slog"
	"time"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
)

// QueueManager is the part of *app.App the reconciler drives.
type QueueManager interface {
	EnsureQueue(ctx context.Context, name string, maxWorkers int) error
	RemoveQueue(ctx context.Context, name string) error
}

// AdapterCache is the part of providers.Manager the reconciler drives.
type AdapterCache interface {
	Get(acc providers.Account) (providers.Adapter, error)
	Invalidate(accountID string)
}

// DefaultSubmitWorkers is the submit queue size of an account without
// MaxConcurrency (jobs.SubmitWorkers).
const DefaultSubmitWorkers = jobs.DefaultSubmitWorkers

// Reconciler keeps one working process's submit queues and adapters in
// line with the provider accounts (app.AddBackground "provider-accounts").
// Each process handles the accounts whose adapters it can build: HTTP and
// fake kinds (PlacementAnyProcess) in cmd/worker, SMPP (PlacementGateway)
// in cmd/smpp-gateway. For every active account it ensures
// jobs.SubmitQueue(id); for accounts that became disabled or were deleted
// it removes the queue (bounded) and invalidates the cached adapter, and
// asks for the account's waiting messages to be rerouted at once
// (Reroute). In the gateway it also builds every active account's adapter
// at once, so SMPP binds open at boot and re-bind after an edit (Version
// change). Queues are sized with jobs.SubmitWorkers(MaxConcurrency) on
// every pass, so an edit of maxConcurrency resizes the queue
// (App.EnsureQueue) within one Interval.
type Reconciler struct {
	Accounts  provideraccounts.Store
	DB        db.Querier
	Queues    QueueManager
	Adapters  AdapterCache
	Placement func(providers.Kind) providers.Placement
	InGateway bool
	Interval  time.Duration
	Log       *slog.Logger
	// Reroute asks for the waiting messages of an account that left the
	// active set to fail over (Service.EnqueueReroute). Optional.
	Reroute func(ctx context.Context, accountID string) error

	known map[string]string // account id → version handled
}

// Run reconciles at once, then every Interval, until ctx ends.
func (r *Reconciler) Run(ctx context.Context) error {
	if r.Interval <= 0 {
		r.Interval = 10 * time.Second
	}
	t := time.NewTicker(r.Interval)
	defer t.Stop()
	for {
		if err := r.Once(ctx); err != nil && ctx.Err() == nil {
			r.Log.ErrorContext(ctx, "reconcile provider accounts", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

func (r *Reconciler) mine(k providers.Kind) bool {
	if k == providers.KindPishgamSmart {
		return false // no SMS submit queue
	}
	p := providers.PlacementAnyProcess
	if r.Placement != nil {
		p = r.Placement(k)
	}
	return (p == providers.PlacementGateway) == r.InGateway
}

// Once performs one reconciliation pass.
func (r *Reconciler) Once(ctx context.Context) error {
	if r.known == nil {
		r.known = map[string]string{}
	}
	recs, err := r.Accounts.ListActive(ctx, r.DB)
	if err != nil {
		return err
	}
	desired := map[string]provideraccounts.Record{}
	for _, rec := range recs {
		if rec.Status == provideraccounts.StatusActive && r.mine(rec.Kind) {
			desired[rec.ID] = rec
		}
	}
	for id, rec := range desired {
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := r.Queues.EnsureQueue(qctx, jobs.SubmitQueue(id), jobs.SubmitWorkers(rec.MaxConcurrency))
		cancel()
		if err != nil {
			r.Log.ErrorContext(ctx, "ensure submit queue", "account", id, "err", err)
			continue
		}
		if r.InGateway && r.known[id] != rec.Version {
			if _, err := r.Adapters.Get(rec.Account); err != nil {
				r.Log.ErrorContext(ctx, "build adapter", "account", id, "err", err)
				continue
			}
		}
		r.known[id] = rec.Version
	}
	for id := range r.known {
		if _, ok := desired[id]; ok {
			continue
		}
		if r.Reroute != nil {
			if err := r.Reroute(ctx, id); err != nil {
				r.Log.ErrorContext(ctx, "reroute waiting messages (the sweeper retries)", "account", id, "err", err)
			}
		}
		qctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := r.Queues.RemoveQueue(qctx, jobs.SubmitQueue(id))
		cancel()
		r.Adapters.Invalidate(id)
		if err != nil {
			r.Log.ErrorContext(ctx, "remove submit queue (finished by a later pass)", "account", id, "err", err)
			continue
		}
		delete(r.known, id)
	}
	return nil
}
