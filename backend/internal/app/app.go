// Package app is the composition root shared by all binaries.
//
// Parallel-work rule: each owner wires its modules ONLY in its own
// wire_<owner>.go file (wireCore, wirePishgamRayan, wireSMPP,
// wireMessaging). Do not edit another owner's wire file; that keeps
// branches merge-conflict free. New cross-module services are exposed as
// fields on App typed by the consumer-facing interfaces in each module's
// contract.go.
//
// Import rule (enforced by imports_test.go): domain modules under
// internal/ never import internal/app, internal/adminapi,
// internal/publicapi or internal/portalapi. Only the edge packages
// (adminapi, publicapi, portalapi) and cmd/* import app, and app never
// imports them. Admin authorization helpers
// live in internal/iam (contract.go), Public API principal helpers in
// internal/tenant (contract.go).
//
// Jobs (River) rules for wire functions:
//   - a.AddWorkers and a.AddPeriodicJob: call unconditionally, in every
//     process. cmd/worker is the River leader; its rescuer discards stuck
//     jobs of kinds it does not know, and only the leader enqueues periodic
//     jobs.
//   - a.AddQueue / a.EnsureQueue: gate by a.Process. This is what decides
//     which process works which queue. StartWorkers always adds
//     jobs.QueueControl, so every working process starts its River client
//     (as long as some worker is registered) even when it has no other
//     queue yet, e.g. a gateway with zero SMPP accounts; queues ensured
//     later are added to the running client.
//   - Enqueue through a.Jobs (insert-only, any kind) or, inside a worker,
//     river.ClientFromContext.
//
// Background loops: work that must run inside each working process, such
// as messaging's reconciler (EnsureQueue / RemoveQueue,
// ProviderManager.Invalidate, eager SMPP binds), is registered with
// a.AddBackground, unconditionally. It starts after StartWorkers and stops
// before the River client does (see AddBackground). River periodic jobs
// cannot do this: only the leader enqueues them, into one shared queue.
//
// Providers: adapters register their kinds in a.Providers during wiring
// (Registry.Register with a providers.Placement). Modules obtain adapters
// only through a.ProviderManager (Manager.Get with a freshly loaded
// providers.Account), never through Registry.Build, so each account has at
// most one live adapter per process and config edits take effect.
//
// Shutdown order (App.Close runs closers in reverse registration order):
// background loops (context cancelled, bounded wait) → River worker client
// (soft stop, see StartWorkers) → module closers registered with OnClose
// during wiring → provider adapters (ProviderManager.CloseAll, bounded) →
// database pool (bounded wait).
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/fake"
	"tekmapayamak/internal/settings"
	"tekmapayamak/internal/templates"
	"tekmapayamak/internal/tenant"
)

// Process identifies which binary is running, so wiring can skip work a
// process does not need (e.g. SMPP binds only in smpp-gateway).
type Process string

const (
	// ProcessAPI serves the Admin and Public APIs; it never works jobs.
	ProcessAPI Process = "api"
	// ProcessWorker works HTTP-provider submits, polling, sync, webhooks.
	// Its River client is the cluster leader (maintenance, periodic jobs).
	ProcessWorker Process = "worker"
	// ProcessSMPPGateway holds SMPP binds and works SMPP submit queues. Its
	// River client never leads, so cmd/worker must run alongside it.
	ProcessSMPPGateway Process = "smpp-gateway"
)

// Shutdown bounds that are not configurable (variables only so tests can
// shrink them). The worker soft stop itself is
// config.Config.WorkerSoftStopTimeout. Worst-case worker shutdown is
// backgroundStopTimeout + soft stop + workerStopGrace +
// workerHardStopTimeout + providerCloseTimeout + poolCloseTimeout (soft
// stop + 35s with the defaults), plus whatever OnClose functions take.
var (
	// backgroundStopTimeout bounds the wait for AddBackground loops after
	// their context is cancelled.
	backgroundStopTimeout = 5 * time.Second
	// workerStopGrace is added to the soft stop timeout for the graceful
	// Stop deadline (River escalates to cancelling jobs at the soft stop
	// timeout; this leaves time for cancelled jobs to return).
	workerStopGrace = 5 * time.Second
	// workerHardStopTimeout bounds StopAndCancel after a failed Stop.
	workerHardStopTimeout = 5 * time.Second
	// poolCloseTimeout bounds pgxpool.Close, which otherwise blocks until
	// every checked-out connection is released.
	poolCloseTimeout = 10 * time.Second
	// providerCloseTimeout bounds ProviderManager.CloseAll (SMPP unbinds).
	providerCloseTimeout = 10 * time.Second
)

// Background loop restart backoff (variables only so tests can shrink
// them): a loop that fails is restarted after backgroundMinBackoff,
// doubling up to backgroundMaxBackoff; a run that lasted at least
// backgroundMaxBackoff resets the backoff.
var (
	backgroundMinBackoff = time.Second
	backgroundMaxBackoff = time.Minute
)

// controlQueueWorkers is the size StartWorkers gives jobs.QueueControl
// when no wire function declared it (AddQueue may set another size).
const controlQueueWorkers = 2

// ErrNoWorkers is returned by StartWorkers when no worker has been
// registered (no AddWorkers call). Queues are never missing: StartWorkers
// declares jobs.QueueControl itself.
var ErrNoWorkers = errors.New("app: no workers registered")

// ErrEventSinkNotWired is returned by the forwarding sink in ProviderDeps
// while App.EventSink is not (yet) available. Push adapters must treat it
// like any sink error: do not acknowledge the upstream PDU, so it is
// redelivered.
var ErrEventSinkNotWired = errors.New("app: provider event sink not wired")

// App holds shared infrastructure and module services.
type App struct {
	Process Process
	Cfg     config.Config
	Log     *slog.Logger
	DB      *pgxpool.Pool
	Box     *secretbox.Box
	Clock   clock.Clock
	// Jobs is an insert-only River client in every process. It is created
	// by New and never replaced, so it is safe to capture during wiring. It
	// does not check job kinds: any kind may be enqueued, whichever process
	// works it. Workers enqueue follow-up jobs in their own transaction via
	// river.ClientFromContext instead.
	Jobs *jobs.Client
	// Providers maps provider kinds to adapter factories. Adapter owners
	// register their kinds here during wiring (wirePishgamRayan, wireSMPP;
	// the fake in dev/test), with providers.WithConfigCheck. Production
	// code does not call Build on it: use ProviderManager. Core validates
	// admin config input with Providers.CheckConfig, which builds nothing
	// and so works for gateway kinds in cmd/api.
	Providers *providers.Registry
	// ProviderManager is this process's single cache of built adapters
	// (one per provider account), created by New from Providers and
	// ProviderDeps(). It is in the smpp-gateway mode (gateway-only kinds
	// such as SMPP buildable) only when Process == ProcessSMPPGateway;
	// elsewhere Get returns providers.ErrWrongProcess for those kinds. It
	// is safe to capture during wiring; New registers its CloseAll so it
	// runs after the worker client and module closers and before the
	// database pool closes. Its factory deps are ProviderDeps() taken
	// before wiring, so wire functions must not replace a.Log, a.Clock or
	// a.HTTPClient (adjust the HTTP client in place instead).
	ProviderManager *providers.Manager
	// FakeProviders gives dev/test code (seeds, end-to-end tests) access to
	// the per-account fake adapters the manager builds for KindFake, e.g. to
	// script outcomes. It is nil, and KindFake is unregistered, outside
	// TEKMA_ENV=dev|test.
	FakeProviders *fake.Instances
	// HTTPClient for upstream HTTP providers (egress with whitelisted IP),
	// handed to adapters as providers.FactoryDeps.HTTPClient. Its Timeout
	// is Cfg.ProviderHTTPTimeout, which config validation keeps below
	// Cfg.WorkerSoftStopTimeout. Adapters use it unchanged (never copy it
	// to raise the timeout); a per-account timeoutSeconds is applied only
	// as a per-request context deadline, so the effective timeout is
	// min(timeoutSeconds, PROVIDER_HTTP_TIMEOUT).
	HTTPClient *http.Client

	// ---- module services (contract interfaces); nil until their owner
	// wires them.
	Ledger           billing.Ledger
	Pricer           billing.Pricer
	Tenants          tenant.Directory
	Lines            lines.Directory
	Templates        templates.Directory
	ProviderAccounts provideraccounts.Store
	// Settings reads system-wide settings (advertising window, default
	// limits, alert mobiles). Owner: core.
	Settings settings.Reader
	// EventSink receives SMPP push DLR/MO. wireMessaging sets it during
	// wiring; New publishes it when wiring completes. Adapters never read
	// this field: they get ProviderDeps().Sink, a forwarding proxy that
	// resolves the published sink at call time. Setting it after New
	// returns has no effect.
	EventSink providers.EventSink

	adminMounts []AdminMount
	workerRegs  []func(w *river.Workers) error

	// stopping is cancelled when Close begins; RemoveQueue and EnsureQueue
	// give up their River calls then, so they never delay the River stop.
	stopping       context.Context
	cancelStopping context.CancelFunc
	// queueOps (capacity 1) serializes the River Queues().Add/Remove calls
	// of EnsureQueue and RemoveQueue. It is taken without holding mu, and
	// mu is never held across a River queue call.
	queueOps chan struct{}
	// bgWG counts running background tasks; Add happens under mu while
	// Close has not run, so it never races stopBackground's Wait.
	bgWG sync.WaitGroup

	mu         sync.Mutex // guards the fields below
	queues     map[string]river.QueueConfig
	stale      map[string]struct{} // removed queues whose River Remove has not finished (see RemoveQueue)
	periodic   []*river.PeriodicJob
	worker     *jobs.Client // working client while started
	workerLead bool         // worker participates in leader election
	stopped    bool         // Close has run
	closers    []func()
	background []backgroundTask   // registered by AddBackground
	bgCtx      context.Context    // non-nil once background loops run
	bgCancel   context.CancelFunc // cancels bgCtx
	bgLive     map[string]int     // running background loops by name

	sink atomic.Pointer[providers.EventSink] // published EventSink
}

// backgroundTask is one AddBackground registration.
type backgroundTask struct {
	name string
	fn   func(ctx context.Context) error
}

// logEnvironment logs the effective environment once at startup (every
// binary builds its App with New), and warns loudly about the development
// relaxations of dev and test.
func logEnvironment(ctx context.Context, log *slog.Logger, proc Process, cfg config.Config) {
	if log == nil {
		return
	}
	attrs := []any{"process", proc, "env", string(cfg.Env),
		"admin_trusted_proxies", len(cfg.AdminTrustedProxies), "public_trusted_proxies", len(cfg.PublicTrustedProxies)}
	log.InfoContext(ctx, "starting", attrs...)
	if !cfg.IsProdLike() {
		log.WarnContext(ctx, "development environment: fake provider kind registered, private webhook targets allowed, "+
			"session cookies without Secure, official PishgamRayan endpoint refused; never use it for real traffic",
			"env", string(cfg.Env))
	}
}

// AdminMount attaches routes under the authenticated /admin/v1 router.
type AdminMount struct {
	Owner string
	Mount func(r chi.Router)
}

// New builds the App for a process and runs every owner's wire function.
// On error everything already opened is released.
func New(ctx context.Context, proc Process, cfg config.Config, log *slog.Logger) (*App, error) {
	logEnvironment(ctx, log, proc, cfg)
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	box, err := secretbox.Parse(cfg.SecretboxKeys, cfg.SecretboxActiveKey)
	if err != nil {
		pool.Close()
		return nil, err
	}
	jc, err := jobs.NewInsertOnly(pool, log)
	if err != nil {
		pool.Close()
		return nil, err
	}
	a := newApp(proc, cfg, log)
	a.DB = pool
	a.Box = box
	a.Jobs = jc
	// Registered first so they run last: provider adapters close (SMPP
	// unbind, which may still write bind state) before the pool does.
	a.closers = append(a.closers,
		func() { closePool(pool, log, poolCloseTimeout) },
		a.closeProviders,
	)

	if cfg.Env == config.EnvDev || cfg.Env == config.EnvTest {
		a.FakeProviders = fake.Register(a.Providers)
	}

	for _, w := range []struct {
		name string
		fn   func(context.Context) error
	}{
		{"core", a.wireCore},
		{"pishgamrayan", a.wirePishgamRayan},
		{"smpp", a.wireSMPP},
		{"messaging", a.wireMessaging},
		// Customer portal modules (portal session); they run after
		// messaging, which notify and contacts send through.
		{"customers", a.wireCustomers},
		{"kyc", a.wireKYC},
		{"contacts", a.wireContacts},
	} {
		if err := w.fn(ctx); err != nil {
			a.Close()
			return nil, fmt.Errorf("app: wire %s: %w", w.name, err)
		}
	}
	if err := a.publishEventSink(); err != nil {
		a.Close()
		return nil, err
	}
	return a, nil
}

// newApp builds the infrastructure-free part of App (tests use it with
// their own pool), including the ProviderManager. It registers no closers;
// New does.
func newApp(proc Process, cfg config.Config, log *slog.Logger) *App {
	a := &App{
		Process:    proc,
		Cfg:        cfg,
		Log:        log,
		Clock:      clock.System{},
		Providers:  providers.NewRegistry(),
		HTTPClient: &http.Client{Timeout: orDefault(cfg.ProviderHTTPTimeout, config.DefaultProviderHTTPTimeout)},
		queueOps:   make(chan struct{}, 1),
		queues:     map[string]river.QueueConfig{},
		stale:      map[string]struct{}{},
		bgLive:     map[string]int{},
	}
	a.stopping, a.cancelStopping = context.WithCancel(context.Background())
	a.ProviderManager = providers.NewManager(a.Providers, a.ProviderDeps(), proc == ProcessSMPPGateway)
	return a
}

// closeProviders closes every cached provider adapter (bounded by
// providerCloseTimeout). Later ProviderManager.Get calls fail with
// providers.ErrManagerClosed.
func (a *App) closeProviders() {
	ctx, cancel := context.WithTimeout(context.Background(), providerCloseTimeout)
	defer cancel()
	if err := a.ProviderManager.CloseAll(ctx); err != nil {
		a.Log.Error("closing provider adapters", "err", err)
	}
}

// Close releases resources in reverse registration order. It first cancels
// in-flight EnsureQueue / RemoveQueue River calls (they return the context
// error) so none of them holds up the River stop. It is safe to call more
// than once; later calls do nothing.
func (a *App) Close() {
	a.cancelStopping()
	a.mu.Lock()
	cl := a.closers
	a.closers = nil
	a.stopped = true
	a.mu.Unlock()
	for i := len(cl) - 1; i >= 0; i-- {
		cl[i]()
	}
}

// OnClose registers a cleanup function, run by Close in reverse order of
// registration (so it runs before the database pool closes). Functions
// must return in bounded time.
func (a *App) OnClose(fn func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closers = append(a.closers, fn)
}

// AddAdminRoutes registers routes mounted inside the authenticated admin
// router (session auth, CSRF and audit middleware are applied by
// adminapi). Per-route authorization uses iam.RequirePermission.
func (a *App) AddAdminRoutes(owner string, mount func(r chi.Router)) {
	a.adminMounts = append(a.adminMounts, AdminMount{Owner: owner, Mount: mount})
}

// AdminMounts returns registered admin route mounts.
func (a *App) AdminMounts() []AdminMount { return a.adminMounts }

// ProviderDeps returns the dependencies handed to provider adapter
// factories. a.ProviderManager is already built with them; call this only
// in tests and one-off tools that use Registry.Build.
//
// Sink is a forwarding proxy that resolves App.EventSink at call time, so
// adapters built — and SMPP binds opened — before wireMessaging runs still
// deliver to messaging once New has returned; until then the proxy returns
// ErrEventSinkNotWired.
func (a *App) ProviderDeps() providers.FactoryDeps {
	return providers.FactoryDeps{
		Log:        a.Log,
		Clock:      a.Clock,
		HTTPClient: a.HTTPClient,
		Sink:       eventSinkProxy{a: a},
	}
}

// AddWorkers registers a River worker registration function. Call it
// during wiring, unconditionally (every process), see the package doc.
func (a *App) AddWorkers(fn func(w *river.Workers) error) { a.workerRegs = append(a.workerRegs, fn) }

// AddPeriodicJob schedules a periodic job. Call it during wiring,
// unconditionally (every process), with a stable river.PeriodicJobOpts.ID.
// Jobs are collected and passed to the worker client in StartWorkers; only
// the River leader (cmd/worker) enqueues them, so they are ignored in
// cmd/api and cmd/smpp-gateway. Called after StartWorkers on the leader,
// the job is added to the running client.
func (a *App) AddPeriodicJob(job *river.PeriodicJob) {
	if job == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.worker == nil {
		a.periodic = append(a.periodic, job)
		return
	}
	if !a.workerLead {
		return
	}
	if _, err := a.worker.PeriodicJobs().AddSafely(job); err != nil {
		a.Log.Error("app: add periodic job", "err", err)
	}
}

// AddQueue declares, at wire time, a queue this process works with
// maxWorkers concurrent jobs (a later declaration of the same name
// overrides the size; this also sizes jobs.QueueControl). Called after
// StartWorkers it behaves like EnsureQueue, waiting like it. Invalid
// declarations (see jobs.ValidateQueue) are logged and skipped instead of
// failing the whole worker client.
func (a *App) AddQueue(name string, maxWorkers int) {
	if err := jobs.ValidateQueue(name, maxWorkers); err != nil {
		a.Log.Error("app: add queue", "queue", name, "err", err)
		return
	}
	a.mu.Lock()
	if a.worker == nil {
		a.queues[name] = river.QueueConfig{MaxWorkers: maxWorkers}
		delete(a.stale, name)
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()
	if err := a.EnsureQueue(context.Background(), name, maxWorkers); err != nil {
		a.Log.Error("app: add queue", "queue", name, "err", err)
	}
}

// EnsureQueue makes this process work queue name with maxWorkers
// concurrent jobs, at any time. Before StartWorkers (or in a process that
// never starts workers) it records the queue (and its size); once workers
// run it adds the queue to the live River client (Client.Queues().Add), so
// jobs for provider accounts created after start are worked without a
// restart. A queue already worked with that size is left alone (not an
// error). A queue worked with another size is resized: River cannot change
// a running queue's size, so the queue is removed (waiting, bounded by ctx,
// for its running jobs, like RemoveQueue) and added again with the new
// size; its waiting jobs stay in the database meanwhile. On error the
// queue is left unworked and the next call finishes the change.
//
// A queue whose RemoveQueue did not finish (its ctx ended while the
// queue's jobs were still running) is not worked, but River still holds
// its stopped producer. EnsureQueue then completes that removal first,
// waiting (bounded by ctx) for the queue's running jobs, and adds a fresh
// producer; on error the queue stays unworked and the caller retries.
//
// River queue changes are serialized with RemoveQueue: ctx also bounds the
// wait for a concurrent call, and Close cancels the wait. Safe for
// concurrent use; messaging's reconciler calls it.
func (a *App) EnsureQueue(ctx context.Context, name string, maxWorkers int) error {
	if err := jobs.ValidateQueue(name, maxWorkers); err != nil {
		return err
	}
	cfg := river.QueueConfig{MaxWorkers: maxWorkers}
	a.mu.Lock()
	_, done := a.ensureLocked(name, cfg)
	a.mu.Unlock()
	if done {
		return nil
	}

	ctx, release, err := a.beginQueueOp(ctx)
	if err != nil {
		return fmt.Errorf("app: add queue %s: %w", name, err)
	}
	defer release()
	a.mu.Lock()
	w, done := a.ensureLocked(name, cfg) // state may have changed while waiting
	a.mu.Unlock()
	if done {
		return nil
	}
	a.mu.Lock()
	prev, resize := a.queues[name]
	if resize {
		// Not worked from now on; stale until River confirms the change.
		delete(a.queues, name)
		a.stale[name] = struct{}{}
	}
	a.mu.Unlock()
	if resize {
		if err := w.Queues().Remove(ctx, name); err != nil && !errors.Is(err, &river.QueueNotFoundError{}) {
			return fmt.Errorf("app: resize queue %s: %w", name, err)
		}
	}
	if err := addRiverQueue(ctx, w, name, cfg); err != nil {
		return fmt.Errorf("app: add queue %s: %w", name, err)
	}
	a.mu.Lock()
	delete(a.stale, name)
	a.queues[name] = cfg
	a.mu.Unlock()
	if resize {
		a.Log.InfoContext(ctx, "queue resized", "queue", name, "max_workers", cfg.MaxWorkers, "previous", prev.MaxWorkers)
	} else {
		a.Log.InfoContext(ctx, "queue added", "queue", name, "max_workers", cfg.MaxWorkers)
	}
	return nil
}

// ensureLocked reports whether EnsureQueue has nothing (more) to do: the
// queue is already worked with cfg's size, or no worker client runs, in
// which case it records the queue (and size). Otherwise it returns the
// running client. A name is never in both a.queues and a.stale. Callers
// hold a.mu.
func (a *App) ensureLocked(name string, cfg river.QueueConfig) (*jobs.Client, bool) {
	if cur, ok := a.queues[name]; ok && cur.MaxWorkers == cfg.MaxWorkers {
		return nil, true
	}
	if a.worker == nil {
		a.queues[name] = cfg
		delete(a.stale, name)
		return nil, true
	}
	return a.worker, false
}

// addRiverQueue adds name to the running client w. If River still holds a
// producer for name (left stopped by a RemoveQueue whose ctx ended), it
// finishes that removal first, waiting (bounded by ctx) for the queue's
// running jobs, then adds a fresh producer.
func addRiverQueue(ctx context.Context, w *jobs.Client, name string, cfg river.QueueConfig) error {
	err := w.Queues().Add(name, cfg)
	if !errors.Is(err, &river.QueueAlreadyAddedError{}) {
		return err
	}
	if err := w.Queues().Remove(ctx, name); err != nil && !errors.Is(err, &river.QueueNotFoundError{}) {
		return err
	}
	return w.Queues().Add(name, cfg)
}

// RemoveQueue stops working queue name (e.g. a disabled provider account).
// Before StartWorkers it only forgets the queue. On a running worker
// client it stops the queue's producer (no new fetches) and waits, bounded
// by ctx, for the queue's running jobs to finish. Removing an unknown
// queue is not an error; jobs.QueueControl cannot be removed. Jobs left in
// the queue stay available for whichever process works it later.
//
// Pass a bounded ctx (e.g. the background task's ctx with a timeout):
// while River waits for the jobs it also blocks other queue changes in
// this process. Close cancels the wait, so shutdown is never held up.
//
// If ctx ends before the jobs finished, the error is returned and the
// queue is left stopped but not fully removed: it is no longer worked, a
// later RemoveQueue finishes the removal and a later EnsureQueue works it
// again. Do not call it from a job running in the queue being removed (it
// would wait for itself). Safe for concurrent use.
func (a *App) RemoveQueue(ctx context.Context, name string) error {
	if name == jobs.QueueControl {
		return fmt.Errorf("app: remove queue %s: the control queue is always worked", name)
	}
	a.mu.Lock()
	if a.worker == nil {
		delete(a.queues, name)
		delete(a.stale, name)
		a.mu.Unlock()
		return nil
	}
	a.mu.Unlock()

	ctx, release, err := a.beginQueueOp(ctx)
	if err != nil {
		return fmt.Errorf("app: remove queue %s: %w", name, err)
	}
	defer release()
	a.mu.Lock()
	w := a.worker
	_, known := a.queues[name]
	_, stale := a.stale[name]
	if w == nil || (!known && !stale) {
		delete(a.queues, name)
		delete(a.stale, name)
		a.mu.Unlock()
		return nil
	}
	// Not worked from now on; stale until River confirms the removal.
	delete(a.queues, name)
	a.stale[name] = struct{}{}
	a.mu.Unlock()

	if err := w.Queues().Remove(ctx, name); err != nil && !errors.Is(err, &river.QueueNotFoundError{}) {
		return fmt.Errorf("app: remove queue %s: %w", name, err)
	}
	a.mu.Lock()
	delete(a.stale, name)
	a.mu.Unlock()
	a.Log.InfoContext(ctx, "queue removed", "queue", name)
	return nil
}

// beginQueueOp takes the queueOps slot for one River queue change. The
// returned context is ctx, also cancelled when Close begins; the wait for
// the slot ends with it. release frees the slot and the context.
func (a *App) beginQueueOp(ctx context.Context) (context.Context, func(), error) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(a.stopping, cancel)
	select {
	case a.queueOps <- struct{}{}:
	case <-ctx.Done():
		stop()
		cancel()
		return nil, nil, ctx.Err()
	}
	return ctx, func() {
		<-a.queueOps
		stop()
		cancel()
	}, nil
}

// AddBackground registers a long-running task of this process, such as
// messaging's reconciler, which keeps the process's submit queues
// (EnsureQueue / RemoveQueue), cached adapters (ProviderManager.Invalidate)
// and, in the gateway, SMPP binds (an eager ProviderManager.Get per active
// account) in line with the provider accounts. Call it during wiring,
// unconditionally: tasks run only in processes that start workers
// (cmd/worker, cmd/smpp-gateway; never cmd/api), so a task whose work
// differs per process checks a.Process itself. name labels log lines.
//
// Tasks start, each in its own goroutine, once StartWorkers has started the
// River client; one registered after that starts at once, one registered
// after Close is ignored. Their ctx is cancelled on shutdown (when the
// context passed to StartWorkers ends, or when Close runs), before the
// River client stops; Close waits up to backgroundStopTimeout (5s) for
// them to return and then moves on. fn must honour ctx, and pass bounded
// contexts to blocking calls such as RemoveQueue.
//
// fn should run until ctx is done. Returning nil earlier ends the task
// (one-shot work); returning an error logs it and runs fn again after a
// backoff (1s, doubling up to 1m; reset after a run of at least 1m).
// Panics are not recovered.
func (a *App) AddBackground(name string, fn func(ctx context.Context) error) {
	if fn == nil {
		return
	}
	t := backgroundTask{name: name, fn: fn}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped {
		a.Log.Warn("app: background task added after Close; ignored", "task", name)
		return
	}
	a.background = append(a.background, t)
	if a.bgCtx != nil {
		a.runBackgroundLocked(t)
	}
}

// startBackgroundLocked starts every registered background task with a
// context derived from ctx and registers stopBackground as a closer. It is
// called right after the River stop closer is registered, so Close stops
// the tasks first. Callers hold a.mu.
func (a *App) startBackgroundLocked(ctx context.Context) {
	a.bgCtx, a.bgCancel = context.WithCancel(ctx)
	for _, t := range a.background {
		a.runBackgroundLocked(t)
	}
	a.closers = append(a.closers, a.stopBackground)
}

// runBackgroundLocked starts t in its own goroutine. Callers hold a.mu and
// have checked that Close has not run (so bgWG.Add happens before
// stopBackground's Wait).
func (a *App) runBackgroundLocked(t backgroundTask) {
	ctx := a.bgCtx
	a.bgLive[t.name]++
	a.bgWG.Add(1)
	go func() {
		defer a.bgWG.Done()
		defer func() {
			a.mu.Lock()
			a.bgLive[t.name]--
			if a.bgLive[t.name] <= 0 {
				delete(a.bgLive, t.name)
			}
			a.mu.Unlock()
		}()
		a.superviseBackground(ctx, t)
	}()
}

// superviseBackground runs t.fn until ctx ends: a nil return ends the
// task, an error is logged and t.fn runs again after a backoff.
func (a *App) superviseBackground(ctx context.Context, t backgroundTask) {
	backoff := backgroundMinBackoff
	for {
		started := time.Now()
		err := t.fn(ctx)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			a.Log.InfoContext(ctx, "background task finished", "task", t.name)
			return
		}
		if time.Since(started) >= backgroundMaxBackoff {
			backoff = backgroundMinBackoff
		}
		a.Log.ErrorContext(ctx, "background task failed; restarting", "task", t.name, "err", err, "retry_in", backoff)
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = min(2*backoff, backgroundMaxBackoff)
	}
}

// stopBackground cancels the background tasks and waits for them, at most
// backgroundStopTimeout; tasks still running then are logged and left.
func (a *App) stopBackground() {
	a.mu.Lock()
	cancel := a.bgCancel
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() {
		a.bgWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(backgroundStopTimeout):
		a.mu.Lock()
		names := slices.Sorted(maps.Keys(a.bgLive))
		a.mu.Unlock()
		a.Log.Error("background tasks did not stop in time", "tasks", names, "timeout", backgroundStopTimeout)
	}
}

// ShuttingDown reports whether this process began stopping its workers:
// the context given to StartWorkers ended (SIGTERM in the mains) or Close
// began. River then lets running jobs finish for WORKER_SOFT_STOP_TIMEOUT
// before cancelling them, which covers one provider call; a job that makes
// several sequential calls (messaging's submit worker) checks this before
// each further call and returns early (river.JobSnooze) instead of
// starting one the soft stop would cut off. Safe for concurrent use.
func (a *App) ShuttingDown() bool {
	if a.stopping.Err() != nil {
		return true
	}
	a.mu.Lock()
	bg := a.bgCtx
	a.mu.Unlock()
	return bg != nil && bg.Err() != nil
}

// StartWorkers builds a River worker client for the registered workers,
// queues and periodic jobs and starts it, then starts the AddBackground
// tasks. Used by cmd/worker and cmd/smpp-gateway. a.Jobs is not touched.
// jobs.QueueControl is always among the queues (size controlQueueWorkers
// unless AddQueue declared it), so the client starts in every working
// process; ErrNoWorkers means no AddWorkers call was made.
//
// ctx bounds the client's life: cancelling it (the signal context in the
// mains) begins a soft stop — River stops fetching and lets running jobs
// finish for up to Cfg.WorkerSoftStopTimeout before cancelling their
// contexts — and cancels the background tasks. Close then waits for the
// tasks (bounded), then for the River stop (SoftStopTimeout + 5s),
// escalates to StopAndCancel if it does not finish, and only then closes
// the pool.
//
// In ProcessSMPPGateway the client does not take part in leader election
// (cmd/worker leads) and periodic jobs are not scheduled there.
func (a *App) StartWorkers(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped {
		return errors.New("app: StartWorkers after Close")
	}
	if a.worker != nil {
		return errors.New("app: workers already started")
	}
	if len(a.workerRegs) == 0 {
		return ErrNoWorkers
	}
	w := river.NewWorkers()
	for _, reg := range a.workerRegs {
		if err := reg(w); err != nil {
			return fmt.Errorf("app: register workers: %w", err)
		}
	}
	if _, ok := a.queues[jobs.QueueControl]; !ok {
		a.queues[jobs.QueueControl] = river.QueueConfig{MaxWorkers: controlQueueWorkers}
	}
	softStop := orDefault(a.Cfg.WorkerSoftStopTimeout, config.DefaultWorkerSoftStopTimeout)
	lead := a.Process != ProcessSMPPGateway
	opts := []jobs.WorkerOption{jobs.WithSoftStopTimeout(softStop)}
	if lead {
		opts = append(opts, jobs.WithPeriodicJobs(a.periodic...))
	} else {
		opts = append(opts, jobs.WithLeaderElectionDisabled())
	}
	c, err := jobs.NewWorkerClient(a.DB, a.Log, w, maps.Clone(a.queues), opts...)
	if err != nil {
		return err
	}
	if err := c.Start(ctx); err != nil {
		return fmt.Errorf("app: start river: %w", err)
	}
	a.worker = c
	a.workerLead = lead
	a.closers = append(a.closers, func() { a.stopWorkers(c, softStop) })
	a.startBackgroundLocked(ctx)
	return nil
}

// stopWorkers stops c gracefully and escalates to a hard stop so no job
// keeps a pool connection when the pool closes.
func (a *App) stopWorkers(c *jobs.Client, softStop time.Duration) {
	a.mu.Lock()
	a.worker = nil
	a.mu.Unlock()

	sctx, cancel := context.WithTimeout(context.Background(), softStop+workerStopGrace)
	defer cancel()
	err := c.Stop(sctx)
	if err == nil {
		return
	}
	a.Log.Error("river graceful stop did not finish; cancelling running jobs", "err", err, "soft_stop_timeout", softStop)
	hctx, hcancel := context.WithTimeout(context.Background(), workerHardStopTimeout)
	defer hcancel()
	if err := c.StopAndCancel(hctx); err != nil {
		a.Log.Error("river hard stop did not finish", "err", err)
	}
}

// publishEventSink makes a.EventSink visible to the forwarding proxy.
func (a *App) publishEventSink() error {
	s := a.EventSink
	if s == nil {
		return nil
	}
	if _, isProxy := s.(eventSinkProxy); isProxy {
		return errors.New("app: EventSink must be the messaging implementation, not ProviderDeps().Sink")
	}
	a.sink.Store(&s)
	return nil
}

// eventSinkProxy forwards push events to the published App.EventSink.
type eventSinkProxy struct{ a *App }

func (p eventSinkProxy) target() (providers.EventSink, error) {
	if s := p.a.sink.Load(); s != nil {
		return *s, nil
	}
	return nil, ErrEventSinkNotWired
}

// HandleStatus implements providers.EventSink.
func (p eventSinkProxy) HandleStatus(ctx context.Context, accountID string, u providers.StatusUpdate) error {
	s, err := p.target()
	if err != nil {
		return err
	}
	return s.HandleStatus(ctx, accountID, u)
}

// HandleInbound implements providers.EventSink.
func (p eventSinkProxy) HandleInbound(ctx context.Context, m providers.InboundMessage) error {
	s, err := p.target()
	if err != nil {
		return err
	}
	return s.HandleInbound(ctx, m)
}

// closePool closes pool but gives up waiting after timeout: pgxpool.Close
// blocks until every checked-out connection is returned, and a stuck
// holder must not keep the process from exiting.
func closePool(pool *pgxpool.Pool, log *slog.Logger, timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		pool.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		log.Error("database pool close timed out; connections still checked out", "timeout", timeout)
	}
}

func orDefault(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}
