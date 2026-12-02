package messaging

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/routing"
)

// JobBatchSize is the maximum number of messages per submit/sandbox job.
// The submit worker re-chunks by the live adapter's Capabilities.
const JobBatchSize = 100

// SubmitArgs submits queued messages through one provider account. It is
// inserted into jobs.SubmitQueue(AccountID), worked by the process where
// that account's adapter lives.
type SubmitArgs struct {
	AccountID  string   `json:"accountId"`
	MessageIDs []string `json:"messageIds"`
}

// Kind implements river.JobArgs.
func (SubmitArgs) Kind() string { return "messaging.submit" }

// SandboxArgs simulates the outcome of sandbox (sk_test_) messages in
// process. Any working process may run it (jobs.QueueControl).
type SandboxArgs struct {
	MessageIDs []string `json:"messageIds"`
}

// Kind implements river.JobArgs.
func (SandboxArgs) Kind() string { return "messaging.sandbox" }

// SweepArgs is the periodic safety net: stuck SUBMITTING → AMBIGUOUS,
// queued messages of unusable accounts fail over, orphaned queued
// messages get a new submit job.
type SweepArgs struct{}

// Kind implements river.JobArgs.
func (SweepArgs) Kind() string { return "messaging.sweep" }

// RerouteArgs fails over the waiting messages of a provider account that
// is no longer usable (disabled or deleted): Service.RerouteAccount. It is
// inserted by the reconciler when an account leaves the active set and by
// the sweeper for any inactive account that still holds waiting messages,
// on jobs.QueueControl so any working process runs it even when the
// process that owned the account's queue is down. Unique per account while
// queued or running.
type RerouteArgs struct {
	AccountID string `json:"accountId"`
}

// Kind implements river.JobArgs.
func (RerouteArgs) Kind() string { return "messaging.reroute" }

// uniqueWhileQueued keeps one pending or running copy of a job (completed
// runs do not block the next one).
var uniqueWhileQueued = []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending,
	rivertype.JobStateRunning, rivertype.JobStateRetryable, rivertype.JobStateScheduled}

func rerouteJob(accountID string) (RerouteArgs, *river.InsertOpts) {
	return RerouteArgs{AccountID: accountID}, &river.InsertOpts{Queue: jobs.QueueControl, Priority: jobs.PriorityOTP,
		MaxAttempts: 10, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: uniqueWhileQueued}}
}

// priorityOf maps a traffic class to a River priority (OTP first).
func priorityOf(c routing.TrafficClass) int {
	switch c {
	case routing.ClassOTP:
		return jobs.PriorityOTP
	case routing.ClassTransactional:
		return jobs.PriorityTransactional
	}
	return jobs.PriorityBulk
}

func submitJob(accountID string, ids []string, class routing.TrafficClass, at *time.Time) river.InsertManyParams {
	opts := &river.InsertOpts{Queue: jobs.SubmitQueue(accountID), Priority: priorityOf(class), MaxAttempts: 10}
	if at != nil {
		opts.ScheduledAt = *at
	}
	return river.InsertManyParams{Args: SubmitArgs{AccountID: accountID, MessageIDs: ids}, InsertOpts: opts}
}

func sandboxJob(ids []string, at *time.Time) river.InsertManyParams {
	opts := &river.InsertOpts{Queue: jobs.QueueControl, Priority: jobs.PriorityTransactional, MaxAttempts: 10}
	if at != nil {
		opts.ScheduledAt = *at
	}
	return river.InsertManyParams{Args: SandboxArgs{MessageIDs: ids}, InsertOpts: opts}
}

// completeTx marks the running job completed in tx (river.JobCompleteTx)
// when it runs under a River client; a direct Work call in a unit test has
// none and is left to the caller.
func completeTx[T river.JobArgs](ctx context.Context, tx pgx.Tx, job *river.Job[T]) error {
	if job == nil || job.JobRow == nil {
		return nil
	}
	if _, err := river.ClientFromContextSafely[pgx.Tx](ctx); err != nil {
		return nil
	}
	_, err := river.JobCompleteTx[*riverpgxv5.Driver, pgx.Tx, T](ctx, tx, job)
	return err
}

// chunkIDs splits ids into slices of at most n.
func chunkIDs(ids []string, n int) [][]string {
	var out [][]string
	for len(ids) > n {
		out = append(out, ids[:n])
		ids = ids[n:]
	}
	if len(ids) > 0 {
		out = append(out, ids)
	}
	return out
}
