package app

import (
	"context"
	"errors"
	"sync"

	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/smpp"
	"tekmapayamak/internal/providers/smpp/smppapi"
)

// wireSMPP registers the SMPP adapter kind in a.Providers with
// providers.PlacementGateway, in every process (so the kind is known
// everywhere; only the gateway's a.ProviderManager builds it, elsewhere
// Get returns providers.ErrWrongProcess). Owner: smpp session.
//
// Binds belong to the smpp-gateway process (a.Process ==
// ProcessSMPPGateway). The adapter opens them in the background after its
// factory returns and releases them in Close (providers.Closer), which
// a.ProviderManager calls on a Version change, on Invalidate and at
// shutdown (after the worker client stopped, before the pool closes).
//
// Gateway-only background loops (registered unconditionally, they return
// at once in other processes):
//   - smpp-binder: every 15s, builds the adapter of every active SMPP
//     account with a.ProviderManager.Get (binds open at boot and re-open
//     after an edit), declares its submit queue (jobs.SubmitQueue, worked
//     here with messaging's generic submit worker) and unbinds/stops
//     working accounts that are no longer active;
//   - smpp-bind-status: persists bind state every 5s for cmd/api
//     (api/admin/smpp.yaml, mounted here with a.AddAdminRoutes);
//   - smpp-rebind: executes admin rebind requests;
//   - smpp-cleanup: hourly retention of the smpp_* tables.
//
// A multi-segment message (concatMode udh8/udh16/sar) is still one
// RecipientResult per recipient with ProviderRef = the first segment's
// message_id; the adapter keeps the segment-to-message mapping in its own
// smpp_* tables and sends FactoryDeps.Sink one aggregated StatusUpdate per
// recipient (see providers.RecipientResult and providers.EventSink).
//
// Push DLR/MO go to FactoryDeps.Sink, the forwarding proxy to messaging's
// a.EventSink (until New returns the proxy reports ErrEventSinkNotWired;
// the adapter then answers the deliver_sm with a temporary error and the
// SMSC redelivers). cmd/worker must run alongside the gateway: it is the
// River leader.
func (a *App) wireSMPP(ctx context.Context) error {
	_ = ctx
	rt := smpp.NewRuntime(smpp.NewPGStore(a.DB), a.Log, a.Clock, smpp.Options{})
	rt.Register(a.Providers)
	smppRuntimes.Store(a, rt)
	a.OnClose(func() { smppRuntimes.Delete(a) })

	a.AddAdminRoutes("smpp", smppapi.Mount(&smppapi.Server{
		Store:  rt.Store(),
		Clock:  a.Clock,
		Lookup: a.smppAccountKind,
	}, a.Log))

	gateway := func(name string, fn func(context.Context) error) {
		a.AddBackground(name, func(ctx context.Context) error {
			if a.Process != ProcessSMPPGateway {
				return nil
			}
			return fn(ctx)
		})
	}
	gateway("smpp-binder", func(ctx context.Context) error {
		return rt.RunBinder(ctx, smpp.BinderHost{
			Accounts:    a.activeSMPPAccounts,
			Get:         a.ProviderManager.Get,
			Invalidate:  a.ProviderManager.Invalidate,
			EnsureQueue: a.EnsureQueue,
			RemoveQueue: a.RemoveQueue,
		})
	})
	gateway("smpp-bind-status", rt.RunStatusWriter)
	gateway("smpp-rebind", rt.RunRebindPoller)
	gateway("smpp-cleanup", rt.RunCleanup)
	return nil
}

// smppRuntimes holds each App's SMPP runtime (one per process; a map only
// so wire_smpp.go needs no field in app.go).
var smppRuntimes sync.Map // *App → *smpp.Runtime

// SMPP returns the process's SMPP runtime (live adapters, status and
// metrics handler for GATEWAY_METRICS_ADDR), or nil before wiring.
func (a *App) SMPP() *smpp.Runtime {
	if v, ok := smppRuntimes.Load(a); ok {
		return v.(*smpp.Runtime)
	}
	return nil
}

// activeSMPPAccounts lists the active SMPP accounts from core's store, read
// at call time (core wires a.ProviderAccounts).
func (a *App) activeSMPPAccounts(ctx context.Context) ([]smpp.BinderAccount, error) {
	store := a.ProviderAccounts
	if store == nil {
		return nil, smpp.ErrNoAccountSource
	}
	recs, err := store.ListActive(ctx, a.DB, providers.KindSMPP)
	if err != nil {
		return nil, err
	}
	out := make([]smpp.BinderAccount, 0, len(recs))
	for _, r := range recs {
		out = append(out, smpp.BinderAccount{Account: r.Account, Workers: r.MaxConcurrency})
	}
	return out, nil
}

// smppAccountKind looks an account's kind up for the rebind endpoint.
func (a *App) smppAccountKind(ctx context.Context, id string) (providers.Kind, error) {
	store := a.ProviderAccounts
	if store == nil {
		return providers.KindSMPP, nil // core not wired: accept, the gateway ignores unknown ids
	}
	rec, err := store.Get(ctx, a.DB, id)
	if errors.Is(err, provideraccounts.ErrNotFound) {
		return "", smppapi.ErrAccountNotFound
	}
	if err != nil {
		return "", err
	}
	return rec.Kind, nil
}
