package flowtest

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"tekmapayamak/internal/inbound"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/messaging/devcore"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/webhooks"
)

func TestInboundPollSplitsAndOptsOut(t *testing.T) {
	h := newHarness(t)
	if _, _, err := h.hooks.CreateEndpoint(h.ctx, webhooks.EndpointInput{TenantID: h.tenant.ID,
		URL: "http://127.0.0.1:9/hook", Events: []string{webhooks.EventInboundReceived}, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	f := h.fake(h.acc1)
	f.SetInboundPageSize(2)
	base := h.clk.Now().Add(-10 * time.Minute)
	texts := []string{"سلام", "لغو ۱۱", "سفارش", "ممنون", "؟"}
	for i, txt := range texts {
		f.AddInbound(providers.InboundMessage{Line: h.line.Number, From: "0912100000" + string(rune('0'+i)), Text: txt,
			ReceivedAt: base.Add(time.Duration(i) * time.Minute)})
	}
	if err := h.inb.PollOnce(h.ctx); err != nil {
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM inbound_messages`); n != len(texts) {
		t.Fatalf("stored %d, want %d (truncated windows must be split)", n, len(texts))
	}
	// Overlapping window: polling again stores nothing new.
	h.clk.Advance(30 * time.Second)
	if err := h.inb.PollOnce(h.ctx); err != nil {
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM inbound_messages`); n != len(texts) {
		t.Fatalf("after re-poll %d", n)
	}
	if n := h.count(`SELECT count(*) FROM optouts WHERE tenant_id = $1 AND msisdn = '989121000001' AND source = 'keyword'`, h.tenant.ID); n != 1 {
		t.Fatalf("opt-out not recorded")
	}
	if n := eventCount(h, webhooks.EventInboundReceived); n != len(texts) {
		t.Fatalf("inbound webhooks = %d", n)
	}
	items, _, err := h.inb.List(h.ctx, inbound.Filter{TenantID: h.tenant.ID}, messaging.Page{Limit: 2})
	if err != nil || len(items) != 2 || items[0].Text != "؟" {
		t.Fatalf("list = %+v, %v", items, err)
	}
}

func TestInboundPushAndSharedLineOptOut(t *testing.T) {
	h := newHarness(t)
	shared := h.newLine("10001", lines.ClassAdvertising, "", h.acc1.ID)
	openAllDay(t, h, false)
	// The tenant sent from the shared line; the reply opts out of that tenant.
	h.send(messaging.SendInput{Sender: shared.Number, Recipients: []string{"09127777777"}})
	h.drain()
	m := providers.InboundMessage{AccountID: h.acc1.ID, Line: shared.Number, From: "+989127777777", Text: "لغو11",
		ReceivedAt: h.clk.Now(), ProviderRef: "smpp-mo-1"}
	if err := h.inb.HandlePush(h.ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := h.inb.HandlePush(h.ctx, m); err != nil { // redelivery
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM inbound_messages WHERE tenant_id IS NULL`); n != 1 {
		t.Fatalf("shared-line MO stored %d times", n)
	}
	if n := h.count(`SELECT count(*) FROM optouts WHERE tenant_id = $1 AND msisdn = '989127777777'`, h.tenant.ID); n != 1 {
		t.Fatal("shared-line opt-out not attributed to the last sender")
	}
	// A line that does not collect inbound drops pushes.
	l := h.newLine("50077", lines.ClassService, h.tenant.ID, h.acc1.ID)
	l.Inbound = false
	if err := h.core.Lines.UpdateLine(h.ctx, h.pool, l); err != nil {
		t.Fatal(err)
	}
	if err := h.inb.HandlePush(h.ctx, providers.InboundMessage{Line: "50077", From: "09121111111", Text: "x",
		ProviderRef: "r2", ReceivedAt: h.clk.Now()}); err != nil {
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM inbound_messages WHERE line_number = '50077'`); n != 0 {
		t.Fatal("non-inbound line stored MO")
	}
	// Opted out: the next advertising send skips the number.
	res := h.send(messaging.SendInput{Sender: shared.Number, Recipients: []string{"09127777777", "09128888888"}})
	if res.Accepted != 1 || res.Rejected[0].Reason != messaging.ReasonOptedOut {
		t.Fatalf("result = %+v", res)
	}
}

// fakeQueues records reconciler calls.
type fakeQueues struct {
	mu      sync.Mutex
	ensured []string
	removed []string
}

func (f *fakeQueues) EnsureQueue(_ context.Context, name string, _ int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensured = append(f.ensured, name)
	return nil
}

func (f *fakeQueues) RemoveQueue(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, name)
	return nil
}

type fakeAdapters struct {
	got         []string
	invalidated []string
}

func (f *fakeAdapters) Get(acc providers.Account) (providers.Adapter, error) {
	f.got = append(f.got, acc.ID)
	return nil, nil
}
func (f *fakeAdapters) Invalidate(id string) { f.invalidated = append(f.invalidated, id) }

func TestReconciler(t *testing.T) {
	h := newHarness(t)
	h.reg.Register("smpp_test", providers.PlacementGateway, func(providers.Account, providers.FactoryDeps) (providers.Adapter, error) {
		return nil, nil
	})
	gw, err := h.core.Accounts.CreateAccount(h.ctx, h.pool, devcore.AccountSpec{Kind: "smpp_test", Name: "smpp",
		Config: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	q, ad := &fakeQueues{}, &fakeAdapters{}
	var rerouted []string
	worker := &messaging.Reconciler{Accounts: h.core.Accounts, DB: h.pool, Queues: q, Adapters: ad,
		Placement: h.reg.Placement, Log: slog.New(slog.DiscardHandler),
		Reroute: func(_ context.Context, id string) error { rerouted = append(rerouted, id); return nil }}
	if err := worker.Once(h.ctx); err != nil {
		t.Fatal(err)
	}
	slices.Sort(q.ensured)
	want := []string{jobs.SubmitQueue(h.acc1.ID), jobs.SubmitQueue(h.acc2.ID)}
	slices.Sort(want)
	if !slices.Equal(q.ensured, want) || len(ad.got) != 0 {
		t.Fatalf("worker ensured %v, built %v", q.ensured, ad.got)
	}
	if err := h.core.Accounts.SetStatus(h.ctx, h.pool, h.acc2.ID, "disabled"); err != nil {
		t.Fatal(err)
	}
	if err := worker.Once(h.ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(q.removed, []string{jobs.SubmitQueue(h.acc2.ID)}) || !slices.Equal(ad.invalidated, []string{h.acc2.ID}) {
		t.Fatalf("removed %v invalidated %v", q.removed, ad.invalidated)
	}
	if !slices.Equal(rerouted, []string{h.acc2.ID}) {
		t.Fatalf("rerouted %v: a disabled account's waiting messages must be rerouted at once", rerouted)
	}

	gq, gad := &fakeQueues{}, &fakeAdapters{}
	gateway := &messaging.Reconciler{Accounts: h.core.Accounts, DB: h.pool, Queues: gq, Adapters: gad,
		Placement: h.reg.Placement, InGateway: true, Log: slog.New(slog.DiscardHandler)}
	if err := gateway.Once(h.ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gq.ensured, []string{jobs.SubmitQueue(gw.ID)}) || !slices.Equal(gad.got, []string{gw.ID}) {
		t.Fatalf("gateway ensured %v, built %v (binds must open eagerly)", gq.ensured, gad.got)
	}
	// Unchanged version: no rebuild on the next pass.
	if err := gateway.Once(h.ctx); err != nil {
		t.Fatal(err)
	}
	if len(gad.got) != 1 {
		t.Fatalf("rebuilt without a version change: %v", gad.got)
	}
}
