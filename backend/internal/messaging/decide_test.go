package messaging

import (
	"fmt"
	"testing"
	"time"

	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/routing"
)

func perr(c providers.ErrorClass, s providers.ErrorScope) *providers.Error {
	return &providers.Error{Class: c, Scope: s, Code: "t"}
}

func TestDecideError(t *testing.T) {
	bulk, otp := routing.ClassBulk, routing.ClassOTP
	tests := []struct {
		name       string
		err        *providers.Error
		class      routing.TrafficClass
		attempts   int
		idempotent bool
		want       action
		final      providers.Status
		trip       bool
	}{
		{"permanent request finalizes", &providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeRequest,
			Status: providers.StatusRejectedContent}, bulk, 1, false, actFinal, providers.StatusRejectedContent, false},
		{"permanent default scope is request", perr(providers.ClassPermanent, ""), bulk, 1, false, actFinal, providers.StatusFailed, false},
		{"permanent sender line fails over", perr(providers.ClassPermanent, providers.ScopeSenderLine), bulk, 1, false, actFailover, "", true},
		{"permanent capability fails over", perr(providers.ClassPermanent, providers.ScopeCapability), bulk, 1, false, actFailover, "", true},
		{"account blocked fails over", perr(providers.ClassAccountBlocked, providers.ScopeAccount), bulk, 1, false, actFailover, "", true},
		{"ambiguous non-idempotent", perr(providers.ClassAmbiguous, providers.ScopeAccount), bulk, 1, false, actAmbiguous, "", false},
		{"ambiguous idempotent retries", perr(providers.ClassAmbiguous, providers.ScopeAccount), bulk, 1, true, actRetry, "", false},
		{"ambiguous idempotent exhausted", perr(providers.ClassAmbiguous, providers.ScopeAccount), bulk, 3, true, actAmbiguous, "", false},
		{"ambiguous otp fails over (plan §2)", perr(providers.ClassAmbiguous, providers.ScopeAccount), otp, 1, false, actFailover, "", false},
		{"ambiguous otp idempotent retries first", perr(providers.ClassAmbiguous, providers.ScopeAccount), otp, 1, true, actRetry, "", false},
		{"transient bulk retries", perr(providers.ClassTransient, providers.ScopeAccount), bulk, 1, false, actRetry, "", false},
		{"transient bulk exhausted", perr(providers.ClassTransient, providers.ScopeAccount), bulk, 3, false, actFailover, "", false},
		{"transient otp fails over at once", perr(providers.ClassTransient, providers.ScopeAccount), otp, 1, false, actFailover, "", false},
		{"rate limited retries", perr(providers.ClassRateLimited, providers.ScopeAccount), bulk, 2, false, actRetry, "", false},
		{"outside window defers", perr(providers.ClassOutsideWindow, providers.ScopeAccount), bulk, 1, false, actDefer, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := decideError(tt.err, tt.class, tt.attempts, tt.idempotent)
			if d.act != tt.want || d.final != tt.final || d.trip != tt.trip {
				t.Fatalf("decision = %s final=%q trip=%v, want %s %q %v", d.act, d.final, d.trip, tt.want, tt.final, tt.trip)
			}
		})
	}
}

func TestDecideResult(t *testing.T) {
	rej := providers.RecipientResult{Outcome: providers.OutcomeRejected, Status: providers.StatusRejectedBlacklist,
		Err: &providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeRecipient}}
	if d := decideResult(rej, routing.ClassBulk, 1, false); d.act != actFinal || d.final != providers.StatusRejectedBlacklist {
		t.Fatalf("rejected = %+v", d)
	}
	routeRej := rej
	routeRej.Err = &providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeSenderLine}
	if d := decideResult(routeRej, routing.ClassBulk, 1, false); d.act != actFailover {
		t.Fatalf("route-scoped rejection = %+v", d)
	}
	retry := providers.RecipientResult{Outcome: providers.OutcomeRetry, Err: perr(providers.ClassTransient, providers.ScopeAccount)}
	if d := decideResult(retry, routing.ClassBulk, 1, false); d.act != actRetry || d.transient {
		t.Fatalf("retry = %+v (one recipient never counts against the breaker)", d)
	}
	amb := providers.RecipientResult{Outcome: providers.OutcomeAmbiguous, Status: providers.StatusAmbiguous,
		Err: perr(providers.ClassAmbiguous, providers.ScopeRecipient)}
	if d := decideResult(amb, routing.ClassBulk, 1, false); d.act != actAmbiguous {
		t.Fatalf("ambiguous = %+v", d)
	}
	if d := decideResult(amb, routing.ClassOTP, 1, false); d.act != actFailover || !d.ambiguous || d.retryable {
		t.Fatalf("ambiguous otp = %+v (must fail over, flagged ambiguous, never retried on the same route)", d)
	}
	if d := decideError(perr(providers.ClassAmbiguous, providers.ScopeAccount), routing.ClassOTP, 1, false); !d.ambiguous || d.trip || d.transient {
		t.Fatalf("ambiguous otp error = %+v", d)
	}
	if d := decideResult(providers.RecipientResult{Outcome: providers.OutcomePendingDLR}, routing.ClassBulk, 1, false); d.act != actPending {
		t.Fatalf("pending = %+v", d)
	}
}

func TestRetryDelay(t *testing.T) {
	if d := retryDelay(&providers.Error{RetryAfter: 7 * time.Second}, routing.ClassBulk, 1); d != 7*time.Second {
		t.Fatalf("RetryAfter ignored: %v", d)
	}
	if d := retryDelay(nil, routing.ClassOTP, 3); d != 2*time.Second {
		t.Fatalf("otp delay = %v", d)
	}
	if a, b := retryDelay(nil, routing.ClassBulk, 1), retryDelay(nil, routing.ClassBulk, 2); a != 10*time.Second || b != 20*time.Second {
		t.Fatalf("backoff = %v, %v", a, b)
	}
	if d := retryDelay(nil, routing.ClassBulk, 50); d != 10*time.Minute {
		t.Fatalf("cap = %v", d)
	}
}

func msgs(numbers []string, parts int) []*Message {
	out := make([]*Message, len(numbers))
	for i, n := range numbers {
		out[i] = &Message{ID: fmt.Sprint(i), MSISDN: n, Parts: parts}
	}
	return out
}

func TestChunk(t *testing.T) {
	caps := providers.Capabilities{MaxRecipientsPerCall: 3, MaxTotalParts: 8}
	calls, big := chunk(msgs([]string{"1", "2", "3", "4", "5"}, 2), caps)
	// 8 parts per call at 2 parts each → 3 recipients max by count, 4 by parts → 3.
	if len(calls) != 2 || len(calls[0]) != 3 || len(calls[1]) != 2 || len(big) != 0 {
		t.Fatalf("calls = %d/%d big=%d", len(calls), len(calls[0]), len(big))
	}
	calls, _ = chunk(msgs([]string{"1", "1", "1", "2"}, 1), providers.Capabilities{})
	if len(calls) != 3 || len(calls[0]) != 2 {
		t.Fatalf("duplicates: %d calls, first %d", len(calls), len(calls[0]))
	}
	for _, c := range calls {
		seen := map[string]bool{}
		for _, m := range c {
			if seen[m.MSISDN] {
				t.Fatal("repeated MSISDN in one call")
			}
			seen[m.MSISDN] = true
		}
	}
	_, big = chunk(msgs([]string{"1"}, 9), caps)
	if len(big) != 1 {
		t.Fatal("a message longer than MaxTotalParts must be reported")
	}
	// Mirrors providers.SubmitRequest.Validate for every produced call.
	calls, _ = chunk(msgs([]string{"1", "2", "3", "4", "5", "6", "7"}, 3), caps)
	for _, c := range calls {
		total := 0
		for _, m := range c {
			total += m.Parts
		}
		if len(c) > caps.MaxRecipientsPerCall || total > caps.MaxTotalParts {
			t.Fatalf("call over limits: %d recipients %d parts", len(c), total)
		}
	}
}

func TestClassifyAndShape(t *testing.T) {
	if classify(KindOTP, lines.ClassAdvertising) != routing.ClassOTP ||
		classify(KindSMS, lines.ClassAdvertising) != routing.ClassBulk ||
		classify(KindP2P, lines.ClassService) != routing.ClassTransactional {
		t.Fatal("classify")
	}
	if submitKindOf(KindOTP, true) != providers.SubmitTemplate || submitKindOf(KindOTP, false) != providers.SubmitBroadcast ||
		submitKindOf(KindP2P, false) != providers.SubmitP2P {
		t.Fatal("submitKindOf")
	}
	if priorityOf(routing.ClassOTP) >= priorityOf(routing.ClassTransactional) ||
		priorityOf(routing.ClassTransactional) >= priorityOf(routing.ClassBulk) {
		t.Fatal("OTP must be fetched first")
	}
}

func TestCursorRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 2, 10, 11, 12, 13, time.UTC)
	c := EncodeCursor(at, "id-1")
	got, key, err := DecodeCursor(c)
	if err != nil || !got.Equal(at) || key != "id-1" {
		t.Fatalf("round trip = %v %q %v", got, key, err)
	}
	if _, _, err := DecodeCursor("!!"); err == nil {
		t.Fatal("garbage cursor accepted")
	}
}
