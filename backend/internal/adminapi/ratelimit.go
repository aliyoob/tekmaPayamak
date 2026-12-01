package adminapi

import (
	"sync"
	"time"

	"tekmapayamak/internal/platform/clock"
)

// rateLimiter allows max events per key per window (fixed windows, in
// memory). Used for test sends (a few per minute per admin).
type rateLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	clock  clock.Clock
	seen   map[string]*rlEntry
}

type rlEntry struct {
	start time.Time
	n     int
}

func newRateLimiter(max int, windowSeconds int, clk clock.Clock) *rateLimiter {
	return &rateLimiter{max: max, window: time.Duration(windowSeconds) * time.Second, clock: clk, seen: map[string]*rlEntry{}}
}

// allow records one event for key; when the limit is reached it returns
// false and how long until the window ends.
func (l *rateLimiter) allow(key string) (bool, time.Duration) {
	now := l.clock.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.seen[key]
	if e == nil || now.Sub(e.start) >= l.window {
		l.seen[key] = &rlEntry{start: now, n: 1}
		return true, 0
	}
	if e.n >= l.max {
		return false, e.start.Add(l.window).Sub(now)
	}
	e.n++
	return true, 0
}
