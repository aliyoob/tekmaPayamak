package messaging

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/msisdn"
)

// ExportRow is one message of an export with the text it carried (the
// request body, or its own P2P body; "" for OTP, whose text holds a code).
type ExportRow struct {
	*Message
	Text string
}

// ExportMessages calls fn for at most max messages matching f (TenantID
// required), newest first, streaming them from one query.
func (s *Service) ExportMessages(ctx context.Context, f MessageFilter, max int, fn func(ExportRow) error) error {
	if _, err := ids.Parse(f.TenantID); err != nil {
		return nil
	}
	var (
		where = []string{"m.tenant_id = $1"}
		args  = []any{f.TenantID}
	)
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(args))))
	}
	if f.RequestID != "" {
		if _, err := ids.Parse(f.RequestID); err != nil {
			return nil
		}
		add("m.request_id = ?", f.RequestID)
	}
	if f.Recipient != "" {
		n, err := msisdn.Normalize(f.Recipient)
		if err != nil {
			return nil
		}
		add("m.msisdn = ?", n)
	}
	if f.Status != "" {
		add("m.status = ?", string(f.Status))
	}
	if f.Live != nil {
		add("m.live = ?", *f.Live)
	}
	if f.From != nil {
		add("m.created_at >= ?", *f.From)
	}
	if f.To != nil {
		add("m.created_at < ?", *f.To)
	}
	args = append(args, max)
	cols := strings.Split(messageCols, ",")
	for i, c := range cols {
		cols[i] = "m." + strings.TrimSpace(c)
	}
	rows, err := s.DB.Query(ctx, `SELECT `+strings.Join(cols, ", ")+`, CASE WHEN r.kind = 'otp' THEN '' ELSE coalesce(m.body, r.body, '') END
		FROM messages m JOIN message_requests r ON r.id = m.request_id
		WHERE `+strings.Join(where, " AND ")+fmt.Sprintf(` ORDER BY m.created_at DESC, m.id DESC LIMIT $%d`, len(args)), args...)
	if err != nil {
		return fmt.Errorf("messaging: export: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var text string
		m, err := scanMessage(rows, &text)
		if err != nil {
			return fmt.Errorf("messaging: export: %w", err)
		}
		if err := fn(ExportRow{Message: m, Text: text}); err != nil {
			return err
		}
	}
	return rows.Err()
}
