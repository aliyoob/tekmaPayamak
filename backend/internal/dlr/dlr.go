package dlr

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
)

// Schedules (offsets from submit). After the last offset the next check is
// the expiry.
var (
	// NormalSchedule: 15s, 1m, 3m, 10m, 30m, 2h, 6h, 24h, 48h (plan §5.1).
	NormalSchedule = []time.Duration{15 * time.Second, time.Minute, 3 * time.Minute, 10 * time.Minute,
		30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 24 * time.Hour, 48 * time.Hour}
	// FastSchedule for OTP: denser at the start.
	FastSchedule = []time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute,
		2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour,
		24 * time.Hour, 48 * time.Hour}
	// ExpireAfter: no final report by then → EXPIRED.
	ExpireAfter = 72 * time.Hour
	// NotFoundLimit: consecutive "no such record" answers → UNKNOWN.
	NotFoundLimit = 3
	// lease bounds how long a claimed poll stays invisible to other runs.
	lease = 2 * time.Minute
	// maxBatchesPerRun bounds one poll run per account.
	maxBatchesPerRun = 50
	// PollInterval of the periodic poll job.
	PollInterval = 10 * time.Second
)

// ProviderGetter resolves adapters (providers.Manager).
type ProviderGetter interface {
	Get(acc providers.Account) (providers.Adapter, error)
}

// Service implements messaging.DLRScheduler and runs the poller.
type Service struct {
	DB        *pgxpool.Pool
	Jobs      *jobs.Client
	Messages  *messaging.Service
	Accounts  provideraccounts.Store
	Providers ProviderGetter
	// Placement says where adapters of a kind are built; the poller only
	// builds PlacementAnyProcess kinds (it runs in cmd/worker).
	Placement func(providers.Kind) providers.Placement
	Log       *slog.Logger
	Clock     clock.Clock
}

func (s *Service) now() time.Time { return s.Clock.Now() }

// nextPoll is the next check time after attempts polls.
func nextPoll(submitted time.Time, attempts int, fast, push bool) time.Time {
	if push {
		return submitted.Add(ExpireAfter)
	}
	sched := NormalSchedule
	if fast {
		sched = FastSchedule
	}
	if attempts < len(sched) {
		return submitted.Add(sched[attempts])
	}
	return submitted.Add(ExpireAfter)
}

// Schedule implements messaging.DLRScheduler (called in the submit
// transaction). A message already scheduled keeps its row, updated with
// the new refs.
func (s *Service) Schedule(ctx context.Context, tx pgx.Tx, items []messaging.DLRItem) error {
	for _, it := range items {
		_, err := tx.Exec(ctx, `INSERT INTO dlr_polls (message_id, account_id, batch_ref, provider_ref, msisdn,
			submitted_at, next_poll_at, attempts, not_found, fast, push) VALUES ($1,$2,$3,$4,$5,$6,$7,0,0,$8,$9)
			ON CONFLICT (message_id) DO UPDATE SET account_id = EXCLUDED.account_id, batch_ref = EXCLUDED.batch_ref,
			provider_ref = EXCLUDED.provider_ref, submitted_at = EXCLUDED.submitted_at, next_poll_at = EXCLUDED.next_poll_at,
			attempts = 0, not_found = 0, fast = EXCLUDED.fast, push = EXCLUDED.push`,
			it.MessageID, it.AccountID, it.BatchRef, it.ProviderRef, it.MSISDN, it.SubmittedAt,
			nextPoll(it.SubmittedAt, 0, it.Fast, it.Push), it.Fast, it.Push)
		if err != nil {
			return fmt.Errorf("dlr: schedule: %w", err)
		}
	}
	return nil
}

// EnsureExpiry implements messaging.DLRScheduler: an expiry-only row,
// unless the message already has a schedule.
func (s *Service) EnsureExpiry(ctx context.Context, tx pgx.Tx, it messaging.DLRItem) error {
	_, err := tx.Exec(ctx, `INSERT INTO dlr_polls (message_id, account_id, batch_ref, provider_ref, msisdn,
		submitted_at, next_poll_at, attempts, not_found, fast, push) VALUES ($1,$2,$3,$4,$5,$6,$7,0,0,false,true)
		ON CONFLICT (message_id) DO NOTHING`,
		it.MessageID, it.AccountID, it.BatchRef, it.ProviderRef, it.MSISDN, it.SubmittedAt, it.SubmittedAt.Add(ExpireAfter))
	if err != nil {
		return fmt.Errorf("dlr: ensure expiry: %w", err)
	}
	return nil
}

// Forget implements messaging.DLRScheduler.
func (s *Service) Forget(ctx context.Context, tx pgx.Tx, messageIDs []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM dlr_polls WHERE message_id = ANY($1::uuid[])`, messageIDs); err != nil {
		return fmt.Errorf("dlr: forget: %w", err)
	}
	return nil
}

// ---- jobs

// PollArgs is the periodic poll run (queue dlr, cmd/worker).
type PollArgs struct{}

// Kind implements river.JobArgs.
func (PollArgs) Kind() string { return "dlr.poll" }

// InsertOpts keeps at most one pending run.
func (PollArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: jobs.QueueDLR, Priority: jobs.PriorityBackground, MaxAttempts: 3,
		UniqueOpts: river.UniqueOpts{ByState: OneAtATime}}
}

// OneAtATime are the unique states that keep a single pending or running
// copy of a periodic job (completed runs do not block the next one).
var OneAtATime = []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending,
	rivertype.JobStateRunning, rivertype.JobStateRetryable, rivertype.JobStateScheduled}

// PushArgs carries one pushed status update (EventSink.HandleStatus).
type PushArgs struct {
	AccountID string                 `json:"accountId"`
	Update    providers.StatusUpdate `json:"update"`
}

// Kind implements river.JobArgs.
func (PushArgs) Kind() string { return "dlr.push" }

// InsertOpts: queue dlr, retried for a day (a report that races the submit
// worker is retried until the message is SUBMITTED).
func (PushArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: jobs.QueueDLR, Priority: jobs.PriorityTransactional, MaxAttempts: 20}
}

// EnqueuePush persists a pushed status update as a job. The adapter
// acknowledges the PDU only after this returns nil.
func (s *Service) EnqueuePush(ctx context.Context, accountID string, u providers.StatusUpdate) error {
	_, err := s.Jobs.Insert(ctx, PushArgs{AccountID: accountID, Update: u}, nil)
	if err != nil {
		return fmt.Errorf("dlr: enqueue push: %w", err)
	}
	return nil
}

// RegisterWorkers adds the poll and push workers.
func (s *Service) RegisterWorkers(w *river.Workers) error {
	if err := river.AddWorkerSafely(w, &pollWorker{s: s}); err != nil {
		return err
	}
	return river.AddWorkerSafely(w, &pushWorker{s: s})
}

// PeriodicJob is the poll schedule (register on every process; only the
// leader enqueues).
func (s *Service) PeriodicJob() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(PollInterval), func() (river.JobArgs, *river.InsertOpts) {
		return PollArgs{}, nil
	}, &river.PeriodicJobOpts{ID: "dlr.poll", RunOnStart: true})
}

type pollWorker struct {
	river.WorkerDefaults[PollArgs]
	s *Service
}

func (w *pollWorker) Timeout(*river.Job[PollArgs]) time.Duration { return 5 * time.Minute }

func (w *pollWorker) Work(ctx context.Context, _ *river.Job[PollArgs]) error {
	return w.s.PollOnce(ctx)
}

type pushWorker struct {
	river.WorkerDefaults[PushArgs]
	s *Service
}

func (w *pushWorker) Work(ctx context.Context, job *river.Job[PushArgs]) error {
	return w.s.ApplyPush(ctx, job.Args)
}

// ApplyPush applies one pushed status update (the dlr.push job). A report
// for a message that is not SUBMITTED yet is snoozed and retried.
func (s *Service) ApplyPush(ctx context.Context, a PushArgs) error {
	return db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		_, _, err := s.Messages.ApplyProviderStatus(ctx, tx, a.AccountID, a.Update, "dlr.push")
		if errors.Is(err, messaging.ErrTooEarly) {
			return river.JobSnooze(5 * time.Second)
		}
		return err
	})
}

// ---- polling

type pollRow struct {
	messageID   string
	accountID   string
	batchRef    string
	providerRef string
	msisdn      string
	submittedAt time.Time
	attempts    int
	notFound    int
	fast        bool
	push        bool
}

// PollOnce expires overdue rows, then polls every account with due rows.
func (s *Service) PollOnce(ctx context.Context) error {
	if err := s.expire(ctx); err != nil {
		return err
	}
	rows, err := s.DB.Query(ctx, `SELECT DISTINCT account_id FROM dlr_polls WHERE next_poll_at <= $1 AND NOT push`, s.now())
	if err != nil {
		return fmt.Errorf("dlr: due accounts: %w", err)
	}
	accounts, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	var errs []error
	for _, acc := range accounts {
		if err := s.pollAccount(ctx, acc); err != nil {
			s.Log.ErrorContext(ctx, "dlr poll failed", "account", acc, "err", err)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// expire applies EXPIRED to rows submitted more than ExpireAfter ago.
func (s *Service) expire(ctx context.Context) error {
	rows, err := s.DB.Query(ctx, `SELECT message_id, account_id FROM dlr_polls WHERE submitted_at <= $1 LIMIT 500`,
		s.now().Add(-ExpireAfter))
	if err != nil {
		return fmt.Errorf("dlr: expire: %w", err)
	}
	type rowT struct{ msg, acc string }
	var due []rowT
	for rows.Next() {
		var r rowT
		if err := rows.Scan(&r.msg, &r.acc); err != nil {
			rows.Close()
			return err
		}
		due = append(due, r)
	}
	rows.Close()
	for _, r := range due {
		err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
			amb, err := s.isAmbiguous(ctx, tx, r.msg)
			if err != nil {
				return err
			}
			if amb {
				// An operator decides AMBIGUOUS messages; expiry would charge
				// for a send that may never have happened. Stop polling only.
				_, err := tx.Exec(ctx, `DELETE FROM dlr_polls WHERE message_id = $1`, r.msg)
				return err
			}
			_, _, err = s.Messages.ApplyProviderStatus(ctx, tx, r.acc, providers.StatusUpdate{MessageID: r.msg,
				Status: providers.StatusExpired, RawCode: "dlr.expired", OccurredAt: s.now()}, "dlr.expiry")
			if err != nil && !errors.Is(err, messaging.ErrTooEarly) {
				return err
			}
			_, err = tx.Exec(ctx, `DELETE FROM dlr_polls WHERE message_id = $1`, r.msg)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) isAmbiguous(ctx context.Context, tx pgx.Tx, messageID string) (bool, error) {
	var st string
	err := tx.QueryRow(ctx, `SELECT status FROM messages WHERE id = $1`, messageID).Scan(&st)
	if db.IsNotFound(err) {
		return false, nil
	}
	return providers.Status(st) == providers.StatusAmbiguous, err
}

func (s *Service) pollAccount(ctx context.Context, accID string) error {
	rec, err := s.Accounts.Get(ctx, s.DB, accID)
	if errors.Is(err, provideraccounts.ErrNotFound) || (err == nil && s.Placement != nil && s.Placement(rec.Kind) != providers.PlacementAnyProcess) {
		// Deleted account, or one this process cannot build: expiry only.
		return s.toPush(ctx, accID)
	}
	if err != nil {
		return err
	}
	ad, err := s.Providers.Get(rec.Account)
	if err != nil {
		return fmt.Errorf("dlr: adapter: %w", err)
	}
	puller, ok := ad.(providers.DLRPuller)
	if !ok {
		return s.toPush(ctx, accID)
	}
	batch := puller.MaxDLRBatch()
	if batch <= 0 {
		batch = 100
	}
	for range maxBatchesPerRun {
		claimed, err := s.claim(ctx, accID, batch)
		if err != nil || len(claimed) == 0 {
			return err
		}
		q := make([]providers.DLRQuery, len(claimed))
		for i, r := range claimed {
			q[i] = providers.DLRQuery{MessageID: r.messageID, BatchRef: r.batchRef, ProviderRef: r.providerRef,
				MSISDN: r.msisdn, SubmittedAt: r.submittedAt}
		}
		updates, err := puller.PullDLR(ctx, q)
		if err != nil {
			// Claimed rows become due again when the lease ends.
			return fmt.Errorf("dlr: pull: %w", err)
		}
		if err := s.apply(ctx, accID, claimed, updates); err != nil {
			return err
		}
		if len(claimed) < batch {
			return nil
		}
	}
	return nil
}

// toPush turns an account's rows into expiry-only rows.
func (s *Service) toPush(ctx context.Context, accID string) error {
	_, err := s.DB.Exec(ctx, `UPDATE dlr_polls SET push = true, next_poll_at = submitted_at + $2::interval
		WHERE account_id = $1 AND NOT push`, accID, ExpireAfter)
	return err
}

// claim leases up to n due rows of accID.
func (s *Service) claim(ctx context.Context, accID string, n int) ([]pollRow, error) {
	now := s.now()
	rows, err := s.DB.Query(ctx, `UPDATE dlr_polls SET next_poll_at = $3
		WHERE message_id IN (SELECT message_id FROM dlr_polls WHERE account_id = $1 AND NOT push AND next_poll_at <= $2
			ORDER BY next_poll_at LIMIT $4 FOR UPDATE SKIP LOCKED)
		RETURNING message_id, account_id, batch_ref, provider_ref, msisdn, submitted_at, attempts, not_found, fast, push`,
		accID, now, now.Add(lease), n)
	if err != nil {
		return nil, fmt.Errorf("dlr: claim: %w", err)
	}
	defer rows.Close()
	var out []pollRow
	for rows.Next() {
		var r pollRow
		if err := rows.Scan(&r.messageID, &r.accountID, &r.batchRef, &r.providerRef, &r.msisdn, &r.submittedAt,
			&r.attempts, &r.notFound, &r.fast, &r.push); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// apply records one PullDLR answer: updates go through messaging; rows
// without a final status are rescheduled; NotFoundLimit consecutive
// NotFound answers become UNKNOWN.
func (s *Service) apply(ctx context.Context, accID string, claimed []pollRow, updates []providers.StatusUpdate) error {
	byMsg := map[string]providers.StatusUpdate{}
	byBatch := map[string]providers.StatusUpdate{}
	for _, u := range updates {
		if u.MessageID != "" {
			byMsg[u.MessageID] = u
		} else {
			byBatch[u.BatchRef+"|"+u.MSISDN] = u
		}
	}
	return db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		for _, r := range claimed {
			u, ok := byMsg[r.messageID]
			if !ok {
				u, ok = byBatch[r.batchRef+"|"+r.msisdn]
			}
			notFound := 0
			final := false
			if ok {
				u.MessageID = r.messageID
				if u.NotFound {
					notFound = r.notFound + 1
					if notFound >= NotFoundLimit {
						amb, err := s.isAmbiguous(ctx, tx, r.messageID)
						if err != nil {
							return err
						}
						if amb {
							// The provider has no record of a message whose send is
							// uncertain: strong evidence it never left, so never
							// charge it as UNKNOWN. Stop polling; an operator
							// resolves it (the admin AMBIGUOUS queue).
							s.Log.WarnContext(ctx, "AMBIGUOUS message unknown to the provider; resolve as failed",
								"message", r.messageID, "account", accID)
							if _, err := tx.Exec(ctx, `DELETE FROM dlr_polls WHERE message_id = $1`, r.messageID); err != nil {
								return err
							}
							continue
						}
						u = providers.StatusUpdate{MessageID: r.messageID, Status: providers.StatusUnknown,
							RawCode: u.RawCode, OccurredAt: s.now()}
					}
				}
				if u.Status != "" {
					m, _, err := s.Messages.ApplyProviderStatus(ctx, tx, accID, u, "dlr.poll")
					if err != nil && !errors.Is(err, messaging.ErrTooEarly) {
						return err
					}
					final = m == nil || m.Status.IsFinal()
				}
			}
			if final {
				if _, err := tx.Exec(ctx, `DELETE FROM dlr_polls WHERE message_id = $1`, r.messageID); err != nil {
					return err
				}
				continue
			}
			next := nextPoll(r.submittedAt, r.attempts+1, r.fast, false)
			if _, err := tx.Exec(ctx, `UPDATE dlr_polls SET attempts = attempts + 1, not_found = $2, next_poll_at = $3
				WHERE message_id = $1`, r.messageID, notFound, next); err != nil {
				return err
			}
		}
		return nil
	})
}
