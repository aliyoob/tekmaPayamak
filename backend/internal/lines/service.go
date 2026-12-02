package lines

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
	ErrExists            = errors.New("lines: number exists")                 // 409 line_exists
	ErrVoiceInbound      = errors.New("lines: inbound is only for sms lines") // 422 validation_failed (inbound)
	ErrInvalidAssignment = errors.New("lines: tenant together with shared")   // 422 invalid_assignment
	ErrInvalidInput      = errors.New("lines: invalid input")                 // 422 validation_failed
)

// Valid reports whether c is defined.
func (c Class) Valid() bool { return c == ClassAdvertising || c == ClassService || c == ClassOTP }

// Valid reports whether t is defined.
func (t Type) Valid() bool { return t == TypeSMS || t == TypeVoice }

// Valid reports whether s is defined.
func (s Status) Valid() bool { return s == StatusActive || s == StatusInactive || s == StatusExpired }

// DefaultInbound is the inbound default for a new line of type t.
func DefaultInbound(t Type) bool { return t == TypeSMS }

// Record is the admin view of a line (core.yaml Line).
type Record struct {
	Line
	ExpiresAt time.Time // zero = none
	Note      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Service implements Directory and the admin operations on lines.
type Service struct {
	pool  *pgxpool.Pool
	clock clock.Clock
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

const lineCols = `id, number, type, class, status, coalesce(tenant_id::text, ''), shared, inbound,
	provider_account_ids, expires_at, coalesce(note, ''), created_at, updated_at`

func scanLine(row pgx.Row) (Record, error) {
	var r Record
	var id uuid.UUID
	var typ, class, status string
	var accounts []uuid.UUID
	var expires *time.Time
	if err := row.Scan(&id, &r.Number, &typ, &class, &status, &r.TenantID, &r.Shared, &r.Inbound,
		&accounts, &expires, &r.Note, &r.CreatedAt, &r.UpdatedAt); err != nil {
		if db.IsNotFound(err) {
			return Record{}, ErrNotFound
		}
		return Record{}, err
	}
	r.ID, r.Type, r.Class, r.Status = id.String(), Type(typ), Class(class), Status(status)
	r.ProviderAccountIDs = make([]string, len(accounts))
	for i, a := range accounts {
		r.ProviderAccountIDs[i] = a.String()
	}
	if expires != nil {
		r.ExpiresAt = expires.UTC()
	}
	r.CreatedAt, r.UpdatedAt = r.CreatedAt.UTC(), r.UpdatedAt.UTC()
	return r, nil
}

func uuids(in []string) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(in))
	for _, s := range in {
		u, err := uuid.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("%w: provider account id", ErrInvalidInput)
		}
		if !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	return out, nil
}

// GetRecord returns line id, or ErrNotFound.
func (s *Service) GetRecord(ctx context.Context, q db.Querier, id string) (Record, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return Record{}, ErrNotFound
	}
	return scanLine(q.QueryRow(ctx, `SELECT `+lineCols+` FROM sender_lines WHERE id = $1`, uid))
}

// Filter narrows List; zero fields are ignored.
type Filter struct {
	Search            string // number substring
	TenantID          string
	ProviderAccountID string
	Class             Class
	Type              Type
	Status            Status
}

// List returns lines newest first.
func (s *Service) List(ctx context.Context, q db.Querier, f Filter, limit int, after string) ([]Record, string, error) {
	var afterID *uuid.UUID
	if after != "" {
		u, err := uuid.Parse(after)
		if err != nil {
			return nil, "", ErrInvalidInput
		}
		afterID = &u
	}
	var like any
	if f.Search = strings.TrimSpace(f.Search); f.Search != "" {
		like = "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(f.Search) + "%"
	}
	rows, err := q.Query(ctx, `SELECT `+lineCols+` FROM sender_lines
		WHERE ($1::text IS NULL OR number LIKE $1)
		  AND ($2::uuid IS NULL OR tenant_id = $2)
		  AND ($3::uuid IS NULL OR $3 = ANY (provider_account_ids))
		  AND ($4::text IS NULL OR class = $4)
		  AND ($5::text IS NULL OR type = $5)
		  AND ($6::text IS NULL OR status = $6)
		  AND ($7::uuid IS NULL OR id < $7)
		ORDER BY id DESC LIMIT $8`,
		like, nullUUID(f.TenantID), nullUUID(f.ProviderAccountID), nullStr(string(f.Class)), nullStr(string(f.Type)),
		nullStr(string(f.Status)), afterID, limit+1)
	if err != nil {
		return nil, "", err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Record, error) { return scanLine(r) })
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

// CreateInput is a new line. Inbound nil = DefaultInbound(Type).
type CreateInput struct {
	Number             string
	Type               Type
	Class              Class
	ProviderAccountIDs []string
	Inbound            *bool
	ExpiresAt          time.Time
	Note               string
}

// Create adds a line (status active, unassigned).
func (s *Service) Create(ctx context.Context, in CreateInput) (Record, error) {
	return s.create(ctx, in, StatusActive, "line.create")
}

func (s *Service) create(ctx context.Context, in CreateInput, status Status, action string) (Record, error) {
	inbound := DefaultInbound(in.Type)
	if in.Inbound != nil {
		inbound = *in.Inbound
	}
	if inbound && in.Type != TypeSMS {
		return Record{}, ErrVoiceInbound
	}
	accounts, err := uuids(in.ProviderAccountIDs)
	if err != nil {
		return Record{}, err
	}
	now := s.now()
	var out Record
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		out, err = insertLine(ctx, tx, in, status, inbound, accounts, now)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: action, EntityType: "line", EntityID: out.ID, After: out})
	})
	return out, err
}

func insertLine(ctx context.Context, tx pgx.Tx, in CreateInput, status Status, inbound bool, accounts []uuid.UUID, now time.Time) (Record, error) {
	id := ids.New()
	var expires any
	if !in.ExpiresAt.IsZero() {
		expires = in.ExpiresAt.UTC()
	}
	_, err := tx.Exec(ctx, `INSERT INTO sender_lines (id, number, type, class, status, inbound, provider_account_ids,
			expires_at, note, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10)`,
		id, strings.TrimSpace(in.Number), string(in.Type), string(in.Class), string(status), inbound, accounts,
		expires, nullStr(in.Note), now)
	if db.IsUniqueViolation(err, "sender_lines_number_key") {
		return Record{}, ErrExists
	}
	if err != nil {
		return Record{}, err
	}
	return scanLine(tx.QueryRow(ctx, `SELECT `+lineCols+` FROM sender_lines WHERE id = $1`, id))
}

// Patch updates a line; nil fields are unchanged. ExpiresAt/Note use
// Clear* to set NULL.
type Patch struct {
	Class              *Class
	Status             *Status
	Inbound            *bool
	ProviderAccountIDs []string // nil = unchanged
	ExpiresAt          *time.Time
	ClearExpiresAt     bool
	Note               *string
	ClearNote          bool
}

// Update applies p.
func (s *Service) Update(ctx context.Context, id string, p Patch) (Record, error) {
	now := s.now()
	var out Record
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		before, err := s.lock(ctx, tx, id)
		if err != nil {
			return err
		}
		set := []string{"updated_at = $2"}
		args := []any{before.ID, now}
		add := func(col string, v any) {
			args = append(args, v)
			set = append(set, fmt.Sprintf("%s = $%d", col, len(args)))
		}
		if p.Class != nil {
			add("class", string(*p.Class))
		}
		if p.Status != nil {
			add("status", string(*p.Status))
		}
		if p.Inbound != nil {
			if *p.Inbound && before.Type != TypeSMS {
				return ErrVoiceInbound
			}
			add("inbound", *p.Inbound)
		}
		if p.ProviderAccountIDs != nil {
			accounts, err := uuids(p.ProviderAccountIDs)
			if err != nil {
				return err
			}
			add("provider_account_ids", accounts)
		}
		switch {
		case p.ClearExpiresAt:
			add("expires_at", nil)
		case p.ExpiresAt != nil:
			add("expires_at", p.ExpiresAt.UTC())
		}
		switch {
		case p.ClearNote:
			add("note", nil)
		case p.Note != nil:
			add("note", nullStr(*p.Note))
		}
		if _, err := tx.Exec(ctx, `UPDATE sender_lines SET `+strings.Join(set, ", ")+` WHERE id = $1`, args...); err != nil {
			return err
		}
		if out, err = s.GetRecord(ctx, tx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "line.update", EntityType: "line", EntityID: id, Before: before, After: out})
	})
	return out, err
}

func (s *Service) lock(ctx context.Context, tx pgx.Tx, id string) (Record, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return Record{}, ErrNotFound
	}
	return scanLine(tx.QueryRow(ctx, `SELECT `+lineCols+` FROM sender_lines WHERE id = $1 FOR UPDATE`, uid))
}

// Assign replaces the assignment: tenantID != "" dedicates, shared puts the
// line in the shared pool, neither unassigns. Both → ErrInvalidAssignment.
func (s *Service) Assign(ctx context.Context, id, tenantID string, shared bool) (Record, error) {
	if tenantID != "" && shared {
		return Record{}, ErrInvalidAssignment
	}
	now := s.now()
	var out Record
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		before, err := s.lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sender_lines SET tenant_id = $2, shared = $3, updated_at = $4 WHERE id = $1`,
			before.ID, nullUUID(tenantID), shared, now); err != nil {
			return err
		}
		if out, err = s.GetRecord(ctx, tx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "line.assign", EntityType: "line", EntityID: id,
			Before: map[string]any{"tenantId": before.TenantID, "shared": before.Shared},
			After:  map[string]any{"tenantId": out.TenantID, "shared": out.Shared}})
	})
	return out, err
}

// FirstActiveForAccount returns the first active SMS line (by number)
// linked to providerAccountID, or ErrNotFound.
func (s *Service) FirstActiveForAccount(ctx context.Context, q db.Querier, providerAccountID string) (Record, error) {
	uid, err := uuid.Parse(providerAccountID)
	if err != nil {
		return Record{}, ErrNotFound
	}
	return scanLine(q.QueryRow(ctx, `SELECT `+lineCols+` FROM sender_lines
		WHERE status = 'active' AND type = 'sms' AND $1 = ANY (provider_account_ids)
		ORDER BY number LIMIT 1`, uid))
}

// ---------------------------------------------------------------- sync

// UpstreamLine is one line reported by a provider.
type UpstreamLine struct {
	Number string
	Type   Type
}

// SyncItem is one line in a sync result; LineID is "" for a dry-run
// creation.
type SyncItem struct {
	Number string
	Type   Type
	LineID string
}

// SyncResult reports what Sync changed (core.yaml LineSyncResult).
type SyncResult struct {
	Created   []SyncItem
	Linked    []SyncItem
	Missing   []SyncItem
	Unchanged int
}

// Sync merges an account's upstream line list into the inventory (see
// core.yaml syncProviderLines). With dryRun nothing is written.
func (s *Service) Sync(ctx context.Context, providerAccountID string, upstream []UpstreamLine, defaultClass Class, dryRun bool) (SyncResult, error) {
	acc, err := uuid.Parse(providerAccountID)
	if err != nil {
		return SyncResult{}, ErrInvalidInput
	}
	now := s.now()
	var res SyncResult
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		listed := map[string]bool{}
		for _, u := range upstream {
			num := strings.TrimSpace(u.Number)
			if num == "" || listed[num] {
				continue
			}
			listed[num] = true
			ex, err := scanLine(tx.QueryRow(ctx, `SELECT `+lineCols+` FROM sender_lines WHERE number = $1 FOR UPDATE`, num))
			switch {
			case errors.Is(err, ErrNotFound):
				item := SyncItem{Number: num, Type: u.Type}
				if !dryRun {
					rec, err := insertLine(ctx, tx, CreateInput{Number: num, Type: u.Type, Class: defaultClass}, StatusInactive,
						DefaultInbound(u.Type), []uuid.UUID{acc}, now)
					if err != nil {
						return err
					}
					item.LineID = rec.ID
				}
				res.Created = append(res.Created, item)
			case err != nil:
				return err
			case slices.Contains(ex.ProviderAccountIDs, acc.String()):
				res.Unchanged++
			default:
				if !dryRun {
					if _, err := tx.Exec(ctx, `UPDATE sender_lines SET provider_account_ids = array_append(provider_account_ids, $2),
						updated_at = $3 WHERE id = $1`, ex.ID, acc, now); err != nil {
						return err
					}
				}
				res.Linked = append(res.Linked, SyncItem{Number: num, Type: ex.Type, LineID: ex.ID})
			}
		}
		rows, err := tx.Query(ctx, `SELECT `+lineCols+` FROM sender_lines WHERE $1 = ANY (provider_account_ids) ORDER BY number`, acc)
		if err != nil {
			return err
		}
		linked, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Record, error) { return scanLine(r) })
		if err != nil {
			return err
		}
		for _, l := range linked {
			if !listed[l.Number] {
				res.Missing = append(res.Missing, SyncItem{Number: l.Number, Type: l.Type, LineID: l.ID})
			}
		}
		if dryRun {
			return nil
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "line.sync", EntityType: "provider_account", EntityID: acc.String(),
			After: map[string]any{"created": len(res.Created), "linked": len(res.Linked), "missing": len(res.Missing), "unchanged": res.Unchanged}})
	})
	return res, err
}

// ---------------------------------------------------------------- Directory

// ResolveForTenant implements Directory.
func (s *Service) ResolveForTenant(ctx context.Context, q db.Querier, tenantID, number string) (Line, error) {
	r, err := s.byNumber(ctx, q, number)
	if err != nil {
		return Line{}, err
	}
	if !(r.Shared || (r.TenantID != "" && r.TenantID == tenantID)) {
		return Line{}, ErrNotAllowed
	}
	if !s.usable(r) {
		return Line{}, ErrLineInactive
	}
	return r.Line, nil
}

// usable: active and not past its expiry.
func (s *Service) usable(r Record) bool {
	return r.Status == StatusActive && (r.ExpiresAt.IsZero() || r.ExpiresAt.After(s.now()))
}

// Default implements Directory: the tenant's oldest usable dedicated line
// of the class and type, else the oldest usable shared one.
func (s *Service) Default(ctx context.Context, q db.Querier, tenantID string, class Class, typ Type) (Line, error) {
	tid, err := uuid.Parse(tenantID)
	if err != nil {
		return Line{}, ErrNotFound
	}
	r, err := scanLine(q.QueryRow(ctx, `SELECT `+lineCols+` FROM sender_lines
		WHERE class = $2 AND type = $3 AND status = 'active' AND (expires_at IS NULL OR expires_at > $4)
		  AND (tenant_id = $1 OR shared)
		ORDER BY (tenant_id = $1) DESC NULLS LAST, created_at, id LIMIT 1`, tid, string(class), string(typ), s.now()))
	if err != nil {
		return Line{}, err
	}
	return r.Line, nil
}

func (s *Service) byNumber(ctx context.Context, q db.Querier, number string) (Record, error) {
	return scanLine(q.QueryRow(ctx, `SELECT `+lineCols+` FROM sender_lines WHERE number = $1`, strings.TrimSpace(number)))
}

// ByNumber implements Directory.
func (s *Service) ByNumber(ctx context.Context, q db.Querier, number string) (Line, error) {
	r, err := s.byNumber(ctx, q, number)
	if err != nil {
		return Line{}, err
	}
	return r.Line, nil
}

// ListInbound implements Directory.
func (s *Service) ListInbound(ctx context.Context, q db.Querier, providerAccountID string) ([]Line, error) {
	acc, err := uuid.Parse(providerAccountID)
	if err != nil {
		return []Line{}, nil
	}
	return collectLines(q.Query(ctx, `SELECT `+lineCols+` FROM sender_lines
		WHERE status = 'active' AND type = 'sms' AND inbound AND $1 = ANY (provider_account_ids)
		ORDER BY number`, acc))
}

// ListForTenant implements TenantLister. The filter is ResolveForTenant's
// (shared, or dedicated to tenantID, and usable), so a tenantID that is
// not a UUID gets the shared lines only.
func (s *Service) ListForTenant(ctx context.Context, q db.Querier, tenantID string) ([]Line, error) {
	var tid any
	if u, err := uuid.Parse(tenantID); err == nil {
		tid = u
	}
	return collectLines(q.Query(ctx, `SELECT `+lineCols+` FROM sender_lines
		WHERE status = 'active' AND (expires_at IS NULL OR expires_at > $2)
		  AND (shared OR ($1::uuid IS NOT NULL AND tenant_id = $1))
		ORDER BY number`, tid, s.now()))
}

// collectLines scans the rows of a lineCols query into Lines (an empty,
// non-nil slice when there are none).
func collectLines(rows pgx.Rows, err error) ([]Line, error) {
	if err != nil {
		return nil, err
	}
	recs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Record, error) { return scanLine(r) })
	if err != nil {
		return nil, err
	}
	out := make([]Line, len(recs))
	for i, r := range recs {
		out[i] = r.Line
	}
	return out, nil
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullUUID(s string) any {
	if s == "" {
		return nil
	}
	u, err := uuid.Parse(s)
	if err != nil {
		return nil
	}
	return u
}
