package smpp

import (
	"context"
	"fmt"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// rateControl is the account's submit_sm rate: a token bucket at the
// configured TPS across all binds, cut in half (down to 1/s) on every
// ESME_RTHROTTLED / ESME_RMSGQFUL and raised again by a tenth of the
// configured TPS per throttle-free second (AIMD). A throttle also opens a
// pause (1s doubling to 30s while throttles continue) during which new
// recipients are handed back as ClassRateLimited instead of being sent.
type rateControl struct {
	max float64
	lim *rate.Limiter

	mu        sync.Mutex
	cur       float64
	pauseTill time.Time
	backoff   time.Duration
	lastStep  time.Time
	pauseCh   chan struct{} // closed at the next throttle
}

func newRateControl(tps int) *rateControl {
	burst := max(1, tps/20)
	return &rateControl{
		max:     float64(tps),
		cur:     float64(tps),
		lim:     rate.NewLimiter(rate.Limit(tps), burst),
		pauseCh: make(chan struct{}),
	}
}

// wait blocks until the next submit_sm may be sent.
func (r *rateControl) wait(ctx context.Context) error { return ctxErr(ctx, r.lim.Wait(ctx)) }

// ctxErr maps a limiter error to a context error: rate.Limiter.Wait fails
// early ("would exceed context deadline") without wrapping one, and the
// caller must still see "cancelled before sending".
func ctxErr(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	return fmt.Errorf("%w: %v", context.DeadlineExceeded, err)
}

// waitUnlessPaused is wait for the first segment of a message: it gives up
// (errPaused) when a throttle pause is in effect or starts meanwhile, so
// recipients queued behind the limiter are handed back at once instead of
// trickling out at the reduced rate.
func (r *rateControl) waitUnlessPaused(ctx context.Context, now time.Time) error {
	if r.paused(now) > 0 {
		return errPaused
	}
	r.mu.Lock()
	ch := r.pauseCh
	r.mu.Unlock()
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-ch:
			cancel()
		case <-wctx.Done():
		}
	}()
	err := r.lim.Wait(wctx)
	select {
	case <-ch:
		return errPaused
	default:
	}
	return ctxErr(ctx, err)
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
	r.lim.SetLimitAt(now, rate.Limit(r.cur))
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
	r.lim.SetLimitAt(now, rate.Limit(r.cur))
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
