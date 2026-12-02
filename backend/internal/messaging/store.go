package messaging

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/platform/smsparts"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/routing"
)

const requestCols = `id, tenant_id, api_key_id, live, source, kind, traffic_class, line_id, line_number, line_class,
	body, template_id, template_parts, params, send_at, client_ref, recipients_total, rejected_total, hold_id,
	hold_amount, flagged, canceled_at, created_at`

func scanRequest(row pgx.Row) (*Request, error) {
	var (
		r                                              Request
		apiKey, lineID, body, templateID, client, hold *string
		params                                         []byte
		source, kind, class, lineClass                 string
		holdAmount                                     int64
	)
	if err := row.Scan(&r.ID, &r.TenantID, &apiKey, &r.Live, &source, &kind, &class, &lineID, &r.LineNumber, &lineClass,
		&body, &templateID, &r.TemplateParts, &params, &r.SendAt, &client, &r.RecipientsTotal, &r.RejectedTotal, &hold,
		&holdAmount, &r.Flagged, &r.CanceledAt, &r.CreatedAt); err != nil {
		return nil, err
	}
	r.APIKeyID, r.LineID, r.Body, r.TemplateID, r.ClientRef, r.HoldID = deref(apiKey), deref(lineID), deref(body),
		deref(templateID), deref(client), deref(hold)
	r.Source, r.Kind, r.Class, r.LineClass = Source(source), Kind(kind), routing.TrafficClass(class), lines.Class(lineClass)
	r.HoldAmount = money.Rial(holdAmount)
	if len(params) > 0 {
		if err := json.Unmarshal(params, &r.Params); err != nil {
			return nil, fmt.Errorf("messaging: request params: %w", err)
		}
	}
	return &r, nil
}

func insertRequest(ctx context.Context, tx pgx.Tx, r *Request, idemKey, reqHash string) error {
	var params []byte
	if r.Params != nil {
		var err error
		if params, err = json.Marshal(r.Params); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO message_requests (`+requestCols+`, idempotency_key, request_hash)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25)`,
		r.ID, r.TenantID, nullStr(r.APIKeyID), r.Live, string(r.Source), string(r.Kind), string(r.Class),
		nullStr(r.LineID), r.LineNumber, string(r.LineClass), nullStr(r.Body), nullStr(r.TemplateID), r.TemplateParts,
		params, r.SendAt, nullStr(r.ClientRef), r.RecipientsTotal, r.RejectedTotal, nullStr(r.HoldID),
		int64(r.HoldAmount), r.Flagged, r.CanceledAt, r.CreatedAt, nullStr(idemKey), nullStr(reqHash))
	if err != nil {
		return fmt.Errorf("messaging: insert request: %w", err)
	}
	return nil
}

func getRequest(ctx context.Context, q db.Querier, id string) (*Request, error) {
	r, err := scanRequest(q.QueryRow(ctx, `SELECT `+requestCols+` FROM message_requests WHERE id = $1`, id))
	if db.IsNotFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("messaging: get request: %w", err)
	}
	return r, nil
}

const messageCols = `id, request_id, tenant_id, live, seq, msisdn, operator, body, encoding, parts, traffic_class,
	line_number, status, status_at, not_before, account_id, tried_accounts, attempts, provider_batch_ref,
	provider_ref, error_code, error_message, price_net, price_vat, price_levy, cost, price_list_id, hold_id,
	charge_state, submitted_at, final_at, created_at, updated_at`

// scanMessage scans messageCols, then extra destinations for columns the
// query selects after them.
func scanMessage(row pgx.Row, extra ...any) (*Message, error) {
	var (
		m                                                     Message
		body, account, batch, pref, ecode, emsg, plist, holdS *string
		op, enc                                               int16
		class, status, charge                                 string
		net, vat, levy, cost                                  int64
	)
	dest := []any{&m.ID, &m.RequestID, &m.TenantID, &m.Live, &m.Seq, &m.MSISDN, &op, &body, &enc, &m.Parts, &class,
		&m.LineNumber, &status, &m.StatusAt, &m.NotBefore, &account, &m.TriedAccounts, &m.Attempts, &batch,
		&pref, &ecode, &emsg, &net, &vat, &levy, &cost, &plist, &holdS,
		&charge, &m.SubmittedAt, &m.FinalAt, &m.CreatedAt, &m.UpdatedAt}
	if err := row.Scan(append(dest, extra...)...); err != nil {
		return nil, err
	}
	m.Operator, m.Encoding = msisdn.Operator(op), smsparts.Encoding(enc)
	m.Body, m.AccountID, m.BatchRef, m.ProviderRef = deref(body), deref(account), deref(batch), deref(pref)
	m.ErrorCode, m.ErrorMessage, m.PriceListID, m.HoldID = deref(ecode), deref(emsg), deref(plist), deref(holdS)
	m.Class, m.Status, m.ChargeState = routing.TrafficClass(class), providers.Status(status), ChargeState(charge)
	m.Price = billing.Charge{Net: money.Rial(net), VAT: money.Rial(vat), Levy: money.Rial(levy)}
	m.Cost = money.Rial(cost)
	return &m, nil
}

func scanMessages(rows pgx.Rows) ([]*Message, error) {
	defer rows.Close()
	var out []*Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, fmt.Errorf("messaging: scan message: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// lockMessages loads ids in seq order with row locks (FOR UPDATE).
func lockMessages(ctx context.Context, tx pgx.Tx, ids []string) ([]*Message, error) {
	rows, err := tx.Query(ctx, `SELECT `+messageCols+` FROM messages WHERE id = ANY($1::uuid[]) ORDER BY request_id, seq FOR UPDATE`, ids)
	if err != nil {
		return nil, fmt.Errorf("messaging: lock messages: %w", err)
	}
	return scanMessages(rows)
}

func getMessage(ctx context.Context, q db.Querier, id string) (*Message, error) {
	m, err := scanMessage(q.QueryRow(ctx, `SELECT `+messageCols+` FROM messages WHERE id = $1`, id))
	if db.IsNotFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("messaging: get message: %w", err)
	}
	return m, nil
}

func insertMessages(ctx context.Context, tx pgx.Tx, msgs []*Message) error {
	rows := make([][]any, len(msgs))
	for i, m := range msgs {
		rows[i] = []any{m.ID, m.RequestID, m.TenantID, m.Live, m.Seq, m.MSISDN, int16(m.Operator), nullStr(m.Body),
			int16(m.Encoding), m.Parts, string(m.Class), m.LineNumber, string(m.Status), m.StatusAt, m.NotBefore,
			nullStr(m.AccountID), m.TriedAccounts, m.Attempts, int64(m.Price.Net), int64(m.Price.VAT),
			int64(m.Price.Levy), int64(m.Cost), nullStr(m.PriceListID), nullStr(m.HoldID), string(m.ChargeState),
			m.CreatedAt, m.UpdatedAt}
	}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"messages"}, []string{"id", "request_id", "tenant_id", "live", "seq",
		"msisdn", "operator", "body", "encoding", "parts", "traffic_class", "line_number", "status", "status_at",
		"not_before", "account_id", "tried_accounts", "attempts", "price_net", "price_vat", "price_levy", "cost",
		"price_list_id", "hold_id", "charge_state", "created_at", "updated_at"}, pgx.CopyFromRows(rows))
	if err != nil {
		return fmt.Errorf("messaging: insert messages: %w", err)
	}
	return nil
}

// saveMessage writes every mutable column of m.
func saveMessage(ctx context.Context, tx pgx.Tx, m *Message, now time.Time) error {
	m.UpdatedAt = now
	_, err := tx.Exec(ctx, `UPDATE messages SET status=$2, status_at=$3, not_before=$4, account_id=$5,
		tried_accounts=$6, attempts=$7, provider_batch_ref=$8, provider_ref=$9, error_code=$10, error_message=$11,
		charge_state=$12, submitted_at=$13, final_at=$14, updated_at=$15 WHERE id=$1`,
		m.ID, string(m.Status), m.StatusAt, m.NotBefore, nullStr(m.AccountID), m.TriedAccounts, m.Attempts,
		nullStr(m.BatchRef), nullStr(m.ProviderRef), nullStr(m.ErrorCode), nullStr(truncate(m.ErrorMessage, 500)),
		string(m.ChargeState), m.SubmittedAt, m.FinalAt, m.UpdatedAt)
	if err != nil {
		return fmt.Errorf("messaging: save message: %w", err)
	}
	return nil
}

func insertEvents(ctx context.Context, tx pgx.Tx, evs []Event) error {
	if len(evs) == 0 {
		return nil
	}
	rows := make([][]any, len(evs))
	for i, e := range evs {
		rows[i] = []any{e.MessageID, nullStr(string(e.From)), string(e.To), e.Source, nullStr(e.RawCode),
			nullStr(truncate(e.Detail, 500)), e.At}
	}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"message_events"},
		[]string{"message_id", "from_status", "to_status", "source", "raw_code", "detail", "at"}, pgx.CopyFromRows(rows))
	if err != nil {
		return fmt.Errorf("messaging: insert events: %w", err)
	}
	return nil
}

// Events returns the timeline of a message, oldest first.
func (s *Service) Events(ctx context.Context, messageID string) ([]Event, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, message_id, coalesce(from_status, ''), to_status, source,
		coalesce(raw_code, ''), coalesce(detail, ''), at FROM message_events WHERE message_id = $1 ORDER BY id`, messageID)
	if err != nil {
		return nil, fmt.Errorf("messaging: events: %w", err)
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var (
			e        Event
			from, to string
		)
		if err := rows.Scan(&e.ID, &e.MessageID, &from, &to, &e.Source, &e.RawCode, &e.Detail, &e.At); err != nil {
			return nil, err
		}
		e.From, e.To = providers.Status(from), providers.Status(to)
		out = append(out, e)
	}
	return out, rows.Err()
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func nullStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// Cut on a rune boundary.
	for n > 0 && n < len(s) && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n]
}
