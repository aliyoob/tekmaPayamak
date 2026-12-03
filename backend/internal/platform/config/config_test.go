package config

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func validConfig() Config {
	return Config{
		Env:                   EnvDev,
		DatabaseURL:           "postgres://localhost:5432/x",
		PublicAddr:            ":8080",
		AdminAddr:             "127.0.0.1:8081",
		LogLevel:              "info",
		LogFormat:             "json",
		SecretboxKeys:         "k1:AAAA",
		SecretboxActiveKey:    "k1",
		ShutdownTimeout:       DefaultShutdownTimeout,
		ProviderHTTPTimeout:   DefaultProviderHTTPTimeout,
		WorkerSoftStopTimeout: DefaultWorkerSoftStopTimeout,
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string // substring; "" means valid
	}{
		{"defaults are valid", func(*Config) {}, ""},
		{"unknown env", func(c *Config) { c.Env = "qa" }, "TEKMA_ENV"},
		{"missing env", func(c *Config) { c.Env = "" }, "TEKMA_ENV is required"},
		{"missing database url", func(c *Config) { c.DatabaseURL = "" }, "DATABASE_URL"},
		{"missing secretbox", func(c *Config) { c.SecretboxActiveKey = "" }, "SECRETBOX_KEYS"},
		{"log level warn", func(c *Config) { c.LogLevel = "WARN" }, ""},
		{"log level warning", func(c *Config) { c.LogLevel = "warning" }, ""},
		{"log level typo", func(c *Config) { c.LogLevel = "warnn" }, "LOG_LEVEL"},
		{"log format typo", func(c *Config) { c.LogFormat = "xml" }, "LOG_FORMAT"},
		{"zero shutdown timeout", func(c *Config) { c.ShutdownTimeout = 0 }, "SHUTDOWN_TIMEOUT"},
		{"negative shutdown timeout", func(c *Config) { c.ShutdownTimeout = -5 * time.Second }, "SHUTDOWN_TIMEOUT"},
		{"zero provider timeout", func(c *Config) { c.ProviderHTTPTimeout = 0 }, "PROVIDER_HTTP_TIMEOUT"},
		{"soft stop equal to provider timeout", func(c *Config) { c.WorkerSoftStopTimeout = c.ProviderHTTPTimeout }, "WORKER_SOFT_STOP_TIMEOUT"},
		{"soft stop below provider timeout", func(c *Config) { c.WorkerSoftStopTimeout = 10 * time.Second }, "WORKER_SOFT_STOP_TIMEOUT"},
		{"admin addr without port", func(c *Config) { c.AdminAddr = "127.0.0.1" }, "ADMIN_ADDR"},
		{"admin addr bad port", func(c *Config) { c.AdminAddr = "127.0.0.1:http" }, "ADMIN_ADDR"},
		{"public addr garbage", func(c *Config) { c.PublicAddr = "nope" }, "PUBLIC_ADDR"},
		{"wildcard admin allowed in dev", func(c *Config) { c.AdminAddr = ":8081" }, ""},
		{"wildcard admin rejected in prod", func(c *Config) { c.Env = EnvProd; c.AdminAddr = ":8081" }, "ADMIN_ADDR"},
		{"ipv4 any admin rejected in staging", func(c *Config) { c.Env = EnvStaging; c.AdminAddr = "0.0.0.0:8081" }, "ADMIN_ADDR"},
		{"ipv6 any admin rejected in prod", func(c *Config) { c.Env = EnvProd; c.AdminAddr = "[::]:8081" }, "ADMIN_ADDR"},
		{"wildcard admin with explicit opt-in", func(c *Config) { c.Env = EnvProd; c.AdminAddr = ":8081"; c.AdminAllowPublic = true }, ""},
		{"private admin in prod", func(c *Config) { c.Env = EnvProd; c.AdminAddr = "10.0.0.5:8081" }, ""},
		{"wildcard public in prod is fine", func(c *Config) { c.Env = EnvProd; c.PublicAddr = ":8080" }, ""},
		{"gateway metrics off", func(c *Config) { c.GatewayMetricsAddr = "" }, ""},
		{"gateway metrics addr", func(c *Config) { c.GatewayMetricsAddr = "127.0.0.1:8483" }, ""},
		{"gateway metrics without port", func(c *Config) { c.GatewayMetricsAddr = "127.0.0.1" }, "GATEWAY_METRICS_ADDR"},
		{"gateway metrics bad port", func(c *Config) { c.GatewayMetricsAddr = "127.0.0.1:99999" }, "GATEWAY_METRICS_ADDR"},
		{"portal addr", func(c *Config) { c.PortalAddr = "127.0.0.1:8587" }, ""},
		{"portal addr garbage", func(c *Config) { c.PortalAddr = "nope" }, "PORTAL_ADDR"},
		{"portal url with path", func(c *Config) { c.PortalPublicURL = "http://localhost:3001/app" }, "PORTAL_PUBLIC_URL"},
		{"portal url http in prod", func(c *Config) { c.Env = EnvProd; c.PortalPublicURL = "http://panel.example" }, "PORTAL_PUBLIC_URL"},
		{"portal url required in prod", func(c *Config) { c.Env = EnvProd; c.PortalAddr = "10.0.0.5:8587" }, "PORTAL_PUBLIC_URL is required"},
		{"portal in prod", func(c *Config) {
			c.Env = EnvProd
			c.PortalAddr = "10.0.0.5:8587"
			c.PortalPublicURL = "https://panel.example"
			c.NotifySystemTenantID = "01a238c1-a2f2-722a-8ba4-7d9f4a70029e"
		}, ""},
		{"fakes in dev", func(c *Config) { c.PaymentGateway, c.KYCProvider = "fake", "fake" }, ""},
		{"fake gateway refused in prod", func(c *Config) { c.Env = EnvProd; c.PaymentGateway = "fake" }, "PAYMENT_GATEWAY"},
		{"fake kyc refused in staging", func(c *Config) { c.Env = EnvStaging; c.KYCProvider = "fake" }, "KYC_PROVIDER"},
		{"unknown gateway", func(c *Config) { c.PaymentGateway = "zarinpal" }, "PAYMENT_GATEWAY"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := validConfig()
			tt.mutate(&c)
			err := c.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Validate() = %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoad(t *testing.T) {
	base := map[string]string{
		"TEKMA_ENV":            "dev",
		"DATABASE_URL":         "postgres://localhost:5432/x",
		"SECRETBOX_KEYS":       "k1:AAAA",
		"SECRETBOX_ACTIVE_KEY": "k1",
		// Clear anything inherited from the developer's shell.
		"PUBLIC_ADDR":                 "",
		"ADMIN_ADDR":                  "",
		"ADMIN_ALLOW_PUBLIC":          "",
		"GATEWAY_METRICS_ADDR":        "",
		"LOG_LEVEL":                   "",
		"LOG_FORMAT":                  "",
		"SHUTDOWN_TIMEOUT":            "",
		"PROVIDER_HTTP_TIMEOUT":       "",
		"WORKER_SOFT_STOP_TIMEOUT":    "",
		"PROVIDER_BASE_URL_ALLOWLIST": "",
		"ADMIN_TRUSTED_PROXIES":       "",
		"PORTAL_ADDR":                 "",
		"PORTAL_TRUSTED_PROXIES":      "",
		"PORTAL_PUBLIC_URL":           "",
		"PAYMENT_GATEWAY":             "",
		"KYC_PROVIDER":                "",
		"NOTIFY_SYSTEM_TENANT_ID":     "",
		"PUBLIC_TRUSTED_PROXIES":      "",
	}
	tests := []struct {
		name    string
		env     map[string]string
		check   func(t *testing.T, c Config)
		wantErr string
	}{
		{
			name: "defaults",
			check: func(t *testing.T, c Config) {
				if c.ShutdownTimeout != DefaultShutdownTimeout || c.ProviderHTTPTimeout != DefaultProviderHTTPTimeout ||
					c.WorkerSoftStopTimeout != DefaultWorkerSoftStopTimeout {
					t.Fatalf("timeouts = %s/%s/%s", c.ShutdownTimeout, c.ProviderHTTPTimeout, c.WorkerSoftStopTimeout)
				}
				if c.AdminAddr != "127.0.0.1:8081" || c.AdminAllowPublic {
					t.Fatalf("admin = %q allowPublic=%v", c.AdminAddr, c.AdminAllowPublic)
				}
				if c.ProviderBaseURLAllowlist != nil {
					t.Fatalf("allowlist = %q, want nil", c.ProviderBaseURLAllowlist)
				}
			},
		},
		{
			name: "allowlist is split, trimmed and empty items dropped",
			env:  map[string]string{"PROVIDER_BASE_URL_ALLOWLIST": " http://127.0.0.1:8484 ,, http://localhost:8284/ "},
			check: func(t *testing.T, c Config) {
				want := []string{"http://127.0.0.1:8484", "http://localhost:8284/"}
				if !slices.Equal(c.ProviderBaseURLAllowlist, want) {
					t.Fatalf("allowlist = %q, want %q", c.ProviderBaseURLAllowlist, want)
				}
			},
		},
		{
			name:    "plain http allowlist entry rejected in prod",
			env:     map[string]string{"TEKMA_ENV": "prod", "PROVIDER_BASE_URL_ALLOWLIST": "http://sms.example.ir"},
			wantErr: "PROVIDER_BASE_URL_ALLOWLIST entry 1",
		},
		{
			name: "bare seconds and go durations",
			env:  map[string]string{"SHUTDOWN_TIMEOUT": "7", "PROVIDER_HTTP_TIMEOUT": "20s", "WORKER_SOFT_STOP_TIMEOUT": "1m"},
			check: func(t *testing.T, c Config) {
				if c.ShutdownTimeout != 7*time.Second || c.ProviderHTTPTimeout != 20*time.Second || c.WorkerSoftStopTimeout != time.Minute {
					t.Fatalf("timeouts = %s/%s/%s", c.ShutdownTimeout, c.ProviderHTTPTimeout, c.WorkerSoftStopTimeout)
				}
			},
		},
		{name: "negative bare seconds rejected", env: map[string]string{"SHUTDOWN_TIMEOUT": "-5"}, wantErr: "SHUTDOWN_TIMEOUT"},
		{name: "zero rejected", env: map[string]string{"SHUTDOWN_TIMEOUT": "0"}, wantErr: "SHUTDOWN_TIMEOUT"},
		{name: "unparseable duration", env: map[string]string{"PROVIDER_HTTP_TIMEOUT": "soon"}, wantErr: "PROVIDER_HTTP_TIMEOUT"},
		{name: "bad bool", env: map[string]string{"ADMIN_ALLOW_PUBLIC": "maybe"}, wantErr: "ADMIN_ALLOW_PUBLIC"},
		{name: "unset env is refused", env: map[string]string{"TEKMA_ENV": ""}, wantErr: "TEKMA_ENV is required"},
		{
			name: "trusted proxies",
			env:  map[string]string{"ADMIN_TRUSTED_PROXIES": " 10.0.0.5, 192.168.0.0/16 ,::1", "PUBLIC_TRUSTED_PROXIES": "::ffff:10.1.0.0/112"},
			check: func(t *testing.T, c Config) {
				var got []string
				for _, p := range c.AdminTrustedProxies {
					got = append(got, p.String())
				}
				if want := []string{"10.0.0.5/32", "192.168.0.0/16", "::1/128"}; !slices.Equal(got, want) {
					t.Fatalf("AdminTrustedProxies = %q, want %q", got, want)
				}
				if len(c.PublicTrustedProxies) != 1 || c.PublicTrustedProxies[0].String() != "10.1.0.0/16" {
					t.Fatalf("PublicTrustedProxies = %v", c.PublicTrustedProxies)
				}
			},
		},
		{name: "bad trusted proxy", env: map[string]string{"ADMIN_TRUSTED_PROXIES": "next.internal"}, wantErr: "ADMIN_TRUSTED_PROXIES"},
		{
			name: "gateway metrics addr",
			env:  map[string]string{"GATEWAY_METRICS_ADDR": "127.0.0.1:8483"},
			check: func(t *testing.T, c Config) {
				if c.GatewayMetricsAddr != "127.0.0.1:8483" {
					t.Fatalf("GatewayMetricsAddr = %q", c.GatewayMetricsAddr)
				}
			},
		},
		{name: "bad gateway metrics addr", env: map[string]string{"GATEWAY_METRICS_ADDR": "8483"}, wantErr: "GATEWAY_METRICS_ADDR"},
		{
			name: "admin public opt-in",
			env:  map[string]string{"TEKMA_ENV": "prod", "ADMIN_ADDR": "0.0.0.0:8081", "ADMIN_ALLOW_PUBLIC": "true"},
			check: func(t *testing.T, c Config) {
				if !c.AdminAllowPublic {
					t.Fatal("AdminAllowPublic = false")
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range base {
				t.Setenv(k, v)
			}
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			c, err := Load()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load() err = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() = %v", err)
			}
			tt.check(t, c)
		})
	}
}

func TestValidateProviderBaseURLAllowlist(t *testing.T) {
	tests := []struct {
		name    string
		env     Env
		list    []string
		wantErr string // substring; "" means valid
	}{
		{"empty list in prod", EnvProd, nil, ""},
		{"local simulator in dev", EnvDev, []string{"http://127.0.0.1:8484"}, ""},
		{"localhost in test", EnvTest, []string{"http://localhost:8284/"}, ""},
		{"public https in prod", EnvProd, []string{"https://sms.example.ir/api", "https://203.0.113.10:8443"}, ""},
		{"official endpoint listed in staging", EnvStaging, []string{DefaultPishgamRayanBaseURL}, ""},
		{"http in prod", EnvProd, []string{"http://sms.example.ir"}, "https"},
		{"http in staging", EnvStaging, []string{"https://ok.example.ir", "http://sms.example.ir"}, "entry 2"},
		{"ipv4 loopback in prod", EnvProd, []string{"https://127.0.0.1:8484"}, "internal"},
		{"ipv6 loopback in prod", EnvProd, []string{"https://[::1]:8443"}, "internal"},
		{"localhost in prod", EnvProd, []string{"https://localhost"}, "internal"},
		{"localhost subdomain in staging", EnvStaging, []string{"https://api.localhost."}, "internal"},
		{"private 10/8 in staging", EnvStaging, []string{"https://10.1.2.3"}, "internal"},
		{"private 192.168/16 in prod", EnvProd, []string{"https://192.168.1.10"}, "internal"},
		{"ipv4-mapped private in prod", EnvProd, []string{"https://[::ffff:172.16.0.1]"}, "internal"},
		{"ipv6 unique local in prod", EnvProd, []string{"https://[fd00::1]"}, "internal"},
		{"cloud metadata link-local in prod", EnvProd, []string{"https://169.254.169.254"}, "internal"},
		{"shared address space in prod", EnvProd, []string{"https://100.64.0.1"}, "internal"},
		{"unspecified in prod", EnvProd, []string{"https://0.0.0.0"}, "internal"},
		{"relative URL", EnvDev, []string{"/pishgam"}, "absolute"},
		{"other scheme", EnvDev, []string{"ftp://example.ir"}, "absolute"},
		{"opaque URL", EnvDev, []string{"http:example.ir"}, "absolute"},
		{"missing host", EnvDev, []string{"https://"}, "absolute"},
		{"user info", EnvDev, []string{"https://user:secret@example.ir"}, "user info"},
		{"query", EnvDev, []string{"https://example.ir/?k=v"}, "query"},
		{"empty query", EnvDev, []string{"https://example.ir?"}, "query"},
		{"fragment", EnvDev, []string{"https://example.ir#x"}, "fragment"},
		{"bad port", EnvDev, []string{"http://127.0.0.1:99999"}, "port"},
		{"unparseable", EnvDev, []string{"http://[::1"}, "not a valid URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := validConfig()
			c.Env = tt.env
			c.ProviderBaseURLAllowlist = tt.list
			err := c.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) || !strings.Contains(err.Error(), "PROVIDER_BASE_URL_ALLOWLIST") {
				t.Fatalf("Validate() = %v, want PROVIDER_BASE_URL_ALLOWLIST error containing %q", err, tt.wantErr)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatalf("Validate() leaks user info: %v", err)
			}
		})
	}
}

func TestProviderBaseURLAllowed(t *testing.T) {
	dev := validConfig()
	dev.ProviderBaseURLAllowlist = []string{"http://127.0.0.1:8484", "https://sms.example.ir/api/"}
	prod := validConfig()
	prod.Env = EnvProd
	tests := []struct {
		name string
		c    Config
		raw  string
		want bool
	}{
		{"official endpoint with empty list", prod, DefaultPishgamRayanBaseURL, true},
		{"official endpoint, trailing slash", prod, "https://smsapi.pishgamrayan.com/", true},
		{"official endpoint, upper case and default port", prod, "HTTPS://SMSAPI.PishgamRayan.com:443", true},
		{"official endpoint over http", prod, "http://smsapi.pishgamrayan.com", false},
		{"simulator not allowed in prod", prod, "http://127.0.0.1:8484", false},
		{"look-alike host", prod, "https://smsapi.pishgamrayan.com.evil.example", false},
		{"user info", prod, "https://user@smsapi.pishgamrayan.com", false},
		{"query", prod, "https://smsapi.pishgamrayan.com/?a=1", false},
		{"fragment", prod, "https://smsapi.pishgamrayan.com#a", false},
		{"other path", prod, "https://smsapi.pishgamrayan.com/other", false},
		{"empty", prod, "", false},
		{"listed simulator", dev, "http://127.0.0.1:8484/", true},
		{"listed simulator, other port", dev, "http://127.0.0.1:8485", false},
		{"listed path", dev, "https://sms.example.ir/api", true},
		{"listed host, other path", dev, "https://sms.example.ir", false},
		{"official endpoint still allowed with a list", dev, DefaultPishgamRayanBaseURL, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.c.ProviderBaseURLAllowed(tt.raw); got != tt.want {
				t.Fatalf("ProviderBaseURLAllowed(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}
