package flowtest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"tekmapayamak/internal/dlr"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/routing"
	"tekmapayamak/internal/webhooks"
)

func TestSendSubmitDeliver(t *testing.T) {
	h := newHarness(t)
	if _, _, err := h.hooks.CreateEndpoint(h.ctx, webhooks.EndpointInput{TenantID: h.tenant.ID,
		URL: "http://127.0.0.1:9/hook", Events: []string{webhooks.EventMessageStatusChanged}, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111", "not-a-number", "+989121111111", "989352222222"},
		Body: "سلام"})
	if res.Accepted != 2 || len(res.Rejected) != 2 || res.Status != "queued" || res.Sandbox {
		t.Fatalf("result = %+v", res)
	}
	if res.Rejected[0].Reason != messaging.ReasonInvalidNumber || res.Rejected[1].Reason != messaging.ReasonDuplicate {
		t.Fatalf("rejections = %+v", res.Rejected)
	}
	// 1000 net + 10% VAT + 40 levy per part.
	if res.TotalPrice != 2*1140 || res.TotalParts != 2 {
		t.Fatalf("price = %d parts = %d", res.TotalPrice, res.TotalParts)
	}
	tot := h.totals(h.tenant.ID)
	if tot.Held != res.TotalPrice || tot.Available != credit-res.TotalPrice {
		t.Fatalf("after intake: %+v", tot)
	}
	wantStatus(t, h.statuses(res), providers.StatusQueued, providers.StatusQueued)

	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusSubmitted, providers.StatusSubmitted)
	tot = h.totals(h.tenant.ID)
	if tot.Held != 0 || tot.Revenue != 2000 || tot.VAT != 200 || tot.Levy != 80 {
		t.Fatalf("after submit: %+v", tot)
	}
	f := h.fake(h.acc1)
	reqs := f.SubmittedRequests()
	if len(reqs) != 1 || reqs[0].Kind != providers.SubmitBroadcast || len(reqs[0].Recipients) != 2 || reqs[0].Sender != "50001" {
		t.Fatalf("submitted = %+v", reqs)
	}
	if n := h.count(`SELECT count(*) FROM dlr_polls`); n != 2 {
		t.Fatalf("dlr polls = %d", n)
	}

	m0 := h.message(res.Messages[0].ID)
	f.SetStatus(m0.BatchRef, m0.MSISDN, providers.StatusDelivered)
	f.SetStatus(m0.BatchRef, "989352222222", providers.StatusSentToOperator)
	h.pollDLR(20 * time.Second)
	wantStatus(t, h.statuses(res), providers.StatusDelivered, providers.StatusSentToOperator)
	if n := h.count(`SELECT count(*) FROM dlr_polls`); n != 1 {
		t.Fatalf("dlr polls after final = %d", n)
	}
	// A late, older report never moves the message back.
	f.SetStatus(m0.BatchRef, m0.MSISDN, providers.StatusSentToOperator)
	tx, _ := h.pool.Begin(h.ctx)
	_, changed, err := h.msg.ApplyProviderStatus(h.ctx, tx, h.acc1.ID, providers.StatusUpdate{MessageID: m0.ID,
		Status: providers.StatusSentToOperator}, "test")
	if err != nil || changed {
		t.Fatalf("late report: changed=%v err=%v", changed, err)
	}
	_ = tx.Rollback(h.ctx)

	// Webhooks: SUBMITTED ×2, DELIVERED, SENT_TO_OPERATOR.
	if n := eventCount(h, webhooks.EventMessageStatusChanged); n != 4 {
		t.Fatalf("webhook deliveries = %d", n)
	}
	evs, err := h.msg.Events(h.ctx, m0.ID)
	if err != nil {
		t.Fatal(err)
	}
	var path []providers.Status
	for _, e := range evs {
		path = append(path, e.To)
	}
	wantStatus(t, path, providers.StatusAccepted, providers.StatusQueued, providers.StatusSubmitting,
		providers.StatusSubmitted, providers.StatusDelivered)
}

func TestPerRecipientOutcomes(t *testing.T) {
	h := newHarness(t)
	f := h.fake(h.acc1)
	f.Reject("989121111111", providers.StatusRejectedBlacklist)
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111", "09122222222"}})
	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusRejectedBlacklist, providers.StatusSubmitted)
	tot := h.totals(h.tenant.ID)
	if tot.Held != 0 || tot.Available != credit-1140 || tot.Revenue != 1000 {
		t.Fatalf("totals = %+v", tot)
	}

	// Silent provider drop: the whole call is pending DLR, charges stay held.
	f.Drop("989123333333")
	res2 := h.send(messaging.SendInput{Recipients: []string{"09123333333", "09124444444"}})
	h.drain()
	wantStatus(t, h.statuses(res2), providers.StatusSubmitted, providers.StatusSubmitted)
	if tot := h.totals(h.tenant.ID); tot.Held != 2*1140 {
		t.Fatalf("pending DLR must keep the hold: %+v", tot)
	}
	f.SetAutoDeliver(true, 0)
	h.pollDLR(20 * time.Second)
	wantStatus(t, h.statuses(res2), providers.StatusRejectedBlacklist, providers.StatusDelivered)
	tot = h.totals(h.tenant.ID)
	if tot.Held != 0 || tot.Revenue != 2000 || tot.Available != credit-2*1140 {
		t.Fatalf("after DLR: %+v", tot)
	}
}

func TestFailoverOnAccountBlocked(t *testing.T) {
	h := newHarness(t)
	h.fake(h.acc1).SetSubmitFunc(func(context.Context, providers.SubmitRequest) (providers.SubmitResult, error) {
		return providers.SubmitResult{}, &providers.Error{Class: providers.ClassAccountBlocked, Scope: providers.ScopeAccount,
			Code: "fake.66", Message: "no credit"}
	})
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111", "09122222222"}})
	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusSubmitted, providers.StatusSubmitted)
	m := h.message(res.Messages[0].ID)
	if m.AccountID != h.acc2.ID || len(m.TriedAccounts) != 1 || m.TriedAccounts[0] != h.acc1.ID {
		t.Fatalf("route = %s tried %v", m.AccountID, m.TriedAccounts)
	}
	if len(h.fake(h.acc2).SubmittedRequests()) != 1 {
		t.Fatal("acc2 not used")
	}
	rec, err := h.core.Accounts.Get(h.ctx, h.pool, h.acc1.ID)
	if err != nil || rec.Circuit != provideraccounts.CircuitOpen {
		t.Fatalf("acc1 circuit = %q err=%v", rec.Circuit, err)
	}
	// The open breaker steers new traffic straight to acc2.
	res2 := h.send(messaging.SendInput{Recipients: []string{"09123333333"}})
	if m := h.message(res2.Messages[0].ID); m.AccountID != h.acc2.ID {
		t.Fatalf("new traffic routed to %s", m.AccountID)
	}
	if tot := h.totals(h.tenant.ID); tot.Held != 1140 || tot.Revenue != 2000 {
		t.Fatalf("totals = %+v", tot)
	}
}

func TestFailoverExhaustedFails(t *testing.T) {
	h := newHarness(t)
	blocked := func(context.Context, providers.SubmitRequest) (providers.SubmitResult, error) {
		return providers.SubmitResult{}, &providers.Error{Class: providers.ClassAccountBlocked, Scope: providers.ScopeAccount, Code: "fake.9"}
	}
	h.fake(h.acc1).SetSubmitFunc(blocked)
	h.fake(h.acc2).SetSubmitFunc(blocked)
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111"}})
	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusFailedProvider)
	if tot := h.totals(h.tenant.ID); tot.Held != 0 || tot.Available != credit || tot.Revenue != 0 {
		t.Fatalf("totals = %+v", tot)
	}
}

func TestAmbiguousNoAutoRetry(t *testing.T) {
	h := newHarness(t)
	h.fake(h.acc1).SetSubmitFunc(func(context.Context, providers.SubmitRequest) (providers.SubmitResult, error) {
		return providers.SubmitResult{}, &providers.Error{Class: providers.ClassAmbiguous, Scope: providers.ScopeAccount,
			Code: "fake.timeout"}
	})
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111", "09122222222", "09123333333"}})
	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusAmbiguous, providers.StatusAmbiguous, providers.StatusAmbiguous)
	if len(h.fake(h.acc1).SubmittedRequests()) != 1 || len(h.fake(h.acc2).SubmittedRequests()) != 0 {
		t.Fatal("AMBIGUOUS must not be retried or failed over")
	}
	if tot := h.totals(h.tenant.ID); tot.Held != 3*1140 {
		t.Fatalf("hold must stay open: %+v", tot)
	}
	// AMBIGUOUS can never be canceled.
	if _, err := h.msg.CancelRequest(h.ctx, h.tenant.ID, res.RequestID, ""); err == nil {
		t.Fatal("cancel of AMBIGUOUS succeeded")
	}

	// Operator decisions.
	if _, err := h.msg.ResolveAmbiguous(h.ctx, res.Messages[0].ID, messaging.ResolveFailed, "not in provider panel", "admin1"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.msg.ResolveAmbiguous(h.ctx, res.Messages[1].ID, messaging.ResolveSent, "", "admin1"); err != nil {
		t.Fatal(err)
	}
	h.fake(h.acc1).SetSubmitFunc(nil)
	if _, err := h.msg.ResolveAmbiguous(h.ctx, res.Messages[2].ID, messaging.ResolveResend, "", "admin1"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.msg.ResolveAmbiguous(h.ctx, res.Messages[2].ID, messaging.ResolveFailed, "", "admin1"); err == nil {
		t.Fatal("second decision on a resolved message succeeded")
	}
	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusFailed, providers.StatusSubmitted, providers.StatusSubmitted)
	tot := h.totals(h.tenant.ID)
	if tot.Held != 0 || tot.Revenue != 2000 || tot.Available != credit-2*1140 {
		t.Fatalf("totals = %+v", tot)
	}
}

func TestTransientRetryThenFailover(t *testing.T) {
	h := newHarness(t)
	calls := 0
	h.fake(h.acc1).SetSubmitFunc(func(context.Context, providers.SubmitRequest) (providers.SubmitResult, error) {
		calls++
		return providers.SubmitResult{}, &providers.Error{Class: providers.ClassTransient, Scope: providers.ScopeAccount, Code: "fake.27"}
	})
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111"}})
	for range messaging.MaxSameRouteAttempts + 1 {
		h.drain()
		h.clk.Advance(15 * time.Minute)
	}
	h.drain()
	if calls != messaging.MaxSameRouteAttempts {
		t.Fatalf("acc1 calls = %d, want %d", calls, messaging.MaxSameRouteAttempts)
	}
	wantStatus(t, h.statuses(res), providers.StatusSubmitted)
	if m := h.message(res.Messages[0].ID); m.AccountID != h.acc2.ID {
		t.Fatalf("account = %s", m.AccountID)
	}
}

func TestOTPTransientFailsOverAtOnce(t *testing.T) {
	h := newHarness(t)
	tpl := h.template("کد ورود شما: {0}")
	h.fake(h.acc1).SetSubmitFunc(func(context.Context, providers.SubmitRequest) (providers.SubmitResult, error) {
		return providers.SubmitResult{}, &providers.Error{Class: providers.ClassTransient, Scope: providers.ScopeAccount, Code: "fake.20"}
	})
	res := h.send(messaging.SendInput{Kind: messaging.KindOTP, Recipients: []string{"09121111111"}, TemplateID: tpl, Params: []string{"12345"}})
	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusSubmitted)
	m := h.message(res.Messages[0].ID)
	if m.AccountID != h.acc2.ID || m.Class != routing.ClassOTP {
		t.Fatalf("otp route = %s class %s", m.AccountID, m.Class)
	}
}

func TestCapabilityFailover(t *testing.T) {
	h := newHarness(t)
	caps := h.fake(h.acc1).Capabilities()
	caps.P2P = false
	h.fake(h.acc1).SetCapabilities(caps)
	res := h.send(messaging.SendInput{Kind: messaging.KindP2P, P2P: []messaging.P2PItem{
		{Recipient: "09121111111", Body: "a"}, {Recipient: "09122222222", Body: "b"}}})
	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusSubmitted, providers.StatusSubmitted)
	reqs := h.fake(h.acc2).SubmittedRequests()
	if len(reqs) != 1 || reqs[0].Kind != providers.SubmitP2P || reqs[0].Recipients[1].Body != "b" {
		t.Fatalf("acc2 requests = %+v", reqs)
	}
}

func TestChunkingByLiveCapabilities(t *testing.T) {
	h := newHarness(t)
	caps := h.fake(h.acc1).Capabilities()
	caps.MaxRecipientsPerCall = 2
	h.fake(h.acc1).SetCapabilities(caps)
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111", "09122222222", "09123333333", "09124444444", "09125555555"}})
	h.drain()
	if n := len(h.fake(h.acc1).SubmittedRequests()); n != 3 {
		t.Fatalf("calls = %d, want 3", n)
	}
	for _, st := range h.statuses(res) {
		if st != providers.StatusSubmitted {
			t.Fatalf("statuses = %v", h.statuses(res))
		}
	}

	// P2P with a repeated number: each call has unique MSISDNs.
	res2 := h.send(messaging.SendInput{Kind: messaging.KindP2P, P2P: []messaging.P2PItem{
		{Recipient: "09121111111", Body: "a"}, {Recipient: "09121111111", Body: "b"}}})
	h.drain()
	wantStatus(t, h.statuses(res2), providers.StatusSubmitted, providers.StatusSubmitted)
	reqs := h.fake(h.acc1).SubmittedRequests()
	if len(reqs) != 5 || len(reqs[3].Recipients) != 1 || len(reqs[4].Recipients) != 1 {
		t.Fatalf("p2p calls = %d", len(reqs))
	}
}

func TestTemplateRefAndRenderedFallback(t *testing.T) {
	h := newHarness(t)
	tpl := h.template("کد: {0}")
	if err := h.core.Templates.SetProviderRef(h.ctx, h.pool, tpl, h.acc1.ID, "otp-777"); err != nil {
		t.Fatal(err)
	}
	h.send(messaging.SendInput{Kind: messaging.KindOTP, Recipients: []string{"09121111111"}, TemplateID: tpl, Params: []string{"4321"}})
	h.drain()
	reqs := h.fake(h.acc1).SubmittedRequests()
	if len(reqs) != 1 || reqs[0].Kind != providers.SubmitTemplate || reqs[0].TemplateRef != "otp-777" ||
		reqs[0].Params[0] != "4321" || reqs[0].ValidityPeriod == 0 {
		t.Fatalf("template request = %+v", reqs)
	}
	// acc1 blocked: acc2 has no ref and sends the rendered text.
	h.fake(h.acc1).SetSubmitFunc(func(context.Context, providers.SubmitRequest) (providers.SubmitResult, error) {
		return providers.SubmitResult{}, &providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeTemplate, Code: "fake.31"}
	})
	res := h.send(messaging.SendInput{Kind: messaging.KindOTP, Recipients: []string{"09122222222"}, TemplateID: tpl, Params: []string{"9999"}})
	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusSubmitted)
	r2 := h.fake(h.acc2).SubmittedRequests()
	if len(r2) != 1 || r2[0].Kind != providers.SubmitBroadcast || r2[0].Body != "کد: 9999" {
		t.Fatalf("rendered fallback = %+v", r2)
	}
}

func TestPushDLRRacingSubmit(t *testing.T) {
	h := newHarness(t)
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111"}})
	id := res.Messages[0].ID
	// A push report that arrives before the submit worker ran is snoozed.
	err := h.dlr.ApplyPush(h.ctx, dlr.PushArgs{AccountID: h.acc1.ID, Update: providers.StatusUpdate{MessageID: id,
		Status: providers.StatusDelivered, RawCode: "DELIVRD"}})
	var snooze *river.JobSnoozeError
	if !errors.As(err, &snooze) {
		t.Fatalf("early push = %v, want snooze", err)
	}
	h.drain()
	if st := h.message(id).Status; st != providers.StatusSubmitted {
		t.Fatalf("status = %s", st)
	}
	if err := h.dlr.EnqueuePush(h.ctx, h.acc1.ID, providers.StatusUpdate{MessageID: id, Status: providers.StatusDelivered,
		RawCode: "DELIVRD"}); err != nil {
		t.Fatal(err)
	}
	h.drain()
	if st := h.message(id).Status; st != providers.StatusDelivered {
		t.Fatalf("after push status = %s", st)
	}
	// Redelivery of the same report is harmless.
	if err := h.dlr.EnqueuePush(h.ctx, h.acc1.ID, providers.StatusUpdate{MessageID: id, Status: providers.StatusDelivered}); err != nil {
		t.Fatal(err)
	}
	h.drain()
	if tot := h.totals(h.tenant.ID); tot.Revenue != 1000 || tot.Held != 0 {
		t.Fatalf("totals = %+v", tot)
	}
	// A report from another account is ignored.
	tx, _ := h.pool.Begin(h.ctx)
	defer tx.Rollback(h.ctx) //nolint:errcheck
	if m, changed, err := h.msg.ApplyProviderStatus(h.ctx, tx, h.acc2.ID, providers.StatusUpdate{MessageID: id,
		Status: providers.StatusUndelivered}, "test"); m != nil || changed || err != nil {
		t.Fatalf("foreign report applied: %v %v %v", m, changed, err)
	}
}
