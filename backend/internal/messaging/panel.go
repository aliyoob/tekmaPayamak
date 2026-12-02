package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/httpx"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/money"
	"tekmapayamak/internal/platform/msisdn"
)

// Panel send limits (SmsSendRequest in api/portal/openapi.yaml).
const (
	// MaxPanelRecipients bounds the recipients (or per-recipient bodies)
	// of one panel send, before it is split into requests.
	MaxPanelRecipients = 50000
	// MaxPanelScheduleDays bounds sendAt of a panel send (intake itself
	// allows MaxScheduleAhead).
	MaxPanelScheduleDays = 30
)

// PanelSend is one customer-panel send before it is split into requests
// of at most MaxRecipients recipients (KindSMS) or MaxP2PMessages bodies
// (KindP2P).
type PanelSend struct {
	TenantID string
	// UserID is the portal user; it scopes the Idempotency-Key.
	UserID string
	// Live is false for a sandbox (simulated) send.
	Live       bool
	Kind       Kind // KindSMS or KindP2P
	Sender     string
	Recipients []string // KindSMS
	Body       string   // KindSMS
	P2P        []P2PItem
	SendAt     *time.Time
	// IdempotencyKey ("" = none) with RequestHash, the fingerprint of the
	// whole call: a repeat by the same user returns the original result.
	IdempotencyKey string
	RequestHash    string
}

// PanelResult answers a panel send.
type PanelResult struct {
	RequestIDs []string
	Sandbox    bool
	Status     string // queued | scheduled | deferred
	SendAt     *time.Time
	// Accepted messages were created; Rejected recipients were skipped
	// (invalid, duplicate, opted out, blacklisted). Accepted + Rejected is
	// the number of recipients (or bodies) of the call.
	Accepted   int
	Rejected   int
	TotalParts int
	TotalPrice money.Rial
	// Replayed is true when the result was replayed for an Idempotency-Key.
	Replayed bool
}

// SendPanel sends a panel call through the same intake as the Public API
// (Source panel, no API key), split into several requests when it is
// larger than one request allows. The requests commit together or not at
// all: the call is one transaction, so a refusal of any part (insufficient
// funds, daily limit) sends nothing. A part whose recipients are all
// refused is skipped; when every part is, the call fails like Send with
// 422 invalid_recipients. A number repeated across parts is skipped as a
// duplicate, as within one request.
//
// The Idempotency-Key is stored on every request of the call, as
// "u:<user>:<key>#<part>", unique per tenant among keyless requests.
func (s *Service) SendPanel(ctx context.Context, ps PanelSend) (PanelResult, error) {
	if ps.Kind != KindSMS && ps.Kind != KindP2P {
		return PanelResult{}, fmt.Errorf("messaging: panel send: unsupported kind %q", ps.Kind)
	}
	total := len(ps.Recipients)
	if ps.Kind == KindP2P {
		total = len(ps.P2P)
	}
	if total == 0 || total > MaxPanelRecipients {
		field := "recipients"
		if ps.Kind == KindP2P {
			field = "p2p"
		}
		return PanelResult{}, validation(httpx.FieldError{Field: field, Code: "count",
			Message: "between 1 and " + strconv.Itoa(MaxPanelRecipients) + " recipients"})
	}
	ins := splitPanel(ps)
	if ps.IdempotencyKey != "" {
		if res, ok, err := s.replayPanel(ctx, ps, len(ins), total); ok || err != nil {
			return res, err
		}
	}
	res, err := s.sendPanel(ctx, ins, total)
	if err != nil && ps.IdempotencyKey != "" && isIdempotencyConflict(err) {
		// A concurrent call with the same key won the race.
		if res, ok, rerr := s.replayPanel(ctx, ps, len(ins), total); ok || rerr != nil {
			return res, rerr
		}
	}
	return res, err
}

// panelKey is the stored Idempotency-Key of part i of a panel call.
func panelKey(userID, key string, i int) string {
	return "u:" + userID + ":" + key + "#" + strconv.Itoa(i)
}

// splitPanel cuts a panel call into intake requests. Recipients are cut
// in call order; a number already sent to by an earlier part is dropped
// (it counts as rejected), so a part never repeats another part's number.
func splitPanel(ps PanelSend) []SendInput {
	base := SendInput{TenantID: ps.TenantID, Live: ps.Live, Source: SourcePanel, Kind: ps.Kind, Sender: ps.Sender,
		Body: ps.Body, SendAt: ps.SendAt, RequestHash: ps.RequestHash}
	var ins []SendInput
	add := func(in SendInput) {
		if ps.IdempotencyKey != "" {
			in.IdempotencyKey = panelKey(ps.UserID, ps.IdempotencyKey, len(ins))
		}
		ins = append(ins, in)
	}
	if ps.Kind == KindP2P {
		for start := 0; start < len(ps.P2P); start += MaxP2PMessages {
			in := base
			in.P2P = ps.P2P[start:min(start+MaxP2PMessages, len(ps.P2P))]
			add(in)
		}
		return ins
	}
	seenBefore := map[string]bool{}
	seenHere := map[string]bool{}
	cur := make([]string, 0, min(len(ps.Recipients), MaxRecipients))
	flush := func() {
		in := base
		in.Recipients = cur
		add(in)
		for n := range seenHere {
			seenBefore[n] = true
		}
		seenHere = map[string]bool{}
		cur = make([]string, 0, MaxRecipients)
	}
	for _, raw := range ps.Recipients {
		c, err := msisdn.Normalize(raw)
		if len(cur) == MaxRecipients {
			flush()
		}
		if err == nil && seenBefore[c] {
			continue
		}
		cur = append(cur, raw)
		if err == nil {
			seenHere[c] = true
		}
	}
	if len(cur) > 0 || len(ins) == 0 {
		flush()
	}
	return ins
}

// sendPanel runs every part's intake in one transaction.
func (s *Service) sendPanel(ctx context.Context, ins []SendInput, total int) (PanelResult, error) {
	var results []SendResult
	err := db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		results = results[:0]
		var firstRefusal error
		for _, in := range ins {
			p, err := prepare(in)
			if err != nil {
				return err
			}
			it := &intake{in: in, p: p, now: s.Clock.Now(), body: in.Body, reqID: ids.NewString()}
			res, err := s.sendTx(ctx, tx, it)
			var he *httpx.Error
			if errors.As(err, &he) && he.Code == CodeInvalidRecipients {
				// Nothing was written for this part (the refusal comes
				// before any statement that writes).
				if firstRefusal == nil {
					firstRefusal = err
				}
				continue
			}
			if err != nil {
				return err
			}
			results = append(results, res)
		}
		if len(results) == 0 {
			return firstRefusal
		}
		return nil
	})
	if err != nil {
		return PanelResult{}, err
	}
	return aggregatePanel(results, total), nil
}

// replayPanel returns the stored result of an earlier call with the same
// key (ok false when there is none).
func (s *Service) replayPanel(ctx context.Context, ps PanelSend, parts, total int) (PanelResult, bool, error) {
	if _, err := ids.Parse(ps.TenantID); err != nil {
		return PanelResult{}, false, nil
	}
	// Look a little beyond the parts of this call: the audience of a group
	// send may have changed since the original call.
	keys := make([]string, 0, parts+10)
	for i := 0; i < parts+10; i++ {
		keys = append(keys, panelKey(ps.UserID, ps.IdempotencyKey, i))
	}
	rows, err := s.DB.Query(ctx, `SELECT request_hash, response FROM message_requests
		WHERE tenant_id = $1 AND api_key_id IS NULL AND idempotency_key = ANY($2)
		ORDER BY created_at, id`, ps.TenantID, keys)
	if err != nil {
		return PanelResult{}, false, fmt.Errorf("messaging: idempotency lookup: %w", err)
	}
	defer rows.Close()
	var results []SendResult
	for rows.Next() {
		var (
			hash *string
			resp []byte
		)
		if err := rows.Scan(&hash, &resp); err != nil {
			return PanelResult{}, false, err
		}
		if deref(hash) != ps.RequestHash || len(resp) == 0 {
			return PanelResult{}, false, apiErr(http.StatusUnprocessableEntity, CodeIdempotencyReused,
				"Idempotency-Key was already used with a different request")
		}
		var res SendResult
		if err := json.Unmarshal(resp, &res); err != nil {
			return PanelResult{}, false, fmt.Errorf("messaging: idempotency replay: %w", err)
		}
		results = append(results, res)
	}
	if err := rows.Err(); err != nil {
		return PanelResult{}, false, err
	}
	if len(results) == 0 {
		return PanelResult{}, false, nil
	}
	out := aggregatePanel(results, total)
	out.Replayed = true
	return out, true, nil
}

func aggregatePanel(results []SendResult, total int) PanelResult {
	out := PanelResult{RequestIDs: make([]string, 0, len(results)), Status: "queued"}
	for _, r := range results {
		out.RequestIDs = append(out.RequestIDs, r.RequestID)
		out.Sandbox = r.Sandbox
		out.Accepted += r.Accepted
		out.TotalParts += r.TotalParts
		out.TotalPrice += r.TotalPrice
		// Every part shares the line and the time, so their status
		// agrees; keep the first non-queued one defensively.
		if out.Status == "queued" && r.Status != "queued" {
			out.Status, out.SendAt = r.Status, r.SendAt
		}
	}
	out.Rejected = max(total-out.Accepted, 0)
	return out
}
