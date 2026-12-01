package app

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/providers"
)

func testApp(proc Process) *App {
	return newApp(proc, config.Config{}, slog.New(slog.DiscardHandler))
}

type recordingSink struct {
	statuses []string
	inbound  []string
}

func (s *recordingSink) HandleStatus(_ context.Context, accountID string, _ providers.StatusUpdate) error {
	s.statuses = append(s.statuses, accountID)
	return nil
}

func (s *recordingSink) HandleInbound(_ context.Context, m providers.InboundMessage) error {
	s.inbound = append(s.inbound, m.AccountID)
	return nil
}

func TestProviderDepsSinkProxy(t *testing.T) {
	ctx := context.Background()
	a := testApp(ProcessSMPPGateway)
	deps := a.ProviderDeps() // captured before messaging wires its sink
	if deps.Sink == nil || deps.HTTPClient != a.HTTPClient || deps.Log != a.Log {
		t.Fatalf("ProviderDeps = %+v", deps)
	}

	if err := deps.Sink.HandleStatus(ctx, "acc", providers.StatusUpdate{}); !errors.Is(err, ErrEventSinkNotWired) {
		t.Fatalf("HandleStatus before wiring = %v, want ErrEventSinkNotWired", err)
	}
	if err := deps.Sink.HandleInbound(ctx, providers.InboundMessage{}); !errors.Is(err, ErrEventSinkNotWired) {
		t.Fatalf("HandleInbound before wiring = %v, want ErrEventSinkNotWired", err)
	}

	// wireMessaging sets the field; it becomes visible when New publishes.
	real := &recordingSink{}
	a.EventSink = real
	if err := deps.Sink.HandleStatus(ctx, "acc", providers.StatusUpdate{}); !errors.Is(err, ErrEventSinkNotWired) {
		t.Fatalf("HandleStatus before publish = %v", err)
	}
	if err := a.publishEventSink(); err != nil {
		t.Fatal(err)
	}
	if err := deps.Sink.HandleStatus(ctx, "acc1", providers.StatusUpdate{}); err != nil {
		t.Fatal(err)
	}
	if err := deps.Sink.HandleInbound(ctx, providers.InboundMessage{AccountID: "acc2"}); err != nil {
		t.Fatal(err)
	}
	if len(real.statuses) != 1 || real.statuses[0] != "acc1" || len(real.inbound) != 1 || real.inbound[0] != "acc2" {
		t.Fatalf("forwarded statuses=%v inbound=%v", real.statuses, real.inbound)
	}
}

func TestPublishEventSinkRejectsProxy(t *testing.T) {
	a := testApp(ProcessWorker)
	a.EventSink = a.ProviderDeps().Sink
	if err := a.publishEventSink(); err == nil {
		t.Fatal("publishing the proxy itself must fail (it would forward to itself)")
	}
	b := testApp(ProcessAPI)
	if err := b.publishEventSink(); err != nil {
		t.Fatalf("nil EventSink must be allowed: %v", err)
	}
}

func TestQueueDeclarationsBeforeStart(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		run  func(a *App) error
		want map[string]int // queue -> max workers
		err  bool
	}{
		{
			name: "AddQueue declares and later declaration overrides",
			run: func(a *App) error {
				a.AddQueue("dlr", 2)
				a.AddQueue("dlr", 5)
				return nil
			},
			want: map[string]int{"dlr": 5},
		},
		{
			name: "EnsureQueue keeps an existing size",
			run: func(a *App) error {
				a.AddQueue("dlr", 2)
				return a.EnsureQueue(ctx, "dlr", 9)
			},
			want: map[string]int{"dlr": 2},
		},
		{
			name: "EnsureQueue records before start",
			run:  func(a *App) error { return a.EnsureQueue(ctx, "submit_0192f5c4-7b1e-7c3a-9d2e-1f0a3b4c5d6e", 3) },
			want: map[string]int{"submit_0192f5c4-7b1e-7c3a-9d2e-1f0a3b4c5d6e": 3},
		},
		{
			name: "EnsureQueue rejects invalid name",
			run:  func(a *App) error { return a.EnsureQueue(ctx, "Bad Queue", 1) },
			want: map[string]int{},
			err:  true,
		},
		{
			name: "AddQueue skips invalid size",
			run:  func(a *App) error { a.AddQueue("bulk", 0); return nil },
			want: map[string]int{},
		},
		{
			name: "RemoveQueue before start forgets the queue",
			run: func(a *App) error {
				a.AddQueue("dlr", 1)
				a.AddQueue("bulk", 1)
				if err := a.RemoveQueue(ctx, "bulk"); err != nil {
					return err
				}
				return a.RemoveQueue(ctx, "never-declared")
			},
			want: map[string]int{"dlr": 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := testApp(ProcessWorker)
			err := tt.run(a)
			if (err != nil) != tt.err {
				t.Fatalf("err = %v, want err %v", err, tt.err)
			}
			if len(a.queues) != len(tt.want) {
				t.Fatalf("queues = %v, want %v", a.queues, tt.want)
			}
			for q, n := range tt.want {
				if a.queues[q].MaxWorkers != n {
					t.Fatalf("queue %s = %d workers, want %d (all: %v)", q, a.queues[q].MaxWorkers, n, a.queues)
				}
			}
		})
	}
}

func TestAddPeriodicJobCollects(t *testing.T) {
	a := testApp(ProcessWorker)
	a.AddPeriodicJob(nil)
	a.AddPeriodicJob(river.NewPeriodicJob(river.PeriodicInterval(time.Minute),
		func() (river.JobArgs, *river.InsertOpts) { return echoArgs{}, nil },
		&river.PeriodicJobOpts{ID: "echo"}))
	if len(a.periodic) != 1 {
		t.Fatalf("periodic = %d, want 1", len(a.periodic))
	}
}

func TestStartWorkersPreconditions(t *testing.T) {
	ctx := context.Background()
	t.Run("nothing registered", func(t *testing.T) {
		if err := testApp(ProcessWorker).StartWorkers(ctx); !errors.Is(err, ErrNoWorkers) {
			t.Fatalf("StartWorkers = %v, want ErrNoWorkers", err)
		}
	})
	// Workers without declared queues start (jobs.QueueControl is added):
	// TestControlQueueStartsWorkersWithoutQueues.
	t.Run("after Close", func(t *testing.T) {
		a := testApp(ProcessWorker)
		a.Close()
		a.Close() // idempotent
		if err := a.StartWorkers(ctx); err == nil || errors.Is(err, ErrNoWorkers) {
			t.Fatalf("StartWorkers after Close = %v, want a distinct error", err)
		}
	})
}

func TestCloseOrder(t *testing.T) {
	a := testApp(ProcessWorker)
	var order []int
	for i := range 3 {
		a.OnClose(func() { order = append(order, i) })
	}
	a.Close()
	if len(order) != 3 || order[0] != 2 || order[1] != 1 || order[2] != 0 {
		t.Fatalf("close order = %v, want [2 1 0]", order)
	}
}

func TestProviderHTTPTimeoutFromConfig(t *testing.T) {
	tests := []struct {
		cfg  time.Duration
		want time.Duration
	}{
		{0, config.DefaultProviderHTTPTimeout},
		{12 * time.Second, 12 * time.Second},
	}
	for _, tt := range tests {
		a := newApp(ProcessWorker, config.Config{ProviderHTTPTimeout: tt.cfg}, slog.New(slog.DiscardHandler))
		if a.HTTPClient.Timeout != tt.want {
			t.Fatalf("cfg %s: HTTPClient.Timeout = %s, want %s", tt.cfg, a.HTTPClient.Timeout, tt.want)
		}
	}
}

func TestRemoveQueueKeepsControlQueue(t *testing.T) {
	ctx := context.Background()
	a := testApp(ProcessWorker)
	a.AddQueue(jobs.QueueControl, 3)
	if err := a.RemoveQueue(ctx, jobs.QueueControl); err == nil {
		t.Fatal("RemoveQueue(control) succeeded; the control queue must always be worked")
	}
	if a.queues[jobs.QueueControl].MaxWorkers != 3 {
		t.Fatalf("control queue = %+v, want kept with 3 workers", a.queues[jobs.QueueControl])
	}
}

// shrinkBackground makes background backoff and stop bounds test-sized.
func shrinkBackground(t *testing.T) {
	t.Helper()
	oldMin, oldMax, oldStop := backgroundMinBackoff, backgroundMaxBackoff, backgroundStopTimeout
	backgroundMinBackoff, backgroundMaxBackoff, backgroundStopTimeout = 5*time.Millisecond, 20*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { backgroundMinBackoff, backgroundMaxBackoff, backgroundStopTimeout = oldMin, oldMax, oldStop })
}

// startBackgroundForTest does what StartWorkers does once River runs.
func startBackgroundForTest(a *App, ctx context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.startBackgroundLocked(ctx)
}

func waitFor(t *testing.T, ch <-chan string, want string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case got := <-ch:
			if got == want {
				return
			}
		case <-deadline:
			t.Fatalf("background task %q never ran", want)
		}
	}
}

func TestBackgroundTasks(t *testing.T) {
	shrinkBackground(t)
	a := testApp(ProcessWorker)
	ran := make(chan string, 32)

	a.AddBackground("ignored", nil)
	a.AddBackground("loop", func(ctx context.Context) error {
		ran <- "loop"
		<-ctx.Done()
		return ctx.Err()
	})
	select {
	case got := <-ran:
		t.Fatalf("task %q ran before the workers started", got)
	case <-time.After(50 * time.Millisecond):
	}

	startBackgroundForTest(a, context.Background())
	waitFor(t, ran, "loop")

	t.Run("an error restarts the task after a backoff", func(t *testing.T) {
		var runs atomic.Int32
		a.AddBackground("flaky", func(ctx context.Context) error {
			if runs.Add(1) < 3 {
				return errors.New("boom")
			}
			ran <- "flaky"
			<-ctx.Done()
			return nil
		})
		waitFor(t, ran, "flaky")
		if n := runs.Load(); n != 3 {
			t.Fatalf("flaky ran %d times, want 3", n)
		}
	})

	t.Run("nil before ctx is done ends a one-shot task", func(t *testing.T) {
		var runs atomic.Int32
		a.AddBackground("once", func(context.Context) error {
			runs.Add(1)
			ran <- "once"
			return nil
		})
		waitFor(t, ran, "once")
		time.Sleep(10 * backgroundMaxBackoff)
		if n := runs.Load(); n != 1 {
			t.Fatalf("one-shot task ran %d times, want 1", n)
		}
	})

	a.Close()
	a.mu.Lock()
	live := len(a.bgLive)
	a.mu.Unlock()
	if live != 0 {
		t.Fatalf("background tasks still running after Close: %v", a.bgLive)
	}

	a.AddBackground("late", func(context.Context) error { ran <- "late"; return nil })
	select {
	case <-ran:
		t.Fatal("task added after Close ran")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestBackgroundTasksStopWithStartContext(t *testing.T) {
	shrinkBackground(t)
	a := testApp(ProcessWorker)
	stopped := make(chan struct{})
	a.AddBackground("loop", func(ctx context.Context) error {
		<-ctx.Done()
		close(stopped)
		return nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	startBackgroundForTest(a, ctx)
	cancel() // SIGTERM: the signal context passed to StartWorkers ends
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("task kept running after the start context ended")
	}
	a.Close()
}

func TestCloseIsBoundedWithStuckBackgroundTask(t *testing.T) {
	shrinkBackground(t)
	a := testApp(ProcessWorker)
	release := make(chan struct{})
	a.AddBackground("stuck", func(context.Context) error {
		<-release // ignores ctx
		return nil
	})
	startBackgroundForTest(a, context.Background())
	start := time.Now()
	a.Close()
	d := time.Since(start)
	close(release)
	a.bgWG.Wait() // the abandoned task reads the shrunk tunables
	if d > 3*time.Second {
		t.Fatalf("Close took %s with a stuck background task; must be bounded by backgroundStopTimeout", d)
	}
}
