package devcore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/settings"
	"tekmapayamak/internal/tenant"
)

// API key format: "sk_live_" or "sk_test_" followed by 64 lowercase hex
// characters (32 random bytes). The first keyPrefixLen characters of that
// body are stored in clear as the lookup prefix; the whole key is stored
// only as its SHA-256.
const (
	liveKeyPrefix = "sk_live_"
	testKeyPrefix = "sk_test_"
	keyBodyLen    = 64
	keyPrefixLen  = 12
)

// Tenants implements tenant.Directory on devcore_tenants and
// devcore_api_keys. DB is used only by AuthenticateAPIKey, whose contract
// takes no querier.
type Tenants struct {
	DB db.Querier
}

var _ tenant.Directory = Tenants{}

// TenantSpec describes a tenant to create. Zero values take defaults:
// Status active, KYC verified (KYC defaults to verified whatever the
// status), limits from settings.Defaults().
type TenantSpec struct {
	Name              string
	Status            tenant.Status
	KYC               tenant.KYCStatus
	DailyMessageLimit int64
	MaxTPS            int
	PriceListID       string
	RefundUndelivered bool
}

// AllScopes returns every API key scope.
func AllScopes() []tenant.Scope {
	return []tenant.Scope{tenant.ScopeSMSSend, tenant.ScopeOTPSend, tenant.ScopeVoiceSend,
		tenant.ScopeRead, tenant.ScopeInbound, tenant.ScopeAccount}
}

// CreateTenant inserts a tenant (see TenantSpec for defaults) after
// tenant.CheckStatusChange, so an active tenant is always KYC-verified.
func (Tenants) CreateTenant(ctx context.Context, q db.Querier, spec TenantSpec) (tenant.Tenant, error) {
	def := settings.Defaults()
	t := tenant.Tenant{
		ID:                ids.NewString(),
		Name:              spec.Name,
		Status:            spec.Status,
		KYCStatus:         spec.KYC,
		DailyMessageLimit: spec.DailyMessageLimit,
		MaxTPS:            spec.MaxTPS,
		PriceListID:       spec.PriceListID,
		RefundUndelivered: spec.RefundUndelivered,
	}
	if t.Name == "" {
		t.Name = "tenant " + t.ID[:8]
	}
	if t.Status == "" {
		t.Status = tenant.StatusActive
	}
	if t.KYCStatus == "" {
		t.KYCStatus = tenant.KYCVerified
	}
	t.KYCLevel = kycLevelOf(t.KYCStatus)
	if t.DailyMessageLimit <= 0 {
		t.DailyMessageLimit = def.DefaultDailyMessageLimit
	}
	if t.MaxTPS <= 0 {
		t.MaxTPS = def.DefaultMaxTPS
	}
	if err := checkTenant(t); err != nil {
		return tenant.Tenant{}, err
	}
	_, err := q.Exec(ctx, `
		INSERT INTO devcore_tenants (id, name, status, kyc_status, daily_message_limit, max_tps, price_list_id, refund_undelivered)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		t.ID, t.Name, string(t.Status), string(t.KYCStatus), t.DailyMessageLimit, t.MaxTPS, t.PriceListID, t.RefundUndelivered)
	if err != nil {
		return tenant.Tenant{}, fmt.Errorf("devcore: create tenant: %w", err)
	}
	if err := shadowTenant(ctx, q, t.ID, t.Name); err != nil {
		return tenant.Tenant{}, err
	}
	return t, nil
}

func checkTenant(t tenant.Tenant) error {
	if !t.KYCStatus.Valid() {
		return fmt.Errorf("devcore: invalid kyc status %q", t.KYCStatus)
	}
	if t.DailyMessageLimit <= 0 || t.MaxTPS <= 0 {
		return errors.New("devcore: tenant limits must be > 0")
	}
	return tenant.CheckStatusChange(t.Status, t.KYCStatus)
}

// UpdateTenant overwrites every field of the stored tenant t.ID (after the
// same checks as CreateTenant). tenant.ErrNotFound when it does not exist.
func (Tenants) UpdateTenant(ctx context.Context, q db.Querier, t tenant.Tenant) error {
	if !validUUID(t.ID) {
		return tenant.ErrNotFound
	}
	if err := checkTenant(t); err != nil {
		return err
	}
	tag, err := q.Exec(ctx, `
		UPDATE devcore_tenants
		   SET name = $2, status = $3, kyc_status = $4, daily_message_limit = $5, max_tps = $6,
		       price_list_id = $7, refund_undelivered = $8
		 WHERE id = $1`,
		t.ID, t.Name, string(t.Status), string(t.KYCStatus), t.DailyMessageLimit, t.MaxTPS, t.PriceListID, t.RefundUndelivered)
	if err != nil {
		return fmt.Errorf("devcore: update tenant: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return tenant.ErrNotFound
	}
	return nil
}

// Get implements tenant.Directory.
func (Tenants) Get(ctx context.Context, q db.Querier, tenantID string) (tenant.Tenant, error) {
	if !validUUID(tenantID) {
		return tenant.Tenant{}, tenant.ErrNotFound
	}
	var (
		t           tenant.Tenant
		status, kyc string
	)
	err := q.QueryRow(ctx, `
		SELECT id::text, name, status, kyc_status, daily_message_limit, max_tps, price_list_id, refund_undelivered
		  FROM devcore_tenants WHERE id = $1`, tenantID).
		Scan(&t.ID, &t.Name, &status, &kyc, &t.DailyMessageLimit, &t.MaxTPS, &t.PriceListID, &t.RefundUndelivered)
	if errors.Is(err, pgx.ErrNoRows) {
		return tenant.Tenant{}, tenant.ErrNotFound
	}
	if err != nil {
		return tenant.Tenant{}, fmt.Errorf("devcore: get tenant: %w", err)
	}
	t.Status, t.KYCStatus = tenant.Status(status), tenant.KYCStatus(kyc)
	t.KYCLevel = kycLevelOf(t.KYCStatus)
	return t, nil
}

// CreateAPIKey issues a key for tenantID: "sk_live_…" when live, else
// "sk_test_…" (sandbox). allowedIPs are IPs or CIDR prefixes; empty allows
// every client. It returns the raw key (shown once; only its hash is
// stored) and the key id.
func (Tenants) CreateAPIKey(ctx context.Context, q db.Querier, tenantID string, live bool, scopes []tenant.Scope, allowedIPs []string) (raw string, keyID string, err error) {
	if !validUUID(tenantID) {
		return "", "", tenant.ErrNotFound
	}
	for _, s := range allowedIPs {
		if _, ok := parseAllowed(s); !ok {
			return "", "", fmt.Errorf("devcore: allowed ip %q is not an IP or CIDR prefix", s)
		}
	}
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", fmt.Errorf("devcore: api key entropy: %w", err)
	}
	body := hex.EncodeToString(b[:])
	raw = testKeyPrefix + body
	if live {
		raw = liveKeyPrefix + body
	}
	sum := sha256.Sum256([]byte(raw))
	sc := make([]string, len(scopes))
	for i, s := range scopes {
		sc[i] = string(s)
	}
	if allowedIPs == nil {
		allowedIPs = []string{}
	}
	keyID = ids.NewString()
	if _, err := q.Exec(ctx, `
		INSERT INTO devcore_api_keys (id, tenant_id, prefix, secret_hash, scopes, live, allowed_ips)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		keyID, tenantID, body[:keyPrefixLen], sum[:], sc, live, allowedIPs); err != nil {
		return "", "", fmt.Errorf("devcore: create api key: %w", err)
	}
	if err := shadowTenant(ctx, q, tenantID, ""); err != nil {
		return "", "", err
	}
	if err := shadowAPIKey(ctx, q, keyID, tenantID, live); err != nil {
		return "", "", err
	}
	return raw, keyID, nil
}

// RevokeAPIKey revokes keyID; later authentications fail with
// tenant.ErrInvalidAPIKey.
func (Tenants) RevokeAPIKey(ctx context.Context, q db.Querier, keyID string) error {
	if !validUUID(keyID) {
		return tenant.ErrNotFound
	}
	tag, err := q.Exec(ctx, `UPDATE devcore_api_keys SET revoked = true WHERE id = $1`, keyID)
	if err != nil {
		return fmt.Errorf("devcore: revoke api key: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return tenant.ErrNotFound
	}
	return nil
}

// dummyHash is compared against when no key matches the prefix, so an
// unknown key costs about as much as a wrong one.
var dummyHash = sha256.Sum256([]byte("devcore-unknown-key"))

// AuthenticateAPIKey implements tenant.Directory. The comparison of the
// secret is constant-time (SHA-256 of the whole key, crypto/subtle).
func (t Tenants) AuthenticateAPIKey(ctx context.Context, rawKey string, clientIP netip.Addr) (tenant.APIKeyPrincipal, error) {
	var live bool
	body, ok := strings.CutPrefix(rawKey, liveKeyPrefix)
	if ok {
		live = true
	} else if body, ok = strings.CutPrefix(rawKey, testKeyPrefix); !ok {
		return tenant.APIKeyPrincipal{}, tenant.ErrInvalidAPIKey
	}
	if len(body) != keyBodyLen {
		return tenant.APIKeyPrincipal{}, tenant.ErrInvalidAPIKey
	}
	if t.DB == nil {
		return tenant.APIKeyPrincipal{}, errors.New("devcore: Tenants.DB is nil")
	}
	var (
		p                   tenant.APIKeyPrincipal
		hash                []byte
		scopes, allowed     []string
		storedLive, revoked bool
		expires             *time.Time
	)
	err := t.DB.QueryRow(ctx, `
		SELECT id::text, tenant_id::text, secret_hash, scopes, live, allowed_ips, revoked, expires_at
		  FROM devcore_api_keys WHERE prefix = $1`, body[:keyPrefixLen]).
		Scan(&p.KeyID, &p.TenantID, &hash, &scopes, &storedLive, &allowed, &revoked, &expires)
	sum := sha256.Sum256([]byte(rawKey))
	if errors.Is(err, pgx.ErrNoRows) {
		subtle.ConstantTimeCompare(sum[:], dummyHash[:])
		return tenant.APIKeyPrincipal{}, tenant.ErrInvalidAPIKey
	}
	if err != nil {
		return tenant.APIKeyPrincipal{}, fmt.Errorf("devcore: authenticate api key: %w", err)
	}
	if subtle.ConstantTimeCompare(sum[:], hash) != 1 || storedLive != live || revoked ||
		(expires != nil && !time.Now().Before(*expires)) {
		return tenant.APIKeyPrincipal{}, tenant.ErrInvalidAPIKey
	}
	if !ipAllowed(allowed, clientIP) {
		return tenant.APIKeyPrincipal{}, tenant.ErrIPNotAllowed
	}
	p.Live = live
	p.Scopes = make([]tenant.Scope, len(scopes))
	for i, s := range scopes {
		p.Scopes[i] = tenant.Scope(s)
	}
	return p, nil
}

// parseAllowed parses one allowlist entry (IP or CIDR prefix).
func parseAllowed(s string) (netip.Prefix, bool) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		return p.Masked(), err == nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, false
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), true
}

// ipAllowed reports whether ip is in the allowlist (empty = everyone).
func ipAllowed(allowed []string, ip netip.Addr) bool {
	if len(allowed) == 0 {
		return true
	}
	ip = ip.Unmap()
	for _, s := range allowed {
		if p, ok := parseAllowed(s); ok && p.Contains(ip) {
			return true
		}
	}
	return false
}

// kycLevelOf is the KYC level of a devcore tenant: like core, a tenant
// verified by an admin is at the full level 2 (migration
// tenant_kyc_levels), which advertising lines need; others are at 0.
func kycLevelOf(k tenant.KYCStatus) int {
	if k == tenant.KYCVerified {
		return 2
	}
	return 0
}
