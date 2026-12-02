package webhooks

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
)

// Limits of admin input.
const (
	maxURLLength         = 2000
	maxDescriptionLength = 500
	defaultLimit         = 50
	maxLimit             = 200
)

// Endpoint is a customer webhook endpoint (the secret is never part of it).
type Endpoint struct {
	ID          string
	TenantID    string
	URL         string
	Events      []string
	Description string
	Enabled     bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// EndpointInput creates an endpoint.
type EndpointInput struct {
	TenantID    string
	URL         string
	Events      []string
	Description string
	Enabled     bool
}

// EndpointPatch updates an endpoint; nil fields are left unchanged.
type EndpointPatch struct {
	URL         *string
	Events      *[]string
	Description *string
	Enabled     *bool
}

// Delivery is one attempt series of one event to one endpoint.
type Delivery struct {
	ID             string
	EndpointID     string
	TenantID       string
	EventID        string
	EventType      string
	Status         string // StatusPending, StatusSucceeded, StatusFailed
	Attempts       int
	LastStatusCode *int
	LastError      string
	NextAttemptAt  *time.Time
	Payload        json.RawMessage
	CreatedAt      time.Time
	DeliveredAt    *time.Time
}

// DeliveryFilter narrows ListDeliveries; empty fields match everything.
type DeliveryFilter struct {
	EndpointID string
	TenantID   string
	Status     string
}

// validateURL accepts an absolute http(s) URL without user info or
// fragment, at most maxURLLength bytes. Unless allowPrivate it must be
// https and must not name localhost or a non-public literal IP (DNS names
// are checked again at dial time).
func validateURL(raw string, allowPrivate bool) error {
	if raw == "" || len(raw) > maxURLLength {
		return fmt.Errorf("%w: must be 1..%d characters", ErrInvalidURL, maxURLLength)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%w: not a URL", ErrInvalidURL)
	}
	switch {
	case u.Scheme != "http" && u.Scheme != "https":
		return fmt.Errorf("%w: scheme must be http or https", ErrInvalidURL)
	case u.Host == "" || u.Hostname() == "":
		return fmt.Errorf("%w: missing host", ErrInvalidURL)
	case u.User != nil:
		return fmt.Errorf("%w: user info not allowed", ErrInvalidURL)
	case u.Fragment != "" || strings.Contains(raw, "#"):
		return fmt.Errorf("%w: fragment not allowed", ErrInvalidURL)
	}
	if allowPrivate {
		return nil
	}
	if u.Scheme != "https" {
		return fmt.Errorf("%w: https required", ErrInvalidURL)
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return fmt.Errorf("%w: internal host", ErrInvalidURL)
	}
	if ip, err := netip.ParseAddr(host); err == nil && !publicIP(ip) {
		return fmt.Errorf("%w: internal address", ErrInvalidURL)
	}
	return nil
}

// normalizeEvents checks events (non-empty, each ValidEvent) and removes
// duplicates, keeping the first occurrence order.
func normalizeEvents(events []string) ([]string, error) {
	if len(events) == 0 {
		return nil, fmt.Errorf("%w: at least one event type is required", ErrInvalidEvents)
	}
	out := make([]string, 0, len(events))
	for _, e := range events {
		if !ValidEvent(e) {
			return nil, fmt.Errorf("%w: unknown event type %q", ErrInvalidEvents, e)
		}
		if !containsString(out, e) {
			out = append(out, e)
		}
	}
	return out, nil
}

func containsString(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func validateDescription(d string) error {
	if len(d) > maxDescriptionLength || !utf8.ValidString(d) || strings.ContainsRune(d, 0) {
		return fmt.Errorf("%w: description must be valid text of at most %d bytes", ErrInvalidInput, maxDescriptionLength)
	}
	return nil
}

func secretAAD(endpointID string) string { return "webhook_endpoint:" + endpointID }

// CreateEndpoint validates in and stores a new endpoint with a fresh
// secret, returned in plaintext only here (and by RotateSecret).
func (s *Service) CreateEndpoint(ctx context.Context, in EndpointInput) (Endpoint, string, error) {
	if _, err := ids.Parse(in.TenantID); err != nil {
		return Endpoint{}, "", fmt.Errorf("%w: tenant id", ErrInvalidInput)
	}
	if err := validateURL(in.URL, s.AllowPrivate); err != nil {
		return Endpoint{}, "", err
	}
	events, err := normalizeEvents(in.Events)
	if err != nil {
		return Endpoint{}, "", err
	}
	if err := validateDescription(in.Description); err != nil {
		return Endpoint{}, "", err
	}
	secret, err := newSecret()
	if err != nil {
		return Endpoint{}, "", err
	}
	id := ids.NewString()
	enc, err := s.Box.EncryptString(secret, secretAAD(id))
	if err != nil {
		return Endpoint{}, "", fmt.Errorf("webhooks: encrypt secret: %w", err)
	}
	now := s.now()
	ep := Endpoint{ID: id, TenantID: in.TenantID, URL: in.URL, Events: events, Description: in.Description,
		Enabled: in.Enabled, CreatedAt: now, UpdatedAt: now}
	err = db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO webhook_endpoints (id, tenant_id, url, secret_enc, events, description, enabled, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8, $8)`,
			ep.ID, ep.TenantID, ep.URL, enc, ep.Events, ep.Description, ep.Enabled, now); err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "webhook_endpoint.create", EntityType: "webhook_endpoint",
			EntityID: ep.ID, After: endpointAudit(ep)})
	})
	if err != nil {
		return Endpoint{}, "", fmt.Errorf("webhooks: create endpoint: %w", err)
	}
	return ep, secret, nil
}

// endpointAudit is the audit view of an endpoint (the secret is never
// part of it).
func endpointAudit(ep Endpoint) map[string]any {
	return map[string]any{"tenantId": ep.TenantID, "url": ep.URL, "events": ep.Events,
		"description": ep.Description, "enabled": ep.Enabled}
}

const endpointCols = `id, tenant_id, url, events, COALESCE(description, ''), enabled, created_at, updated_at`

func scanEndpoint(row pgx.Row) (Endpoint, error) {
	var ep Endpoint
	err := row.Scan(&ep.ID, &ep.TenantID, &ep.URL, &ep.Events, &ep.Description, &ep.Enabled, &ep.CreatedAt, &ep.UpdatedAt)
	if err != nil {
		if db.IsNotFound(err) {
			return Endpoint{}, ErrNotFound
		}
		return Endpoint{}, err
	}
	ep.CreatedAt, ep.UpdatedAt = ep.CreatedAt.UTC(), ep.UpdatedAt.UTC()
	return ep, nil
}

// GetEndpoint returns the endpoint or ErrNotFound.
func (s *Service) GetEndpoint(ctx context.Context, id string) (Endpoint, error) {
	if _, err := ids.Parse(id); err != nil {
		return Endpoint{}, ErrNotFound
	}
	return scanEndpoint(s.DB.QueryRow(ctx, `SELECT `+endpointCols+` FROM webhook_endpoints WHERE id = $1`, id))
}

// ListEndpoints lists endpoints, newest first, of one tenant ("" = all).
// It returns the next cursor, "" on the last page.
func (s *Service) ListEndpoints(ctx context.Context, tenantID string, cursor string, limit int) ([]Endpoint, string, error) {
	limit = clampLimit(limit)
	args := []any{}
	where := []string{}
	if tenantID != "" {
		if _, err := ids.Parse(tenantID); err != nil {
			return nil, "", fmt.Errorf("%w: tenant id", ErrInvalidInput)
		}
		args = append(args, tenantID)
		where = append(where, fmt.Sprintf("tenant_id = $%d", len(args)))
	}
	if cursor != "" {
		at, id, err := decodeCursor(cursor)
		if err != nil {
			return nil, "", err
		}
		args = append(args, at, id)
		where = append(where, fmt.Sprintf("(created_at, id) < ($%d, $%d)", len(args)-1, len(args)))
	}
	args = append(args, limit+1)
	q := `SELECT ` + endpointCols + ` FROM webhook_endpoints` + whereClause(where) +
		fmt.Sprintf(` ORDER BY created_at DESC, id DESC LIMIT $%d`, len(args))
	rows, err := s.DB.Query(ctx, q, args...)
	if err != nil {
		return nil, "", fmt.Errorf("webhooks: list endpoints: %w", err)
	}
	defer rows.Close()
	var out []Endpoint
	for rows.Next() {
		ep, err := scanEndpoint(rows)
		if err != nil {
			return nil, "", fmt.Errorf("webhooks: list endpoints: %w", err)
		}
		out = append(out, ep)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("webhooks: list endpoints: %w", err)
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		next = encodeCursor(last.CreatedAt, last.ID)
	}
	return out, next, nil
}

// UpdateEndpoint applies p and returns the updated endpoint.
func (s *Service) UpdateEndpoint(ctx context.Context, id string, p EndpointPatch) (Endpoint, error) {
	if _, err := ids.Parse(id); err != nil {
		return Endpoint{}, ErrNotFound
	}
	var out Endpoint
	err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		ep, err := scanEndpoint(tx.QueryRow(ctx, `SELECT `+endpointCols+` FROM webhook_endpoints WHERE id = $1 FOR UPDATE`, id))
		if err != nil {
			return err
		}
		before := endpointAudit(ep)
		if p.URL != nil {
			if err := validateURL(*p.URL, s.AllowPrivate); err != nil {
				return err
			}
			ep.URL = *p.URL
		}
		if p.Events != nil {
			ev, err := normalizeEvents(*p.Events)
			if err != nil {
				return err
			}
			ep.Events = ev
		}
		if p.Description != nil {
			if err := validateDescription(*p.Description); err != nil {
				return err
			}
			ep.Description = *p.Description
		}
		if p.Enabled != nil {
			ep.Enabled = *p.Enabled
		}
		ep.UpdatedAt = s.now()
		if _, err := tx.Exec(ctx, `
			UPDATE webhook_endpoints SET url = $2, events = $3, description = NULLIF($4, ''), enabled = $5, updated_at = $6
			WHERE id = $1`, ep.ID, ep.URL, ep.Events, ep.Description, ep.Enabled, ep.UpdatedAt); err != nil {
			return err
		}
		out = ep
		return audit.Record(ctx, tx, ep.UpdatedAt, audit.Entry{Action: "webhook_endpoint.update", EntityType: "webhook_endpoint",
			EntityID: ep.ID, Before: before, After: endpointAudit(ep)})
	})
	if err != nil {
		if isValidation(err) {
			return Endpoint{}, err
		}
		return Endpoint{}, fmt.Errorf("webhooks: update endpoint: %w", err)
	}
	return out, nil
}

// DeleteEndpoint removes the endpoint and its deliveries; pending delivery
// jobs then find nothing and end.
func (s *Service) DeleteEndpoint(ctx context.Context, id string) error {
	if _, err := ids.Parse(id); err != nil {
		return ErrNotFound
	}
	err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		ep, err := scanEndpoint(tx.QueryRow(ctx, `DELETE FROM webhook_endpoints WHERE id = $1 RETURNING `+endpointCols, id))
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, s.now(), audit.Entry{Action: "webhook_endpoint.delete", EntityType: "webhook_endpoint",
			EntityID: ep.ID, Before: endpointAudit(ep)})
	})
	if errors.Is(err, ErrNotFound) {
		return err
	}
	if err != nil {
		return fmt.Errorf("webhooks: delete endpoint: %w", err)
	}
	return nil
}

// RotateSecret replaces the endpoint's secret and returns the new one in
// plaintext. Deliveries signed afterwards (including retries of older
// events) use the new secret.
func (s *Service) RotateSecret(ctx context.Context, id string) (string, error) {
	if _, err := ids.Parse(id); err != nil {
		return "", ErrNotFound
	}
	secret, err := newSecret()
	if err != nil {
		return "", err
	}
	enc, err := s.Box.EncryptString(secret, secretAAD(id))
	if err != nil {
		return "", fmt.Errorf("webhooks: encrypt secret: %w", err)
	}
	now := s.now()
	err = db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		ep, err := scanEndpoint(tx.QueryRow(ctx, `UPDATE webhook_endpoints SET secret_enc = $2, updated_at = $3 WHERE id = $1
			RETURNING `+endpointCols, id, enc, now))
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "webhook_endpoint.rotate_secret", EntityType: "webhook_endpoint",
			EntityID: id, After: map[string]any{"tenantId": ep.TenantID, "url": ep.URL, "rotated": true}})
	})
	if errors.Is(err, ErrNotFound) {
		return "", err
	}
	if err != nil {
		return "", fmt.Errorf("webhooks: rotate secret: %w", err)
	}
	return secret, nil
}

const deliveryCols = `id, endpoint_id, tenant_id, event_id, event_type, status, attempts, last_status_code,
	COALESCE(last_error, ''), next_attempt_at, payload, created_at, delivered_at`

func scanDelivery(row pgx.Row) (Delivery, error) {
	var d Delivery
	err := row.Scan(&d.ID, &d.EndpointID, &d.TenantID, &d.EventID, &d.EventType, &d.Status, &d.Attempts,
		&d.LastStatusCode, &d.LastError, &d.NextAttemptAt, &d.Payload, &d.CreatedAt, &d.DeliveredAt)
	if err != nil {
		if db.IsNotFound(err) {
			return Delivery{}, ErrNotFound
		}
		return Delivery{}, err
	}
	d.CreatedAt = d.CreatedAt.UTC()
	if d.NextAttemptAt != nil {
		t := d.NextAttemptAt.UTC()
		d.NextAttemptAt = &t
	}
	if d.DeliveredAt != nil {
		t := d.DeliveredAt.UTC()
		d.DeliveredAt = &t
	}
	return d, nil
}

// GetDelivery returns the delivery or ErrNotFound.
func (s *Service) GetDelivery(ctx context.Context, id string) (Delivery, error) {
	if _, err := ids.Parse(id); err != nil {
		return Delivery{}, ErrNotFound
	}
	return scanDelivery(s.DB.QueryRow(ctx, `SELECT `+deliveryCols+` FROM webhook_deliveries WHERE id = $1`, id))
}

// ListDeliveries lists deliveries newest first. It returns the next cursor,
// "" on the last page.
func (s *Service) ListDeliveries(ctx context.Context, f DeliveryFilter, cursor string, limit int) ([]Delivery, string, error) {
	limit = clampLimit(limit)
	args := []any{}
	where := []string{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if f.EndpointID != "" {
		if _, err := ids.Parse(f.EndpointID); err != nil {
			return nil, "", fmt.Errorf("%w: endpoint id", ErrInvalidInput)
		}
		add("endpoint_id = $%d", f.EndpointID)
	}
	if f.TenantID != "" {
		if _, err := ids.Parse(f.TenantID); err != nil {
			return nil, "", fmt.Errorf("%w: tenant id", ErrInvalidInput)
		}
		add("tenant_id = $%d", f.TenantID)
	}
	if f.Status != "" {
		switch f.Status {
		case StatusPending, StatusSucceeded, StatusFailed:
		default:
			return nil, "", fmt.Errorf("%w: status", ErrInvalidInput)
		}
		add("status = $%d", f.Status)
	}
	if cursor != "" {
		at, id, err := decodeCursor(cursor)
		if err != nil {
			return nil, "", err
		}
		args = append(args, at, id)
		where = append(where, fmt.Sprintf("(created_at, id) < ($%d, $%d)", len(args)-1, len(args)))
	}
	args = append(args, limit+1)
	q := `SELECT ` + deliveryCols + ` FROM webhook_deliveries` + whereClause(where) +
		fmt.Sprintf(` ORDER BY created_at DESC, id DESC LIMIT $%d`, len(args))
	rows, err := s.DB.Query(ctx, q, args...)
	if err != nil {
		return nil, "", fmt.Errorf("webhooks: list deliveries: %w", err)
	}
	defer rows.Close()
	var out []Delivery
	for rows.Next() {
		d, err := scanDelivery(rows)
		if err != nil {
			return nil, "", fmt.Errorf("webhooks: list deliveries: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("webhooks: list deliveries: %w", err)
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		next = encodeCursor(last.CreatedAt, last.ID)
	}
	return out, next, nil
}

// Replay starts a new attempt series of a delivery: a new pending delivery
// with the same endpoint, event id, type and payload (so receivers can
// dedupe on webhook-id), plus its job. ErrEndpointDisabled when the
// endpoint is disabled.
func (s *Service) Replay(ctx context.Context, deliveryID string) (Delivery, error) {
	if _, err := ids.Parse(deliveryID); err != nil {
		return Delivery{}, ErrNotFound
	}
	var out Delivery
	err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		orig, err := scanDelivery(tx.QueryRow(ctx, `SELECT `+deliveryCols+` FROM webhook_deliveries WHERE id = $1`, deliveryID))
		if err != nil {
			return err
		}
		var enabled bool
		if err := tx.QueryRow(ctx, `SELECT enabled FROM webhook_endpoints WHERE id = $1`, orig.EndpointID).Scan(&enabled); err != nil {
			if db.IsNotFound(err) {
				return ErrNotFound
			}
			return err
		}
		if !enabled {
			return ErrEndpointDisabled
		}
		now := s.now()
		d := Delivery{ID: ids.NewString(), EndpointID: orig.EndpointID, TenantID: orig.TenantID, EventID: orig.EventID,
			EventType: orig.EventType, Status: StatusPending, Payload: orig.Payload, CreatedAt: now, NextAttemptAt: &now}
		if _, err := tx.Exec(ctx, `
			INSERT INTO webhook_deliveries (id, endpoint_id, tenant_id, event_id, event_type, payload, status, next_attempt_at, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, 'pending', $7, $7)`,
			d.ID, d.EndpointID, d.TenantID, d.EventID, d.EventType, d.Payload, now); err != nil {
			return err
		}
		if _, err := s.Jobs.InsertTx(ctx, tx, DeliverArgs{DeliveryID: d.ID}, nil); err != nil {
			return err
		}
		out = d
		return audit.Record(ctx, tx, now, audit.Entry{Action: "webhook_delivery.replay", EntityType: "webhook_delivery",
			EntityID: d.ID, After: map[string]any{"replayOf": orig.ID, "endpointId": d.EndpointID, "tenantId": d.TenantID,
				"eventId": d.EventID, "eventType": d.EventType}})
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrEndpointDisabled) {
			return Delivery{}, err
		}
		return Delivery{}, fmt.Errorf("webhooks: replay: %w", err)
	}
	return out, nil
}

// Ensure the River args satisfy the insert-opts interface.
var _ river.JobArgsWithInsertOpts = DeliverArgs{}

// ---- helpers

func isValidation(err error) bool {
	return errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalidURL) || errors.Is(err, ErrInvalidEvents) ||
		errors.Is(err, ErrInvalidInput)
}

func clampLimit(limit int) int {
	switch {
	case limit <= 0:
		return defaultLimit
	case limit > maxLimit:
		return maxLimit
	}
	return limit
}

func whereClause(conds []string) string {
	if len(conds) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(conds, " AND ")
}

// encodeCursor makes an opaque cursor from the sort key of the last row.
func encodeCursor(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "|" + id))
}

func decodeCursor(c string) (time.Time, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return time.Time{}, "", ErrInvalidCursor
	}
	ts, id, ok := strings.Cut(string(raw), "|")
	if !ok {
		return time.Time{}, "", ErrInvalidCursor
	}
	at, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return time.Time{}, "", ErrInvalidCursor
	}
	if _, err := ids.Parse(id); err != nil {
		return time.Time{}, "", ErrInvalidCursor
	}
	return at, id, nil
}

// publicIP reports whether ip may be the target of a webhook outside
// dev/test: not loopback, private, link-local, CGNAT, multicast,
// unspecified or another reserved range.
func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // "this network"
	netip.MustParsePrefix("100.64.0.0/10"),   // CGNAT shared address space
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved, incl. broadcast
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64 (may reach internal IPv4)
	netip.MustParsePrefix("64:ff9b:1::/48"),  // local-use NAT64
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
	netip.MustParsePrefix("fec0::/10"),       // deprecated site-local
	netip.MustParsePrefix("::ffff:0:0:0/96"), // IPv4-translated
}

// dialHostIP extracts the IP of a dial address ("ip:port").
func dialHostIP(address string) (netip.Addr, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return netip.Addr{}, err
	}
	return netip.ParseAddr(host)
}
