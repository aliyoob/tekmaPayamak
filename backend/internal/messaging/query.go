package messaging

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/providers"
)

// ErrInvalidCursor is returned for a cursor this package did not issue.
var ErrInvalidCursor = errors.New("messaging: invalid cursor")

// encodeCursor builds an opaque keyset cursor from (time, tie-breaker).
func encodeCursor(t time.Time, key string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(t.UTC().Format(time.RFC3339Nano) + "|" + key))
}

// decodeCursor parses encodeCursor's output; "" yields (nil, "", nil).
func decodeCursor(c string) (*time.Time, string, error) {
	if c == "" {
		return nil, "", nil
	}
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return nil, "", ErrInvalidCursor
	}
	ts, key, ok := strings.Cut(string(b), "|")
	if !ok {
		return nil, "", ErrInvalidCursor
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return nil, "", ErrInvalidCursor
	}
	return &t, key, nil
}

// MessageFilter selects messages. Empty fields match anything; From/To
// bound created_at ([From, To)).
type MessageFilter struct {
	TenantID  string
	RequestID string
	Recipient string
	Status    providers.Status
	AccountID string
	From, To  *time.Time
	// Live, when set, selects live (true) or sandbox (false) messages only:
	// an API key sees the traffic of its own mode.
	Live *bool
}

// ListMessages pages messages newest first.
func (s *Service) ListMessages(ctx context.Context, f MessageFilter, p Page) ([]*Message, string, error) {
	at, key, err := decodeCursor(p.Cursor)
	if err != nil {
		return nil, "", err
	}
	var (
		where []string
		args  []any
	)
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(args))))
	}
	for _, id := range []struct {
		v, col string
	}{{f.TenantID, "tenant_id"}, {f.RequestID, "request_id"}, {f.AccountID, "account_id"}} {
		if id.v == "" {
			continue
		}
		if _, err := ids.Parse(id.v); err != nil {
			return []*Message{}, "", nil
		}
		add(id.col+" = ?", id.v)
	}
	if f.Recipient != "" {
		n, err := msisdn.Normalize(f.Recipient)
		if err != nil {
			return []*Message{}, "", nil
		}
		add("msisdn = ?", n)
	}
	if f.Status != "" {
		add("status = ?", string(f.Status))
	}
	if f.Live != nil {
		add("live = ?", *f.Live)
	}
	if f.From != nil {
		add("created_at >= ?", *f.From)
	}
	if f.To != nil {
		add("created_at < ?", *f.To)
	}
	if at != nil {
		args = append(args, *at, key)
		where = append(where, fmt.Sprintf("(created_at, id) < ($%d, $%d::uuid)", len(args)-1, len(args)))
	}
	sql := `SELECT ` + messageCols + ` FROM messages`
	if len(where) > 0 {
		sql += " WHERE " + strings.Join(where, " AND ")
	}
	args = append(args, p.limit()+1)
	sql += fmt.Sprintf(" ORDER BY created_at DESC, id DESC LIMIT $%d", len(args))
	rows, err := s.DB.Query(ctx, sql, args...)
	if err != nil {
		return nil, "", fmt.Errorf("messaging: list messages: %w", err)
	}
	out, err := scanMessages(rows)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > p.limit() {
		out = out[:p.limit()]
		last := out[len(out)-1]
		next = encodeCursor(last.CreatedAt, last.ID)
	}
	if out == nil {
		out = []*Message{}
	}
	return out, next, nil
}

// GetMessage returns a message; tenantID "" (admin) skips the tenant check.
func (s *Service) GetMessage(ctx context.Context, tenantID, id string) (*Message, error) {
	if _, err := ids.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	m, err := getMessage(ctx, s.DB, id)
	if err != nil {
		return nil, err
	}
	if tenantID != "" && m.TenantID != tenantID {
		return nil, ErrNotFound
	}
	return m, nil
}

// GetRequest returns a request and its message counts per status;
// tenantID "" (admin) skips the tenant check.
func (s *Service) GetRequest(ctx context.Context, tenantID, id string) (*Request, map[string]int, error) {
	if _, err := ids.Parse(id); err != nil {
		return nil, nil, ErrNotFound
	}
	r, err := getRequest(ctx, s.DB, id)
	if err != nil {
		return nil, nil, err
	}
	if tenantID != "" && r.TenantID != tenantID {
		return nil, nil, ErrNotFound
	}
	counts, err := s.statusCounts(ctx, []string{id})
	if err != nil {
		return nil, nil, err
	}
	return r, counts[id], nil
}

func (s *Service) statusCounts(ctx context.Context, reqIDs []string) (map[string]map[string]int, error) {
	rows, err := s.DB.Query(ctx, `SELECT request_id, status, count(*) FROM messages WHERE request_id = ANY($1::uuid[])
		GROUP BY request_id, status`, reqIDs)
	if err != nil {
		return nil, fmt.Errorf("messaging: status counts: %w", err)
	}
	defer rows.Close()
	out := map[string]map[string]int{}
	for _, id := range reqIDs {
		out[id] = map[string]int{}
	}
	for rows.Next() {
		var (
			id, st string
			n      int
		)
		if err := rows.Scan(&id, &st, &n); err != nil {
			return nil, err
		}
		out[id][st] = n
	}
	return out, rows.Err()
}

// RequestFilter selects requests.
type RequestFilter struct {
	TenantID string
	From, To *time.Time
	// Live, when set, selects live (true) or sandbox (false) requests only.
	Live *bool
}

// RequestSummary is a request with its per-status message counts.
type RequestSummary struct {
	*Request
	StatusCounts map[string]int
}

// ListRequests pages requests newest first.
func (s *Service) ListRequests(ctx context.Context, f RequestFilter, p Page) ([]RequestSummary, string, error) {
	at, key, err := decodeCursor(p.Cursor)
	if err != nil {
		return nil, "", err
	}
	if f.TenantID != "" {
		if _, err := ids.Parse(f.TenantID); err != nil {
			return []RequestSummary{}, "", nil
		}
	}
	rows, err := s.DB.Query(ctx, `SELECT `+requestCols+` FROM message_requests
		WHERE ($1 = '' OR tenant_id = nullif($1, '')::uuid) AND ($2::timestamptz IS NULL OR created_at >= $2)
		  AND ($3::timestamptz IS NULL OR created_at < $3)
		  AND ($4::timestamptz IS NULL OR (created_at, id) < ($4, nullif($5, '')::uuid))
		  AND ($7::boolean IS NULL OR live = $7)
		ORDER BY created_at DESC, id DESC LIMIT $6`, f.TenantID, f.From, f.To, at, nullUUIDText(key), p.limit()+1, f.Live)
	if err != nil {
		return nil, "", fmt.Errorf("messaging: list requests: %w", err)
	}
	var reqs []*Request
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			rows.Close()
			return nil, "", err
		}
		reqs = append(reqs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(reqs) > p.limit() {
		reqs = reqs[:p.limit()]
		last := reqs[len(reqs)-1]
		next = encodeCursor(last.CreatedAt, last.ID)
	}
	idList := make([]string, len(reqs))
	for i, r := range reqs {
		idList[i] = r.ID
	}
	counts, err := s.statusCounts(ctx, idList)
	if err != nil {
		return nil, "", err
	}
	out := make([]RequestSummary, len(reqs))
	for i, r := range reqs {
		out[i] = RequestSummary{Request: r, StatusCounts: counts[r.ID]}
	}
	return out, next, nil
}

// BodyOf returns the text a message carries, for the admin detail view.
// OTP texts contain one-time codes and are never returned.
func (s *Service) BodyOf(ctx context.Context, m *Message) (string, bool, error) {
	if m.Body != "" {
		return m.Body, true, nil
	}
	r, err := getRequest(ctx, s.DB, m.RequestID)
	if err != nil {
		return "", false, err
	}
	if r.Kind == KindOTP {
		return "", false, nil
	}
	return r.Body, r.Body != "", nil
}

func nullUUIDText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// EncodeCursor builds an opaque keyset cursor (shared by the messaging
// modules' list endpoints).
func EncodeCursor(t time.Time, key string) string { return encodeCursor(t, key) }

// DecodeCursor parses EncodeCursor's output ("" → nil time).
func DecodeCursor(c string) (*time.Time, string, error) { return decodeCursor(c) }

// Size clamps a page size to 1..200 (default 50).
func (p Page) Size() int { return p.limit() }
