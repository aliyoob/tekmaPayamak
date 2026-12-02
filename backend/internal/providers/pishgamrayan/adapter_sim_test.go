package pishgamrayan

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/pishgamrayan/pishgamsim"
)

const (
	smsLine   = "5000123321123"
	voiceLine = "913000000"
)

// t0 is 2026-12-01 13:30:00 Tehran.
var t0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

type simEnv struct {
	sim   *pishgamsim.Server
	url   string
	clk   *clock.Fake
	reg   *providers.Registry
	ws    *WSAdapter
	smart *SmartAdapter
}

func newSimEnv(t *testing.T, o pishgamsim.Options, cfg string) *simEnv {
	t.Helper()
	clk := clock.NewFake(t0)
	o.Clock = clk
	sim := pishgamsim.New(o)
	srv := httptest.NewServer(sim.Handler())
	t.Cleanup(srv.Close)
	if cfg == "" {
		cfg = `{}`
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(cfg), &m)
	m["baseUrl"] = srv.URL
	raw, _ := json.Marshal(m)

	reg := providers.NewRegistry()
	Register(reg, Options{DenyOfficialEndpoint: true})
	deps := providers.FactoryDeps{HTTPClient: srv.Client(), Clock: clk}
	ws, err := reg.Build(providers.Account{ID: "acc-ws", Kind: providers.KindPishgamWS, Config: raw, Secret: pishgamsim.DefaultToken}, deps)
	if err != nil {
		t.Fatal(err)
	}
	sm, err := reg.Build(providers.Account{ID: "acc-smart", Kind: providers.KindPishgamSmart, Config: raw, Secret: pishgamsim.DefaultToken}, deps)
	if err != nil {
		t.Fatal(err)
	}
	return &simEnv{sim: sim, url: srv.URL, clk: clk, reg: reg, ws: ws.(*WSAdapter), smart: sm.(*SmartAdapter)}
}

func (e *simEnv) adapterWith(t *testing.T, token string) *WSAdapter {
	t.Helper()
	cfg, err := ParseConfig(providers.KindPishgamWS, json.RawMessage(`{"baseUrl":"`+e.url+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	return NewWSAdapter("other", cfg, token, providers.FactoryDeps{Clock: e.clk})
}

func rc(id, n string) providers.Recipient { return providers.Recipient{MessageID: id, MSISDN: n} }

func lastBody(t *testing.T, sim *pishgamsim.Server, method string) map[string]any {
	t.Helper()
	reqs := sim.RequestsTo(method)
	if len(reqs) == 0 {
		t.Fatalf("no %s request", method)
	}
	var m map[string]any
	if err := json.Unmarshal(reqs[len(reqs)-1].Body, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func mustSubmit(t *testing.T, a *WSAdapter, req providers.SubmitRequest) providers.SubmitResult {
	t.Helper()
	res, err := a.Submit(context.Background(), req)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if err := res.Validate(req); err != nil {
		t.Fatalf("result violates the contract: %v", err)
	}
	return res
}

func outcomes(res providers.SubmitResult) []providers.Outcome {
	var out []providers.Outcome
	for _, r := range res.Results {
		out = append(out, r.Outcome)
	}
	return out
}

func asPE(t *testing.T, err error) *providers.Error {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error")
	}
	pe, ok := err.(*providers.Error)
	if !ok {
		t.Fatalf("error %T is not *providers.Error: %v", err, err)
	}
	return pe
}

func TestSubmitShapes(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	recips := []providers.Recipient{rc("m1", "989121111111"), rc("m2", "989352222222")}

	res := mustSubmit(t, e.ws, providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: smsLine, Body: "سلام", Recipients: recips})
	if res.BatchRef == "" || res.RawCode != "1" || !slices.Equal(outcomes(res), []providers.Outcome{providers.OutcomeAccepted, providers.OutcomeAccepted}) {
		t.Errorf("broadcast %+v", res)
	}
	if b := lastBody(t, e.sim, "Send"); len(b["messageBodies"].([]any)) != 1 || len(b["recipientNumbers"].([]any)) != 2 {
		t.Errorf("broadcast body %v", b)
	}

	p2p := []providers.Recipient{rc("m1", "989121111111"), rc("m2", "989352222222")}
	p2p[0].Body, p2p[1].Body = "کد شما 1234", "کد شما 5678"
	res = mustSubmit(t, e.ws, providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: smsLine, Recipients: p2p})
	if res.RawCode != "2" {
		t.Errorf("p2p %+v", res)
	}
	if b := lastBody(t, e.sim, "Send"); fmt.Sprint(b["messageBodies"]) != "[کد شما 1234 کد شما 5678]" {
		t.Errorf("p2p bodies %v", b["messageBodies"])
	}

	res = mustSubmit(t, e.ws, providers.SubmitRequest{Kind: providers.SubmitTemplate, Sender: smsLine, TemplateRef: "1025", Params: []string{"علی", "7591"}, Recipients: recips})
	if res.RawCode != "32" {
		t.Errorf("template %+v", res)
	}
	tp := []providers.Recipient{rc("m1", "989121111111"), rc("m2", "989352222222")}
	tp[0].Params, tp[1].Params = []string{"4518"}, []string{"1269"}
	res = mustSubmit(t, e.ws, providers.SubmitRequest{Kind: providers.SubmitTemplateP2P, Sender: smsLine, TemplateRef: "1026", Recipients: tp})
	if res.RawCode != "32" {
		t.Errorf("template p2p %+v", res)
	}
	if b := lastBody(t, e.sim, "SendP2POtpSms"); fmt.Sprint(b["recipients"]) != "[map[parameters:[4518] recipientNumber:989121111111] map[parameters:[1269] recipientNumber:989352222222]]" {
		t.Errorf("template p2p body %v", b)
	}
	// A single-recipient P2P answers 1 (single send): still a success.
	one := []providers.Recipient{rc("m9", "989121111111")}
	one[0].Body = "x"
	if res := mustSubmit(t, e.ws, providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: smsLine, Recipients: one}); res.RawCode != "1" {
		t.Errorf("single p2p %+v", res)
	}
}

func TestSubmitInvalidInputsAndBlacklist(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	e.sim.Blacklist("989123333333")
	recips := []providers.Recipient{rc("ok", "989121111111"), rc("bad", "989122222222"), rc("bl", "989123333333")}
	recips[0].Body, recips[1].Body, recips[2].Body = "سلام", "متن filteredword", "سلام"
	req := providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: smsLine, Recipients: recips}
	res := mustSubmit(t, e.ws, req)
	if res.ProviderDropped != 1 {
		t.Errorf("ProviderDropped %d", res.ProviderDropped)
	}
	want := []providers.Outcome{providers.OutcomePendingDLR, providers.OutcomeRejected, providers.OutcomePendingDLR}
	if !slices.Equal(outcomes(res), want) {
		t.Fatalf("outcomes %v", outcomes(res))
	}
	rej := res.Results[1]
	if rej.Status != providers.StatusRejectedInvalid || rej.Err.Code != CodeInvalidInput || rej.Err.EffectiveScope() != providers.ScopeRecipient {
		t.Errorf("rejected %+v", rej)
	}

	// DLR tells which pending recipient was the blacklisted one.
	ups, err := e.ws.PullDLR(context.Background(), []providers.DLRQuery{
		{MessageID: "ok", BatchRef: res.BatchRef, MSISDN: "989121111111"},
		{MessageID: "bl", BatchRef: res.BatchRef, MSISDN: "989123333333"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]providers.Status{}
	for _, u := range ups {
		got[u.MessageID] = u.Status
	}
	if got["ok"] != providers.StatusQueuedAtProvider || got["bl"] != providers.StatusRejectedBlacklist {
		t.Errorf("dlr %v", got)
	}

	// Every recipient blacklisted: whole-call 22, final REJECTED_BLACKLIST.
	_, err = e.ws.Submit(context.Background(), providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: smsLine, Body: "x", Recipients: []providers.Recipient{rc("a", "989123333333")}})
	pe := asPE(t, err)
	if pe.Code != "pishgamrayan.22" || pe.FinalStatus() != providers.StatusRejectedBlacklist || !pe.RouteIndependent() {
		t.Errorf("all blacklisted %+v", pe)
	}

	// Every P2P text filtered: 57, REJECTED_CONTENT.
	f := []providers.Recipient{rc("a", "989121111111"), rc("b", "989122222222")}
	f[0].Body, f[1].Body = "filteredword", "www.example.com filteredword"
	_, err = e.ws.Submit(context.Background(), providers.SubmitRequest{Kind: providers.SubmitP2P, Sender: smsLine, Recipients: f})
	if pe := asPE(t, err); pe.Code != "pishgamrayan.57" || pe.FinalStatus() != providers.StatusRejectedContent {
		t.Errorf("all filtered %+v", pe)
	}
}

func TestSubmitResultMapping(t *testing.T) {
	req := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Recipients: []providers.Recipient{rc("a", "989121111111"), rc("b", "989122222222"), rc("c", "989123333333")}}
	cases := []struct {
		name    string
		resp    MessageResponse
		want    []providers.Outcome
		dropped int
	}{
		{"all accepted", MessageResponse{StatusCode: 1, MessageID: 7}, []providers.Outcome{1, 1, 1}, 0},
		{"named in national form", MessageResponse{StatusCode: 1, MessageID: 7, InvalidInputs: []InvalidInput{{RecipientNumber: "09122222222"}}},
			[]providers.Outcome{providers.OutcomeAccepted, providers.OutcomeRejected, providers.OutcomeAccepted}, 0},
		{"unmatched invalid input counts as a silent drop", MessageResponse{StatusCode: 1, MessageID: 7, InvalidInputs: []InvalidInput{{RecipientNumber: "garbage"}}},
			[]providers.Outcome{providers.OutcomePendingDLR, providers.OutcomePendingDLR, providers.OutcomePendingDLR}, 1},
		{"blacklist count", MessageResponse{StatusCode: 1, MessageID: 7, BlackListCount: 2},
			[]providers.Outcome{providers.OutcomePendingDLR, providers.OutcomePendingDLR, providers.OutcomePendingDLR}, 2},
		{"inconsistent count is capped", MessageResponse{StatusCode: 1, MessageID: 7, BlackListCount: 9, InvalidInputs: []InvalidInput{{RecipientNumber: "989121111111"}}},
			[]providers.Outcome{providers.OutcomeRejected, providers.OutcomePendingDLR, providers.OutcomePendingDLR}, 2},
		{"duplicate invalid entries", MessageResponse{StatusCode: 1, MessageID: 7, InvalidInputs: []InvalidInput{{RecipientNumber: "989121111111"}, {RecipientNumber: "+98 912 111 1111"}}},
			[]providers.Outcome{providers.OutcomeRejected, providers.OutcomeAccepted, providers.OutcomeAccepted}, 0},
	}
	for _, tc := range cases {
		res := submitResult(req, &tc.resp)
		if err := res.Validate(req); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if !slices.Equal(outcomes(res), tc.want) || res.ProviderDropped != tc.dropped || res.BatchRef != "7" {
			t.Errorf("%s: %v dropped %d", tc.name, outcomes(res), res.ProviderDropped)
		}
	}
}

// TestSubmitEveryErrorCode drives each documented error code through the
// simulator and the adapter: the whole-call error is exactly the table's
// classification.
func TestSubmitEveryErrorCode(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	req := providers.SubmitRequest{Kind: providers.SubmitTemplate, Sender: smsLine, TemplateRef: "1025", Params: []string{"a", "b"}, Recipients: []providers.Recipient{rc("a", "989121111111")}}
	for code := range expectedClassification() {
		e.sim.FailNext("SendOtp", int(code))
		_, err := e.ws.Submit(context.Background(), req)
		pe := asPE(t, err)
		want := classify(epSendOtp, code)
		if pe.Class != want.Class || pe.EffectiveScope() != want.EffectiveScope() || pe.FinalStatus() != want.FinalStatus() || pe.Code != want.Code {
			t.Errorf("code %d: got %s/%s/%s, want %s/%s/%s", code, pe.Class, pe.EffectiveScope(), pe.FinalStatus(), want.Class, want.EffectiveScope(), want.FinalStatus())
		}
		if c, ok := StatusOf(err); !ok || c != code {
			t.Errorf("code %d: StatusOf %d %v", code, c, ok)
		}
	}
	// Another method's success code is not success: ambiguous for a send.
	e.sim.FailNext("SendOtp", 1)
	_, err := e.ws.Submit(context.Background(), req)
	if pe := asPE(t, err); pe.Class != providers.ClassAmbiguous {
		t.Errorf("code 1 on SendOtp: %+v", pe)
	}
}

func TestSubmitRefusedBeforeTheWire(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	var many []providers.Recipient
	for i := range 101 {
		many = append(many, rc(fmt.Sprint(i), fmt.Sprintf("98912%07d", i)))
	}
	long := strings.Repeat("س", 80) // 2 UCS-2 parts
	cases := []struct {
		name  string
		req   providers.SubmitRequest
		code  string
		scope providers.ErrorScope
	}{
		{"101 recipients", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: smsLine, Body: "x", Recipients: many}, providers.CodeTooManyRecipients, providers.ScopeRequest},
		{"recipients x parts > 100", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: smsLine, Body: long, Recipients: many[:51]}, providers.CodeTooManyParts, providers.ScopeRequest},
		{"duplicate number", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: smsLine, Body: "x", Recipients: []providers.Recipient{rc("a", "989121111111"), rc("b", "989121111111")}}, providers.CodeDuplicateMSISDN, providers.ScopeRequest},
		{"landline sms", providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: smsLine, Body: "x", Recipients: []providers.Recipient{rc("a", "983131234567")}}, providers.CodeInvalidRequest, providers.ScopeRequest},
		{"non-numeric otpId", providers.SubmitRequest{Kind: providers.SubmitTemplate, Sender: smsLine, TemplateRef: "otp-login", Recipients: []providers.Recipient{rc("a", "989121111111")}}, CodeBadTemplateRef, providers.ScopeTemplate},
	}
	for _, tc := range cases {
		_, err := e.ws.Submit(context.Background(), tc.req)
		pe := asPE(t, err)
		if pe.Code != tc.code || pe.EffectiveScope() != tc.scope || pe.Class != providers.ClassPermanent {
			t.Errorf("%s: %+v", tc.name, pe)
		}
	}
	if n := len(e.sim.Requests()); n != 0 {
		t.Errorf("%d requests reached the provider", n)
	}
}

func TestSubmitProviderSideFailures(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{SendWindow: &[2]int{8 * 60, 22 * 60}}, "")
	bc := providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: smsLine, Body: "x", Recipients: []providers.Recipient{rc("a", "989121111111")}}

	// Unknown template id → 31, template scope (fail over).
	_, err := e.ws.Submit(context.Background(), providers.SubmitRequest{Kind: providers.SubmitTemplate, Sender: smsLine, TemplateRef: "999", Recipients: bc.Recipients})
	if pe := asPE(t, err); pe.Code != "pishgamrayan.31" || pe.EffectiveScope() != providers.ScopeTemplate || pe.RouteIndependent() {
		t.Errorf("31: %+v", pe)
	}
	// Parameter count mismatch → 29, template scope.
	_, err = e.ws.Submit(context.Background(), providers.SubmitRequest{Kind: providers.SubmitTemplate, Sender: smsLine, TemplateRef: "1025", Params: []string{"only one"}, Recipients: bc.Recipients})
	if pe := asPE(t, err); pe.Code != "pishgamrayan.29" || pe.EffectiveScope() != providers.ScopeTemplate {
		t.Errorf("29: %+v", pe)
	}
	// Unknown sender line → 17, sender_line scope.
	bad := bc
	bad.Sender = "3000999"
	if pe := asPE(t, func() error { _, err := e.ws.Submit(context.Background(), bad); return err }()); pe.Code != "pishgamrayan.17" || pe.EffectiveScope() != providers.ScopeSenderLine {
		t.Errorf("17: %+v", pe)
	}
	// No credit → 66, account blocked, FAILED_PROVIDER.
	e.sim.SetCredit(0)
	if pe := asPE(t, func() error { _, err := e.ws.Submit(context.Background(), bc); return err }()); pe.Code != "pishgamrayan.66" || pe.Class != providers.ClassAccountBlocked || pe.FinalStatus() != providers.StatusFailedProvider {
		t.Errorf("66: %+v", pe)
	}
	e.sim.SetCredit(1_000_000)
	// Outside the organization's window (23:00 Tehran) → 12, deferred.
	e.clk.Set(time.Date(2026, 12, 1, 19, 30, 0, 0, time.UTC))
	if pe := asPE(t, func() error { _, err := e.ws.Submit(context.Background(), bc); return err }()); pe.Code != "pishgamrayan.12" || pe.Class != providers.ClassOutsideWindow {
		t.Errorf("12: %+v", pe)
	}
	// Raw HTTP failures.
	e.clk.Set(t0)
	e.sim.FailNextHTTP("Send", 503, "<html>maintenance</html>")
	if pe := asPE(t, func() error { _, err := e.ws.Submit(context.Background(), bc); return err }()); pe.Class != providers.ClassTransient {
		t.Errorf("503: %+v", pe)
	}
	e.sim.FailNextHTTP("Send", 200, `{"messageId": 12`)
	if pe := asPE(t, func() error { _, err := e.ws.Submit(context.Background(), bc); return err }()); pe.Class != providers.ClassAmbiguous || pe.Code != CodeBadResponse {
		t.Errorf("cut body: %+v", pe)
	}
}

func TestSubmitTimeoutIsAmbiguousAndExecuted(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, `{"timeoutSeconds":1}`)
	before := e.sim.Credit()
	e.sim.Delay("Send", 1500*time.Millisecond)
	_, err := e.ws.Submit(context.Background(), providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: smsLine, Body: "x", Recipients: []providers.Recipient{rc("a", "989121111111")}})
	pe := asPE(t, err)
	if pe.Class != providers.ClassAmbiguous || pe.Code != CodeTimeout || pe.Retryable(false) {
		t.Fatalf("timeout: %+v", pe)
	}
	// The provider did execute it: exactly why it must not be retried.
	deadline := time.Now().Add(3 * time.Second)
	for e.sim.Credit() == before && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if e.sim.Credit() == before {
		t.Error("the simulator did not execute the timed-out send")
	}
}

func TestPullDLRProgression(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	e.sim.ScriptNumber("989122222222", 2)
	res := mustSubmit(t, e.ws, providers.SubmitRequest{Kind: providers.SubmitBroadcast, Sender: smsLine, Body: "x",
		Recipients: []providers.Recipient{rc("a", "989121111111"), rc("b", "989122222222")}})
	q := []providers.DLRQuery{
		{MessageID: "a", BatchRef: res.BatchRef, MSISDN: "989121111111"},
		{MessageID: "b", BatchRef: res.BatchRef, MSISDN: "989122222222"},
		{MessageID: "gone", BatchRef: "999999999", MSISDN: "989121111111"},
		{MessageID: "nobatch", MSISDN: "989121111111"},
	}
	pull := func() map[string]providers.StatusUpdate {
		ups, err := e.ws.PullDLR(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]providers.StatusUpdate{}
		for _, u := range ups {
			m[u.MessageID] = u
		}
		return m
	}
	m := pull()
	if m["a"].Status != providers.StatusQueuedAtProvider || m["a"].RawCode != "35" || !m["a"].OccurredAt.Equal(t0) {
		t.Errorf("t+0: %+v", m["a"])
	}
	if !m["gone"].NotFound || m["gone"].Status != "" || m["gone"].RawCode != "34" {
		t.Errorf("unknown batch: %+v", m["gone"])
	}
	if _, ok := m["nobatch"]; ok {
		t.Error("a query without BatchRef must be omitted")
	}
	e.clk.Advance(time.Second)
	if m := pull(); m["a"].Status != providers.StatusSentToOperator {
		t.Errorf("t+1s: %+v", m["a"])
	}
	e.clk.Advance(3 * time.Second)
	m = pull()
	if m["a"].Status != providers.StatusDelivered || m["b"].Status != providers.StatusUndelivered {
		t.Errorf("t+4s: %+v %+v", m["a"], m["b"])
	}
	if m["a"].BatchRef != res.BatchRef || m["a"].MSISDN != "989121111111" {
		t.Errorf("echo %+v", m["a"])
	}
	// Each answer can move the message forward under the lifecycle table.
	if !providers.StatusSubmitted.Supersedes(m["a"].Status) {
		t.Error("DELIVERED must supersede SUBMITTED")
	}
	if err := e.sim.SetDelivery(mustInt(t, res.BatchRef), "989121111111", 15); err != nil {
		t.Fatal(err)
	}
	if m := pull(); m["a"].Status != providers.StatusRejectedContent {
		t.Errorf("pinned 15: %+v", m["a"])
	}
}

func mustInt(t *testing.T, s string) int64 {
	t.Helper()
	var n int64
	if _, err := fmt.Sscan(s, &n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPullDLRChunks(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	var q []providers.DLRQuery
	for i := range 150 {
		q = append(q, providers.DLRQuery{MessageID: fmt.Sprint(i), BatchRef: fmt.Sprint(500 + i%3), MSISDN: fmt.Sprintf("98912%07d", i)})
	}
	q = append(q, q[0]) // a repeated query is asked once, answered twice
	ups, err := e.ws.PullDLR(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if len(ups) != 151 {
		t.Errorf("%d updates", len(ups))
	}
	reqs := e.sim.RequestsTo("GetMultipleSmsDeliveries")
	if len(reqs) != 2 {
		t.Fatalf("%d calls, want 2 (100 + 50)", len(reqs))
	}
	var first struct{ Items []any }
	_ = json.Unmarshal(reqs[0].Body, &first)
	if len(first.Items) != 100 {
		t.Errorf("first chunk %d", len(first.Items))
	}
	// A provider error fails the whole pull.
	e.sim.FailNext("GetMultipleSmsDeliveries", 34)
	if _, err := e.ws.PullDLR(context.Background(), q[:1]); asPE(t, err).Code != "pishgamrayan.34" {
		t.Errorf("err %v", err)
	}
	if ups, err := e.ws.PullDLR(context.Background(), nil); err != nil || ups != nil {
		t.Errorf("empty pull %v %v", ups, err)
	}
}

func TestMatchDeliveryWithoutScheduledID(t *testing.T) {
	chunk := []DeliveryItem{{1, "989121111111"}, {2, "989122222222"}, {3, "989122222222"}}
	if k, ok := matchDelivery(chunk, MultipleDelivery{ToNumber: "09121111111"}); !ok || k.batch != 1 {
		t.Errorf("unique number: %v %v", k, ok)
	}
	if _, ok := matchDelivery(chunk, MultipleDelivery{ToNumber: "989122222222"}); ok {
		t.Error("ambiguous number matched")
	}
	if _, ok := matchDelivery(chunk, MultipleDelivery{ScheduledMessageID: 9, ToNumber: "989121111111"}); ok {
		t.Error("foreign id matched")
	}
}

func TestPullInbound(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	ctx := context.Background()
	e.sim.AddInbound(smsLine, "09121234567", "لغو11", t0.Add(10*time.Second))
	e.sim.AddInbound(smsLine, "+98 935 123 4567", "سلام", t0.Add(20*time.Second+500*time.Millisecond))
	e.sim.AddInbound(smsLine, "09121234567", "تکراری", t0.Add(30*time.Second))
	e.sim.AddInbound(smsLine, "09121234567", "تکراری", t0.Add(30*time.Second+200*time.Millisecond))
	e.sim.AddInbound(smsLine, "09121234567", "at the end", t0.Add(time.Minute))
	e.sim.AddInbound("50004000", "09121234567", "other line", t0.Add(15*time.Second))

	page, err := e.ws.PullInbound(ctx, smsLine, t0, t0.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if page.Truncated || len(page.Messages) != 4 {
		t.Fatalf("page %+v", page)
	}
	m := page.Messages
	if m[0].From != "989121234567" || m[1].From != "989351234567" || m[0].Text != "لغو11" || m[0].AccountID != "acc-ws" || m[0].Line != smsLine {
		t.Errorf("messages %+v", m[:2])
	}
	// The wire has whole seconds.
	if !m[1].ReceivedAt.Equal(t0.Add(20 * time.Second)) {
		t.Errorf("receivedAt %s", m[1].ReceivedAt)
	}
	// Identical copies in the same second get distinct, stable refs.
	if m[2].ProviderRef == m[3].ProviderRef || m[3].ProviderRef != m[2].ProviderRef+":1" {
		t.Errorf("copies %s %s", m[2].ProviderRef, m[3].ProviderRef)
	}
	if m[0].ProviderRef != InboundRef(smsLine, "989121234567", "لغو11", t0.Add(10*time.Second)) {
		t.Error("ref is not the documented hash")
	}

	// Non-destructive: the same window returns the same messages and refs.
	again, err := e.ws.PullInbound(ctx, smsLine, t0, t0.Add(time.Minute))
	if err != nil || !slices.EqualFunc(again.Messages, page.Messages, func(a, b providers.InboundMessage) bool { return a.ProviderRef == b.ProviderRef }) {
		t.Errorf("repeat %+v %v", again, err)
	}
	for _, r := range e.sim.RequestsTo("GetMessage") {
		var body struct {
			MarkAsRead   *bool  `json:"markAsRead"`
			DateTimeFrom string `json:"dateTimeFrom"`
			DateTimeTo   string `json:"dateTimeTo"`
		}
		_ = json.Unmarshal(r.Body, &body)
		if body.MarkAsRead == nil || *body.MarkAsRead {
			t.Fatalf("markAsRead must be sent as false: %s", r.Body)
		}
		if body.DateTimeFrom != "1405/09/10 13:30:00" || body.DateTimeTo != "1405/09/10 13:31:00" {
			t.Errorf("window %s – %s", body.DateTimeFrom, body.DateTimeTo)
		}
	}

	// Splitting at any instant partitions the window.
	mid := t0.Add(20*time.Second + 300*time.Millisecond)
	a, _ := e.ws.PullInbound(ctx, smsLine, t0, mid)
	b, _ := e.ws.PullInbound(ctx, smsLine, mid, t0.Add(time.Minute))
	if len(a.Messages)+len(b.Messages) != 4 || len(a.Messages) != 2 {
		t.Errorf("halves %d + %d", len(a.Messages), len(b.Messages))
	}
	// The end is exclusive, the start inclusive.
	if p, _ := e.ws.PullInbound(ctx, smsLine, t0.Add(time.Minute), t0.Add(2*time.Minute)); len(p.Messages) != 1 || p.Messages[0].Text != "at the end" {
		t.Errorf("start inclusive: %+v", p.Messages)
	}
	if p, _ := e.ws.PullInbound(ctx, smsLine, t0.Add(10*time.Second+500*time.Millisecond), t0.Add(11*time.Second)); len(p.Messages) != 0 {
		t.Errorf("sub-second window: %+v", p.Messages)
	}
	if p, err := e.ws.PullInbound(ctx, smsLine, t0, t0); err != nil || len(p.Messages) != 0 {
		t.Errorf("empty window: %v", err)
	}

	// Unknown line → 17.
	if _, err := e.ws.PullInbound(ctx, "3000999", t0, t0.Add(time.Minute)); asPE(t, err).Code != "pishgamrayan.17" {
		t.Errorf("unknown line: %v", err)
	}
}

func TestPullInboundTruncated(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	for i := range 130 {
		e.sim.AddInbound(smsLine, fmt.Sprintf("0912%07d", i), fmt.Sprint("msg ", i), t0.Add(time.Duration(i)*time.Second))
	}
	full, err := e.ws.PullInbound(context.Background(), smsLine, t0, t0.Add(time.Hour))
	if err != nil || !full.Truncated || len(full.Messages) != 100 {
		t.Fatalf("full window: truncated=%v n=%d err=%v", full.Truncated, len(full.Messages), err)
	}
	// The core splits a truncated window until no half is truncated.
	refs := map[string]bool{}
	var pull func(from, to time.Time)
	pull = func(from, to time.Time) {
		p, err := e.ws.PullInbound(context.Background(), smsLine, from, to)
		if err != nil {
			t.Fatal(err)
		}
		if p.Truncated {
			mid := from.Add(to.Sub(from) / 2)
			pull(from, mid)
			pull(mid, to)
			return
		}
		for _, m := range p.Messages {
			refs[m.ProviderRef] = true
		}
	}
	pull(t0, t0.Add(time.Hour))
	if len(refs) != 130 {
		t.Errorf("collected %d distinct messages, want 130", len(refs))
	}
}

func TestAccountInspection(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{Credit: 653621601}, "")
	ctx := context.Background()
	if bal, err := e.ws.Balance(ctx); err != nil || bal != 653621601 {
		t.Errorf("balance %d %v", bal, err)
	}
	lines, err := e.ws.Lines(ctx)
	want := []providers.ProviderLine{{Number: "5000123321123", Type: providers.LineSMS}, {Number: "50004000", Type: providers.LineSMS}, {Number: voiceLine, Type: providers.LineVoice}}
	if err != nil || !slices.Equal(lines, want) {
		t.Errorf("lines %+v %v", lines, err)
	}
	if err := e.ws.Health(ctx); err != nil {
		t.Errorf("health %v", err)
	}
	if ip, err := e.ws.EgressIP(ctx); err != nil || ip != "127.0.0.1" {
		t.Errorf("egress %q %v", ip, err)
	}
	sum, err := e.ws.Summary(ctx)
	if err != nil || sum.Balance != 653621601 || sum.EgressIP != "127.0.0.1" || len(sum.Lines) != 3 {
		t.Errorf("summary %+v %v", sum, err)
	}

	// Wrong token, empty token, IP not allowed.
	if pe := asPE(t, e.adapterWith(t, "wrong").Health(ctx)); pe.Code != "pishgamrayan.34" || pe.Class != providers.ClassAccountBlocked {
		t.Errorf("wrong token %+v", pe)
	}
	n := len(e.sim.Requests())
	if pe := asPE(t, e.adapterWith(t, "").Health(ctx)); pe.Code != CodeNoToken {
		t.Errorf("no token %+v", pe)
	}
	if len(e.sim.Requests()) != n {
		t.Error("a call without token reached the provider")
	}
	ipEnv := newSimEnv(t, pishgamsim.Options{AllowedIPs: []string{"10.9.9.9"}}, "")
	if pe := asPE(t, ipEnv.ws.Health(ctx)); pe.Code != "pishgamrayan.35" || pe.EffectiveScope() != providers.ScopeAccount {
		t.Errorf("ip %+v", pe)
	}
	// GetIp answers a non-2xx with the code in the body.
	if _, err := ipEnv.ws.EgressIP(ctx); asPE(t, err).Code != "pishgamrayan.35" {
		t.Errorf("egress ip refused: %v", err)
	}
	e.sim.Forbid("GetCredit", true)
	if pe := asPE(t, e.ws.Health(ctx)); pe.Code != "pishgamrayan.62" || pe.EffectiveScope() != providers.ScopeCapability {
		t.Errorf("forbidden %+v", pe)
	}
}

func TestVoice(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	ctx := context.Background()
	recips := []providers.Recipient{rc("v1", "989131234567"), rc("v2", "983131234567")}

	res, err := e.ws.SendTTS(ctx, providers.TTSRequest{Title: "اطلاعیه", Sender: voiceLine, Text: "این یک پیام آزمایشی است", Gender: providers.VoiceFemale, Recipients: recips, MaxTries: 2, MinutesBetween: 3})
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Validate(providers.SubmitRequest{Recipients: recips}); err != nil || res.BatchRef == "" || res.RawCode != "1" {
		t.Errorf("tts %+v %v", res, err)
	}
	b := lastBody(t, e.sim, "SendVoiceWithText")
	if fmt.Sprint(b["recipientNumbers"]) != "[989131234567 03131234567]" || b["gender"].(float64) != 2 {
		t.Errorf("tts body %v", b)
	}
	if b["sendDateTime"] != "1405/09/10 13:32:30" {
		t.Errorf("sendDateTime %v (now 13:30:00 + 2m30s)", b["sendDateTime"])
	}
	// A later SendAt is kept.
	later := t0.Add(time.Hour)
	if _, err := e.ws.SendTTS(ctx, providers.TTSRequest{Sender: voiceLine, Text: "x", Recipients: recips[:1], SendAt: later}); err != nil {
		t.Fatal(err)
	}
	if b := lastBody(t, e.sim, "SendVoiceWithText"); b["sendDateTime"] != "1405/09/10 14:30:00" || b["title"] != defaultVoiceTitle || b["maxTryCount"].(float64) != 1 {
		t.Errorf("tts defaults %v", b)
	}
	// SMS line cannot send voice → 40, capability.
	if _, err := e.ws.SendTTS(ctx, providers.TTSRequest{Sender: smsLine, Text: "x", Recipients: recips}); asPE(t, err).EffectiveScope() != providers.ScopeCapability {
		t.Errorf("40: %v", err)
	}
	// Local checks.
	for name, r := range map[string]providers.TTSRequest{
		"no recipients": {Sender: voiceLine, Text: "x"},
		"bad number":    {Sender: voiceLine, Text: "x", Recipients: []providers.Recipient{rc("a", "12345")}},
		"repeated":      {Sender: voiceLine, Text: "x", Recipients: []providers.Recipient{rc("a", "989131234567"), rc("b", "989131234567")}},
		"bad group":     {Sender: voiceLine, Text: "x", Recipients: recips[:1], ProviderGroupRef: "g1"},
		"negative":      {Sender: voiceLine, Text: "x", Recipients: recips[:1], MaxTries: -1},
	} {
		if _, err := e.ws.SendTTS(ctx, r); asPE(t, err).Code != CodeBadRequest {
			t.Errorf("%s: %v", name, err)
		}
	}

	// Upload → pending → approved → send.
	wav := append([]byte("RIFF"), make([]byte, 40)...)
	ref, err := e.ws.UploadVoice(ctx, providers.VoiceUpload{Sender: voiceLine, Title: "تبریک", Audio: wav, Persist: true})
	if err != nil || ref == "" {
		t.Fatalf("upload %q %v", ref, err)
	}
	if st, err := e.ws.VoiceFileStatus(ctx, voiceLine, ref); err != nil || st != providers.VoicePending {
		t.Errorf("status %v %v", st, err)
	}
	if _, err := e.ws.SendVoiceFile(ctx, providers.VoiceFileRequest{Sender: voiceLine, FileRef: ref, Recipients: recips}); asPE(t, err).Code != "pishgamrayan.51" {
		t.Errorf("unapproved: %v", err)
	}
	e.clk.Advance(2 * time.Second)
	if st, _ := e.ws.VoiceFileStatus(ctx, voiceLine, ref); st != providers.VoiceApproved {
		t.Errorf("status after approval %v", st)
	}
	if res, err := e.ws.SendVoiceFile(ctx, providers.VoiceFileRequest{Sender: voiceLine, FileRef: ref, Recipients: recips, MaxTries: 2}); err != nil || res.BatchRef == "" {
		t.Errorf("send voice %+v %v", res, err)
	}
	if b := lastBody(t, e.sim, "SendVoice"); fmt.Sprint(b["recipientNumbers"]) != "[989131234567 03131234567]" {
		t.Errorf("send voice body %v", b)
	}
	id := mustInt(t, ref)
	for st, want := range map[int]providers.VoiceApproval{2: providers.VoiceRejected, 3: providers.VoicePendingPhone, 0: providers.VoicePending} {
		_ = e.sim.SetVoiceStatus(id, st)
		if got, err := e.ws.VoiceFileStatus(ctx, voiceLine, ref); err != nil || got != want {
			t.Errorf("voiceStatus %d → %v %v", st, got, err)
		}
	}
	_ = e.sim.SetVoiceStatus(id, 9)
	if _, err := e.ws.VoiceFileStatus(ctx, voiceLine, ref); asPE(t, err).Code != CodeBadResponse {
		t.Errorf("undocumented voiceStatus: %v", err)
	}
	if _, err := e.ws.VoiceFileStatus(ctx, voiceLine, "424242"); asPE(t, err).Code != "pishgamrayan.52" {
		t.Errorf("unknown voice: %v", err)
	}
	// Not audio: statusCode 50 with uploadVoiceErrors -10.
	if _, err := e.ws.UploadVoice(ctx, providers.VoiceUpload{Sender: voiceLine, Audio: []byte("plain text")}); asPE(t, err).Code != "pishgamrayan.upload_voice.-10" {
		t.Errorf("bad audio: %v", err)
	}

	// Voice groups, through the provider-neutral optional interface.
	var vg providers.VoiceGroupManager = e.ws
	g, err := vg.CreateVoiceGroup(ctx, "گروه تست")
	if err != nil || g == "" {
		t.Fatalf("group %q %v", g, err)
	}
	if _, err := vg.CreateVoiceGroup(ctx, "گروه تست"); asPE(t, err).Code != "pishgamrayan.61" {
		t.Errorf("duplicate group: %v", err)
	}
	if _, err := vg.CreateVoiceGroup(ctx, "  "); asPE(t, err).Class != providers.ClassPermanent {
		t.Errorf("empty title: %v", err)
	}
	groups, err := vg.VoiceGroups(ctx)
	if err != nil || !slices.Contains(groups, providers.VoiceGroup{Ref: g, Title: "گروه تست"}) {
		t.Errorf("groups %+v %v", groups, err)
	}
}

func TestVoiceOTP(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	ctx := context.Background()
	res, err := e.ws.SendVoiceOTP(ctx, providers.VoiceOTPRequest{MessageID: "o1", Sender: voiceLine, MSISDN: "989131234567", Code: "1374"})
	if err != nil || res.Code != "1374" || res.BatchRef == "" || res.QuickSendRef == "" || res.RawCode != "41" {
		t.Fatalf("otp %+v %v", res, err)
	}
	if b := lastBody(t, e.sim, "SendVoiceOtp"); b["optionalCode"].(float64) != 1374 || b["number"] != "989131234567" {
		t.Errorf("body %v", b)
	}
	// Provider-generated code, landline destination in national form.
	res, err = e.ws.SendVoiceOTP(ctx, providers.VoiceOTPRequest{Sender: voiceLine, MSISDN: "983131234567"})
	if err != nil || len(res.Code) != 5 {
		t.Fatalf("generated %+v %v", res, err)
	}
	if b := lastBody(t, e.sim, "SendVoiceOtp"); b["number"] != "03131234567" || b["optionalCode"] != nil {
		t.Errorf("landline body %v", b)
	}
	// Codes the integer field cannot carry are refused locally.
	for _, code := range []string{"0123", "123", "123456789", "12a4"} {
		if _, err := e.ws.SendVoiceOTP(ctx, providers.VoiceOTPRequest{Sender: voiceLine, MSISDN: "989131234567", Code: code}); asPE(t, err).Code != "pishgamrayan.42" {
			t.Errorf("code %q: %v", code, err)
		}
	}
	// Nested errors behind statusCode 41.
	e.sim.SetVoiceOTPErrors("989131234567", -2, 0)
	_, err = e.ws.SendVoiceOTP(ctx, providers.VoiceOTPRequest{Sender: voiceLine, MSISDN: "989131234567"})
	if pe := asPE(t, err); pe.FinalStatus() != providers.StatusRejectedInvalid || pe.EffectiveScope() != providers.ScopeRecipient {
		t.Errorf("-2: %+v", pe)
	}
	e.sim.SetVoiceOTPErrors("989131234567", 0, -100)
	_, err = e.ws.SendVoiceOTP(ctx, providers.VoiceOTPRequest{Sender: voiceLine, MSISDN: "989131234567"})
	if pe := asPE(t, err); pe.Class != providers.ClassAccountBlocked || pe.EffectiveScope() != providers.ScopeCapability {
		t.Errorf("-100: %+v", pe)
	}
	if _, err := e.ws.SendVoiceOTP(ctx, providers.VoiceOTPRequest{Sender: voiceLine, MSISDN: "not a number"}); asPE(t, err).Code != CodeBadRequest {
		t.Errorf("bad destination: %v", err)
	}
}

func TestManagerBuildsAndRebuilds(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	m := providers.NewManager(e.reg, providers.FactoryDeps{Clock: e.clk}, false)
	acc := providers.Account{ID: "x", Kind: providers.KindPishgamWS, Config: json.RawMessage(`{"baseUrl":"` + e.url + `"}`), Secret: pishgamsim.DefaultToken, Version: "1"}
	a1, err := m.Get(acc)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := providers.AsSMS(a1); !ok {
		t.Fatal("not an SMSProvider")
	}
	acc.Version = "2"
	acc.Config = json.RawMessage(`{"baseUrl":"` + e.url + `","timeoutSeconds":5}`)
	a2, err := m.Get(acc)
	if err != nil || a2 == a1 || a2.(*WSAdapter).api.t.timeout != 5*time.Second {
		t.Fatalf("rebuild %v", err)
	}
}
