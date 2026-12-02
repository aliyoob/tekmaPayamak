package devcore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
)

// ProviderAccounts implements provideraccounts.Store on
// devcore_provider_accounts. The secret is stored in plain text: this is a
// dev/test stand-in (core encrypts with platform/secretbox).
//
// Account.Version is config_updated_at (RFC 3339, nanoseconds). Only
// CreateAccount, SetStatus and UpdateConfig move it (strictly forward); the
// Record* methods never touch it.
type ProviderAccounts struct{}

var _ provideraccounts.Store = ProviderAccounts{}

// AccountSpec describes an account to create (status active).
type AccountSpec struct {
	ID             string // optional; a new UUID when empty
	Kind           providers.Kind
	Name           string
	Config         json.RawMessage // core.yaml ProviderConfig, with or without "kind"; empty = none
	Secret         string
	MaxQPS         int
	MaxConcurrency int
}

const accountCols = `id, kind, name, config::text, secret, status, max_qps, max_concurrency, config_updated_at,
	circuit, circuit_changed_at, last_balance, last_balance_at, check_at, check_ok, check_error, check_egress_ip`

func scanAccount(row pgx.Row) (provideraccounts.Record, error) {
	var (
		r                             provideraccounts.Record
		kind, status, circuit         string
		config                        *string
		configAt                      time.Time
		circuitAt, balanceAt, checkAt *time.Time
		balance                       int64
	)
	if err := row.Scan(&r.ID, &kind, &r.Name, &config, &r.Secret, &status, &r.MaxQPS, &r.MaxConcurrency, &configAt,
		&circuit, &circuitAt, &balance, &balanceAt, &checkAt, &r.LastCheck.OK, &r.LastCheck.Error, &r.LastCheck.EgressIP); err != nil {
		return provideraccounts.Record{}, err
	}
	r.Kind, r.Status, r.Circuit = providers.Kind(kind), provideraccounts.Status(status), provideraccounts.CircuitState(circuit)
	if config != nil {
		r.Config = json.RawMessage(*config)
	}
	r.Version = configAt.UTC().Format(time.RFC3339Nano)
	r.LastBalance = money.Rial(balance)
	if circuitAt != nil {
		r.CircuitChangedAt = circuitAt.UTC()
	}
	if balanceAt != nil {
		r.LastBalanceAt = balanceAt.UTC()
	}
	if checkAt != nil {
		r.LastCheck.At = checkAt.UTC()
	}
	return r, nil
}

func configParam(cfg json.RawMessage) (*string, error) {
	if len(cfg) == 0 {
		return nil, nil
	}
	if !json.Valid(cfg) {
		return nil, errors.New("devcore: account config is not valid JSON")
	}
	s := string(cfg)
	return &s, nil
}

// CreateAccount inserts an active account.
func (s ProviderAccounts) CreateAccount(ctx context.Context, q db.Querier, spec AccountSpec) (provideraccounts.Record, error) {
	if spec.Kind == "" {
		return provideraccounts.Record{}, errors.New("devcore: account kind is required")
	}
	if spec.ID == "" {
		spec.ID = ids.NewString()
	}
	if spec.Name == "" {
		spec.Name = string(spec.Kind) + " " + spec.ID
	}
	cfg, err := configParam(spec.Config)
	if err != nil {
		return provideraccounts.Record{}, err
	}
	if _, err := q.Exec(ctx, `
		INSERT INTO devcore_provider_accounts (id, kind, name, config, secret, status, max_qps, max_concurrency, config_updated_at)
		VALUES ($1, $2, $3, $4::jsonb, $5, 'active', $6, $7, clock_timestamp())`,
		spec.ID, string(spec.Kind), spec.Name, cfg, spec.Secret, spec.MaxQPS, spec.MaxConcurrency); err != nil {
		return provideraccounts.Record{}, fmt.Errorf("devcore: create provider account: %w", err)
	}
	if err := shadowAccount(ctx, q, spec.ID, string(spec.Kind)); err != nil {
		return provideraccounts.Record{}, err
	}
	return s.Get(ctx, q, spec.ID)
}

// bumpVersion is the config_updated_at expression of a configuration
// change: strictly after the previous value even within one transaction.
const bumpVersion = `config_updated_at = greatest(clock_timestamp(), config_updated_at + interval '1 microsecond')`

// SetStatus changes the account's status (a configuration change: the
// Version moves).
func (ProviderAccounts) SetStatus(ctx context.Context, q db.Querier, id string, st provideraccounts.Status) error {
	if st != provideraccounts.StatusActive && st != provideraccounts.StatusDisabled {
		return fmt.Errorf("devcore: invalid account status %q", st)
	}
	return execAccount(ctx, q, `UPDATE devcore_provider_accounts SET status = $2, `+bumpVersion+` WHERE id = $1`, id, string(st))
}

// UpdateConfig replaces the account's config (the Version moves).
func (ProviderAccounts) UpdateConfig(ctx context.Context, q db.Querier, id string, cfg json.RawMessage) error {
	c, err := configParam(cfg)
	if err != nil {
		return err
	}
	return execAccount(ctx, q, `UPDATE devcore_provider_accounts SET config = $2::jsonb, `+bumpVersion+` WHERE id = $1`, id, c)
}

// UpdateSecret replaces the account's secret (the Version moves).
func (ProviderAccounts) UpdateSecret(ctx context.Context, q db.Querier, id, secret string) error {
	return execAccount(ctx, q, `UPDATE devcore_provider_accounts SET secret = $2, `+bumpVersion+` WHERE id = $1`, id, secret)
}

func execAccount(ctx context.Context, q db.Querier, sql string, args ...any) error {
	tag, err := q.Exec(ctx, sql, args...)
	if err != nil {
		return fmt.Errorf("devcore: provider account: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return provideraccounts.ErrNotFound
	}
	return nil
}

// Get implements provideraccounts.Store.
func (ProviderAccounts) Get(ctx context.Context, q db.Querier, id string) (provideraccounts.Record, error) {
	r, err := scanAccount(q.QueryRow(ctx, `SELECT `+accountCols+` FROM devcore_provider_accounts WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return provideraccounts.Record{}, provideraccounts.ErrNotFound
	}
	if err != nil {
		return provideraccounts.Record{}, fmt.Errorf("devcore: get provider account: %w", err)
	}
	return r, nil
}

// ListActive implements provideraccounts.Store.
func (ProviderAccounts) ListActive(ctx context.Context, q db.Querier, kinds ...providers.Kind) ([]provideraccounts.Record, error) {
	ks := make([]string, len(kinds))
	for i, k := range kinds {
		ks[i] = string(k)
	}
	rows, err := q.Query(ctx, `
		SELECT `+accountCols+` FROM devcore_provider_accounts
		 WHERE status = 'active' AND (cardinality($1::text[]) = 0 OR kind = ANY ($1::text[]))
		 ORDER BY name, id`, ks)
	if err != nil {
		return nil, fmt.Errorf("devcore: list provider accounts: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (provideraccounts.Record, error) { return scanAccount(r) })
	if err != nil {
		return nil, fmt.Errorf("devcore: list provider accounts: %w", err)
	}
	if out == nil {
		out = []provideraccounts.Record{}
	}
	return out, nil
}

// recordNewest runs a conditional Record* update; when it changed nothing
// it tells "older observation" (nil) from "no such account".
func recordNewest(ctx context.Context, q db.Querier, id, sql string, args ...any) error {
	tag, err := q.Exec(ctx, sql, args...)
	if err != nil {
		return fmt.Errorf("devcore: record provider account state: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	var exists bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM devcore_provider_accounts WHERE id = $1)`, id).Scan(&exists); err != nil {
		return fmt.Errorf("devcore: record provider account state: %w", err)
	}
	if !exists {
		return provideraccounts.ErrNotFound
	}
	return nil
}

// RecordBalance implements provideraccounts.Store (no snapshot table: it
// only updates LastBalance/LastBalanceAt).
func (ProviderAccounts) RecordBalance(ctx context.Context, q db.Querier, id string, balance money.Rial, at time.Time) error {
	return recordNewest(ctx, q, id, `
		UPDATE devcore_provider_accounts SET last_balance = $2, last_balance_at = $3
		 WHERE id = $1 AND (last_balance_at IS NULL OR last_balance_at < $3)`,
		id, int64(balance), at.UTC())
}

// RecordCheck implements provideraccounts.Store.
func (ProviderAccounts) RecordCheck(ctx context.Context, q db.Querier, id string, c provideraccounts.CheckResult) error {
	return recordNewest(ctx, q, id, `
		UPDATE devcore_provider_accounts SET check_at = $2, check_ok = $3, check_error = $4, check_egress_ip = $5
		 WHERE id = $1 AND (check_at IS NULL OR check_at < $2)`,
		id, c.At.UTC(), c.OK, c.Error, c.EgressIP)
}

// RecordCircuit implements provideraccounts.Store.
func (ProviderAccounts) RecordCircuit(ctx context.Context, q db.Querier, id string, state provideraccounts.CircuitState, at time.Time) error {
	if !state.Valid() {
		return fmt.Errorf("devcore: invalid circuit state %q", state)
	}
	return recordNewest(ctx, q, id, `
		UPDATE devcore_provider_accounts SET circuit = $2, circuit_changed_at = $3
		 WHERE id = $1 AND (circuit_changed_at IS NULL OR circuit_changed_at < $3)`,
		id, string(state), at.UTC())
}
