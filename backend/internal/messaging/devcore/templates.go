package devcore

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/templates"
)

// Templates implements templates.Directory on devcore_templates and
// devcore_template_refs.
type Templates struct{}

var _ templates.Directory = Templates{}

// placeholder matches the positional {0}, {1}, … placeholders.
var placeholder = regexp.MustCompile(`\{(\d+)\}`)

// countParams returns one more than the highest placeholder index in body.
func countParams(body string) int {
	n := 0
	for _, m := range placeholder.FindAllStringSubmatch(body, -1) {
		if i, err := strconv.Atoi(m[1]); err == nil && i+1 > n {
			n = i + 1
		}
	}
	return n
}

// CreateTemplate inserts t. Defaults: a new ID when empty, kind otp, status
// approved, ParamCount derived from the body's placeholders when 0.
func (Templates) CreateTemplate(ctx context.Context, q db.Querier, t templates.Template) (templates.Template, error) {
	if !validUUID(t.TenantID) {
		return templates.Template{}, fmt.Errorf("devcore: template tenant id %q is not a UUID", t.TenantID)
	}
	if t.Body == "" {
		return templates.Template{}, errors.New("devcore: template body is required")
	}
	if t.ID == "" {
		t.ID = ids.NewString()
	}
	if t.Kind == "" {
		t.Kind = templates.KindOTP
	}
	if t.Status == "" {
		t.Status = templates.StatusApproved
	}
	if t.ParamCount == 0 {
		t.ParamCount = countParams(t.Body)
	}
	if _, err := q.Exec(ctx, `
		INSERT INTO devcore_templates (id, tenant_id, kind, body, param_count, status) VALUES ($1, $2, $3, $4, $5, $6)`,
		t.ID, t.TenantID, string(t.Kind), t.Body, t.ParamCount, string(t.Status)); err != nil {
		return templates.Template{}, fmt.Errorf("devcore: create template: %w", err)
	}
	if err := shadowTenant(ctx, q, t.TenantID, ""); err != nil {
		return templates.Template{}, err
	}
	if err := shadowTemplate(ctx, q, t.ID, t.TenantID, string(t.Kind)); err != nil {
		return templates.Template{}, err
	}
	return t, nil
}

// SetProviderRef maps templateID to externalID (e.g. a PishgamRayan otpId)
// on accountID, replacing an earlier mapping.
func (Templates) SetProviderRef(ctx context.Context, q db.Querier, templateID, accountID, externalID string) error {
	if !validUUID(templateID) {
		return templates.ErrNotFound
	}
	if accountID == "" || externalID == "" {
		return errors.New("devcore: provider ref needs an account id and an external id")
	}
	if _, err := q.Exec(ctx, `
		INSERT INTO devcore_template_refs (template_id, account_id, external_id) VALUES ($1, $2, $3)
		ON CONFLICT (template_id, account_id) DO UPDATE SET external_id = EXCLUDED.external_id`,
		templateID, accountID, externalID); err != nil {
		return fmt.Errorf("devcore: set provider ref: %w", err)
	}
	return nil
}

const templateCols = `id::text, tenant_id::text, kind, body, param_count, status`

func scanTemplate(row pgx.Row) (templates.Template, error) {
	var (
		t            templates.Template
		kind, status string
	)
	if err := row.Scan(&t.ID, &t.TenantID, &kind, &t.Body, &t.ParamCount, &status); err != nil {
		return templates.Template{}, err
	}
	t.Kind, t.Status = templates.Kind(kind), templates.Status(status)
	return t, nil
}

// Get implements templates.Directory.
func (Templates) Get(ctx context.Context, q db.Querier, tenantID, templateID string) (templates.Template, error) {
	if !validUUID(templateID) || !validUUID(tenantID) {
		return templates.Template{}, templates.ErrNotFound
	}
	t, err := scanTemplate(q.QueryRow(ctx,
		`SELECT `+templateCols+` FROM devcore_templates WHERE id = $1 AND tenant_id = $2`, templateID, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return templates.Template{}, templates.ErrNotFound
	}
	if err != nil {
		return templates.Template{}, fmt.Errorf("devcore: get template: %w", err)
	}
	return t, nil
}

// ProviderRef implements templates.Directory.
func (Templates) ProviderRef(ctx context.Context, q db.Querier, templateID, providerAccountID string) (string, error) {
	if !validUUID(templateID) {
		return "", templates.ErrNoProviderRef
	}
	var ref string
	err := q.QueryRow(ctx, `SELECT external_id FROM devcore_template_refs WHERE template_id = $1 AND account_id = $2`,
		templateID, providerAccountID).Scan(&ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", templates.ErrNoProviderRef
	}
	if err != nil {
		return "", fmt.Errorf("devcore: provider ref: %w", err)
	}
	return ref, nil
}

// ListForTenant returns tenantID's templates in every status, oldest
// first. Not part of templates.Directory; the Public API's GET
// /v1/templates uses it through an optional interface.
func (Templates) ListForTenant(ctx context.Context, q db.Querier, tenantID string) ([]templates.Template, error) {
	if !validUUID(tenantID) {
		return []templates.Template{}, nil
	}
	rows, err := q.Query(ctx,
		`SELECT `+templateCols+` FROM devcore_templates WHERE tenant_id = $1 ORDER BY created_at, id`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("devcore: list templates: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (templates.Template, error) { return scanTemplate(r) })
	if err != nil {
		return nil, fmt.Errorf("devcore: list templates: %w", err)
	}
	if out == nil {
		out = []templates.Template{}
	}
	return out, nil
}
