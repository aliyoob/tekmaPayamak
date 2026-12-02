package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/dlr"
	"tekmapayamak/internal/inbound"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/messaging/msgadmin"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/routing"
	"tekmapayamak/internal/webhooks"
)

// MessagingServices are the messaging session's services of one App. The
// Public API (internal/publicapi) and tests reach them through
// App.Messaging; other modules use the contract fields (EventSink).
type MessagingServices struct {
	Messages *messaging.Service
	DLR      *dlr.Service
	Inbound  *inbound.Service
	Webhooks *webhooks.Service
	Rules    routing.RuleStore
	Circuits *routing.Circuits
}

// messagingByApp holds each App's MessagingServices (App's fields are
// owned by the integrator; this keeps the messaging wiring in this file).
var messagingByApp sync.Map // *App → *MessagingServices

// Messaging returns the messaging services wired for a (nil before
// wireMessaging ran).
func (a *App) Messaging() *MessagingServices {
	v, ok := messagingByApp.Load(a)
	if !ok {
		return nil
	}
	return v.(*MessagingServices)
}

// messagingSink is the providers.EventSink set on a.EventSink: pushed
// status updates become dlr.push jobs, pushed MO messages are stored at
// once. Both are idempotent, as push adapters may redeliver.
type messagingSink struct {
	dlr     *dlr.Service
	inbound *inbound.Service
}

func (s messagingSink) HandleStatus(ctx context.Context, accountID string, u providers.StatusUpdate) error {
	return s.dlr.EnqueuePush(ctx, accountID, u)
}

func (s messagingSink) HandleInbound(ctx context.Context, m providers.InboundMessage) error {
	return s.inbound.HandlePush(ctx, m)
}

// wireMessaging wires messaging, routing, dlr, inbound, webhooks and the
// admin routes of messaging.yaml; internal/publicapi builds the Public API
// from App.Messaging. Owner: messaging session. It:
//   - runs on the real core modules in every environment: it requires
//     every core contract field wireCore sets (Ledger, Pricer, Tenants,
//     Lines, Templates, ProviderAccounts, Settings) and fails with an error
//     naming the missing ones otherwise (there is no stand-in fallback;
//     internal/messaging/devcore is test-only);
//   - sets a.EventSink (adapters reach it through the forwarding sink in
//     a.ProviderDeps(), published when New returns);
//   - registers workers and periodic jobs unconditionally (submit, sandbox,
//     sweep, dlr poll/push, inbound poll, webhook delivery) and declares
//     the fixed queues (dlr, inbound, webhooks) only in ProcessWorker; the
//     sandbox and sweep jobs use jobs.QueueControl (any working process);
//   - registers the reconciler with a.AddBackground("provider-accounts"):
//     per-account submit queues (EnsureQueue/RemoveQueue), Invalidate for
//     disabled/deleted accounts, eager ProviderManager.Get in the gateway;
//   - routes without live Capabilities (routing.Planner), chunks by the
//     live adapter's Capabilities in the submit worker (where the adapter
//     lives), and resolves adapters only through a.ProviderManager;
//   - mounts the admin routes with a.AddAdminRoutes("messaging", …).
func (a *App) wireMessaging(_ context.Context) error {
	if err := a.requireCoreContracts(); err != nil {
		return err
	}
	devEnv := a.Cfg.Env == config.EnvDev || a.Cfg.Env == config.EnvTest

	circuits := routing.NewCircuits(a.ProviderAccounts, a.Clock, a.Log)
	planner := &routing.Planner{Accounts: a.ProviderAccounts, Templates: a.Templates, Circuits: circuits}
	hooks := &webhooks.Service{DB: a.DB, Box: a.Box, Jobs: a.Jobs, Log: a.Log, Clock: a.Clock, AllowPrivate: devEnv}
	msgs := messaging.New(messaging.Deps{
		DB: a.DB, Jobs: a.Jobs, Log: a.Log, Clock: a.Clock,
		Ledger: a.Ledger, Pricer: a.Pricer, Tenants: a.Tenants, Lines: a.Lines, Templates: a.Templates,
		Accounts: a.ProviderAccounts, Settings: a.Settings,
		Planner: planner, Circuits: circuits, Providers: a.ProviderManager, Placement: a.Providers.Placement,
		Webhooks: hooks, ShuttingDown: a.ShuttingDown,
	})
	dlrSvc := &dlr.Service{DB: a.DB, Jobs: a.Jobs, Messages: msgs, Accounts: a.ProviderAccounts,
		Providers: a.ProviderManager, Placement: a.Providers.Placement, Log: a.Log, Clock: a.Clock}
	msgs.DLR = dlrSvc
	inb := &inbound.Service{DB: a.DB, Lines: a.Lines, Accounts: a.ProviderAccounts, Providers: a.ProviderManager,
		Placement: a.Providers.Placement, Messages: msgs, Webhooks: hooks, Log: a.Log, Clock: a.Clock}

	svc := &MessagingServices{Messages: msgs, DLR: dlrSvc, Inbound: inb, Webhooks: hooks, Circuits: circuits}
	messagingByApp.Store(a, svc)
	a.OnClose(func() { messagingByApp.Delete(a) })
	a.EventSink = messagingSink{dlr: dlrSvc, inbound: inb}

	// Workers and periodic jobs: unconditionally, in every process.
	a.AddWorkers(func(w *river.Workers) error {
		return errors.Join(
			river.AddWorkerSafely(w, &messaging.SubmitWorker{S: msgs}),
			river.AddWorkerSafely(w, &messaging.SandboxWorker{S: msgs}),
			river.AddWorkerSafely(w, &messaging.SweepWorker{S: msgs}),
			river.AddWorkerSafely(w, &messaging.RerouteWorker{S: msgs}),
			dlrSvc.RegisterWorkers(w),
			inb.RegisterWorkers(w),
			hooks.RegisterWorkers(w),
		)
	})
	a.AddPeriodicJob(dlrSvc.PeriodicJob())
	a.AddPeriodicJob(inb.PeriodicJob())
	a.AddPeriodicJob(river.NewPeriodicJob(river.PeriodicInterval(time.Minute), func() (river.JobArgs, *river.InsertOpts) {
		return messaging.SweepArgs{}, &river.InsertOpts{Queue: jobs.QueueControl, Priority: jobs.PriorityBackground,
			MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByState: dlr.OneAtATime}}
	}, &river.PeriodicJobOpts{ID: "messaging.sweep"}))

	// Queues: gated by process.
	if a.Process == ProcessWorker {
		a.AddQueue(jobs.QueueDLR, 4)
		a.AddQueue(jobs.QueueInbound, 2)
		a.AddQueue(jobs.QueueWebhooks, 8)
	}

	// Per-process reconciler of the submit queues (never runs in cmd/api).
	rec := &messaging.Reconciler{Accounts: a.ProviderAccounts, DB: a.DB, Queues: a, Adapters: a.ProviderManager,
		Placement: a.Providers.Placement, InGateway: a.Process == ProcessSMPPGateway, Log: a.Log,
		Reroute: msgs.EnqueueReroute}
	a.AddBackground("provider-accounts", rec.Run)

	// Admin routes (messaging.yaml).
	admin := &msgadmin.Server{Messages: msgs, Inbound: inb, Webhooks: hooks, Circuits: circuits, Accounts: a.ProviderAccounts,
		DB: a.DB, Log: a.Log, Clock: a.Clock}
	a.AddAdminRoutes("messaging", func(r chi.Router) { admin.Mount(r) })
	return nil
}

// requireCoreContracts reports the core contract fields messaging needs
// that are still nil (wireCore runs first and sets all of them).
func (a *App) requireCoreContracts() error {
	var missing []string
	for _, f := range []struct {
		name  string
		isNil bool
	}{
		{"Ledger", a.Ledger == nil},
		{"Pricer", a.Pricer == nil},
		{"Tenants", a.Tenants == nil},
		{"Lines", a.Lines == nil},
		{"Templates", a.Templates == nil},
		{"ProviderAccounts", a.ProviderAccounts == nil},
		{"Settings", a.Settings == nil},
	} {
		if f.isNil {
			missing = append(missing, f.name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("messaging: core contracts not wired (wireCore must set them first): %s", strings.Join(missing, ", "))
	}
	return nil
}
