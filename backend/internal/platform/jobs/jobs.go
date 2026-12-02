// Package jobs wires River (Postgres-backed job queue) for the whole
// backend. River replaces RabbitMQ for the MVP: it needs no extra
// infrastructure and InsertTx gives a transactional outbox for free
// (a message row and its send job commit or roll back together).
// See docs/adr/0001-foundation.md.
//
// Conventions:
//   - Each module exposes RegisterWorkers(w *river.Workers, deps ...) and
//     enqueues with Client.InsertTx inside the caller's transaction.
//   - Queue names are constants below; provider submit queues are per
//     provider account: SubmitQueue(accountID).
//   - Job args structs live in the owning module and implement Kind().
//   - Every worker client skips River's "unknown job kind" insert check, so
//     a process may enqueue kinds that another process works (e.g. the SMPP
//     gateway enqueuing DLR processing worked by cmd/worker), including via
//     river.ClientFromContext inside a worker.
//
// Shutdown: worker clients use a soft stop (Config.SoftStopTimeout). On
// stop, River stops fetching, lets running jobs finish for up to the soft
// stop timeout, and only then cancels their contexts. The timeout must
// exceed the provider HTTP timeout so an in-flight submit is not cut off
// (a cancelled PishgamRayan submit is AMBIGUOUS and needs manual review).
package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

// Well-known queues. Each traffic class that must not wait behind another
// gets its own queue (and worker pool). Provider submits are the exception:
// they are queued per provider account (SubmitQueue), so OTP and bulk
// submits to the same account share one queue and are ordered by job
// priority instead (PriorityOTP … PriorityBulk). Priority decides which
// available job is fetched next; it does not preempt running jobs, so
// submit workers should keep bulk batches short.
const (
	QueueDefault  = river.QueueDefault
	QueueOTP      = "otp"
	QueueTransact = "transactional"
	QueueBulk     = "bulk"
	QueueDLR      = "dlr"
	QueueInbound  = "inbound"
	QueueWebhooks = "webhooks"
	QueueSync     = "sync" // provider credit/lines/voice/smart syncing

	// QueueControl is worked by every working process (cmd/worker and
	// cmd/smpp-gateway): app.StartWorkers declares it automatically, so the
	// River client always starts, even with zero provider accounts, and
	// queues ensured later (app.EnsureQueue) take effect without a restart.
	// Workers may be registered for it, but because every working process
	// fetches from it, a job inserted here runs in whichever process
	// fetches it first: use it only for jobs that may run in any working
	// process. Work that must happen in each process (reconciling that
	// process's submit queues and adapters) belongs in app.AddBackground.
	QueueControl = "control"
)

// Job priorities (river.InsertOpts.Priority; 1 is fetched first). Use them
// for every job inserted into a SubmitQueue so OTP overtakes queued bulk.
const (
	PriorityOTP           = 1
	PriorityTransactional = 2
	PriorityBulk          = 3
	PriorityBackground    = 4
)

// DefaultSoftStopTimeout is used when a worker client is built without
// WithSoftStopTimeout. It matches config.DefaultWorkerSoftStopTimeout.
const DefaultSoftStopTimeout = 45 * time.Second

// SubmitQueue is the queue consumed for one provider account. HTTP
// providers are consumed by cmd/worker; SMPP accounts by cmd/smpp-gateway,
// which holds the binds. Insert with the Priority* constants above.
func SubmitQueue(providerAccountID string) string { return "submit_" + providerAccountID }

// DefaultSubmitWorkers is the submit queue size (River MaxWorkers) of a
// provider account without maxConcurrency; MaxSubmitWorkers caps it.
const (
	DefaultSubmitWorkers = 4
	MaxSubmitWorkers     = 100
)

// SubmitWorkers is the size of a provider account's submit queue for its
// maxConcurrency (provideraccounts.Record.MaxConcurrency; 0 = default):
// the number of submit jobs, so of concurrent provider calls, this process
// runs for the account. Every loop that declares submit queues (messaging's
// reconciler, the SMPP binder) must size them with it, so they never
// disagree about a queue's size.
func SubmitWorkers(maxConcurrency int) int {
	if maxConcurrency <= 0 {
		return DefaultSubmitWorkers
	}
	return min(maxConcurrency, MaxSubmitWorkers)
}

// queueNameRE mirrors River's queue name rule (river client.go nameRegex).
var queueNameRE = regexp.MustCompile(`^(?:[a-z0-9])+(?:[_|\-]?[a-z0-9]+)*$`)

// ValidateQueue applies River's rules for a queue declaration: the name is
// 1–64 lowercase letters/digits separated by single '_' or '-', and
// maxWorkers is 1..river.QueueNumWorkersMax. Checking early turns a bad
// declaration into an error for that queue instead of a failure to build
// the whole worker client.
func ValidateQueue(name string, maxWorkers int) error {
	if name == "" || len(name) > 64 || !queueNameRE.MatchString(name) {
		return fmt.Errorf("jobs: invalid queue name %q", name)
	}
	if maxWorkers < 1 || maxWorkers > river.QueueNumWorkersMax {
		return fmt.Errorf("jobs: queue %q: max workers %d out of range 1..%d", name, maxWorkers, river.QueueNumWorkersMax)
	}
	return nil
}

// Client is the River client type used across the codebase.
type Client = river.Client[pgx.Tx]

// NewInsertOnly returns a client that can only enqueue jobs. It never
// checks job kinds, so it can enqueue anything. This is the client every
// process exposes as App.Jobs.
func NewInsertOnly(pool *pgxpool.Pool, log *slog.Logger) (*Client, error) {
	c, err := river.NewClient(riverpgxv5.New(pool), &river.Config{Logger: log})
	if err != nil {
		return nil, fmt.Errorf("jobs: new insert-only client: %w", err)
	}
	return c, nil
}

// WorkerOption adjusts the River configuration of a worker client before
// it is built.
type WorkerOption func(*river.Config)

// WithSoftStopTimeout sets how long running jobs may continue after a stop
// is requested (Stop, or cancelling the context passed to Start) before
// their contexts are cancelled. d <= 0 keeps DefaultSoftStopTimeout.
func WithSoftStopTimeout(d time.Duration) WorkerOption {
	return func(c *river.Config) {
		if d > 0 {
			c.SoftStopTimeout = d
		}
	}
}

// WithPeriodicJobs schedules periodic jobs. Only the elected River leader
// enqueues them, so they must be registered identically in every process
// that may lead (see WithLeaderElectionDisabled). Give each job a stable
// river.PeriodicJobOpts.ID.
func WithPeriodicJobs(jobs ...*river.PeriodicJob) WorkerOption {
	return func(c *river.Config) { c.PeriodicJobs = append(c.PeriodicJobs, jobs...) }
}

// WithLeaderElectionDisabled keeps this client out of leader election: it
// works its queues but never runs maintenance (scheduling, retries, stuck
// job rescue, periodic jobs). Another process must lead; the leader must
// have every job kind registered because its rescuer discards stuck jobs of
// kinds it does not know. Periodic jobs are dropped from such a client.
func WithLeaderElectionDisabled() WorkerOption {
	return func(c *river.Config) { c.LeaderElectionDisabled = true }
}

// NewWorkerClient returns a client that works the given queues with the
// given workers. Defaults: SoftStopTimeout = DefaultSoftStopTimeout and
// SkipUnknownJobCheck = true (see the package doc); opts are applied after
// the defaults.
func NewWorkerClient(pool *pgxpool.Pool, log *slog.Logger, workers *river.Workers, queues map[string]river.QueueConfig, opts ...WorkerOption) (*Client, error) {
	cfg := workerConfig(log, workers, queues, opts...)
	c, err := river.NewClient(riverpgxv5.New(pool), cfg)
	if err != nil {
		return nil, fmt.Errorf("jobs: new worker client: %w", err)
	}
	return c, nil
}

// workerConfig builds the River config of a worker client.
func workerConfig(log *slog.Logger, workers *river.Workers, queues map[string]river.QueueConfig, opts ...WorkerOption) *river.Config {
	cfg := &river.Config{
		Logger:              log,
		Queues:              queues,
		Workers:             workers,
		SoftStopTimeout:     DefaultSoftStopTimeout,
		SkipUnknownJobCheck: true,
	}
	for _, o := range opts {
		o(cfg)
	}
	if cfg.LeaderElectionDisabled {
		cfg.PeriodicJobs = nil // River rejects periodic jobs on a non-leader client
	}
	return cfg
}

// Migrate applies River's own schema migrations (river_job, etc.).
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	m, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return fmt.Errorf("jobs: migrator: %w", err)
	}
	if _, err := m.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("jobs: migrate: %w", err)
	}
	return nil
}
