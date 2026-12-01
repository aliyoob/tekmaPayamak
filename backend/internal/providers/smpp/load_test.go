package smpp

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/smsparts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/smpp/smscsim"
)

// countingSink tracks the latest status per message for large runs.
type countingSink struct {
	mu      sync.Mutex
	status  map[string]providers.Status
	updates int
}

func (s *countingSink) HandleStatus(_ context.Context, _ string, u providers.StatusUpdate) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status[u.MessageID] = u.Status
	s.updates++
	return nil
}

func (s *countingSink) HandleInbound(context.Context, providers.InboundMessage) error { return nil }

func (s *countingSink) delivered() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, st := range s.status {
		if st == providers.StatusDelivered {
			n++
		}
	}
	return n
}

// loadSeconds is the sustained phase of the load tests: SMPP_LOAD_SECONDS
// or def.
func loadSeconds(def int) time.Duration {
	if v, err := strconv.Atoi(os.Getenv("SMPP_LOAD_SECONDS")); err == nil && v > 0 {
		return time.Duration(v) * time.Second
	}
	return time.Duration(def) * time.Second
}

// TestLoadMemStore: ≥ 500 submit_sm/s sustained against the simulator, no
// receipt lost (in-memory store; the Postgres run is TestLoadPG).
func TestLoadMemStore(t *testing.T) {
	runLoad(t, NewMemStore(), loadSeconds(5))
}

// TestLoadPG is the same load with the Postgres store (integration).
func TestLoadPG(t *testing.T) {
	runLoad(t, NewPGStore(dbtest.New(t)), loadSeconds(10))
}

func runLoad(t *testing.T, store Store, dur time.Duration) {
	const (
		workers = 8   // concurrent Submit calls, like the submit queue's River workers
		batch   = 100 // recipients per Submit
		minTPS  = 500
	)
	targetTPS := 1000 // the account's configured tps (SMPP_LOAD_TPS overrides)
	if v, err := strconv.Atoi(os.Getenv("SMPP_LOAD_TPS")); err == nil && v > 0 {
		targetTPS = v
	}
	sim := startSim(t, smscsim.Config{
		SubmitLatency: 2 * time.Millisecond, SubmitJitter: 8 * time.Millisecond,
		DLRDelay: 100 * time.Millisecond, DLRJitter: 400 * time.Millisecond, // receipts out of order
		WindowSize: 200,
	})
	sim.RecordSubmits(false)
	sink := &countingSink{status: map[string]providers.Status{}}
	opts := fastOpts()
	opts.ResponseTimeout = 5 * time.Second
	a := newTestAdapter(t, sim, map[string]any{"binds": 2, "tps": targetTPS, "windowSize": 100}, store, sink, opts)
	waitBound(t, a)

	persian := string([]rune(persianLong)[:100]) // 2 UCS-2 parts
	if smsparts.Count(persian).Parts != 2 {
		t.Fatalf("persian body has %d parts", smsparts.Count(persian).Parts)
	}
	var (
		nextNum               atomic.Int64
		accepted, other, msgs atomic.Int64
		wg                    sync.WaitGroup
	)
	start := time.Now()
	deadline := start.Add(dur)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Now().Before(deadline) {
				req := providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: "98100020003000"}
				for i := range batch {
					n := nextNum.Add(1)
					body := "Your code is " + strconv.FormatInt(n%1000000, 10)
					if i%5 == 0 {
						body = persian
					}
					req.Recipients = append(req.Recipients, providers.Recipient{
						MessageID: ids.NewString(), MSISDN: fmt.Sprintf("98912%07d", n%10000000), Body: body,
					})
				}
				res, err := a.Submit(context.Background(), req)
				if err != nil {
					t.Errorf("submit: %v", err)
					return
				}
				if err := res.Validate(req); err != nil {
					t.Errorf("result: %v", err)
					return
				}
				for _, r := range res.Results {
					if r.Outcome == providers.OutcomeAccepted {
						accepted.Add(1)
					} else {
						other.Add(1)
					}
				}
				msgs.Add(int64(len(req.Recipients)))
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)
	submits := sim.Stats().Submits
	tps := float64(submits) / elapsed.Seconds()

	drainStart := time.Now()
	eventually(t, 60*time.Second, "every receipt reported", func() bool {
		return int64(sink.delivered()) == accepted.Load()
	})
	drain := time.Since(drainStart)
	st := sim.Stats()
	m := a.Metrics()
	t.Logf("load (%T): %d messages in %v, %d submit_sm = %.0f submit_sm/s (%.0f msg/s); accepted %d, other %d; "+
		"receipts queued %d acked %d redelivered %d; sink updates %d; nomatch %d; drain after load %v",
		store, msgs.Load(), elapsed.Round(time.Millisecond), submits, tps, float64(msgs.Load())/elapsed.Seconds(),
		accepted.Load(), other.Load(), st.ReceiptsQueued, st.ReceiptsAcked, st.Redeliveries, sink.updates,
		m["receipts_nomatch"], drain.Round(time.Millisecond))
	if other.Load() != 0 {
		t.Errorf("%d recipients not accepted", other.Load())
	}
	if tps < minTPS {
		t.Errorf("sustained %.0f submit_sm/s < %d", tps, minTPS)
	}
	if st.ReceiptsAcked != st.ReceiptsQueued || m["receipts_nomatch"] != 0 {
		t.Errorf("receipts lost: queued %d acked %d nomatch %d", st.ReceiptsQueued, st.ReceiptsAcked, m["receipts_nomatch"])
	}
}
