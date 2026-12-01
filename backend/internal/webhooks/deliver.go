package webhooks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/riverqueue/river"

	"tekmapayamak/internal/platform/db"
)

// requestTimeout bounds one delivery POST.
const requestTimeout = 10 * time.Second

// maxErrorLen bounds the stored last_error (bytes).
const maxErrorLen = 500

// retrySchedule is the delay after a failed attempt n (index n-1): about
// 72h in total over MaxDeliveryAttempts attempts.
var retrySchedule = []time.Duration{
	5 * time.Second, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 5 * time.Hour,
	10 * time.Hour, 10 * time.Hour, 10 * time.Hour, 10 * time.Hour, 12 * time.Hour, 12 * time.Hour,
}

// retryDelay returns the wait after failed attempt n (1-based).
func retryDelay(attempt int) time.Duration {
	switch {
	case attempt < 1:
		return retrySchedule[0]
	case attempt > len(retrySchedule):
		return retrySchedule[len(retrySchedule)-1]
	}
	return retrySchedule[attempt-1]
}

// DeliverWorker sends one delivery (River worker of DeliverArgs).
type DeliverWorker struct {
	river.WorkerDefaults[DeliverArgs]
	s *Service
}

// NextRetry schedules the retry after a failed attempt: 5s, 5m, 30m, 2h,
// 5h, 10h, 10h, 10h, 10h, 12h, 12h.
func (w *DeliverWorker) NextRetry(job *river.Job[DeliverArgs]) time.Time {
	return w.s.now().Add(retryDelay(job.Attempt))
}

// deliveryTarget is a delivery joined with its endpoint.
type deliveryTarget struct {
	status     string
	endpointID string
	eventID    string
	payload    []byte
	url        string
	secretEnc  string
	enabled    bool
}

// Work posts the delivery. It returns an error (River retries) after a
// failed attempt, and nil once the delivery succeeded or failed for good.
func (w *DeliverWorker) Work(ctx context.Context, job *river.Job[DeliverArgs]) error {
	s := w.s
	id := job.Args.DeliveryID
	var t deliveryTarget
	err := s.DB.QueryRow(ctx, `
		SELECT d.status, d.endpoint_id, d.event_id, d.payload::text, e.url, e.secret_enc, e.enabled
		FROM webhook_deliveries d JOIN webhook_endpoints e ON e.id = d.endpoint_id
		WHERE d.id = $1`, id).Scan(&t.status, &t.endpointID, &t.eventID, &t.payload, &t.url, &t.secretEnc, &t.enabled)
	if err != nil {
		if db.IsNotFound(err) {
			// The endpoint was deleted (deliveries cascade): nothing to send.
			s.log().InfoContext(ctx, "webhook delivery gone (endpoint deleted)", "delivery_id", id)
			return nil
		}
		return fmt.Errorf("webhooks: load delivery: %w", err)
	}
	if t.status != StatusPending {
		return nil // already settled (e.g. a duplicate job)
	}
	if !t.enabled {
		return s.finish(ctx, id, false, nil, "endpoint disabled", true, time.Time{})
	}
	secret, err := s.Box.DecryptString(t.secretEnc, secretAAD(t.endpointID))
	if err != nil {
		return fmt.Errorf("webhooks: decrypt secret of endpoint %s: %w", t.endpointID, err)
	}

	code, sendErr := s.post(ctx, t, secret)
	final := job.Attempt >= job.MaxAttempts
	if sendErr == nil {
		return s.finish(ctx, id, true, &code, "", true, time.Time{})
	}
	s.log().WarnContext(ctx, "webhook delivery failed", "delivery_id", id, "endpoint_id", t.endpointID,
		"attempt", job.Attempt, "status_code", code, "final", final, "err", sendErr.Error())
	var codePtr *int
	if code != 0 {
		codePtr = &code
	}
	if err := s.finish(ctx, id, false, codePtr, sendErr.Error(), final, w.NextRetry(job)); err != nil {
		return err
	}
	if final {
		return nil
	}
	return sendErr
}

// post sends one attempt. It returns the HTTP status (0 when none was
// received) and a non-nil error unless the answer was 2xx.
func (s *Service) post(ctx context.Context, t deliveryTarget, secret string) (int, error) {
	ts := s.now()
	sig, err := Sign(secret, t.eventID, ts, t.payload)
	if err != nil {
		return 0, err
	}
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodPost, t.url, bytes.NewReader(t.payload))
	if err != nil {
		return 0, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "TekmaPayamak-Webhooks/1")
	req.Header.Set("webhook-id", t.eventID)
	req.Header.Set("webhook-timestamp", strconv.FormatInt(ts.Unix(), 10))
	req.Header.Set("webhook-signature", sig)
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return 0, fmt.Errorf("request failed: %w", unwrapURLError(err))
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorLen))
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20)) // let the connection be reused
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.StatusCode, nil
	}
	msg := "HTTP " + strconv.Itoa(resp.StatusCode)
	if b := strings.TrimSpace(string(body)); b != "" {
		msg += ": " + b
	}
	return resp.StatusCode, errors.New(msg)
}

// unwrapURLError drops the *url.Error wrapper, whose message repeats the
// endpoint URL (it may carry customer tokens in its query).
func unwrapURLError(err error) error {
	var ue interface{ Unwrap() error }
	if errors.As(err, &ue) {
		if inner := ue.Unwrap(); inner != nil {
			return inner
		}
	}
	return err
}

// finish records an attempt. ok marks success; final (on failure) marks
// the delivery failed; otherwise it stays pending until nextAt.
func (s *Service) finish(ctx context.Context, id string, ok bool, code *int, errMsg string, final bool, nextAt time.Time) error {
	// Bookkeeping must survive a cancelled job context (shutdown).
	ctx = context.WithoutCancel(ctx)
	var err error
	switch {
	case ok:
		_, err = s.DB.Exec(ctx, `
			UPDATE webhook_deliveries SET status = 'succeeded', attempts = attempts + 1, last_status_code = $2,
				last_error = NULL, next_attempt_at = NULL, delivered_at = $3
			WHERE id = $1 AND status = 'pending'`, id, code, s.now())
	case final:
		_, err = s.DB.Exec(ctx, `
			UPDATE webhook_deliveries SET status = 'failed', attempts = attempts + 1,
				last_status_code = COALESCE($2, last_status_code), last_error = $3, next_attempt_at = NULL
			WHERE id = $1 AND status = 'pending'`, id, code, sanitizeError(errMsg))
	default:
		_, err = s.DB.Exec(ctx, `
			UPDATE webhook_deliveries SET attempts = attempts + 1, last_status_code = $2, last_error = $3,
				next_attempt_at = $4
			WHERE id = $1 AND status = 'pending'`, id, code, sanitizeError(errMsg), nextAt)
	}
	if err != nil {
		return fmt.Errorf("webhooks: record attempt: %w", err)
	}
	return nil
}

// sanitizeError makes msg storable in a text column: valid UTF-8, no NUL,
// at most maxErrorLen bytes on a rune boundary.
func sanitizeError(msg string) string {
	msg = strings.ToValidUTF8(strings.ReplaceAll(msg, "\x00", ""), "?")
	if len(msg) <= maxErrorLen {
		return msg
	}
	cut := maxErrorLen
	for cut > 0 && !isRuneStart(msg[cut]) {
		cut--
	}
	return msg[:cut]
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }

// httpClient returns the client used for deliveries: a copy of HTTPClient
// (or the default) that never follows redirects.
func (s *Service) httpClient() *http.Client {
	s.clientOnce.Do(func() {
		var c http.Client
		if s.HTTPClient != nil {
			c = *s.HTTPClient
		} else {
			c = http.Client{Transport: newTransport(s.AllowPrivate)}
		}
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		s.client = &c
	})
	return s.client
}

// newTransport returns a transport without proxy support whose dialer, when
// !allowPrivate, refuses non-public destinations after DNS resolution.
func newTransport(allowPrivate bool) *http.Transport {
	d := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	if !allowPrivate {
		d.Control = guardDial
	}
	return &http.Transport{
		Proxy:                 nil, // a proxy would bypass the address check
		DialContext:           d.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: requestTimeout,
	}
}

// errBlockedAddress is returned by guardDial for a non-public destination.
var errBlockedAddress = errors.New("webhooks: destination address not allowed")

// guardDial is a net.Dialer Control function rejecting non-public IPs. It
// runs after DNS resolution, for every address tried.
func guardDial(_, address string, _ syscall.RawConn) error {
	ip, err := dialHostIP(address)
	if err != nil || !publicIP(ip) {
		return errBlockedAddress
	}
	return nil
}
