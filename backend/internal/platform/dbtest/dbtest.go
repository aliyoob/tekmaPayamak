// Package dbtest gives integration tests an isolated, fully migrated
// PostgreSQL database.
//
// Set TEST_DATABASE_URL to a server where the user may CREATE DATABASE
// (local dev: postgres://localhost:5432/postgres?sslmode=disable). Each
// call creates a uniquely named database, applies all migrations (goose +
// River) and drops it when the test finishes. Tests are skipped when the
// variable is unset, so `go test ./...` works without a database.
//
// Parallel sessions/branches never collide because names are random.
//
// Connections: go test runs packages in parallel and several sessions may
// run integration tests at once against one server (max_connections 100),
// so each pool New returns is capped at MaxConnsEnvVar (default
// DefaultMaxConns), overriding any pool_max_conns in TEST_DATABASE_URL.
// pgxpool-only pool_* parameters in the URL are accepted and never sent
// to the server, including on the admin connection used to create and
// drop databases.
package dbtest

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/migrate"
)

// EnvVar is the variable holding the admin connection string.
const EnvVar = "TEST_DATABASE_URL"

// MaxConnsEnvVar optionally overrides DefaultMaxConns (a positive integer).
const MaxConnsEnvVar = "TEST_DB_MAX_CONNS"

// DefaultMaxConns is the MaxConns of every pool New returns unless
// MaxConnsEnvVar is set.
const DefaultMaxConns = 4

// New returns a pool connected to a fresh migrated database.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	base := os.Getenv(EnvVar)
	if base == "" {
		t.Skip(EnvVar + " not set; skipping integration test")
	}
	poolCfg, adminCfg, err := configs(base, os.Getenv(MaxConnsEnvVar))
	if err != nil {
		t.Fatalf("dbtest: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	admin, err := pgx.ConnectConfig(ctx, adminCfg.Copy())
	if err != nil {
		t.Fatalf("dbtest: connect admin: %v", err)
	}
	defer admin.Close(ctx)

	name := "tekma_t_" + strings.ReplaceAll(ids.NewString(), "-", "")[:24]
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatalf("dbtest: create database: %v", err)
	}

	// Registered right after CREATE so a failure below still drops the
	// database; cleanups run in reverse order, so the pool closes first.
	t.Cleanup(func() {
		dctx, dcancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer dcancel()
		c, err := pgx.ConnectConfig(dctx, adminCfg.Copy())
		if err != nil {
			t.Logf("dbtest: cleanup connect: %v", err)
			return
		}
		defer c.Close(dctx)
		// WITH (FORCE) requires PostgreSQL 13+.
		if _, err := c.Exec(dctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", pgx.Identifier{name}.Sanitize())); err != nil {
			t.Logf("dbtest: drop %s: %v", name, err)
		}
	})

	poolCfg.ConnConfig.Database = name
	db.UTCTimes(poolCfg) // like db.Open
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatalf("dbtest: pool: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := migrate.Up(ctx, pool); err != nil {
		t.Fatalf("dbtest: migrate: %v", err)
	}
	return pool
}

// configs parses the TEST_DATABASE_URL value base once. pool is the config
// for test pools: MaxConns is maxConns (DefaultMaxConns when empty) and
// MinConns/MinIdleConns are clamped to it. admin is the connection config
// for creating and dropping databases. Both have every pool_* parameter
// removed from the runtime parameters sent to the server: pgxpool consumes
// the ones it knows, and an unknown one would make the server reject the
// connection ("unrecognized configuration parameter").
func configs(base, maxConns string) (pool *pgxpool.Config, admin *pgx.ConnConfig, err error) {
	limit := int32(DefaultMaxConns)
	if maxConns != "" {
		n, err := strconv.ParseInt(maxConns, 10, 32)
		if err != nil || n < 1 {
			return nil, nil, fmt.Errorf("%s: want a positive integer, got %q", MaxConnsEnvVar, maxConns)
		}
		limit = int32(n)
	}
	pool, err = pgxpool.ParseConfig(base)
	if err != nil {
		// pgconn's parse errors redact the password.
		return nil, nil, fmt.Errorf("parse %s: %w", EnvVar, err)
	}
	for k := range pool.ConnConfig.RuntimeParams {
		if strings.HasPrefix(k, "pool_") {
			delete(pool.ConnConfig.RuntimeParams, k)
		}
	}
	pool.MaxConns = limit
	pool.MinConns = min(pool.MinConns, limit)
	pool.MinIdleConns = min(pool.MinIdleConns, limit)
	return pool, pool.ConnConfig.Copy(), nil
}
