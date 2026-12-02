package routing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
)

// Breaker cooldowns and thresholds. Variables so tests can shrink them.
var (
	// CooldownAccountBlocked: ClassAccountBlocked (token, IP, provider
	// credit, line or template mapping broken). Ops must usually act.
	CooldownAccountBlocked = 5 * time.Minute
	// CooldownRoutePermanent: a permanent route-scoped error (capability,
	// template, sender line refused by this account).
	CooldownRoutePermanent = 30 * time.Minute
	// CooldownTransient: after TransientThreshold consecutive transient
	// failures of an account.
	CooldownTransient  = time.Minute
	TransientThreshold = 5
	// cacheTTL bounds how stale another process's breaker view may be.
	cacheTTL = 2 * time.Second
)

// CircuitState is the state of one breaker.
type CircuitState string

const (
	StateClosed   CircuitState = "closed"
	StateOpen     CircuitState = "open"
	StateHalfOpen CircuitState = "half_open"
)

// Key identifies a breaker: the account and what is broken on it.
// Subject is the sender line (ScopeSenderLine), the template id
// (ScopeTemplate), the submit kind (ScopeCapability) or "" (ScopeAccount).
type Key struct {
	AccountID string
	Scope     providers.ErrorScope
	Subject   string
}

// AccountKey is the whole-account breaker of id.
func AccountKey(id string) Key { return Key{AccountID: id, Scope: providers.ScopeAccount} }

// KeyFor returns the breaker key an error of scope trips on account for a
// message with the given sender line, template and submit kind. ok is false
// for scopes that never trip a breaker (request, recipient).
func KeyFor(scope providers.ErrorScope, account, line, templateID string, kind providers.SubmitKind) (Key, bool) {
	switch scope {
	case providers.ScopeAccount:
		return AccountKey(account), true
	case providers.ScopeSenderLine:
		return Key{AccountID: account, Scope: scope, Subject: line}, true
	case providers.ScopeTemplate:
		return Key{AccountID: account, Scope: scope, Subject: templateID}, true
	case providers.ScopeCapability:
		return Key{AccountID: account, Scope: scope, Subject: kind.String()}, true
	}
	return Key{}, false
}

// Circuit is a stored breaker.
type Circuit struct {
	Key
	State     CircuitState // effective: an open breaker past OpenUntil reads half_open
	OpenUntil *time.Time
	Failures  int
	Reason    string
	UpdatedAt time.Time
}

type cached struct {
	open    bool
	stored  CircuitState
	fetched time.Time
}

// Circuits are the breakers, stored in routing_circuits so every process
// (intake in cmd/api, submit workers in cmd/worker and cmd/smpp-gateway)
// shares them. Reads are cached for a couple of seconds per process. An
// open breaker past its OpenUntil is half-open: traffic is allowed again
// and the next success closes it, the next failure re-opens it.
// Transitions of the account scope are mirrored to
// provideraccounts.Store.RecordCircuit for the admin panel.
type Circuits struct {
	Accounts provideraccounts.Store // may be nil in tests
	Clock    clock.Clock
	Log      *slog.Logger

	mu        sync.Mutex
	cache     map[Key]cached
	transient map[Key]int // consecutive transient failures (in-process)
}

// NewCircuits returns breakers backed by the routing_circuits table.
func NewCircuits(accounts provideraccounts.Store, c clock.Clock, log *slog.Logger) *Circuits {
	if c == nil {
		c = clock.System{}
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Circuits{Accounts: accounts, Clock: c, Log: log, cache: map[Key]cached{}, transient: map[Key]int{}}
}

// IsOpen reports whether traffic must avoid k now (open and still cooling
// down).
func (c *Circuits) IsOpen(ctx context.Context, q db.Querier, k Key) (bool, error) {
	now := c.Clock.Now()
	c.mu.Lock()
	e, ok := c.cache[k]
	c.mu.Unlock()
	if ok && now.Sub(e.fetched) < cacheTTL {
		return e.open, nil
	}
	var (
		state string
		until *time.Time
	)
	err := q.QueryRow(ctx, `SELECT state, open_until FROM routing_circuits WHERE account_id = $1 AND scope = $2 AND subject = $3`,
		k.AccountID, string(k.Scope), k.Subject).Scan(&state, &until)
	if err != nil && !db.IsNotFound(err) {
		return false, fmt.Errorf("routing: read circuit: %w", err)
	}
	open := state == string(StateOpen) && until != nil && now.Before(*until)
	stored := CircuitState(state)
	if stored == "" {
		stored = StateClosed
	}
	c.mu.Lock()
	c.cache[k] = cached{open: open, stored: stored, fetched: now}
	c.mu.Unlock()
	return open, nil
}

// Trip opens k for cooldown (reason is a short code, e.g. the provider
// error code). An account-scope trip is mirrored to RecordCircuit.
func (c *Circuits) Trip(ctx context.Context, q db.Querier, k Key, cooldown time.Duration, reason string) error {
	now := c.Clock.Now()
	until := now.Add(cooldown)
	_, err := q.Exec(ctx, `INSERT INTO routing_circuits (account_id, scope, subject, state, open_until, failures, reason, updated_at)
		VALUES ($1, $2, $3, 'open', $4, 1, $5, $6)
		ON CONFLICT (account_id, scope, subject) DO UPDATE
		SET state = 'open', open_until = $4, failures = routing_circuits.failures + 1, reason = $5, updated_at = $6`,
		k.AccountID, string(k.Scope), k.Subject, until, reason, now)
	if err != nil {
		return fmt.Errorf("routing: trip circuit: %w", err)
	}
	c.mu.Lock()
	c.cache[k] = cached{open: true, stored: StateOpen, fetched: now}
	delete(c.transient, k)
	c.mu.Unlock()
	c.Log.WarnContext(ctx, "circuit opened", "account", k.AccountID, "scope", k.Scope, "subject", k.Subject,
		"reason", reason, "until", until)
	if k.Scope == providers.ScopeAccount && c.Accounts != nil {
		err := c.Accounts.RecordCircuit(ctx, q, k.AccountID, provideraccounts.CircuitOpen, now)
		if err != nil && !errors.Is(err, provideraccounts.ErrNotFound) {
			return fmt.Errorf("routing: record circuit: %w", err)
		}
	}
	return nil
}

// Failure counts a transient failure of k and trips it after
// TransientThreshold consecutive failures. It reports whether it tripped.
func (c *Circuits) Failure(ctx context.Context, q db.Querier, k Key, reason string) (bool, error) {
	c.mu.Lock()
	c.transient[k]++
	n := c.transient[k]
	c.mu.Unlock()
	if n < TransientThreshold {
		return false, nil
	}
	return true, c.Trip(ctx, q, k, CooldownTransient, reason)
}

// Success records that k carried traffic: the consecutive-failure count
// resets, and a stored open/half-open breaker closes. Cheap when the
// breaker is already closed (cached read, no write).
func (c *Circuits) Success(ctx context.Context, q db.Querier, k Key) error {
	c.mu.Lock()
	delete(c.transient, k)
	e, ok := c.cache[k]
	c.mu.Unlock()
	now := c.Clock.Now()
	if !ok || now.Sub(e.fetched) >= cacheTTL {
		if _, err := c.IsOpen(ctx, q, k); err != nil {
			return err
		}
		c.mu.Lock()
		e = c.cache[k]
		c.mu.Unlock()
	}
	if e.stored == StateClosed {
		return nil
	}
	return c.close(ctx, q, k, now)
}

// Reset closes k (admin action).
func (c *Circuits) Reset(ctx context.Context, q db.Querier, k Key) error {
	c.mu.Lock()
	delete(c.transient, k)
	c.mu.Unlock()
	return c.close(ctx, q, k, c.Clock.Now())
}

func (c *Circuits) close(ctx context.Context, q db.Querier, k Key, now time.Time) error {
	_, err := q.Exec(ctx, `UPDATE routing_circuits SET state = 'closed', open_until = NULL, failures = 0, updated_at = $4
		WHERE account_id = $1 AND scope = $2 AND subject = $3 AND state <> 'closed'`,
		k.AccountID, string(k.Scope), k.Subject, now)
	if err != nil {
		return fmt.Errorf("routing: close circuit: %w", err)
	}
	c.mu.Lock()
	c.cache[k] = cached{open: false, stored: StateClosed, fetched: now}
	c.mu.Unlock()
	if k.Scope == providers.ScopeAccount && c.Accounts != nil {
		err := c.Accounts.RecordCircuit(ctx, q, k.AccountID, provideraccounts.CircuitClosed, now)
		if err != nil && !errors.Is(err, provideraccounts.ErrNotFound) {
			return fmt.Errorf("routing: record circuit: %w", err)
		}
	}
	return nil
}

// List returns every stored breaker with its effective state.
func (c *Circuits) List(ctx context.Context, q db.Querier) ([]Circuit, error) {
	rows, err := q.Query(ctx, `SELECT account_id, scope, subject, state, open_until, failures, coalesce(reason, ''), updated_at
		FROM routing_circuits ORDER BY account_id, scope, subject`)
	if err != nil {
		return nil, fmt.Errorf("routing: list circuits: %w", err)
	}
	defer rows.Close()
	now := c.Clock.Now()
	var out []Circuit
	for rows.Next() {
		var (
			ci    Circuit
			scope string
			state string
		)
		if err := rows.Scan(&ci.AccountID, &scope, &ci.Subject, &state, &ci.OpenUntil, &ci.Failures, &ci.Reason, &ci.UpdatedAt); err != nil {
			return nil, err
		}
		ci.Scope = providers.ErrorScope(scope)
		ci.State = CircuitState(state)
		if ci.State == StateOpen && (ci.OpenUntil == nil || !now.Before(*ci.OpenUntil)) {
			ci.State = StateHalfOpen
		}
		out = append(out, ci)
	}
	return out, rows.Err()
}
