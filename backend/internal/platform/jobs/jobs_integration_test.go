package jobs_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jobs"
)

type blockArgs struct{}

func (blockArgs) Kind() string { return "jobs_it_block" }

// blockWorker signals when it starts, then waits for release or ctx.
type blockWorker struct {
	river.WorkerDefaults[blockArgs]
	started  chan struct{}
	release  chan struct{}
	finished chan error // ctx error seen by the job (nil = released normally)
}

func (w *blockWorker) Work(ctx context.Context, _ *river.Job[blockArgs]) error {
	close(w.started)
	select {
	case <-w.release:
		w.finished <- nil
		return nil
	case <-ctx.Done():
		w.finished <- ctx.Err()
		return ctx.Err()
	}
}

type otherProcessArgs struct{}

func (otherProcessArgs) Kind() string { return "jobs_it_worked_elsewhere" }

func TestWorkerClientIntegration(t *testing.T) {
	pool := dbtest.New(t)
	log := slog.New(slog.DiscardHandler)

	bw := &blockWorker{started: make(chan struct{}), release: make(chan struct{}), finished: make(chan error, 1)}
	workers := river.NewWorkers()
	river.AddWorker(workers, bw)
	queue := jobs.SubmitQueue(ids.NewString()) // per-account queue names must be valid River names
	c, err := jobs.NewWorkerClient(pool, log, workers,
		map[string]river.QueueConfig{queue: {MaxWorkers: 1}},
		jobs.WithSoftStopTimeout(10*time.Second))
	if err != nil {
		t.Fatalf("NewWorkerClient: %v", err)
	}

	t.Run("inserts kinds registered only in other processes", func(t *testing.T) {
		if _, err := c.Insert(context.Background(), otherProcessArgs{}, &river.InsertOpts{Queue: jobs.QueueDLR}); err != nil {
			t.Fatalf("Insert unknown kind: %v", err)
		}
	})

	t.Run("cancelling the start context is a soft stop", func(t *testing.T) {
		startCtx, cancelStart := context.WithCancel(context.Background())
		defer cancelStart()
		if err := c.Start(startCtx); err != nil {
			t.Fatalf("Start: %v", err)
		}
		if _, err := c.Insert(context.Background(), blockArgs{}, &river.InsertOpts{Queue: queue, Priority: jobs.PriorityOTP}); err != nil {
			t.Fatalf("Insert: %v", err)
		}
		select {
		case <-bw.started:
		case <-time.After(15 * time.Second):
			t.Fatal("job never started")
		}

		cancelStart() // what SIGTERM does via signal.NotifyContext
		select {
		case err := <-bw.finished:
			t.Fatalf("running job was cancelled immediately (%v); want soft stop", err)
		case <-time.After(500 * time.Millisecond):
		}
		close(bw.release)
		if err := <-bw.finished; err != nil {
			t.Fatalf("job ctx err = %v, want nil", err)
		}

		stopCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := c.Stop(stopCtx); err != nil {
			t.Fatalf("Stop: %v", err)
		}
	})
}
