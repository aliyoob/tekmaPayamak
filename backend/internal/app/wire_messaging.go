package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/dlr"
	"tekmapayamak/internal/inbound"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/messaging/devcore"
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
	// DevCore is non-nil when wireMessaging filled contract fields that
	// core left nil (TEKMA_ENV=dev|test only). Tests and dev seeds use it to
	// create tenants, keys, lines and provider accounts.
	DevCore *devcore.Core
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
//   - fills contract fields core left nil with devcore stand-ins, only in
//     TEKMA_ENV=dev|test (fails in staging/prod), so messaging works before
//     core lands;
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
func (a *App) wireMessaging(ctx context.Context) error {
	var dev *devcore.Core
	if err := a.messagingFallbacks(ctx, &dev); err != nil {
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
		Webhooks: hooks,
	})
	dlrSvc := &dlr.Service{DB: a.DB, Jobs: a.Jobs, Messages: msgs, Accounts: a.ProviderAccounts,
		Providers: a.ProviderManager, Placement: a.Providers.Placement, Log: a.Log, Clock: a.Clock}
	msgs.DLR = dlrSvc
	inb := &inbound.Service{DB: a.DB, Lines: a.Lines, Accounts: a.ProviderAccounts, Providers: a.ProviderManager,
		Placement: a.Providers.Placement, Messages: msgs, Webhooks: hooks, Log: a.Log, Clock: a.Clock}

	svc := &MessagingServices{Messages: msgs, DLR: dlrSvc, Inbound: inb, Webhooks: hooks, Circuits: circuits, DevCore: dev}
	messagingByApp.Store(a, svc)
	a.OnClose(func() { messagingByApp.Delete(a) })
	a.EventSink = messagingSink{dlr: dlrSvc, inbound: inb}

	// Workers and periodic jobs: unconditionally, in every process.
	a.AddWorkers(func(w *river.Workers) error {
		return errors.Join(
			river.AddWorkerSafely(w, &messaging.SubmitWorker{S: msgs}),
			river.AddWorkerSafely(w, &messaging.SandboxWorker{S: msgs}),
			river.AddWorkerSafely(w, &messaging.SweepWorker{S: msgs}),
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
		Placement: a.Providers.Placement, InGateway: a.Process == ProcessSMPPGateway, Log: a.Log}
	a.AddBackground("provider-accounts", rec.Run)

	// Admin routes (messaging.yaml).
	admin := &msgadmin.Server{Messages: msgs, Inbound: inb, Webhooks: hooks, Circuits: circuits, Accounts: a.ProviderAccounts,
		DB: a.DB, Log: a.Log, Clock: a.Clock}
	a.AddAdminRoutes("messaging", func(r chi.Router) { admin.Mount(r) })
	return nil
}

// messagingFallbacks fills nil contract fields with devcore stand-ins in
// dev/test (core not wired yet); elsewhere a nil field is an error.
func (a *App) messagingFallbacks(ctx context.Context, dev **devcore.Core) error {
	missing := a.Ledger == nil || a.Pricer == nil || a.Tenants == nil || a.Lines == nil || a.Templates == nil ||
		a.ProviderAccounts == nil || a.Settings == nil
	if !missing {
		return nil
	}
	if a.Cfg.Env != config.EnvDev && a.Cfg.Env != config.EnvTest {
		return errors.New("messaging: core contracts (Ledger, Pricer, Tenants, Lines, Templates, ProviderAccounts, Settings) are not wired")
	}
	if err := devcore.Setup(ctx, a.DB); err != nil {
		return fmt.Errorf("messaging: devcore setup: %w", err)
	}
	c := devcore.New(a.DB)
	*dev = c
	a.Log.Warn("core contracts not wired; messaging uses devcore stand-ins (dev/test only)")
	if a.Ledger == nil {
		a.Ledger = c.Ledger
	}
	if a.Pricer == nil {
		a.Pricer = c.Pricer
	}
	if a.Tenants == nil {
		a.Tenants = c.Tenants
	}
	if a.Lines == nil {
		a.Lines = c.Lines
	}
	if a.Templates == nil {
		a.Templates = c.Templates
	}
	if a.ProviderAccounts == nil {
		a.ProviderAccounts = c.Accounts
	}
	if a.Settings == nil {
		a.Settings = c.Settings
	}
	return nil
}
