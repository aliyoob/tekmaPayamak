package messaging

import (
	"context"
	"sync"

	"golang.org/x/time/rate"

	"tekmapayamak/internal/provideraccounts"
)

// qpsLimiters paces provider submit calls per account to the account's
// MaxQPS (provideraccounts.Record.MaxQPS; 0 = no cap here, the adapter's
// own limits apply). Each submit call counts as one request whatever its
// recipient count (an HTTP request to PishgamRayan, one Submit on an SMPP
// bind, whose PDU rate the adapter's `tps` config governs). The limit is
// enforced in the process that works the account's submit queue, so with
// several worker replicas on one queue each applies it separately. A
// changed MaxQPS takes effect on the next call: the submit worker loads
// the account fresh for every job.
type qpsLimiters struct {
	mu sync.Mutex
	m  map[string]*qpsLimiter
}

type qpsLimiter struct {
	qps int
	lim *rate.Limiter
}

func newQPSLimiters() *qpsLimiters { return &qpsLimiters{m: map[string]*qpsLimiter{}} }

// wait blocks until account rec may make one more provider call, or ctx
// ends. Calls are spread evenly (burst 1): never more than MaxQPS+1 calls
// start within any one second.
func (q *qpsLimiters) wait(ctx context.Context, rec provideraccounts.Record) error {
	if q == nil || rec.MaxQPS <= 0 {
		return nil
	}
	q.mu.Lock()
	l := q.m[rec.ID]
	if l == nil || l.qps != rec.MaxQPS {
		l = &qpsLimiter{qps: rec.MaxQPS, lim: rate.NewLimiter(rate.Limit(rec.MaxQPS), 1)}
		q.m[rec.ID] = l
	}
	q.mu.Unlock()
	return l.lim.Wait(ctx)
}
