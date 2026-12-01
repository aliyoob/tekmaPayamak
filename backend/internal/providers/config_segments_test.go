package providers_test

import (
	"encoding/json"
	"strings"
	"testing"

	"tekmapayamak/internal/providers"
)

// testConfig stands in for an adapter config struct: Port has a core.yaml
// default the caller pre-fills.
type testConfig struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

func TestDecodeConfig(t *testing.T) {
	const kind providers.Kind = "smpp"
	cases := []struct {
		name    string
		raw     string
		want    testConfig
		errWant string // substring; "" = no error
	}{
		{name: "empty keeps defaults", raw: ``, want: testConfig{Port: 2775}},
		{name: "null keeps defaults", raw: ` null `, want: testConfig{Port: 2775}},
		{name: "empty object", raw: `{}`, want: testConfig{Port: 2775}},
		{name: "kind only", raw: `{"kind":"smpp"}`, want: testConfig{Port: 2775}},
		{name: "kind and keys", raw: `{"kind":"smpp","host":"h","port":2776}`, want: testConfig{Host: "h", Port: 2776}},
		{name: "kind absent", raw: `{"host":"h"}`, want: testConfig{Host: "h", Port: 2775}},
		{name: "other kind", raw: `{"kind":"fake","host":"h"}`, errWant: `kind must be "smpp"`},
		{name: "kind not a string", raw: `{"kind":1}`, errWant: `kind must be "smpp"`},
		{name: "kind null", raw: `{"kind":null}`, errWant: `kind must be "smpp"`},
		{name: "unknown key", raw: `{"kind":"smpp","hots":"h"}`, errWant: `unknown field "hots"`},
		{name: "wrong type", raw: `{"port":"2775"}`, errWant: "cannot unmarshal"},
		{name: "array", raw: `[]`, errWant: "not a JSON object"},
		{name: "trailing data", raw: `{} {}`, errWant: "not a JSON object"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := testConfig{Port: 2775} // the core.yaml default
			err := providers.DecodeConfig(json.RawMessage(c.raw), kind, &got)
			if c.errWant != "" {
				if err == nil || !strings.Contains(err.Error(), c.errWant) {
					t.Fatalf("DecodeConfig(%s) = %v, want error containing %q", c.raw, err, c.errWant)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("DecodeConfig(%s) = %+v, %v; want %+v", c.raw, got, err, c.want)
			}
		})
	}
}

func TestAggregateSegments(t *testing.T) {
	const (
		sub   = providers.StatusSubmitted
		qap   = providers.StatusQueuedAtProvider
		sto   = providers.StatusSentToOperator
		dlv   = providers.StatusDelivered
		und   = providers.StatusUndelivered
		exp   = providers.StatusExpired
		unk   = providers.StatusUnknown
		blk   = providers.StatusRejectedBlacklist
		cnt   = providers.StatusRejectedContent
		fprov = providers.StatusFailedProvider
	)
	cases := []struct {
		name  string
		segs  []providers.Status
		want  providers.Status
		final bool
	}{
		{"no segments", nil, "", false},
		{"single segment passes through", []providers.Status{sto}, sto, false},
		{"single final", []providers.Status{und}, und, true},
		{"all delivered", []providers.Status{dlv, dlv, dlv}, dlv, true},
		{"slowest segment decides progress", []providers.Status{sto, qap, dlv}, qap, false},
		{"pending segment holds a failure back", []providers.Status{und, sto}, sto, false},
		{"no report yet counts as submitted", []providers.Status{dlv, ""}, sub, false},
		{"unanswered segment counts as submitted", []providers.Status{providers.StatusAmbiguous, dlv}, sub, false},
		{"undelivered beats delivered", []providers.Status{dlv, und}, und, true},
		{"expired beats delivered", []providers.Status{exp, dlv}, exp, true},
		{"unknown beats delivered", []providers.Status{dlv, unk}, unk, true},
		{"undelivered beats expired and unknown", []providers.Status{unk, exp, und}, und, true},
		{"rejection beats undelivered", []providers.Status{und, cnt}, cnt, true},
		{"earliest rejection wins a tie", []providers.Status{dlv, blk, cnt}, blk, true},
		{"FAILED counts as FAILED_PROVIDER", []providers.Status{dlv, providers.StatusFailed}, fprov, true},
		{"CANCELED counts as FAILED_PROVIDER", []providers.Status{providers.StatusCanceled}, fprov, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, final := providers.AggregateSegments(c.segs)
			if got != c.want || final != c.final {
				t.Fatalf("AggregateSegments(%v) = (%q, %v), want (%q, %v)", c.segs, got, final, c.want, c.final)
			}
		})
	}

	// The aggregate is always something the core accepts as a provider
	// report once the message is SUBMITTED.
	inputs := append([]providers.Status{"", "bogus"}, allStatuses...)
	for _, a := range inputs {
		for _, b := range inputs {
			got, final := providers.AggregateSegments([]providers.Status{a, b})
			if got != sub && !providers.StatusSubmitted.Supersedes(got) {
				t.Errorf("AggregateSegments(%s, %s) = %s, not a provider report", a, b, got)
			}
			if final != got.IsFinal() {
				t.Errorf("AggregateSegments(%s, %s): final = %v for %s", a, b, final, got)
			}
		}
	}
}
