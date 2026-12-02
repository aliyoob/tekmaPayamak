package contacts

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
)

// Group is a named set of contacts.
type Group struct {
	ID        string
	TenantID  string
	Name      string
	Size      int
	CreatedAt time.Time
}

const groupCols = `g.id::text, g.tenant_id::text, g.name, g.created_at,
	(SELECT count(*) FROM contact_group_members m WHERE m.group_id = g.id)`

func scanGroup(row pgx.Row) (Group, error) {
	var g Group
	if err := row.Scan(&g.ID, &g.TenantID, &g.Name, &g.CreatedAt, &g.Size); err != nil {
		if db.IsNotFound(err) {
			return Group{}, ErrNotFound
		}
		return Group{}, err
	}
	g.CreatedAt = g.CreatedAt.UTC()
	return g, nil
}

// ListGroups returns the tenant's groups by name (at most MaxGroups).
func (s *Service) ListGroups(ctx context.Context, tenantID string) ([]Group, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return []Group{}, nil
	}
	rows, err := s.DB.Query(ctx, `SELECT `+groupCols+` FROM contact_groups g WHERE g.tenant_id = $1
		ORDER BY lower(g.name), g.id LIMIT $2`, tid, MaxGroups)
	if err != nil {
		return nil, fmt.Errorf("contacts: groups: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Group, error) { return scanGroup(r) })
}

func (s *Service) getGroup(ctx context.Context, q db.Querier, tid uuid.UUID, id string) (Group, error) {
	gid, err := uuid.Parse(id)
	if err != nil {
		return Group{}, ErrNotFound
	}
	return scanGroup(q.QueryRow(ctx, `SELECT `+groupCols+` FROM contact_groups g WHERE g.tenant_id = $1 AND g.id = $2`, tid, gid))
}

// GetGroup returns one group of the tenant.
func (s *Service) GetGroup(ctx context.Context, tenantID, id string) (Group, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return Group{}, err
	}
	return s.getGroup(ctx, s.DB, tid, id)
}

func cleanGroupName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > MaxGroupName {
		return "", invalid("name", "invalid_length", fmt.Sprintf("1 to %d characters", MaxGroupName))
	}
	return name, nil
}

// CreateGroup adds a group (ErrGroupExists for a name in use).
func (s *Service) CreateGroup(ctx context.Context, tenantID, name string) (Group, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return Group{}, err
	}
	if name, err = cleanGroupName(name); err != nil {
		return Group{}, err
	}
	var out Group
	err = db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM contact_groups WHERE tenant_id = $1`, tid).Scan(&n); err != nil {
			return err
		}
		if n >= MaxGroups {
			return invalid("name", "too_many_groups", fmt.Sprintf("at most %d groups", MaxGroups))
		}
		now := s.now()
		id := ids.New()
		_, err := tx.Exec(ctx, `INSERT INTO contact_groups (id, tenant_id, name, created_at, updated_at) VALUES ($1, $2, $3, $4, $4)`,
			id, tid, name, now)
		if db.IsUniqueViolation(err, "contact_groups_tenant_name") {
			return ErrGroupExists
		}
		if err != nil {
			return fmt.Errorf("contacts: create group: %w", err)
		}
		if out, err = s.getGroup(ctx, tx, tid, id.String()); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "contact_group.create", EntityType: "contact_group",
			EntityID: out.ID, After: map[string]any{"name": name}, TenantID: tenantID})
	})
	return out, err
}

// RenameGroup renames a group.
func (s *Service) RenameGroup(ctx context.Context, tenantID, id, name string) (Group, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return Group{}, err
	}
	if name, err = cleanGroupName(name); err != nil {
		return Group{}, err
	}
	var out Group
	err = db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		before, err := s.getGroup(ctx, tx, tid, id)
		if err != nil {
			return err
		}
		now := s.now()
		_, err = tx.Exec(ctx, `UPDATE contact_groups SET name = $2, updated_at = $3 WHERE id = $1`, uuid.MustParse(before.ID), name, now)
		if db.IsUniqueViolation(err, "contact_groups_tenant_name") {
			return ErrGroupExists
		}
		if err != nil {
			return fmt.Errorf("contacts: rename group: %w", err)
		}
		if out, err = s.getGroup(ctx, tx, tid, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "contact_group.rename", EntityType: "contact_group",
			EntityID: out.ID, Before: map[string]any{"name": before.Name}, After: map[string]any{"name": name}, TenantID: tenantID})
	})
	return out, err
}

// DeleteGroup removes a group; its contacts stay in the book.
func (s *Service) DeleteGroup(ctx context.Context, tenantID, id string) error {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return err
	}
	gid, err := uuid.Parse(id)
	if err != nil {
		return ErrNotFound
	}
	return db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, `DELETE FROM contact_groups WHERE tenant_id = $1 AND id = $2 RETURNING name`, tid, gid).Scan(&name)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("contacts: delete group: %w", err)
		}
		return audit.Record(ctx, tx, s.now(), audit.Entry{Action: "contact_group.delete", EntityType: "contact_group",
			EntityID: id, Before: map[string]any{"name": name}, TenantID: tenantID})
	})
}

// Field is a custom contact field definition.
type Field struct {
	Key   string
	Label string
}

var fieldKeyRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,29}$`)

// reservedKeys cannot be custom fields: {name} is the contact's name and
// the import reads the mobile from these headers.
var reservedKeys = map[string]bool{"name": true, "mobile": true, "phone": true, "msisdn": true, "number": true}

// ListFields returns the tenant's field definitions in order.
func (s *Service) ListFields(ctx context.Context, tenantID string) ([]Field, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return []Field{}, nil
	}
	return listFields(ctx, s.DB, tid)
}

func listFields(ctx context.Context, q db.Querier, tid uuid.UUID) ([]Field, error) {
	rows, err := q.Query(ctx, `SELECT key, label FROM contact_fields WHERE tenant_id = $1 ORDER BY position, key`, tid)
	if err != nil {
		return nil, fmt.Errorf("contacts: fields: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Field, error) {
		var f Field
		err := r.Scan(&f.Key, &f.Label)
		return f, err
	})
}

// ReplaceFields replaces the field definitions (at most MaxFields, keys
// unique). Values of removed fields are removed from every contact.
func (s *Service) ReplaceFields(ctx context.Context, tenantID string, fields []Field) ([]Field, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return nil, err
	}
	if len(fields) > MaxFields {
		return nil, invalid("items", "too_many", fmt.Sprintf("at most %d fields", MaxFields))
	}
	seen := map[string]bool{}
	for i, f := range fields {
		field := fmt.Sprintf("items.%d", i)
		f.Label = strings.TrimSpace(f.Label)
		fields[i].Label = f.Label
		switch {
		case !fieldKeyRE.MatchString(f.Key):
			return nil, invalid(field+".key", "invalid_key", "lowercase letters, digits and _, starting with a letter")
		case reservedKeys[f.Key]:
			return nil, invalid(field+".key", "reserved_key", "this key is reserved")
		case seen[f.Key]:
			return nil, invalid(field+".key", "duplicate", "keys must be unique")
		case f.Label == "" || len([]rune(f.Label)) > MaxFieldLabel:
			return nil, invalid(field+".label", "invalid_length", fmt.Sprintf("1 to %d characters", MaxFieldLabel))
		}
		seen[f.Key] = true
	}
	var out []Field
	err = db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		before, err := listFields(ctx, tx, tid)
		if err != nil {
			return err
		}
		var removed []string
		for _, f := range before {
			if !seen[f.Key] {
				removed = append(removed, f.Key)
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM contact_fields WHERE tenant_id = $1`, tid); err != nil {
			return err
		}
		for i, f := range fields {
			if _, err := tx.Exec(ctx, `INSERT INTO contact_fields (tenant_id, key, label, position) VALUES ($1, $2, $3, $4)`,
				tid, f.Key, f.Label, i); err != nil {
				return fmt.Errorf("contacts: save fields: %w", err)
			}
		}
		if len(removed) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE contacts SET fields = fields - $2::text[], updated_at = $3
				WHERE tenant_id = $1 AND fields ?| $2::text[]`, tid, removed, s.now()); err != nil {
				return fmt.Errorf("contacts: drop field values: %w", err)
			}
		}
		if out, err = listFields(ctx, tx, tid); err != nil {
			return err
		}
		return audit.Record(ctx, tx, s.now(), audit.Entry{Action: "contact_fields.replace", EntityType: "contact_fields",
			EntityID: tenantID, Before: map[string]any{"items": before}, After: map[string]any{"items": out}, TenantID: tenantID})
	})
	return out, err
}
