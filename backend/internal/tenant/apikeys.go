package tenant

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
)

// API key format: "sk_live_" or "sk_test_", then a 12-character lookup id
// and a 32-character secret, both lowercase base32 (no padding):
//
//	sk_live_<lookup:12><secret:32>
//
// The lookup id (with its sk_ prefix) is stored in clear as api_keys.prefix
// and identifies the row; the whole key is stored only as its SHA-256.
// Keys carry 160 bits of secret entropy, so a fast hash is enough.
const (
	LivePrefix = "sk_live_"
	TestPrefix = "sk_test_"
	lookupLen  = 12
	secretLen  = 32
)

const keyAlphabet = "abcdefghijklmnopqrstuvwxyz234567"

// AllScopes lists the valid API key scopes (ApiScope in core.yaml).
var AllScopes = []Scope{ScopeSMSSend, ScopeOTPSend, ScopeVoiceSend, ScopeRead, ScopeInbound, ScopeAccount}

// ValidScope reports whether s is defined.
func ValidScope(s Scope) bool { return slices.Contains(AllScopes, s) }

// APIKey is the admin view of a key (never the secret).
type APIKey struct {
	ID         string
	TenantID   string
	Name       string
	Prefix     string
	Scopes     []Scope
	AllowedIPs []netip.Prefix
	Live       bool
	LastUsedAt time.Time
	ExpiresAt  time.Time
	RevokedAt  time.Time
	CreatedAt  time.Time
}

func randomBase32(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = keyAlphabet[int(b[i])%len(keyAlphabet)] // 256 % 32 == 0: unbiased
	}
	return string(b), nil
}

func hashKey(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// ParseAllowedIPs parses IPs and CIDRs; single IPs become /32 (/128)
// prefixes. It returns the index of the first invalid entry.
func ParseAllowedIPs(in []string) ([]netip.Prefix, int, error) {
	out := make([]netip.Prefix, 0, len(in))
	for i, s := range in {
		s = strings.TrimSpace(s)
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(s)
		if err != nil {
			return nil, i, fmt.Errorf("%w: allowed ip %d", ErrInvalidInput, i)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, -1, nil
}

func prefixStrings(ps []netip.Prefix) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.String()
	}
	return out
}

const keyCols = `id, tenant_id, name, prefix, scopes, allowed_ips, live, last_used_at, expires_at, revoked_at, created_at`

func scanKey(row pgx.Row) (APIKey, error) {
	var k APIKey
	var id, tid uuid.UUID
	var scopes, ips []string
	var lastUsed, expires, revoked *time.Time
	if err := row.Scan(&id, &tid, &k.Name, &k.Prefix, &scopes, &ips, &k.Live, &lastUsed, &expires, &revoked, &k.CreatedAt); err != nil {
		if db.IsNotFound(err) {
			return APIKey{}, ErrAPIKeyNotFound
		}
		return APIKey{}, err
	}
	k.ID, k.TenantID = id.String(), tid.String()
	for _, s := range scopes {
		k.Scopes = append(k.Scopes, Scope(s))
	}
	for _, s := range ips {
		if p, err := netip.ParsePrefix(s); err == nil {
			k.AllowedIPs = append(k.AllowedIPs, p)
		}
	}
	if lastUsed != nil {
		k.LastUsedAt = lastUsed.UTC()
	}
	if expires != nil {
		k.ExpiresAt = expires.UTC()
	}
	if revoked != nil {
		k.RevokedAt = revoked.UTC()
	}
	k.CreatedAt = k.CreatedAt.UTC()
	return k, nil
}

// ListAPIKeys returns the tenant's keys, newest first.
func (s *Service) ListAPIKeys(ctx context.Context, q db.Querier, tenantID string) ([]APIKey, error) {
	if _, err := s.GetRecord(ctx, q, tenantID); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT `+keyCols+` FROM api_keys WHERE tenant_id = $1 ORDER BY id DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (APIKey, error) { return scanKey(r) })
}

// APIKeyInput is a new key.
type APIKeyInput struct {
	Name       string
	Scopes     []Scope
	AllowedIPs []netip.Prefix
	Live       bool
	ExpiresAt  time.Time // zero = never
	CreatedBy  string
}

// CreateAPIKey issues a key; the returned secret is the full key, shown
// once.
func (s *Service) CreateAPIKey(ctx context.Context, tenantID string, in APIKeyInput) (APIKey, string, error) {
	for _, sc := range in.Scopes {
		if !ValidScope(sc) {
			return APIKey{}, "", fmt.Errorf("%w: scope %q", ErrInvalidInput, sc)
		}
	}
	lookup, err := randomBase32(lookupLen)
	if err != nil {
		return APIKey{}, "", err
	}
	secret, err := randomBase32(secretLen)
	if err != nil {
		return APIKey{}, "", err
	}
	pfx := TestPrefix
	if in.Live {
		pfx = LivePrefix
	}
	raw := pfx + lookup + secret
	now := s.now()
	var out APIKey
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		t, err := s.lockRecord(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		id := ids.New()
		var expires any
		if !in.ExpiresAt.IsZero() {
			expires = in.ExpiresAt.UTC()
		}
		if _, err := tx.Exec(ctx, `INSERT INTO api_keys (id, tenant_id, name, prefix, secret_hash, scopes, allowed_ips, live,
				expires_at, created_by, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $11)`,
			id, t.ID, strings.TrimSpace(in.Name), pfx+lookup, hashKey(raw), scopeStrings(in.Scopes), prefixStrings(in.AllowedIPs),
			in.Live, expires, nullUUID(in.CreatedBy), now); err != nil {
			return err
		}
		if out, err = scanKey(tx.QueryRow(ctx, `SELECT `+keyCols+` FROM api_keys WHERE id = $1`, id)); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "api_key.create", EntityType: "api_key", EntityID: out.ID, After: out})
	})
	if err != nil {
		return APIKey{}, "", err
	}
	return out, raw, nil
}

// APIKeyPatch updates a key; nil fields are unchanged.
type APIKeyPatch struct {
	Name       *string
	Scopes     []Scope        // nil = unchanged
	AllowedIPs []netip.Prefix // nil = unchanged; empty = any IP
	ExpiresAt  Optional[time.Time]
}

// UpdateAPIKey edits a key (ErrAPIKeyRevoked for a revoked key).
func (s *Service) UpdateAPIKey(ctx context.Context, id string, p APIKeyPatch) (APIKey, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return APIKey{}, ErrAPIKeyNotFound
	}
	for _, sc := range p.Scopes {
		if !ValidScope(sc) {
			return APIKey{}, fmt.Errorf("%w: scope %q", ErrInvalidInput, sc)
		}
	}
	now := s.now()
	var out APIKey
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		before, err := scanKey(tx.QueryRow(ctx, `SELECT `+keyCols+` FROM api_keys WHERE id = $1 FOR UPDATE`, uid))
		if err != nil {
			return err
		}
		if !before.RevokedAt.IsZero() {
			return ErrAPIKeyRevoked
		}
		set := []string{"updated_at = $2"}
		args := []any{uid, now}
		add := func(col string, v any) {
			args = append(args, v)
			set = append(set, fmt.Sprintf("%s = $%d", col, len(args)))
		}
		if p.Name != nil {
			add("name", strings.TrimSpace(*p.Name))
		}
		if p.Scopes != nil {
			add("scopes", scopeStrings(p.Scopes))
		}
		if p.AllowedIPs != nil {
			add("allowed_ips", prefixStrings(p.AllowedIPs))
		}
		if p.ExpiresAt.Set {
			if p.ExpiresAt.Null {
				add("expires_at", nil)
			} else {
				add("expires_at", p.ExpiresAt.Value.UTC())
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE api_keys SET `+strings.Join(set, ", ")+` WHERE id = $1`, args...); err != nil {
			return err
		}
		if out, err = scanKey(tx.QueryRow(ctx, `SELECT `+keyCols+` FROM api_keys WHERE id = $1`, uid)); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "api_key.update", EntityType: "api_key", EntityID: id, Before: before, After: out})
	})
	return out, err
}

// RevokeAPIKey revokes a key; revoking a revoked key is a no-op.
func (s *Service) RevokeAPIKey(ctx context.Context, id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return ErrAPIKeyNotFound
	}
	now := s.now()
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		k, err := scanKey(tx.QueryRow(ctx, `SELECT `+keyCols+` FROM api_keys WHERE id = $1 FOR UPDATE`, uid))
		if err != nil {
			return err
		}
		if !k.RevokedAt.IsZero() {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE api_keys SET revoked_at = $2, updated_at = $2 WHERE id = $1`, uid, now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "api_key.revoke", EntityType: "api_key", EntityID: id,
			After: map[string]any{"revokedAt": now, "tenantId": k.TenantID, "prefix": k.Prefix}})
	})
}

// dummyKeyHash is compared against when the lookup id is unknown, so the
// work done does not depend on whether the key exists.
var dummyKeyHash = hashKey("sk_live_dummy")

// AuthenticateAPIKey implements Directory. The secret part is compared in
// constant time (hash comparison with subtle.ConstantTimeCompare); unknown,
// malformed, revoked and expired keys all return ErrInvalidAPIKey.
func (s *Service) AuthenticateAPIKey(ctx context.Context, rawKey string, clientIP netip.Addr) (APIKeyPrincipal, error) {
	got := hashKey(rawKey)
	var pfx string
	switch {
	case strings.HasPrefix(rawKey, LivePrefix):
		pfx = LivePrefix
	case strings.HasPrefix(rawKey, TestPrefix):
		pfx = TestPrefix
	}
	rest := strings.TrimPrefix(rawKey, pfx)
	if pfx == "" || len(rest) != lookupLen+secretLen {
		subtle.ConstantTimeCompare([]byte(got), []byte(dummyKeyHash))
		return APIKeyPrincipal{}, ErrInvalidAPIKey
	}
	var (
		id, tid  uuid.UUID
		want     string
		scopes   []string
		ips      []string
		live     bool
		expires  *time.Time
		revoked  *time.Time
		lastUsed *time.Time
	)
	err := s.pool.QueryRow(ctx, `SELECT id, tenant_id, secret_hash, scopes, allowed_ips, live, expires_at, revoked_at, last_used_at
		FROM api_keys WHERE prefix = $1`, pfx+rest[:lookupLen]).
		Scan(&id, &tid, &want, &scopes, &ips, &live, &expires, &revoked, &lastUsed)
	if db.IsNotFound(err) {
		subtle.ConstantTimeCompare([]byte(got), []byte(dummyKeyHash))
		return APIKeyPrincipal{}, ErrInvalidAPIKey
	}
	if err != nil {
		return APIKeyPrincipal{}, err
	}
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return APIKeyPrincipal{}, ErrInvalidAPIKey
	}
	now := s.now()
	if revoked != nil || (expires != nil && !expires.After(now)) || live != (pfx == LivePrefix) {
		return APIKeyPrincipal{}, ErrInvalidAPIKey
	}
	if len(ips) > 0 {
		ip := clientIP.Unmap()
		allowed := false
		for _, s := range ips {
			if p, err := netip.ParsePrefix(s); err == nil && p.Contains(ip) {
				allowed = true
				break
			}
		}
		if !allowed {
			return APIKeyPrincipal{}, ErrIPNotAllowed
		}
	}
	if lastUsed == nil || now.Sub(*lastUsed) > time.Minute {
		if _, err := s.pool.Exec(ctx, `UPDATE api_keys SET last_used_at = $2 WHERE id = $1`, id, now); err != nil {
			return APIKeyPrincipal{}, err
		}
	}
	p := APIKeyPrincipal{TenantID: tid.String(), KeyID: id.String(), Live: live}
	for _, sc := range scopes {
		p.Scopes = append(p.Scopes, Scope(sc))
	}
	return p, nil
}

func scopeStrings(ss []Scope) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = string(s)
	}
	return out
}
