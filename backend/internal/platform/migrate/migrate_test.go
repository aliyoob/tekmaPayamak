package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strconv"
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

// crossModuleFKs is every foreign key 20261202120000_foundation_crossmodule_fks
// adds: "table.column" → "referenced table" and its ON DELETE action
// (pg_constraint.confdeltype: a = NO ACTION, c = CASCADE).
var crossModuleFKs = map[string]struct {
	ref      string
	onDelete string
}{
	"tenants.price_list_id":                      {"price_lists", "a"},
	"sender_lines.tenant_id":                     {"tenants", "a"},
	"templates.tenant_id":                        {"tenants", "a"},
	"template_provider_refs.provider_account_id": {"provider_accounts", "a"},
	"wallets.tenant_id":                          {"tenants", "a"},
	"ledger_transactions.tenant_id":              {"tenants", "a"},
	"ledger_entries.tenant_id":                   {"tenants", "a"},
	"holds.tenant_id":                            {"tenants", "a"},
	"refunds.tenant_id":                          {"tenants", "a"},
	"topups.tenant_id":                           {"tenants", "a"},
	"adjustments.tenant_id":                      {"tenants", "a"},
	"provider_costs.provider_account_id":         {"provider_accounts", "a"},
	"message_requests.tenant_id":                 {"tenants", "a"},
	"message_requests.api_key_id":                {"api_keys", "a"},
	"message_requests.line_id":                   {"sender_lines", "a"},
	"message_requests.template_id":               {"templates", "a"},
	"messages.tenant_id":                         {"tenants", "a"},
	"messages.account_id":                        {"provider_accounts", "a"},
	"optouts.tenant_id":                          {"tenants", "a"},
	"tenant_daily_usage.tenant_id":               {"tenants", "c"},
	"tenant_send_pacing.tenant_id":               {"tenants", "c"},
	"routing_rules.tenant_id":                    {"tenants", "a"},
	"routing_circuits.account_id":                {"provider_accounts", "c"},
	"dlr_polls.message_id":                       {"messages", "c"},
	"dlr_polls.account_id":                       {"provider_accounts", "a"},
	"inbound_messages.account_id":                {"provider_accounts", "a"},
	"inbound_messages.tenant_id":                 {"tenants", "a"},
	"inbound_cursors.account_id":                 {"provider_accounts", "c"},
	"webhook_endpoints.tenant_id":                {"tenants", "a"},
	"webhook_deliveries.tenant_id":               {"tenants", "a"},
}

// foreignKeys returns the single-column foreign keys between different
// tables of the public schema as "table.column" → [referenced table, ON
// DELETE action].
func foreignKeys(t *testing.T, db *sql.DB) map[string][2]string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), `
		SELECT c.conrelid::regclass::text, a.attname, c.confrelid::regclass::text, c.confdeltype::text
		  FROM pg_constraint c
		  JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
		 WHERE c.contype = 'f' AND cardinality(c.conkey) = 1 AND c.conrelid <> c.confrelid
		   AND c.connamespace = 'public'::regnamespace`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string][2]string{}
	for rows.Next() {
		var table, col, ref, del string
		if err := rows.Scan(&table, &col, &ref, &del); err != nil {
			t.Fatal(err)
		}
		out[table+"."+col] = [2]string{ref, del}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCrossModuleForeignKeys(t *testing.T) {
	db := freshDB(t)
	ctx := context.Background()
	if err := upFS(ctx, db, migrations.FS); err != nil {
		t.Fatalf("up: %v", err)
	}
	check := func(want bool) {
		t.Helper()
		got := foreignKeys(t, db)
		for col, fk := range crossModuleFKs {
			g, ok := got[col]
			switch {
			case want && !ok:
				t.Errorf("%s: no foreign key", col)
			case want && g != [2]string{fk.ref, fk.onDelete}:
				t.Errorf("%s: references %s on delete %s, want %s on delete %s", col, g[0], g[1], fk.ref, fk.onDelete)
			case !want && ok:
				t.Errorf("%s: foreign key still present after down", col)
			}
		}
	}
	check(true)

	// The constraints bite: an orphaned id is refused, and a message's DLR
	// poll row goes with the message.
	tenant, account, request, message := ids.NewString(), ids.NewString(), ids.NewString(), ids.NewString()
	if _, err := db.ExecContext(ctx, `INSERT INTO wallets (tenant_id, updated_at) VALUES ($1, now())`, tenant); err == nil ||
		!strings.Contains(err.Error(), "wallets_tenant_id_fkey") {
		t.Fatalf("wallet of an unknown tenant: %v", err)
	}
	for _, q := range []string{
		`INSERT INTO tenants (id, name, type, contact_mobile, created_at, updated_at)
			VALUES ('` + tenant + `', 't', 'company', '989120000000', now(), now())`,
		`INSERT INTO provider_accounts (id, kind, name, status, config, config_updated_at, created_at, updated_at)
			VALUES ('` + account + `', 'fake', 'a', 'active', '{}', now(), now(), now())`,
		`INSERT INTO message_requests (id, tenant_id, live, source, kind, traffic_class, line_number, line_class,
			recipients_total, rejected_total) VALUES ('` + request + `', '` + tenant + `', true, 'api', 'sms', 'bulk', '3000', 'service', 1, 0)`,
		`INSERT INTO messages (id, request_id, tenant_id, live, seq, msisdn, operator, encoding, parts, traffic_class,
			line_number, status, status_at, account_id, charge_state)
			VALUES ('` + message + `', '` + request + `', '` + tenant + `', true, 0, '989121234567', 1, 1, 1, 'bulk',
			'3000', 'SUBMITTED', now(), '` + account + `', 'none')`,
		`INSERT INTO dlr_polls (message_id, account_id, msisdn, submitted_at, next_poll_at)
			VALUES ('` + message + `', '` + account + `', '989121234567', now(), now())`,
		`DELETE FROM messages WHERE id = '` + message + `'`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	var polls int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM dlr_polls`).Scan(&polls); err != nil || polls != 0 {
		t.Fatalf("dlr_polls after deleting the message = %d, %v", polls, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM tenants WHERE id = $1`, tenant); err == nil ||
		!strings.Contains(err.Error(), "message_requests_tenant_id_fkey") {
		t.Fatalf("deleting a tenant with message history: %v", err)
	}

	// The migration is reversible (rolled back alone, whatever came after).
	files, err := fs.Glob(migrations.FS, "*_foundation_crossmodule_fks.sql")
	if err != nil || len(files) != 1 {
		t.Fatalf("cross-module FK migration: %v %v", files, err)
	}
	version, err := strconv.ParseInt(files[0][:14], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	p, err := newProvider(db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.ApplyVersion(ctx, version, false); err != nil {
		t.Fatalf("down %s: %v", files[0], err)
	}
	check(false)
	if err := upFS(ctx, db, migrations.FS); err != nil {
		t.Fatalf("up again: %v", err)
	}
	check(true)
}
