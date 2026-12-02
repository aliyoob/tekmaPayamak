package flowtest

import (
	"context"
	"fmt"
	"testing"
	"time"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/messaging/devcore"
	"tekmapayamak/internal/providers"
)

func TestDisabledAccountFailsOverWithoutBreaker(t *testing.T) {
	h := newHarness(t)
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111"}})
	if err := h.core.Accounts.SetStatus(h.ctx, h.pool, h.acc1.ID, "disabled"); err != nil {
		t.Fatal(err)
	}
	h.drain()
	if m := h.message(res.Messages[0].ID); m.Status != providers.StatusSubmitted || m.AccountID != h.acc2.ID {
		t.Fatalf("message = %s on %s", m.Status, m.AccountID)
	}
	if n := h.count(`SELECT count(*) FROM routing_circuits`); n != 0 {
		t.Fatalf("a disabled account must not open a breaker: %d", n)
	}
}

func TestRouteScopedRejectionKeepsProviderStatus(t *testing.T) {
	h := newHarness(t)
	single := h.newLine("50050", lines.ClassService, h.tenant.ID, h.acc1.ID)
	h.fake(h.acc1).ScriptRecipient("989121111111", providers.OutcomeRejected, &providers.Error{Class: providers.ClassPermanent,
		Scope: providers.ScopeSenderLine, Code: "fake.18", Status: providers.StatusRejectedSender})
	res := h.send(messaging.SendInput{Sender: single.Number, Recipients: []string{"09121111111", "09122222222"}})
	h.drain()
	wantStatus(t, h.statuses(res), providers.StatusRejectedSender, providers.StatusSubmitted)
	if n := h.count(`SELECT count(*) FROM routing_circuits WHERE scope = 'sender_line' AND subject = '50050' AND state = 'open'`); n != 1 {
		t.Fatalf("sender-line breaker not opened")
	}
	if tot := h.totals(h.tenant.ID); tot.Held != 0 || tot.Revenue != 1000 {
		t.Fatalf("totals = %+v", tot)
	}
}

func TestExpiryLeavesAmbiguousToOperators(t *testing.T) {
	h := newHarness(t)
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111"}})
	h.drain()
	id := res.Messages[0].ID
	if _, err := h.pool.Exec(h.ctx, `UPDATE messages SET status = 'AMBIGUOUS', charge_state = 'held' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	h.pollDLR(73 * time.Hour)
	if st := h.message(id).Status; st != providers.StatusAmbiguous {
		t.Fatalf("expiry changed AMBIGUOUS to %s", st)
	}
	if n := h.count(`SELECT count(*) FROM dlr_polls`); n != 0 {
		t.Fatalf("poll row left: %d", n)
	}
}

func TestAdminListsWithoutTenantFilter(t *testing.T) {
	h := newHarness(t)
	for range 3 {
		h.send(messaging.SendInput{Recipients: []string{"09121111111"}})
	}
	page1, next, err := h.msg.ListRequests(h.ctx, messaging.RequestFilter{}, messaging.Page{Limit: 2})
	if err != nil || len(page1) != 2 || next == "" || page1[0].StatusCounts["QUEUED"] != 1 {
		t.Fatalf("page 1 = %d, %q, %v", len(page1), next, err)
	}
	page2, next2, err := h.msg.ListRequests(h.ctx, messaging.RequestFilter{}, messaging.Page{Limit: 2, Cursor: next})
	if err != nil || len(page2) != 1 || next2 != "" || page2[0].ID == page1[1].ID {
		t.Fatalf("page 2 = %d, %q, %v", len(page2), next2, err)
	}
	for _, n := range []string{"09121111111", "09122222222", "09123333333"} {
		if _, err := h.msg.AddOptOut(h.ctx, h.pool, h.tenant.ID, n, "admin"); err != nil {
			t.Fatal(err)
		}
	}
	all, next, err := h.msg.ListOptOuts(h.ctx, h.pool, "", "", messaging.Page{Limit: 2})
	if err != nil || len(all) != 2 || next == "" {
		t.Fatalf("optouts = %d %q %v", len(all), next, err)
	}
	rest, _, err := h.msg.ListOptOuts(h.ctx, h.pool, "", "", messaging.Page{Limit: 2, Cursor: next})
	if err != nil || len(rest) != 1 {
		t.Fatalf("optouts page 2 = %d %v", len(rest), err)
	}
	bl, _, err := h.msg.ListBlacklist(h.ctx, h.pool, "", messaging.Page{})
	if err != nil || len(bl) != 0 {
		t.Fatalf("blacklist = %v %v", bl, err)
	}
}

// Review finding 1: NotFound ×3 on an AMBIGUOUS message must not charge it.
func TestAmbiguousNotFoundIsNotCharged(t *testing.T) {
	h := newHarness(t)
	h.fake(h.acc1).ScriptRecipient("989121111111", providers.OutcomeAmbiguous, nil)
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111"}})
	h.drain()
	m := h.message(res.Messages[0].ID)
	if m.Status != providers.StatusAmbiguous || m.BatchRef == "" {
		t.Fatalf("setup: %s batch %q", m.Status, m.BatchRef)
	}
	h.fake(h.acc1).MarkNotFound(m.BatchRef, m.MSISDN)
	for range 6 {
		h.pollDLR(5 * time.Minute)
	}
	m = h.message(m.ID)
	if m.Status != providers.StatusAmbiguous || m.ChargeState != messaging.ChargeHeld {
		t.Fatalf("AMBIGUOUS + not found = %s / %s", m.Status, m.ChargeState)
	}
	if tot := h.totals(h.tenant.ID); tot.Revenue != 0 || tot.Held != 1140 {
		t.Fatalf("totals = %+v", tot)
	}
}

// Review finding 2: a message leaving AMBIGUOUS without refs still expires.
func TestResolveSentWithoutRefsExpires(t *testing.T) {
	h := newHarness(t)
	h.fake(h.acc1).SetSubmitFunc(func(context.Context, providers.SubmitRequest) (providers.SubmitResult, error) {
		return providers.SubmitResult{}, &providers.Error{Class: providers.ClassAmbiguous, Scope: providers.ScopeAccount, Code: "fake.timeout"}
	})
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111"}})
	h.drain()
	if _, err := h.msg.ResolveAmbiguous(h.ctx, res.Messages[0].ID, messaging.ResolveSent, "", "op"); err != nil {
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM dlr_polls WHERE push`); n != 1 {
		t.Fatalf("expiry rows = %d", n)
	}
	h.pollDLR(73 * time.Hour)
	if st := h.message(res.Messages[0].ID).Status; st != providers.StatusExpired {
		t.Fatalf("status = %s", st)
	}
}

// Review finding 3: an account recovers after its breaker cooldown.
func TestAccountRecoversAfterCooldown(t *testing.T) {
	h := newHarness(t)
	h.fake(h.acc1).SetSubmitFunc(func(context.Context, providers.SubmitRequest) (providers.SubmitResult, error) {
		return providers.SubmitResult{}, &providers.Error{Class: providers.ClassAccountBlocked, Scope: providers.ScopeAccount, Code: "fake.credit"}
	})
	h.send(messaging.SendInput{Recipients: []string{"09121111111"}})
	h.drain()
	h.fake(h.acc1).SetSubmitFunc(nil)
	res := h.send(messaging.SendInput{Recipients: []string{"09122222222"}})
	if m := h.message(res.Messages[0].ID); m.AccountID != h.acc2.ID {
		t.Fatalf("during cooldown routed to %s", m.AccountID)
	}
	h.clk.Advance(2 * time.Hour)
	res = h.send(messaging.SendInput{Recipients: []string{"09123333333"}})
	h.drain()
	if m := h.message(res.Messages[0].ID); m.AccountID != h.acc1.ID || m.Status != providers.StatusSubmitted {
		t.Fatalf("after cooldown: %s on %s", m.Status, m.AccountID)
	}
	if rec, _ := h.core.Accounts.Get(h.ctx, h.pool, h.acc1.ID); rec.Circuit != "closed" {
		t.Fatalf("mirror = %q, want closed after a successful probe", rec.Circuit)
	}
}

// Review finding 5: a breaker opened by a call is not closed by the same call.
func TestTripNotUndoneBySameCall(t *testing.T) {
	h := newHarness(t)
	h.fake(h.acc1).ScriptRecipient("989121111111", providers.OutcomeRetry, &providers.Error{Class: providers.ClassAccountBlocked,
		Scope: providers.ScopeAccount, Code: "fake.credit"})
	res := h.send(messaging.SendInput{Recipients: []string{"09121111111", "09122222222"}})
	h.drain()
	if n := h.count(`SELECT count(*) FROM routing_circuits WHERE account_id = $1 AND scope = 'account' AND state = 'open'`, h.acc1.ID); n != 1 {
		t.Fatal("account breaker closed by the accepted recipient of the same call")
	}
	if m := h.message(res.Messages[0].ID); m.AccountID != h.acc2.ID || m.Status != providers.StatusSubmitted {
		t.Fatalf("blocked recipient: %s on %s", m.Status, m.AccountID)
	}
}

// Review finding 4: the sweeper respects pacing (MaxTPS).
func TestSweepKeepsPacing(t *testing.T) {
	h := newHarness(t)
	tn := h.newTenant(devcore.TenantSpec{Name: "slow", MaxTPS: 1})
	line := h.newLine("50078", lines.ClassService, tn.ID, h.acc1.ID)
	var last messaging.SendResult
	for i := range 25 {
		rs := make([]string, 100)
		for j := range rs {
			rs[j] = fmt.Sprintf("0912%07d", i*100+j)
		}
		last = h.send(messaging.SendInput{TenantID: tn.ID, Sender: line.Number, Recipients: rs})
	}
	if m := h.message(last.Messages[0].ID); m.NotBefore == nil || m.NotBefore.Sub(h.clk.Now()) < 30*time.Minute {
		t.Fatalf("paced message not_before = %v", m.NotBefore)
	}
	h.clk.Advance(31 * time.Minute)
	h.drain()
	before := h.count(`SELECT count(*) FROM messages WHERE status = 'SUBMITTED' AND tenant_id = $1`, tn.ID)
	if err := h.msg.Sweep(h.ctx); err != nil {
		t.Fatal(err)
	}
	h.drain()
	if after := h.count(`SELECT count(*) FROM messages WHERE status = 'SUBMITTED' AND tenant_id = $1`, tn.ID); after != before {
		t.Fatalf("sweep sent paced messages early: %d → %d", before, after)
	}
	if before < 1800 || before > 1900 {
		t.Fatalf("paced submits at +31m = %d, want ≈1860 (1 msg/s)", before)
	}
}
