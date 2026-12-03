package templates

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"tekmapayamak/internal/platform/db"
)

// Customer portal helpers: customers list their own templates and request
// new ones, which an admin reviews (Decide, with the OnDecided hook).

// MaxPendingPerTenant bounds a customer's templates awaiting review.
const MaxPendingPerTenant = 20

// ErrTooManyPending: the tenant already has MaxPendingPerTenant pending
// templates (422 too_many_pending).
var ErrTooManyPending = errors.New("templates: too many templates awaiting review")

// MaxPortalList bounds ListForPortal.
const MaxPortalList = 200

// GetForTenant returns a template of tenantID with its review state
// (ErrNotFound for another tenant's).
func (s *Service) GetForTenant(ctx context.Context, q db.Querier, tenantID, id string) (Record, error) {
	r, err := s.GetRecord(ctx, q, id)
	if err != nil {
		return Record{}, err
	}
	if r.TenantID != tenantID {
		return Record{}, ErrNotFound
	}
	return r, nil
}

// ListForPortal returns tenantID's templates, newest first (at most
// MaxPortalList).
func (s *Service) ListForPortal(ctx context.Context, q db.Querier, tenantID string) ([]Record, error) {
	if _, err := uuid.Parse(tenantID); err != nil {
		return []Record{}, nil
	}
	out, _, err := s.List(ctx, q, tenantID, "", MaxPortalList, "")
	return out, err
}

// RequestByCustomer creates a pending template for tenantID on behalf of
// a portal user (ErrInvalidPlaceholders, ErrTooManyPending).
func (s *Service) RequestByCustomer(ctx context.Context, tenantID string, kind Kind, title, body, userID string) (Record, error) {
	if kind != KindOTP && kind != KindText {
		return Record{}, fmt.Errorf("templates: unknown kind %q", kind)
	}
	var pending int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM templates WHERE tenant_id = $1 AND status = 'pending'`,
		tenantID).Scan(&pending); err != nil {
		return Record{}, fmt.Errorf("templates: pending count: %w", err)
	}
	if pending >= MaxPendingPerTenant {
		return Record{}, ErrTooManyPending
	}
	if _, err := uuid.Parse(userID); err != nil {
		userID = ""
	}
	return s.Create(ctx, tenantID, kind, title, body, userID)
}

// RejectedSince reports whether one of tenantID's templates was rejected
// at or after since (the portal dashboard's template_rejected alert).
func (s *Service) RejectedSince(ctx context.Context, q db.Querier, tenantID string, since time.Time) (bool, error) {
	if _, err := uuid.Parse(tenantID); err != nil {
		return false, nil
	}
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM templates WHERE tenant_id = $1 AND status = 'rejected'
		AND reviewed_at >= $2)`, tenantID, since).Scan(&ok)
	return ok, err
}
