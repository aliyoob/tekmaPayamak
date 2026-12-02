package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
)

// ActorType is who performed an audited action.
type ActorType string

const (
	ActorAdmin  ActorType = "admin"
	ActorSystem ActorType = "system"
	ActorAPIKey ActorType = "api_key"
	// ActorCustomer is a customer portal user acting in one account
	// (Actor.TenantID).
	ActorCustomer ActorType = "customer"
)

// Actor is the performer of the actions recorded while handling one
// request (or one CLI/job run). The admin API stores it in the request
// context with WithActor; Record reads it from there.
type Actor struct {
	Type      ActorType
	ID        string // admin id / api key id; "" for system
	Name      string
	IP        string
	RequestID string
	// TenantID is the customer account the actor acts in (customer portal
	// users); Record stores it as the entry's account unless the Entry
	// names one.
	TenantID string
}

type actorKey struct{}

// WithActor returns ctx carrying a.
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// ActorFrom returns the actor stored by WithActor, or a system actor.
func ActorFrom(ctx context.Context) Actor {
	if a, ok := ctx.Value(actorKey{}).(Actor); ok && a.Type != "" {
		return a
	}
	return Actor{Type: ActorSystem}
}

// Entry is one audited change. Before and After are any JSON-marshalable
// values (typically the entity's admin view); secrets are redacted by
// Record (see Redact). Either may be nil.
type Entry struct {
	Action     string // e.g. tenant.update
	EntityType string // e.g. tenant
	EntityID   string
	Before     any
	After      any
	// TenantID is the customer account the change concerns ("" = the
	// actor's TenantID, if any). The portal's account activity log lists
	// entries by it.
	TenantID string
}

// Record appends e for the actor in ctx, using q (normally the
// transaction that makes the change, so the entry commits with it).
func Record(ctx context.Context, q db.Querier, now time.Time, e Entry) error {
	a := ActorFrom(ctx)
	before, err := redactedJSON(e.Before)
	if err != nil {
		return fmt.Errorf("audit: before: %w", err)
	}
	after, err := redactedJSON(e.After)
	if err != nil {
		return fmt.Errorf("audit: after: %w", err)
	}
	tenantID := e.TenantID
	if tenantID == "" {
		tenantID = a.TenantID
	}
	var tid any
	if u, err := uuid.Parse(tenantID); err == nil {
		tid = u
	}
	_, err = q.Exec(ctx, `
		INSERT INTO audit_logs (id, actor_type, actor_id, actor_name, action, entity_type, entity_id,
		                        before, after, ip, request_id, created_at, tenant_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		ids.New(), string(a.Type), nullStr(a.ID), nullStr(a.Name), e.Action, e.EntityType, nullStr(e.EntityID),
		before, after, nullStr(a.IP), nullStr(a.RequestID), now.UTC(), tid)
	if err != nil {
		return fmt.Errorf("audit: insert: %w", err)
	}
	return nil
}

// Redacted is the replacement value of redacted keys.
const Redacted = "[redacted]"

// sensitive reports whether a JSON key names a secret.
func sensitive(key string) bool {
	k := strings.ToLower(key)
	for _, s := range []string{"secret", "password", "token", "totp", "hash", "csrf", "apikey", "api_key"} {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

// Redact returns v as a generic JSON value with every value under a
// sensitive key (secret, password, token, totp, hash, csrf, api key)
// replaced by Redacted, at any depth.
func Redact(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, err
	}
	return redactValue(generic), nil
}

func redactValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if sensitive(k) {
				t[k] = Redacted
				continue
			}
			t[k] = redactValue(val)
		}
		return t
	case []any:
		for i := range t {
			t[i] = redactValue(t[i])
		}
		return t
	default:
		return v
	}
}

func redactedJSON(v any) ([]byte, error) {
	r, err := Redact(v)
	if err != nil || r == nil {
		return nil, err
	}
	// Non-object values are wrapped so before/after are always objects.
	if _, ok := r.(map[string]any); !ok {
		r = map[string]any{"value": r}
	}
	return json.Marshal(r)
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Log is one stored audit entry.
type Log struct {
	ID         string
	ActorType  ActorType
	ActorID    string
	ActorName  string
	Action     string
	EntityType string
	EntityID   string
	Before     map[string]any // nil when absent
	After      map[string]any
	IP         string
	RequestID  string
	CreatedAt  time.Time
}

// Filter narrows List. Zero fields are ignored; From is inclusive, To
// exclusive.
type Filter struct {
	ActorID    string
	EntityType string
	EntityID   string
	Action     string
	From, To   time.Time
}

// List returns entries newest first. after is the id of the last entry of
// the previous page ("" for the first page); next is "" on the last page.
func List(ctx context.Context, q db.Querier, f Filter, limit int, after string) (items []Log, next string, err error) {
	var afterID *uuid.UUID
	if after != "" {
		u, err := uuid.Parse(after)
		if err != nil {
			return nil, "", ErrBadCursor
		}
		afterID = &u
	}
	rows, err := q.Query(ctx, `
		SELECT id, actor_type, coalesce(actor_id, ''), coalesce(actor_name, ''), action, entity_type,
		       coalesce(entity_id, ''), before, after, coalesce(ip, ''), coalesce(request_id, ''), created_at
		FROM audit_logs
		WHERE ($1::text IS NULL OR actor_id = $1)
		  AND ($2::text IS NULL OR entity_type = $2)
		  AND ($3::text IS NULL OR entity_id = $3)
		  AND ($4::text IS NULL OR action = $4)
		  AND ($5::timestamptz IS NULL OR created_at >= $5)
		  AND ($6::timestamptz IS NULL OR created_at < $6)
		  AND ($7::uuid IS NULL OR id < $7)
		ORDER BY id DESC
		LIMIT $8`,
		nullStr(f.ActorID), nullStr(f.EntityType), nullStr(f.EntityID), nullStr(f.Action),
		nullTime(f.From), nullTime(f.To), afterID, limit+1)
	if err != nil {
		return nil, "", fmt.Errorf("audit: list: %w", err)
	}
	items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Log, error) {
		var l Log
		var id uuid.UUID
		var actorType string
		var before, after []byte
		if err := r.Scan(&id, &actorType, &l.ActorID, &l.ActorName, &l.Action, &l.EntityType, &l.EntityID,
			&before, &after, &l.IP, &l.RequestID, &l.CreatedAt); err != nil {
			return l, err
		}
		l.ID, l.ActorType = id.String(), ActorType(actorType)
		if len(before) > 0 {
			_ = json.Unmarshal(before, &l.Before)
		}
		if len(after) > 0 {
			_ = json.Unmarshal(after, &l.After)
		}
		l.CreatedAt = l.CreatedAt.UTC()
		return l, nil
	})
	if err != nil {
		return nil, "", fmt.Errorf("audit: list: %w", err)
	}
	if len(items) > limit {
		items = items[:limit]
		next = items[limit-1].ID
	}
	return items, next, nil
}

// ErrBadCursor is returned by List for a malformed after value.
var ErrBadCursor = fmt.Errorf("audit: bad cursor")

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC()
}
