package app

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jobs"
)

// echoArgs is worked by echoWorker, which reports the queue it ran on.
type echoArgs struct {
	Tag string `json:"tag"`
}

func (echoArgs) Kind() string { return "app_it_echo" }

type echoWorker struct {
	river.WorkerDefaults[echoArgs]
	seen chan string
}

func (w *echoWorker) Work(_ context.Context, j *river.Job[echoArgs]) error {
	w.seen <- j.Args.Tag
	return nil
}

// slowArgs runs for Hold, honouring (or ignoring) cancellation.
type slowArgs struct {
	Hold      time.Duration `json:"hold"`
	IgnoreCtx bool          `json:"ignoreCtx"`
}

func (slowArgs) Kind() string { return "app_it_slow" }

type slowWorker struct {
	river.WorkerDefaults[slowArgs]
	app      *App
	started  chan struct{}
	finished chan error
	release  chan struct{}
}

func (w *slowWorker) Work(ctx context.Context, j *river.Job[slowArgs]) error {
	if j.Args.IgnoreCtx {
		// Simulate a job stuck while holding a pool connection.
		conn, err := w.app.DB.Acquire(context.Background())
		if err != nil {
			return err
		}
		defer conn.Release()
		w.started <- struct{}{}
		<-w.release
		return nil
	}
	w.started <- struct{}{}
	select {
	case <-time.After(j.Args.Hold):
		w.finished <- nil
		return nil
	case <-ctx.Done():
		w.finished <- ctx.Err()
		return ctx.Err()
	}
}

func workerTestApp(t *testing.T, proc Process, softStop time.Duration) *App {
	t.Helper()
	pool := dbtest.New(t)
	log := slog.New(slog.DiscardHandler)
	a := newApp(proc, config.Config{WorkerSoftStopTimeout: softStop}, log)
	a.DB = pool
	jc, err := jobs.NewInsertOnly(pool, log)
	if err != nil {
		t.Fatal(err)
	}
	a.Jobs = jc
	a.OnClose(func() { closePool(pool, log, poolCloseTimeout) })
	return a
}

func waitTag(t *testing.T, ch <-chan string, want string) {
	t.Helper()
	deadline := time.After(20 * time.Second)
	for {
		select {
		case got := <-ch:
			if got == want {
				return
			}
		case <-deadline:
			t.Fatalf("job %q never ran", want)
		}
	}
}

func TestWorkersLifecycle(t *testing.T) {
	a := workerTestApp(t, ProcessWorker, 3*time.Second)
	insertsBefore := a.Jobs

	echo := &echoWorker{seen: make(chan string, 16)}
	slow := &slowWorker{app: a, started: make(chan struct{}, 1), finished: make(chan error, 1), release: make(chan struct{})}
	a.AddWorkers(func(w *river.Workers) error {
		if err := river.AddWorkerSafely(w, echo); err != nil {
			return err
		}
		return river.AddWorkerSafely(w, slow)
	})
	a.AddQueue(jobs.QueueDefault, 2)
	a.AddPeriodicJob(river.NewPeriodicJob(river.PeriodicInterval(time.Hour),
		func() (river.JobArgs, *river.InsertOpts) { return echoArgs{Tag: "periodic"}, nil },
		&river.PeriodicJobOpts{ID: "app_it_echo", RunOnStart: true}))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := a.StartWorkers(ctx); err != nil {
		t.Fatalf("StartWorkers: %v", err)
	}
	if a.Jobs != insertsBefore {
		t.Fatal("StartWorkers replaced a.Jobs; it must stay the insert-only client")
	}
	if err := a.StartWorkers(ctx); err == nil {
		t.Fatal("second StartWorkers succeeded")
	}

	t.Run("periodic job registered at wire time runs on the leader", func(t *testing.T) {
		waitTag(t, echo.seen, "periodic")
	})

	t.Run("queue ensured after start is worked", func(t *testing.T) {
		q := jobs.SubmitQueue("0192f5c4-7b1e-7c3a-9d2e-1f0a3b4c5d6e")
		if err := a.EnsureQueue(ctx, q, 1); err != nil {
			t.Fatalf("EnsureQueue: %v", err)
		}
		if err := a.EnsureQueue(ctx, q, 1); err != nil {
			t.Fatalf("EnsureQueue again: %v", err)
		}
		if _, err := a.Jobs.Insert(ctx, echoArgs{Tag: "late"}, &river.InsertOpts{Queue: q, Priority: jobs.PriorityOTP}); err != nil {
			t.Fatalf("Insert: %v", err)
		}
		waitTag(t, echo.seen, "late")
		if err := a.RemoveQueue(ctx, q); err != nil {
			t.Fatalf("RemoveQueue: %v", err)
		}
	})

	t.Run("EnsureQueue with another size resizes a worked queue", func(t *testing.T) {
		q := jobs.SubmitQueue("0192f5c4-7b1e-7c3a-9d2e-1f0a3b4c5d6f")
		if err := a.EnsureQueue(ctx, q, 1); err != nil {
			t.Fatalf("EnsureQueue: %v", err)
		}
		if a.ShuttingDown() {
			t.Fatal("ShuttingDown before any stop")
		}
		if err := a.EnsureQueue(ctx, q, 3); err != nil {
			t.Fatalf("EnsureQueue resize: %v", err)
		}
		a.mu.Lock()
		size := a.queues[q].MaxWorkers
		a.mu.Unlock()
		if size != 3 {
			t.Fatalf("queue size = %d, want 3", size)
		}
		if _, err := a.Jobs.Insert(ctx, echoArgs{Tag: "resized"}, &river.InsertOpts{Queue: q}); err != nil {
			t.Fatalf("Insert: %v", err)
		}
		waitTag(t, echo.seen, "resized")
		if err := a.RemoveQueue(ctx, q); err != nil {
			t.Fatalf("RemoveQueue: %v", err)
		}
	})

	t.Run("AddQueue after start behaves like EnsureQueue", func(t *testing.T) {
		a.AddQueue("late_added", 1)
		if _, err := a.Jobs.Insert(ctx, echoArgs{Tag: "late_added"}, &river.InsertOpts{Queue: "late_added"}); err != nil {
			t.Fatalf("Insert: %v", err)
		}
		waitTag(t, echo.seen, "late_added")
	})

	t.Run("signal is a soft stop: running job finishes", func(t *testing.T) {
		if _, err := a.Jobs.Insert(ctx, slowArgs{Hold: 700 * time.Millisecond}, nil); err != nil {
			t.Fatalf("Insert: %v", err)
		}
		select {
		case <-slow.started:
		case <-time.After(20 * time.Second):
			t.Fatal("slow job never started")
		}
		cancel() // SIGTERM in the mains
		if !a.ShuttingDown() {
			t.Fatal("ShuttingDown = false after the StartWorkers context ended")
		}
		done := make(chan struct{})
		go func() { a.Close(); close(done) }()
		if err := <-slow.finished; err != nil {
			t.Fatalf("running job saw %v; want it to finish within the soft stop timeout", err)
		}
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			t.Fatal("Close did not return")
		}
	})
}

func TestWorkersCloseIsBoundedWithStuckJob(t *testing.T) {
	oldGrace, oldHard, oldPool := workerStopGrace, workerHardStopTimeout, poolCloseTimeout
	workerStopGrace, workerHardStopTimeout, poolCloseTimeout = 200*time.Millisecond, 200*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { workerStopGrace, workerHardStopTimeout, poolCloseTimeout = oldGrace, oldHard, oldPool })

	a := workerTestApp(t, ProcessSMPPGateway, 300*time.Millisecond)
	slow := &slowWorker{app: a, started: make(chan struct{}, 1), finished: make(chan error, 1), release: make(chan struct{})}
	a.AddWorkers(func(w *river.Workers) error { return river.AddWorkerSafely(w, slow) })
	a.AddQueue(jobs.QueueDefault, 1)
	// Ignored in the gateway (non-leader): must not make StartWorkers fail.
	a.AddPeriodicJob(river.NewPeriodicJob(river.PeriodicInterval(time.Hour),
		func() (river.JobArgs, *river.InsertOpts) { return slowArgs{}, nil }, &river.PeriodicJobOpts{ID: "ignored"}))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := a.StartWorkers(ctx); err != nil {
		t.Fatalf("StartWorkers: %v", err)
	}
	if _, err := a.Jobs.Insert(ctx, slowArgs{IgnoreCtx: true}, nil); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	select {
	case <-slow.started:
	case <-time.After(20 * time.Second):
		t.Fatal("stuck job never started")
	}
	defer close(slow.release) // let the stuck job go before dbtest drops the database

	start := time.Now()
	a.Close()
	// soft stop + grace + hard stop + pool close = 1s; allow slack.
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("Close took %s with a stuck job; must be bounded", d)
	}
}

func newSlowWorker(a *App) *slowWorker {
	return &slowWorker{app: a, started: make(chan struct{}, 1), finished: make(chan error, 1), release: make(chan struct{})}
}

func waitStarted(t *testing.T, w *slowWorker) {
	t.Helper()
	select {
	case <-w.started:
	case <-time.After(20 * time.Second):
		t.Fatal("slow job never started")
	}
}

// A gateway with zero SMPP accounts declares no queue at wire time; the
// control queue still starts River, so queues ensured later are worked.
func TestControlQueueStartsWorkersWithoutQueues(t *testing.T) {
	a := workerTestApp(t, ProcessSMPPGateway, 3*time.Second)
	echo := &echoWorker{seen: make(chan string, 16)}
	a.AddWorkers(func(w *river.Workers) error { return river.AddWorkerSafely(w, echo) })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := a.StartWorkers(ctx); err != nil {
		t.Fatalf("StartWorkers without queues: %v", err)
	}
	defer a.Close()
	if got := a.queues[jobs.QueueControl].MaxWorkers; got != controlQueueWorkers {
		t.Fatalf("control queue workers = %d, want %d", got, controlQueueWorkers)
	}
	if _, err := a.Jobs.Insert(ctx, echoArgs{Tag: "control"}, &river.InsertOpts{Queue: jobs.QueueControl}); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	waitTag(t, echo.seen, "control")

	q := jobs.SubmitQueue(ids.NewString())
	if err := a.EnsureQueue(ctx, q, 1); err != nil {
		t.Fatalf("EnsureQueue: %v", err)
	}
	if _, err := a.Jobs.Insert(ctx, echoArgs{Tag: "smpp-account"}, &river.InsertOpts{Queue: q}); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	waitTag(t, echo.seen, "smpp-account")
}

// An account disabled while a submit runs (RemoveQueue times out) and
// re-enabled later must be worked again (EnsureQueue finishes the removal).
func TestRemoveQueueTimeoutThenEnsureQueue(t *testing.T) {
	a := workerTestApp(t, ProcessWorker, 10*time.Second)
	echo := &echoWorker{seen: make(chan string, 16)}
	slow := newSlowWorker(a)
	a.AddWorkers(func(w *river.Workers) error {
		if err := river.AddWorkerSafely(w, echo); err != nil {
			return err
		}
		return river.AddWorkerSafely(w, slow)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := a.StartWorkers(ctx); err != nil {
		t.Fatalf("StartWorkers: %v", err)
	}
	defer a.Close()

	q := jobs.SubmitQueue(ids.NewString())
	if err := a.EnsureQueue(ctx, q, 1); err != nil {
		t.Fatalf("EnsureQueue: %v", err)
	}
	if _, err := a.Jobs.Insert(ctx, slowArgs{Hold: 3 * time.Second}, &river.InsertOpts{Queue: q}); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	waitStarted(t, slow)

	rctx, rcancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer rcancel()
	if err := a.RemoveQueue(rctx, q); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("RemoveQueue with a short ctx = %v, want DeadlineExceeded", err)
	}
	if _, ok := a.queues[q]; ok {
		t.Fatal("queue still recorded as worked after a timed-out RemoveQueue")
	}

	// Not worked while the removal is pending.
	if _, err := a.Jobs.Insert(ctx, echoArgs{Tag: "re-enabled"}, &river.InsertOpts{Queue: q}); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	select {
	case got := <-echo.seen:
		t.Fatalf("job %q ran on a queue being removed", got)
	case <-time.After(1500 * time.Millisecond):
	}

	ectx, ecancel := context.WithTimeout(ctx, 20*time.Second)
	defer ecancel()
	if err := a.EnsureQueue(ectx, q, 1); err != nil {
		t.Fatalf("EnsureQueue after a timed-out RemoveQueue: %v", err)
	}
	if err := <-slow.finished; err != nil {
		t.Fatalf("running job saw %v; removal must let it finish", err)
	}
	waitTag(t, echo.seen, "re-enabled")
}

// RemoveQueue must not hold the App lock while River waits for jobs, so
// StartWorkers/AddPeriodicJob/stopWorkers and fast EnsureQueue calls go on.
func TestRemoveQueueWaitDoesNotHoldAppLock(t *testing.T) {
	a := workerTestApp(t, ProcessWorker, 10*time.Second)
	slow := newSlowWorker(a)
	a.AddWorkers(func(w *river.Workers) error { return river.AddWorkerSafely(w, slow) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := a.StartWorkers(ctx); err != nil {
		t.Fatalf("StartWorkers: %v", err)
	}
	defer a.Close()

	q := jobs.SubmitQueue(ids.NewString())
	if err := a.EnsureQueue(ctx, q, 1); err != nil {
		t.Fatalf("EnsureQueue: %v", err)
	}
	if _, err := a.Jobs.Insert(ctx, slowArgs{Hold: 2 * time.Second}, &river.InsertOpts{Queue: q}); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	waitStarted(t, slow)

	errc := make(chan error, 1)
	go func() { errc <- a.RemoveQueue(ctx, q) }()
	time.Sleep(200 * time.Millisecond) // let RemoveQueue reach River's wait

	locked := make(chan struct{})
	go func() {
		a.mu.Lock()
		close(locked)
		a.mu.Unlock()
	}()
	select {
	case <-locked:
	case <-time.After(time.Second):
		t.Fatal("App lock held while RemoveQueue waits for running jobs")
	}
	if err := a.EnsureQueue(ctx, jobs.QueueControl, 1); err != nil {
		t.Fatalf("EnsureQueue of a worked queue during a removal: %v", err)
	}
	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("RemoveQueue: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("RemoveQueue did not return after the job finished")
	}
	if err := <-slow.finished; err != nil {
		t.Fatalf("running job saw %v", err)
	}
}

// Close cancels a RemoveQueue that waits with an unbounded ctx, so the
// River stop (which needs River's queue lock) is not held up by it.
func TestCloseCancelsPendingRemoveQueue(t *testing.T) {
	a := workerTestApp(t, ProcessWorker, time.Second)
	slow := newSlowWorker(a)
	a.AddWorkers(func(w *river.Workers) error { return river.AddWorkerSafely(w, slow) })
	if err := a.StartWorkers(context.Background()); err != nil {
		t.Fatalf("StartWorkers: %v", err)
	}
	q := jobs.SubmitQueue(ids.NewString())
	if err := a.EnsureQueue(context.Background(), q, 1); err != nil {
		t.Fatalf("EnsureQueue: %v", err)
	}
	if _, err := a.Jobs.Insert(context.Background(), slowArgs{Hold: time.Minute}, &river.InsertOpts{Queue: q}); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	waitStarted(t, slow)

	errc := make(chan error, 1)
	go func() { errc <- a.RemoveQueue(context.Background(), q) }()
	time.Sleep(200 * time.Millisecond)

	start := time.Now()
	a.Close()
	// soft stop 1s cancels the job; grace/hard stop bounds are 5s each.
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("Close took %s with a pending RemoveQueue", d)
	}
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("pending RemoveQueue = %v, want context.Canceled", err)
	}
}

// Background tasks start with the workers and stop before River does.
func TestBackgroundTasksStopBeforeRiver(t *testing.T) {
	a := workerTestApp(t, ProcessWorker, 2*time.Second)
	echo := &echoWorker{seen: make(chan string, 16)}
	a.AddWorkers(func(w *river.Workers) error { return river.AddWorkerSafely(w, echo) })
	running := make(chan struct{})
	riverRunningAtStop := make(chan bool, 1)
	a.AddBackground("observer", func(ctx context.Context) error {
		close(running)
		<-ctx.Done()
		a.mu.Lock()
		w := a.worker
		a.mu.Unlock()
		riverRunningAtStop <- w != nil
		return nil
	})
	select {
	case <-running:
		t.Fatal("background task started before StartWorkers")
	case <-time.After(100 * time.Millisecond):
	}
	if err := a.StartWorkers(context.Background()); err != nil {
		t.Fatalf("StartWorkers: %v", err)
	}
	select {
	case <-running:
	case <-time.After(5 * time.Second):
		t.Fatal("background task did not start with the workers")
	}
	a.Close()
	if !<-riverRunningAtStop {
		t.Fatal("River stopped before the background task's context was cancelled")
	}
}
