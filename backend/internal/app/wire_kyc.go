package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/dlr"
	"tekmapayamak/internal/iam"
	"tekmapayamak/internal/kyc"
	kycfake "tekmapayamak/internal/kyc/fake"
	"tekmapayamak/internal/kyc/kycadmin"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/payments"
	payfake "tekmapayamak/internal/payments/fake"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/tenant"
)

// KYCServices are the identity verification and online payment services
// of one App. The portal API reaches them through App.KYC().
type KYCServices struct {
	KYC      *kyc.Service
	Payments *payments.Service
	// Ledger and Wallet are billing services for the portal's wallet pages
	// (balance, entries, top-ups); Pricing resolves a tenant's prices.
	Ledger  *billing.PGLedger
	Wallet  *billing.Wallet
	Pricing *billing.Pricing
	// FakeInquirer / FakeGateway are the simulators when KYC_PROVIDER /
	// PAYMENT_GATEWAY is "fake" (dev and test only; nil otherwise), for
	// seeds and tests to script.
	FakeInquirer *kycfake.Provider
	FakeGateway  *payfake.Gateway
}

var kycByApp sync.Map // *App → *KYCServices

// KYC returns the services wired for a (nil before wireKYC ran).
func (a *App) KYC() *KYCServices {
	v, ok := kycByApp.Load(a)
	if !ok {
		return nil
	}
	return v.(*KYCServices)
}

// Schedules and queue sizes of the kyc and payments jobs.
const (
	paymentsReconcileInterval = time.Minute
	kycMaintenanceInterval    = 24 * time.Hour
	kycQueueWorkers           = 4
	paymentsQueueWorkers      = 2
)

// wireKYC wires kyc (inquiries, levels, reviews; kyc/fake) and payments
// (online top-up; payments/fake), plus their admin routes
// (api/admin/kyc.yaml). Accessor: App.KYC(). Owner: portal session (kyc
// agent). It:
//   - builds the inquiry adapter from Cfg.KYCProvider ("" = none: every
//     case goes to manual review; "fake" = the simulator) and the gateway
//     from Cfg.PaymentGateway ("" = online top-up disabled; "fake");
//     config validation refuses the fakes in staging and prod;
//   - resolves the notifier and the one-time code service of
//     wireCustomers at call time;
//   - registers the kyc.check, kyc.maintenance and payments.reconcile
//     workers and the two periodic jobs unconditionally, and declares the
//     kyc and payments queues only in cmd/worker.
func (a *App) wireKYC(_ context.Context) error {
	if a.Ledger == nil || a.Tenants == nil || a.Settings == nil {
		return errors.New("kyc: core contracts not wired (wireCore must run first)")
	}
	svc := &KYCServices{}
	var inq kyc.Inquirer
	if a.Cfg.KYCProvider == "fake" {
		svc.FakeInquirer = kycfake.New(a.Clock)
		inq = svc.FakeInquirer
	}
	var gw payments.Gateway
	if a.Cfg.PaymentGateway == "fake" {
		svc.FakeGateway = payfake.New(a.DB, a.Clock, a.Cfg.PortalOrigin())
		gw = svc.FakeGateway
	}
	admins := iam.NewService(a.DB, a.Box, a.Clock, a.Log, iam.Config{})
	notifier := lazyNotifier{a}

	svc.KYC = kyc.New(kyc.Deps{
		DB: a.DB, Box: a.Box, Clock: a.Clock, Log: a.Log, Jobs: a.Jobs, Inquirer: inq, Notifier: notifier,
		OTP: func() notify.OTP {
			if cs := a.Customers(); cs != nil {
				return cs.OTP
			}
			return nil
		},
		FourEyes: func(ctx context.Context, q db.Querier, first, second string) error {
			link, err := admins.CredentialLinkBetween(ctx, q, first, second)
			if err != nil {
				return err
			}
			if link != "" {
				return &kyc.FourEyesError{Link: string(link)}
			}
			return nil
		},
	})
	svc.Ledger = billing.NewLedger(a.Clock)
	svc.Wallet = billing.NewWallet(a.DB, a.Clock, svc.Ledger)
	directory, ok := a.Tenants.(*tenant.Service)
	if !ok {
		directory = tenant.NewService(a.DB, a.Clock, a.Settings)
	}
	svc.Pricing = billing.NewPricing(a.DB, a.Clock, directory)
	svc.Payments = payments.New(payments.Deps{
		DB: a.DB, Box: a.Box, Clock: a.Clock, Log: a.Log, Ledger: svc.Ledger, Wallet: svc.Wallet, Gateway: gw,
		Notifier: notifier, PortalOrigin: a.Cfg.PortalOrigin(),
		Buyer: func(ctx context.Context, q db.Querier, tenantID string) (payments.Party, error) {
			b, err := svc.KYC.Buyer(ctx, q, tenantID)
			return payments.Party{Name: b.Name, NationalID: b.NationalID, EconomicCode: b.EconomicCode, Address: b.Address,
				PostalCode: b.PostalCode}, err
		},
	})
	kycByApp.Store(a, svc)
	a.OnClose(func() { kycByApp.Delete(a) })

	// Workers and periodic jobs: unconditionally, in every process.
	a.AddWorkers(func(w *river.Workers) error {
		return errors.Join(
			river.AddWorkerSafely(w, &kyc.CheckWorker{S: svc.KYC}),
			river.AddWorkerSafely(w, &kyc.MaintenanceWorker{S: svc.KYC}),
			river.AddWorkerSafely(w, &payments.ReconcileWorker{S: svc.Payments}),
		)
	})
	a.AddPeriodicJob(river.NewPeriodicJob(river.PeriodicInterval(paymentsReconcileInterval),
		func() (river.JobArgs, *river.InsertOpts) {
			return payments.ReconcileArgs{}, &river.InsertOpts{Queue: payments.QueuePayments, Priority: jobs.PriorityBackground,
				MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByState: dlr.OneAtATime}}
		}, &river.PeriodicJobOpts{ID: "payments.reconcile"}))
	a.AddPeriodicJob(river.NewPeriodicJob(river.PeriodicInterval(kycMaintenanceInterval),
		func() (river.JobArgs, *river.InsertOpts) {
			return kyc.MaintenanceArgs{}, &river.InsertOpts{Queue: kyc.QueueKYC, Priority: jobs.PriorityBackground,
				MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByState: dlr.OneAtATime}}
		}, &river.PeriodicJobOpts{ID: "kyc.maintenance", RunOnStart: true}))

	// Queues: gated by process.
	if a.Process == ProcessWorker {
		a.AddQueue(kyc.QueueKYC, kycQueueWorkers)
		a.AddQueue(payments.QueuePayments, paymentsQueueWorkers)
	}

	// Admin routes (api/admin/kyc.yaml).
	admin := &kycadmin.Server{KYC: svc.KYC, Payments: svc.Payments, DB: a.DB, Log: a.Log, Clock: a.Clock}
	a.AddAdminRoutes("kyc", func(r chi.Router) { admin.Mount(r) })
	return nil
}
