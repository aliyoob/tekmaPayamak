package audit

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/db"
)

// ListByTenant returns the entries that concern customer account tenantID
// (audit_logs.tenant_id: the portal's account activity log), newest first.
// after is the id of the last entry of the previous page ("" for the first
// page); next is "" on the last page. ErrBadCursor for a malformed after.
func ListByTenant(ctx context.Context, q db.Querier, tenantID string, limit int, after string) (items []Log, next string, err error) {
	tid, err := uuid.Parse(tenantID)
	if err != nil {
		return nil, "", nil
	}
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
		WHERE tenant_id = $1 AND ($2::uuid IS NULL OR id < $2)
		ORDER BY id DESC
		LIMIT $3`, tid, afterID, limit+1)
	if err != nil {
		return nil, "", fmt.Errorf("audit: list by tenant: %w", err)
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
		return nil, "", fmt.Errorf("audit: list by tenant: %w", err)
	}
	if len(items) > limit {
		items = items[:limit]
		next = items[limit-1].ID
	}
	return items, next, nil
}
