package notify

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/platform/logx"
)

// Queue is the River queue of SMS/email deliveries (worked by cmd/worker).
const Queue = "notify"

// QueueWorkers sizes Queue in cmd/worker.
const QueueWorkers = 2

// MaxDeliveryAttempts bounds the attempts of one delivery job.
const MaxDeliveryAttempts = 5

// DeliverArgs is the River job that sends one notify_deliveries row.
type DeliverArgs struct {
	DeliveryID string `json:"deliveryId"`
}

// Kind implements river.JobArgs.
func (DeliverArgs) Kind() string { return "notify.deliver" }

// InsertOpts implements river.JobArgsWithInsertOpts.
func (DeliverArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: Queue, MaxAttempts: MaxDeliveryAttempts, Priority: jobs.PriorityTransactional}
}

var _ river.JobArgsWithInsertOpts = DeliverArgs{}

// DeliverWorker sends one delivery.
type DeliverWorker struct {
	river.WorkerDefaults[DeliverArgs]
	S *Service
}

// Timeout bounds one delivery (one messaging intake).
func (w *DeliverWorker) Timeout(*river.Job[DeliverArgs]) time.Duration { return 30 * time.Second }

// Work sends the delivery once: an SMS through the SMSSender, an email is
// recorded as skipped (no email transport yet; dev/test read it in the dev
// outbox). A permanent refusal (4xx from messaging) or the last attempt
// marks it failed; other errors are retried.
func (w *DeliverWorker) Work(ctx context.Context, job *river.Job[DeliverArgs]) error {
	s := w.S
	var channel, to, body, status string
	err := s.pool.QueryRow(ctx, `SELECT channel, recipient, body, status FROM notify_deliveries WHERE id = $1`,
		job.Args.DeliveryID).Scan(&channel, &to, &body, &status)
	if db.IsNotFound(err) || (err == nil && status != "pending") {
		return nil
	}
	if err != nil {
		return err
	}
	switch {
	case channel == "email":
		return s.finish(ctx, job.Args.DeliveryID, "skipped", "email transport not configured")
	case s.sms == nil && s.cfg.DevOutbox:
		return s.finish(ctx, job.Args.DeliveryID, "skipped", "dev outbox only")
	case s.sms == nil:
		return s.finish(ctx, job.Args.DeliveryID, "failed", ErrNoSMSSender.Error())
	}
	if _, err := s.pool.Exec(ctx, `UPDATE notify_deliveries SET attempts = attempts + 1 WHERE id = $1`, job.Args.DeliveryID); err != nil {
		return err
	}
	err = s.sms.SendSMS(ctx, to, body, "notify:"+job.Args.DeliveryID)
	if err == nil {
		return s.finish(ctx, job.Args.DeliveryID, "sent", "")
	}
	var he *httpx.Error
	permanent := errors.As(err, &he) && he.Status >= 400 && he.Status < 500
	if permanent || job.Attempt >= job.MaxAttempts {
		s.log.WarnContext(ctx, "system SMS not sent", logx.MSISDN("to", to), "delivery_id", job.Args.DeliveryID, "err", err)
		if ferr := s.finish(ctx, job.Args.DeliveryID, "failed", truncate(err.Error(), 300)); ferr != nil {
			return ferr
		}
		return river.JobCancel(err)
	}
	return fmt.Errorf("notify: send sms: %w", err)
}

// finish records the final status of a delivery.
func (s *Service) finish(ctx context.Context, id, status, reason string) error {
	var sentAt any
	if status == "sent" {
		sentAt = s.now()
	}
	_, err := s.pool.Exec(ctx, `UPDATE notify_deliveries SET status = $2, error = $3, sent_at = $4 WHERE id = $1 AND status = 'pending'`,
		id, status, nullStr(reason), sentAt)
	return err
}

func truncate(v string, n int) string {
	if len(v) <= n {
		return v
	}
	return v[:n]
}

// ---------------------------------------------------------------- housekeeping

// Retention of notify rows.
const (
	challengeRetention = 24 * time.Hour
	outboxRetention    = 7 * 24 * time.Hour
	deliveryRetention  = 90 * 24 * time.Hour
)

// CleanupArgs is the periodic job that deletes old one-time code
// challenges, dev outbox entries and finished deliveries.
type CleanupArgs struct{}

// Kind implements river.JobArgs.
func (CleanupArgs) Kind() string { return "notify.cleanup" }

// CleanupWorker works CleanupArgs.
type CleanupWorker struct {
	river.WorkerDefaults[CleanupArgs]
	S *Service
}

// Work deletes expired rows.
func (w *CleanupWorker) Work(ctx context.Context, _ *river.Job[CleanupArgs]) error {
	return w.S.Cleanup(ctx)
}

// Cleanup deletes one-time code challenges older than a day, dev outbox
// entries older than a week and finished deliveries older than 90 days.
func (s *Service) Cleanup(ctx context.Context) error {
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM notify_otp_challenges WHERE created_at < $1`, now.Add(-challengeRetention)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM notify_dev_outbox WHERE created_at < $1`, now.Add(-outboxRetention)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM notify_deliveries WHERE status <> 'pending' AND created_at < $1`, now.Add(-deliveryRetention))
		return err
	})
}

// RegisterWorkers adds the notify workers (delivery, cleanup, low-balance
// check). Call it in every process (app.AddWorkers).
func (s *Service) RegisterWorkers(w *river.Workers) error {
	return errors.Join(
		river.AddWorkerSafely(w, &DeliverWorker{S: s}),
		river.AddWorkerSafely(w, &CleanupWorker{S: s}),
		river.AddWorkerSafely(w, &LowBalanceWorker{S: s}),
	)
}

// PeriodicJobs are the notify periodic jobs (on jobs.QueueControl): the
// hourly cleanup and the hourly low-balance check.
func (s *Service) PeriodicJobs() []*river.PeriodicJob {
	opts := func() *river.InsertOpts {
		return &river.InsertOpts{Queue: jobs.QueueControl, Priority: jobs.PriorityBackground, MaxAttempts: 3}
	}
	return []*river.PeriodicJob{
		river.NewPeriodicJob(river.PeriodicInterval(time.Hour), func() (river.JobArgs, *river.InsertOpts) {
			return CleanupArgs{}, opts()
		}, &river.PeriodicJobOpts{ID: "notify.cleanup"}),
		river.NewPeriodicJob(river.PeriodicInterval(time.Hour), func() (river.JobArgs, *river.InsertOpts) {
			return LowBalanceArgs{}, opts()
		}, &river.PeriodicJobOpts{ID: "notify.low_balance", RunOnStart: true}),
	}
}
