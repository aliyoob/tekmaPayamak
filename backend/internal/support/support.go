// Package support owns customer support tickets: a ticket (human number,
// subject, category, status open/answered/closed) holds a conversation of
// customer and staff messages with attachments (JPEG, PNG or PDF, at most
// 10 MB, uploaded first and attached within 24h). Customers act on their
// own account's tickets; staff (support.manage) act on every ticket.
// Owner: portal session (messaging agent).
package support

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
)

// Errors (the APIs map them to problem codes).
var (
	ErrNotFound     = errors.New("support: not found")        // 404 not_found
	ErrTicketClosed = errors.New("support: ticket is closed") // 409 ticket_closed
	// ErrUnsupportedFile: not a JPEG, PNG or PDF (422 unsupported_file).
	ErrUnsupportedFile = errors.New("support: unsupported file type")
	// ErrFileTooLarge: larger than MaxAttachment (413 payload_too_large).
	ErrFileTooLarge = errors.New("support: file too large")
)

// InputError is a validation failure of one field (422 validation_failed).
type InputError struct{ Field, Code, Message string }

func (e *InputError) Error() string { return "support: " + e.Field + ": " + e.Message }

// RateLimitError: too many tickets opened recently (429 rate_limited).
type RateLimitError struct{ RetryAfter time.Duration }

func (e *RateLimitError) Error() string { return "support: too many tickets" }

// Limits.
const (
	MaxAttachment       = 10 << 20
	AttachWithin        = 24 * time.Hour
	MaxAttachmentsPerOp = 5
	MaxTicketsPerHour   = 10
	maxSubject          = 150
	maxBody             = 5000
)

// Category of a ticket.
type Category string

const (
	CategoryTechnical Category = "technical"
	CategoryBilling   Category = "billing"
	CategoryKYC       Category = "kyc"
	CategoryLines     Category = "lines"
	CategoryOther     Category = "other"
)

// Valid reports whether c is defined.
func (c Category) Valid() bool {
	switch c {
	case CategoryTechnical, CategoryBilling, CategoryKYC, CategoryLines, CategoryOther:
		return true
	}
	return false
}

// Status of a ticket.
type Status string

const (
	StatusOpen     Status = "open"     // waiting for staff
	StatusAnswered Status = "answered" // staff replied, waiting for the customer
	StatusClosed   Status = "closed"
)

// Valid reports whether s is defined.
func (s Status) Valid() bool { return s == StatusOpen || s == StatusAnswered || s == StatusClosed }

// Author of a message.
type Author string

const (
	AuthorCustomer Author = "customer"
	AuthorStaff    Author = "staff"
)

// StaffDisplayName is how staff authors appear to customers.
const StaffDisplayName = "پشتیبانی تکما"

// Ticket is a ticket without its conversation.
type Ticket struct {
	ID            string
	Number        int64
	TenantID      string
	Subject       string
	Category      Category
	Status        Status
	CreatedBy     string
	CreatedAt     time.Time
	LastMessageAt time.Time
}

// Attachment is a stored file (without its content).
type Attachment struct {
	ID          string
	FileName    string
	ContentType string
	Size        int64
	CreatedAt   time.Time
}

// Message is one entry of a conversation.
type Message struct {
	ID          string
	Author      Author
	AuthorID    string
	AuthorName  string
	Body        string
	Attachments []Attachment
	CreatedAt   time.Time
}

// Detail is a ticket with its conversation, oldest message first.
type Detail struct {
	Ticket
	Messages []Message
}

// Service implements tickets for customers (methods taking a tenant id)
// and staff (Admin* methods).
type Service struct {
	DB    *pgxpool.Pool
	Clock clock.Clock
	Log   *slog.Logger
	// Notifier tells customers about staff answers (nil = notify.Nop).
	Notifier notify.Notifier
}

func (s *Service) now() time.Time {
	if s.Clock == nil {
		return time.Now().UTC()
	}
	return s.Clock.Now().UTC()
}

func (s *Service) notifier() notify.Notifier {
	if s.Notifier == nil {
		return notify.Nop{}
	}
	return s.Notifier
}

// ---------------------------------------------------------------- reads

const ticketCols = `t.id::text, t.number, t.tenant_id::text, t.subject, t.category, t.status, coalesce(t.created_by::text, ''),
	t.created_at, t.last_message_at`

func scanTicket(row pgx.Row) (Ticket, error) {
	var (
		t           Ticket
		cat, status string
	)
	if err := row.Scan(&t.ID, &t.Number, &t.TenantID, &t.Subject, &cat, &status, &t.CreatedBy, &t.CreatedAt, &t.LastMessageAt); err != nil {
		if db.IsNotFound(err) {
			return Ticket{}, ErrNotFound
		}
		return Ticket{}, err
	}
	t.Category, t.Status = Category(cat), Status(status)
	t.CreatedAt, t.LastMessageAt = t.CreatedAt.UTC(), t.LastMessageAt.UTC()
	return t, nil
}

// ticket loads a ticket; tenantID "" (staff) skips the tenant check. lock
// takes a row lock.
func ticket(ctx context.Context, q db.Querier, tenantID, id string, lock bool) (Ticket, error) {
	tid, err := uuid.Parse(id)
	if err != nil {
		return Ticket{}, ErrNotFound
	}
	sql := `SELECT ` + ticketCols + ` FROM support_tickets t WHERE t.id = $1`
	if lock {
		sql += ` FOR UPDATE`
	}
	t, err := scanTicket(q.QueryRow(ctx, sql, tid))
	if err != nil {
		return Ticket{}, err
	}
	if tenantID != "" && t.TenantID != tenantID {
		return Ticket{}, ErrNotFound
	}
	return t, nil
}

func (s *Service) detail(ctx context.Context, q db.Querier, t Ticket) (Detail, error) {
	rows, err := q.Query(ctx, `SELECT id::text, author, coalesce(author_id::text, ''), author_name, body, created_at
		FROM support_messages WHERE ticket_id = $1 ORDER BY created_at, id`, t.ID)
	if err != nil {
		return Detail{}, fmt.Errorf("support: messages: %w", err)
	}
	msgs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Message, error) {
		var (
			m      Message
			author string
		)
		err := r.Scan(&m.ID, &author, &m.AuthorID, &m.AuthorName, &m.Body, &m.CreatedAt)
		m.Author, m.CreatedAt, m.Attachments = Author(author), m.CreatedAt.UTC(), []Attachment{}
		return m, err
	})
	if err != nil {
		return Detail{}, err
	}
	idx := map[string]int{}
	for i, m := range msgs {
		idx[m.ID] = i
	}
	rows, err = q.Query(ctx, `SELECT a.id::text, a.file_name, a.content_type, a.size, a.created_at, a.message_id::text
		FROM support_attachments a JOIN support_messages m ON m.id = a.message_id
		WHERE m.ticket_id = $1 ORDER BY a.created_at, a.id`, t.ID)
	if err != nil {
		return Detail{}, fmt.Errorf("support: attachments: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			a   Attachment
			mid string
		)
		if err := rows.Scan(&a.ID, &a.FileName, &a.ContentType, &a.Size, &a.CreatedAt, &mid); err != nil {
			return Detail{}, err
		}
		a.CreatedAt = a.CreatedAt.UTC()
		if i, ok := idx[mid]; ok {
			msgs[i].Attachments = append(msgs[i].Attachments, a)
		}
	}
	if err := rows.Err(); err != nil {
		return Detail{}, err
	}
	if msgs == nil {
		msgs = []Message{}
	}
	return Detail{Ticket: t, Messages: msgs}, nil
}

// Get returns a ticket of the tenant with its conversation.
func (s *Service) Get(ctx context.Context, tenantID, id string) (Detail, error) {
	if tenantID == "" {
		return Detail{}, ErrNotFound
	}
	t, err := ticket(ctx, s.DB, tenantID, id, false)
	if err != nil {
		return Detail{}, err
	}
	return s.detail(ctx, s.DB, t)
}

// AdminGet returns any ticket with its conversation.
func (s *Service) AdminGet(ctx context.Context, id string) (Detail, error) {
	t, err := ticket(ctx, s.DB, "", id, false)
	if err != nil {
		return Detail{}, err
	}
	return s.detail(ctx, s.DB, t)
}

// Filter narrows a ticket list.
type Filter struct {
	TenantID string // "" = every tenant (staff)
	Status   Status
	Category Category
}

// List pages the tenant's tickets, recently active first. cursor is the
// previous page's next value.
func (s *Service) List(ctx context.Context, tenantID string, status Status, limit int, cursor string) ([]Ticket, string, error) {
	if tenantID == "" {
		return []Ticket{}, "", nil
	}
	return s.AdminList(ctx, Filter{TenantID: tenantID, Status: status}, limit, cursor)
}

// AdminList pages tickets of every tenant (or f.TenantID), recently
// active first.
func (s *Service) AdminList(ctx context.Context, f Filter, limit int, cursor string) ([]Ticket, string, error) {
	where := []string{"true"}
	var args []any
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(args))))
	}
	if f.TenantID != "" {
		u, err := uuid.Parse(f.TenantID)
		if err != nil {
			return []Ticket{}, "", nil
		}
		add("t.tenant_id = ?", u)
	}
	if f.Status != "" {
		add("t.status = ?", string(f.Status))
	}
	if f.Category != "" {
		add("t.category = ?", string(f.Category))
	}
	if cursor != "" {
		at, id, ok := decodeCursor(cursor)
		if !ok {
			return nil, "", ErrInvalidCursor
		}
		args = append(args, at, id)
		where = append(where, fmt.Sprintf("(t.last_message_at, t.id) < ($%d, $%d)", len(args)-1, len(args)))
	}
	args = append(args, limit+1)
	rows, err := s.DB.Query(ctx, `SELECT `+ticketCols+` FROM support_tickets t WHERE `+strings.Join(where, " AND ")+
		fmt.Sprintf(` ORDER BY t.last_message_at DESC, t.id DESC LIMIT $%d`, len(args)), args...)
	if err != nil {
		return nil, "", fmt.Errorf("support: list: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Ticket, error) { return scanTicket(r) })
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[limit-1]
		next = last.LastMessageAt.Format(time.RFC3339Nano) + "|" + last.ID
	}
	if out == nil {
		out = []Ticket{}
	}
	return out, next, nil
}

// ErrInvalidCursor is returned for a cursor List did not issue.
var ErrInvalidCursor = errors.New("support: invalid cursor")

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
	return t, u, err == nil
}

// ---------------------------------------------------------------- writes

// Actor is who writes a message: a customer user of the ticket's tenant
// or a staff admin.
type Actor struct {
	Author Author
	ID     string
	Name   string
	// TenantID is the customer's account (customers only).
	TenantID string
}

func cleanText(field, s string, minLen, maxLen int) (string, error) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n < minLen || n > maxLen {
		return "", &InputError{Field: field, Code: "invalid_length", Message: fmt.Sprintf("%d to %d characters", minLen, maxLen)}
	}
	return s, nil
}

// attach binds attachment ids to a message: each must be unattached,
// uploaded within AttachWithin by the actor's tenant (customers) or by
// staff (staff). An id the actor may not use is ErrNotFound.
func (s *Service) attach(ctx context.Context, tx pgx.Tx, a Actor, messageID uuid.UUID, attIDs []string) error {
	if len(attIDs) > MaxAttachmentsPerOp {
		return &InputError{Field: "attachmentIds", Code: "too_many", Message: fmt.Sprintf("at most %d attachments", MaxAttachmentsPerOp)}
	}
	seen := map[uuid.UUID]bool{}
	for i, raw := range attIDs {
		id, err := uuid.Parse(raw)
		if err != nil {
			return ErrNotFound
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		var (
			tenantID  *string
			by        string
			attached  bool
			createdAt time.Time
		)
		err = tx.QueryRow(ctx, `SELECT tenant_id::text, uploaded_by, message_id IS NOT NULL, created_at
			FROM support_attachments WHERE id = $1 FOR UPDATE`, id).Scan(&tenantID, &by, &attached, &createdAt)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("support: attachment: %w", err)
		}
		mine := (a.Author == AuthorStaff && by == string(AuthorStaff)) ||
			(a.Author == AuthorCustomer && by == string(AuthorCustomer) && tenantID != nil && *tenantID == a.TenantID)
		if !mine {
			return ErrNotFound
		}
		field := fmt.Sprintf("attachmentIds.%d", i)
		if attached {
			return &InputError{Field: field, Code: "already_attached", Message: "the file is attached to another message"}
		}
		if s.now().Sub(createdAt) > AttachWithin {
			return &InputError{Field: field, Code: "expired", Message: "attach uploads within 24 hours"}
		}
		if _, err := tx.Exec(ctx, `UPDATE support_attachments SET message_id = $2 WHERE id = $1`, id, messageID); err != nil {
			return fmt.Errorf("support: attach: %w", err)
		}
	}
	return nil
}

func (s *Service) addMessage(ctx context.Context, tx pgx.Tx, ticketID string, a Actor, body string, attIDs []string, now time.Time) error {
	mid := ids.New()
	var authorID any
	if _, err := uuid.Parse(a.ID); err == nil {
		authorID = a.ID
	}
	if _, err := tx.Exec(ctx, `INSERT INTO support_messages (id, ticket_id, author, author_id, author_name, body, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, mid, ticketID, string(a.Author), authorID, a.Name, body, now); err != nil {
		return fmt.Errorf("support: message: %w", err)
	}
	return s.attach(ctx, tx, a, mid, attIDs)
}

// CreateInput opens a ticket.
type CreateInput struct {
	Subject       string
	Category      Category
	Body          string
	AttachmentIDs []string
}

// Create opens a ticket for the customer actor (at most
// MaxTicketsPerHour per account and hour).
func (s *Service) Create(ctx context.Context, a Actor, in CreateInput) (Detail, error) {
	tid, err := uuid.Parse(a.TenantID)
	if err != nil || a.Author != AuthorCustomer {
		return Detail{}, ErrNotFound
	}
	subject, err := cleanText("subject", in.Subject, 3, maxSubject)
	if err != nil {
		return Detail{}, err
	}
	body, err := cleanText("body", in.Body, 3, maxBody)
	if err != nil {
		return Detail{}, err
	}
	if !in.Category.Valid() {
		return Detail{}, &InputError{Field: "category", Code: "invalid_value", Message: "unknown category"}
	}
	var out Detail
	err = db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		now := s.now()
		// Serialize the account's ticket creation so the hourly count holds.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('support.create:' || $1::text, 0))`, tid); err != nil {
			return err
		}
		var (
			n      int
			oldest *time.Time
		)
		if err := tx.QueryRow(ctx, `SELECT count(*), min(created_at) FROM support_tickets WHERE tenant_id = $1 AND created_at > $2`,
			tid, now.Add(-time.Hour)).Scan(&n, &oldest); err != nil {
			return err
		}
		if n >= MaxTicketsPerHour && oldest != nil {
			return &RateLimitError{RetryAfter: oldest.Add(time.Hour).Sub(now)}
		}
		id := ids.New()
		var by any
		if _, err := uuid.Parse(a.ID); err == nil {
			by = a.ID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO support_tickets (id, tenant_id, subject, category, status, created_by,
			created_at, updated_at, last_message_at) VALUES ($1, $2, $3, $4, 'open', $5, $6, $6, $6)`,
			id, tid, subject, string(in.Category), by, now); err != nil {
			return fmt.Errorf("support: create: %w", err)
		}
		if err := s.addMessage(ctx, tx, id.String(), a, body, in.AttachmentIDs, now); err != nil {
			return err
		}
		t, err := ticket(ctx, tx, a.TenantID, id.String(), false)
		if err != nil {
			return err
		}
		if out, err = s.detail(ctx, tx, t); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "ticket.create", EntityType: "ticket", EntityID: t.ID,
			After: map[string]any{"number": t.Number, "subject": subject, "category": in.Category}, TenantID: a.TenantID})
	})
	return out, err
}

// Reply adds a customer message to a ticket of the actor's tenant: an
// answered ticket becomes open again; a closed one is ErrTicketClosed.
func (s *Service) Reply(ctx context.Context, a Actor, ticketID, body string, attIDs []string) (Detail, error) {
	if a.Author != AuthorCustomer || a.TenantID == "" {
		return Detail{}, ErrNotFound
	}
	return s.reply(ctx, a, ticketID, body, attIDs)
}

// AdminReply adds a staff answer: the ticket becomes answered (a closed
// ticket too: staff may follow up) and its customer is notified.
func (s *Service) AdminReply(ctx context.Context, a Actor, ticketID, body string, attIDs []string) (Detail, error) {
	if a.Author != AuthorStaff {
		return Detail{}, ErrNotFound
	}
	return s.reply(ctx, a, ticketID, body, attIDs)
}

func (s *Service) reply(ctx context.Context, a Actor, ticketID, body string, attIDs []string) (Detail, error) {
	body, err := cleanText("body", body, 1, maxBody)
	if err != nil {
		return Detail{}, err
	}
	scope := ""
	if a.Author == AuthorCustomer {
		scope = a.TenantID
	}
	var out Detail
	err = db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		t, err := ticket(ctx, tx, scope, ticketID, true)
		if err != nil {
			return err
		}
		status := StatusOpen
		if a.Author == AuthorStaff {
			status = StatusAnswered
		} else if t.Status == StatusClosed {
			return ErrTicketClosed
		}
		now := s.now()
		if err := s.addMessage(ctx, tx, t.ID, a, body, attIDs, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE support_tickets SET status = $2, last_message_at = $3, updated_at = $3,
			closed_at = NULL WHERE id = $1`, t.ID, string(status), now); err != nil {
			return fmt.Errorf("support: reply: %w", err)
		}
		if t, err = ticket(ctx, tx, "", t.ID, false); err != nil {
			return err
		}
		if out, err = s.detail(ctx, tx, t); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, now, audit.Entry{Action: "ticket.reply", EntityType: "ticket", EntityID: t.ID,
			After: map[string]any{"number": t.Number, "author": a.Author, "status": status}, TenantID: t.TenantID}); err != nil {
			return err
		}
		if a.Author == AuthorStaff {
			return s.notifier().Notify(ctx, tx, notify.Event{TenantID: t.TenantID, UserID: t.CreatedBy,
				Kind: notify.KindTicketAnswered, Title: fmt.Sprintf("پاسخ به تیکت %d", t.Number),
				Body: truncate(t.Subject, 120), Link: "/support/" + t.ID})
		}
		return nil
	})
	return out, err
}

// Close closes a ticket of the tenant (closing a closed ticket is a no-op).
func (s *Service) Close(ctx context.Context, tenantID, ticketID string) (Detail, error) {
	if tenantID == "" {
		return Detail{}, ErrNotFound
	}
	return s.setStatus(ctx, tenantID, ticketID, StatusClosed)
}

// AdminSetStatus moves any ticket to status.
func (s *Service) AdminSetStatus(ctx context.Context, ticketID string, status Status) (Detail, error) {
	if !status.Valid() {
		return Detail{}, &InputError{Field: "status", Code: "invalid_value", Message: "unknown status"}
	}
	return s.setStatus(ctx, "", ticketID, status)
}

func (s *Service) setStatus(ctx context.Context, tenantID, ticketID string, status Status) (Detail, error) {
	var out Detail
	err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		t, err := ticket(ctx, tx, tenantID, ticketID, true)
		if err != nil {
			return err
		}
		if t.Status != status {
			now := s.now()
			var closedAt any
			if status == StatusClosed {
				closedAt = now
			}
			if _, err := tx.Exec(ctx, `UPDATE support_tickets SET status = $2, closed_at = $3, updated_at = $4 WHERE id = $1`,
				t.ID, string(status), closedAt, now); err != nil {
				return fmt.Errorf("support: status: %w", err)
			}
			if err := audit.Record(ctx, tx, now, audit.Entry{Action: "ticket.status", EntityType: "ticket", EntityID: t.ID,
				Before: map[string]any{"status": t.Status}, After: map[string]any{"status": status}, TenantID: t.TenantID}); err != nil {
				return err
			}
			t.Status = status
		}
		out, err = s.detail(ctx, tx, t)
		return err
	})
	return out, err
}

// ---------------------------------------------------------------- files

// sniff returns the content type of data if it is an accepted type.
func sniff(data []byte) (string, bool) {
	switch {
	case bytes.HasPrefix(data, []byte("%PDF-")):
		return "application/pdf", true
	}
	switch ct := http.DetectContentType(data); ct {
	case "image/jpeg", "image/png":
		return ct, true
	}
	return "", false
}

// cleanFileName keeps the base name, bounded, with a safe fallback.
func cleanFileName(name, contentType string) string {
	name = strings.TrimSpace(path.Base(strings.ReplaceAll(name, `\`, "/")))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" {
		name = "attachment"
		switch contentType {
		case "application/pdf":
			name += ".pdf"
		case "image/png":
			name += ".png"
		default:
			name += ".jpg"
		}
	}
	return truncate(name, 200)
}

// Upload stores a file for a later Create/Reply of the actor. The type is
// detected from the content (JPEG, PNG or PDF), never from the name.
func (s *Service) Upload(ctx context.Context, a Actor, fileName string, data []byte) (Attachment, error) {
	if len(data) > MaxAttachment {
		return Attachment{}, ErrFileTooLarge
	}
	ct, ok := sniff(data)
	if !ok || len(data) == 0 {
		return Attachment{}, ErrUnsupportedFile
	}
	var tenantID, uploader any
	switch a.Author {
	case AuthorCustomer:
		u, err := uuid.Parse(a.TenantID)
		if err != nil {
			return Attachment{}, ErrNotFound
		}
		tenantID = u
	case AuthorStaff:
	default:
		return Attachment{}, ErrNotFound
	}
	if _, err := uuid.Parse(a.ID); err == nil {
		uploader = a.ID
	}
	att := Attachment{ID: ids.NewString(), FileName: cleanFileName(fileName, ct), ContentType: ct, Size: int64(len(data)),
		CreatedAt: s.now()}
	_, err := s.DB.Exec(ctx, `INSERT INTO support_attachments (id, tenant_id, uploaded_by, uploader_id, file_name,
		content_type, size, data, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		att.ID, tenantID, string(a.Author), uploader, att.FileName, ct, att.Size, data, att.CreatedAt)
	if err != nil {
		return Attachment{}, fmt.Errorf("support: upload: %w", err)
	}
	return att, nil
}

// Download returns an attachment the tenant may read: one of its own
// tickets' attachments, or its own upload not attached yet.
func (s *Service) Download(ctx context.Context, tenantID, id string) (Attachment, []byte, error) {
	if tenantID == "" {
		return Attachment{}, nil, ErrNotFound
	}
	return s.download(ctx, tenantID, id)
}

// AdminDownload returns any attachment.
func (s *Service) AdminDownload(ctx context.Context, id string) (Attachment, []byte, error) {
	return s.download(ctx, "", id)
}

func (s *Service) download(ctx context.Context, tenantID, id string) (Attachment, []byte, error) {
	aid, err := uuid.Parse(id)
	if err != nil {
		return Attachment{}, nil, ErrNotFound
	}
	var (
		a         Attachment
		data      []byte
		owner     string
		ticketTen *string
	)
	err = s.DB.QueryRow(ctx, `SELECT a.id::text, a.file_name, a.content_type, a.size, a.created_at, a.data,
			coalesce(a.tenant_id::text, ''), t.tenant_id::text
		FROM support_attachments a
		LEFT JOIN support_messages m ON m.id = a.message_id
		LEFT JOIN support_tickets t ON t.id = m.ticket_id
		WHERE a.id = $1`, aid).Scan(&a.ID, &a.FileName, &a.ContentType, &a.Size, &a.CreatedAt, &data, &owner, &ticketTen)
	if db.IsNotFound(err) {
		return Attachment{}, nil, ErrNotFound
	}
	if err != nil {
		return Attachment{}, nil, fmt.Errorf("support: download: %w", err)
	}
	if tenantID != "" {
		allowed := (ticketTen != nil && *ticketTen == tenantID) || (ticketTen == nil && owner == tenantID)
		if !allowed {
			return Attachment{}, nil, ErrNotFound
		}
	}
	a.CreatedAt = a.CreatedAt.UTC()
	return a, data, nil
}

// CleanupAttachments deletes uploads never attached within AttachWithin
// and returns how many.
func (s *Service) CleanupAttachments(ctx context.Context) (int, error) {
	tag, err := s.DB.Exec(ctx, `DELETE FROM support_attachments WHERE message_id IS NULL AND created_at < $1`,
		s.now().Add(-AttachWithin))
	if err != nil {
		return 0, fmt.Errorf("support: cleanup: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
