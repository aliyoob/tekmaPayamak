package smpp

import (
	"context"
	"sync"
	"time"
)

// rateControl is the account's submit_sm rate: a token bucket at the
// configured TPS across all binds, cut in half (down to 1/s) on every
// ESME_RTHROTTLED / ESME_RMSGQFUL and raised again by a tenth of the
// configured TPS per throttle-free second (AIMD). A throttle also opens a
// pause (1s doubling to 30s while throttles continue) during which new
// recipients are handed back as ClassRateLimited instead of being sent.
//
// The bucket has two priorities: later segments of a message already
// started always get the next token before the first segment of a new
// message, so a continuation waits only behind other continuations (about
// the number of PDUs in flight), never behind the backlog of every
// concurrent Submit call — which would leave messages half-sent.
type rateControl struct {
	max    float64
	bucket *prioBucket

	mu        sync.Mutex
	cur       float64
	pauseTill time.Time
	backoff   time.Duration
	lastStep  time.Time
	pauseCh   chan struct{} // closed at the next throttle
}

func newRateControl(tps int) *rateControl {
	return &rateControl{
		max:     float64(tps),
		cur:     float64(tps),
		bucket:  newPrioBucket(float64(tps), max(1, tps/20)),
		pauseCh: make(chan struct{}),
	}
}

// close stops the bucket; waiters get errAdapterClosed.
func (r *rateControl) close() { r.bucket.close() }

// wait blocks until the next continuation segment may be sent.
func (r *rateControl) wait(ctx context.Context) error { return r.bucket.wait(ctx, true, nil) }

// waitUnlessPaused is the wait of a message's first segment (low
// priority): it gives up with errPaused when a throttle pause is in effect
// or starts meanwhile, so recipients queued behind the bucket are handed
// back at once instead of trickling out at the reduced rate.
func (r *rateControl) waitUnlessPaused(ctx context.Context, now time.Time) error {
	if r.paused(now) > 0 {
		return errPaused
	}
	r.mu.Lock()
	ch := r.pauseCh
	r.mu.Unlock()
	return r.bucket.wait(ctx, false, ch)
}

// paused returns how long new recipients must wait after a throttle (0 if
// none).
func (r *rateControl) paused(now time.Time) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	if now.Before(r.pauseTill) {
		return r.pauseTill.Sub(now)
	}
	return 0
}

// throttled records a throttling response and returns the pause.
func (r *rateControl) throttled(now time.Time) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.backoff == 0:
		r.backoff = throttleMinBackoff
	case !now.Before(r.pauseTill):
		// a new throttle after the previous pause ended: back off further
		r.backoff = min(2*r.backoff, throttleMaxBackoff)
	}
	if till := now.Add(r.backoff); till.After(r.pauseTill) {
		r.pauseTill = till
	}
	r.cur = max(1, r.cur/2)
	r.bucket.setLimit(r.cur)
	r.lastStep = now
	close(r.pauseCh)
	r.pauseCh = make(chan struct{})
	return r.pauseTill.Sub(now)
}

// accepted records a successful submit and recovers the rate.
func (r *rateControl) accepted(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cur >= r.max && r.backoff == 0 {
		return
	}
	if now.Sub(r.lastStep) < time.Second || now.Before(r.pauseTill) {
		return
	}
	r.lastStep = now
	r.cur = min(r.max, r.cur+max(1, r.max/10))
	r.bucket.setLimit(r.cur)
	if now.Sub(r.pauseTill) > r.backoff {
		r.backoff = 0
	}
}

// current is the rate in effect (submit_sm per second).
func (r *rateControl) current() float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cur
}

// prioBucket is a token bucket that hands tokens to waiters in two FIFO
// queues, high priority first. A dispatcher goroutine grants tokens as
// they accrue.
type prioBucket struct {
	mu     sync.Mutex
	limit  float64 // tokens per second
	burst  float64
	tokens float64
	last   time.Time
	high   []*bucketWaiter
	low    []*bucketWaiter
	kick   chan struct{}
	stop   chan struct{}
	once   sync.Once
}

type bucketWaiter struct {
	ch      chan struct{} // closed when granted (under prioBucket.mu)
	granted bool
	dead    bool // gave up; skipped by the dispatcher
}

func newPrioBucket(limit float64, burst int) *prioBucket {
	b := &prioBucket{
		limit: limit, burst: float64(burst), tokens: float64(burst), last: time.Now(),
		kick: make(chan struct{}, 1), stop: make(chan struct{}),
	}
	go b.run()
	return b
}

func (b *prioBucket) close() { b.once.Do(func() { close(b.stop) }) }

func (b *prioBucket) signal() {
	select {
	case b.kick <- struct{}{}:
	default:
	}
}

// refill adds the tokens accrued since the last refill. Callers hold mu.
func (b *prioBucket) refill(now time.Time) {
	if el := now.Sub(b.last); el > 0 {
		b.tokens = min(b.burst, b.tokens+el.Seconds()*b.limit)
	}
	b.last = now
}

func (b *prioBucket) setLimit(l float64) {
	b.mu.Lock()
	b.refill(time.Now())
	b.limit = l
	b.mu.Unlock()
	b.signal()
}

// wait takes one token, queueing at the given priority. It fails with
// ctx's error, errPaused when abort closes, or errAdapterClosed.
func (b *prioBucket) wait(ctx context.Context, high bool, abort <-chan struct{}) error {
	b.mu.Lock()
	b.refill(time.Now())
	if len(b.high) == 0 && (len(b.low) == 0 || high) && b.tokens >= 1 {
		b.tokens--
		b.mu.Unlock()
		return nil
	}
	w := &bucketWaiter{ch: make(chan struct{})}
	if high {
		b.high = append(b.high, w)
	} else {
		b.low = append(b.low, w)
	}
	b.mu.Unlock()
	b.signal()

	var err error
	select {
	case <-w.ch:
		return nil
	case <-ctx.Done():
		err = ctx.Err()
	case <-abort:
		err = errPaused
	case <-b.stop:
		err = errAdapterClosed
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if w.granted {
		if err == errPaused {
			return err // the token is lost; the pause wins
		}
		return nil
	}
	w.dead = true
	return err
}

// pop returns the next live waiter, high priority first. Callers hold mu.
func (b *prioBucket) pop() *bucketWaiter {
	for _, q := range []*[]*bucketWaiter{&b.high, &b.low} {
		for len(*q) > 0 {
			w := (*q)[0]
			(*q)[0] = nil
			*q = (*q)[1:]
			if !w.dead {
				return w
			}
		}
	}
	return nil
}

// run grants tokens to waiters as they accrue until close.
func (b *prioBucket) run() {
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		b.mu.Lock()
		b.refill(time.Now())
		for b.tokens >= 1 {
			w := b.pop()
			if w == nil {
				break
			}
			w.granted = true
			close(w.ch)
			b.tokens--
		}
		wait := time.Duration(-1)
		if len(b.high)+len(b.low) > 0 {
			wait = time.Duration((1 - b.tokens) / b.limit * float64(time.Second))
			wait = max(wait, 100*time.Microsecond)
		}
		b.mu.Unlock()
		if wait < 0 {
			select {
			case <-b.kick:
			case <-b.stop:
				return
			}
			continue
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(wait)
		select {
		case <-timer.C:
		case <-b.kick:
		case <-b.stop:
			return
		}
	}
}
