package fake_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/fake"
)

var t0 = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

func recipients(n int, body string) []providers.Recipient {
	out := make([]providers.Recipient, n)
	for i := range out {
		out[i] = providers.Recipient{MessageID: fmt.Sprintf("m%d", i), MSISDN: fmt.Sprintf("98912%07d", i), Body: body}
	}
	return out
}

func broadcast(rs []providers.Recipient) providers.SubmitRequest {
	return providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "5000", Body: "hi", Recipients: rs}
}

func dlrQueries(res providers.SubmitResult, req providers.SubmitRequest) []providers.DLRQuery {
	q := make([]providers.DLRQuery, len(req.Recipients))
	for i, r := range req.Recipients {
		q[i] = providers.DLRQuery{MessageID: r.MessageID, BatchRef: res.BatchRef, MSISDN: r.MSISDN}
	}
	return q
}

func TestSubmitEnforcesContract(t *testing.T) {
	long := strings.Repeat("a", 161) // 2 parts
	dup := recipients(2, "x")
	dup[1].MSISDN = dup[0].MSISDN
	cases := []struct {
		name string
		req  providers.SubmitRequest
		code string
	}{
		{"100 recipients ok", broadcast(recipients(100, "")), ""},
		{"101 recipients (code 26)", broadcast(recipients(101, "")), providers.CodeTooManyRecipients},
		{"100 x 5 parts (code 23)", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "5000", Body: "hi", Parts: 5,
			Recipients: recipients(100, "")}, providers.CodeTooManyParts},
		{"body counted even if Parts under-declared", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "5000", Body: long, Parts: 1,
			Recipients: recipients(51, "")}, providers.CodeTooManyParts},
		{"p2p 50 x 2 parts ok", providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: "5000", Recipients: recipients(50, long)}, ""},
		{"p2p 51 x 2 parts", providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: "5000", Recipients: recipients(51, long)}, providers.CodeTooManyParts},
		{"duplicate msisdn", providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: "5000", Recipients: dup}, providers.CodeDuplicateMSISDN},
		{"empty", broadcast(nil), providers.CodeNoRecipients},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := fake.New(clock.NewFake(t0))
			res, err := p.Submit(context.Background(), c.req)
			if c.code == "" {
				if err != nil {
					t.Fatalf("unexpected %v", err)
				}
				if verr := res.Validate(c.req); verr != nil {
					t.Fatalf("fake produced an invalid result: %v", verr)
				}
				return
			}
			pe := providers.AsError(err)
			if err == nil || pe.Code != c.code || pe.Class != providers.ClassPermanent {
				t.Fatalf("got %v, want %s", err, c.code)
			}
			if got := len(p.SubmittedRequests()); got != 1 {
				t.Fatalf("refused request must still be recorded, got %d", got)
			}
		})
	}
}

func TestSubmitHonoursCapabilities(t *testing.T) {
	p := fake.New(nil)
	p.SetCapabilities(providers.Capabilities{Broadcast: true, MaxRecipientsPerCall: 2})
	if _, err := p.Submit(context.Background(), broadcast(recipients(3, ""))); providers.AsError(err).Code != providers.CodeTooManyRecipients {
		t.Fatalf("custom limit ignored: %v", err)
	}
	req := providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: "5000", Recipients: recipients(1, "x")}
	if _, err := p.Submit(context.Background(), req); providers.AsError(err).Code != providers.CodeUnsupportedKind {
		t.Fatalf("unsupported kind accepted: %v", err)
	}
}

func TestPerRecipientOutcomes(t *testing.T) {
	ctx := context.Background()
	p := fake.New(clock.NewFake(t0))
	rs := recipients(4, "")
	p.Reject(rs[0].MSISDN, providers.StatusRejectedBlacklist)
	p.ScriptRecipient(rs[1].MSISDN, providers.OutcomeRetry, &providers.Error{Class: providers.ClassRateLimited, Code: "smpp.0x58"})
	p.ScriptRecipient(rs[2].MSISDN, providers.OutcomeAmbiguous, nil)
	req := broadcast(rs)

	res, err := p.Submit(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Validate(req); err != nil {
		t.Fatalf("invalid result: %v", err)
	}
	want := []struct {
		o  providers.Outcome
		st providers.Status
	}{
		{providers.OutcomeRejected, providers.StatusRejectedBlacklist},
		{providers.OutcomeRetry, ""},
		{providers.OutcomeAmbiguous, providers.StatusAmbiguous},
		{providers.OutcomeAccepted, providers.StatusSubmitted},
	}
	for i, w := range want {
		if got := res.Results[i]; got.Outcome != w.o || got.Status != w.st {
			t.Errorf("recipient %d: %s/%s, want %s/%s", i, got.Outcome, got.Status, w.o, w.st)
		}
	}

	ups, err := p.PullDLR(ctx, dlrQueries(res, req))
	if err != nil {
		t.Fatal(err)
	}
	// Rejected and retried recipients were never sent: no DLR state.
	got := map[string]providers.Status{}
	for _, u := range ups {
		got[u.MessageID] = u.Status
	}
	if len(got) != 2 || got["m2"] != providers.StatusSubmitted || got["m3"] != providers.StatusSubmitted {
		t.Fatalf("dlr = %v", got)
	}

	// Clearing a script restores acceptance.
	p.ScriptRecipient(rs[1].MSISDN, providers.OutcomeAccepted, nil)
	res, err = p.Submit(ctx, broadcast(rs[1:2]))
	if err != nil || res.Results[0].Outcome != providers.OutcomeAccepted {
		t.Fatalf("script not cleared: %+v %v", res, err)
	}
}

func TestDropIsReportedAsCountOnly(t *testing.T) {
	ctx := context.Background()
	p := fake.New(clock.NewFake(t0))
	rs := recipients(3, "")
	p.Drop(rs[1].MSISDN)
	req := broadcast(rs)
	res, err := p.Submit(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Validate(req); err != nil {
		t.Fatal(err)
	}
	if res.ProviderDropped != 1 {
		t.Fatalf("ProviderDropped = %d", res.ProviderDropped)
	}
	for i, r := range res.Results {
		if r.Outcome != providers.OutcomePendingDLR {
			t.Errorf("recipient %d outcome %s, want pending_dlr", i, r.Outcome)
		}
	}
	ups, _ := p.PullDLR(ctx, dlrQueries(res, req))
	for _, u := range ups {
		want := providers.StatusSubmitted
		if u.MessageID == "m1" {
			want = providers.StatusRejectedBlacklist
		}
		if u.Status != want {
			t.Errorf("%s: %s, want %s", u.MessageID, u.Status, want)
		}
	}

	// Every recipient dropped: whole-call permanent error with a status.
	_, err = p.Submit(ctx, broadcast(rs[1:2]))
	pe := providers.AsError(err)
	if err == nil || !pe.RouteIndependent() || pe.FinalStatus() != providers.StatusRejectedBlacklist {
		t.Fatalf("all dropped: %v", err)
	}
}

func TestDLR(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewFake(t0)
	p := fake.New(clk)
	req := broadcast(recipients(2, ""))
	res, err := p.Submit(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	q := dlrQueries(res, req)

	// Unknown batches are omitted, never a final UNKNOWN.
	ups, err := p.PullDLR(ctx, []providers.DLRQuery{{MessageID: "x", BatchRef: "other", MSISDN: "989120000000"}})
	if err != nil || len(ups) != 0 {
		t.Fatalf("unknown batch: %+v %v", ups, err)
	}

	p.SetStatus(res.BatchRef, req.Recipients[0].MSISDN, providers.StatusSentToOperator)
	p.MarkNotFound(res.BatchRef, req.Recipients[1].MSISDN)
	ups, _ = p.PullDLR(ctx, q)
	if len(ups) != 2 || ups[0].Status != providers.StatusSentToOperator || ups[0].MessageID != "m0" ||
		!ups[1].NotFound || ups[1].Status != "" {
		t.Fatalf("scripted dlr: %+v", ups)
	}

	p.SetAutoDeliver(true, time.Minute)
	ups, _ = p.PullDLR(ctx, q[:1])
	if ups[0].Status != providers.StatusSentToOperator {
		t.Fatalf("delivered before the delay: %+v", ups)
	}
	clk.Advance(time.Minute)
	ups, _ = p.PullDLR(ctx, q)
	if ups[0].Status != providers.StatusDelivered || !ups[1].NotFound {
		t.Fatalf("auto deliver: %+v", ups)
	}

	if _, err := p.PullDLR(ctx, make([]providers.DLRQuery, p.MaxDLRBatch()+1)); err == nil {
		t.Fatal("oversized DLR batch accepted")
	}
}

func TestInboundPaging(t *testing.T) {
	ctx := context.Background()
	p := fake.New(nil)
	p.SetInboundPageSize(2)
	for i := range 3 {
		p.AddInbound(providers.InboundMessage{Line: "5000", From: "989121111111", Text: fmt.Sprint(i),
			ReceivedAt: t0.Add(time.Duration(3-i) * time.Second)})
	}
	p.AddInbound(providers.InboundMessage{Line: "6000", Text: "other line", ReceivedAt: t0})

	page, err := p.PullInbound(ctx, "5000", t0, t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !page.Truncated || len(page.Messages) != 2 || page.Messages[0].Text != "2" {
		t.Fatalf("page = %+v", page)
	}
	if page.Messages[0].ProviderRef == "" || page.Messages[0].ProviderRef == page.Messages[1].ProviderRef {
		t.Fatal("ProviderRef must be filled and distinct")
	}
	again, _ := p.PullInbound(ctx, "5000", t0, t0.Add(time.Hour))
	if again.Messages[0].ProviderRef != page.Messages[0].ProviderRef {
		t.Fatal("pull must be non-destructive and deterministic")
	}
	// Splitting the window fits under the page size.
	half, _ := p.PullInbound(ctx, "5000", t0, t0.Add(2*time.Second))
	if half.Truncated || len(half.Messages) != 1 {
		t.Fatalf("half window = %+v", half)
	}
}

func TestRegisterSharesInstancePerAccount(t *testing.T) {
	r := providers.NewRegistry()
	inst := fake.Register(r)
	deps := providers.FactoryDeps{Clock: clock.NewFake(t0)}

	a1, err := r.Build(providers.Account{ID: "a1", Kind: providers.KindFake, Version: "1"}, deps)
	if err != nil {
		t.Fatal(err)
	}
	req := broadcast(recipients(1, ""))
	res, err := a1.(*fake.Provider).Submit(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}

	// A rebuild (new Manager, new Version) sees the same state.
	again, _ := r.Build(providers.Account{ID: "a1", Kind: providers.KindFake, Version: "2",
		Config: json.RawMessage(`{"autoDeliver":true}`)}, deps)
	if again != a1 {
		t.Fatal("same account must share one instance")
	}
	ups, _ := again.(*fake.Provider).PullDLR(context.Background(), dlrQueries(res, req))
	if len(ups) != 1 || ups[0].Status != providers.StatusDelivered {
		t.Fatalf("config autoDeliver / shared state: %+v", ups)
	}

	other, _ := r.Build(providers.Account{ID: "a2", Kind: providers.KindFake}, deps)
	if other == a1 {
		t.Fatal("accounts must not share instances")
	}
	if got, ok := inst.Get("a1"); !ok || got != a1 {
		t.Fatal("Instances.Get")
	}
	if _, ok := inst.Get("nope"); ok {
		t.Fatal("Instances.Get of unknown account")
	}
}

func TestConfig(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		ok   bool
	}{
		{"empty", ``, true},
		{"null", `null`, true},
		{"object", `{}`, true},
		{"full", `{"autoDeliver":true,"autoDeliverAfter":"10s","reject":{"989121111111":"REJECTED_BLACKLIST"},
			"maxRecipientsPerCall":10,"maxTotalParts":20,"inboundPageSize":5}`, true},
		{"typo", `{"autoDeliverr":true}`, false},
		{"bad duration", `{"autoDeliverAfter":"soon"}`, false},
		{"negative limit", `{"maxTotalParts":-1}`, false},
		{"non-rejection status", `{"reject":{"989121111111":"DELIVERED"}}`, false},
		{"canceled is not a provider rejection", `{"reject":{"989121111111":"CANCELED"}}`, false},
		{"non-canonical reject key", `{"reject":{"09121111111":"REJECTED_BLACKLIST"}}`, false},
		// Account.Config is the stored core.yaml object, discriminator included.
		{"kind only", `{"kind":"fake"}`, true},
		{"kind with options", `{"kind":"fake","autoDeliver":true}`, true},
		{"other kind", `{"kind":"smpp"}`, false},
		{"kind not a string", `{"kind":true}`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := fake.ParseConfig(json.RawMessage(c.raw))
			if (err == nil) != c.ok {
				t.Fatalf("ParseConfig(%s) = %v, want ok=%v", c.raw, err, c.ok)
			}
		})
	}

	r := providers.NewRegistry()
	fake.Register(r)
	if _, err := r.Build(providers.Account{ID: "a", Kind: providers.KindFake, Config: json.RawMessage(`{"x":1}`)}, providers.FactoryDeps{}); err == nil {
		t.Fatal("invalid config must fail the build")
	}
	a, err := r.Build(providers.Account{ID: "b", Kind: providers.KindFake,
		Config: json.RawMessage(`{"kind":"fake","maxRecipientsPerCall":1,"reject":{"989120000000":"REJECTED_SENDER"}}`)}, providers.FactoryDeps{})
	if err != nil {
		t.Fatal(err)
	}
	p := a.(*fake.Provider)
	if got := p.Capabilities().MaxRecipientsPerCall; got != 1 {
		t.Fatalf("config limit = %d", got)
	}
	res, err := p.Submit(context.Background(), broadcast(recipients(1, "")))
	if err != nil || res.Results[0].Status != providers.StatusRejectedSender {
		t.Fatalf("config reject: %+v %v", res, err)
	}
}

func TestSubmitFuncAndContext(t *testing.T) {
	p := fake.New(nil)
	want := &providers.Error{Class: providers.ClassOutsideWindow, Code: "fake.12"}
	p.SetSubmitFunc(func(context.Context, providers.SubmitRequest) (providers.SubmitResult, error) {
		return providers.SubmitResult{}, want
	})
	if _, err := p.Submit(context.Background(), broadcast(recipients(1, ""))); providers.AsError(err) != want {
		t.Fatalf("SubmitFunc ignored: %v", err)
	}
	p.SetSubmitFunc(nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Submit(ctx, broadcast(recipients(1, ""))); providers.AsError(err).Class != providers.ClassTransient {
		t.Fatalf("canceled ctx before sending must be transient: %v", err)
	}
	if n := len(p.SubmittedRequests()); n != 2 {
		t.Fatalf("recorded %d requests, want 2", n)
	}
}

// TestConcurrentUse is meaningful under -race: workers submit and poll
// while a test scripts the fake.
func TestConcurrentUse(t *testing.T) {
	p := fake.New(nil)
	ctx := context.Background()
	var wg sync.WaitGroup
	for w := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 20 {
				rs := recipients(3, "")
				for j := range rs {
					rs[j].MessageID = fmt.Sprintf("w%d-%d-%d", w, i, j)
				}
				req := broadcast(rs)
				res, err := p.Submit(ctx, req)
				if err != nil {
					t.Error(err)
					return
				}
				if _, err := p.PullDLR(ctx, dlrQueries(res, req)); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	for i := range 20 {
		p.SetAutoDeliver(i%2 == 0, 0)
		p.Reject(fmt.Sprintf("98913%07d", i), providers.StatusRejectedBlacklist)
		_ = len(p.SubmittedRequests())
		p.SetCapabilities(p.Capabilities())
	}
	wg.Wait()
	if n := len(p.SubmittedRequests()); n != 80 {
		t.Fatalf("recorded %d requests, want 80", n)
	}
}
