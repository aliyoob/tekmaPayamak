// Package migrate applies schema migrations: first our goose migrations
// (backend/migrations, embedded), then River's queue schema.
//
// Policy for parallel branches (see backend/migrations/embed.go):
//
//   - Out-of-order apply is enabled on purpose. Five sessions add
//     timestamped migrations on separate branches and the integrator merges
//     them in any order, so a long-lived database (a session's dev DB,
//     staging, prod) routinely meets a migration older than its newest
//     applied version. goose applies such "missing" migrations first, then
//     the new ones.
//   - Consequently each migration must be independent of other modules'
//     unmerged migrations: it may only reference its own module's objects
//     or objects already on main. No cross-module foreign keys during the
//     parallel phase; store the referenced UUID and let the integrator add
//     FKs in a post-merge migration.
//   - Concurrent runs (two deploy replicas running `api migrate`) are
//     serialised with a Postgres advisory session lock.
package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/migrations"
)

// Up applies all pending migrations (including out-of-order ones), then
// River's schema. It blocks while another process holds the migration lock.
func Up(ctx context.Context, pool *pgxpool.Pool) error {
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	if err := upFS(ctx, sqlDB, migrations.FS); err != nil {
		return err
	}
	return jobs.Migrate(ctx, pool)
}

// Status returns a human-readable list of applied/pending goose migrations.
func Status(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	return statusFS(ctx, sqlDB, migrations.FS)
}

// newProvider builds the goose provider with the project-wide options:
// out-of-order apply and a Postgres advisory session lock.
func newProvider(db *sql.DB, fsys fs.FS) (*goose.Provider, error) {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, fmt.Errorf("migrate: session locker: %w", err)
	}
	p, err := goose.NewProvider(goose.DialectPostgres, db, fsys,
		goose.WithAllowOutofOrder(true),
		goose.WithSessionLocker(locker),
	)
	if err != nil {
		return nil, fmt.Errorf("migrate: goose provider: %w", err)
	}
	return p, nil
}

func upFS(ctx context.Context, db *sql.DB, fsys fs.FS) error {
	p, err := newProvider(db, fsys)
	if err != nil {
		return err
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("migrate: up: %w", err)
	}
	return nil
}

func statusFS(ctx context.Context, db *sql.DB, fsys fs.FS) ([]string, error) {
	p, err := newProvider(db, fsys)
	if err != nil {
		return nil, err
	}
	st, err := p.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("migrate: status: %w", err)
	}
	out := make([]string, 0, len(st))
	for _, s := range st {
		out = append(out, fmt.Sprintf("%-8s %s", s.State, s.Source.Path))
	}
	return out, nil
}
