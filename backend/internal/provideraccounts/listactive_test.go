package provideraccounts_test

import (
	"encoding/json"
	"slices"
	"testing"

	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/secretbox"
	"tekmapayamak/internal/provideraccounts"
	"tekmapayamak/internal/providers"
)

// TestListActive: without kinds every active account is listed (the
// messaging reconciler, the inbound poller and the balance sync call it
// that way); with kinds only those; disabled accounts never.
func TestListActive(t *testing.T) {
	pool := dbtest.New(t)
	key, err := secretbox.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.Parse("k1:"+key, "k1")
	if err != nil {
		t.Fatal(err)
	}
	accept := func(providers.Kind, json.RawMessage) error { return nil }
	s := provideraccounts.NewService(pool, box, clock.System{}, accept, func(string) bool { return true })
	ctx := t.Context()
	mk := func(name, cfg string) string {
		v, err := s.Create(ctx, provideraccounts.CreateInput{Name: name, Config: json.RawMessage(cfg)})
		if err != nil {
			t.Fatal(err)
		}
		return v.ID
	}
	fakeA := mk("a-fake", `{"kind":"fake"}`)
	smpp := mk("b-smpp", `{"kind":"smpp","host":"127.0.0.1","systemId":"x"}`)
	off := mk("c-off", `{"kind":"fake"}`)
	disabled := provideraccounts.StatusDisabled
	if _, err := s.Update(ctx, off, provideraccounts.Patch{Status: &disabled}); err != nil {
		t.Fatal(err)
	}

	ids := func(kinds ...providers.Kind) []string {
		recs, err := s.ListActive(ctx, pool, kinds...)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range recs {
			if r.Status != provideraccounts.StatusActive {
				t.Fatalf("ListActive returned %s in status %s", r.ID, r.Status)
			}
			out = append(out, r.ID)
		}
		return out
	}
	for _, tt := range []struct {
		name  string
		kinds []providers.Kind
		want  []string
	}{
		{"no kinds = every active account", nil, []string{fakeA, smpp}},
		{"one kind", []providers.Kind{providers.KindSMPP}, []string{smpp}},
		{"several kinds", []providers.Kind{providers.KindFake, providers.KindSMPP}, []string{fakeA, smpp}},
		{"no match", []providers.Kind{providers.KindPishgamWS}, nil},
	} {
		if got := ids(tt.kinds...); !slices.Equal(got, tt.want) {
			t.Errorf("%s: ListActive = %v, want %v", tt.name, got, tt.want)
		}
	}
}
