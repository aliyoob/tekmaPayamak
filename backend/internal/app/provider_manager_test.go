package app

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"sync"
	"testing"

	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/providers"
)

const (
	testKindAny     providers.Kind = "test_any"
	testKindGateway providers.Kind = "test_gateway"
)

// closingAdapter records Close calls and runs an optional hook inside Close.
type closingAdapter struct {
	kind providers.Kind

	mu      sync.Mutex
	closed  int
	onClose func(ctx context.Context) error
}

func (c *closingAdapter) Kind() providers.Kind { return c.kind }

func (c *closingAdapter) Close(ctx context.Context) error {
	c.mu.Lock()
	c.closed++
	hook := c.onClose
	c.mu.Unlock()
	if hook != nil {
		return hook(ctx)
	}
	return nil
}

func (c *closingAdapter) closeCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// registerTestKinds registers one kind per placement; built adapters are
// collected per account ID.
func registerTestKinds(reg *providers.Registry) map[string]*closingAdapter {
	built := map[string]*closingAdapter{}
	var mu sync.Mutex
	factory := func(acc providers.Account, _ providers.FactoryDeps) (providers.Adapter, error) {
		ad := &closingAdapter{kind: acc.Kind}
		mu.Lock()
		built[acc.ID] = ad
		mu.Unlock()
		return ad, nil
	}
	reg.Register(testKindAny, providers.PlacementAnyProcess, factory)
	reg.Register(testKindGateway, providers.PlacementGateway, factory)
	return built
}

func TestProviderManagerPlacementByProcess(t *testing.T) {
	tests := []struct {
		proc      Process
		kind      providers.Kind
		wrongProc bool
	}{
		{ProcessAPI, testKindAny, false},
		{ProcessAPI, testKindGateway, true},
		{ProcessWorker, testKindAny, false},
		{ProcessWorker, testKindGateway, true},
		{ProcessSMPPGateway, testKindAny, false},
		{ProcessSMPPGateway, testKindGateway, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.proc)+"/"+string(tt.kind), func(t *testing.T) {
			a := testApp(tt.proc)
			if a.ProviderManager == nil {
				t.Fatal("newApp must build ProviderManager")
			}
			registerTestKinds(a.Providers)
			ad, err := a.ProviderManager.Get(providers.Account{ID: "acc", Kind: tt.kind, Version: "v1"})
			if tt.wrongProc {
				if !errors.Is(err, providers.ErrWrongProcess) {
					t.Fatalf("Get = (%v, %v), want ErrWrongProcess", ad, err)
				}
				return
			}
			if err != nil || ad == nil || ad.Kind() != tt.kind {
				t.Fatalf("Get = (%v, %v), want a %s adapter", ad, err, tt.kind)
			}
		})
	}
}

func TestProviderManagerUsesAppDeps(t *testing.T) {
	ctx := context.Background()
	a := testApp(ProcessSMPPGateway)
	var got providers.FactoryDeps
	a.Providers.Register(testKindGateway, providers.PlacementGateway, func(acc providers.Account, d providers.FactoryDeps) (providers.Adapter, error) {
		got = d
		return &closingAdapter{kind: acc.Kind}, nil
	})
	if _, err := a.ProviderManager.Get(providers.Account{ID: "acc", Kind: testKindGateway}); err != nil {
		t.Fatal(err)
	}
	if got.Log != a.Log || got.HTTPClient != a.HTTPClient || got.Clock != a.Clock || got.Sink == nil {
		t.Fatalf("factory deps = %+v, want the App's Log, Clock, HTTPClient and a sink", got)
	}
	// The sink is the forwarding proxy: not wired until published.
	if err := got.Sink.HandleStatus(ctx, "acc", providers.StatusUpdate{}); !errors.Is(err, ErrEventSinkNotWired) {
		t.Fatalf("HandleStatus before publish = %v, want ErrEventSinkNotWired", err)
	}
	real := &recordingSink{}
	a.EventSink = real
	if err := a.publishEventSink(); err != nil {
		t.Fatal(err)
	}
	if err := got.Sink.HandleStatus(ctx, "acc", providers.StatusUpdate{}); err != nil {
		t.Fatalf("HandleStatus after publish = %v", err)
	}
	if len(real.statuses) != 1 {
		t.Fatalf("forwarded statuses = %v, want 1", real.statuses)
	}
}

func TestCloseProviders(t *testing.T) {
	a := testApp(ProcessSMPPGateway)
	built := registerTestKinds(a.Providers)
	for _, acc := range []providers.Account{
		{ID: "a1", Kind: testKindAny},
		{ID: "a2", Kind: testKindGateway},
	} {
		if _, err := a.ProviderManager.Get(acc); err != nil {
			t.Fatal(err)
		}
	}
	a.closeProviders()
	for id, ad := range built {
		if n := ad.closeCount(); n != 1 {
			t.Errorf("adapter %s closed %d times, want 1", id, n)
		}
	}
	if _, err := a.ProviderManager.Get(providers.Account{ID: "a1", Kind: testKindAny}); !errors.Is(err, providers.ErrManagerClosed) {
		t.Fatalf("Get after close = %v, want ErrManagerClosed", err)
	}
}

// TestNewClosesProvidersBeforePool checks the shutdown order New sets up:
// an adapter's Close may still use the database (e.g. the SMPP gateway
// persisting its final bind state).
func TestNewClosesProvidersBeforePool(t *testing.T) {
	pool := dbtest.New(t) // skips without TEST_DATABASE_URL
	u, err := url.Parse(os.Getenv(dbtest.EnvVar))
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + pool.Config().ConnConfig.Database
	key, err := secretbox.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Env:                config.EnvTest,
		DatabaseURL:        u.String(),
		SecretboxKeys:      "k1:" + key,
		SecretboxActiveKey: "k1",
	}
	ctx := context.Background()
	a, err := New(ctx, ProcessSMPPGateway, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if a.FakeProviders == nil {
		t.Fatal("FakeProviders must be set in EnvTest")
	}

	var closeErr error
	ad := &closingAdapter{kind: testKindGateway, onClose: func(ctx context.Context) error {
		_, closeErr = a.DB.Exec(ctx, "SELECT 1")
		return closeErr
	}}
	a.Providers.Register(testKindGateway, providers.PlacementGateway, func(providers.Account, providers.FactoryDeps) (providers.Adapter, error) {
		return ad, nil
	})
	if _, err := a.ProviderManager.Get(providers.Account{ID: "acc", Kind: testKindGateway}); err != nil {
		t.Fatal(err)
	}
	a.Close()
	if ad.closeCount() != 1 {
		t.Fatalf("adapter closed %d times, want 1", ad.closeCount())
	}
	if closeErr != nil {
		t.Fatalf("database unusable while adapters close: %v", closeErr)
	}
}
