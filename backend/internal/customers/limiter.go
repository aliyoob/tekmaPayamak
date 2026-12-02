package customers

import (
	"sync"
	"time"
)

// limiter counts failures per key in fixed windows, in process memory (the
// same design as iam's). The database (customer_users.failed_logins and
// locked_until) is the source of truth for existing users; these counters
// only throttle mobiles that have no user (so a 429 does not reveal which
// users exist) and count failures per client IP. With several API replicas
// each has its own counters; the persistent lock still bounds guessing per
// user.
type limiter struct {
	mu      sync.Mutex
	max     int
	window  time.Duration
	entries map[string]*limitEntry
}

type limitEntry struct {
	count int
	start time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, entries: map[string]*limitEntry{}}
}

// blocked reports whether key has reached the limit at now and, if so,
// how long until its window ends.
func (l *limiter) blocked(key string, now time.Time) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entries[key]
	if e == nil || now.Sub(e.start) >= l.window {
		return 0, false
	}
	if e.count >= l.max {
		return e.start.Add(l.window).Sub(now), true
	}
	return 0, false
}

// failures returns the failures of key in its current window at now.
func (l *limiter) failures(key string, now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entries[key]
	if e == nil || now.Sub(e.start) >= l.window {
		return 0
	}
	return e.count
}

// fail records one failure for key at now.
func (l *limiter) fail(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) > 10_000 {
		for k, e := range l.entries {
			if now.Sub(e.start) >= l.window {
				delete(l.entries, k)
			}
		}
	}
	e := l.entries[key]
	if e == nil || now.Sub(e.start) >= l.window {
		l.entries[key] = &limitEntry{count: 1, start: now}
		return
	}
	e.count++
}
