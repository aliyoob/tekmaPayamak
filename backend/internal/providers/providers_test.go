package providers_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/fake"
)

var allStatuses = []providers.Status{
	providers.StatusAccepted, providers.StatusDeferred, providers.StatusQueued, providers.StatusSubmitting,
	providers.StatusSubmitted, providers.StatusQueuedAtProvider, providers.StatusSentToOperator,
	providers.StatusDelivered, providers.StatusUndelivered, providers.StatusExpired, providers.StatusUnknown,
	providers.StatusRejectedBlacklist, providers.StatusRejectedContent, providers.StatusRejectedSender,
	providers.StatusRejectedInvalid, providers.StatusFailedProvider, providers.StatusFailed,
	providers.StatusAmbiguous, providers.StatusCanceled,
}

func TestCanTransition(t *testing.T) {
	cases := []struct {
		from, to providers.Status
		want     bool
	}{
		// happy path (§8)
		{providers.StatusAccepted, providers.StatusQueued, true},
		{providers.StatusAccepted, providers.StatusDeferred, true},
		{providers.StatusDeferred, providers.StatusQueued, true},
		{providers.StatusQueued, providers.StatusSubmitting, true},
		{providers.StatusSubmitting, providers.StatusSubmitted, true},
		{providers.StatusSubmitted, providers.StatusQueuedAtProvider, true},
		{providers.StatusQueuedAtProvider, providers.StatusSentToOperator, true},
		{providers.StatusSentToOperator, providers.StatusDelivered, true},
		{providers.StatusSubmitted, providers.StatusDelivered, true}, // DLR may skip states
		// submit outcomes
		{providers.StatusSubmitting, providers.StatusDeferred, true}, // outside window (PishgamRayan 12/56)
		{providers.StatusSubmitting, providers.StatusQueued, true},   // retry / failover
		{providers.StatusSubmitting, providers.StatusAmbiguous, true},
		{providers.StatusSubmitting, providers.StatusFailed, true},
		{providers.StatusSubmitting, providers.StatusRejectedContent, true}, // Error.Status
		{providers.StatusSubmitting, providers.StatusFailedProvider, true},
		{providers.StatusQueued, providers.StatusDeferred, true},
		{providers.StatusQueued, providers.StatusFailed, true}, // no eligible route
		// cancel only before SUBMITTING
		{providers.StatusAccepted, providers.StatusCanceled, true},
		{providers.StatusQueued, providers.StatusCanceled, true},
		{providers.StatusDeferred, providers.StatusCanceled, true},
		{providers.StatusSubmitting, providers.StatusCanceled, false},
		{providers.StatusSubmitted, providers.StatusCanceled, false},
		{providers.StatusAmbiguous, providers.StatusCanceled, false},
		{providers.StatusSentToOperator, providers.StatusCanceled, false},
		// late provider rejection after acceptance
		{providers.StatusSubmitted, providers.StatusRejectedBlacklist, true},
		{providers.StatusSentToOperator, providers.StatusRejectedBlacklist, true},
		// FAILED is our own decision, never after the provider accepted
		{providers.StatusSubmitted, providers.StatusFailed, false},
		// ambiguity resolution
		{providers.StatusAmbiguous, providers.StatusSubmitted, true},
		{providers.StatusAmbiguous, providers.StatusDelivered, true},
		{providers.StatusAmbiguous, providers.StatusFailed, true},
		{providers.StatusAmbiguous, providers.StatusQueued, true},
		// backwards / skipping submit
		{providers.StatusSentToOperator, providers.StatusSubmitted, false},
		{providers.StatusSubmitted, providers.StatusSubmitting, false},
		{providers.StatusSubmitted, providers.StatusQueued, false},
		{providers.StatusQueued, providers.StatusSubmitted, false},
		{providers.StatusAccepted, providers.StatusSubmitting, false},
		{providers.StatusSubmitted, providers.StatusSubmitted, false},
		// finals are sticky
		{providers.StatusDelivered, providers.StatusUndelivered, false},
		{providers.StatusCanceled, providers.StatusQueued, false},
		{providers.StatusFailed, providers.StatusSubmitted, false},
		// unknown statuses
		{"nope", providers.StatusQueued, false},
		{providers.StatusQueued, "nope", false},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%s->%s", c.from, c.to), func(t *testing.T) {
			if got := providers.CanTransition(c.from, c.to); got != c.want {
				t.Errorf("CanTransition(%s, %s) = %v, want %v", c.from, c.to, got, c.want)
			}
		})
	}
}

func TestTransitionInvariants(t *testing.T) {
	for _, from := range allStatuses {
		outgoing := 0
		for _, to := range allStatuses {
			if !providers.CanTransition(from, to) {
				continue
			}
			outgoing++
			if from.IsFinal() {
				t.Errorf("final %s has a transition to %s", from, to)
			}
			if to == providers.StatusCanceled && from != providers.StatusAccepted &&
				from != providers.StatusQueued && from != providers.StatusDeferred {
				t.Errorf("CANCELED reachable from %s", from)
			}
		}
		if !from.IsFinal() && outgoing == 0 {
			t.Errorf("non-final %s is a dead end", from)
		}
	}
}

func TestStatusSupersedes(t *testing.T) {
	cases := []struct {
		from, to providers.Status
		want     bool
	}{
		{providers.StatusSubmitted, providers.StatusSentToOperator, true},
		{providers.StatusSentToOperator, providers.StatusSubmitted, false}, // out-of-order DLR
		{providers.StatusSentToOperator, providers.StatusQueuedAtProvider, false},
		{providers.StatusQueuedAtProvider, providers.StatusSentToOperator, true},
		{providers.StatusSentToOperator, providers.StatusDelivered, true},
		{providers.StatusDelivered, providers.StatusUndelivered, false}, // final is sticky
		{providers.StatusAmbiguous, providers.StatusSubmitted, true},    // provider found it
		{providers.StatusSubmitted, providers.StatusRejectedBlacklist, true},
		// not provider reports: lifecycle decisions belong to CanTransition
		{providers.StatusQueued, providers.StatusCanceled, false},
		{providers.StatusSubmitted, providers.StatusCanceled, false},
		{providers.StatusAmbiguous, providers.StatusFailed, false},
		{providers.StatusSubmitting, providers.StatusDeferred, false},
		// DLR racing the submit worker: not applicable yet
		{providers.StatusSubmitting, providers.StatusDelivered, false},
	}
	for _, c := range cases {
		if got := c.from.Supersedes(c.to); got != c.want {
			t.Errorf("%s -> %s = %v, want %v", c.from, c.to, got, c.want)
		}
	}
	if providers.StatusAmbiguous.IsFinal() {
		t.Error("AMBIGUOUS must not be final")
	}
	if !providers.Status("DELIVERED").Valid() || providers.Status("nope").Valid() {
		t.Error("Valid")
	}
}

func TestAsError(t *testing.T) {
	if e := providers.AsError(context.DeadlineExceeded); e.Class != providers.ClassAmbiguous {
		t.Errorf("deadline -> %s", e.Class)
	}
	if e := providers.AsError(errors.New("x")); e.Class != providers.ClassTransient {
		t.Errorf("plain -> %s", e.Class)
	}
	if providers.AsError(nil) != nil {
		t.Error("nil -> non-nil")
	}
	pe := &providers.Error{Class: providers.ClassAccountBlocked, Code: "pishgamrayan.66"}
	if e := providers.AsError(fmt.Errorf("wrapped: %w", pe)); e != pe {
		t.Error("should unwrap *Error")
	}
	if pe.Retryable(true) {
		t.Error("account_blocked must not be retryable")
	}
	amb := &providers.Error{Class: providers.ClassAmbiguous}
	if amb.Retryable(false) || !amb.Retryable(true) {
		t.Error("ambiguous retry depends on idempotency")
	}
}

func TestErrorScopeSemantics(t *testing.T) {
	cases := []struct {
		name           string
		err            providers.Error
		scope          providers.ErrorScope
		routeIndep     bool
		final          providers.Status
		messageContain string
	}{
		{"permanent default is request", providers.Error{Class: providers.ClassPermanent, Code: "x.4"},
			providers.ScopeRequest, true, providers.StatusFailed, "permanent/request"},
		{"filtered content carries status", providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeRequest,
			Code: "x.5", Status: providers.StatusRejectedContent}, providers.ScopeRequest, true, providers.StatusRejectedContent, "x.5"},
		{"recipient", providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeRecipient, Status: providers.StatusRejectedInvalid},
			providers.ScopeRecipient, true, providers.StatusRejectedInvalid, "recipient"},
		{"template missing on this route fails over", providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeTemplate, Code: "x.31"},
			providers.ScopeTemplate, false, providers.StatusFailed, "template"},
		{"capability", providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeCapability},
			providers.ScopeCapability, false, providers.StatusFailed, "capability"},
		{"expired sender line", providers.Error{Class: providers.ClassAccountBlocked, Scope: providers.ScopeSenderLine, Code: "x.19"},
			providers.ScopeSenderLine, false, providers.StatusFailedProvider, "sender_line"},
		{"account default", providers.Error{Class: providers.ClassAccountBlocked, Code: "x.66"},
			providers.ScopeAccount, false, providers.StatusFailedProvider, "account_blocked/account"},
		{"transient default", providers.Error{Class: providers.ClassTransient},
			providers.ScopeAccount, false, providers.StatusFailed, "transient"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := c.err
			if got := e.EffectiveScope(); got != c.scope {
				t.Errorf("EffectiveScope = %s, want %s", got, c.scope)
			}
			if !e.EffectiveScope().Valid() {
				t.Errorf("EffectiveScope %q not Valid", e.EffectiveScope())
			}
			if got := e.RouteIndependent(); got != c.routeIndep {
				t.Errorf("RouteIndependent = %v, want %v", got, c.routeIndep)
			}
			if got := e.FinalStatus(); got != c.final {
				t.Errorf("FinalStatus = %s, want %s", got, c.final)
			}
			if !strings.Contains(e.Error(), c.messageContain) {
				t.Errorf("Error() = %q, want it to contain %q", e.Error(), c.messageContain)
			}
		})
	}
	if providers.ErrorScope("").Valid() || providers.ErrorScope("line").Valid() {
		t.Error("ErrorScope.Valid accepts unknown scope")
	}
}

// numbers returns n distinct canonical mobiles.
func numbers(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("98912%07d", i)
	}
	return out
}

func recipients(n int, body string) []providers.Recipient {
	out := make([]providers.Recipient, n)
	for i, m := range numbers(n) {
		out[i] = providers.Recipient{MessageID: fmt.Sprintf("m%d", i), MSISDN: m, Body: body}
	}
	return out
}

func TestTotalParts(t *testing.T) {
	long := strings.Repeat("a", 161)   // 2 GSM-7 parts
	persian := strings.Repeat("س", 71) // 2 UCS-2 parts
	cases := []struct {
		name      string
		req       providers.SubmitRequest
		want      int
		wantExact bool
	}{
		{"broadcast counts body", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Body: long, Recipients: recipients(10, "")}, 20, true},
		{"broadcast declared higher wins", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Body: "hi", Parts: 3, Recipients: recipients(10, "")}, 30, true},
		{"broadcast declared lower ignored", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Body: long, Parts: 1, Recipients: recipients(10, "")}, 20, true},
		{"p2p sums per recipient", providers.SubmitRequest{Kind: providers.SubmitP2P, Recipients: []providers.Recipient{
			{Body: "hi"}, {Body: long}, {Body: persian}, {Body: "x", Parts: 4},
		}}, 1 + 2 + 2 + 4, true},
		{"template known parts", providers.SubmitRequest{Kind: providers.SubmitTemplate, Parts: 2, Recipients: recipients(5, "")}, 10, true},
		{"template unknown parts", providers.SubmitRequest{Kind: providers.SubmitTemplate, Recipients: recipients(5, "")}, 5, false},
		{"template p2p mixed", providers.SubmitRequest{Kind: providers.SubmitTemplateP2P, Recipients: []providers.Recipient{
			{Parts: 2}, {},
		}}, 3, false},
		{"template p2p request parts fallback", providers.SubmitRequest{Kind: providers.SubmitTemplateP2P, Parts: 2, Recipients: []providers.Recipient{
			{Parts: 3}, {},
		}}, 5, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, exact := c.req.TotalParts()
			if got != c.want || exact != c.wantExact {
				t.Errorf("TotalParts = (%d, %v), want (%d, %v)", got, exact, c.want, c.wantExact)
			}
		})
	}
}

func TestSubmitRequestValidate(t *testing.T) {
	caps := providers.Capabilities{Broadcast: true, P2P: true, Template: true, TemplateP2P: true,
		MaxRecipientsPerCall: 100, MaxTotalParts: 100}
	long := strings.Repeat("a", 161) // 2 parts
	dup := recipients(2, "hi")
	dup[1].MSISDN = dup[0].MSISDN
	dupID := recipients(2, "hi")
	dupID[1].MessageID = dupID[0].MessageID
	landline := recipients(1, "hi")
	landline[0].MSISDN = "983131234567"
	noID := recipients(1, "hi")
	noID[0].MessageID = ""

	cases := []struct {
		name  string
		req   providers.SubmitRequest
		caps  providers.Capabilities
		code  string
		scope providers.ErrorScope
	}{
		{"ok broadcast", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "5000", Body: "hi", Recipients: recipients(100, "")}, caps, "", ""},
		{"ok p2p at limit", providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: "5000", Recipients: recipients(50, long)}, caps, "", ""},
		{"ok template", providers.SubmitRequest{Kind: providers.SubmitTemplate, Sender: "5000", TemplateRef: "12", Recipients: recipients(3, "")}, caps, "", ""},
		{"no limits", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "5000", Body: long, Recipients: recipients(300, "")},
			providers.Capabilities{Broadcast: true}, "", ""},
		{"no recipients", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "5000", Body: "hi"}, caps, providers.CodeNoRecipients, providers.ScopeRequest},
		{"unknown kind", providers.SubmitRequest{Sender: "5000", Body: "hi", Recipients: recipients(1, "")}, caps, providers.CodeInvalidRequest, providers.ScopeRequest},
		{"unsupported kind fails over", providers.SubmitRequest{Kind: providers.SubmitTemplate, Sender: "5000", TemplateRef: "1", Recipients: recipients(1, "")},
			providers.Capabilities{Broadcast: true}, providers.CodeUnsupportedKind, providers.ScopeCapability},
		{"empty sender", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Body: "hi", Recipients: recipients(1, "")}, caps, providers.CodeInvalidRequest, providers.ScopeRequest},
		{"empty broadcast body", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "5000", Recipients: recipients(1, "")}, caps, providers.CodeInvalidRequest, providers.ScopeRequest},
		{"empty template ref", providers.SubmitRequest{Kind: providers.SubmitTemplateP2P, Sender: "5000", Recipients: recipients(1, "")}, caps, providers.CodeInvalidRequest, providers.ScopeRequest},
		{"empty p2p body", providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: "5000", Recipients: recipients(1, "")}, caps, providers.CodeInvalidRequest, providers.ScopeRequest},
		{"101 recipients", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "5000", Body: "hi", Recipients: recipients(101, "")}, caps, providers.CodeTooManyRecipients, providers.ScopeRequest},
		{"100 recipients x 3 parts (code 23)", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: "5000", Body: "hi", Parts: 3, Recipients: recipients(100, "")}, caps, providers.CodeTooManyParts, providers.ScopeRequest},
		{"p2p summed parts over limit", providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: "5000", Recipients: recipients(51, long)}, caps, providers.CodeTooManyParts, providers.ScopeRequest},
		{"duplicate msisdn", providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: "5000", Recipients: dup}, caps, providers.CodeDuplicateMSISDN, providers.ScopeRequest},
		{"duplicate message id", providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: "5000", Recipients: dupID}, caps, providers.CodeDuplicateMessageID, providers.ScopeRequest},
		{"landline is not an sms destination", providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: "5000", Recipients: landline}, caps, providers.CodeInvalidRequest, providers.ScopeRequest},
		{"empty message id", providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: "5000", Recipients: noID}, caps, providers.CodeInvalidRequest, providers.ScopeRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.req.Validate(c.caps)
			if c.code == "" {
				if err != nil {
					t.Fatalf("unexpected error %v", err)
				}
				return
			}
			pe := providers.AsError(err)
			if err == nil || pe.Code != c.code || pe.Class != providers.ClassPermanent || pe.EffectiveScope() != c.scope {
				t.Fatalf("got %v, want permanent %s/%s", err, c.scope, c.code)
			}
			if strings.Contains(pe.Message, "98912") {
				t.Errorf("message leaks a phone number: %q", pe.Message)
			}
		})
	}
}

func TestRecipientResultValidate(t *testing.T) {
	perm := &providers.Error{Class: providers.ClassPermanent, Scope: providers.ScopeRecipient}
	cases := []struct {
		name string
		r    providers.RecipientResult
		ok   bool
	}{
		{"accepted", providers.RecipientResult{MessageID: "m", Outcome: providers.OutcomeAccepted, Status: providers.StatusSubmitted}, true},
		{"pending dlr", providers.RecipientResult{MessageID: "m", Outcome: providers.OutcomePendingDLR, Status: providers.StatusSubmitted}, true},
		{"rejected", providers.RecipientResult{MessageID: "m", Outcome: providers.OutcomeRejected, Status: providers.StatusRejectedBlacklist, Err: perm}, true},
		{"retry throttled", providers.RecipientResult{MessageID: "m", Outcome: providers.OutcomeRetry,
			Err: &providers.Error{Class: providers.ClassRateLimited}}, true},
		{"ambiguous", providers.RecipientResult{MessageID: "m", Outcome: providers.OutcomeAmbiguous, Status: providers.StatusAmbiguous,
			Err: &providers.Error{Class: providers.ClassAmbiguous}}, true},
		{"zero outcome", providers.RecipientResult{MessageID: "m", Status: providers.StatusSubmitted}, false},
		{"no message id", providers.RecipientResult{Outcome: providers.OutcomeAccepted, Status: providers.StatusSubmitted}, false},
		{"accepted with err", providers.RecipientResult{MessageID: "m", Outcome: providers.OutcomeAccepted, Status: providers.StatusSubmitted, Err: perm}, false},
		{"rejected without err", providers.RecipientResult{MessageID: "m", Outcome: providers.OutcomeRejected, Status: providers.StatusRejectedContent}, false},
		{"rejected non-final", providers.RecipientResult{MessageID: "m", Outcome: providers.OutcomeRejected, Status: providers.StatusQueued, Err: perm}, false},
		{"rejected as canceled", providers.RecipientResult{MessageID: "m", Outcome: providers.OutcomeRejected, Status: providers.StatusCanceled, Err: perm}, false},
		{"rejected transient", providers.RecipientResult{MessageID: "m", Outcome: providers.OutcomeRejected, Status: providers.StatusFailed,
			Err: &providers.Error{Class: providers.ClassTransient}}, false},
		{"retry with status", providers.RecipientResult{MessageID: "m", Outcome: providers.OutcomeRetry, Status: providers.StatusQueued,
			Err: &providers.Error{Class: providers.ClassTransient}}, false},
		{"retry permanent", providers.RecipientResult{MessageID: "m", Outcome: providers.OutcomeRetry, Err: perm}, false},
		{"retry ambiguous", providers.RecipientResult{MessageID: "m", Outcome: providers.OutcomeRetry,
			Err: &providers.Error{Class: providers.ClassAmbiguous}}, false},
		{"ambiguous wrong status", providers.RecipientResult{MessageID: "m", Outcome: providers.OutcomeAmbiguous, Status: providers.StatusSubmitted,
			Err: &providers.Error{Class: providers.ClassAmbiguous}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.r.Validate(); (err == nil) != c.ok {
				t.Errorf("Validate() = %v, want ok=%v", err, c.ok)
			}
		})
	}
	for o := providers.OutcomeAccepted; o <= providers.OutcomePendingDLR; o++ {
		if !o.Valid() || strings.HasPrefix(o.String(), "Outcome(") {
			t.Errorf("outcome %d not valid/named", o)
		}
	}
	if providers.Outcome(0).Valid() {
		t.Error("zero outcome valid")
	}
}

func TestSubmitResultValidate(t *testing.T) {
	req := providers.SubmitRequest{Recipients: recipients(2, "")}
	acc := func(id string, o providers.Outcome) providers.RecipientResult {
		return providers.RecipientResult{MessageID: id, Outcome: o, Status: providers.StatusSubmitted}
	}
	cases := []struct {
		name string
		res  providers.SubmitResult
		ok   bool
	}{
		{"ok", providers.SubmitResult{Results: []providers.RecipientResult{acc("m0", providers.OutcomeAccepted), acc("m1", providers.OutcomeAccepted)}}, true},
		{"dropped covered", providers.SubmitResult{ProviderDropped: 1,
			Results: []providers.RecipientResult{acc("m0", providers.OutcomePendingDLR), acc("m1", providers.OutcomePendingDLR)}}, true},
		{"dropped not covered", providers.SubmitResult{ProviderDropped: 2,
			Results: []providers.RecipientResult{acc("m0", providers.OutcomePendingDLR), acc("m1", providers.OutcomeAccepted)}}, false},
		{"missing result", providers.SubmitResult{Results: []providers.RecipientResult{acc("m0", providers.OutcomeAccepted)}}, false},
		{"wrong order", providers.SubmitResult{Results: []providers.RecipientResult{acc("m1", providers.OutcomeAccepted), acc("m0", providers.OutcomeAccepted)}}, false},
		{"bad recipient", providers.SubmitResult{Results: []providers.RecipientResult{acc("m0", providers.OutcomeAccepted), acc("m1", 0)}}, false},
		{"negative dropped", providers.SubmitResult{ProviderDropped: -1,
			Results: []providers.RecipientResult{acc("m0", providers.OutcomeAccepted), acc("m1", providers.OutcomeAccepted)}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.res.Validate(req); (err == nil) != c.ok {
				t.Errorf("Validate() = %v, want ok=%v", err, c.ok)
			}
		})
	}
}

func TestRegistry(t *testing.T) {
	r := providers.NewRegistry()
	fake.Register(r)
	r.Register(providers.KindSMPP, providers.PlacementGateway, func(providers.Account, providers.FactoryDeps) (providers.Adapter, error) {
		return nil, nil
	})
	if got := r.Placement(providers.KindFake); got != providers.PlacementAnyProcess {
		t.Errorf("fake placement = %s", got)
	}
	if got := r.Placement(providers.KindSMPP); got != providers.PlacementGateway {
		t.Errorf("smpp placement = %s", got)
	}
	if got := r.Kinds(); len(got) != 2 || got[0] != providers.KindFake || got[1] != providers.KindSMPP {
		t.Errorf("Kinds = %v", got)
	}

	a, err := r.Build(providers.Account{ID: "a1", Kind: providers.KindFake}, providers.FactoryDeps{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := providers.AsSMS(a); !ok {
		t.Error("fake must be an SMSProvider")
	}
	if _, err := r.Build(providers.Account{ID: "s", Kind: providers.KindSMPP}, providers.FactoryDeps{}); err == nil {
		t.Error("nil adapter from factory must fail Build")
	}
	if _, err := r.Build(providers.Account{Kind: "nope"}, providers.FactoryDeps{}); !errors.Is(err, providers.ErrUnknownKind) {
		t.Errorf("unknown kind: %v", err)
	}

	mustPanic := func(name string, f func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: expected panic", name)
			}
		}()
		f()
	}
	// CheckConfig: SMPP registered no ConfigCheck, so only the shared rules
	// (a JSON object whose kind, if present, is the kind) apply; it never
	// builds the adapter (this factory would return a nil adapter).
	for _, c := range []struct {
		kind providers.Kind
		raw  string
		ok   bool
	}{
		{providers.KindSMPP, ``, true},
		{providers.KindSMPP, `{"kind":"smpp","host":"h","anyKey":1}`, true},
		{providers.KindSMPP, `{"host":"h"}`, true},
		{providers.KindSMPP, `{"kind":"fake"}`, false},
		{providers.KindSMPP, `[1]`, false},
		{providers.KindFake, `{"kind":"fake","autoDeliver":true}`, true},
		{providers.KindFake, `{"kind":"fake","typo":1}`, false},
	} {
		if err := r.CheckConfig(c.kind, json.RawMessage(c.raw)); (err == nil) != c.ok {
			t.Errorf("CheckConfig(%s, %s) = %v, want ok=%v", c.kind, c.raw, err, c.ok)
		}
	}
	if err := r.CheckConfig("nope", nil); !errors.Is(err, providers.ErrUnknownKind) {
		t.Errorf("CheckConfig of unknown kind: %v", err)
	}
	checked := 0
	r.Register("checked", providers.PlacementGateway,
		func(providers.Account, providers.FactoryDeps) (providers.Adapter, error) {
			t.Error("CheckConfig must not build the adapter")
			return nil, nil
		},
		providers.WithConfigCheck(func(raw json.RawMessage) error {
			checked++
			if string(raw) != `{"x":1}` {
				return errors.New("bad")
			}
			return nil
		}))
	if err := r.CheckConfig("checked", json.RawMessage(`{"x":1}`)); err != nil || checked != 1 {
		t.Errorf("registered ConfigCheck: err %v, calls %d", err, checked)
	}
	if err := r.CheckConfig("checked", json.RawMessage(`{}`)); err == nil || err.Error() != "bad" {
		t.Errorf("ConfigCheck error must be returned unwrapped: %v", err)
	}

	mustPanic("duplicate", func() { fake.Register(r) })
	mustPanic("nil factory", func() { r.Register("x", providers.PlacementAnyProcess, nil) })
	mustPanic("bad placement", func() {
		r.Register("y", providers.Placement(7), func(providers.Account, providers.FactoryDeps) (providers.Adapter, error) { return nil, nil })
	})
}

func TestCapabilitiesSupports(t *testing.T) {
	c := providers.Capabilities{Broadcast: true, TemplateP2P: true}
	want := map[providers.SubmitKind]bool{
		providers.SubmitBroadcast: true, providers.SubmitP2P: false,
		providers.SubmitTemplate: false, providers.SubmitTemplateP2P: true, 0: false,
	}
	for k, w := range want {
		if got := c.Supports(k); got != w {
			t.Errorf("Supports(%s) = %v, want %v", k, got, w)
		}
	}
}
