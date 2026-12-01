package dbtest

import (
	"strings"
	"testing"
)

func TestConfigs(t *testing.T) {
	tests := []struct {
		name         string
		base         string
		maxConns     string
		wantMax      int32
		wantMin      int32
		wantDatabase string
		wantErr      string
	}{
		{
			name:         "local dev url",
			base:         "postgres://localhost:5432/postgres?sslmode=disable",
			wantMax:      DefaultMaxConns,
			wantDatabase: "postgres",
		},
		{
			name:         "pool params in url are stripped and max conns capped",
			base:         "postgres://localhost:5432/postgres?sslmode=disable&pool_max_conns=50&pool_min_conns=2&pool_max_conn_lifetime=1h&pool_typo=1",
			wantMax:      DefaultMaxConns,
			wantMin:      2,
			wantDatabase: "postgres",
		},
		{
			name:         "override lowers the cap and clamps min conns",
			base:         "postgres://localhost:5432/postgres?pool_min_conns=3",
			maxConns:     "2",
			wantMax:      2,
			wantMin:      2,
			wantDatabase: "postgres",
		},
		{
			name:         "override raises the cap",
			base:         "postgres://localhost:5432/postgres",
			maxConns:     "10",
			wantMax:      10,
			wantDatabase: "postgres",
		},
		{
			name:         "keyword/value form",
			base:         "host=localhost port=5432 dbname=maint sslmode=disable pool_max_conns=9",
			wantMax:      DefaultMaxConns,
			wantDatabase: "maint",
		},
		{name: "zero override", base: "postgres://localhost/postgres", maxConns: "0", wantErr: MaxConnsEnvVar},
		{name: "non-numeric override", base: "postgres://localhost/postgres", maxConns: "four", wantErr: MaxConnsEnvVar},
		{name: "bad pool param value", base: "postgres://localhost/postgres?pool_max_conns=x", wantErr: EnvVar},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool, admin, err := configs(tt.base, tt.maxConns)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("configs() err = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("configs() = %v", err)
			}
			if pool.MaxConns != tt.wantMax || pool.MinConns != tt.wantMin {
				t.Fatalf("pool MaxConns/MinConns = %d/%d, want %d/%d", pool.MaxConns, pool.MinConns, tt.wantMax, tt.wantMin)
			}
			if pool.MinIdleConns > pool.MaxConns {
				t.Fatalf("MinIdleConns %d > MaxConns %d", pool.MinIdleConns, pool.MaxConns)
			}
			for what, params := range map[string]map[string]string{"admin": admin.RuntimeParams, "pool": pool.ConnConfig.RuntimeParams} {
				for k := range params {
					if strings.HasPrefix(k, "pool_") {
						t.Fatalf("%s connection still sends %s to the server", what, k)
					}
				}
			}
			if admin.Database != tt.wantDatabase {
				t.Fatalf("admin database = %q, want %q", admin.Database, tt.wantDatabase)
			}
			// New points the pool at the test database; the admin config
			// must keep the maintenance database.
			pool.ConnConfig.Database = "tekma_t_x"
			if admin.Database != tt.wantDatabase {
				t.Fatalf("admin config shares state with the pool config")
			}
		})
	}
}
