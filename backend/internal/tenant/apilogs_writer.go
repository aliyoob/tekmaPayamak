package tenant

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// APILogWriter records Public API calls off the request path: Record
// queues a call and returns at once; a background goroutine (started on
// first use) stores queued calls in batches. When the queue is full calls
// are dropped and counted (the log is informational; the request never
// waits for it). Close flushes what is queued.
type APILogWriter struct {
	store *APILogStore
	log   *slog.Logger

	// batchSize and flushEvery bound how long a call waits to be stored.
	batchSize  int
	flushEvery time.Duration

	once    sync.Once
	mu      sync.Mutex
	closed  bool
	queue   chan APICall
	done    chan struct{}
	dropped int64
}

// NewAPILogWriter returns a writer storing into store.
func NewAPILogWriter(store *APILogStore, log *slog.Logger) *APILogWriter {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &APILogWriter{store: store, log: log, batchSize: 200, flushEvery: 500 * time.Millisecond,
		queue: make(chan APICall, 4096), done: make(chan struct{})}
}

// Record queues c (never blocks).
func (w *APILogWriter) Record(c APICall) {
	if w == nil {
		return
	}
	w.once.Do(func() { go w.run() })
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	select {
	case w.queue <- c:
	default:
		w.dropped++
		if w.dropped == 1 || w.dropped%1000 == 0 {
			w.log.Warn("api call log queue full; calls dropped", "dropped", w.dropped)
		}
	}
}

func (w *APILogWriter) run() {
	defer close(w.done)
	t := time.NewTicker(w.flushEvery)
	defer t.Stop()
	batch := make([]APICall, 0, w.batchSize)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := w.store.Record(ctx, batch); err != nil {
			w.log.Error("storing api call log", "calls", len(batch), "err", err)
		}
		cancel()
		batch = batch[:0]
	}
	for {
		select {
		case c, ok := <-w.queue:
			if !ok {
				flush()
				return
			}
			batch = append(batch, c)
			if len(batch) >= w.batchSize {
				flush()
			}
		case <-t.C:
			flush()
		}
	}
}

// Close stops accepting calls and waits (at most timeout) until the queued
// ones are stored. Safe to call more than once.
func (w *APILogWriter) Close(timeout time.Duration) {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	close(w.queue)
	w.mu.Unlock()
	w.once.Do(func() { go w.run() })
	select {
	case <-w.done:
	case <-time.After(timeout):
		w.log.Warn("api call log not flushed in time")
	}
}
