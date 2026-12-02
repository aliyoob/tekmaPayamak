package devcore

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
)

// Lines implements lines.Directory on devcore_lines.
type Lines struct{}

var _ lines.Directory = Lines{}

const lineCols = `id::text, number, type, class, status, COALESCE(tenant_id::text, ''), shared, inbound, provider_account_ids`

func scanLine(row pgx.Row) (lines.Line, error) {
	var (
		l                  lines.Line
		typ, class, status string
	)
	if err := row.Scan(&l.ID, &l.Number, &typ, &class, &status, &l.TenantID, &l.Shared, &l.Inbound, &l.ProviderAccountIDs); err != nil {
		return lines.Line{}, err
	}
	l.Type, l.Class, l.Status = lines.Type(typ), lines.Class(class), lines.Status(status)
	return l, nil
}

func collectLines(rows pgx.Rows, err error) ([]lines.Line, error) {
	if err != nil {
		return nil, fmt.Errorf("devcore: lines: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (lines.Line, error) { return scanLine(r) })
	if err != nil {
		return nil, fmt.Errorf("devcore: lines: %w", err)
	}
	if out == nil {
		out = []lines.Line{}
	}
	return out, nil
}

// normalizeLine applies CreateLine's defaults and validates l.
func normalizeLine(l lines.Line) (lines.Line, error) {
	if l.Number == "" {
		return l, errors.New("devcore: line number is required")
	}
	if l.Type == "" {
		l.Type = lines.TypeSMS
	}
	if l.Class == "" {
		l.Class = lines.ClassService
	}
	if l.Status == "" {
		l.Status = lines.StatusActive
	}
	switch l.Type {
	case lines.TypeSMS, lines.TypeVoice:
	default:
		return l, fmt.Errorf("devcore: invalid line type %q", l.Type)
	}
	switch l.Class {
	case lines.ClassAdvertising, lines.ClassService, lines.ClassOTP:
	default:
		return l, fmt.Errorf("devcore: invalid line class %q", l.Class)
	}
	switch l.Status {
	case lines.StatusActive, lines.StatusInactive, lines.StatusExpired:
	default:
		return l, fmt.Errorf("devcore: invalid line status %q", l.Status)
	}
	if l.TenantID != "" && !validUUID(l.TenantID) {
		return l, fmt.Errorf("devcore: line tenant id %q is not a UUID", l.TenantID)
	}
	if l.Type == lines.TypeVoice {
		l.Inbound = false
	}
	if l.ProviderAccountIDs == nil {
		l.ProviderAccountIDs = []string{}
	}
	return l, nil
}

func nullUUID(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// CreateLine inserts l. Defaults: a new ID when empty, type sms, class
// service, status active. Inbound is always true for an sms line and false
// for a voice line (core.yaml's createLine default); use UpdateLine to turn
// it off.
func (Lines) CreateLine(ctx context.Context, q db.Querier, l lines.Line) (lines.Line, error) {
	l, err := normalizeLine(l)
	if err != nil {
		return lines.Line{}, err
	}
	if l.ID == "" {
		l.ID = ids.NewString()
	}
	l.Inbound = l.Type == lines.TypeSMS
	if _, err := q.Exec(ctx, `
		INSERT INTO devcore_lines (id, number, type, class, status, tenant_id, shared, inbound, provider_account_ids)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		l.ID, l.Number, string(l.Type), string(l.Class), string(l.Status), nullUUID(l.TenantID), l.Shared, l.Inbound,
		l.ProviderAccountIDs); err != nil {
		return lines.Line{}, fmt.Errorf("devcore: create line: %w", err)
	}
	if err := shadowLine(ctx, q, l.ID, string(l.Type)); err != nil {
		return lines.Line{}, err
	}
	return l, nil
}

// UpdateLine overwrites every field of line l.ID (Inbound included, forced
// false on voice lines). lines.ErrNotFound when it does not exist.
func (Lines) UpdateLine(ctx context.Context, q db.Querier, l lines.Line) error {
	if !validUUID(l.ID) {
		return lines.ErrNotFound
	}
	l, err := normalizeLine(l)
	if err != nil {
		return err
	}
	tag, err := q.Exec(ctx, `
		UPDATE devcore_lines
		   SET number = $2, type = $3, class = $4, status = $5, tenant_id = $6, shared = $7, inbound = $8,
		       provider_account_ids = $9
		 WHERE id = $1`,
		l.ID, l.Number, string(l.Type), string(l.Class), string(l.Status), nullUUID(l.TenantID), l.Shared, l.Inbound,
		l.ProviderAccountIDs)
	if err != nil {
		return fmt.Errorf("devcore: update line: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return lines.ErrNotFound
	}
	return nil
}

// ResolveForTenant implements lines.Directory.
func (Lines) ResolveForTenant(ctx context.Context, q db.Querier, tenantID, number string) (lines.Line, error) {
	l, err := scanLine(q.QueryRow(ctx, `SELECT `+lineCols+` FROM devcore_lines WHERE number = $1`, number))
	if errors.Is(err, pgx.ErrNoRows) {
		return lines.Line{}, lines.ErrNotFound
	}
	if err != nil {
		return lines.Line{}, fmt.Errorf("devcore: resolve line: %w", err)
	}
	if !l.Shared && (l.TenantID == "" || l.TenantID != tenantID) {
		return lines.Line{}, lines.ErrNotAllowed
	}
	if l.Status != lines.StatusActive {
		return lines.Line{}, lines.ErrLineInactive
	}
	return l, nil
}

// Default implements lines.Directory: the tenant's own active line of
// class and typ with the lowest number, else the lowest shared one.
func (Lines) Default(ctx context.Context, q db.Querier, tenantID string, class lines.Class, typ lines.Type) (lines.Line, error) {
	var owner *string
	if validUUID(tenantID) {
		owner = &tenantID
	}
	l, err := scanLine(q.QueryRow(ctx, `
		SELECT `+lineCols+` FROM devcore_lines
		 WHERE status = 'active' AND class = $2 AND type = $3
		   AND (tenant_id = $1::uuid OR shared)
		 ORDER BY (tenant_id IS NOT DISTINCT FROM $1::uuid) DESC, number
		 LIMIT 1`, owner, string(class), string(typ)))
	if errors.Is(err, pgx.ErrNoRows) {
		return lines.Line{}, lines.ErrNotFound
	}
	if err != nil {
		return lines.Line{}, fmt.Errorf("devcore: default line: %w", err)
	}
	return l, nil
}

// ByNumber implements lines.Directory.
func (Lines) ByNumber(ctx context.Context, q db.Querier, number string) (lines.Line, error) {
	l, err := scanLine(q.QueryRow(ctx, `SELECT `+lineCols+` FROM devcore_lines WHERE number = $1`, number))
	if errors.Is(err, pgx.ErrNoRows) {
		return lines.Line{}, lines.ErrNotFound
	}
	if err != nil {
		return lines.Line{}, fmt.Errorf("devcore: line by number: %w", err)
	}
	return l, nil
}

// ListInbound implements lines.Directory.
func (Lines) ListInbound(ctx context.Context, q db.Querier, providerAccountID string) ([]lines.Line, error) {
	rows, err := q.Query(ctx, `
		SELECT `+lineCols+` FROM devcore_lines
		 WHERE status = 'active' AND type = 'sms' AND inbound AND $1 = ANY (provider_account_ids)
		 ORDER BY number`, providerAccountID)
	return collectLines(rows, err)
}

// ListForTenant returns the active lines tenantID may send from (its own
// and shared ones), ordered by number. Not part of lines.Directory; the
// Public API's GET /v1/lines uses it through an optional interface.
func (Lines) ListForTenant(ctx context.Context, q db.Querier, tenantID string) ([]lines.Line, error) {
	var owner *string
	if validUUID(tenantID) {
		owner = &tenantID
	}
	rows, err := q.Query(ctx, `
		SELECT `+lineCols+` FROM devcore_lines
		 WHERE status = 'active' AND (tenant_id = $1::uuid OR shared)
		 ORDER BY number`, owner)
	return collectLines(rows, err)
}
