package pishgamrayan

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/providers"
)

// Config limits and defaults (core.yaml ProviderConfigPishgamWS /
// ProviderConfigPishgamSmart).
const (
	DefaultTimeoutSeconds = 30
	MinTimeoutSeconds     = 1
	MaxTimeoutSeconds     = 60
)

// Config is the provider-account config of both PishgamRayan kinds: the
// core.yaml ProviderConfigPishgamWS / ProviderConfigPishgamSmart object,
// whose keys are exactly these json tags (plus the "kind" discriminator,
// handled by providers.DecodeConfig). Unknown keys are an error. Example:
//
//	{"kind":"pishgamrayan_ws","baseUrl":"http://127.0.0.1:8284","timeoutSeconds":20}
type Config struct {
	// BaseURL (optional, default config.DefaultPishgamRayanBaseURL) is an
	// absolute http(s) URL without user info, query or fragment. Whether an
	// admin may set it is core's allowlist decision
	// (config.Config.ProviderBaseURLAllowed); the factory re-checks it
	// through Options.AllowBaseURL.
	BaseURL string `json:"baseUrl,omitempty"`
	// TimeoutSeconds (optional, 1..60, default 30) is the per-request
	// context deadline; the effective timeout is min(TimeoutSeconds,
	// PROVIDER_HTTP_TIMEOUT) because the shared HTTP client is used
	// unchanged.
	TimeoutSeconds int `json:"timeoutSeconds,omitempty"`
}

// Timeout returns TimeoutSeconds as a duration.
func (c Config) Timeout() time.Duration { return time.Duration(c.TimeoutSeconds) * time.Second }

// ParseConfig decodes and validates the config of a KindPishgamWS or
// KindPishgamSmart account, applying the core.yaml defaults. Empty input
// and JSON null mean every key at its default. It is also the kinds'
// providers.ConfigCheck.
func ParseConfig(kind providers.Kind, raw json.RawMessage) (Config, error) {
	if kind != providers.KindPishgamWS && kind != providers.KindPishgamSmart {
		return Config{}, fmt.Errorf("pishgamrayan: config: unsupported kind %q", kind)
	}
	c := Config{BaseURL: config.DefaultPishgamRayanBaseURL, TimeoutSeconds: DefaultTimeoutSeconds}
	if err := providers.DecodeConfig(raw, kind, &c); err != nil {
		return Config{}, fmt.Errorf("pishgamrayan: config: %w", err)
	}
	if c.BaseURL == "" {
		c.BaseURL = config.DefaultPishgamRayanBaseURL
	}
	if err := checkBaseURL(c.BaseURL); err != nil {
		return Config{}, fmt.Errorf("pishgamrayan: config: baseUrl: %w", err)
	}
	if c.TimeoutSeconds < MinTimeoutSeconds || c.TimeoutSeconds > MaxTimeoutSeconds {
		return Config{}, fmt.Errorf("pishgamrayan: config: timeoutSeconds must be %d..%d", MinTimeoutSeconds, MaxTimeoutSeconds)
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	return c, nil
}

// checkBaseURL accepts an absolute http(s) URL with a host and no user
// info, query or fragment. Its errors never echo the URL (it could carry
// credentials).
func checkBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("not a valid URL")
	}
	switch {
	case u.Scheme != "http" && u.Scheme != "https":
		return errors.New("scheme must be http or https")
	case u.Host == "" || u.Hostname() == "":
		return errors.New("host is missing")
	case u.User != nil:
		return errors.New("must not contain user info")
	case u.RawQuery != "" || u.ForceQuery:
		return errors.New("must not contain a query")
	case u.Fragment != "":
		return errors.New("must not contain a fragment")
	}
	return nil
}

// isOfficialEndpoint reports whether base (a checked base URL) is the real
// PishgamRayan API.
func isOfficialEndpoint(base string) bool {
	u, err := url.Parse(base)
	if err != nil {
		return false
	}
	off, _ := url.Parse(config.DefaultPishgamRayanBaseURL)
	return strings.EqualFold(u.Hostname(), off.Hostname())
}

// Options adjust Register for the environment.
type Options struct {
	// AllowBaseURL reports whether an account's baseUrl may be used, e.g.
	// config.Config.ProviderBaseURLAllowed. Core enforces the allowlist when
	// an admin saves the account; the factory checks again so a stored
	// config never sends the token to a host the server no longer allows.
	// nil allows every valid URL.
	AllowBaseURL func(baseURL string) bool
	// DenyOfficialEndpoint makes the factories refuse accounts that would
	// call the real PishgamRayan API (TEKMA_ENV dev and test: never call the
	// real API from development or tests). ParseConfig still accepts such
	// configs.
	DenyOfficialEndpoint bool
}

// Register adds KindPishgamWS and KindPishgamSmart to r, both with
// providers.PlacementAnyProcess (stateless HTTP adapters) and ParseConfig
// as their ConfigCheck.
func Register(r *providers.Registry, opts Options) {
	r.Register(providers.KindPishgamWS, providers.PlacementAnyProcess,
		func(acc providers.Account, deps providers.FactoryDeps) (providers.Adapter, error) {
			cfg, err := opts.build(acc)
			if err != nil {
				return nil, err
			}
			return NewWSAdapter(acc.ID, cfg, acc.Secret, deps), nil
		},
		providers.WithConfigCheck(func(raw json.RawMessage) error {
			_, err := ParseConfig(providers.KindPishgamWS, raw)
			return err
		}))
	r.Register(providers.KindPishgamSmart, providers.PlacementAnyProcess,
		func(acc providers.Account, deps providers.FactoryDeps) (providers.Adapter, error) {
			cfg, err := opts.build(acc)
			if err != nil {
				return nil, err
			}
			return NewSmartAdapter(acc.ID, cfg, acc.Secret, deps), nil
		},
		providers.WithConfigCheck(func(raw json.RawMessage) error {
			_, err := ParseConfig(providers.KindPishgamSmart, raw)
			return err
		}))
}

// build parses acc's config and applies the environment checks. It does no
// network I/O.
func (o Options) build(acc providers.Account) (Config, error) {
	cfg, err := ParseConfig(acc.Kind, acc.Config)
	if err != nil {
		return Config{}, err
	}
	if o.DenyOfficialEndpoint && isOfficialEndpoint(cfg.BaseURL) {
		return Config{}, errors.New("pishgamrayan: the official PishgamRayan endpoint is disabled in this environment; set baseUrl to the local pishgamsim")
	}
	if o.AllowBaseURL != nil && !o.AllowBaseURL(cfg.BaseURL) {
		return Config{}, errors.New("pishgamrayan: baseUrl is not in PROVIDER_BASE_URL_ALLOWLIST")
	}
	return cfg, nil
}

// depsOrDefaults fills the dependencies unit tests may leave nil.
func depsOrDefaults(d providers.FactoryDeps) (clock.Clock, *slog.Logger) {
	c, l := d.Clock, d.Log
	if c == nil {
		c = clock.System{}
	}
	if l == nil {
		l = slog.New(slog.DiscardHandler)
	}
	return c, l
}
