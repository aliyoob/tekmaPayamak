// Package config loads process configuration from environment variables.
//
// Every binary (api, worker, smpp-gateway) calls Load once at startup and
// passes the result down explicitly. There is no global config.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Env is the deployment environment.
type Env string

const (
	EnvDev     Env = "dev"
	EnvTest    Env = "test"
	EnvStaging Env = "staging"
	EnvProd    Env = "prod"
)

// Defaults for the timeouts below. They are exported so tests and code that
// builds a Config by hand can fall back to the same values Load uses.
const (
	// DefaultShutdownTimeout bounds the graceful shutdown of each HTTP
	// server (draining in-flight requests).
	DefaultShutdownTimeout = 20 * time.Second
	// DefaultProviderHTTPTimeout is the per-request timeout of the HTTP
	// client used for upstream providers (PishgamRayan).
	DefaultProviderHTTPTimeout = 30 * time.Second
	// DefaultWorkerSoftStopTimeout is how long a stopping worker process
	// lets running jobs finish before cancelling their contexts. It must
	// exceed DefaultProviderHTTPTimeout so an in-flight provider submit is
	// never cut off (which would make the batch AMBIGUOUS).
	DefaultWorkerSoftStopTimeout = 45 * time.Second
)

// DefaultPishgamRayanBaseURL is the official PishgamRayan endpoint. A
// provider account that omits baseUrl uses it, and ProviderBaseURLAllowed
// always accepts it, whatever PROVIDER_BASE_URL_ALLOWLIST says.
const DefaultPishgamRayanBaseURL = "https://smsapi.pishgamrayan.com"

// Config is the union of settings used by all binaries. Fields a binary does
// not need are simply ignored by it.
type Config struct {
	// Env (TEKMA_ENV, required: dev|test|staging|prod) selects the
	// environment. There is no default: dev relaxes several protections
	// (fake provider kind, private webhook targets, non-Secure cookies), so a
	// deployment that forgot the variable must not start as dev.
	Env Env

	// DatabaseURL is a pgx connection string, e.g.
	// postgres://localhost:5432/tekma_dev?sslmode=disable
	DatabaseURL string

	// PublicAddr serves the customer-facing Public API (/v1). Must be a
	// host:port listen address (host may be empty for all interfaces).
	PublicAddr string
	// AdminAddr serves the Admin API (/admin/v1). It must never be exposed
	// to the public internet; keep it behind VPN / internal network. In
	// staging/prod a wildcard host (":8081", "0.0.0.0:8081", "[::]:8081")
	// is rejected unless AdminAllowPublic is set.
	AdminAddr string
	// AdminAllowPublic (ADMIN_ALLOW_PUBLIC=true) explicitly allows binding
	// the Admin API to all interfaces in staging/prod, e.g. inside a
	// container whose port is only published on a private network.
	AdminAllowPublic bool
	// AdminTrustedProxies (ADMIN_TRUSTED_PROXIES, comma-separated IP
	// addresses or CIDR prefixes) are the reverse proxies in front of the
	// Admin API whose X-Forwarded-For is believed (httpx.ClientIP): the
	// admin panel's Next server, which proxies /admin/v1, and the TLS proxy
	// in front of it. The client IP feeds the login throttle, sessions and
	// audit logs. Empty = the TCP peer is the client. Every listed proxy
	// must append the address it received the request from (`next start`
	// keeps a client-supplied X-Forwarded-For when it is the first hop, so
	// put a TLS proxy that appends in front of it).
	AdminTrustedProxies []netip.Prefix
	// PublicTrustedProxies (PUBLIC_TRUSTED_PROXIES) is the same for the
	// Public API (TLS terminator / load balancer); the client IP is what API
	// key IP allowlists check.
	PublicTrustedProxies []netip.Prefix
	// GatewayMetricsAddr (GATEWAY_METRICS_ADDR, optional) is where
	// cmd/smpp-gateway serves /healthz, /status and /metrics; empty = not
	// served. A host:port listen address like PublicAddr. Only the gateway
	// uses it; Load validates it in every binary because they share one
	// environment.
	GatewayMetricsAddr string

	// PortalAddr (PORTAL_ADDR, optional) serves the customer portal API
	// (/portal/v1, internal/portalapi) from cmd/api; empty = not served. A
	// host:port listen address like PublicAddr. The portal web app (Next.js,
	// portal/) proxies /portal/v1 to it at request time.
	PortalAddr string
	// PortalTrustedProxies (PORTAL_TRUSTED_PROXIES) is the same as
	// AdminTrustedProxies for the portal API: the portal's Next server and the
	// TLS proxy in front of it.
	PortalTrustedProxies []netip.Prefix
	// PortalPublicURL (PORTAL_PUBLIC_URL) is the absolute origin of the portal
	// web app as customers reach it (e.g. https://panel.tekmapayamak.ir). It
	// builds payment gateway return URLs and links in emails and SMS. Empty =
	// http://localhost:3001 in dev/test; required (https) in staging/prod when
	// PortalAddr is set.
	PortalPublicURL string
	// PaymentGateway (PAYMENT_GATEWAY) selects the online top-up gateway
	// adapter (internal/payments): "" = online top-up disabled (bank transfer
	// receipts only), "fake" = the simulator (dev/test only). Real gateways
	// (zibal, vandar) are added in sprint 6; dev and test never call them.
	PaymentGateway string
	// KYCProvider (KYC_PROVIDER) selects the identity inquiry adapter
	// (internal/kyc): "" = no automatic checks (every case goes to manual
	// review), "fake" = the scriptable simulator (dev/test only). Real
	// providers (jibit, zibal) are added in sprint 6; dev and test never call
	// them.
	KYCProvider string
	// NotifySystemTenantID (NOTIFY_SYSTEM_TENANT_ID, optional UUID) is the
	// internal customer account that system SMS (one-time codes, portal
	// alerts) are sent from, through messaging with its default service line
	// (internal/notify; plan §5). Empty = no system SMS is sent: dev and test
	// still record every system message in the dev outbox; staging and prod
	// require it when PortalAddr is set (signup and login need codes).
	NotifySystemTenantID string

	// LogLevel is one of debug|info|warn|warning|error (case-insensitive).
	LogLevel string
	// LogFormat is json|text.
	LogFormat string

	// SecretboxKeys is "kid1:base64key,kid2:base64key" (32-byte AES keys).
	SecretboxKeys string
	// SecretboxActiveKey is the kid used for new encryptions.
	SecretboxActiveKey string

	// ShutdownTimeout (SHUTDOWN_TIMEOUT) bounds the graceful drain of each
	// HTTP server. After it elapses, remaining connections are closed and
	// their request contexts cancelled. Must be > 0.
	ShutdownTimeout time.Duration

	// ProviderHTTPTimeout (PROVIDER_HTTP_TIMEOUT) is the timeout of the
	// shared HTTP client handed to provider adapters
	// (providers.FactoryDeps.HTTPClient). Adapters use that client
	// unchanged and apply a per-account timeoutSeconds only as a
	// per-request context deadline, so the effective timeout of a provider
	// call is min(timeoutSeconds, ProviderHTTPTimeout). Must be > 0.
	ProviderHTTPTimeout time.Duration

	// ProviderBaseURLAllowlist (PROVIDER_BASE_URL_ALLOWLIST, comma-separated)
	// lists the provider baseUrl values an admin may set on a provider
	// account in addition to DefaultPishgamRayanBaseURL, which is always
	// allowed. Empty (the production setting) allows only that default;
	// dev lists the session's local pishgamsim. Each entry is an absolute
	// http or https URL without user info, query or fragment. In staging
	// and prod an entry must use https and must not name a loopback,
	// private, link-local, shared (100.64.0.0/10), multicast or unspecified
	// IP address or a localhost name; DNS names are not resolved here, so
	// the egress path must still refuse internal destinations. Core checks
	// admin input with ProviderBaseURLAllowed (422 base_url_not_allowed).
	ProviderBaseURLAllowlist []string

	// WorkerSoftStopTimeout (WORKER_SOFT_STOP_TIMEOUT) is how long worker
	// processes (cmd/worker, cmd/smpp-gateway) let running jobs finish after
	// a stop signal before cancelling their contexts (River
	// Config.SoftStopTimeout). Must be greater than ProviderHTTPTimeout.
	// The process manager's stop grace period (systemd TimeoutStopSec,
	// k8s terminationGracePeriodSeconds) must be at least this value + 40s
	// (background tasks 5s + River stop grace 5s + hard stop 5s + provider
	// adapters 10s + bounded pool close 10s + margin; see internal/app).
	WorkerSoftStopTimeout time.Duration
}

// Load reads configuration from the environment and validates it.
func Load() (Config, error) {
	c := Config{
		Env:                      Env(strings.TrimSpace(os.Getenv("TEKMA_ENV"))),
		DatabaseURL:              os.Getenv("DATABASE_URL"),
		PublicAddr:               getenv("PUBLIC_ADDR", ":8080"),
		AdminAddr:                getenv("ADMIN_ADDR", "127.0.0.1:8081"),
		GatewayMetricsAddr:       os.Getenv("GATEWAY_METRICS_ADDR"),
		PortalAddr:               os.Getenv("PORTAL_ADDR"),
		PortalPublicURL:          strings.TrimRight(strings.TrimSpace(os.Getenv("PORTAL_PUBLIC_URL")), "/"),
		PaymentGateway:           strings.TrimSpace(os.Getenv("PAYMENT_GATEWAY")),
		KYCProvider:              strings.TrimSpace(os.Getenv("KYC_PROVIDER")),
		NotifySystemTenantID:     strings.TrimSpace(os.Getenv("NOTIFY_SYSTEM_TENANT_ID")),
		LogLevel:                 getenv("LOG_LEVEL", "info"),
		LogFormat:                getenv("LOG_FORMAT", "json"),
		SecretboxKeys:            os.Getenv("SECRETBOX_KEYS"),
		SecretboxActiveKey:       os.Getenv("SECRETBOX_ACTIVE_KEY"),
		ProviderBaseURLAllowlist: listEnv("PROVIDER_BASE_URL_ALLOWLIST"),
	}

	var errs []error
	var err error
	if c.AdminAllowPublic, err = boolEnv("ADMIN_ALLOW_PUBLIC", false); err != nil {
		errs = append(errs, err)
	}
	if c.AdminTrustedProxies, err = prefixListEnv("ADMIN_TRUSTED_PROXIES"); err != nil {
		errs = append(errs, err)
	}
	if c.PublicTrustedProxies, err = prefixListEnv("PUBLIC_TRUSTED_PROXIES"); err != nil {
		errs = append(errs, err)
	}
	if c.PortalTrustedProxies, err = prefixListEnv("PORTAL_TRUSTED_PROXIES"); err != nil {
		errs = append(errs, err)
	}
	if c.ShutdownTimeout, err = durationEnv("SHUTDOWN_TIMEOUT", DefaultShutdownTimeout); err != nil {
		errs = append(errs, err)
	}
	if c.ProviderHTTPTimeout, err = durationEnv("PROVIDER_HTTP_TIMEOUT", DefaultProviderHTTPTimeout); err != nil {
		errs = append(errs, err)
	}
	if c.WorkerSoftStopTimeout, err = durationEnv("WORKER_SOFT_STOP_TIMEOUT", DefaultWorkerSoftStopTimeout); err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return c, c.Validate()
}

// Validate reports every invalid setting at once. Load calls it; code that
// builds a Config by hand (tests) may call it too.
func (c Config) Validate() error {
	var errs []error
	switch c.Env {
	case EnvDev, EnvTest, EnvStaging, EnvProd:
	case "":
		errs = append(errs, errors.New("TEKMA_ENV is required (dev|test|staging|prod); it has no default so a deployment never starts with development relaxations by accident"))
	default:
		errs = append(errs, fmt.Errorf("TEKMA_ENV: unknown value %q (want dev|test|staging|prod)", c.Env))
	}
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if c.SecretboxKeys == "" || c.SecretboxActiveKey == "" {
		errs = append(errs, errors.New("SECRETBOX_KEYS and SECRETBOX_ACTIVE_KEY are required"))
	}
	// Keep in sync with logx.parseLevel.
	switch strings.ToLower(c.LogLevel) {
	case "debug", "info", "warn", "warning", "error":
	default:
		errs = append(errs, fmt.Errorf("LOG_LEVEL: unknown value %q (want debug|info|warn|error)", c.LogLevel))
	}
	switch strings.ToLower(c.LogFormat) {
	case "json", "text":
	default:
		errs = append(errs, fmt.Errorf("LOG_FORMAT: unknown value %q", c.LogFormat))
	}
	if _, err := listenHost("PUBLIC_ADDR", c.PublicAddr); err != nil {
		errs = append(errs, err)
	}
	if host, err := listenHost("ADMIN_ADDR", c.AdminAddr); err != nil {
		errs = append(errs, err)
	} else if c.IsProdLike() && isWildcardHost(host) && !c.AdminAllowPublic {
		errs = append(errs, fmt.Errorf("ADMIN_ADDR: %q listens on all interfaces in %s; bind a private address or set ADMIN_ALLOW_PUBLIC=true", c.AdminAddr, c.Env))
	}
	if c.GatewayMetricsAddr != "" {
		if _, err := listenHost("GATEWAY_METRICS_ADDR", c.GatewayMetricsAddr); err != nil {
			errs = append(errs, err)
		}
	}
	if c.PortalAddr != "" {
		if _, err := listenHost("PORTAL_ADDR", c.PortalAddr); err != nil {
			errs = append(errs, err)
		}
	}
	if c.PortalPublicURL != "" {
		u, err := url.Parse(c.PortalPublicURL)
		switch {
		case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/"):
			errs = append(errs, fmt.Errorf("PORTAL_PUBLIC_URL: %q is not an absolute http(s) origin", c.PortalPublicURL))
		case c.IsProdLike() && u.Scheme != "https":
			errs = append(errs, fmt.Errorf("PORTAL_PUBLIC_URL: must use https in %s", c.Env))
		}
	} else if c.IsProdLike() && c.PortalAddr != "" {
		errs = append(errs, fmt.Errorf("PORTAL_PUBLIC_URL is required in %s when PORTAL_ADDR is set", c.Env))
	}
	for _, v := range []struct{ name, value string }{{"PAYMENT_GATEWAY", c.PaymentGateway}, {"KYC_PROVIDER", c.KYCProvider}} {
		switch v.value {
		case "":
		case "fake":
			if c.IsProdLike() {
				errs = append(errs, fmt.Errorf("%s: the fake simulator is refused in %s", v.name, c.Env))
			}
		default:
			errs = append(errs, fmt.Errorf("%s: unknown value %q (want empty or fake; real adapters are not built yet)", v.name, v.value))
		}
	}
	if c.NotifySystemTenantID != "" {
		if !isUUID(c.NotifySystemTenantID) {
			errs = append(errs, fmt.Errorf("NOTIFY_SYSTEM_TENANT_ID: %q is not a UUID", c.NotifySystemTenantID))
		}
	} else if c.IsProdLike() && c.PortalAddr != "" {
		errs = append(errs, fmt.Errorf("NOTIFY_SYSTEM_TENANT_ID is required in %s when PORTAL_ADDR is set (portal one-time codes are sent from it)", c.Env))
	}
	if c.ShutdownTimeout <= 0 {
		errs = append(errs, fmt.Errorf("SHUTDOWN_TIMEOUT: must be > 0, got %s", c.ShutdownTimeout))
	}
	if c.ProviderHTTPTimeout <= 0 {
		errs = append(errs, fmt.Errorf("PROVIDER_HTTP_TIMEOUT: must be > 0, got %s", c.ProviderHTTPTimeout))
	}
	if c.WorkerSoftStopTimeout <= c.ProviderHTTPTimeout {
		errs = append(errs, fmt.Errorf("WORKER_SOFT_STOP_TIMEOUT (%s) must be greater than PROVIDER_HTTP_TIMEOUT (%s) so in-flight provider calls finish before jobs are cancelled",
			c.WorkerSoftStopTimeout, c.ProviderHTTPTimeout))
	}
	for i, raw := range c.ProviderBaseURLAllowlist {
		if err := checkAllowlistEntry(raw, c.IsProdLike()); err != nil {
			errs = append(errs, fmt.Errorf("PROVIDER_BASE_URL_ALLOWLIST entry %d: %w", i+1, err))
		}
	}
	return errors.Join(errs...)
}

// ProviderBaseURLAllowed reports whether an admin may set raw as a provider
// account's baseUrl: it must equal DefaultPishgamRayanBaseURL or an entry
// of ProviderBaseURLAllowlist once both are normalized (scheme and host
// lower-cased, the scheme's default port and trailing slashes dropped).
// A value that is not an absolute http(s) URL, or that carries user info,
// a query or a fragment, is never allowed.
func (c Config) ProviderBaseURLAllowed(raw string) bool {
	want, err := normalizeBaseURL(raw)
	if err != nil {
		return false
	}
	for _, entry := range append([]string{DefaultPishgamRayanBaseURL}, c.ProviderBaseURLAllowlist...) {
		if got, err := normalizeBaseURL(entry); err == nil && got.String() == want.String() {
			return true
		}
	}
	return false
}

// checkAllowlistEntry validates one PROVIDER_BASE_URL_ALLOWLIST entry. Its
// errors never contain user info.
func checkAllowlistEntry(raw string, prodLike bool) error {
	u, err := normalizeBaseURL(raw)
	if err != nil {
		return err
	}
	if !prodLike {
		return nil
	}
	if u.Scheme != "https" {
		return fmt.Errorf("%s: staging and prod require https", u)
	}
	if isInternalHost(u.Hostname()) {
		return fmt.Errorf("%s: staging and prod reject loopback, private and other internal hosts", u)
	}
	return nil
}

// normalizeBaseURL parses an absolute http(s) base URL and returns it in
// canonical form: scheme and host lower-cased, the scheme's default port
// and trailing slashes of the path removed. User info, a query (even an
// empty "?"), a fragment and an invalid port are errors.
func normalizeBaseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, errors.New("not a valid URL")
	}
	if u.User != nil {
		return nil, errors.New("must not contain user info")
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || u.Hostname() == "" {
		return nil, fmt.Errorf("%s: want an absolute http or https URL with a host", u)
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, fmt.Errorf("%s: must not contain a query or fragment", u)
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("%s: invalid port", u)
		}
	}
	if (u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80") {
		port = ""
	}
	switch {
	case port != "":
		u.Host = net.JoinHostPort(host, port)
	case strings.Contains(host, ":"): // IPv6 literal
		u.Host = "[" + host + "]"
	default:
		u.Host = host
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u, nil
}

// sharedAddressSpace is 100.64.0.0/10 (RFC 6598, carrier-grade NAT).
var sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10")

// isInternalHost reports whether host is a localhost name or an IP literal
// that is not a public unicast address. DNS names are not resolved.
func isInternalHost(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(host), ".")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	addr, err := netip.ParseAddr(h)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsUnspecified() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsInterfaceLocalMulticast() || addr.IsMulticast() ||
		sharedAddressSpace.Contains(addr)
}

// PortalOrigin is PortalPublicURL, or http://localhost:3001 (the portal's
// next dev port) when it is unset.
func (c Config) PortalOrigin() string {
	if c.PortalPublicURL != "" {
		return c.PortalPublicURL
	}
	return "http://localhost:3001"
}

// IsProdLike reports whether the environment handles real traffic.
func (c Config) IsProdLike() bool { return c.Env == EnvProd || c.Env == EnvStaging }

// isUUID reports whether s is a UUID in its canonical 36-character form.
func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
				return false
			}
		}
	}
	return true
}

// listenHost validates a host:port listen address and returns its host.
func listenHost(key, addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("%s: invalid listen address %q: %w", key, addr, err)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
		return "", fmt.Errorf("%s: invalid port in %q", key, addr)
	}
	return host, nil
}

// isWildcardHost reports whether a listen host binds every interface.
func isWildcardHost(host string) bool {
	if host == "" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsUnspecified()
}

func getenv(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

// listEnv splits a comma-separated variable, trimming spaces and dropping
// empty items. Unset or empty gives nil.
func listEnv(key string) []string {
	var out []string
	for item := range strings.SplitSeq(os.Getenv(key), ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// prefixListEnv parses a comma-separated list of IP addresses ("10.0.0.5",
// "::1") and CIDR prefixes ("10.0.0.0/8"); an address is a single-address
// prefix. Unset or empty gives nil.
func prefixListEnv(key string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, item := range listEnv(key) {
		p, err := parsePrefix(item)
		if err != nil {
			return nil, fmt.Errorf("%s: %q is not an IP address or CIDR prefix", key, item)
		}
		out = append(out, p)
	}
	return out, nil
}

func parsePrefix(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, err
		}
		if p.Addr().Is4In6() {
			p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
		}
		return p.Masked(), nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), nil
}

func boolEnv(key string, def bool) (bool, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s: invalid boolean %q", key, v)
	}
	return b, nil
}

// durationEnv parses a Go duration ("45s", "1m30s") or bare seconds ("45").
// Range checks (> 0) happen in Validate so every problem is reported.
func durationEnv(key string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	if d, err := time.ParseDuration(v); err == nil {
		return d, nil
	}
	// Allow bare seconds for convenience.
	if n, err := strconv.Atoi(v); err == nil {
		return time.Duration(n) * time.Second, nil
	}
	return 0, fmt.Errorf("%s: invalid duration %q", key, v)
}
