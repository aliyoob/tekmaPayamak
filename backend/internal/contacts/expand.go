package contacts

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/db"
)

// Recipient is one contact of an expanded audience.
type Recipient struct {
	MSISDN string
	Name   string
	Fields map[string]string
}

// Audience is the expansion of contact groups for a send.
type Audience struct {
	Recipients []Recipient
	// Truncated: the groups hold more than the limit Expand was given.
	Truncated bool
	// FieldKeys are the tenant's custom field keys (placeholders).
	FieldKeys map[string]bool
}

// Expand returns the contacts of groupIDs (each once, oldest first), at
// most limit of them. Every id must name a group of the tenant
// (ErrNotFound otherwise).
func (s *Service) Expand(ctx context.Context, q db.Querier, tenantID string, groupIDs []string, limit int) (Audience, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return Audience{}, err
	}
	groups, err := checkGroups(ctx, q, tid, groupIDs)
	if err != nil {
		return Audience{}, err
	}
	keys, err := s.definedFields(ctx, q, tid)
	if err != nil {
		return Audience{}, err
	}
	rows, err := q.Query(ctx, `SELECT c.msisdn, coalesce(c.name, ''), c.fields FROM contacts c
		WHERE c.tenant_id = $1 AND EXISTS (SELECT 1 FROM contact_group_members m WHERE m.contact_id = c.id AND m.group_id = ANY($2))
		ORDER BY c.created_at, c.id LIMIT $3`, tid, groups, limit+1)
	if err != nil {
		return Audience{}, fmt.Errorf("contacts: expand: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Recipient, error) {
		var (
			rc Recipient
			fj []byte
		)
		if err := r.Scan(&rc.MSISDN, &rc.Name, &fj); err != nil {
			return rc, err
		}
		rc.Fields = map[string]string{}
		if len(fj) > 0 {
			if err := json.Unmarshal(fj, &rc.Fields); err != nil {
				return rc, err
			}
		}
		return rc, nil
	})
	if err != nil {
		return Audience{}, err
	}
	a := Audience{Recipients: out, FieldKeys: keys}
	if len(out) > limit {
		a.Recipients, a.Truncated = out[:limit], true
	}
	return a, nil
}

// placeholderRE matches {name} and custom field placeholders {key}.
var placeholderRE = regexp.MustCompile(`\{([a-z][a-z0-9_]{0,29})\}`)

// HasPlaceholders reports whether body uses {name} or one of keys, so
// each contact gets its own text.
func HasPlaceholders(body string, keys map[string]bool) bool {
	for _, m := range placeholderRE.FindAllStringSubmatch(body, -1) {
		if m[1] == "name" || keys[m[1]] {
			return true
		}
	}
	return false
}

// Render fills {name} and the custom field placeholders of body for r;
// a missing value becomes "". Other braces are left as they are.
func Render(body string, r Recipient, keys map[string]bool) string {
	return placeholderRE.ReplaceAllStringFunc(body, func(m string) string {
		k := m[1 : len(m)-1]
		switch {
		case k == "name":
			return r.Name
		case keys[k]:
			return r.Fields[k]
		}
		return m
	})
}
