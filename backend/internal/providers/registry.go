package providers

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"sync"

	"tekmapayamak/internal/platform/clock"
)

// FactoryDeps are shared dependencies handed to adapter factories.
type FactoryDeps struct {
	Log   *slog.Logger
	Clock clock.Clock
	// HTTPClient is the composition root's shared client for upstream HTTP
	// providers. It routes through the egress with the whitelisted Iranian
	// IP in staging/prod (PishgamRayan rejects other IPs). Its Timeout is
	// PROVIDER_HTTP_TIMEOUT, which config keeps below
	// WORKER_SOFT_STOP_TIMEOUT so an in-flight request ends before a
	// shutdown cancels its job.
	//
	// Adapters must use this client unchanged: never copy it or replace
	// its Timeout or Transport (a copy would bypass the egress and the
	// shutdown bound). A per-account timeout (core.yaml timeoutSeconds,
	// 1..60, default 30) is applied only as a per-request context deadline
	// (context.WithTimeout around each call), so the effective timeout is
	// min(timeoutSeconds, PROVIDER_HTTP_TIMEOUT).
	HTTPClient *http.Client
	// Sink receives push events (SMPP DLR/MO). The composition root always
	// passes a forwarding proxy that resolves the messaging sink at call
	// time and returns an error until it is wired, so wiring order does not
	// matter. A Sink error means "not persisted": the adapter must not
	// acknowledge the upstream PDU. Nil only in unit tests; an adapter that
	// pushes events returns an error from its factory when Sink is nil.
	Sink EventSink
}

// Factory builds the adapter for one account. It returns an Adapter that
// implements whatever optional interfaces the kind supports (SMSProvider,
// DLRPuller, InboundPuller, AccountInspector, HealthChecker,
// EgressIPReporter, AccountSummarizer, VoiceProvider, Closer).
//
// Manager calls the factory once per (account ID, Account.Version) in the
// processes the kind's Placement allows. A factory must not block on
// network I/O: an adapter with long-lived connections (SMPP binds) starts
// them in the background and releases them in Close. A returned error
// means the account cannot be built as configured (bad config JSON, nil
// Sink for a push adapter); it is not cached, so the next Get retries.
// Register the factory's config checks as the kind's ConfigCheck too
// (WithConfigCheck), so a bad config is refused when an admin saves it.
type Factory func(acc Account, deps FactoryDeps) (Adapter, error)

// Placement says which processes may build adapters of a kind.
type Placement uint8

const (
	// PlacementAnyProcess: buildable in every process (api, worker,
	// smpp-gateway). Stateless HTTP adapters (PishgamRayan) and the fake.
	PlacementAnyProcess Placement = iota
	// PlacementGateway: buildable only in the smpp-gateway process, which
	// owns the binds (KindSMPP). Elsewhere Manager.Get returns
	// ErrWrongProcess; api and worker read the bind state the gateway
	// persists and send through the gateway's per-account submit queue.
	PlacementGateway
)

// String returns a stable lowercase name, for logs.
func (p Placement) String() string {
	switch p {
	case PlacementAnyProcess:
		return "any_process"
	case PlacementGateway:
		return "gateway"
	}
	return fmt.Sprintf("Placement(%d)", uint8(p))
}

// ErrUnknownKind is returned (wrapped) when no factory is registered for an
// account's kind — e.g. a fake account in staging, or an adapter whose
// owner has not wired it yet.
var ErrUnknownKind = errors.New("providers: no factory registered for kind")

type registration struct {
	placement Placement
	factory   Factory
	check     ConfigCheck
}

// ConfigCheck validates an Account.Config of one kind without building an
// adapter: the same decoding and value checks the kind's Factory applies
// (typically DecodeConfig into the adapter's config struct, then range
// checks), with no network I/O and no side effects. It never sees the
// secret, and its error message must be safe to show to an admin.
type ConfigCheck func(raw json.RawMessage) error

// RegisterOption adjusts one Registry.Register call.
type RegisterOption func(*registration)

// WithConfigCheck sets the kind's ConfigCheck, used by Registry.CheckConfig.
// Every adapter kind should register one: it is how core validates a
// provider account config in cmd/api, where PlacementGateway kinds cannot
// be built.
func WithConfigCheck(c ConfigCheck) RegisterOption {
	return func(reg *registration) { reg.check = c }
}

// Registry maps Kind to Factory. Adapters register themselves from their
// package's Register(r *Registry) function, called by the composition root
// (internal/app). No init()-time global registration. Safe for concurrent
// use.
type Registry struct {
	mu    sync.RWMutex
	kinds map[Kind]registration
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{kinds: map[Kind]registration{}} }

// Register adds the factory for k with its process placement, plus options
// such as WithConfigCheck. Registering the same Kind twice, a nil factory
// or an unknown placement panics (wiring bug).
func (r *Registry) Register(k Kind, placement Placement, f Factory, opts ...RegisterOption) {
	if f == nil {
		panic(fmt.Sprintf("providers: nil factory for kind %q", k))
	}
	if placement != PlacementAnyProcess && placement != PlacementGateway {
		panic(fmt.Sprintf("providers: kind %q registered with unknown %s", k, placement))
	}
	reg := registration{placement: placement, factory: f}
	for _, o := range opts {
		o(&reg)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.kinds[k]; dup {
		panic(fmt.Sprintf("providers: kind %q registered twice", k))
	}
	r.kinds[k] = reg
}

// CheckConfig validates raw as the Account.Config of kind k without
// building an adapter, so it works in every process and for every
// placement. Core calls it in cmd/api before storing an admin's provider
// account config (422 invalid_config). It returns an error wrapping
// ErrUnknownKind when k is not registered, and otherwise the kind's
// ConfigCheck error unwrapped. For a kind registered without a
// ConfigCheck it checks only the rules every kind shares (see
// Account.Config): raw is empty, null or one JSON object whose "kind", if
// present, is k; the remaining keys are then checked only when the
// adapter is built.
func (r *Registry) CheckConfig(k Kind, raw json.RawMessage) error {
	r.mu.RLock()
	reg, ok := r.kinds[k]
	r.mu.RUnlock()
	if !ok {
		return fmt.Errorf("%w %q", ErrUnknownKind, k)
	}
	if reg.check != nil {
		return reg.check(raw)
	}
	var fields map[string]json.RawMessage
	if err := DecodeConfig(raw, k, &fields); err != nil {
		return fmt.Errorf("%s: config: %w", k, err)
	}
	return nil
}

// Placement returns where adapters of kind k may be built.
// Unregistered kinds report PlacementAnyProcess (building them fails with
// ErrUnknownKind anyway).
func (r *Registry) Placement(k Kind) Placement {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.kinds[k].placement
}

// Build calls the factory for acc.Kind. It is the raw, uncached call and
// does not check Placement: production code goes through Manager, which
// caches per account, enforces placement and closes replaced adapters.
// Build is for tests and one-off tools.
func (r *Registry) Build(acc Account, deps FactoryDeps) (Adapter, error) {
	r.mu.RLock()
	reg, ok := r.kinds[acc.Kind]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w %q (account %s)", ErrUnknownKind, acc.Kind, acc.ID)
	}
	a, err := reg.factory(acc, deps)
	if err != nil {
		return nil, fmt.Errorf("providers: build %s (%s): %w", acc.ID, acc.Kind, err)
	}
	if a == nil {
		return nil, fmt.Errorf("providers: build %s (%s): factory returned nil adapter", acc.ID, acc.Kind)
	}
	return a, nil
}

// Kinds lists registered kinds (sorted), for admin UI dropdowns.
func (r *Registry) Kinds() []Kind {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Kind, 0, len(r.kinds))
	for k := range r.kinds {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
