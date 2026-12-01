package smpp

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"
)

// Bind states (BindStatus.State; api/admin/smpp.yaml BindState).
const (
	StateConnecting = "connecting" // dialling and binding
	StateBound      = "bound"      // bound and usable
	StateBackoff    = "backoff"    // waiting before the next attempt
	StateClosed     = "closed"     // adapter closed (account disabled, edited or shutdown)
)

// bindStats are a bind's cumulative counters since the adapter was built.
type bindStats struct {
	Submitted  atomic.Int64 // submit_sm written
	Accepted   atomic.Int64 // submit_sm_resp ESME_ROK
	Refused    atomic.Int64 // submit_sm_resp error status (throttles included)
	Throttled  atomic.Int64 // ESME_RTHROTTLED / ESME_RMSGQFUL
	NoResponse atomic.Int64 // no submit_sm_resp in time or bind dropped meanwhile
	Receipts   atomic.Int64 // delivery receipts received
	MO         atomic.Int64 // MO messages (parts) received
	Binds      atomic.Int64 // successful binds
	BindErrors atomic.Int64 // failed bind attempts and dropped binds
}

// bind is one supervised connection slot: it binds, serves until the
// connection fails, then rebinds after an exponential backoff with jitter,
// until the adapter closes.
type bind struct {
	a     *Adapter
	index int
	role  role
	stats bindStats

	fast atomic.Bool // reconnect without backoff once (admin rebind)

	mu        sync.Mutex
	state     string
	since     time.Time
	cur       *session
	smscID    string
	lastErr   string
	lastErrAt time.Time
	authFail  bool // last bind attempt was refused for credentials
}

func (b *bind) current() *session {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cur
}

func (b *bind) setState(state string, s *session) {
	b.mu.Lock()
	b.state, b.since, b.cur = state, b.a.clock.Now(), s
	b.mu.Unlock()
	b.a.bindChanged()
}

func (b *bind) recordErr(err error) {
	if err == nil {
		return
	}
	var be *bindError
	auth := errors.As(err, &be) && be.authFailure()
	b.mu.Lock()
	b.lastErr, b.lastErrAt, b.authFail = err.Error(), b.a.clock.Now(), auth
	b.mu.Unlock()
	b.stats.BindErrors.Add(1)
}

// run supervises the slot until ctx ends.
func (b *bind) run(ctx context.Context) {
	opts := b.a.opts
	backoff := opts.RebindMin
	for {
		if ctx.Err() != nil {
			b.setState(StateClosed, nil)
			return
		}
		b.setState(StateConnecting, nil)
		conn, br, smscID, err := dialBind(ctx, b.a.cfg, b.a.secret, b.role, opts.ConnectTimeout)
		if err == nil {
			s := newSession(conn, br, b.role, b.a.cfg.WindowSize, b.a.timeouts(), b.a, &b.stats,
				b.a.log.With("bind", b.index, "role", b.role.String()))
			s.start()
			b.stats.Binds.Add(1)
			b.mu.Lock()
			b.smscID, b.authFail = smscID, false
			b.mu.Unlock()
			b.setState(StateBound, s)
			b.a.log.Info("smpp: bound", "bind", b.index, "role", b.role.String())
			started := time.Now()
			select {
			case <-s.closed:
			case <-ctx.Done():
				s.unbind(opts.UnbindTimeout)
				b.setState(StateClosed, nil)
				return
			}
			err = s.err()
			b.a.log.Warn("smpp: bind lost", "bind", b.index, "role", b.role.String(), "err", err)
			if time.Since(started) >= opts.StableAfter {
				backoff = opts.RebindMin
			}
		} else {
			b.a.log.Warn("smpp: bind failed", "bind", b.index, "role", b.role.String(), "err", err, "retry_in", backoff)
		}
		b.recordErr(err)
		b.setState(StateBackoff, nil)
		wait := jitter(backoff)
		if b.fast.Swap(false) {
			wait, backoff = 0, opts.RebindMin
		} else {
			backoff = min(2*backoff, opts.RebindMax)
		}
		if !sleepCtx(ctx, wait) {
			b.setState(StateClosed, nil)
			return
		}
	}
}

// rebind drops the current connection (unbinding first) and reconnects at
// once.
func (b *bind) rebind() {
	b.fast.Store(true)
	if s := b.current(); s != nil {
		go s.unbind(b.a.opts.UnbindTimeout)
	}
}

// jitter returns a duration in [d/2, d] (equal jitter), so binds of many
// accounts that dropped together do not reconnect in lockstep.
func jitter(d time.Duration) time.Duration {
	if d <= 1 {
		return d
	}
	half := d / 2
	return half + rand.N(d-half+1)
}

// sleepCtx waits d or until ctx ends; false means ctx ended.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
