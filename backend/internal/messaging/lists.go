package messaging

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/msisdn"
)

// ErrInvalidMSISDN is returned when a list entry is not a canonical mobile.
var ErrInvalidMSISDN = errors.New("messaging: invalid mobile number")

// BlacklistEntry is one globally blocked number.
type BlacklistEntry struct {
	MSISDN    string
	Reason    string
	Source    string // admin | operator | keyword
	CreatedBy string
	CreatedAt time.Time
}

// OptOut is one tenant-level opt-out.
type OptOut struct {
	TenantID  string
	MSISDN    string
	Source    string // keyword | admin
	CreatedAt time.Time
}

// Page is a cursor page request; Cursor is opaque ("" = first page).
type Page struct {
	Cursor string
	Limit  int
}

// MaxPageLimit is the largest page size the list endpoints accept
// (the specs' `limit` parameter: 1..200, default 50).
const MaxPageLimit = 200

// PageOf builds the Page of a list request's cursor and limit query
// parameters. A limit outside 1..MaxPageLimit is a 400 invalid_request
// naming the parameter (the generated servers do not enforce the specs'
// bounds), rather than being silently clamped.
func PageOf(cursor *string, limit *int) (Page, error) {
	p := Page{}
	if cursor != nil {
		p.Cursor = *cursor
	}
	if limit != nil {
		if *limit < 1 || *limit > MaxPageLimit {
			return Page{}, InvalidQueryParam("limit", "out_of_range", fmt.Sprintf("must be between 1 and %d", MaxPageLimit))
		}
		p.Limit = *limit
	}
	return p, nil
}

// InvalidQueryParam is the 400 invalid_request answer for a query
// parameter the spec does not allow (an unknown enum value, a limit out of
// range).
func InvalidQueryParam(name, code, message string) *httpx.Error {
	return httpx.BadRequest(httpx.CodeInvalidRequest, "Invalid query parameter",
		httpx.FieldError{Field: name, Code: code, Message: message})
}

func (p Page) limit() int {
	switch {
	case p.Limit <= 0:
		return 50
	case p.Limit > 200:
		return 200
	}
	return p.Limit
}

// AddBlacklist adds (or keeps) a number on the global blacklist.
func (s *Service) AddBlacklist(ctx context.Context, q db.Querier, raw, reason, source, actor string) (BlacklistEntry, error) {
	n, err := msisdn.Normalize(raw)
	if err != nil {
		return BlacklistEntry{}, ErrInvalidMSISDN
	}
	e := BlacklistEntry{MSISDN: n, Reason: reason, Source: source, CreatedBy: actor}
	err = q.QueryRow(ctx, `INSERT INTO blacklist (msisdn, reason, source, created_by, created_at) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (msisdn) DO UPDATE SET reason = coalesce(EXCLUDED.reason, blacklist.reason)
		RETURNING coalesce(reason, ''), source, coalesce(created_by::text, ''), created_at`,
		n, nullStr(reason), source, nullUUID(actor), s.Clock.Now()).Scan(&e.Reason, &e.Source, &e.CreatedBy, &e.CreatedAt)
	if err != nil {
		return BlacklistEntry{}, fmt.Errorf("messaging: add blacklist: %w", err)
	}
	return e, nil
}

// RemoveBlacklist deletes a number; ErrNotFound when absent.
func (s *Service) RemoveBlacklist(ctx context.Context, q db.Querier, raw string) error {
	n, err := msisdn.Normalize(raw)
	if err != nil {
		return ErrNotFound
	}
	tag, err := q.Exec(ctx, `DELETE FROM blacklist WHERE msisdn = $1`, n)
	if err != nil {
		return fmt.Errorf("messaging: remove blacklist: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListBlacklist pages the blacklist by number; prefix filters by a
// canonical-number prefix.
func (s *Service) ListBlacklist(ctx context.Context, q db.Querier, prefix string, p Page) ([]BlacklistEntry, string, error) {
	prefix = canonicalPrefix(prefix)
	rows, err := q.Query(ctx, `SELECT msisdn, coalesce(reason, ''), source, coalesce(created_by::text, ''), created_at
		FROM blacklist WHERE msisdn > $1 AND ($2 = '' OR msisdn LIKE $2 || '%') ORDER BY msisdn LIMIT $3`,
		p.Cursor, prefix, p.limit()+1)
	if err != nil {
		return nil, "", fmt.Errorf("messaging: list blacklist: %w", err)
	}
	defer rows.Close()
	var out []BlacklistEntry
	for rows.Next() {
		var e BlacklistEntry
		if err := rows.Scan(&e.MSISDN, &e.Reason, &e.Source, &e.CreatedBy, &e.CreatedAt); err != nil {
			return nil, "", err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > p.limit() {
		out = out[:p.limit()]
		next = out[len(out)-1].MSISDN
	}
	return out, next, nil
}

// AddOptOut records that msisdn opted out of tenantID's advertising.
func (s *Service) AddOptOut(ctx context.Context, q db.Querier, tenantID, raw, source string) (OptOut, error) {
	n, err := msisdn.Normalize(raw)
	if err != nil {
		return OptOut{}, ErrInvalidMSISDN
	}
	if _, err := ids.Parse(tenantID); err != nil {
		return OptOut{}, fmt.Errorf("messaging: tenant id: %w", ErrNotFound)
	}
	o := OptOut{TenantID: tenantID, MSISDN: n}
	err = q.QueryRow(ctx, `INSERT INTO optouts (tenant_id, msisdn, source, created_at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (tenant_id, msisdn) DO UPDATE SET source = optouts.source
		RETURNING source, created_at`, tenantID, n, source, s.Clock.Now()).Scan(&o.Source, &o.CreatedAt)
	if err != nil {
		return OptOut{}, fmt.Errorf("messaging: add optout: %w", err)
	}
	return o, nil
}

// RemoveOptOut deletes an opt-out; ErrNotFound when absent.
func (s *Service) RemoveOptOut(ctx context.Context, q db.Querier, tenantID, raw string) error {
	n, err := msisdn.Normalize(raw)
	if err != nil {
		return ErrNotFound
	}
	if _, err := ids.Parse(tenantID); err != nil {
		return ErrNotFound
	}
	tag, err := q.Exec(ctx, `DELETE FROM optouts WHERE tenant_id = $1 AND msisdn = $2`, tenantID, n)
	if err != nil {
		return fmt.Errorf("messaging: remove optout: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListOptOuts pages opt-outs, newest first.
func (s *Service) ListOptOuts(ctx context.Context, q db.Querier, tenantID, number string, p Page) ([]OptOut, string, error) {
	if number != "" {
		if n, err := msisdn.Normalize(number); err == nil {
			number = n
		}
	}
	if tenantID != "" {
		if _, err := ids.Parse(tenantID); err != nil {
			return nil, "", nil
		}
	}
	at, key, err := decodeCursor(p.Cursor)
	if err != nil {
		return nil, "", err
	}
	rows, err := q.Query(ctx, `SELECT tenant_id, msisdn, source, created_at FROM optouts
		WHERE ($1 = '' OR tenant_id = nullif($1, '')::uuid) AND ($2 = '' OR msisdn = $2)
		  AND ($3::timestamptz IS NULL OR (created_at, tenant_id::text || msisdn) < ($3, $4))
		ORDER BY created_at DESC, tenant_id::text || msisdn DESC LIMIT $5`,
		tenantID, number, at, key, p.limit()+1)
	if err != nil {
		return nil, "", fmt.Errorf("messaging: list optouts: %w", err)
	}
	defer rows.Close()
	var out []OptOut
	for rows.Next() {
		var o OptOut
		if err := rows.Scan(&o.TenantID, &o.MSISDN, &o.Source, &o.CreatedAt); err != nil {
			return nil, "", err
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > p.limit() {
		out = out[:p.limit()]
		last := out[len(out)-1]
		next = encodeCursor(last.CreatedAt, last.TenantID+last.MSISDN)
	}
	return out, next, nil
}

// ContentRules returns every content rule (enabled or not), oldest first.
func (s *Service) ContentRules(ctx context.Context, q db.Querier) ([]ContentRule, error) {
	rows, err := q.Query(ctx, `SELECT id, name, pattern, match, action, scope, enabled FROM content_rules ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("messaging: content rules: %w", err)
	}
	defer rows.Close()
	var out []ContentRule
	for rows.Next() {
		var r ContentRule
		if err := rows.Scan(&r.ID, &r.Name, &r.Pattern, &r.Match, &r.Action, &r.Scope, &r.Enabled); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ContentRuleRecord is a stored rule with timestamps.
type ContentRuleRecord struct {
	ContentRule
	CreatedAt, UpdatedAt time.Time
}

// ContentRulePatch updates a rule (nil = unchanged).
type ContentRulePatch struct {
	Name, Pattern, Match, Action, Scope *string
	Enabled                             *bool
}

// ListContentRuleRecords returns rules with timestamps (admin).
func (s *Service) ListContentRuleRecords(ctx context.Context, q db.Querier) ([]ContentRuleRecord, error) {
	rows, err := q.Query(ctx, `SELECT id, name, pattern, match, action, scope, enabled, created_at, updated_at
		FROM content_rules ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("messaging: content rules: %w", err)
	}
	defer rows.Close()
	var out []ContentRuleRecord
	for rows.Next() {
		var r ContentRuleRecord
		if err := rows.Scan(&r.ID, &r.Name, &r.Pattern, &r.Match, &r.Action, &r.Scope, &r.Enabled, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CreateContentRule validates and stores a rule.
func (s *Service) CreateContentRule(ctx context.Context, q db.Querier, r ContentRule) (ContentRuleRecord, error) {
	r.ID = ids.NewString()
	r.Name, r.Pattern = strings.TrimSpace(r.Name), strings.TrimSpace(r.Pattern)
	if err := validateContentRule(r); err != nil {
		return ContentRuleRecord{}, err
	}
	now := s.Clock.Now()
	_, err := q.Exec(ctx, `INSERT INTO content_rules (id, name, pattern, match, action, scope, enabled, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$8)`, r.ID, r.Name, r.Pattern, r.Match, r.Action, r.Scope, r.Enabled, now)
	if err != nil {
		return ContentRuleRecord{}, fmt.Errorf("messaging: create content rule: %w", err)
	}
	return ContentRuleRecord{ContentRule: r, CreatedAt: now, UpdatedAt: now}, nil
}

// UpdateContentRule applies p.
func (s *Service) UpdateContentRule(ctx context.Context, q db.Querier, id string, p ContentRulePatch) (ContentRuleRecord, error) {
	if _, err := ids.Parse(id); err != nil {
		return ContentRuleRecord{}, ErrNotFound
	}
	var r ContentRuleRecord
	err := q.QueryRow(ctx, `SELECT id, name, pattern, match, action, scope, enabled, created_at, updated_at
		FROM content_rules WHERE id = $1`, id).Scan(&r.ID, &r.Name, &r.Pattern, &r.Match, &r.Action, &r.Scope,
		&r.Enabled, &r.CreatedAt, &r.UpdatedAt)
	if db.IsNotFound(err) {
		return ContentRuleRecord{}, ErrNotFound
	}
	if err != nil {
		return ContentRuleRecord{}, fmt.Errorf("messaging: get content rule: %w", err)
	}
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	set(&r.Name, p.Name)
	set(&r.Pattern, p.Pattern)
	set(&r.Match, p.Match)
	set(&r.Action, p.Action)
	set(&r.Scope, p.Scope)
	if p.Enabled != nil {
		r.Enabled = *p.Enabled
	}
	if err := validateContentRule(r.ContentRule); err != nil {
		return ContentRuleRecord{}, err
	}
	r.UpdatedAt = s.Clock.Now()
	_, err = q.Exec(ctx, `UPDATE content_rules SET name=$2, pattern=$3, match=$4, action=$5, scope=$6, enabled=$7, updated_at=$8
		WHERE id=$1`, r.ID, r.Name, r.Pattern, r.Match, r.Action, r.Scope, r.Enabled, r.UpdatedAt)
	if err != nil {
		return ContentRuleRecord{}, fmt.Errorf("messaging: update content rule: %w", err)
	}
	return r, nil
}

// DeleteContentRule removes a rule.
func (s *Service) DeleteContentRule(ctx context.Context, q db.Querier, id string) error {
	if _, err := ids.Parse(id); err != nil {
		return ErrNotFound
	}
	tag, err := q.Exec(ctx, `DELETE FROM content_rules WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("messaging: delete content rule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// LastSenderTenant returns the tenant that most recently sent from line to
// number within the last since duration ("" when none). The inbound module
// uses it to attribute an opt-out received on a shared line.
func (s *Service) LastSenderTenant(ctx context.Context, q db.Querier, line, number string, since time.Duration) (string, error) {
	var t string
	err := q.QueryRow(ctx, `SELECT tenant_id::text FROM messages WHERE msisdn = $1 AND line_number = $2 AND live
		AND created_at > $3 ORDER BY created_at DESC LIMIT 1`, number, line, s.Clock.Now().Add(-since)).Scan(&t)
	if db.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("messaging: last sender: %w", err)
	}
	return t, nil
}

// canonicalPrefix turns a partial number typed in any usual form ("0912",
// "+98912", "۰۹۱۲", "912") into a prefix of the canonical "98…" form.
func canonicalPrefix(p string) string {
	if p == "" {
		return ""
	}
	if n, err := msisdn.Normalize(p); err == nil {
		return n
	}
	var b strings.Builder
	for _, r := range jalali.NormalizeDigits(p) {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	switch {
	case strings.HasPrefix(d, "0098"):
		return d[2:]
	case strings.HasPrefix(d, "98"):
		return d
	case strings.HasPrefix(d, "0"):
		return "98" + d[1:]
	case strings.HasPrefix(d, "9"):
		return "98" + d
	}
	return d
}

func nullUUID(s string) *string {
	if _, err := ids.Parse(s); err != nil {
		return nil
	}
	return &s
}
