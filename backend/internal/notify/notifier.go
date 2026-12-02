package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
)

// ErrInvalidEvent is returned by Notify for an event without a valid
// tenant, kind or title (a programming error of the caller).
var ErrInvalidEvent = errors.New("notify: invalid event")

// allKinds lists every Kind (NotificationKind in the portal spec).
var allKinds = []Kind{
	KindKYCVerified, KindKYCRejected, KindKYCPending, KindLowBalance, KindPaymentPaid, KindTopupApproved,
	KindTopupRejected, KindTemplateApproved, KindTemplateRejected, KindWebhookFailing, KindTicketAnswered,
	KindLineRequestUpdated, KindInvitation, KindLoginNewDevice,
}

// Kinds returns every notification kind.
func Kinds() []Kind { return slices.Clone(allKinds) }

// Valid reports whether k is a defined Kind.
func (k Kind) Valid() bool { return slices.Contains(allKinds, k) }

// Audience is the permission (a customers.Permission value) a member's
// role must grant to see a notification of kind k addressed to the whole
// account (Event.UserID ""): money to those who may pay, KYC to those who
// manage it, and so on.
func Audience(k Kind) string {
	switch k {
	case KindKYCVerified, KindKYCRejected, KindKYCPending:
		return "kyc.manage"
	case KindLowBalance, KindPaymentPaid, KindTopupApproved, KindTopupRejected:
		return "wallet.pay"
	case KindTemplateApproved, KindTemplateRejected:
		return "templates.manage"
	case KindWebhookFailing:
		return "developers.manage"
	case KindTicketAnswered:
		return "support.use"
	case KindLineRequestUpdated:
		return "lines.request"
	case KindInvitation:
		return "team.manage"
	default: // KindLoginNewDevice is normally addressed to one user
		return "account.manage"
	}
}

// Group is a preference group (NotificationPreferences in the portal spec):
// which kinds a member's SMS/email choices apply to.
type Group string

const (
	// GroupLowBalance covers the wallet: low balance, payments and top-ups.
	GroupLowBalance Group = "lowBalance"
	GroupKYC        Group = "kyc"
	GroupTemplates  Group = "templates"
	GroupWebhooks   Group = "webhooks"
	GroupTickets    Group = "tickets"
	GroupLoginAlert Group = "loginAlert"
)

// Groups lists every preference group.
func Groups() []Group {
	return []Group{GroupLowBalance, GroupKYC, GroupTemplates, GroupWebhooks, GroupTickets, GroupLoginAlert}
}

// GroupOf returns the preference group of k; "" = in-panel only (line
// requests, invitations).
func GroupOf(k Kind) Group {
	switch k {
	case KindLowBalance, KindPaymentPaid, KindTopupApproved, KindTopupRejected:
		return GroupLowBalance
	case KindKYCVerified, KindKYCRejected, KindKYCPending:
		return GroupKYC
	case KindTemplateApproved, KindTemplateRejected:
		return GroupTemplates
	case KindWebhookFailing:
		return GroupWebhooks
	case KindTicketAnswered:
		return GroupTickets
	case KindLoginNewDevice:
		return GroupLoginAlert
	}
	return ""
}

// Channels says which channels deliver a group besides the panel.
type Channels struct {
	SMS   bool `json:"sms"`
	Email bool `json:"email"`
}

// Preferences are a member's choices in one account.
type Preferences struct {
	Channels map[Group]Channels
	// LowBalanceThreshold: a low-balance alert is sent when the available
	// balance falls below it (0 = never).
	LowBalanceThreshold money.Rial
}

// For returns the channels of group g.
func (p Preferences) For(g Group) Channels { return p.Channels[g] }

// DefaultPreferences: money and KYC by SMS and email, the rest by email,
// login alerts off (plan §5: optional).
func (s *Service) DefaultPreferences() Preferences {
	return Preferences{
		Channels: map[Group]Channels{
			GroupLowBalance: {SMS: true, Email: true},
			GroupKYC:        {SMS: true, Email: true},
			GroupTemplates:  {Email: true},
			GroupWebhooks:   {Email: true},
			GroupTickets:    {Email: true},
			GroupLoginAlert: {},
		},
		LowBalanceThreshold: s.cfg.LowBalanceThreshold,
	}
}

// Preferences returns userID's preferences in tenantID (the defaults when
// never saved).
func (s *Service) Preferences(ctx context.Context, q db.Querier, userID, tenantID string) (Preferences, error) {
	all, err := s.preferencesOf(ctx, q, []string{userID}, tenantID)
	if err != nil {
		return Preferences{}, err
	}
	return all[userID], nil
}

// preferencesOf loads the preferences of several users in one account; a
// user without saved preferences gets the defaults.
func (s *Service) preferencesOf(ctx context.Context, q db.Querier, userIDs []string, tenantID string) (map[string]Preferences, error) {
	out := make(map[string]Preferences, len(userIDs))
	for _, u := range userIDs {
		out[u] = s.DefaultPreferences()
	}
	tid, err := uuid.Parse(tenantID)
	if err != nil || len(userIDs) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT user_id::text, channels, low_balance_threshold FROM notification_preferences
		WHERE tenant_id = $1 AND user_id = ANY($2::uuid[])`, tid, userIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			uid       string
			raw       []byte
			threshold int64
		)
		if err := rows.Scan(&uid, &raw, &threshold); err != nil {
			return nil, err
		}
		p := s.DefaultPreferences()
		var saved map[Group]Channels
		if err := json.Unmarshal(raw, &saved); err != nil {
			return nil, fmt.Errorf("notify: preferences of %s: %w", uid, err)
		}
		for g, c := range saved {
			if _, ok := p.Channels[g]; ok {
				p.Channels[g] = c
			}
		}
		p.LowBalanceThreshold = money.Rial(threshold)
		out[uid] = p
	}
	return out, rows.Err()
}

// SetPreferences saves userID's preferences in tenantID (audited) and
// returns them. Groups missing from p keep their defaults.
func (s *Service) SetPreferences(ctx context.Context, userID, tenantID string, p Preferences) (Preferences, error) {
	uid, err1 := uuid.Parse(userID)
	tid, err2 := uuid.Parse(tenantID)
	if err1 != nil || err2 != nil {
		return Preferences{}, fmt.Errorf("notify: preferences: invalid ids")
	}
	if p.LowBalanceThreshold < 0 {
		return Preferences{}, fmt.Errorf("notify: preferences: negative threshold")
	}
	full := s.DefaultPreferences()
	for g, c := range p.Channels {
		if _, ok := full.Channels[g]; ok {
			full.Channels[g] = c
		}
	}
	full.LowBalanceThreshold = p.LowBalanceThreshold
	raw, err := json.Marshal(full.Channels)
	if err != nil {
		return Preferences{}, err
	}
	now := s.now()
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO notification_preferences (user_id, tenant_id, channels, low_balance_threshold, updated_at)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (user_id, tenant_id) DO UPDATE SET channels = EXCLUDED.channels,
				low_balance_threshold = EXCLUDED.low_balance_threshold, updated_at = EXCLUDED.updated_at`,
			uid, tid, raw, int64(full.LowBalanceThreshold), now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "notification_preferences.update", EntityType: "customer_user",
			EntityID: userID, TenantID: tenantID,
			After: map[string]any{"channels": full.Channels, "lowBalanceThreshold": full.LowBalanceThreshold}})
	})
	if err != nil {
		return Preferences{}, err
	}
	return full, nil
}

// ---------------------------------------------------------------- notify

// Limits of event text (bytes); longer text is cut.
const (
	maxTitle = 200
	maxBody  = 1000
	maxLink  = 300
)

// cut shortens s to at most n bytes on a rune boundary.
func cut(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// Notify implements Notifier: it stores the notification for the event's
// account (one member, or every member whose role grants Audience(kind))
// and, for each recipient whose preferences ask for it, an SMS and/or email
// delivery with its River job — all in tx. Kinds without a preference
// group stay in the panel. Without a Directory (unit tests) only the
// notification is stored.
func (s *Service) Notify(ctx context.Context, tx pgx.Tx, e Event) error {
	tid, err := uuid.Parse(e.TenantID)
	if err != nil || !e.Kind.Valid() || strings.TrimSpace(e.Title) == "" {
		return fmt.Errorf("%w: tenant %q kind %q", ErrInvalidEvent, e.TenantID, e.Kind)
	}
	var uid any
	audience := ""
	if e.UserID != "" {
		u, err := uuid.Parse(e.UserID)
		if err != nil {
			return fmt.Errorf("%w: user id", ErrInvalidEvent)
		}
		uid = u
	} else {
		audience = Audience(e.Kind)
	}
	title, body, link := cut(e.Title, maxTitle), cut(e.Body, maxBody), cut(e.Link, maxLink)
	now := s.now()
	nid := ids.New()
	if _, err := tx.Exec(ctx, `INSERT INTO notifications (id, tenant_id, user_id, audience, kind, title, body, link, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		nid, tid, uid, nullStr(audience), string(e.Kind), title, nullStr(body), nullStr(link), now); err != nil {
		return fmt.Errorf("notify: store notification: %w", err)
	}
	group := GroupOf(e.Kind)
	if s.dir == nil || group == "" {
		return nil
	}
	recips, err := s.dir.Recipients(ctx, tx, e.TenantID, e.UserID, e.Kind)
	if err != nil {
		return fmt.Errorf("notify: recipients: %w", err)
	}
	if len(recips) == 0 {
		return nil
	}
	userIDs := make([]string, len(recips))
	for i, r := range recips {
		userIDs[i] = r.UserID
	}
	prefs, err := s.preferencesOf(ctx, tx, userIDs, e.TenantID)
	if err != nil {
		return fmt.Errorf("notify: preferences: %w", err)
	}
	var ds []delivery
	for _, r := range recips {
		c := prefs[r.UserID].For(group)
		if c.SMS && r.Mobile != "" {
			ds = append(ds, delivery{notificationID: nid.String(), tenantID: e.TenantID, userID: r.UserID,
				channel: "sms", to: r.Mobile, body: smsText(title, body)})
		}
		if c.Email && r.Email != "" {
			ds = append(ds, delivery{notificationID: nid.String(), tenantID: e.TenantID, userID: r.UserID,
				channel: "email", to: r.Email, subject: title, body: s.emailText(title, body, link)})
		}
	}
	return s.enqueue(ctx, tx, ds, now)
}

// smsText is the SMS of a notification.
func smsText(title, body string) string {
	t := "تکما پیامک: " + title
	if body != "" {
		t += "\n" + body
	}
	return t
}

// emailText is the plain-text email of a notification.
func (s *Service) emailText(title, body, link string) string {
	var b strings.Builder
	b.WriteString(title)
	if body != "" {
		b.WriteString("\n\n" + body)
	}
	if link != "" && s.cfg.PortalOrigin != "" {
		b.WriteString("\n\n" + s.cfg.PortalOrigin + link)
	}
	b.WriteString("\n\nتکما پیامک")
	return b.String()
}

// QueueSMS enqueues a system SMS to a bare mobile (canonical 989…) in tx,
// e.g. an invitation to someone who may have no account yet.
func (s *Service) QueueSMS(ctx context.Context, tx pgx.Tx, to, body string) error {
	if to == "" || strings.TrimSpace(body) == "" {
		return fmt.Errorf("%w: empty sms", ErrInvalidEvent)
	}
	return s.enqueue(ctx, tx, []delivery{{channel: "sms", to: to, body: body}}, s.now())
}

// QueueEmail enqueues a system email in tx (e.g. a verification link).
func (s *Service) QueueEmail(ctx context.Context, tx pgx.Tx, to, subject, body string) error {
	if to == "" || strings.TrimSpace(body) == "" {
		return fmt.Errorf("%w: empty email", ErrInvalidEvent)
	}
	return s.enqueue(ctx, tx, []delivery{{channel: "email", to: to, subject: subject, body: body}}, s.now())
}

// delivery is one SMS or email to store and send.
type delivery struct {
	notificationID, tenantID, userID string
	channel, to, subject, body       string
}

// enqueue stores ds with their River jobs in tx (and, in dev/test, in the
// dev outbox).
func (s *Service) enqueue(ctx context.Context, tx pgx.Tx, ds []delivery, now time.Time) error {
	if len(ds) == 0 {
		return nil
	}
	params := make([]river.InsertManyParams, 0, len(ds))
	for _, d := range ds {
		id := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO notify_deliveries (id, notification_id, tenant_id, user_id, channel, recipient,
				subject, body, status, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'pending', $9)`,
			id, nullUUID(d.notificationID), nullUUID(d.tenantID), nullUUID(d.userID), d.channel, d.to,
			nullStr(d.subject), d.body, now); err != nil {
			return fmt.Errorf("notify: store delivery: %w", err)
		}
		if s.cfg.DevOutbox {
			if err := s.recordOutbox(ctx, tx, d.channel, d.to, d.subject, d.body, now); err != nil {
				return fmt.Errorf("notify: dev outbox: %w", err)
			}
		}
		params = append(params, river.InsertManyParams{Args: DeliverArgs{DeliveryID: id.String()}})
	}
	if s.jobs == nil {
		return errors.New("notify: no job client")
	}
	if _, err := s.jobs.InsertManyTx(ctx, tx, params); err != nil {
		return fmt.Errorf("notify: insert delivery jobs: %w", err)
	}
	return nil
}

func nullUUID(v string) any {
	if v == "" {
		return nil
	}
	u, err := uuid.Parse(v)
	if err != nil {
		return nil
	}
	return u
}

// ---------------------------------------------------------------- reading

// Notification is one in-panel notification as a member sees it.
type Notification struct {
	ID        string
	Kind      Kind
	Title     string
	Body      string
	Link      string
	ReadAt    time.Time // zero = unread
	CreatedAt time.Time
}

// visibleSQL restricts notifications n of account $1 to member $2 whose
// role grants the permissions $3.
const visibleSQL = `n.tenant_id = $1 AND (n.user_id = $2 OR (n.user_id IS NULL AND n.audience = ANY($3::text[])))`

// Viewer is the member reading notifications: their user id, account and
// the permissions their role grants there (customers.RolePermissions).
type Viewer struct {
	UserID      string
	TenantID    string
	Permissions []string
}

func (v Viewer) ids() (uuid.UUID, uuid.UUID, error) {
	t, err1 := uuid.Parse(v.TenantID)
	u, err2 := uuid.Parse(v.UserID)
	if err1 != nil || err2 != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("notify: invalid viewer")
	}
	return t, u, nil
}

// ErrBadCursor is returned by List for a cursor it did not produce.
var ErrBadCursor = errors.New("notify: bad cursor")

// List returns v's notifications newest first (unread only when
// unreadOnly), the next page's cursor ("" on the last page) and v's unread
// count.
func (s *Service) List(ctx context.Context, v Viewer, unreadOnly bool, limit int, after string) ([]Notification, string, int, error) {
	tid, uid, err := v.ids()
	if err != nil {
		return nil, "", 0, err
	}
	var afterID *uuid.UUID
	if after != "" {
		a, err := uuid.Parse(after)
		if err != nil {
			return nil, "", 0, ErrBadCursor
		}
		afterID = &a
	}
	perms := v.Permissions
	if perms == nil {
		perms = []string{}
	}
	rows, err := s.pool.Query(ctx, `SELECT n.id, n.kind, n.title, coalesce(n.body, ''), coalesce(n.link, ''), r.read_at, n.created_at
		FROM notifications n
		LEFT JOIN notification_reads r ON r.notification_id = n.id AND r.user_id = $2
		WHERE `+visibleSQL+`
		  AND (NOT $4 OR r.read_at IS NULL)
		  AND ($5::uuid IS NULL OR n.id < $5)
		ORDER BY n.id DESC LIMIT $6`, tid, uid, perms, unreadOnly, afterID, limit+1)
	if err != nil {
		return nil, "", 0, err
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Notification, error) {
		var n Notification
		var id uuid.UUID
		var kind string
		var readAt *time.Time
		if err := r.Scan(&id, &kind, &n.Title, &n.Body, &n.Link, &readAt, &n.CreatedAt); err != nil {
			return n, err
		}
		n.ID, n.Kind, n.CreatedAt = id.String(), Kind(kind), n.CreatedAt.UTC()
		if readAt != nil {
			n.ReadAt = readAt.UTC()
		}
		return n, nil
	})
	if err != nil {
		return nil, "", 0, err
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = items[limit-1].ID
	}
	var unread int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM notifications n
		WHERE `+visibleSQL+`
		  AND NOT EXISTS (SELECT 1 FROM notification_reads r WHERE r.notification_id = n.id AND r.user_id = $2)`,
		tid, uid, perms).Scan(&unread); err != nil {
		return nil, "", 0, err
	}
	return items, next, unread, nil
}

// MarkRead marks v's notifications ids read (nil = all of them). Ids v
// cannot see are ignored.
func (s *Service) MarkRead(ctx context.Context, v Viewer, ids []string) error {
	tid, uid, err := v.ids()
	if err != nil {
		return err
	}
	var only []uuid.UUID
	if ids != nil {
		only = make([]uuid.UUID, 0, len(ids))
		for _, id := range ids {
			if u, err := uuid.Parse(id); err == nil {
				only = append(only, u)
			}
		}
		if len(only) == 0 {
			return nil
		}
	}
	perms := v.Permissions
	if perms == nil {
		perms = []string{}
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO notification_reads (notification_id, user_id, read_at)
		SELECT n.id, $2, $5 FROM notifications n
		WHERE `+visibleSQL+` AND ($4::uuid[] IS NULL OR n.id = ANY($4::uuid[]))
		ON CONFLICT (notification_id, user_id) DO NOTHING`, tid, uid, perms, only, s.now())
	return err
}
