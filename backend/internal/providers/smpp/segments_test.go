package smpp

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/linxGnu/gosmpp/data"

	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/smsparts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/smpp/smscsim"
)

func TestPartiallyAcceptedMessageIsAmbiguousThenResolved(t *testing.T) {
	sim := startSim(t, smscsim.Config{DLRDelay: 300 * time.Millisecond, SubmitFunc: func(s smscsim.Submit) data.CommandStatusType {
		if seq, _ := s.Segment(); seq == 2 {
			return data.ESME_RSYSERR
		}
		return data.ESME_ROK
	}})
	sink := &testSink{}
	store := NewMemStore()
	a := newTestAdapter(t, sim, nil, store, sink, fastOpts())
	waitBound(t, a)
	n := smsparts.Count(persianLong).Parts
	req := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "3000", Body: persianLong,
		Recipients: []providers.Recipient{{MessageID: ids.NewString(), MSISDN: "989121234567"}}}
	res, err := a.Submit(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	checkResult(t, req, res)
	r := res.Results[0]
	if r.Outcome != providers.OutcomeAmbiguous || r.Err.Code != CodePartial || r.ProviderRef == "" {
		t.Fatalf("%+v %+v", r, r.Err)
	}
	segs := store.Segments(a.accountID, req.Recipients[0].MessageID)
	if len(segs) != n || segs[0].Status != providers.StatusSubmitted || segs[1].Status != providers.StatusUndelivered {
		t.Fatalf("segments %+v", segs)
	}
	if got := len(sim.Submits()); got != 1 {
		t.Fatalf("segments after the refused one must not be sent: %d accepted", got)
	}
	// The accepted segment's receipt settles the AMBIGUOUS message: it can
	// never arrive whole.
	eventually(t, 3*time.Second, "settled", func() bool {
		return sink.final()[req.Recipients[0].MessageID] == providers.StatusUndelivered
	})
}

func TestThrottledLaterSegmentIsResent(t *testing.T) {
	var throttledOnce atomic.Bool
	sim := startSim(t, smscsim.Config{SubmitFunc: func(s smscsim.Submit) data.CommandStatusType {
		if seq, _ := s.Segment(); seq == 2 && throttledOnce.CompareAndSwap(false, true) {
			return data.ESME_RTHROTTLED
		}
		return data.ESME_ROK
	}})
	sink := &testSink{}
	a := newTestAdapter(t, sim, nil, nil, sink, fastOpts())
	waitBound(t, a)
	req := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "3000", Body: persianLong,
		Recipients: []providers.Recipient{{MessageID: ids.NewString(), MSISDN: "989121234567"}}}
	res, err := a.Submit(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if r := res.Results[0]; r.Outcome != providers.OutcomeAccepted {
		t.Fatalf("%+v %+v", r, r.Err)
	}
	if got, want := len(sim.Submits()), smsparts.Count(persianLong).Parts; got != want {
		t.Fatalf("%d accepted segments, want %d", got, want)
	}
	eventually(t, 3*time.Second, "delivered", func() bool {
		return sink.final()[req.Recipients[0].MessageID] == providers.StatusDelivered
	})
}

// TestConcurrentCallsNeverSplitMessages: several Submit calls share the
// account's rate; later segments must not starve behind other calls'
// first segments (they would end half-sent, AMBIGUOUS).
func TestConcurrentCallsNeverSplitMessages(t *testing.T) {
	sim := startSim(t, smscsim.Config{})
	opts := fastOpts()
	opts.ContinuationBudget = time.Second
	a := newTestAdapter(t, sim, map[string]any{"tps": 200, "windowSize": 50}, nil, &testSink{}, opts)
	waitBound(t, a)
	body := string([]rune(persianLong)[:100]) // 2 parts
	var wg sync.WaitGroup
	results := make([]providers.SubmitResult, 4)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "3000", Body: body, Recipients: recipients(100, "")}
			res, err := a.Submit(context.Background(), req) // 800 parts at 200/s ≈ 4s, budget 1s
			if err != nil {
				t.Error(err)
				return
			}
			results[i] = res
		}()
	}
	wg.Wait()
	for _, res := range results {
		for _, r := range res.Results {
			if r.Outcome != providers.OutcomeAccepted {
				t.Fatalf("%+v %+v", r, r.Err)
			}
		}
	}
}

func TestCancelStopsNewRecipientsOnly(t *testing.T) {
	sim := startSim(t, smscsim.Config{SubmitLatency: 100 * time.Millisecond})
	a := newTestAdapter(t, sim, map[string]any{"tps": 10}, nil, &testSink{}, fastOpts())
	waitBound(t, a)
	req := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "3000", Body: "x", Recipients: recipients(30, "")}
	ctx, cancel := context.WithTimeout(context.Background(), 350*time.Millisecond)
	defer cancel()
	res, err := a.Submit(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	checkResult(t, req, res)
	var ok, retry int
	for _, r := range res.Results {
		switch r.Outcome {
		case providers.OutcomeAccepted:
			ok++
		case providers.OutcomeRetry:
			retry++
			if r.Err.Class != providers.ClassTransient || r.Err.Code != CodeCancelled {
				t.Fatalf("%+v", r.Err)
			}
		default:
			t.Fatalf("in-flight PDUs must finish, got %+v", r)
		}
	}
	if ok == 0 || retry == 0 || int64(ok) != sim.Stats().Accepted {
		t.Fatalf("ok=%d retry=%d sim accepted=%d", ok, retry, sim.Stats().Accepted)
	}
}

func TestValidateBeforeSending(t *testing.T) {
	sim := startSim(t, smscsim.Config{})
	a := newTestAdapter(t, sim, map[string]any{"tps": 1}, nil, &testSink{}, fastOpts())
	caps := a.Capabilities()
	if !caps.Broadcast || !caps.P2P || caps.Template || !caps.PushDLR || !caps.Inbound || caps.MaxTotalParts < smsparts.MaxParts {
		t.Fatalf("caps %+v", caps)
	}
	for name, req := range map[string]providers.SubmitRequest{
		"template": {Kind: providers.SubmitTemplate, Sender: "3000", TemplateRef: "1", Recipients: recipients(1, "")},
		"dup":      {Kind: providers.SubmitBroadcast, Sender: "3000", Body: "x", Recipients: append(recipients(1, ""), recipients(1, "")...)},
		"parts":    {Kind: providers.SubmitBroadcast, Sender: "3000", Body: strings.Repeat("س", 700), Recipients: recipients(2, "")},
	} {
		_, err := a.Submit(context.Background(), req)
		pe := providers.AsError(err)
		if pe == nil || pe.Class != providers.ClassPermanent {
			t.Errorf("%s: %v", name, err)
		}
	}
	if pe := providers.AsError(func() error {
		_, err := a.Submit(context.Background(), providers.SubmitRequest{Kind: providers.SubmitTemplate, Sender: "3", TemplateRef: "t", Recipients: recipients(1, "")})
		return err
	}()); pe.Scope != providers.ScopeCapability {
		t.Fatalf("template must be a capability error (fail over), got %+v", pe)
	}
	if sim.Stats().Submits != 0 {
		t.Fatal("invalid requests reached the SMSC")
	}
}

func TestStatusHandlerAndRebind(t *testing.T) {
	sim := startSim(t, smscsim.Config{})
	store := NewMemStore()
	rt := NewRuntime(store, testLog(t), nil, fastOpts())
	acc := providers.Account{ID: ids.NewString(), Kind: providers.KindSMPP, Config: simConfig(sim, nil), Secret: "s", Version: "1"}
	ad, err := rt.Factory(acc, providers.FactoryDeps{Sink: &testSink{}})
	if err != nil {
		t.Fatal(err)
	}
	a := ad.(*Adapter)
	defer a.Close(context.Background())
	waitBound(t, a)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = rt.RunStatusWriter(ctx) }()
	go func() { _ = rt.RunRebindPoller(ctx) }()
	eventually(t, 3*time.Second, "status persisted", func() bool {
		rows, _ := store.ListBindStatus(context.Background(), acc.ID)
		return len(rows) == 1 && rows[0].State == StateBound && rows[0].Instance == rt.Instance()
	})

	before := sim.Stats().Binds
	if err := store.RequestRebind(context.Background(), RebindRequest{AccountID: acc.ID, RequestedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "rebound", func() bool { return sim.Stats().Binds > before && a.pick() != nil })
	eventually(t, 3*time.Second, "request done", func() bool {
		p, _ := store.PendingRebinds(context.Background())
		return len(p) == 0
	})

	srv := httptest.NewServer(rt.Handler())
	defer srv.Close()
	for path, want := range map[string]string{"/healthz": "ok", "/status": `"state":"bound"`, "/metrics": `smpp_bind_state{account="` + acc.ID} {
		resp, err := srv.Client().Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if !strings.Contains(string(b), want) {
			t.Fatalf("%s: %s", path, b)
		}
	}

	// Close persists the final state and forgets the adapter.
	if err := a.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, _ := store.ListBindStatus(context.Background(), acc.ID)
	if len(rows) != 1 || rows[0].State != StateClosed || len(rt.Adapters()) != 0 {
		t.Fatalf("after close: %+v, live %d", rows, len(rt.Adapters()))
	}
}

func TestRateControl(t *testing.T) {
	r := newRateControl(100)
	defer r.close()
	now := time.Now()
	if r.paused(now) != 0 {
		t.Fatal("paused at start")
	}
	if d := r.throttled(now); d != throttleMinBackoff || r.current() != 50 {
		t.Fatalf("first throttle: %v rate %v", d, r.current())
	}
	r.throttled(now.Add(100 * time.Millisecond)) // during the pause: same backoff
	if r.current() != 25 || r.paused(now.Add(500*time.Millisecond)) == 0 {
		t.Fatalf("rate %v", r.current())
	}
	after := now.Add(2 * time.Second)
	if d := r.throttled(after); d != 2*throttleMinBackoff {
		t.Fatalf("backoff must double after the pause ended: %v", d)
	}
	for i := range 40 {
		r.accepted(after.Add(time.Duration(3+i) * time.Second))
	}
	if r.current() != 100 {
		t.Fatalf("rate must recover to the configured TPS: %v", r.current())
	}
	for range 20 {
		r.throttled(after)
	}
	if r.current() != 1 {
		t.Fatalf("rate floor: %v", r.current())
	}
	if d := r.throttled(after.Add(time.Hour)); d > throttleMaxBackoff {
		t.Fatalf("backoff cap: %v", d)
	}
}

func TestBinderReconciles(t *testing.T) {
	rt := NewRuntime(NewMemStore(), testLog(t), nil, Options{})
	type call struct{ op, id string }
	calls := make(chan call, 100)
	active := []BinderAccount{
		{Account: providers.Account{ID: "a1", Kind: providers.KindSMPP}},
		{Account: providers.Account{ID: "a2", Kind: providers.KindSMPP}, Workers: 7},
		{Account: providers.Account{ID: "f1", Kind: providers.KindFake}},
	}
	var round atomic.Int32
	workers := map[string]int{}
	host := BinderHost{
		Accounts: func(context.Context) ([]BinderAccount, error) {
			if round.Add(1) > 1 {
				return active[1:2], nil // a1 disabled
			}
			return active, nil
		},
		Get:        func(acc providers.Account) (providers.Adapter, error) { calls <- call{"get", acc.ID}; return nil, nil },
		Invalidate: func(id string) { calls <- call{"invalidate", id} },
		EnsureQueue: func(_ context.Context, name string, n int) error {
			workers[name] = n
			calls <- call{"ensure", name}
			return nil
		},
		RemoveQueue: func(_ context.Context, name string) error { calls <- call{"remove", name}; return nil },
		Interval:    20 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = rt.RunBinder(ctx, host); close(done) }()
	want := []call{{"get", "a1"}, {"ensure", "submit_a1"}, {"get", "a2"}, {"ensure", "submit_a2"},
		{"get", "a2"}, {"ensure", "submit_a2"}, {"invalidate", "a1"}, {"remove", "submit_a1"}}
	for i, w := range want {
		select {
		case got := <-calls:
			if got != w {
				t.Fatalf("call %d: %+v want %+v", i, got, w)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("missing call %d %+v", i, w)
		}
	}
	cancel()
	<-done
	if workers["submit_a1"] != DefaultSubmitWorkers || workers["submit_a2"] != 7 {
		t.Fatalf("workers %+v", workers)
	}

	// Without core's store the binder idles instead of failing.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel2()
	err := rt.RunBinder(ctx2, BinderHost{Accounts: func(context.Context) ([]BinderAccount, error) { return nil, ErrNoAccountSource }, Interval: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
}
