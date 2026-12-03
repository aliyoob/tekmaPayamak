package support

import (
	"context"
	"time"

	"github.com/riverqueue/river"

	"tekmapayamak/internal/platform/jobs"
)

// CleanupArgs is the hourly job that deletes attachments uploaded but
// never attached (support.attachment_cleanup).
type CleanupArgs struct{}

// Kind implements river.JobArgs.
func (CleanupArgs) Kind() string { return "support.attachment_cleanup" }

// CleanupWorker runs CleanupArgs.
type CleanupWorker struct {
	river.WorkerDefaults[CleanupArgs]
	S *Service
}

// Work deletes the stale uploads.
func (w *CleanupWorker) Work(ctx context.Context, _ *river.Job[CleanupArgs]) error {
	n, err := w.S.CleanupAttachments(ctx)
	if err == nil && n > 0 && w.S.Log != nil {
		w.S.Log.InfoContext(ctx, "support: deleted unattached uploads", "count", n)
	}
	return err
}

// PeriodicJob schedules the cleanup hourly on the control queue.
func PeriodicJob() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(time.Hour), func() (river.JobArgs, *river.InsertOpts) {
		return CleanupArgs{}, &river.InsertOpts{Queue: jobs.QueueControl, Priority: jobs.PriorityBackground, MaxAttempts: 3}
	}, &river.PeriodicJobOpts{ID: "support.attachment_cleanup"})
}
