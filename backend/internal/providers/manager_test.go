package providers_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tekmapayamak/internal/providers"
)

// closingAdapter records Close calls.
type closingAdapter struct {
	kind     providers.Kind
	version  string
	closes   atomic.Int32
	closeErr error
}

func (a *closingAdapter) Kind() providers.Kind { return a.kind }

func (a *closingAdapter) Close(context.Context) error {
	a.closes.Add(1)
	return a.closeErr
}

// countingRegistry registers kind with a factory that builds closingAdapters
// and counts builds.
type countingRegistry struct {
	reg      *providers.Registry
	builds   atomic.Int32
	failNext atomic.Bool
	closeErr error
	mu       sync.Mutex
	built    []*closingAdapter
}

func newCountingRegistry(t *testing.T, kind providers.Kind, placement providers.Placement) *countingRegistry {
	t.Helper()
	c := &countingRegistry{reg: providers.NewRegistry()}
	c.reg.Register(kind, placement, func(acc providers.Account, _ providers.FactoryDeps) (providers.Adapter, error) {
		c.builds.Add(1)
		if c.failNext.CompareAndSwap(true, false) {
			return nil, errors.New("bad config")
		}
		a := &closingAdapter{kind: acc.Kind, version: acc.Version, closeErr: c.closeErr}
		c.mu.Lock()
		c.built = append(c.built, a)
		c.mu.Unlock()
		return a, nil
	})
	return c
}

func TestManagerCachesPerAccountAndVersion(t *testing.T) {
	c := newCountingRegistry(t, providers.KindPishgamWS, providers.PlacementAnyProcess)
	m := providers.NewManager(c.reg, providers.FactoryDeps{}, false)

	v1 := providers.Account{ID: "a1", Kind: providers.KindPishgamWS, Version: "v1"}
	a1, err := m.Get(v1)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := m.Get(v1)
	if again != a1 || c.builds.Load() != 1 {
		t.Fatalf("cache miss: same=%v builds=%d", again == a1, c.builds.Load())
	}

	other, _ := m.Get(providers.Account{ID: "a2", Kind: providers.KindPishgamWS, Version: "v1"})
	if other == a1 || c.builds.Load() != 2 {
		t.Fatal("accounts must not share adapters")
	}

	v2 := v1
	v2.Version = "v2"
	a2, err := m.Get(v2)
	if err != nil {
		t.Fatal(err)
	}
	if a2 == a1 {
		t.Fatal("version change must rebuild")
	}
	if n := a1.(*closingAdapter).closes.Load(); n != 1 {
		t.Fatalf("old adapter closed %d times, want 1", n)
	}
	if a2.(*closingAdapter).closes.Load() != 0 {
		t.Fatal("new adapter closed")
	}

	m.Invalidate("a1")
	if n := a2.(*closingAdapter).closes.Load(); n != 1 {
		t.Fatalf("invalidated adapter closed %d times, want 1", n)
	}
	m.Invalidate("missing") // no-op
	a3, _ := m.Get(v2)
	if a3 == a2 || c.builds.Load() != 4 {
		t.Fatal("Get after Invalidate must rebuild")
	}
}

func TestManagerPlacement(t *testing.T) {
	acc := providers.Account{ID: "s1", Kind: providers.KindSMPP, Version: "1"}
	cases := []struct {
		name      string
		placement providers.Placement
		inGateway bool
		wantErr   error
	}{
		{"gateway kind outside gateway", providers.PlacementGateway, false, providers.ErrWrongProcess},
		{"gateway kind in gateway", providers.PlacementGateway, true, nil},
		{"any-process kind outside gateway", providers.PlacementAnyProcess, false, nil},
		{"any-process kind in gateway", providers.PlacementAnyProcess, true, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newCountingRegistry(t, providers.KindSMPP, c.placement)
			m := providers.NewManager(r.reg, providers.FactoryDeps{}, c.inGateway)
			a, err := m.Get(acc)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("err = %v, want %v", err, c.wantErr)
			}
			if c.wantErr != nil && (a != nil || r.builds.Load() != 0) {
				t.Fatal("wrong-process Get must not build")
			}
		})
	}
}

func TestManagerErrors(t *testing.T) {
	c := newCountingRegistry(t, providers.KindFake, providers.PlacementAnyProcess)
	m := providers.NewManager(c.reg, providers.FactoryDeps{}, false)

	if _, err := m.Get(providers.Account{Kind: providers.KindFake}); err == nil {
		t.Error("empty account id must fail")
	}
	if _, err := m.Get(providers.Account{ID: "x", Kind: "nope"}); !errors.Is(err, providers.ErrUnknownKind) {
		t.Errorf("unknown kind: %v", err)
	}

	acc := providers.Account{ID: "a", Kind: providers.KindFake, Version: "1"}
	c.failNext.Store(true)
	if _, err := m.Get(acc); err == nil {
		t.Fatal("factory error must surface")
	}
	if _, err := m.Get(acc); err != nil {
		t.Fatalf("factory errors must not be cached: %v", err)
	}
	if c.builds.Load() != 2 {
		t.Fatalf("builds = %d, want 2", c.builds.Load())
	}
}

func TestManagerCloseAll(t *testing.T) {
	c := newCountingRegistry(t, providers.KindFake, providers.PlacementAnyProcess)
	c.closeErr = errors.New("unbind failed")
	m := providers.NewManager(c.reg, providers.FactoryDeps{}, false)
	for _, id := range []string{"a", "b"} {
		if _, err := m.Get(providers.Account{ID: id, Kind: providers.KindFake}); err != nil {
			t.Fatal(err)
		}
	}
	err := m.CloseAll(context.Background())
	if err == nil || !errors.Is(err, c.closeErr) {
		t.Fatalf("CloseAll = %v, want joined close errors", err)
	}
	for _, a := range c.built {
		if a.closes.Load() != 1 {
			t.Errorf("adapter closed %d times", a.closes.Load())
		}
	}
	if _, err := m.Get(providers.Account{ID: "a", Kind: providers.KindFake}); !errors.Is(err, providers.ErrManagerClosed) {
		t.Errorf("Get after CloseAll: %v", err)
	}
	if err := m.CloseAll(context.Background()); err != nil {
		t.Errorf("second CloseAll: %v", err)
	}
}

// TestManagerClosesOldBeforeBuildingNew guards the SMPP bind limit: the
// replaced adapter must be closed before its successor is built.
func TestManagerClosesOldBeforeBuildingNew(t *testing.T) {
	reg := providers.NewRegistry()
	var prev *closingAdapter
	reg.Register(providers.KindFake, providers.PlacementAnyProcess, func(acc providers.Account, _ providers.FactoryDeps) (providers.Adapter, error) {
		if prev != nil && prev.closes.Load() != 1 {
			t.Errorf("building version %s while the previous adapter is still open", acc.Version)
		}
		prev = &closingAdapter{kind: acc.Kind, version: acc.Version}
		return prev, nil
	})
	m := providers.NewManager(reg, providers.FactoryDeps{}, false)
	for _, v := range []string{"1", "2", "3"} {
		a, err := m.Get(providers.Account{ID: "a", Kind: providers.KindFake, Version: v})
		if err != nil || a.(*closingAdapter).version != v {
			t.Fatalf("version %s: %v", v, err)
		}
	}
}

func TestManagerConcurrentGetBuildsOnce(t *testing.T) {
	reg := providers.NewRegistry()
	var builds atomic.Int32
	release := make(chan struct{})
	reg.Register(providers.KindFake, providers.PlacementAnyProcess, func(acc providers.Account, _ providers.FactoryDeps) (providers.Adapter, error) {
		builds.Add(1)
		<-release // hold the build so every goroutine piles up on it
		return &closingAdapter{kind: acc.Kind}, nil
	})
	m := providers.NewManager(reg, providers.FactoryDeps{}, false)
	acc := providers.Account{ID: "a", Kind: providers.KindFake, Version: "1"}

	const n = 16
	got := make([]providers.Adapter, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a, err := m.Get(acc)
			if err != nil {
				t.Error(err)
			}
			got[i] = a
		}()
	}
	time.Sleep(20 * time.Millisecond) // let the goroutines reach Get
	close(release)
	wg.Wait()
	if builds.Load() != 1 {
		t.Fatalf("builds = %d, want 1", builds.Load())
	}
	for _, a := range got {
		if a != got[0] {
			t.Fatal("goroutines got different adapters")
		}
	}
}
