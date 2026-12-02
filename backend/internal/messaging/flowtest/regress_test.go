package flowtest

import (
	"testing"
	"time"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/messaging"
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
