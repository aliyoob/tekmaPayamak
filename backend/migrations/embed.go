// Package migrations embeds the goose SQL migrations.
//
// Naming: YYYYMMDDHHMMSS_<module>_<description>.sql (UTC timestamp, from
// `make new-migration name=<module>_<description>`). <module> is the owning
// package directory under internal/ (or "foundation" for integrator
// bootstrap migrations); platform/migrate's tests enforce the pattern.
//
// Timestamps only prevent file-name collisions between parallel branches;
// they do not order the branches. Branches merge in any order, so
// platform/migrate applies migrations out of order on purpose: a database
// that already has a newer version applied still receives an older,
// just-merged migration. Rules that follow from this:
//
//   - A migration may reference only its own module's objects or objects
//     that already exist on main. Never assume another branch's unmerged
//     migration ran first.
//   - No cross-module foreign keys during the parallel phase: store the
//     referenced UUID; the integrator adds FKs in post-merge migrations.
//   - Never edit a migration after it is merged.
//
// SQL must run on PostgreSQL 14+ (local dev runs 14).
package migrations

import "embed"

// FS holds all *.sql migrations.
//
//go:embed *.sql
var FS embed.FS
