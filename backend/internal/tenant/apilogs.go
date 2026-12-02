package tenant

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/ids"
)

// APILogRetention is how long Public API calls are kept (the portal shows
// the last 30 days).
const APILogRetention = 30 * 24 * time.Hour

// APICall is one Public API request made with an API key. It never holds
// request or response bodies; Path has phone numbers masked
// (httpx.LogPath).
type APICall struct {
	ID         string // set by the store
	TenantID   string
	APIKeyID   string
	KeyPrefix  string // read back from api_keys when listing
	Method     string
	Path       string
	Status     int
	ErrorCode  string // the problem code of an error response, else ""
	DurationMs int
	IP         string
	At         time.Time
}

// APILogStore stores and lists Public API calls (api_call_logs).
type APILogStore struct {
	Pool  *pgxpool.Pool
	Clock clock.Clock
}

func (s *APILogStore) now() time.Time {
	if s.Clock == nil {
		return time.Now().UTC()
	}
	return s.Clock.Now().UTC()
}

// Record stores calls in one COPY. Calls with an unparsable tenant or key
// id are skipped.
func (s *APILogStore) Record(ctx context.Context, calls []APICall) error {
	rows := make([][]any, 0, len(calls))
	for _, c := range calls {
		tid, err1 := uuid.Parse(c.TenantID)
		kid, err2 := uuid.Parse(c.APIKeyID)
		if err1 != nil || err2 != nil {
			continue
		}
		at := c.At
		if at.IsZero() {
			at = s.now()
		}
		rows = append(rows, []any{ids.New(), tid, kid, truncateStr(c.Method, 10), truncateStr(c.Path, 500), int16(c.Status),
			nullStr(truncateStr(c.ErrorCode, 100)), int32(min(c.DurationMs, 1<<31-1)), nullStr(c.IP), at.UTC()})
	}
	if len(rows) == 0 {
		return nil
	}
	_, err := s.Pool.CopyFrom(ctx, pgx.Identifier{"api_call_logs"},
		[]string{"id", "tenant_id", "api_key_id", "method", "path", "status", "error_code", "duration_ms", "ip", "created_at"},
		pgx.CopyFromRows(rows))
	if err != nil {
		return fmt.Errorf("tenant: record api calls: %w", err)
	}
	return nil
}

// APILogFilter narrows ListAPICalls; zero fields are ignored.
type APILogFilter struct {
	APIKeyID   string
	ErrorsOnly bool      // status >= 400
	From, To   time.Time // From inclusive, To exclusive
}

// ErrBadCursor is returned by ListAPICalls for a cursor it did not make.
var ErrBadCursor = errors.New("tenant: bad cursor")

// ListAPICalls returns tenantID's calls of the last APILogRetention, newest
// first. after is the last id of the previous page; next is "" on the last
// page.
func (s *APILogStore) ListAPICalls(ctx context.Context, tenantID string, f APILogFilter, limit int, after string) ([]APICall, string, error) {
	tid, err := uuid.Parse(tenantID)
	if err != nil {
		return nil, "", ErrNotFound
	}
	var afterID, keyID *uuid.UUID
	if after != "" {
		a, err := uuid.Parse(after)
		if err != nil {
			return nil, "", ErrBadCursor
		}
		afterID = &a
	}
	if f.APIKeyID != "" {
		k, err := uuid.Parse(f.APIKeyID)
		if err != nil {
			return nil, "", nil
		}
		keyID = &k
	}
	from := s.now().Add(-APILogRetention)
	if f.From.After(from) {
		from = f.From.UTC()
	}
	var to any
	if !f.To.IsZero() {
		to = f.To.UTC()
	}
	rows, err := s.Pool.Query(ctx, `SELECT l.id, l.api_key_id, coalesce(k.prefix, ''), l.method, l.path, l.status,
			coalesce(l.error_code, ''), l.duration_ms, coalesce(l.ip, ''), l.created_at
		FROM api_call_logs l LEFT JOIN api_keys k ON k.id = l.api_key_id
		WHERE l.tenant_id = $1
		  AND ($2::uuid IS NULL OR l.api_key_id = $2)
		  AND (NOT $3 OR l.status >= 400)
		  AND l.created_at >= $4
		  AND ($5::timestamptz IS NULL OR l.created_at < $5)
		  AND ($6::uuid IS NULL OR l.id < $6)
		ORDER BY l.id DESC LIMIT $7`, tid, keyID, f.ErrorsOnly, from, to, afterID, limit+1)
	if err != nil {
		return nil, "", err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (APICall, error) {
		var c APICall
		var id, kid uuid.UUID
		var status int16
		var dur int32
		if err := r.Scan(&id, &kid, &c.KeyPrefix, &c.Method, &c.Path, &status, &c.ErrorCode, &dur, &c.IP, &c.At); err != nil {
			return c, err
		}
		c.ID, c.TenantID, c.APIKeyID, c.Status, c.DurationMs, c.At = id.String(), tenantID, kid.String(), int(status), int(dur), c.At.UTC()
		return c, nil
	})
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = out[limit-1].ID
	}
	return out, next, nil
}

// DeleteOldAPICalls deletes calls older than APILogRetention, in batches,
// and returns how many it deleted.
func (s *APILogStore) DeleteOldAPICalls(ctx context.Context) (int64, error) {
	cutoff := s.now().Add(-APILogRetention)
	var total int64
	for {
		tag, err := s.Pool.Exec(ctx, `DELETE FROM api_call_logs WHERE id IN (
			SELECT id FROM api_call_logs WHERE created_at < $1 LIMIT 10000)`, cutoff)
		if err != nil {
			return total, err
		}
		total += tag.RowsAffected()
		if tag.RowsAffected() < 10000 || ctx.Err() != nil {
			return total, ctx.Err()
		}
	}
}

// APILogCleanupArgs is the periodic job that applies APILogRetention.
type APILogCleanupArgs struct{}

// Kind implements river.JobArgs.
func (APILogCleanupArgs) Kind() string { return "tenant.api_log_cleanup" }

// APILogCleanupWorker works APILogCleanupArgs.
type APILogCleanupWorker struct {
	river.WorkerDefaults[APILogCleanupArgs]
	Store *APILogStore
}

// Work deletes expired calls.
func (w *APILogCleanupWorker) Work(ctx context.Context, _ *river.Job[APILogCleanupArgs]) error {
	_, err := w.Store.DeleteOldAPICalls(ctx)
	return err
}

func truncateStr(v string, n int) string {
	if len(v) > n {
		return v[:n]
	}
	return v
}
