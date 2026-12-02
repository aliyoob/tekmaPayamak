package smpp

import (
	"context"
	"errors"
	"time"

	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/providers"
)

// ErrNoAccountSource is returned by a BinderHost.Accounts that cannot list
// accounts yet (core's provider account store is not wired). The binder
// keeps polling.
var ErrNoAccountSource = errors.New("smpp: provider account store not wired")

// DefaultSubmitWorkers is the River MaxWorkers of an SMPP account's submit
// queue when the account sets no MaxConcurrency: enough concurrent Submit
// calls to keep the binds' windows full (jobs.SubmitWorkers sizes every
// submit queue).
const DefaultSubmitWorkers = jobs.DefaultSubmitWorkers

// BinderAccount is an active SMPP account as the binder needs it.
type BinderAccount struct {
	Account providers.Account // freshly loaded, with secret and Version
	Workers int               // submit queue MaxWorkers (0 = DefaultSubmitWorkers)
}

// BinderHost is what the binder needs from the composition root.
type BinderHost struct {
	// Accounts lists the active SMPP accounts.
	Accounts func(ctx context.Context) ([]BinderAccount, error)
	// Get builds (or returns the cached) adapter: ProviderManager.Get.
	Get func(acc providers.Account) (providers.Adapter, error)
	// Invalidate closes an account's adapter: ProviderManager.Invalidate.
	Invalidate func(accountID string)
	// EnsureQueue / RemoveQueue manage the account's submit queue in this
	// process (App.EnsureQueue / App.RemoveQueue).
	EnsureQueue func(ctx context.Context, name string, maxWorkers int) error
	RemoveQueue func(ctx context.Context, name string) error
	// Interval between reconciliations (default 15s).
	Interval time.Duration
}

// RunBinder keeps this gateway in line with the active SMPP accounts until
// ctx ends: it builds every active account's adapter at once (so binds open
// at boot, not at the first submit, and re-open after an edit changes
// Account.Version), declares its submit queue (jobs.SubmitQueue), and for
// accounts that are no longer active closes the adapter (unbind) and stops
// working the queue. Run it as an app.AddBackground task in
// cmd/smpp-gateway only.
//
// messaging's reconciler may do the same for SMPP accounts in the gateway;
// every step is idempotent, so running both is harmless.
func (rt *Runtime) RunBinder(ctx context.Context, h BinderHost) error {
	interval := h.Interval
	if interval <= 0 {
		interval = 15 * time.Second
	}
	known := map[string]bool{}
	warned := false
	for {
		accs, err := h.Accounts(ctx)
		switch {
		case errors.Is(err, ErrNoAccountSource):
			if !warned {
				rt.log.Warn("smpp binder: provider account store not wired yet; no binds opened")
				warned = true
			}
		case err != nil:
			if ctx.Err() != nil {
				return nil
			}
			rt.log.Warn("smpp binder: listing accounts", "err", err)
		default:
			rt.reconcile(ctx, h, accs, known)
		}
		if !sleepCtx(ctx, interval) {
			// Shutdown: adapters are closed by ProviderManager.CloseAll.
			return nil
		}
	}
}

func (rt *Runtime) reconcile(ctx context.Context, h BinderHost, accs []BinderAccount, known map[string]bool) {
	active := map[string]bool{}
	for _, ba := range accs {
		acc := ba.Account
		if acc.Kind != providers.KindSMPP || acc.ID == "" {
			continue
		}
		active[acc.ID] = true
		if _, err := h.Get(acc); err != nil {
			rt.log.Warn("smpp binder: building adapter", "account", acc.ID, "err", err)
		}
		// Same sizing as messaging's reconciler (which also ensures this
		// queue in the gateway): a changed maxConcurrency resizes it.
		workers := jobs.SubmitWorkers(ba.Workers)
		qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		if err := h.EnsureQueue(qctx, jobs.SubmitQueue(acc.ID), workers); err != nil && ctx.Err() == nil {
			rt.log.Warn("smpp binder: ensuring submit queue", "account", acc.ID, "err", err)
		}
		cancel()
		if !known[acc.ID] {
			rt.log.Info("smpp binder: account active", "account", acc.ID)
		}
		known[acc.ID] = true
	}
	for id := range known {
		if active[id] {
			continue
		}
		rt.log.Info("smpp binder: account no longer active; unbinding", "account", id)
		h.Invalidate(id)
		qctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := h.RemoveQueue(qctx, jobs.SubmitQueue(id))
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				rt.log.Warn("smpp binder: removing submit queue; retrying next round", "account", id, "err", err)
			}
			continue // stays known: the next round retries the removal
		}
		delete(known, id)
	}
}
