package flowtest

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/tenant"
)

// suspend sets the harness tenant's status (devcore stand-in for core's
// tenant service).
func (h *harness) suspend(st tenant.Status) {
	h.t.Helper()
	tn, err := h.core.Tenants.Get(h.ctx, h.pool, h.tenant.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	tn.Status = st
	if err := h.core.Tenants.UpdateTenant(h.ctx, h.pool, tn); err != nil {
		h.t.Fatal(err)
	}
}

// TestSuspendedTenantTrafficIsNotSubmitted: messages queued before a
// suspension (scheduled, deferred, retried, re-sent) never reach a
// provider and are never charged.
func TestSuspendedTenantTrafficIsNotSubmitted(t *testing.T) {
	h := newHarness(t)
	at := h.clk.Now().Add(time.Hour)
	scheduled := h.send(messaging.SendInput{Recipients: []string{"09121111111", "09122222222"}, SendAt: &at})

	// An AMBIGUOUS message the operator will try to re-send.
	h.fake(h.acc1).SetSubmitFunc(func(context.Context, providers.SubmitRequest) (providers.SubmitResult, error) {
		return providers.SubmitResult{}, &providers.Error{Class: providers.ClassAmbiguous, Scope: providers.ScopeAccount, Code: "fake.timeout"}
	})
	amb := h.send(messaging.SendInput{Recipients: []string{"09123333333"}})
	h.drain()
	wantStatus(t, h.statuses(amb), providers.StatusAmbiguous)
	h.fake(h.acc1).SetSubmitFunc(nil)
	calls := len(h.fake(h.acc1).SubmittedRequests())

	h.suspend(tenant.StatusSuspended)
	if _, err := h.trySend(messaging.SendInput{Recipients: []string{"09124444444"}}); err == nil {
		t.Fatal("suspended tenant sent")
	}
	_, err := h.msg.ResolveAmbiguous(h.ctx, amb.Messages[0].ID, messaging.ResolveResend, "", "admin1")
	wantCode(t, err, http.StatusConflict, messaging.CodeTenantInactive)

	h.clk.Advance(2 * time.Hour)
	h.drain()
	wantStatus(t, h.statuses(scheduled), providers.StatusFailed, providers.StatusFailed)
	if n := len(h.fake(h.acc1).SubmittedRequests()) + len(h.fake(h.acc2).SubmittedRequests()); n != calls {
		t.Fatalf("provider calls after the suspension: %d", n-calls)
	}
	if m := h.message(scheduled.Messages[0].ID); m.ErrorCode != messaging.CodeTenantInactiveMsg || m.ChargeState != messaging.ChargeReleased {
		t.Fatalf("message = %s %s", m.ErrorCode, m.ChargeState)
	}
	// Only the AMBIGUOUS message stays held; nothing was charged.
	if tot := h.totals(h.tenant.ID); tot.Held != 1140 || tot.Revenue != 0 || tot.Available != credit-1140 {
		t.Fatalf("totals = %+v", tot)
	}
	if _, err := h.msg.ResolveAmbiguous(h.ctx, amb.Messages[0].ID, messaging.ResolveFailed, "suspended", "admin1"); err != nil {
		t.Fatal(err)
	}

	// Sandbox traffic of a suspended tenant is not simulated either.
	h.suspend(tenant.StatusActive)
	sb, err := h.sandboxSend(messaging.SendInput{Recipients: []string{"09125555555"}, SendAt: &[]time.Time{h.clk.Now().Add(time.Hour)}[0]})
	if err != nil {
		t.Fatal(err)
	}
	h.suspend(tenant.StatusClosed)
	h.clk.Advance(2 * time.Hour)
	h.drain()
	wantStatus(t, h.statuses(sb), providers.StatusFailed)
}

// TestOTPAmbiguousFailsOver: plan §2 — an OTP whose submit may or may not
// have gone out is sent through another route at once; only with no other
// route left does it wait AMBIGUOUS for an operator.
func TestOTPAmbiguousFailsOver(t *testing.T) {
	h := newHarness(t)
	tpl := h.template("کد ورود: {0}")
	h.fake(h.acc1).ScriptRecipient("989121111111", providers.OutcomeAmbiguous, nil)
	res := h.send(messaging.SendInput{Kind: messaging.KindOTP, Recipients: []string{"09121111111"}, TemplateID: tpl, Params: []string{"1234"}})
	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusSubmitted)
	m := h.message(res.Messages[0].ID)
	if m.AccountID != h.acc2.ID || len(h.fake(h.acc2).SubmittedRequests()) != 1 {
		t.Fatalf("otp went through %s (acc2 calls %d)", m.AccountID, len(h.fake(h.acc2).SubmittedRequests()))
	}
	evs, err := h.msg.Events(h.ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	var failover string
	for _, e := range evs {
		if e.Source == "failover" {
			failover = e.Detail
		}
	}
	if !strings.Contains(failover, "AMBIGUOUS") || !strings.Contains(failover, "batch ") {
		t.Fatalf("timeline must keep the first attempt's refs: %q", failover)
	}
	if tot := h.totals(h.tenant.ID); tot.Held != 0 || tot.Revenue != 1000 {
		t.Fatalf("totals = %+v", tot)
	}

	// No other route: AMBIGUOUS, hold kept, never FAILED.
	single := h.newLine("50060", lines.ClassService, h.tenant.ID, h.acc1.ID)
	h.fake(h.acc1).SetSubmitFunc(func(context.Context, providers.SubmitRequest) (providers.SubmitResult, error) {
		return providers.SubmitResult{}, &providers.Error{Class: providers.ClassAmbiguous, Scope: providers.ScopeAccount, Code: "fake.timeout"}
	})
	res2 := h.send(messaging.SendInput{Kind: messaging.KindOTP, Sender: single.Number, Recipients: []string{"09122222222"},
		TemplateID: tpl, Params: []string{"5678"}})
	h.drain()
	wantStatus(t, h.statuses(res2), providers.StatusAmbiguous)
	if tot := h.totals(h.tenant.ID); tot.Held != 1140 {
		t.Fatalf("hold must stay open: %+v", tot)
	}

	// Bulk is unchanged: AMBIGUOUS without failover.
	res3 := h.send(messaging.SendInput{Recipients: []string{"09123333333"}})
	h.drain()
	wantStatus(t, h.statuses(res3), providers.StatusAmbiguous)
	if n := len(h.fake(h.acc2).SubmittedRequests()); n != 1 {
		t.Fatalf("bulk AMBIGUOUS failed over (acc2 calls %d)", n)
	}
}

// TestRenderedOTPCapabilityBreaker: an account that refuses rendered OTP
// text (capability) is degraded for the next rendered OTP, so OTPs stop
// paying for the same failing call first.
func TestRenderedOTPCapabilityBreaker(t *testing.T) {
	h := newHarness(t)
	tpl := h.template("کد: {0}") // no provider ref anywhere: rendered text
	h.fake(h.acc1).SetSubmitFunc(func(context.Context, providers.SubmitRequest) (providers.SubmitResult, error) {
		return providers.SubmitResult{}, &providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeCapability, Code: "fake.62"}
	})
	for i, to := range []string{"09121111111", "09122222222"} {
		res := h.send(messaging.SendInput{Kind: messaging.KindOTP, Recipients: []string{to}, TemplateID: tpl, Params: []string{"1"}})
		h.drain()
		if m := h.message(res.Messages[0].ID); m.Status != providers.StatusSubmitted || m.AccountID != h.acc2.ID {
			t.Fatalf("otp %d: %s on %s", i, m.Status, m.AccountID)
		}
	}
	if n := len(h.fake(h.acc1).SubmittedRequests()); n != 1 {
		t.Fatalf("acc1 tried %d times; the capability breaker must route the second OTP elsewhere first", n)
	}
	if n := h.count(`SELECT count(*) FROM routing_circuits WHERE scope = 'capability' AND subject = $1 AND state = 'open'`,
		providers.SubmitBroadcast.String()); n != 1 {
		t.Fatalf("broadcast capability breakers: %d", n)
	}
}

// TestDisabledAccountReroutedAtOnce: waiting messages of an account the
// operator disables move to the line's next account within a sweep, not
// after OrphanAfter; a scheduled message waits for its time (then the
// sweep moves it); the disabled account's leftover submit jobs are
// deleted.
func TestDisabledAccountReroutedAtOnce(t *testing.T) {
	h := newHarness(t)
	now := h.send(messaging.SendInput{Recipients: []string{"09121111111", "09122222222"}})
	at := h.clk.Now().Add(3 * time.Hour)
	later := h.send(messaging.SendInput{Recipients: []string{"09123333333"}, SendAt: &at})
	if err := h.core.Accounts.SetStatus(h.ctx, h.pool, h.acc1.ID, "disabled"); err != nil {
		t.Fatal(err)
	}
	if err := h.msg.Sweep(h.ctx); err != nil { // the leader's minute sweep
		t.Fatal(err)
	}
	h.drain() // runs messaging.reroute, then the new submit jobs
	wantStatus(t, h.statuses(now), providers.StatusSubmitted, providers.StatusSubmitted)
	if m := h.message(later.Messages[0].ID); m.Status != providers.StatusAccepted || m.AccountID != h.acc1.ID {
		t.Fatalf("scheduled message = %s on %s; it must wait for its time", m.Status, m.AccountID)
	}
	// The scheduled message's job stays while it waits (the account may be
	// enabled again before its time).
	if n := h.count(`SELECT count(*) FROM river_job WHERE queue = $1 AND state IN ('available', 'scheduled', 'retryable')`,
		jobs.SubmitQueue(h.acc1.ID)); n != 1 {
		t.Fatalf("submit jobs in the disabled account's queue: %d, want the scheduled one", n)
	}
	h.clk.Advance(4 * time.Hour)
	if err := h.msg.Sweep(h.ctx); err != nil {
		t.Fatal(err)
	}
	h.drain()
	wantStatus(t, h.statuses(later), providers.StatusSubmitted)
	if m := h.message(later.Messages[0].ID); m.AccountID != h.acc2.ID {
		t.Fatalf("scheduled message went through %s", m.AccountID)
	}
	if n := h.count(`SELECT count(*) FROM river_job WHERE queue = $1 AND state IN ('available', 'scheduled', 'retryable')`,
		jobs.SubmitQueue(h.acc1.ID)); n != 0 {
		t.Fatalf("submit jobs left in the disabled account's queue: %d", n)
	}
	if len(h.fake(h.acc1).SubmittedRequests()) != 0 {
		t.Fatal("disabled account was called")
	}

	// The only route disabled: a message planned for later is not failed
	// early.
	single := h.newLine("50070", lines.ClassService, h.tenant.ID, h.acc2.ID)
	at2 := h.clk.Now().Add(24 * time.Hour)
	planned := h.send(messaging.SendInput{Sender: single.Number, Recipients: []string{"09126666666"}, SendAt: &at2})
	if err := h.core.Accounts.SetStatus(h.ctx, h.pool, h.acc2.ID, "disabled"); err != nil {
		t.Fatal(err)
	}
	if n, err := h.msg.RerouteAccount(h.ctx, h.acc2.ID); err != nil || n != 0 {
		t.Fatalf("reroute = %d, %v", n, err)
	}
	wantStatus(t, h.statuses(planned), providers.StatusAccepted)
	if err := h.core.Accounts.SetStatus(h.ctx, h.pool, h.acc2.ID, "active"); err != nil {
		t.Fatal(err)
	}

	// A re-enabled account keeps its messages.
	if err := h.core.Accounts.SetStatus(h.ctx, h.pool, h.acc1.ID, "active"); err != nil {
		t.Fatal(err)
	}
	if n, err := h.msg.RerouteAccount(h.ctx, h.acc1.ID); err != nil || n != 0 {
		t.Fatalf("reroute of an active account = %d, %v", n, err)
	}
}

// TestSubmitStopsBetweenChunksOnShutdown: once the process is stopping, a
// submit job makes no further provider call (a later one could be cut off
// by the soft stop and turn AMBIGUOUS); the rest stays queued for the
// restarted process.
func TestSubmitStopsBetweenChunksOnShutdown(t *testing.T) {
	h := newHarness(t)
	caps := h.fake(h.acc1).Capabilities()
	caps.MaxRecipientsPerCall = 1
	h.fake(h.acc1).SetCapabilities(caps)
	var mu sync.Mutex
	stopping := false
	h.fake(h.acc1).SetSubmitFunc(func(_ context.Context, req providers.SubmitRequest) (providers.SubmitResult, error) {
		mu.Lock()
		stopping = true // SIGTERM arrives during the first call
		mu.Unlock()
		res := providers.SubmitResult{BatchRef: "batch-" + req.Recipients[0].MessageID, RawCode: "ok"}
		for _, r := range req.Recipients {
			res.Results = append(res.Results, providers.RecipientResult{MessageID: r.MessageID, Outcome: providers.OutcomeAccepted,
				Status: providers.StatusSubmitted})
		}
		return res, nil
	})
	h.msg.ShuttingDown = func() bool { mu.Lock(); defer mu.Unlock(); return stopping }
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111", "09122222222", "09123333333"}})
	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusSubmitted, providers.StatusQueued, providers.StatusQueued)
	if n := len(h.fake(h.acc1).SubmittedRequests()); n != 1 {
		t.Fatalf("calls during shutdown: %d", n)
	}
	// The restarted process finishes the job.
	h.msg.ShuttingDown = nil
	h.fake(h.acc1).SetSubmitFunc(nil)
	h.clk.Advance(2 * time.Hour)
	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusSubmitted, providers.StatusSubmitted, providers.StatusSubmitted)
}
