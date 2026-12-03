// Package contacts owns the customer phone book (دفترچه تلفن): contacts
// (unique per tenant and canonical mobile) with a name and custom fields,
// groups, field definitions, CSV/XLSX import and CSV export, and the group
// expansion the panel sends through (docs/customer-panel-plan.md §6).
// Owner: portal session (messaging agent).
//
// Every method is scoped by a tenant id: an id of another tenant is
// ErrNotFound.
package contacts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/logx"
	"tekmapayamak/internal/platform/msisdn"
)

// Errors. The portal maps them to problem codes.
var (
	ErrNotFound      = errors.New("contacts: not found")                  // 404 not_found
	ErrContactExists = errors.New("contacts: mobile already in the book") // 409 contact_exists
	ErrGroupExists   = errors.New("contacts: group name taken")           // 409 group_exists
)

// InputError is a validation failure of one field (422 validation_failed,
// or 422 Code itself when Code names a documented domain code such as
// invalid_mobile).
type InputError struct {
	Field, Code, Message string
}

func (e *InputError) Error() string { return "contacts: " + e.Field + ": " + e.Message }

func invalid(field, code, msg string) *InputError {
	return &InputError{Field: field, Code: code, Message: msg}
}

// Limits.
const (
	MaxFields      = 20
	MaxGroups      = 500
	MaxNameLen     = 100
	MaxFieldValue  = 200
	MaxGroupName   = 80
	MaxFieldLabel  = 50
	MaxGroupsPerOp = 50
)

// Lists tells which numbers opted out of a tenant's messages or are
// blacklisted (messaging.Service.Blocked).
type Lists interface {
	Blocked(ctx context.Context, q db.Querier, tenantID string, msisdns []string) (map[string]bool, error)
}

// Service implements the phone book.
type Service struct {
	DB    *pgxpool.Pool
	Clock clock.Clock
	Log   *slog.Logger
	// Lists marks contacts as opted out; nil reports none.
	Lists Lists
}

func (s *Service) now() time.Time {
	if s.Clock == nil {
		return time.Now().UTC()
	}
	return s.Clock.Now().UTC()
}

// Contact is one phone book entry.
type Contact struct {
	ID       string
	TenantID string
	MSISDN   string
	Name     string
	Fields   map[string]string
	GroupIDs []string
	// OptedOut: the number sent لغو۱۱ to one of the tenant's lines, or is
	// blacklisted.
	OptedOut  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Input creates a contact.
type Input struct {
	Mobile   string
	Name     string
	Fields   map[string]string
	GroupIDs []string
}

// Patch changes a contact: nil fields are unchanged. Name "" clears it.
// Fields and GroupIDs replace the current ones.
type Patch struct {
	Name     *string
	Fields   *map[string]string
	GroupIDs *[]string
}

func parseTenant(tenantID string) (uuid.UUID, error) {
	u, err := uuid.Parse(tenantID)
	if err != nil {
		return uuid.Nil, ErrNotFound
	}
	return u, nil
}

// persianLetters folds the Arabic yeh and kaf of Arabic keyboards into
// their Persian forms, so names search and render consistently.
var persianLetters = strings.NewReplacer("ي", "ی", "ى", "ی", "ك", "ک")

// cleanName trims and bounds a name ("" = none).
func cleanName(name string) (string, error) {
	name = persianLetters.Replace(strings.TrimSpace(name))
	if len([]rune(name)) > MaxNameLen {
		return "", invalid("name", "too_long", fmt.Sprintf("at most %d characters", MaxNameLen))
	}
	return name, nil
}

// normalizeMobile canonicalizes a mobile, naming why it is refused.
func normalizeMobile(field, raw string) (string, error) {
	n, err := msisdn.Normalize(raw)
	if err == nil {
		return n, nil
	}
	reason := "invalid_mobile"
	switch {
	case errors.Is(err, msisdn.ErrLandline):
		reason = "landline"
	case errors.Is(err, msisdn.ErrForeign):
		reason = "foreign"
	}
	return "", &InputError{Field: field, Code: "invalid_mobile", Message: "not an Iranian mobile number (" + reason + ")"}
}

// cleanFields checks values against the tenant's field definitions: keys
// must be defined, values at most MaxFieldValue characters; empty values
// are dropped.
func cleanFields(in map[string]string, defined map[string]bool) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range in {
		if !defined[k] {
			return nil, invalid("fields."+k, "unknown_field", "not a custom field of this account")
		}
		v = strings.TrimSpace(v)
		if len([]rune(v)) > MaxFieldValue {
			return nil, invalid("fields."+k, "too_long", fmt.Sprintf("at most %d characters", MaxFieldValue))
		}
		if v != "" {
			out[k] = v
		}
	}
	return out, nil
}

func (s *Service) definedFields(ctx context.Context, q db.Querier, tid uuid.UUID) (map[string]bool, error) {
	rows, err := q.Query(ctx, `SELECT key FROM contact_fields WHERE tenant_id = $1`, tid)
	if err != nil {
		return nil, fmt.Errorf("contacts: fields: %w", err)
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(keys))
	for _, k := range keys {
		out[k] = true
	}
	return out, nil
}

// checkGroups verifies every id names a group of the tenant (ErrNotFound
// otherwise) and returns them deduplicated.
func checkGroups(ctx context.Context, q db.Querier, tid uuid.UUID, groupIDs []string) ([]uuid.UUID, error) {
	out := []uuid.UUID{} // never nil: an empty list is '{}' in SQL, not NULL
	seen := map[uuid.UUID]bool{}
	for _, g := range groupIDs {
		u, err := uuid.Parse(g)
		if err != nil {
			return nil, ErrNotFound
		}
		if !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	var n int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM contact_groups WHERE tenant_id = $1 AND id = ANY($2)`, tid, out).Scan(&n); err != nil {
		return nil, fmt.Errorf("contacts: groups: %w", err)
	}
	if n != len(out) {
		return nil, ErrNotFound
	}
	return out, nil
}

const contactCols = `c.id, c.tenant_id, c.msisdn, coalesce(c.name, ''), c.fields, c.created_at, c.updated_at,
	coalesce((SELECT array_agg(m.group_id::text ORDER BY m.group_id) FROM contact_group_members m WHERE m.contact_id = c.id), '{}')`

func scanContact(row pgx.Row) (Contact, error) {
	var (
		c      Contact
		id, t  uuid.UUID
		fields []byte
	)
	if err := row.Scan(&id, &t, &c.MSISDN, &c.Name, &fields, &c.CreatedAt, &c.UpdatedAt, &c.GroupIDs); err != nil {
		if db.IsNotFound(err) {
			return Contact{}, ErrNotFound
		}
		return Contact{}, err
	}
	c.ID, c.TenantID = id.String(), t.String()
	c.Fields = map[string]string{}
	if len(fields) > 0 {
		if err := json.Unmarshal(fields, &c.Fields); err != nil {
			return Contact{}, fmt.Errorf("contacts: fields: %w", err)
		}
	}
	c.CreatedAt, c.UpdatedAt = c.CreatedAt.UTC(), c.UpdatedAt.UTC()
	return c, nil
}

// markBlocked sets OptedOut on cs.
func (s *Service) markBlocked(ctx context.Context, q db.Querier, tenantID string, cs []Contact) error {
	if s.Lists == nil || len(cs) == 0 {
		return nil
	}
	nums := make([]string, len(cs))
	for i, c := range cs {
		nums[i] = c.MSISDN
	}
	blocked, err := s.Lists.Blocked(ctx, q, tenantID, nums)
	if err != nil {
		return err
	}
	for i := range cs {
		cs[i].OptedOut = blocked[cs[i].MSISDN]
	}
	return nil
}

func (s *Service) get(ctx context.Context, q db.Querier, tid uuid.UUID, id string) (Contact, error) {
	cid, err := uuid.Parse(id)
	if err != nil {
		return Contact{}, ErrNotFound
	}
	c, err := scanContact(q.QueryRow(ctx, `SELECT `+contactCols+` FROM contacts c WHERE c.tenant_id = $1 AND c.id = $2`, tid, cid))
	if err != nil {
		return Contact{}, err
	}
	cs := []Contact{c}
	if err := s.markBlocked(ctx, q, tid.String(), cs); err != nil {
		return Contact{}, err
	}
	return cs[0], nil
}

// Get returns one contact of the tenant.
func (s *Service) Get(ctx context.Context, tenantID, id string) (Contact, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return Contact{}, err
	}
	return s.get(ctx, s.DB, tid, id)
}

// auditView is what the audit log keeps of a contact (no full mobile).
func auditView(c Contact) map[string]any {
	return map[string]any{"id": c.ID, "mobile": logx.MaskMSISDN(c.MSISDN), "name": c.Name, "groupIds": c.GroupIDs}
}

// Create adds a contact (ErrContactExists for a mobile already in the
// book).
func (s *Service) Create(ctx context.Context, tenantID string, in Input) (Contact, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return Contact{}, err
	}
	n, err := normalizeMobile("mobile", in.Mobile)
	if err != nil {
		return Contact{}, err
	}
	name, err := cleanName(in.Name)
	if err != nil {
		return Contact{}, err
	}
	var out Contact
	err = db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		defined, err := s.definedFields(ctx, tx, tid)
		if err != nil {
			return err
		}
		fields, err := cleanFields(in.Fields, defined)
		if err != nil {
			return err
		}
		groups, err := checkGroups(ctx, tx, tid, in.GroupIDs)
		if err != nil {
			return err
		}
		fj, _ := json.Marshal(fields)
		now := s.now()
		id := ids.New()
		_, err = tx.Exec(ctx, `INSERT INTO contacts (id, tenant_id, msisdn, name, fields, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $6)`, id, tid, n, nullStr(name), fj, now)
		if db.IsUniqueViolation(err, "contacts_tenant_msisdn") {
			return ErrContactExists
		}
		if err != nil {
			return fmt.Errorf("contacts: create: %w", err)
		}
		if err := setGroups(ctx, tx, id, groups, now); err != nil {
			return err
		}
		if out, err = s.get(ctx, tx, tid, id.String()); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "contact.create", EntityType: "contact", EntityID: out.ID,
			After: auditView(out), TenantID: tenantID})
	})
	return out, err
}

func setGroups(ctx context.Context, tx pgx.Tx, contactID uuid.UUID, groups []uuid.UUID, now time.Time) error {
	if _, err := tx.Exec(ctx, `DELETE FROM contact_group_members WHERE contact_id = $1 AND NOT (group_id = ANY($2))`,
		contactID, groups); err != nil {
		return fmt.Errorf("contacts: memberships: %w", err)
	}
	if len(groups) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO contact_group_members (group_id, contact_id, added_at)
		SELECT g, $1, $3 FROM unnest($2::uuid[]) g ON CONFLICT DO NOTHING`, contactID, groups, now)
	if err != nil {
		return fmt.Errorf("contacts: memberships: %w", err)
	}
	return nil
}

// Update changes a contact.
func (s *Service) Update(ctx context.Context, tenantID, id string, p Patch) (Contact, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return Contact{}, err
	}
	var out Contact
	err = db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		before, err := s.get(ctx, tx, tid, id)
		if err != nil {
			return err
		}
		cid := uuid.MustParse(before.ID)
		name := before.Name
		if p.Name != nil {
			if name, err = cleanName(*p.Name); err != nil {
				return err
			}
		}
		fields := before.Fields
		if p.Fields != nil {
			defined, err := s.definedFields(ctx, tx, tid)
			if err != nil {
				return err
			}
			if fields, err = cleanFields(*p.Fields, defined); err != nil {
				return err
			}
		}
		now := s.now()
		fj, _ := json.Marshal(fields)
		if _, err := tx.Exec(ctx, `UPDATE contacts SET name = $2, fields = $3, updated_at = $4 WHERE id = $1`,
			cid, nullStr(name), fj, now); err != nil {
			return fmt.Errorf("contacts: update: %w", err)
		}
		if p.GroupIDs != nil {
			groups, err := checkGroups(ctx, tx, tid, *p.GroupIDs)
			if err != nil {
				return err
			}
			if err := setGroups(ctx, tx, cid, groups, now); err != nil {
				return err
			}
		}
		if out, err = s.get(ctx, tx, tid, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "contact.update", EntityType: "contact", EntityID: out.ID,
			Before: auditView(before), After: auditView(out), TenantID: tenantID})
	})
	return out, err
}

// Delete removes one contact.
func (s *Service) Delete(ctx context.Context, tenantID, id string) error {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return err
	}
	cid, err := uuid.Parse(id)
	if err != nil {
		return ErrNotFound
	}
	return db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		var n string
		err := tx.QueryRow(ctx, `DELETE FROM contacts WHERE tenant_id = $1 AND id = $2 RETURNING msisdn`, tid, cid).Scan(&n)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("contacts: delete: %w", err)
		}
		return audit.Record(ctx, tx, s.now(), audit.Entry{Action: "contact.delete", EntityType: "contact", EntityID: id,
			Before: map[string]any{"mobile": logx.MaskMSISDN(n)}, TenantID: tenantID})
	})
}

// DeleteMany removes the tenant's contacts among ids (others are ignored)
// and returns how many were deleted.
func (s *Service) DeleteMany(ctx context.Context, tenantID string, idList []string) (int, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return 0, err
	}
	var us []uuid.UUID
	for _, id := range idList {
		if u, err := uuid.Parse(id); err == nil {
			us = append(us, u)
		}
	}
	n := 0
	err = db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM contacts WHERE tenant_id = $1 AND id = ANY($2)`, tid, us)
		if err != nil {
			return fmt.Errorf("contacts: delete: %w", err)
		}
		n = int(tag.RowsAffected())
		if n == 0 {
			return nil
		}
		return audit.Record(ctx, tx, s.now(), audit.Entry{Action: "contact.delete_many", EntityType: "contact",
			After: map[string]any{"deleted": n}, TenantID: tenantID})
	})
	return n, err
}

// Filter narrows List.
type Filter struct {
	// Query matches a name fragment or a mobile fragment (any digit
	// script; a leading 0 is ignored).
	Query   string
	GroupID string
}

// Page is the result of List.
type Page struct {
	Items []Contact
	// Next is the cursor of the next page ("" on the last).
	Next  string
	Total int
}

// List searches the tenant's contacts, newest first. cursor is the
// previous page's Next.
func (s *Service) List(ctx context.Context, tenantID string, f Filter, limit int, cursor string) (Page, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return Page{}, err
	}
	where := []string{"c.tenant_id = $1"}
	args := []any{tid}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(args))))
	}
	if f.GroupID != "" {
		g, err := uuid.Parse(f.GroupID)
		if err != nil {
			return Page{Items: []Contact{}}, nil
		}
		add("EXISTS (SELECT 1 FROM contact_group_members m WHERE m.contact_id = c.id AND m.group_id = ?)", g)
	}
	if q := persianLetters.Replace(strings.TrimSpace(f.Query)); q != "" {
		name := "%" + escapeLike(q) + "%"
		if digits := mobileFragment(q); digits != "" {
			args = append(args, name, "%"+digits+"%")
			where = append(where, fmt.Sprintf("(c.name ILIKE $%d OR c.msisdn LIKE $%d)", len(args)-1, len(args)))
		} else {
			add("c.name ILIKE ?", name)
		}
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM contacts c WHERE `+cond, args...).Scan(&total); err != nil {
		return Page{}, fmt.Errorf("contacts: count: %w", err)
	}
	if at, key, ok := decodeCursor(cursor); ok {
		args = append(args, at, key)
		cond += fmt.Sprintf(" AND (c.created_at, c.id) < ($%d, $%d)", len(args)-1, len(args))
	} else if cursor != "" {
		return Page{}, ErrInvalidCursor
	}
	args = append(args, limit+1)
	rows, err := s.DB.Query(ctx, `SELECT `+contactCols+` FROM contacts c WHERE `+cond+
		fmt.Sprintf(` ORDER BY c.created_at DESC, c.id DESC LIMIT $%d`, len(args)), args...)
	if err != nil {
		return Page{}, fmt.Errorf("contacts: list: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Contact, error) { return scanContact(r) })
	if err != nil {
		return Page{}, err
	}
	p := Page{Items: items, Total: total}
	if len(items) > limit {
		p.Items = items[:limit]
		last := p.Items[limit-1]
		p.Next = encodeCursor(last.CreatedAt, last.ID)
	}
	if p.Items == nil {
		p.Items = []Contact{}
	}
	if err := s.markBlocked(ctx, s.DB, tenantID, p.Items); err != nil {
		return Page{}, err
	}
	return p, nil
}

// ErrInvalidCursor is returned for a cursor List did not issue.
var ErrInvalidCursor = errors.New("contacts: invalid cursor")

func encodeCursor(t time.Time, id string) string {
	return t.UTC().Format(time.RFC3339Nano) + "|" + id
}

func decodeCursor(c string) (time.Time, uuid.UUID, bool) {
	ts, id, ok := strings.Cut(c, "|")
	if !ok {
		return time.Time{}, uuid.Nil, false
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return time.Time{}, uuid.Nil, false
	}
	u, err := uuid.Parse(id)
	if err != nil {
		return time.Time{}, uuid.Nil, false
	}
	return t, u, true
}

// mobileFragment is the digits of q as they appear in a canonical number
// ("" when q has fewer than 3 digits or other characters than digits and
// separators): Persian digits become ASCII and a leading 0 or +98 / 0098
// prefix is dropped, so "0912 12" finds 98912 12….
func mobileFragment(q string) string {
	q = jalali.NormalizeDigits(q)
	var b strings.Builder
	for _, r := range q {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '+' || r == '(' || r == ')':
		default:
			return ""
		}
	}
	d := b.String()
	switch {
	case strings.HasPrefix(d, "0098"):
		d = d[4:]
	case strings.HasPrefix(d, "98") && len(d) > 10:
		d = d[2:]
	case strings.HasPrefix(d, "0"):
		d = d[1:]
	}
	if len(d) < 3 {
		return ""
	}
	return d
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// sortedKeys returns the keys of m in order.
func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
