// Package provideraccounts stores upstream accounts (PishgamRayan tokens,
// SMPP credentials) with secrets encrypted by platform/secretbox, exposes
// them decrypted to the routing layer, and keeps their observed runtime
// state (last balance, last check, circuit-breaker state) for the admin
// panel. Owner: core session. Core also owns the provider_balance_snapshots
// table and the credit sync job that feeds RecordBalance.
package provideraccounts

import (
	"context"
	"errors"
	"time"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/providers"
)

var ErrNotFound = errors.New("provideraccounts: not found")

// Status of an account.
type Status string

const (
	StatusActive   Status = "active"
	StatusDisabled Status = "disabled"
)

// CircuitState is the routing circuit-breaker state of an account
// (ProviderAccount.circuit in api/admin/core.yaml).
type CircuitState string

const (
	CircuitClosed   CircuitState = "closed"    // healthy, traffic flows
	CircuitOpen     CircuitState = "open"      // failing, routing skips it
	CircuitHalfOpen CircuitState = "half_open" // probing before closing again
)

// Valid reports whether s is a defined CircuitState.
func (s CircuitState) Valid() bool {
	switch s {
	case CircuitClosed, CircuitOpen, CircuitHalfOpen:
		return true
	}
	return false
}

// CheckResult is the outcome of one connectivity/auth probe of an account
// (the admin "check" action or a scheduled health probe).
type CheckResult struct {
	At       time.Time // when the probe ran (UTC)
	OK       bool
	Error    string // short, sanitized reason when !OK; never secrets or full numbers
	EgressIP string // our public IP as seen by the provider, "" if unknown
}

// Record is an account with operational metadata.
//
// Get and ListActive fill providers.Account including the decrypted Secret
// and Account.Version. Version changes whenever the stored configuration
// changes (config, secret, kind, status) and never because of
// runtime state: the Record* methods must not change it, so recording a
// balance or circuit transition does not make providers.Manager rebuild
// (and, for SMPP, re-bind) adapters. If Version is derived from a
// timestamp, use one the Record* methods do not touch (e.g. a
// config_updated_at column, exposed as core.yaml
// ProviderAccount.configUpdatedAt, rather than a row-wide updated_at).
type Record struct {
	providers.Account
	Status Status
	// QPS / concurrency caps applied by the submit workers (0 = default).
	MaxQPS         int
	MaxConcurrency int

	// Runtime state, written through Store's Record* methods.

	// Circuit is the last state routing recorded; "" if none was recorded
	// (treat as CircuitClosed). CircuitChangedAt is when it was entered.
	Circuit          CircuitState
	CircuitChangedAt time.Time
	// LastBalance is the latest upstream credit reading, valid only when
	// LastBalanceAt is non-zero.
	LastBalance   money.Rial
	LastBalanceAt time.Time
	// LastCheck is the latest probe result; LastCheck.At is zero if the
	// account was never checked.
	LastCheck CheckResult
}

// Store is read by routing/messaging/smpp-gateway and written (runtime
// state only) by the jobs that observe providers. Configuration and
// secrets are changed only through core's admin endpoints. All methods
// return ErrNotFound for an unknown account id.
//
// The Record* methods keep the newest observation: a call whose time is
// not after the stored one is a no-op returning nil, so concurrent or
// retried workers cannot move state backwards.
type Store interface {
	Get(ctx context.Context, q db.Querier, id string) (Record, error)
	// ListActive returns active accounts, optionally filtered by kind.
	ListActive(ctx context.Context, q db.Querier, kinds ...providers.Kind) ([]Record, error)
	// RecordBalance stores an upstream credit reading taken at at: it
	// appends a provider_balance_snapshots row (for the balance chart and
	// daily reconciliation) and updates LastBalance/LastBalanceAt. Called
	// by core's credit sync job and the admin check action.
	RecordBalance(ctx context.Context, q db.Querier, id string, balance money.Rial, at time.Time) error
	// RecordCheck stores c as LastCheck.
	RecordCheck(ctx context.Context, q db.Querier, id string, c CheckResult) error
	// RecordCircuit stores a circuit-breaker transition made by routing at
	// at. Routing's in-process breaker stays authoritative for its own
	// decisions; the stored state is for the admin panel and other
	// processes.
	RecordCircuit(ctx context.Context, q db.Querier, id string, state CircuitState, at time.Time) error
}
