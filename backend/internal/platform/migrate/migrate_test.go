package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/migrations"
)

// migrationName is YYYYMMDDHHMMSS_<module>_<description>.sql.
var migrationName = regexp.MustCompile(`^(\d{14})_([a-z0-9]+)_([a-z0-9_]+)\.sql$`)

// knownModules lists the <module> prefixes a migration may use: every
// package directory under internal/ (and internal/providers/*), plus
// "foundation" for integrator-owned bootstrap migrations.
func knownModules(t *testing.T) map[string]bool {
	t.Helper()
	mods := map[string]bool{"foundation": true}
	for _, dir := range []string{"../..", "../../providers"} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		for _, e := range entries {
			if e.IsDir() {
				mods[e.Name()] = true
			}
		}
	}
	return mods
}

func TestMigrationFileNames(t *testing.T) {
	mods := knownModules(t)
	files, err := fs.Glob(migrations.FS, "*")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, f := range files {
		if f == "embed.go" {
			continue
		}
		m := migrationName.FindStringSubmatch(f)
		if m == nil {
			t.Errorf("%s: name must be YYYYMMDDHHMMSS_<module>_<description>.sql (lowercase)", f)
			continue
		}
		if _, err := time.Parse("20060102150405", m[1]); err != nil {
			t.Errorf("%s: invalid timestamp: %v", f, err)
		}
		if !mods[m[2]] {
			t.Errorf("%s: unknown module %q (must be a directory under internal/ or \"foundation\")", f, m[2])
		}
		if prev, dup := seen[m[1]]; dup {
			t.Errorf("%s and %s share version %s", prev, f, m[1])
		}
		seen[m[1]] = f
		body, err := fs.ReadFile(migrations.FS, f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(body), "-- +goose Up") {
			t.Errorf("%s: missing \"-- +goose Up\" annotation", f)
		}
	}
}

// freshDB creates a throwaway database (skipping without TEST_DATABASE_URL).
// dbtest cannot be used here: it imports this package.
func freshDB(t *testing.T) *sql.DB {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer admin.Close(ctx)
	name := "tekma_t_" + strings.ReplaceAll(ids.NewString(), "-", "")[:24]
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatalf("create database: %v", err)
	}
	cfg, err := pgx.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Database = name
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() {
		db.Close()
		dctx, dcancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer dcancel()
		c, err := pgx.Connect(dctx, base)
		if err != nil {
			t.Logf("cleanup connect: %v", err)
			return
		}
		defer c.Close(dctx)
		if _, err := c.Exec(dctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", pgx.Identifier{name}.Sanitize())); err != nil {
			t.Logf("drop %s: %v", name, err)
		}
	})
	return db
}

func sqlMigration(table string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte("-- +goose Up\nCREATE TABLE " + table + " (id int);\n-- +goose Down\nDROP TABLE " + table + ";\n")}
}

func TestOutOfOrderMigrationsApply(t *testing.T) {
	db := freshDB(t)
	ctx := context.Background()

	// main already has core's newer migration applied ...
	onMain := fstest.MapFS{
		"20261201000000_foundation_a.sql": sqlMigration("t_a"),
		"20261210090000_tenant_c.sql":     sqlMigration("t_c"),
	}
	if err := upFS(ctx, db, onMain); err != nil {
		t.Fatalf("first up: %v", err)
	}
	// ... then a branch with an older timestamp is merged.
	merged := fstest.MapFS{
		"20261201000000_foundation_a.sql": onMain["20261201000000_foundation_a.sql"],
		"20261205120000_smpp_b.sql":       sqlMigration("t_b"),
		"20261210090000_tenant_c.sql":     onMain["20261210090000_tenant_c.sql"],
	}
	if err := upFS(ctx, db, merged); err != nil {
		t.Fatalf("up after merging an older migration: %v", err)
	}
	if _, err := db.ExecContext(ctx, "SELECT 1 FROM t_b"); err != nil {
		t.Fatalf("out-of-order migration not applied: %v", err)
	}
	st, err := statusFS(ctx, db, merged)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if len(st) != 3 {
		t.Fatalf("status = %v", st)
	}
	for _, line := range st {
		if !strings.HasPrefix(line, "applied") {
			t.Fatalf("status line %q, want applied", line)
		}
	}
}

func TestConcurrentUpIsSerialised(t *testing.T) {
	db := freshDB(t)
	ctx := context.Background()
	fsys := fstest.MapFS{
		"20261201000000_foundation_slow.sql": &fstest.MapFile{Data: []byte(
			"-- +goose Up\nSELECT pg_sleep(0.5);\nCREATE TABLE t_slow (id int);\n-- +goose Down\nDROP TABLE t_slow;\n")},
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = upFS(ctx, db, fsys)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("runner %d: %v", i, err)
		}
	}
}
