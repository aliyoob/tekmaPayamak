package smpp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/smpp/smscsim"
)

// testSink records what the adapter hands to the messaging core.
type testSink struct {
	mu       sync.Mutex
	statuses []providers.StatusUpdate
	inbound  []providers.InboundMessage
	failNext int   // fail this many calls
	failErr  error // when set, every call fails
}

func (s *testSink) HandleStatus(_ context.Context, accountID string, u providers.StatusUpdate) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.fail(); err != nil {
		return err
	}
	s.statuses = append(s.statuses, u)
	return nil
}

func (s *testSink) HandleInbound(_ context.Context, m providers.InboundMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.fail(); err != nil {
		return err
	}
	s.inbound = append(s.inbound, m)
	return nil
}

func (s *testSink) fail() error {
	if s.failErr != nil {
		return s.failErr
	}
	if s.failNext > 0 {
		s.failNext--
		return errors.New("sink down")
	}
	return nil
}

func (s *testSink) setFailing(err error) {
	s.mu.Lock()
	s.failErr = err
	s.mu.Unlock()
}

func (s *testSink) Statuses() []providers.StatusUpdate {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]providers.StatusUpdate(nil), s.statuses...)
}

func (s *testSink) Inbound() []providers.InboundMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]providers.InboundMessage(nil), s.inbound...)
}

// final returns, per message id, the last status the sink accepted.
func (s *testSink) final() map[string]providers.Status {
	out := map[string]providers.Status{}
	for _, u := range s.Statuses() {
		out[u.MessageID] = u.Status
	}
	return out
}

func testLog(t testing.TB) *slog.Logger {
	if os.Getenv("SMPP_TEST_LOG") != "" {
		return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	return slog.New(slog.DiscardHandler)
}

// startSim starts an in-process SMSC simulator on a random port.
func startSim(t testing.TB, cfg smscsim.Config) *smscsim.Server {
	t.Helper()
	sim := smscsim.New(cfg, testLog(t))
	if err := sim.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sim.Close() })
	return sim
}

// simConfig returns an SMPP account config pointing at sim.
func simConfig(sim *smscsim.Server, extra map[string]any) json.RawMessage {
	host, port := splitAddr(sim.Addr())
	m := map[string]any{"kind": "smpp", "host": host, "port": port, "systemId": "tekma"}
	for k, v := range extra {
		m[k] = v
	}
	b, _ := json.Marshal(m)
	return b
}

func splitAddr(addr string) (string, int) {
	var host string
	var port int
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == ':' {
			host = addr[:i]
			fmt.Sscanf(addr[i+1:], "%d", &port)
			break
		}
	}
	return host, port
}

// fastOpts are adapter options for tests: short timeouts and backoffs.
func fastOpts() Options {
	return Options{
		ResponseTimeout: 2 * time.Second,
		ConnectTimeout:  2 * time.Second,
		BindWait:        3 * time.Second,
		RebindMin:       20 * time.Millisecond,
		RebindMax:       200 * time.Millisecond,
		UnbindTimeout:   500 * time.Millisecond,
		ReceiptWait:     5 * time.Second,
		UnmatchedGrace:  100 * time.Millisecond,
	}
}

// newTestAdapter builds an adapter for sim with store (MemStore if nil).
func newTestAdapter(t testing.TB, sim *smscsim.Server, extra map[string]any, store Store, sink providers.EventSink, opts Options) *Adapter {
	t.Helper()
	if store == nil {
		store = NewMemStore()
	}
	acc := providers.Account{ID: ids.NewString(), Kind: providers.KindSMPP, Name: "test", Config: simConfig(sim, extra), Secret: "secret", Version: "1"}
	rt := NewRuntime(store, testLog(t), nil, opts)
	ad, err := rt.Factory(acc, providers.FactoryDeps{Log: testLog(t), Sink: sink})
	if err != nil {
		t.Fatal(err)
	}
	a := ad.(*Adapter)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = a.Close(ctx)
	})
	return a
}

// waitBound waits until the adapter has a usable transmit bind.
func waitBound(t testing.TB, a *Adapter) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := a.waitSession(ctx); err != nil {
		t.Fatalf("no bind: %v", err)
	}
}

func eventually(t testing.TB, d time.Duration, what string, cond func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	if !smscsim.WaitFor(ctx, cond) {
		t.Fatalf("timed out waiting for %s", what)
	}
}

func recipients(n int, prefix string) []providers.Recipient {
	out := make([]providers.Recipient, n)
	for i := range out {
		out[i] = providers.Recipient{MessageID: ids.NewString(), MSISDN: fmt.Sprintf("98912%07d", i)}
		_ = prefix
	}
	return out
}

func checkResult(t testing.TB, req providers.SubmitRequest, res providers.SubmitResult) {
	t.Helper()
	if err := res.Validate(req); err != nil {
		t.Fatalf("invalid SubmitResult: %v", err)
	}
}
