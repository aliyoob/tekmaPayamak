package templates

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
)

// Errors of the admin operations.
var (
	ErrInvalidPlaceholders = errors.New("templates: placeholders are not {0}…{n-1}")   // 422 invalid_placeholders
	ErrAlreadyDecided      = errors.New("templates: already decided")                  // 409 already_decided
	ErrNoteRequired        = errors.New("templates: note required")                    // 422 note_required
	ErrRefNotFound         = errors.New("templates: no provider ref for this account") // 404
)

var placeholderRE = regexp.MustCompile(`\{(\d+)\}`)

// ParamCount returns the number of positional placeholders in body: the
// placeholders must be exactly {0}, {1}, …, {n-1} (each at least once, in
// any order, repeats allowed), else ErrInvalidPlaceholders.
func ParamCount(body string) (int, error) {
	seen := map[int]bool{}
	maxIdx := -1
	for _, m := range placeholderRE.FindAllStringSubmatch(body, -1) {
		n, err := strconv.Atoi(m[1])
		if err != nil || n > 99 || (len(m[1]) > 1 && m[1][0] == '0') {
			return 0, ErrInvalidPlaceholders
		}
		seen[n] = true
		maxIdx = max(maxIdx, n)
	}
	for i := 0; i <= maxIdx; i++ {
		if !seen[i] {
			return 0, ErrInvalidPlaceholders
		}
	}
	return maxIdx + 1, nil
}

// ProviderRef is a template's id on one provider account.
type ProviderRef struct {
	ProviderAccountID string
	ExternalID        string
	UpdatedAt         time.Time
}

// Record is the admin view of a template (core.yaml Template).
type Record struct {
	Template
	Title        string
	RejectReason string
	ReviewedBy   string
	ReviewedAt   time.Time
	ProviderRefs []ProviderRef
	CreatedAt    time.Time
}

// Service implements Directory and the template admin operations.
type Service struct {
	pool  *pgxpool.Pool
	clock clock.Clock
	// OnDecided, when set, runs inside the transaction that approves or
	// rejects a template (after the audit entry), e.g. to notify the
	// customer. An error rolls the decision back.
	OnDecided func(ctx context.Context, tx pgx.Tx, r Record) error
}

var (
	_ Directory    = (*Service)(nil)
	_ TenantLister = (*Service)(nil)
)

// NewService returns a Service.
func NewService(pool *pgxpool.Pool, clk clock.Clock) *Service {
	return &Service{pool: pool, clock: clk}
}

func (s *Service) now() time.Time { return s.clock.Now().UTC() }

const cols = `id, tenant_id, kind, coalesce(title, ''), body, param_count, status, coalesce(reject_reason, ''),
	coalesce(reviewed_by::text, ''), reviewed_at, created_at`

func scan(row pgx.Row) (Record, error) {
	var r Record
	var id, tid uuid.UUID
	var kind, status string
	var reviewedAt *time.Time
	if err := row.Scan(&id, &tid, &kind, &r.Title, &r.Body, &r.ParamCount, &status, &r.RejectReason, &r.ReviewedBy,
		&reviewedAt, &r.CreatedAt); err != nil {
		if db.IsNotFound(err) {
			return Record{}, ErrNotFound
		}
		return Record{}, err
	}
	r.ID, r.TenantID, r.Kind, r.Status = id.String(), tid.String(), Kind(kind), Status(status)
	if reviewedAt != nil {
		r.ReviewedAt = reviewedAt.UTC()
	}
	r.CreatedAt = r.CreatedAt.UTC()
	return r, nil
}

func (s *Service) refs(ctx context.Context, q db.Querier, recs []Record) error {
	if len(recs) == 0 {
		return nil
	}
	idx := map[string]int{}
	tids := make([]uuid.UUID, len(recs))
	for i, r := range recs {
		idx[r.ID] = i
		tids[i] = uuid.MustParse(r.ID)
		recs[i].ProviderRefs = []ProviderRef{}
	}
	rows, err := q.Query(ctx, `SELECT template_id, provider_account_id, external_id, updated_at FROM template_provider_refs
		WHERE template_id = ANY ($1) ORDER BY updated_at, provider_account_id`, tids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var tid, aid uuid.UUID
		var ref ProviderRef
		if err := rows.Scan(&tid, &aid, &ref.ExternalID, &ref.UpdatedAt); err != nil {
			return err
		}
		ref.ProviderAccountID, ref.UpdatedAt = aid.String(), ref.UpdatedAt.UTC()
		i := idx[tid.String()]
		recs[i].ProviderRefs = append(recs[i].ProviderRefs, ref)
	}
	return rows.Err()
}

// GetRecord returns a template with its provider refs.
func (s *Service) GetRecord(ctx context.Context, q db.Querier, id string) (Record, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return Record{}, ErrNotFound
	}
	r, err := scan(q.QueryRow(ctx, `SELECT `+cols+` FROM templates WHERE id = $1`, uid))
	if err != nil {
		return Record{}, err
	}
	recs := []Record{r}
	if err := s.refs(ctx, q, recs); err != nil {
		return Record{}, err
	}
	return recs[0], nil
}

// List returns templates newest first; empty filters are ignored.
func (s *Service) List(ctx context.Context, q db.Querier, tenantID string, status Status, limit int, after string) ([]Record, string, error) {
	var afterID, tid any
	if after != "" {
		u, err := uuid.Parse(after)
		if err != nil {
			return nil, "", fmt.Errorf("templates: bad cursor")
		}
		afterID = u
	}
	if tenantID != "" {
		u, err := uuid.Parse(tenantID)
		if err != nil {
			return []Record{}, "", nil
		}
		tid = u
	}
	var st any
	if status != "" {
		st = string(status)
	}
	rows, err := q.Query(ctx, `SELECT `+cols+` FROM templates
		WHERE ($1::uuid IS NULL OR tenant_id = $1) AND ($2::text IS NULL OR status = $2) AND ($3::uuid IS NULL OR id < $3)
		ORDER BY id DESC LIMIT $4`, tid, st, afterID, limit+1)
	if err != nil {
		return nil, "", err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Record, error) { return scan(r) })
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = out[limit-1].ID
	}
	if err := s.refs(ctx, q, out); err != nil {
		return nil, "", err
	}
	return out, next, nil
}

// Create adds a pending template for a tenant (the caller checks the
// tenant exists). The parameter count is derived from the placeholders.
func (s *Service) Create(ctx context.Context, tenantID string, kind Kind, title, body, createdBy string) (Record, error) {
	n, err := ParamCount(body)
	if err != nil {
		return Record{}, err
	}
	now := s.now()
	id := ids.New()
	var out Record
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var by, ttl any
		if createdBy != "" {
			by = createdBy
		}
		if title = strings.TrimSpace(title); title != "" {
			ttl = title
		}
		if _, err := tx.Exec(ctx, `INSERT INTO templates (id, tenant_id, kind, title, body, param_count, status, created_by, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, 'pending', $7, $8, $8)`, id, tenantID, string(kind), ttl, body, n, by, now); err != nil {
			return err
		}
		var err error
		if out, err = s.GetRecord(ctx, tx, id.String()); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "template.create", EntityType: "template", EntityID: out.ID, After: out})
	})
	return out, err
}

// Decide approves or rejects a pending template; reject needs a note
// (3+ characters), stored as the reject reason.
func (s *Service) Decide(ctx context.Context, id string, approve bool, note, reviewerID string) (Record, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return Record{}, ErrNotFound
	}
	note = strings.TrimSpace(note)
	now := s.now()
	var out Record
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		before, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM templates WHERE id = $1 FOR UPDATE`, uid))
		if err != nil {
			return err
		}
		if before.Status != StatusPending {
			return ErrAlreadyDecided
		}
		status, reason := StatusApproved, any(nil)
		if !approve {
			if len([]rune(note)) < 3 {
				return ErrNoteRequired
			}
			status, reason = StatusRejected, note
		}
		if _, err := tx.Exec(ctx, `UPDATE templates SET status = $2, reject_reason = $3, reviewed_by = $4, reviewed_at = $5, updated_at = $5
			WHERE id = $1`, uid, string(status), reason, reviewerID, now); err != nil {
			return err
		}
		if out, err = s.GetRecord(ctx, tx, id); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, now, audit.Entry{Action: "template." + map[bool]string{true: "approve", false: "reject"}[approve],
			EntityType: "template", EntityID: id, Before: map[string]any{"status": before.Status}, After: map[string]any{"status": status, "note": note},
			TenantID: out.TenantID}); err != nil {
			return err
		}
		if s.OnDecided != nil {
			return s.OnDecided(ctx, tx, out)
		}
		return nil
	})
	return out, err
}

// SetProviderRef creates or replaces the template's id on an account
// (only approved templates: ErrNotApproved).
func (s *Service) SetProviderRef(ctx context.Context, id, accountID, externalID string) (Record, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return Record{}, ErrNotFound
	}
	aid, err := uuid.Parse(accountID)
	if err != nil {
		return Record{}, ErrNotFound
	}
	now := s.now()
	var out Record
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		t, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM templates WHERE id = $1 FOR UPDATE`, uid))
		if err != nil {
			return err
		}
		if t.Status != StatusApproved {
			return ErrNotApproved
		}
		if _, err := tx.Exec(ctx, `INSERT INTO template_provider_refs (template_id, provider_account_id, external_id, updated_at)
			VALUES ($1, $2, $3, $4) ON CONFLICT (template_id, provider_account_id)
			DO UPDATE SET external_id = EXCLUDED.external_id, updated_at = EXCLUDED.updated_at`,
			uid, aid, strings.TrimSpace(externalID), now); err != nil {
			return err
		}
		if out, err = s.GetRecord(ctx, tx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "template.set_provider_ref", EntityType: "template", EntityID: id,
			After: map[string]any{"providerAccountId": accountID, "externalId": externalID}})
	})
	return out, err
}

// DeleteProviderRef removes the template's id on an account
// (ErrRefNotFound when none).
func (s *Service) DeleteProviderRef(ctx context.Context, id, accountID string) (Record, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return Record{}, ErrNotFound
	}
	aid, err := uuid.Parse(accountID)
	if err != nil {
		return Record{}, ErrRefNotFound
	}
	now := s.now()
	var out Record
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM templates WHERE id = $1 FOR UPDATE`, uid)); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM template_provider_refs WHERE template_id = $1 AND provider_account_id = $2`, uid, aid)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrRefNotFound
		}
		if out, err = s.GetRecord(ctx, tx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "template.delete_provider_ref", EntityType: "template", EntityID: id,
			Before: map[string]any{"providerAccountId": accountID}})
	})
	return out, err
}

// Get implements Directory.
func (s *Service) Get(ctx context.Context, q db.Querier, tenantID, templateID string) (Template, error) {
	r, err := s.GetRecord(ctx, q, templateID)
	if err != nil {
		return Template{}, err
	}
	if r.TenantID != tenantID {
		return Template{}, ErrNotFound
	}
	return r.Template, nil
}

// ListForTenant implements TenantLister.
func (s *Service) ListForTenant(ctx context.Context, q db.Querier, tenantID string) ([]Template, error) {
	tid, err := uuid.Parse(tenantID)
	if err != nil {
		return []Template{}, nil
	}
	rows, err := q.Query(ctx, `SELECT `+cols+` FROM templates WHERE tenant_id = $1 ORDER BY created_at, id`, tid)
	if err != nil {
		return nil, err
	}
	recs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Record, error) { return scan(r) })
	if err != nil {
		return nil, err
	}
	out := make([]Template, len(recs))
	for i, r := range recs {
		out[i] = r.Template
	}
	return out, nil
}

// ProviderRef implements Directory.
func (s *Service) ProviderRef(ctx context.Context, q db.Querier, templateID, providerAccountID string) (string, error) {
	tid, err1 := uuid.Parse(templateID)
	aid, err2 := uuid.Parse(providerAccountID)
	if err1 != nil || err2 != nil {
		return "", ErrNoProviderRef
	}
	var ext string
	err := q.QueryRow(ctx, `SELECT external_id FROM template_provider_refs WHERE template_id = $1 AND provider_account_id = $2`,
		tid, aid).Scan(&ext)
	if db.IsNotFound(err) {
		return "", ErrNoProviderRef
	}
	return ext, err
}
