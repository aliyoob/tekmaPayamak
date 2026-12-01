package webhooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/platform/secretbox"
)

// Event types customers can subscribe to (plan §9).
const (
	EventMessageStatusChanged = "message.status_changed"
	EventInboundReceived      = "inbound.received"
)

// eventTypes lists every valid event type in a stable order.
var eventTypes = []string{EventMessageStatusChanged, EventInboundReceived}

// EventTypes returns every subscribable event type.
func EventTypes() []string { return slices.Clone(eventTypes) }

// ValidEvent reports whether t is a subscribable event type.
func ValidEvent(t string) bool { return slices.Contains(eventTypes, t) }

// Delivery statuses (webhook_deliveries.status).
const (
	StatusPending   = "pending"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
)

var (
	// ErrNotFound: unknown (or malformed) endpoint or delivery id.
	ErrNotFound = errors.New("webhooks: not found")
	// ErrInvalidURL: the endpoint URL is not acceptable (see validateURL).
	ErrInvalidURL = errors.New("webhooks: invalid url")
	// ErrInvalidEvents: empty or unknown event types.
	ErrInvalidEvents = errors.New("webhooks: invalid events")
	// ErrInvalidInput: another invalid argument (tenant id, description,
	// event id).
	ErrInvalidInput = errors.New("webhooks: invalid input")
	// ErrInvalidCursor: a list cursor that this package did not produce.
	ErrInvalidCursor = errors.New("webhooks: invalid cursor")
	// ErrEndpointDisabled: Replay to a disabled endpoint.
	ErrEndpointDisabled = errors.New("webhooks: endpoint disabled")
)

// Service manages endpoints and deliveries. Configure the exported fields;
// the zero value of the unexported ones is ready to use. Safe for
// concurrent use once configured.
type Service struct {
	DB  *pgxpool.Pool
	Box *secretbox.Box
	// Jobs inserts delivery jobs (App.Jobs, insert-only).
	Jobs  *jobs.Client
	Log   *slog.Logger
	Clock clock.Clock
	// HTTPClient sends deliveries. Nil: a client with an SSRF-safe dialer
	// (or a plain one when AllowPrivate). Redirects are never followed,
	// whichever client is used.
	HTTPClient *http.Client
	// AllowPrivate (dev/test) accepts http:// URLs and loopback/private
	// destinations.
	AllowPrivate bool

	clientOnce sync.Once
	client     *http.Client
}

func (s *Service) now() time.Time {
	if s.Clock == nil {
		return time.Now().UTC().Truncate(time.Microsecond)
	}
	return s.Clock.Now().UTC().Truncate(time.Microsecond)
}

func (s *Service) log() *slog.Logger {
	if s.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return s.Log
}

// envelope is the JSON body of every webhook request.
type envelope struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Data      any    `json:"data"`
}

// DeliverArgs is the River job that sends one delivery.
type DeliverArgs struct {
	DeliveryID string `json:"deliveryId"`
}

// Kind implements river.JobArgs.
func (DeliverArgs) Kind() string { return "webhooks.deliver" }

// MaxDeliveryAttempts is the number of attempts of one delivery (initial
// send plus retries, ≈72h with the NextRetry schedule).
const MaxDeliveryAttempts = 12

// InsertOpts implements river.JobArgsWithInsertOpts.
func (DeliverArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: jobs.QueueWebhooks, MaxAttempts: MaxDeliveryAttempts, Priority: jobs.PriorityBackground}
}

// Enqueue records eventType for every enabled endpoint of tenantID that
// subscribes to it and inserts one delivery job per endpoint in tx, so the
// event commits or rolls back with the business change. eventID is the
// stable webhook-id (e.g. "evt_<uuidv7>"); data becomes the envelope's
// "data". Without matching endpoints it does nothing.
func (s *Service) Enqueue(ctx context.Context, tx pgx.Tx, tenantID, eventType, eventID string, data any) error {
	if !ValidEvent(eventType) {
		return fmt.Errorf("%w: unknown event type %q", ErrInvalidEvents, eventType)
	}
	if eventID == "" {
		return fmt.Errorf("%w: empty event id", ErrInvalidInput)
	}
	if _, err := ids.Parse(tenantID); err != nil {
		return fmt.Errorf("%w: tenant id", ErrInvalidInput)
	}
	rows, err := tx.Query(ctx, `
		SELECT id FROM webhook_endpoints
		WHERE tenant_id = $1 AND enabled AND $2 = ANY (events)
		ORDER BY created_at, id`, tenantID, eventType)
	if err != nil {
		return fmt.Errorf("webhooks: enqueue: %w", err)
	}
	endpoints, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("webhooks: enqueue: %w", err)
	}
	if len(endpoints) == 0 {
		return nil
	}
	now := s.now()
	payload, err := json.Marshal(envelope{Type: eventType, Timestamp: now.Format(time.RFC3339), Data: data})
	if err != nil {
		return fmt.Errorf("webhooks: enqueue: marshal: %w", err)
	}
	params := make([]river.InsertManyParams, 0, len(endpoints))
	for _, ep := range endpoints {
		id := ids.NewString()
		if _, err := tx.Exec(ctx, `
			INSERT INTO webhook_deliveries (id, endpoint_id, tenant_id, event_id, event_type, payload, status, next_attempt_at, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, 'pending', $7, $7)`,
			id, ep, tenantID, eventID, eventType, json.RawMessage(payload), now); err != nil {
			return fmt.Errorf("webhooks: enqueue: insert delivery: %w", err)
		}
		params = append(params, river.InsertManyParams{Args: DeliverArgs{DeliveryID: id}})
	}
	if _, err := s.Jobs.InsertManyTx(ctx, tx, params); err != nil {
		return fmt.Errorf("webhooks: enqueue: insert jobs: %w", err)
	}
	return nil
}

// RegisterWorkers adds the delivery worker. Call it from wiring in every
// process (app.AddWorkers); the webhooks queue is worked by cmd/worker.
func (s *Service) RegisterWorkers(w *river.Workers) error {
	return river.AddWorkerSafely[DeliverArgs](w, &DeliverWorker{s: s})
}
