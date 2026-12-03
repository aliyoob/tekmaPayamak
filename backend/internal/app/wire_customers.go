package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/riverqueue/river"

	"tekmapayamak/internal/customers"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/tenant"
)

// CustomerServices are the identity services of one App (customers and
// notify). Other portal modules reach them through App.Customers(): they
// run after wireCustomers, so it is non-nil there.
type CustomerServices struct {
	// OTP sends and checks one-time SMS codes.
	OTP notify.OTP
	// Notifier records in-panel notifications and their deliveries. Safe to
	// call inside any module's transaction (it only writes rows and River
	// jobs with that transaction).
	Notifier notify.Notifier
	// Users is the customer users service: signup, login, sessions,
	// profile, invitations and members.
	Users *customers.Service
	// Notify is the concrete notify service (notification lists,
	// preferences, dev outbox) behind OTP and Notifier.
	Notify *notify.Service
	// Tenants is a tenant.Service for the portal's account and API key
	// operations (a.Tenants is its Directory view).
	Tenants *tenant.Service
	// APILogs records Public API calls (written by internal/publicapi);
	// APILogStore lists them.
	APILogs     *tenant.APILogWriter
	APILogStore *tenant.APILogStore
}

var customersByApp sync.Map // *App → *CustomerServices

// Customers returns the identity services wired for a (nil before
// wireCustomers ran).
func (a *App) Customers() *CustomerServices {
	v, ok := customersByApp.Load(a)
	if !ok {
		return nil
	}
	return v.(*CustomerServices)
}

// NotifierOrNop is a.Customers().Notifier, or notify.Nop when identity is
// not wired (unit tests of other modules).
func (a *App) NotifierOrNop() notify.Notifier {
	if cs := a.Customers(); cs != nil && cs.Notifier != nil {
		return cs.Notifier
	}
	return notify.Nop{}
}

// apiLogCleanupInterval schedules the API call log retention job.
const apiLogCleanupInterval = time.Hour

// wireCustomers wires customers and notify (customer users, sessions,
// invitations, one-time codes, notifications) and the Public API call log.
// Owner: portal session. It:
//   - sends system SMS through messaging from the internal account
//     Cfg.NotifySystemTenantID (its default line, live, source panel);
//     without it no SMS leaves the process, and in dev/test every system
//     SMS and email is recorded in the dev outbox (always, also with it);
//   - registers the notify workers (notify.deliver, notify.cleanup,
//     notify.low_balance) and tenant.api_log_cleanup unconditionally, the
//     periodic jobs on jobs.QueueControl, and declares the notify queue only
//     in cmd/worker;
//   - flushes the API call log writer on Close.
func (a *App) wireCustomers(_ context.Context) error {
	devEnv := a.Cfg.Env == config.EnvDev || a.Cfg.Env == config.EnvTest
	var sms notify.SMSSender
	if id := a.Cfg.NotifySystemTenantID; id != "" {
		ms := a.Messaging()
		if ms == nil || ms.Messages == nil {
			return errors.New("customers: NOTIFY_SYSTEM_TENANT_ID is set but messaging is not wired")
		}
		sms = systemSMS{msgs: ms.Messages, tenantID: id}
	}
	origin := a.Cfg.PortalOrigin()
	ns := notify.NewService(a.DB, a.Jobs, a.Clock, a.Log, sms, notify.Config{DevOutbox: devEnv, PortalOrigin: origin})
	tenants := tenant.NewService(a.DB, a.Clock, a.Settings)
	users := customers.NewService(customers.Deps{Pool: a.DB, Box: a.Box, Clock: a.Clock, Log: a.Log, Tenants: tenants, Messenger: ns},
		customers.Config{PortalOrigin: origin})
	ns.SetDirectory(users)
	logStore := &tenant.APILogStore{Pool: a.DB, Clock: a.Clock}
	logWriter := tenant.NewAPILogWriter(logStore, a.Log)
	a.OnClose(func() { logWriter.Close(5 * time.Second) })

	svc := &CustomerServices{OTP: ns, Notifier: ns, Users: users, Notify: ns, Tenants: tenants,
		APILogs: logWriter, APILogStore: logStore}
	customersByApp.Store(a, svc)
	a.OnClose(func() { customersByApp.Delete(a) })

	// Workers and periodic jobs: unconditionally, in every process.
	a.AddWorkers(func(w *river.Workers) error {
		return errors.Join(
			ns.RegisterWorkers(w),
			river.AddWorkerSafely(w, &tenant.APILogCleanupWorker{Store: logStore}),
		)
	})
	for _, j := range ns.PeriodicJobs() {
		a.AddPeriodicJob(j)
	}
	a.AddPeriodicJob(river.NewPeriodicJob(river.PeriodicInterval(apiLogCleanupInterval),
		func() (river.JobArgs, *river.InsertOpts) {
			return tenant.APILogCleanupArgs{}, &river.InsertOpts{Queue: jobs.QueueControl, Priority: jobs.PriorityBackground, MaxAttempts: 3}
		}, &river.PeriodicJobOpts{ID: "tenant.api_log_cleanup"}))

	// Queues: gated by process.
	if a.Process == ProcessWorker {
		a.AddQueue(notify.Queue, notify.QueueWorkers)
	}
	return nil
}

// systemSMS sends system SMS (codes, alerts) from the internal account
// through the messaging core: its default line, live traffic, source
// panel. Messaging's rules apply as for any customer (balance, blacklist,
// limits); the account must be active, verified and funded.
type systemSMS struct {
	msgs     *messaging.Service
	tenantID string
}

func (s systemSMS) SendSMS(ctx context.Context, to, body, ref string) error {
	if len(ref) > messaging.MaxClientRef {
		ref = ref[:messaging.MaxClientRef]
	}
	_, err := s.msgs.Send(ctx, messaging.SendInput{TenantID: s.tenantID, Live: true, Source: messaging.SourcePanel,
		Kind: messaging.KindSMS, Recipients: []string{to}, Body: body, ClientRef: ref})
	return err
}
