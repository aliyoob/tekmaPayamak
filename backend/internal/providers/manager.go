package providers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// ErrWrongProcess is returned (wrapped) by Manager.Get for a kind registered
// with PlacementGateway when the Manager does not run in the smpp-gateway
// process. Callers in api/worker must not build such adapters: they read
// the state the gateway persists (bind status for the admin "check") and
// send through the account's submit queue, which the gateway works.
var ErrWrongProcess = errors.New("providers: kind can only be built in the smpp-gateway process")

// ErrManagerClosed is returned by Manager.Get after CloseAll.
var ErrManagerClosed = errors.New("providers: manager closed")

// replaceCloseTimeout bounds Close of an adapter replaced by a Version
// change or removed by Invalidate (those calls carry no context).
const replaceCloseTimeout = 10 * time.Second

// Manager is the per-process cache of built adapters. The composition root
// creates exactly one per process (inGateway = process is smpp-gateway) and
// calls CloseAll on shutdown before the database pool closes. Every module
// that talks to providers (messaging submit/DLR/inbound workers, core's
// admin "check", the gateway) goes through it instead of Registry.Build, so
// an account has at most one live adapter per process — no duplicate SMPP
// binds above the operator's bind limit — and edits take effect.
//
// Get caches per Account.ID. When the Account passed to Get has a different
// Version (or Kind) than the cached adapter was built from, the old adapter
// is closed first (bind limits) and a new one is built. Callers therefore
// pass a freshly loaded Account; a stale copy rebuilds the adapter back to
// the old configuration until a fresh copy arrives. Safe for concurrent use:
// concurrent Gets for the same account build once.
//
// Only code that runs where the adapter lives calls Get for submits: the
// submit worker of the account's queue (cmd/worker for PlacementAnyProcess
// kinds, cmd/smpp-gateway for PlacementGateway kinds), which chunks by the
// live adapter's Capabilities. Routing never calls Get or reads
// Capabilities; it chooses accounts from lines, template provider refs,
// Account.Kind and circuit state (see SMSProvider), so a PlacementGateway
// account can be routed to from any process even though Get returns
// ErrWrongProcess there.
type Manager struct {
	reg       *Registry
	deps      FactoryDeps
	inGateway bool
	log       *slog.Logger

	mu      sync.Mutex
	entries map[string]*managedAdapter
	closed  bool
}

// managedAdapter is one cache slot. ready is closed once adapter/err are
// set; until then other callers wait on it instead of building again.
type managedAdapter struct {
	kind    Kind
	version string
	ready   chan struct{}
	adapter Adapter
	err     error
}

// NewManager returns a Manager building adapters from reg with deps.
// inGateway must be true only in the smpp-gateway process; it unlocks
// PlacementGateway kinds.
func NewManager(reg *Registry, deps FactoryDeps, inGateway bool) *Manager {
	log := deps.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Manager{
		reg:       reg,
		deps:      deps,
		inGateway: inGateway,
		log:       log,
		entries:   map[string]*managedAdapter{},
	}
}

// Get returns the adapter for acc, building it on first use and rebuilding
// it (after closing the old one) when acc.Version or acc.Kind changed.
// Errors: ErrWrongProcess for a gateway-only kind outside the gateway,
// ErrUnknownKind for an unregistered kind, ErrManagerClosed after CloseAll,
// or the factory's error (not cached: the next Get retries).
func (m *Manager) Get(acc Account) (Adapter, error) {
	if acc.ID == "" {
		return nil, errors.New("providers: account without id")
	}
	if !m.inGateway && m.reg.Placement(acc.Kind) == PlacementGateway {
		return nil, fmt.Errorf("%w: kind %q, account %s", ErrWrongProcess, acc.Kind, acc.ID)
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, ErrManagerClosed
	}
	old := m.entries[acc.ID]
	if old != nil && old.kind == acc.Kind && old.version == acc.Version {
		m.mu.Unlock()
		<-old.ready
		return old.adapter, old.err
	}
	e := &managedAdapter{kind: acc.Kind, version: acc.Version, ready: make(chan struct{})}
	m.entries[acc.ID] = e
	m.mu.Unlock()

	// Close the replaced adapter before building its successor, so an SMPP
	// account never holds two sets of binds at once.
	if old != nil {
		<-old.ready
		m.closeReplaced(acc.ID, old.adapter, "version changed")
	}

	e.adapter, e.err = m.reg.Build(acc, m.deps)
	close(e.ready)
	if e.err != nil {
		m.mu.Lock()
		if m.entries[acc.ID] == e {
			delete(m.entries, acc.ID)
		}
		m.mu.Unlock()
	}
	return e.adapter, e.err
}

// Invalidate drops and closes the cached adapter of accountID, if any (e.g.
// the account was disabled or deleted). The next Get builds a new one.
// Goroutines still holding the old adapter see it closed (see Closer).
func (m *Manager) Invalidate(accountID string) {
	m.mu.Lock()
	e := m.entries[accountID]
	delete(m.entries, accountID)
	m.mu.Unlock()
	if e == nil {
		return
	}
	<-e.ready
	m.closeReplaced(accountID, e.adapter, "invalidated")
}

// CloseAll closes every cached adapter that implements Closer and makes
// later Gets fail with ErrManagerClosed. Adapters still being built are
// awaited until ctx is done. It returns the joined Close errors (and
// ctx.Err() if it gave up waiting). Calling it again is a no-op.
func (m *Manager) CloseAll(ctx context.Context) error {
	m.mu.Lock()
	m.closed = true
	entries := m.entries
	m.entries = map[string]*managedAdapter{}
	m.mu.Unlock()

	var errs []error
	for id, e := range entries {
		select {
		case <-e.ready:
		case <-ctx.Done():
			errs = append(errs, fmt.Errorf("providers: close %s: %w", id, ctx.Err()))
			continue
		}
		if err := closeAdapter(ctx, e.adapter); err != nil {
			errs = append(errs, fmt.Errorf("providers: close %s: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

// closeReplaced closes an adapter that left the cache, logging failures:
// the caller (Get/Invalidate) has no error path for them.
func (m *Manager) closeReplaced(accountID string, a Adapter, why string) {
	ctx, cancel := context.WithTimeout(context.Background(), replaceCloseTimeout)
	defer cancel()
	if err := closeAdapter(ctx, a); err != nil {
		m.log.Error("providers: close replaced adapter", "account", accountID, "reason", why, "err", err)
	}
}

// closeAdapter calls Close when a implements Closer. A nil adapter (failed
// build) is a no-op.
func closeAdapter(ctx context.Context, a Adapter) error {
	if c, ok := a.(Closer); ok {
		return c.Close(ctx)
	}
	return nil
}
