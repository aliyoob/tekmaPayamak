package smpp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/linxGnu/gosmpp/data"

	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/smsparts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/smpp/smscsim"
)

const persianLong = "سلام، این یک پیام آزمایشی طولانی است که باید به چند بخش تقسیم شود تا از محدودیت هفتاد نویسه عبور کند و در گوشی گیرنده دوباره سرهم شود."

func TestSubmitDeliversAndAggregatesReceipts(t *testing.T) {
	sim := startSim(t, smscsim.Config{DLRDelay: 20 * time.Millisecond, DLRJitter: 50 * time.Millisecond})
	sink := &testSink{}
	store := NewMemStore()
	a := newTestAdapter(t, sim, nil, store, sink, fastOpts())
	waitBound(t, a)

	if n := smsparts.Count(persianLong).Parts; n < 2 {
		t.Fatalf("test body must be multipart, got %d", n)
	}
	req := providers.SubmitRequest{
		Kind: providers.SubmitP2P, Sender: "98100020003000",
		Recipients: []providers.Recipient{
			{MessageID: ids.NewString(), MSISDN: "989121234567", Body: "Hello GSM {ok}"},
			{MessageID: ids.NewString(), MSISDN: "989351234567", Body: persianLong},
		},
	}
	res, err := a.Submit(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	checkResult(t, req, res)
	for i, r := range res.Results {
		if r.Outcome != providers.OutcomeAccepted || r.ProviderRef == "" {
			t.Fatalf("recipient %d: %+v", i, r)
		}
	}
	// ProviderRef is the first segment's SMSC id.
	segs := store.Segments(a.accountID, req.Recipients[1].MessageID)
	if len(segs) != smsparts.Count(persianLong).Parts || segs[0].SMSCID != res.Results[1].ProviderRef {
		t.Fatalf("segments %+v, ref %s", segs, res.Results[1].ProviderRef)
	}
	eventually(t, 5*time.Second, "both DELIVERED", func() bool {
		f := sink.final()
		return f[req.Recipients[0].MessageID] == providers.StatusDelivered && f[req.Recipients[1].MessageID] == providers.StatusDelivered
	})
	// One update per recipient: segment receipts are aggregated.
	time.Sleep(200 * time.Millisecond)
	if got := len(sink.Statuses()); got != 2 {
		t.Fatalf("sink got %d updates, want 2: %+v", got, sink.Statuses())
	}
	for _, u := range sink.Statuses() {
		if u.ProviderRef == "" || u.MSISDN == "" || u.RawCode == "" {
			t.Fatalf("incomplete update %+v", u)
		}
	}
	subs := sim.Submits()
	if len(subs) != 1+smsparts.Count(persianLong).Parts {
		t.Fatalf("sim saw %d submit_sm", len(subs))
	}
	var gsm smscsim.Submit
	var ucs []smscsim.Submit
	for _, s := range subs {
		if s.Dest == "989121234567" {
			gsm = s
		} else {
			ucs = append(ucs, s)
		}
	}
	if gsm.DataCoding != 0 || gsm.Text() != "Hello GSM {ok}" || gsm.DestTON != 1 || gsm.EsmClass != 0 || gsm.RegDelivery != 1 {
		t.Fatalf("gsm submit: %+v %q", gsm, gsm.Text())
	}
	var joined strings.Builder
	for _, s := range ucs {
		if s.DataCoding != 8 || s.EsmClass&0x40 == 0 || len(s.UDH) != 6 {
			t.Fatalf("ucs2 part: %+v", s)
		}
		joined.WriteString(s.Text())
	}
	if joined.String() != persianLong {
		t.Fatalf("parts do not reassemble: %q", joined.String())
	}
}

func TestSubmitRejectedDestination(t *testing.T) {
	sim := startSim(t, smscsim.Config{SubmitStatus: map[string]data.CommandStatusType{"989120000000": data.ESME_RINVDSTADR}})
	a := newTestAdapter(t, sim, nil, nil, &testSink{}, fastOpts())
	waitBound(t, a)
	req := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "3000", Body: "hi",
		Recipients: []providers.Recipient{
			{MessageID: ids.NewString(), MSISDN: "989120000000"},
			{MessageID: ids.NewString(), MSISDN: "989121111111"},
		}}
	res, err := a.Submit(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	checkResult(t, req, res)
	r := res.Results[0]
	if r.Outcome != providers.OutcomeRejected || r.Status != providers.StatusRejectedInvalid || r.Err.Scope != providers.ScopeRecipient {
		t.Fatalf("rejected: %+v %+v", r, r.Err)
	}
	if res.Results[1].Outcome != providers.OutcomeAccepted {
		t.Fatalf("second: %+v", res.Results[1])
	}
}

func TestSubmitWithoutBindAndBadCredentials(t *testing.T) {
	sim := startSim(t, smscsim.Config{Credentials: map[string]string{"tekma": "right"}})
	opts := fastOpts()
	opts.BindWait = 300 * time.Millisecond
	a := newTestAdapter(t, sim, nil, nil, &testSink{}, opts) // secret "secret" is wrong
	eventually(t, 3*time.Second, "bind refused", func() bool { return sim.Stats().BindRefused > 0 })
	req := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "3000", Body: "hi",
		Recipients: []providers.Recipient{{MessageID: ids.NewString(), MSISDN: "989121111111"}}}
	_, err := a.Submit(context.Background(), req)
	var pe *providers.Error
	if !errors.As(err, &pe) || pe.Class != providers.ClassAccountBlocked || pe.Code != CodeBindFailed {
		t.Fatalf("want account_blocked bind failure, got %v", err)
	}
	if err := a.Health(context.Background()); err == nil {
		t.Fatal("Health must fail without a bind")
	}
	if sim.Stats().Submits != 0 {
		t.Fatal("nothing must be sent")
	}
}

func TestThrottlingBacksOffAndRetries(t *testing.T) {
	sim := startSim(t, smscsim.Config{MaxTPS: 20})
	a := newTestAdapter(t, sim, map[string]any{"tps": 500, "windowSize": 50}, nil, &testSink{}, fastOpts())
	waitBound(t, a)
	req := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "3000", Body: "load", Recipients: recipients(200, "")}
	res, err := a.Submit(context.Background(), req)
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
			if r.Err.Class != providers.ClassRateLimited || r.Err.RetryAfter <= 0 {
				t.Fatalf("retry must be rate_limited with RetryAfter: %+v", r.Err)
			}
		default:
			t.Fatalf("unexpected %+v", r)
		}
	}
	if ok == 0 || retry == 0 {
		t.Fatalf("ok=%d retry=%d", ok, retry)
	}
	if a.rate.current() >= 500 {
		t.Fatalf("rate not reduced: %v", a.rate.current())
	}
	// During the pause a new call is handed back whole, nothing sent.
	before := sim.Stats().Submits
	_, err = a.Submit(context.Background(), providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "3000", Body: "x",
		Recipients: []providers.Recipient{{MessageID: ids.NewString(), MSISDN: "989121111111"}}})
	var pe *providers.Error
	if !errors.As(err, &pe) || pe.Class != providers.ClassRateLimited || pe.RetryAfter <= 0 {
		t.Fatalf("want whole-call rate_limited during the pause, got %v", err)
	}
	if sim.Stats().Submits != before {
		t.Fatal("sent during the pause")
	}
}

func TestReconnectAfterDrop(t *testing.T) {
	sim := startSim(t, smscsim.Config{})
	a := newTestAdapter(t, sim, map[string]any{"binds": 2}, nil, &testSink{}, fastOpts())
	eventually(t, 3*time.Second, "two binds", func() bool { return sim.Binds("tekma")["trx"] == 2 })
	sim.DropConnections()
	eventually(t, 3*time.Second, "rebound", func() bool { return sim.Binds("tekma")["trx"] == 2 && a.pick() != nil })
	req := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "3000", Body: "after drop", Recipients: recipients(5, "")}
	res, err := a.Submit(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	checkResult(t, req, res)
	for _, r := range res.Results {
		if r.Outcome != providers.OutcomeAccepted {
			t.Fatalf("%+v", r)
		}
	}
	st := a.Statuses("test", time.Now())
	if st[0].Binds < 2 || st[0].BindErrors < 1 {
		t.Fatalf("bind counters: %+v", st[0])
	}
}

func TestOutOfOrderAndIntermediateReceipts(t *testing.T) {
	sim := startSim(t, smscsim.Config{DLRIntermediate: true, DLROutOfOrder: true, DLRDelay: 40 * time.Millisecond, DLRJitter: 60 * time.Millisecond})
	sink := &testSink{}
	a := newTestAdapter(t, sim, nil, nil, sink, fastOpts())
	waitBound(t, a)
	req := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "3000", Body: persianLong, Recipients: recipients(10, "")}
	res, err := a.Submit(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	checkResult(t, req, res)
	eventually(t, 5*time.Second, "all receipts acknowledged", func() bool {
		st := sim.Stats()
		return st.ReceiptsAcked == st.ReceiptsQueued && st.ReceiptsQueued > 0
	})
	final := sink.final()
	for _, rc := range req.Recipients {
		if final[rc.MessageID] != providers.StatusDelivered {
			t.Fatalf("%s: %s (updates %+v)", rc.MessageID, final[rc.MessageID], sink.Statuses())
		}
	}
	// Never moved backwards, and one update per aggregate change.
	last := map[string]providers.Status{}
	for _, u := range sink.Statuses() {
		if prev, ok := last[u.MessageID]; ok && !prev.Supersedes(u.Status) {
			t.Fatalf("update %s after %s for %s", u.Status, prev, u.MessageID)
		}
		last[u.MessageID] = u.Status
	}
}

func TestSinkFailureIsNotAcknowledged(t *testing.T) {
	sim := startSim(t, smscsim.Config{RedeliverAfter: 50 * time.Millisecond})
	sink := &testSink{}
	sink.setFailing(errors.New("messaging down"))
	a := newTestAdapter(t, sim, nil, nil, sink, fastOpts())
	waitBound(t, a)
	req := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "3000", Body: "dlr", Recipients: recipients(3, "")}
	if _, err := a.Submit(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	eventually(t, 3*time.Second, "redeliveries", func() bool { return sim.Stats().Redeliveries >= 3 })
	if sim.Stats().ReceiptsAcked != 0 {
		t.Fatal("receipt acknowledged although the sink failed")
	}
	sink.setFailing(nil)
	eventually(t, 5*time.Second, "delivered after recovery", func() bool {
		f := sink.final()
		for _, rc := range req.Recipients {
			if f[rc.MessageID] != providers.StatusDelivered {
				return false
			}
		}
		return sim.Stats().ReceiptsAcked == 3
	})
}

func TestReceiptTextDecimalID(t *testing.T) {
	sim := startSim(t, smscsim.Config{DLRFormat: smscsim.DLRText, DLRTextDecimalID: true, FinalStat: map[string]string{"989121111111": "UNDELIV"}})
	sink := &testSink{}
	a := newTestAdapter(t, sim, nil, nil, sink, fastOpts())
	waitBound(t, a)
	req := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "3000", Body: "x",
		Recipients: []providers.Recipient{{MessageID: ids.NewString(), MSISDN: "989121111111"}}}
	if _, err := a.Submit(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	eventually(t, 3*time.Second, "undelivered", func() bool {
		return sink.final()[req.Recipients[0].MessageID] == providers.StatusUndelivered
	})
	if u := sink.Statuses()[0]; !strings.HasPrefix(u.RawCode, "UNDELIV") {
		t.Fatalf("raw code %q", u.RawCode)
	}
}

func TestMOSingleAndConcatenated(t *testing.T) {
	sim := startSim(t, smscsim.Config{})
	sink := &testSink{}
	a := newTestAdapter(t, sim, nil, nil, sink, fastOpts())
	waitBound(t, a)
	sim.InjectMO("tekma", "989121234567", "3000", "STOP")
	sim.InjectMO("tekma", "09351234567", "3000", persianLong)
	eventually(t, 3*time.Second, "two MO", func() bool { return len(sink.Inbound()) == 2 })
	got := map[string]providers.InboundMessage{}
	for _, m := range sink.Inbound() {
		got[m.Text] = m
	}
	stop, ok := got["STOP"]
	if !ok || stop.From != "989121234567" || stop.Line != "3000" || stop.AccountID != a.accountID || stop.ProviderRef == "" {
		t.Fatalf("single MO: %+v", sink.Inbound())
	}
	long, ok := got[persianLong]
	if !ok || long.From != "989351234567" {
		t.Fatalf("concatenated MO: %+v", sink.Inbound())
	}
	if sim.Stats().MOAcked != int64(1+smsparts.Count(persianLong).Parts) {
		t.Fatalf("mo acked %d", sim.Stats().MOAcked)
	}
}

func TestNoResponseIsAmbiguous(t *testing.T) {
	sim := startSim(t, smscsim.Config{NoResponseProb: 1})
	opts := fastOpts()
	opts.ResponseTimeout = 200 * time.Millisecond
	a := newTestAdapter(t, sim, nil, nil, &testSink{}, opts)
	waitBound(t, a)
	req := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "3000", Body: "lost", Recipients: recipients(2, "")}
	res, err := a.Submit(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	checkResult(t, req, res)
	for _, r := range res.Results {
		if r.Outcome != providers.OutcomeAmbiguous || r.Err.Code != CodeNoResponse {
			t.Fatalf("%+v", r)
		}
	}
}

func TestTxRxBindsAndClose(t *testing.T) {
	sim := startSim(t, smscsim.Config{})
	sink := &testSink{}
	a := newTestAdapter(t, sim, map[string]any{"bindType": "tx_rx", "binds": 2}, nil, sink, fastOpts())
	eventually(t, 3*time.Second, "tx and rx binds", func() bool {
		b := sim.Binds("tekma")
		return b["tx"] == 2 && b["rx"] == 2
	})
	req := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "3000", Body: "trx", Recipients: recipients(4, "")}
	if _, err := a.Submit(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	eventually(t, 3*time.Second, "receipts over rx", func() bool { return len(sink.Statuses()) == 4 })

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := a.Close(ctx); err != nil {
		t.Fatal(err)
	}
	eventually(t, 2*time.Second, "unbound", func() bool { return len(sim.Binds("tekma")) == 0 })
	_, err := a.Submit(context.Background(), req)
	var pe *providers.Error
	if !errors.As(err, &pe) || pe.Code != CodeClosed || pe.Class != providers.ClassTransient {
		t.Fatalf("submit after close: %v", err)
	}
	if err := a.Close(ctx); err != nil {
		t.Fatalf("second close: %v", err)
	}
	for _, st := range a.Statuses("x", time.Now()) {
		if st.State != StateClosed {
			t.Fatalf("bind state %s", st.State)
		}
	}
}
