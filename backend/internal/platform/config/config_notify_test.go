package config

import (
	"strings"
	"testing"
)

func TestValidateNotifySystemTenant(t *testing.T) {
	const id = "0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	prod := func(c *Config) {
		c.Env = EnvProd
		c.AdminAddr = "10.0.0.5:8081"
		c.PortalAddr = "10.0.0.5:8087"
		c.PortalPublicURL = "https://panel.example.ir"
	}
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{"unset in dev", func(*Config) {}, ""},
		{"valid uuid", func(c *Config) { c.NotifySystemTenantID = id }, ""},
		{"upper-case uuid", func(c *Config) { c.NotifySystemTenantID = strings.ToUpper(id) }, ""},
		{"not a uuid", func(c *Config) { c.NotifySystemTenantID = "tenant-1" }, "NOTIFY_SYSTEM_TENANT_ID"},
		{"uuid without dashes", func(c *Config) { c.NotifySystemTenantID = strings.ReplaceAll(id, "-", "") }, "NOTIFY_SYSTEM_TENANT_ID"},
		{"required in prod with the portal", prod, "NOTIFY_SYSTEM_TENANT_ID is required"},
		{"set in prod with the portal", func(c *Config) { prod(c); c.NotifySystemTenantID = id }, ""},
		{"prod without the portal", func(c *Config) { prod(c); c.PortalAddr = "" }, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := validConfig()
			tt.mutate(&c)
			err := c.Validate()
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}
