package webhooks

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jobs"
	"tekmapayamak/internal/platform/secretbox"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	pool := dbtest.New(t)
	key, err := secretbox.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.Parse("k1:"+key, "k1")
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	jc, err := jobs.NewInsertOnly(pool, log)
	if err != nil {
		t.Fatal(err)
	}
	return &Service{DB: pool, Box: box, Jobs: jc, Log: log, AllowPrivate: true}
}

// newTenant inserts a minimal tenants row (webhook_endpoints.tenant_id and
// webhook_deliveries.tenant_id reference tenants) and returns its id.
func newTenant(t *testing.T, s *Service) string {
	t.Helper()
	id := ids.NewString()
	if _, err := s.DB.Exec(context.Background(), `INSERT INTO tenants (id, name, type, contact_mobile, created_at, updated_at)
		VALUES ($1, $2, 'company', '989120000000', now(), now())`, id, "tenant "+id); err != nil {
		t.Fatal(err)
	}
	return id
}

// received is one request captured by the test receiver.
type received struct {
	header http.Header
	body   []byte
}

// receiver answers with status and records requests.
type receiver struct {
	mu     sync.Mutex
	status int
	body   string
	got    []received
	srv    *httptest.Server
}

func newReceiver(t *testing.T, status int, body string) *receiver {
	rc := &receiver{status: status, body: body}
	rc.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		rc.mu.Lock()
		rc.got = append(rc.got, received{header: r.Header.Clone(), body: b})
		status, body := rc.status, rc.body
		rc.mu.Unlock()
		if status == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(rc.srv.Close)
	return rc
}

func (rc *receiver) requests() []received {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return append([]received(nil), rc.got...)
}

func enqueue(t *testing.T, s *Service, tenantID, eventType, eventID string, data any) {
	t.Helper()
	ctx := context.Background()
	if err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		return s.Enqueue(ctx, tx, tenantID, eventType, eventID, data)
	}); err != nil {
		t.Fatal(err)
	}
}

func deliveriesOf(t *testing.T, s *Service, endpointID string) []Delivery {
	t.Helper()
	ds, _, err := s.ListDeliveries(context.Background(), DeliveryFilter{EndpointID: endpointID}, "", 200)
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

func work(s *Service, deliveryID string, attempt int) error {
	w := &DeliverWorker{s: s}
	return w.Work(context.Background(), &river.Job[DeliverArgs]{
		JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: MaxDeliveryAttempts},
		Args:   DeliverArgs{DeliveryID: deliveryID},
	})
}

func create(t *testing.T, s *Service, tenantID, url string, enabled bool, events ...string) (Endpoint, string) {
	t.Helper()
	ep, secret, err := s.CreateEndpoint(context.Background(), EndpointInput{TenantID: tenantID, URL: url, Events: events, Enabled: enabled})
	if err != nil {
		t.Fatal(err)
	}
	return ep, secret
}

func TestIntegrationEnqueueFanOut(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	tenantA, tenantB := newTenant(t, s), newTenant(t, s)
	url := "http://127.0.0.1:1/hook"
	status, _ := create(t, s, tenantA, url, true, EventMessageStatusChanged)
	both, _ := create(t, s, tenantA, url, true, EventInboundReceived, EventMessageStatusChanged)
	inboundOnly, _ := create(t, s, tenantA, url, true, EventInboundReceived)
	disabled, _ := create(t, s, tenantA, url, false, EventMessageStatusChanged)
	otherTenant, _ := create(t, s, tenantB, url, true, EventMessageStatusChanged)

	enqueue(t, s, tenantA, EventMessageStatusChanged, "evt_1", map[string]string{"messageId": "m1", "status": "DELIVERED"})

	for _, c := range []struct {
		ep   Endpoint
		want int
	}{{status, 1}, {both, 1}, {inboundOnly, 0}, {disabled, 0}, {otherTenant, 0}} {
		ds := deliveriesOf(t, s, c.ep.ID)
		if len(ds) != c.want {
			t.Fatalf("endpoint %v: %d deliveries, want %d", c.ep.Events, len(ds), c.want)
		}
		if c.want == 1 {
			d := ds[0]
			if d.EventID != "evt_1" || d.Status != StatusPending || d.TenantID != tenantA || d.EventType != EventMessageStatusChanged {
				t.Fatalf("delivery = %+v", d)
			}
			var env struct {
				Type      string            `json:"type"`
				Timestamp string            `json:"timestamp"`
				Data      map[string]string `json:"data"`
			}
			if err := json.Unmarshal(d.Payload, &env); err != nil || env.Type != EventMessageStatusChanged ||
				env.Data["messageId"] != "m1" || env.Timestamp == "" {
				t.Fatalf("payload %s: %+v %v", d.Payload, env, err)
			}
		}
	}
	var jobsN int
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'webhooks.deliver' AND queue = 'webhooks'`).Scan(&jobsN); err != nil {
		t.Fatal(err)
	}
	if jobsN != 2 {
		t.Fatalf("%d delivery jobs, want 2", jobsN)
	}

	// A rolled-back business transaction leaves nothing behind.
	boom := errors.New("rollback")
	err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		if err := s.Enqueue(ctx, tx, tenantA, EventMessageStatusChanged, "evt_2", nil); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) || len(deliveriesOf(t, s, status.ID)) != 1 {
		t.Fatalf("rollback kept deliveries: %v", err)
	}

	// No subscribed endpoint: no-op; invalid input: error.
	enqueue(t, s, ids.NewString(), EventInboundReceived, "evt_3", nil)
	if err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		return s.Enqueue(ctx, tx, tenantA, "message.bogus", "evt_4", nil)
	}); !errors.Is(err, ErrInvalidEvents) {
		t.Fatalf("unknown event = %v", err)
	}
}

func TestIntegrationDeliverSuccess(t *testing.T) {
	s := newTestService(t)
	rc := newReceiver(t, http.StatusNoContent, "")
	tenant := newTenant(t, s)
	ep, secret := create(t, s, tenant, rc.srv.URL+"/hook?token=abc", true, EventMessageStatusChanged)
	enqueue(t, s, tenant, EventMessageStatusChanged, "evt_ok", map[string]any{"messageId": "m1"})
	d := deliveriesOf(t, s, ep.ID)[0]

	if err := work(s, d.ID, 1); err != nil {
		t.Fatalf("Work = %v", err)
	}
	reqs := rc.requests()
	if len(reqs) != 1 {
		t.Fatalf("%d requests", len(reqs))
	}
	h := reqs[0].header
	if h.Get("webhook-id") != "evt_ok" || h.Get("Content-Type") != "application/json" ||
		h.Get("User-Agent") != "TekmaPayamak-Webhooks/1" {
		t.Fatalf("headers %v", h)
	}
	if string(reqs[0].body) != string(d.Payload) && !jsonEqual(reqs[0].body, d.Payload) {
		t.Fatalf("body %s, payload %s", reqs[0].body, d.Payload)
	}
	if err := Verify(secret, h.Get("webhook-id"), h.Get("webhook-timestamp"), h.Get("webhook-signature"),
		reqs[0].body, 5*time.Minute, time.Now()); err != nil {
		t.Fatalf("signature: %v", err)
	}
	got, err := s.GetDelivery(context.Background(), d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusSucceeded || got.Attempts != 1 || got.DeliveredAt == nil || got.NextAttemptAt != nil ||
		got.LastStatusCode == nil || *got.LastStatusCode != 204 {
		t.Fatalf("delivery after success = %+v", got)
	}
	// A duplicate job for a settled delivery sends nothing.
	if err := work(s, d.ID, 2); err != nil || len(rc.requests()) != 1 {
		t.Fatalf("duplicate job: %v, %d requests", err, len(rc.requests()))
	}
}

func jsonEqual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	xa, _ := json.Marshal(x)
	ya, _ := json.Marshal(y)
	return string(xa) == string(ya)
}

func TestIntegrationDeliverFailureAndFinal(t *testing.T) {
	s := newTestService(t)
	rc := newReceiver(t, http.StatusInternalServerError, "boom")
	tenant := newTenant(t, s)
	ep, _ := create(t, s, tenant, rc.srv.URL, true, EventInboundReceived)
	enqueue(t, s, tenant, EventInboundReceived, "evt_fail", map[string]any{"from": "989121234567"})
	d := deliveriesOf(t, s, ep.ID)[0]

	before := time.Now()
	if err := work(s, d.ID, 1); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("Work = %v, want an HTTP 500 error", err)
	}
	got, _ := s.GetDelivery(context.Background(), d.ID)
	if got.Status != StatusPending || got.Attempts != 1 || got.LastStatusCode == nil || *got.LastStatusCode != 500 ||
		got.LastError != "HTTP 500: boom" || got.NextAttemptAt == nil {
		t.Fatalf("after failure = %+v", got)
	}
	if wait := got.NextAttemptAt.Sub(before); wait < 4*time.Second || wait > 10*time.Second {
		t.Fatalf("next attempt in %v, want ≈5s", wait)
	}

	// A redirect is a failure too (never followed).
	rc.mu.Lock()
	rc.status = http.StatusFound
	rc.mu.Unlock()
	if err := work(s, d.ID, 2); err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("redirect Work = %v", err)
	}

	// The final attempt marks the delivery failed and ends the job.
	rc.mu.Lock()
	rc.status = http.StatusBadGateway
	rc.mu.Unlock()
	if err := work(s, d.ID, MaxDeliveryAttempts); err != nil {
		t.Fatalf("final Work = %v, want nil", err)
	}
	got, _ = s.GetDelivery(context.Background(), d.ID)
	if got.Status != StatusFailed || got.Attempts != 3 || *got.LastStatusCode != 502 || got.NextAttemptAt != nil {
		t.Fatalf("after final = %+v", got)
	}

	// Unreachable endpoint: transport error, no status code.
	ep2, _ := create(t, s, tenant, "http://127.0.0.1:1/x", true, EventMessageStatusChanged)
	enqueue(t, s, tenant, EventMessageStatusChanged, "evt_down", nil)
	d2 := deliveriesOf(t, s, ep2.ID)[0]
	if err := work(s, d2.ID, 1); err == nil {
		t.Fatal("unreachable endpoint succeeded")
	}
	got, _ = s.GetDelivery(context.Background(), d2.ID)
	if got.LastStatusCode != nil || got.LastError == "" || strings.Contains(got.LastError, "/x") {
		t.Fatalf("transport failure recorded as %+v", got)
	}
}

func TestIntegrationReplayRotateDisable(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	rc := newReceiver(t, http.StatusOK, "ok")
	tenant := newTenant(t, s)
	ep, oldSecret := create(t, s, tenant, rc.srv.URL, true, EventMessageStatusChanged)
	enqueue(t, s, tenant, EventMessageStatusChanged, "evt_r", map[string]int{"n": 1})
	d := deliveriesOf(t, s, ep.ID)[0]
	if err := work(s, d.ID, 1); err != nil {
		t.Fatal(err)
	}

	newSecret, err := s.RotateSecret(ctx, ep.ID)
	if err != nil || newSecret == oldSecret {
		t.Fatalf("RotateSecret = %q, %v", newSecret, err)
	}
	rd, err := s.Replay(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rd.ID == d.ID || rd.EventID != "evt_r" || rd.Status != StatusPending || rd.EndpointID != ep.ID {
		t.Fatalf("replay = %+v", rd)
	}
	if len(deliveriesOf(t, s, ep.ID)) != 2 {
		t.Fatal("replay did not add a delivery")
	}
	if err := work(s, rd.ID, 1); err != nil {
		t.Fatal(err)
	}
	reqs := rc.requests()
	last := reqs[len(reqs)-1]
	h := last.header
	if h.Get("webhook-id") != "evt_r" {
		t.Fatalf("replay webhook-id %q", h.Get("webhook-id"))
	}
	if err := Verify(newSecret, "evt_r", h.Get("webhook-timestamp"), h.Get("webhook-signature"), last.body, time.Minute, time.Now()); err != nil {
		t.Fatalf("new secret: %v", err)
	}
	if err := Verify(oldSecret, "evt_r", h.Get("webhook-timestamp"), h.Get("webhook-signature"), last.body, time.Minute, time.Now()); !errors.Is(err, ErrSignatureMismatch) {
		t.Fatalf("old secret still verifies: %v", err)
	}

	// Disabled endpoint: pending delivery fails without a request; replay refused.
	enqueue(t, s, tenant, EventMessageStatusChanged, "evt_d", nil)
	var pending Delivery
	for _, x := range deliveriesOf(t, s, ep.ID) {
		if x.EventID == "evt_d" {
			pending = x
		}
	}
	off := false
	if _, err := s.UpdateEndpoint(ctx, ep.ID, EndpointPatch{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	n := len(rc.requests())
	if err := work(s, pending.ID, 1); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetDelivery(ctx, pending.ID)
	if got.Status != StatusFailed || got.LastError != "endpoint disabled" || len(rc.requests()) != n {
		t.Fatalf("disabled delivery = %+v", got)
	}
	if _, err := s.Replay(ctx, d.ID); !errors.Is(err, ErrEndpointDisabled) {
		t.Fatalf("replay to disabled = %v", err)
	}
	if _, err := s.Replay(ctx, ids.NewString()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("replay unknown = %v", err)
	}

	// Deleting the endpoint removes its deliveries; a leftover job ends quietly.
	if err := s.DeleteEndpoint(ctx, ep.ID); err != nil {
		t.Fatal(err)
	}
	if err := work(s, pending.ID, 2); err != nil {
		t.Fatalf("job after delete = %v", err)
	}
	if _, err := s.GetEndpoint(ctx, ep.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetEndpoint after delete = %v", err)
	}
	if err := s.DeleteEndpoint(ctx, ep.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete = %v", err)
	}
}

func TestIntegrationEndpointCRUDAndLists(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	tenant := newTenant(t, s)
	var created []Endpoint
	for i := 0; i < 5; i++ {
		ep, secret := create(t, s, tenant, "http://127.0.0.1:1/h", true, EventMessageStatusChanged)
		if !strings.HasPrefix(secret, "whsec_") {
			t.Fatalf("secret %q", secret)
		}
		created = append(created, ep)
	}
	create(t, s, newTenant(t, s), "http://127.0.0.1:1/other", true, EventInboundReceived)

	var all []Endpoint
	cursor := ""
	for {
		page, next, err := s.ListEndpoints(ctx, tenant, cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, page...)
		if next == "" {
			break
		}
		cursor = next
	}
	if len(all) != 5 || all[0].ID != created[4].ID || all[4].ID != created[0].ID {
		t.Fatalf("paged list = %d items", len(all))
	}
	if everything, _, err := s.ListEndpoints(ctx, "", "", 0); err != nil || len(everything) != 6 {
		t.Fatalf("list all = %d, %v", len(everything), err)
	}
	if _, _, err := s.ListEndpoints(ctx, tenant, "garbage", 10); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("bad cursor = %v", err)
	}

	// Stored secret is encrypted, never plaintext.
	var enc string
	if err := s.DB.QueryRow(ctx, `SELECT secret_enc FROM webhook_endpoints WHERE id = $1`, created[0].ID).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(enc, "whsec_") {
		t.Fatal("secret stored in plaintext")
	}

	url := "http://127.0.0.1:2/new"
	events := []string{EventInboundReceived, EventInboundReceived}
	desc := "CRM"
	up, err := s.UpdateEndpoint(ctx, created[0].ID, EndpointPatch{URL: &url, Events: &events, Description: &desc})
	if err != nil || up.URL != url || len(up.Events) != 1 || up.Description != "CRM" || !up.UpdatedAt.After(created[0].UpdatedAt.Add(-time.Second)) {
		t.Fatalf("update = %+v, %v", up, err)
	}
	if got, _ := s.GetEndpoint(ctx, created[0].ID); got.URL != url || got.Description != "CRM" {
		t.Fatalf("get after update = %+v", got)
	}
	bad := "ftp://x"
	if _, err := s.UpdateEndpoint(ctx, created[0].ID, EndpointPatch{URL: &bad}); !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("bad url update = %v", err)
	}
	none := []string{}
	if _, err := s.UpdateEndpoint(ctx, created[0].ID, EndpointPatch{Events: &none}); !errors.Is(err, ErrInvalidEvents) {
		t.Fatalf("empty events update = %v", err)
	}
	if _, err := s.UpdateEndpoint(ctx, ids.NewString(), EndpointPatch{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update unknown = %v", err)
	}
	if _, _, err := s.CreateEndpoint(ctx, EndpointInput{TenantID: "nope", URL: url, Events: events}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("bad tenant = %v", err)
	}
	strict := &Service{DB: s.DB, Box: s.Box, Jobs: s.Jobs}
	if _, _, err := strict.CreateEndpoint(ctx, EndpointInput{TenantID: tenant, URL: "http://example.com/h", Events: events}); !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("http in prod-like = %v", err)
	}

	// Delivery list filters.
	enqueue(t, s, tenant, EventMessageStatusChanged, "evt_l", nil)
	ds, _, err := s.ListDeliveries(ctx, DeliveryFilter{TenantID: tenant, Status: StatusPending}, "", 50)
	if err != nil || len(ds) != 4 { // created[1..4] still subscribe to status_changed
		t.Fatalf("pending deliveries = %d, %v", len(ds), err)
	}
	if ds, _, _ := s.ListDeliveries(ctx, DeliveryFilter{TenantID: tenant, Status: StatusSucceeded}, "", 50); len(ds) != 0 {
		t.Fatalf("succeeded = %d", len(ds))
	}
	if _, _, err := s.ListDeliveries(ctx, DeliveryFilter{Status: "weird"}, "", 50); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("bad status filter = %v", err)
	}
	if _, err := s.GetDelivery(ctx, "not-a-uuid"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetDelivery bad id = %v", err)
	}
}

func TestIntegrationRegisterWorkers(t *testing.T) {
	s := &Service{}
	w := river.NewWorkers()
	if err := s.RegisterWorkers(w); err != nil {
		t.Fatal(err)
	}
	if err := s.RegisterWorkers(w); err == nil {
		t.Fatal("registering twice should fail")
	}
}
