package inbound

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/messaging"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
)

// Poll parameters (variables so tests can change them).
var (
	PollInterval    = 15 * time.Second
	Overlap         = 2 * time.Minute // plan §5.1: last seen minus 2 minutes
	InitialLookback = time.Hour       // first poll of a line
	MaxLookback     = 24 * time.Hour  // a cursor older than this restarts here
	MinWindow       = time.Second     // never split below this
	OptOutLookback  = 30 * 24 * time.Hour
)

// KeywordOptOut marks an MO message that opted the sender out.
const KeywordOptOut = "optout"

// ErrNoProviderRef: InboundMessage.ProviderRef is required (dedupe key).
var ErrNoProviderRef = errors.New("inbound: message without provider ref")

// ProviderGetter resolves adapters (providers.Manager).
type ProviderGetter interface {
	Get(acc providers.Account) (providers.Adapter, error)
}

// Service stores, polls and lists MO messages.
type Service struct {
	DB        *pgxpool.Pool
	Lines     lines.Directory
	Accounts  provideraccounts.Store
	Providers ProviderGetter
	Placement func(providers.Kind) providers.Placement
	Messages  *messaging.Service
	Webhooks  messaging.EventPublisher
	Log       *slog.Logger
	Clock     clock.Clock
}

// Message is a stored MO message.
type Message struct {
	ID         string
	AccountID  string
	Line       string
	TenantID   string
	From       string
	Text       string
	Keyword    string
	ReceivedAt time.Time
	CreatedAt  time.Time
}

// ReceivedEvent is the data of an inbound.received webhook.
type ReceivedEvent struct {
	ID         string    `json:"id"`
	Line       string    `json:"line"`
	From       string    `json:"from"`
	Text       string    `json:"text"`
	ReceivedAt time.Time `json:"receivedAt"`
}

// HandlePush stores an MO message pushed by a provider (SMPP deliver_sm).
// Messages to unknown lines or lines without Inbound are dropped (nil), as
// lines.Line.Inbound says.
func (s *Service) HandlePush(ctx context.Context, m providers.InboundMessage) error {
	line, err := s.Lines.ByNumber(ctx, s.DB, m.Line)
	if errors.Is(err, lines.ErrNotFound) || (err == nil && !line.Inbound) {
		s.Log.DebugContext(ctx, "MO to a line that does not collect inbound; dropped", "line", m.Line)
		return nil
	}
	if err != nil {
		return fmt.Errorf("inbound: line: %w", err)
	}
	_, err = s.Store(ctx, m)
	return err
}

// Store persists m once per (line, ProviderRef) and reports whether it was
// new. A new opt-out keyword records the opt-out; a new message to a
// tenant's line enqueues the inbound.received webhook.
func (s *Service) Store(ctx context.Context, m providers.InboundMessage) (bool, error) {
	var stored bool
	err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		stored, err = s.store(ctx, tx, m)
		return err
	})
	return stored, err
}

func (s *Service) store(ctx context.Context, tx pgx.Tx, m providers.InboundMessage) (bool, error) {
	if m.ProviderRef == "" {
		return false, ErrNoProviderRef
	}
	tenantID := ""
	line, err := s.Lines.ByNumber(ctx, tx, m.Line)
	switch {
	case err == nil:
		tenantID = line.TenantID
		if m.AccountID == "" && len(line.ProviderAccountIDs) > 0 {
			m.AccountID = line.ProviderAccountIDs[0]
		}
	case !errors.Is(err, lines.ErrNotFound):
		return false, fmt.Errorf("inbound: line: %w", err)
	}
	if _, err := ids.Parse(m.AccountID); err != nil {
		return false, fmt.Errorf("inbound: message without a provider account id (line %s)", m.Line)
	}
	from := m.From
	if c, err := msisdn.Normalize(from); err == nil {
		from = c
	}
	keyword := ""
	if messaging.IsOptOutKeyword(m.Text) {
		keyword = KeywordOptOut
	}
	received := m.ReceivedAt.UTC()
	if received.IsZero() {
		received = s.Clock.Now()
	}
	id := ids.NewString()
	var got string
	err = tx.QueryRow(ctx, `INSERT INTO inbound_messages (id, account_id, line_number, tenant_id, from_msisdn, text,
		received_at, provider_ref, keyword, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (line_number, provider_ref) DO NOTHING RETURNING id`,
		id, nullUUID(m.AccountID), m.Line, nullUUID(tenantID), from, m.Text, received, m.ProviderRef,
		nullStr(keyword), s.Clock.Now()).Scan(&got)
	if db.IsNotFound(err) {
		return false, nil // already stored
	}
	if err != nil {
		return false, fmt.Errorf("inbound: insert: %w", err)
	}
	if keyword == KeywordOptOut && msisdn.IsCanonical(from) {
		optTenant := tenantID
		if optTenant == "" {
			// Shared line: attribute to whoever last sent to this number from it.
			if optTenant, err = s.Messages.LastSenderTenant(ctx, tx, m.Line, from, OptOutLookback); err != nil {
				return false, err
			}
		}
		if optTenant != "" {
			if _, err := s.Messages.AddOptOut(ctx, tx, optTenant, from, "keyword"); err != nil {
				return false, err
			}
		}
	}
	if tenantID != "" && s.Webhooks != nil {
		ev := ReceivedEvent{ID: id, Line: m.Line, From: from, Text: m.Text, ReceivedAt: received}
		if err := s.Webhooks.Enqueue(ctx, tx, tenantID, messaging.EventInboundReceived, "evt_"+ids.NewString(), ev); err != nil {
			return false, fmt.Errorf("inbound: webhook: %w", err)
		}
	}
	return true, nil
}

// ---- polling

// PollArgs is the periodic inbound poll (queue inbound, cmd/worker).
type PollArgs struct{}

// Kind implements river.JobArgs.
func (PollArgs) Kind() string { return "inbound.poll" }

// InsertOpts keeps a single pending/running poll.
func (PollArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: jobs.QueueInbound, Priority: jobs.PriorityBackground, MaxAttempts: 3,
		UniqueOpts: river.UniqueOpts{ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending,
			rivertype.JobStateRunning, rivertype.JobStateRetryable, rivertype.JobStateScheduled}}}
}

type pollWorker struct {
	river.WorkerDefaults[PollArgs]
	s *Service
}

func (w *pollWorker) Timeout(*river.Job[PollArgs]) time.Duration { return 5 * time.Minute }

func (w *pollWorker) Work(ctx context.Context, _ *river.Job[PollArgs]) error {
	return w.s.PollOnce(ctx)
}

// RegisterWorkers adds the poll worker.
func (s *Service) RegisterWorkers(w *river.Workers) error {
	return river.AddWorkerSafely(w, &pollWorker{s: s})
}

// PeriodicJob is the poll schedule.
func (s *Service) PeriodicJob() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(PollInterval), func() (river.JobArgs, *river.InsertOpts) {
		return PollArgs{}, nil
	}, &river.PeriodicJobOpts{ID: "inbound.poll", RunOnStart: true})
}

// PollOnce polls every inbound line of every active pull account this
// process can build.
func (s *Service) PollOnce(ctx context.Context) error {
	recs, err := s.Accounts.ListActive(ctx, s.DB)
	if err != nil {
		return err
	}
	var errs []error
	for _, rec := range recs {
		if rec.Kind == providers.KindPishgamSmart || (s.Placement != nil && s.Placement(rec.Kind) != providers.PlacementAnyProcess) {
			continue
		}
		ad, err := s.Providers.Get(rec.Account)
		if err != nil {
			s.Log.ErrorContext(ctx, "inbound: adapter", "account", rec.ID, "err", err)
			continue
		}
		puller, ok := ad.(providers.InboundPuller)
		if !ok {
			continue
		}
		ls, err := s.Lines.ListInbound(ctx, s.DB, rec.ID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, l := range ls {
			if err := s.pollLine(ctx, rec.ID, puller, l.Number); err != nil {
				s.Log.ErrorContext(ctx, "inbound poll failed", "account", rec.ID, "line", l.Number, "err", err)
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (s *Service) pollLine(ctx context.Context, acc string, p providers.InboundPuller, line string) error {
	now := s.Clock.Now()
	var cursor *time.Time
	err := s.DB.QueryRow(ctx, `SELECT polled_to FROM inbound_cursors WHERE account_id = $1 AND line_number = $2`,
		acc, line).Scan(&cursor)
	if err != nil && !db.IsNotFound(err) {
		return fmt.Errorf("inbound: cursor: %w", err)
	}
	from := now.Add(-InitialLookback)
	if cursor != nil {
		from = cursor.Add(-Overlap)
		if from.Before(now.Add(-MaxLookback)) {
			from = now.Add(-MaxLookback)
		}
	}
	if err := s.pullWindow(ctx, p, acc, line, from, now, 0); err != nil {
		return err
	}
	_, err = s.DB.Exec(ctx, `INSERT INTO inbound_cursors (account_id, line_number, polled_to, updated_at) VALUES ($1,$2,$3,$4)
		ON CONFLICT (account_id, line_number) DO UPDATE SET polled_to = EXCLUDED.polled_to, updated_at = EXCLUDED.updated_at`,
		acc, line, now, s.Clock.Now())
	return err
}

// pullWindow pulls [from, to); a truncated page is split in halves.
func (s *Service) pullWindow(ctx context.Context, p providers.InboundPuller, acc, line string, from, to time.Time, depth int) error {
	page, err := p.PullInbound(ctx, line, from, to)
	if err != nil {
		return fmt.Errorf("inbound: pull: %w", err)
	}
	if page.Truncated {
		if to.Sub(from) > MinWindow && depth < 40 {
			mid := from.Add(to.Sub(from) / 2)
			if err := s.pullWindow(ctx, p, acc, line, from, mid, depth+1); err != nil {
				return err
			}
			return s.pullWindow(ctx, p, acc, line, mid, to, depth+1)
		}
		s.Log.WarnContext(ctx, "inbound page still truncated at the minimum window; some messages may be missed",
			"account", acc, "line", line, "from", from)
	}
	for _, m := range page.Messages {
		if m.AccountID == "" {
			m.AccountID = acc
		}
		if m.Line == "" {
			m.Line = line
		}
		if _, err := s.Store(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

// ---- listing

// Filter selects MO messages. Empty fields match anything.
type Filter struct {
	TenantID string
	Line     string
	From, To *time.Time
}

// List pages MO messages newest first.
func (s *Service) List(ctx context.Context, f Filter, p messaging.Page) ([]Message, string, error) {
	at, key, err := messaging.DecodeCursor(p.Cursor)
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
	if f.TenantID != "" {
		if _, err := ids.Parse(f.TenantID); err != nil {
			return []Message{}, "", nil
		}
		add("tenant_id = ?", f.TenantID)
	}
	if f.Line != "" {
		add("line_number = ?", f.Line)
	}
	if f.From != nil {
		add("received_at >= ?", *f.From)
	}
	if f.To != nil {
		add("received_at < ?", *f.To)
	}
	if at != nil {
		if _, err := ids.Parse(key); err != nil {
			return nil, "", messaging.ErrInvalidCursor
		}
		args = append(args, *at, key)
		where = append(where, fmt.Sprintf("(received_at, id) < ($%d, $%d::uuid)", len(args)-1, len(args)))
	}
	sql := `SELECT id, account_id, line_number, coalesce(tenant_id::text, ''), from_msisdn, text, coalesce(keyword, ''),
		received_at, created_at FROM inbound_messages`
	if len(where) > 0 {
		sql += " WHERE " + strings.Join(where, " AND ")
	}
	args = append(args, p.Size()+1)
	sql += fmt.Sprintf(" ORDER BY received_at DESC, id DESC LIMIT $%d", len(args))
	rows, err := s.DB.Query(ctx, sql, args...)
	if err != nil {
		return nil, "", fmt.Errorf("inbound: list: %w", err)
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.AccountID, &m.Line, &m.TenantID, &m.From, &m.Text, &m.Keyword, &m.ReceivedAt, &m.CreatedAt); err != nil {
			return nil, "", err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > p.Size() {
		out = out[:p.Size()]
		last := out[len(out)-1]
		next = messaging.EncodeCursor(last.ReceivedAt, last.ID)
	}
	return out, next, nil
}

func nullStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func nullUUID(s string) *string {
	if _, err := ids.Parse(s); err != nil {
		return nil
	}
	return &s
}
