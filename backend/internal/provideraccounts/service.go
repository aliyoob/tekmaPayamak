package provideraccounts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/providers"
)

// Errors of the admin operations (codes as in core.yaml).
var (
	ErrExists            = errors.New("provideraccounts: name exists")                        // 409 provider_account_exists
	ErrUnknownKind       = errors.New("provideraccounts: kind not registered")                // 422 unknown_kind
	ErrBaseURLNotAllowed = errors.New("provideraccounts: baseUrl not allowed")                // 422 base_url_not_allowed
	ErrKindMismatch      = errors.New("provideraccounts: config kind differs")                // 422 kind_mismatch
	ErrSecretRequired    = errors.New("provideraccounts: secret required on endpoint change") // 422 secret_required_on_endpoint_change
	ErrSecretMissing     = errors.New("provideraccounts: no secret stored")                   // 409 secret_missing
	ErrGatewayOnly       = errors.New("provideraccounts: kind only runs in smpp-gateway")     // 409 gateway_only
	ErrInvalidInput      = errors.New("provideraccounts: invalid input")                      // 422 validation_failed
)

// ConfigError is a config the adapter's ConfigCheck refused (422
// invalid_config). Message is the adapter's admin-safe text.
type ConfigError struct{ Message string }

func (e *ConfigError) Error() string { return "provideraccounts: invalid config: " + e.Message }

// NeedsSecret reports whether accounts of kind k need a secret (token or
// bind password) to work.
func NeedsSecret(k providers.Kind) bool {
	switch k {
	case providers.KindPishgamWS, providers.KindPishgamSmart, providers.KindSMPP:
		return true
	}
	return false
}

// View is the admin view of an account (core.yaml ProviderAccount): the
// Record without its secret.
type View struct {
	Record
	HasSecret       bool
	CreatedAt       time.Time
	ConfigUpdatedAt time.Time
	UpdatedAt       time.Time
}

// Service implements Store and the admin operations on accounts.
type Service struct {
	pool    *pgxpool.Pool
	box     *secretbox.Box
	clock   clock.Clock
	check   func(providers.Kind, json.RawMessage) error
	allowed func(string) bool
}

var _ Store = (*Service)(nil)

// NewService returns a Service. check validates a config without building
// an adapter (providers.Registry.CheckConfig); allowed decides baseUrl
// values (config.Config.ProviderBaseURLAllowed).
func NewService(pool *pgxpool.Pool, box *secretbox.Box, clk clock.Clock,
	check func(providers.Kind, json.RawMessage) error, allowed func(string) bool) *Service {
	return &Service{pool: pool, box: box, clock: clk, check: check, allowed: allowed}
}

func (s *Service) now() time.Time { return s.clock.Now().UTC() }

func secretAAD(id string) string { return "provider_accounts:" + id }

const accountCols = `id, kind, name, status, config, secret_enc, coalesce(max_qps, 0), coalesce(max_concurrency, 0),
	config_version, config_updated_at, coalesce(circuit, ''), circuit_changed_at, last_balance, last_balance_at,
	last_check_at, coalesce(last_check_ok, false), coalesce(last_check_error, ''), coalesce(last_check_egress_ip, ''),
	created_at, updated_at`

// scan reads a row; with decrypt the secret is decrypted into
// Account.Secret.
func (s *Service) scan(row pgx.Row, decrypt bool) (View, error) {
	var v View
	var id uuid.UUID
	var kind, status string
	var cfg []byte
	var secret *string
	var version int64
	var circuitAt, balanceAt, checkAt *time.Time
	var balance *int64
	if err := row.Scan(&id, &kind, &v.Name, &status, &cfg, &secret, &v.MaxQPS, &v.MaxConcurrency, &version,
		&v.ConfigUpdatedAt, &v.Circuit, &circuitAt, &balance, &balanceAt, &checkAt, &v.LastCheck.OK,
		&v.LastCheck.Error, &v.LastCheck.EgressIP, &v.CreatedAt, &v.UpdatedAt); err != nil {
		if db.IsNotFound(err) {
			return View{}, ErrNotFound
		}
		return View{}, err
	}
	v.ID, v.Kind, v.Status = id.String(), providers.Kind(kind), Status(status)
	v.Config = json.RawMessage(cfg)
	v.Version = strconv.FormatInt(version, 10)
	v.HasSecret = secret != nil
	if decrypt && secret != nil {
		pt, err := s.box.DecryptString(*secret, secretAAD(v.ID))
		if err != nil {
			return View{}, fmt.Errorf("provideraccounts: decrypt secret of %s: %w", v.ID, err)
		}
		v.Secret = pt
	}
	if circuitAt != nil {
		v.CircuitChangedAt = circuitAt.UTC()
	}
	if balanceAt != nil && balance != nil {
		v.LastBalance, v.LastBalanceAt = money.Rial(*balance), balanceAt.UTC()
	}
	if checkAt != nil {
		v.LastCheck.At = checkAt.UTC()
	}
	v.ConfigUpdatedAt, v.CreatedAt, v.UpdatedAt = v.ConfigUpdatedAt.UTC(), v.CreatedAt.UTC(), v.UpdatedAt.UTC()
	return v, nil
}

// ---------------------------------------------------------------- Store

// Get implements Store (secret decrypted).
func (s *Service) Get(ctx context.Context, q db.Querier, id string) (Record, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return Record{}, ErrNotFound
	}
	v, err := s.scan(q.QueryRow(ctx, `SELECT `+accountCols+` FROM provider_accounts WHERE id = $1`, uid), true)
	return v.Record, err
}

// ListActive implements Store.
func (s *Service) ListActive(ctx context.Context, q db.Querier, kinds ...providers.Kind) ([]Record, error) {
	// Never nil: pgx encodes a nil slice as NULL, and cardinality(NULL) is
	// NULL, which would filter out every account when no kind is given.
	ks := make([]string, 0, len(kinds))
	for _, k := range kinds {
		ks = append(ks, string(k))
	}
	rows, err := q.Query(ctx, `SELECT `+accountCols+` FROM provider_accounts
		WHERE status = 'active' AND (cardinality($1::text[]) = 0 OR kind = ANY ($1)) ORDER BY name`, ks)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Record
	for rows.Next() {
		v, err := s.scan(rows, true)
		if err != nil {
			return nil, err
		}
		out = append(out, v.Record)
	}
	return out, rows.Err()
}

func (s *Service) exists(ctx context.Context, q db.Querier, id uuid.UUID) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM provider_accounts WHERE id = $1)`, id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// RecordBalance implements Store.
func (s *Service) RecordBalance(ctx context.Context, q db.Querier, id string, balance money.Rial, at time.Time) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return ErrNotFound
	}
	at = at.UTC()
	tag, err := q.Exec(ctx, `UPDATE provider_accounts SET last_balance = $2, last_balance_at = $3, updated_at = $4
		WHERE id = $1 AND (last_balance_at IS NULL OR last_balance_at < $3)`, uid, int64(balance), at, s.now())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return s.exists(ctx, q, uid)
	}
	_, err = q.Exec(ctx, `INSERT INTO provider_balance_snapshots (id, provider_account_id, balance, taken_at) VALUES ($1, $2, $3, $4)`,
		ids.New(), uid, int64(balance), at)
	return err
}

// RecordCheck implements Store.
func (s *Service) RecordCheck(ctx context.Context, q db.Querier, id string, c CheckResult) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return ErrNotFound
	}
	tag, err := q.Exec(ctx, `UPDATE provider_accounts SET last_check_at = $2, last_check_ok = $3, last_check_error = $4,
			last_check_egress_ip = $5, updated_at = $6
		WHERE id = $1 AND (last_check_at IS NULL OR last_check_at < $2)`,
		uid, c.At.UTC(), c.OK, nullStr(c.Error), nullStr(c.EgressIP), s.now())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return s.exists(ctx, q, uid)
	}
	return nil
}

// RecordCircuit implements Store.
func (s *Service) RecordCircuit(ctx context.Context, q db.Querier, id string, state CircuitState, at time.Time) error {
	if !state.Valid() {
		return fmt.Errorf("%w: circuit state %q", ErrInvalidInput, state)
	}
	uid, err := uuid.Parse(id)
	if err != nil {
		return ErrNotFound
	}
	tag, err := q.Exec(ctx, `UPDATE provider_accounts SET circuit = $2, circuit_changed_at = $3, updated_at = $4
		WHERE id = $1 AND (circuit_changed_at IS NULL OR circuit_changed_at < $3)`, uid, string(state), at.UTC(), s.now())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return s.exists(ctx, q, uid)
	}
	return nil
}

// ---------------------------------------------------------------- admin reads

// GetView returns the admin view of an account.
func (s *Service) GetView(ctx context.Context, q db.Querier, id string) (View, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return View{}, ErrNotFound
	}
	return s.scan(q.QueryRow(ctx, `SELECT `+accountCols+` FROM provider_accounts WHERE id = $1`, uid), false)
}

// List returns accounts by name, optionally filtered.
func (s *Service) List(ctx context.Context, q db.Querier, kind providers.Kind, status Status) ([]View, error) {
	rows, err := q.Query(ctx, `SELECT `+accountCols+` FROM provider_accounts
		WHERE ($1::text IS NULL OR kind = $1) AND ($2::text IS NULL OR status = $2) ORDER BY name, id`,
		nullStr(string(kind)), nullStr(string(status)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []View{}
	for rows.Next() {
		v, err := s.scan(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// MissingIDs returns the ids among in that are not accounts.
func (s *Service) MissingIDs(ctx context.Context, q db.Querier, in []string) ([]string, error) {
	var missing []string
	for _, id := range in {
		uid, err := uuid.Parse(id)
		if err != nil {
			missing = append(missing, id)
			continue
		}
		if err := s.exists(ctx, q, uid); errors.Is(err, ErrNotFound) {
			missing = append(missing, id)
		} else if err != nil {
			return nil, err
		}
	}
	return missing, nil
}

// Snapshot is one balance reading.
type Snapshot struct {
	ID      string
	Balance money.Rial
	TakenAt time.Time
}

// ListBalanceSnapshots returns readings newest first in [from, to). after
// is "<takenAt RFC3339Nano>|<id>" of the previous page's last item.
func (s *Service) ListBalanceSnapshots(ctx context.Context, q db.Querier, id string, from, to time.Time, limit int, after string) ([]Snapshot, string, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, "", ErrNotFound
	}
	if err := s.exists(ctx, q, uid); err != nil {
		return nil, "", err
	}
	var afterAt, afterID any
	if after != "" {
		ts, sid, ok := strings.Cut(after, "|")
		t, err1 := time.Parse(time.RFC3339Nano, ts)
		u, err2 := uuid.Parse(sid)
		if !ok || err1 != nil || err2 != nil {
			return nil, "", ErrInvalidInput
		}
		afterAt, afterID = t, u
	}
	rows, err := q.Query(ctx, `SELECT id, balance, taken_at FROM provider_balance_snapshots
		WHERE provider_account_id = $1
		  AND ($2::timestamptz IS NULL OR taken_at >= $2) AND ($3::timestamptz IS NULL OR taken_at < $3)
		  AND ($4::timestamptz IS NULL OR (taken_at, id) < ($4, $5::uuid))
		ORDER BY taken_at DESC, id DESC LIMIT $6`, uid, nullTime(from), nullTime(to), afterAt, afterID, limit+1)
	if err != nil {
		return nil, "", err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Snapshot, error) {
		var sn Snapshot
		var sid uuid.UUID
		var b int64
		err := r.Scan(&sid, &b, &sn.TakenAt)
		sn.ID, sn.Balance, sn.TakenAt = sid.String(), money.Rial(b), sn.TakenAt.UTC()
		return sn, err
	})
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[limit-1]
		next = last.TakenAt.Format(time.RFC3339Nano) + "|" + last.ID
	}
	return out, next, nil
}

// ---------------------------------------------------------------- admin writes

// configFields are the parts of a ProviderConfig core compares.
type configFields struct {
	Kind     providers.Kind
	BaseURL  string // "" = absent
	Host     string
	Port     int64
	SystemID string
}

func parseConfig(raw json.RawMessage) (configFields, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return configFields{}, &ConfigError{Message: "config must be a JSON object"}
	}
	var f configFields
	str := func(k string) string {
		var v string
		if r, ok := m[k]; ok {
			_ = json.Unmarshal(r, &v)
		}
		return v
	}
	f.Kind = providers.Kind(str("kind"))
	f.BaseURL = str("baseUrl")
	f.Host = str("host")
	f.SystemID = str("systemId")
	f.Port = 2775
	if r, ok := m["port"]; ok {
		_ = json.Unmarshal(r, &f.Port)
	}
	if f.Kind == "" {
		return configFields{}, &ConfigError{Message: "config.kind is required"}
	}
	return f, nil
}

// endpoint is the effective endpoint identity of a config (core.yaml:
// baseUrl for PishgamRayan kinds, omitted = official URL; host, port,
// systemId for SMPP).
func (f configFields) endpoint() string {
	switch f.Kind {
	case providers.KindPishgamWS, providers.KindPishgamSmart:
		if f.BaseURL == "" {
			return config.DefaultPishgamRayanBaseURL
		}
		return strings.TrimRight(f.BaseURL, "/")
	case providers.KindSMPP:
		return fmt.Sprintf("%s|%d|%s", strings.ToLower(f.Host), f.Port, f.SystemID)
	}
	return ""
}

// validateConfig runs the adapter's ConfigCheck and the baseUrl
// allowlist.
func (s *Service) validateConfig(f configFields, raw json.RawMessage) error {
	if err := s.check(f.Kind, raw); err != nil {
		if errors.Is(err, providers.ErrUnknownKind) {
			return ErrUnknownKind
		}
		return &ConfigError{Message: err.Error()}
	}
	if f.BaseURL != "" && !s.allowed(f.BaseURL) {
		return ErrBaseURLNotAllowed
	}
	return nil
}

// CreateInput is a new account. Config is the raw ProviderConfig object.
type CreateInput struct {
	Name           string
	Config         json.RawMessage
	Secret         string
	MaxQPS         *int
	MaxConcurrency *int
}

// Create validates and stores a new account (status active).
func (s *Service) Create(ctx context.Context, in CreateInput) (View, error) {
	f, err := parseConfig(in.Config)
	if err != nil {
		return View{}, err
	}
	if err := s.validateConfig(f, in.Config); err != nil {
		return View{}, err
	}
	cfg, err := compactJSON(in.Config)
	if err != nil {
		return View{}, err
	}
	now := s.now()
	id := ids.New()
	var secret any
	if in.Secret != "" {
		enc, err := s.box.EncryptString(in.Secret, secretAAD(id.String()))
		if err != nil {
			return View{}, err
		}
		secret = enc
	}
	var out View
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO provider_accounts (id, kind, name, status, config, secret_enc, max_qps, max_concurrency,
				config_version, config_updated_at, created_at, updated_at)
			VALUES ($1, $2, $3, 'active', $4, $5, $6, $7, 1, $8, $8, $8)`,
			id, string(f.Kind), strings.TrimSpace(in.Name), cfg, secret, in.MaxQPS, in.MaxConcurrency, now)
		if db.IsUniqueViolation(err, "provider_accounts_name_key") {
			return ErrExists
		}
		if err != nil {
			return err
		}
		if out, err = s.GetView(ctx, tx, id.String()); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "provider_account.create", EntityType: "provider_account",
			EntityID: out.ID, After: auditView(out)})
	})
	return out, err
}

// Patch is an account update; nil = unchanged. ClearMaxQPS /
// ClearMaxConcurrency reset to the default.
type Patch struct {
	Name                *string
	Status              *Status
	Config              json.RawMessage // nil = unchanged; replaces the whole config
	Secret              *string
	MaxQPS              *int
	ClearMaxQPS         bool
	MaxConcurrency      *int
	ClearMaxConcurrency bool
}

// Update applies p. A config change must keep the kind and, when it
// changes the endpoint, come with a secret. config, secret or status
// changes advance the version (configUpdatedAt).
func (s *Service) Update(ctx context.Context, id string, p Patch) (View, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return View{}, ErrNotFound
	}
	now := s.now()
	var out View
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		before, err := s.scan(tx.QueryRow(ctx, `SELECT `+accountCols+` FROM provider_accounts WHERE id = $1 FOR UPDATE`, uid), false)
		if err != nil {
			return err
		}
		set := []string{"updated_at = $2"}
		args := []any{uid, now}
		add := func(col string, v any) {
			args = append(args, v)
			set = append(set, fmt.Sprintf("%s = $%d", col, len(args)))
		}
		bump := false
		if p.Config != nil {
			nf, err := parseConfig(p.Config)
			if err != nil {
				return err
			}
			if nf.Kind != before.Kind {
				return ErrKindMismatch
			}
			if err := s.validateConfig(nf, p.Config); err != nil {
				return err
			}
			of, _ := parseConfig(before.Config)
			if nf.endpoint() != of.endpoint() && (p.Secret == nil || *p.Secret == "") {
				return ErrSecretRequired
			}
			cfg, err := compactJSON(p.Config)
			if err != nil {
				return err
			}
			add("config", cfg)
			bump = true
		}
		if p.Secret != nil {
			if *p.Secret == "" {
				return fmt.Errorf("%w: secret must not be empty", ErrInvalidInput)
			}
			enc, err := s.box.EncryptString(*p.Secret, secretAAD(before.ID))
			if err != nil {
				return err
			}
			add("secret_enc", enc)
			bump = true
		}
		if p.Status != nil && *p.Status != before.Status {
			add("status", string(*p.Status))
			bump = true
		}
		if p.Name != nil {
			add("name", strings.TrimSpace(*p.Name))
		}
		switch {
		case p.ClearMaxQPS:
			add("max_qps", nil)
		case p.MaxQPS != nil:
			add("max_qps", *p.MaxQPS)
		}
		switch {
		case p.ClearMaxConcurrency:
			add("max_concurrency", nil)
		case p.MaxConcurrency != nil:
			add("max_concurrency", *p.MaxConcurrency)
		}
		if bump {
			set = append(set, "config_version = config_version + 1", "config_updated_at = $2")
		}
		_, err = tx.Exec(ctx, `UPDATE provider_accounts SET `+strings.Join(set, ", ")+` WHERE id = $1`, args...)
		if db.IsUniqueViolation(err, "provider_accounts_name_key") {
			return ErrExists
		}
		if err != nil {
			return err
		}
		if out, err = s.GetView(ctx, tx, id); err != nil {
			return err
		}
		after := auditView(out)
		if p.Secret != nil {
			after["secretChanged"] = true
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "provider_account.update", EntityType: "provider_account",
			EntityID: id, Before: auditView(before), After: after})
	})
	return out, err
}

// SetSecret stores or rotates the secret (advances the version).
func (s *Service) SetSecret(ctx context.Context, id, secret string) error {
	if secret == "" {
		return fmt.Errorf("%w: secret must not be empty", ErrInvalidInput)
	}
	_, err := s.Update(ctx, id, Patch{Secret: &secret})
	return err
}

func auditView(v View) map[string]any {
	return map[string]any{
		"kind": v.Kind, "name": v.Name, "status": v.Status, "config": json.RawMessage(v.Config), "hasSecret": v.HasSecret,
		"maxQps": v.MaxQPS, "maxConcurrency": v.MaxConcurrency, "version": v.Version,
	}
}

func compactJSON(raw json.RawMessage) ([]byte, error) {
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return nil, &ConfigError{Message: "config must be a JSON object"}
	}
	return b.Bytes(), nil
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC()
}
