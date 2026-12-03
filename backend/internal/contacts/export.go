package contacts

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// exportBatch is how many contacts Export reads per query.
const exportBatch = 1000

// Export writes the tenant's phone book (or one group, ErrNotFound for a
// group of another tenant) to w as CSV in UTF-8 with a BOM, so Excel opens
// it: mobile, name, the custom fields by label, the groups and whether
// the number opted out. The headers are those Import recognizes, so the
// file imports back.
func (s *Service) Export(ctx context.Context, tenantID, groupID string, w io.Writer) error {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return err
	}
	var gid *uuid.UUID
	if groupID != "" {
		if _, err := s.getGroup(ctx, s.DB, tid, groupID); err != nil {
			return err
		}
		u := uuid.MustParse(groupID)
		gid = &u
	}
	fields, err := listFields(ctx, s.DB, tid)
	if err != nil {
		return err
	}
	groups, err := s.ListGroups(ctx, tenantID)
	if err != nil {
		return err
	}
	groupName := make(map[string]string, len(groups))
	for _, g := range groups {
		groupName[g.ID] = g.Name
	}

	if _, err := io.WriteString(w, "\xef\xbb\xbf"); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	header := []string{"موبایل", "نام"}
	for _, f := range fields {
		header = append(header, f.Label)
	}
	header = append(header, "گروه‌ها", "انصراف")
	if err := cw.Write(header); err != nil {
		return err
	}

	var (
		afterAt time.Time
		afterID = uuid.Nil
		first   = true
	)
	for {
		rows, err := s.DB.Query(ctx, `SELECT c.id, c.msisdn, coalesce(c.name, ''), c.fields, c.created_at,
				coalesce((SELECT array_agg(m.group_id::text) FROM contact_group_members m WHERE m.contact_id = c.id), '{}')
			FROM contacts c
			WHERE c.tenant_id = $1
			  AND ($2::uuid IS NULL OR EXISTS (SELECT 1 FROM contact_group_members m WHERE m.contact_id = c.id AND m.group_id = $2))
			  AND ($3 OR (c.created_at, c.id) > ($4, $5))
			ORDER BY c.created_at, c.id LIMIT $6`, tid, gid, first, afterAt, afterID, exportBatch)
		if err != nil {
			return fmt.Errorf("contacts: export: %w", err)
		}
		type rec struct {
			c      Contact
			groups []string
		}
		batch, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rec, error) {
			var (
				x  rec
				fj []byte
				id uuid.UUID
			)
			if err := r.Scan(&id, &x.c.MSISDN, &x.c.Name, &fj, &x.c.CreatedAt, &x.groups); err != nil {
				return x, err
			}
			x.c.ID = id.String()
			x.c.Fields = map[string]string{}
			if len(fj) > 0 {
				if err := json.Unmarshal(fj, &x.c.Fields); err != nil {
					return x, err
				}
			}
			return x, nil
		})
		if err != nil {
			return fmt.Errorf("contacts: export: %w", err)
		}
		if len(batch) == 0 {
			break
		}
		cs := make([]Contact, len(batch))
		for i, x := range batch {
			cs[i] = x.c
		}
		if err := s.markBlocked(ctx, s.DB, tenantID, cs); err != nil {
			return err
		}
		for i, x := range batch {
			line := []string{x.c.MSISDN, csvSafe(x.c.Name)}
			for _, f := range fields {
				line = append(line, csvSafe(x.c.Fields[f.Key]))
			}
			var names []string
			for _, g := range x.groups {
				if n, ok := groupName[g]; ok {
					names = append(names, n)
				}
			}
			opted := "خیر"
			if cs[i].OptedOut {
				opted = "بله"
			}
			line = append(line, csvSafe(strings.Join(names, "، ")), opted)
			if err := cw.Write(line); err != nil {
				return err
			}
		}
		cw.Flush()
		if err := cw.Error(); err != nil {
			return err
		}
		last := batch[len(batch)-1].c
		afterAt, afterID, first = last.CreatedAt, uuid.MustParse(last.ID), false
		if len(batch) < exportBatch {
			break
		}
	}
	cw.Flush()
	return cw.Error()
}

// csvSafe neutralizes spreadsheet formulas in user-entered text (CSV
// injection): a value starting with = + - @ gets a leading apostrophe.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
