package pishgamrayan

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/providers"
)

func TestParseConfig(t *testing.T) {
	cases := []struct {
		name    string
		kind    providers.Kind
		raw     string
		want    Config
		wantErr string
	}{
		{"empty means defaults", providers.KindPishgamWS, ``, Config{config.DefaultPishgamRayanBaseURL, 30}, ""},
		{"null means defaults", providers.KindPishgamSmart, `null`, Config{config.DefaultPishgamRayanBaseURL, 30}, ""},
		{"kind only", providers.KindPishgamWS, `{"kind":"pishgamrayan_ws"}`, Config{config.DefaultPishgamRayanBaseURL, 30}, ""},
		{"all keys", providers.KindPishgamWS, `{"kind":"pishgamrayan_ws","baseUrl":"http://127.0.0.1:8284/","timeoutSeconds":5}`, Config{"http://127.0.0.1:8284", 5}, ""},
		{"empty baseUrl means default", providers.KindPishgamSmart, `{"baseUrl":""}`, Config{config.DefaultPishgamRayanBaseURL, 30}, ""},
		{"smart kind", providers.KindPishgamSmart, `{"kind":"pishgamrayan_smart","timeoutSeconds":60}`, Config{config.DefaultPishgamRayanBaseURL, 60}, ""},
		{"wrong kind", providers.KindPishgamWS, `{"kind":"pishgamrayan_smart"}`, Config{}, "kind must be"},
		{"unknown key", providers.KindPishgamWS, `{"base_url":"https://x"}`, Config{}, "unknown field"},
		{"timeout 0", providers.KindPishgamWS, `{"timeoutSeconds":0}`, Config{}, "timeoutSeconds"},
		{"timeout 61", providers.KindPishgamWS, `{"timeoutSeconds":61}`, Config{}, "timeoutSeconds"},
		{"relative url", providers.KindPishgamWS, `{"baseUrl":"/api"}`, Config{}, "scheme"},
		{"ftp", providers.KindPishgamWS, `{"baseUrl":"ftp://host"}`, Config{}, "scheme"},
		{"user info", providers.KindPishgamWS, `{"baseUrl":"https://u:secret@host"}`, Config{}, "user info"},
		{"query", providers.KindPishgamWS, `{"baseUrl":"https://host/?a=1"}`, Config{}, "query"},
		{"fragment", providers.KindPishgamWS, `{"baseUrl":"https://host/#x"}`, Config{}, "fragment"},
		{"not an object", providers.KindPishgamWS, `[1]`, Config{}, "not a JSON object"},
		{"fake kind", providers.KindFake, `{}`, Config{}, "unsupported kind"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseConfig(tc.kind, json.RawMessage(tc.raw))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				if strings.Contains(err.Error(), "secret") {
					t.Errorf("error echoes the URL: %v", err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
	if (Config{TimeoutSeconds: 7}).Timeout() != 7*time.Second {
		t.Error("Timeout")
	}
}

func TestRegister(t *testing.T) {
	r := providers.NewRegistry()
	Register(r, Options{
		AllowBaseURL:         func(u string) bool { return u == "http://127.0.0.1:8284" || u == config.DefaultPishgamRayanBaseURL },
		DenyOfficialEndpoint: true,
	})
	for _, k := range []providers.Kind{providers.KindPishgamWS, providers.KindPishgamSmart} {
		if r.Placement(k) != providers.PlacementAnyProcess {
			t.Errorf("%s placement %s", k, r.Placement(k))
		}
		if err := r.CheckConfig(k, json.RawMessage(`{"kind":"`+string(k)+`","timeoutSeconds":10}`)); err != nil {
			t.Errorf("%s CheckConfig: %v", k, err)
		}
		if err := r.CheckConfig(k, json.RawMessage(`{"timeout":10}`)); err == nil {
			t.Errorf("%s CheckConfig accepted an unknown key", k)
		}
		// CheckConfig validates the config only; the environment checks
		// are the factory's.
		if err := r.CheckConfig(k, json.RawMessage(`{}`)); err != nil {
			t.Errorf("%s CheckConfig({}): %v", k, err)
		}
	}
	deps := providers.FactoryDeps{HTTPClient: http.DefaultClient}

	// The official endpoint is refused in dev/test, without network I/O.
	_, err := r.Build(providers.Account{ID: "a1", Kind: providers.KindPishgamWS, Secret: "t"}, deps)
	if err == nil || !strings.Contains(err.Error(), "official PishgamRayan endpoint") {
		t.Fatalf("official endpoint: %v", err)
	}
	// Not in the allowlist.
	_, err = r.Build(providers.Account{ID: "a1", Kind: providers.KindPishgamWS, Config: json.RawMessage(`{"baseUrl":"http://10.0.0.9"}`)}, deps)
	if err == nil || !strings.Contains(err.Error(), "ALLOWLIST") {
		t.Fatalf("allowlist: %v", err)
	}

	a, err := r.Build(providers.Account{ID: "a1", Kind: providers.KindPishgamWS, Config: json.RawMessage(`{"kind":"pishgamrayan_ws","baseUrl":"http://127.0.0.1:8284/"}`), Secret: "t"}, deps)
	if err != nil {
		t.Fatal(err)
	}
	ws, ok := a.(*WSAdapter)
	if !ok || ws.Kind() != providers.KindPishgamWS || ws.api.t.base != "http://127.0.0.1:8284" || ws.api.t.timeout != 30*time.Second {
		t.Fatalf("adapter %#v", a)
	}
	caps := ws.Capabilities()
	if !caps.Broadcast || !caps.P2P || !caps.Template || !caps.TemplateP2P || caps.MaxRecipientsPerCall != 100 ||
		caps.MaxTotalParts != 100 || caps.Idempotent || caps.PushDLR || !caps.Inbound || caps.VoiceDLR || !caps.VoiceOTP {
		t.Errorf("caps %+v", caps)
	}
	if ws.MaxDLRBatch() != 100 {
		t.Error("MaxDLRBatch")
	}

	s, err := r.Build(providers.Account{ID: "s1", Kind: providers.KindPishgamSmart, Config: json.RawMessage(`{"baseUrl":"http://127.0.0.1:8284"}`), Secret: "t"}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if _, isSMS := providers.AsSMS(s); isSMS {
		t.Error("the SmartSMS adapter must not be an SMSProvider")
	}
	if _, ok := s.(providers.HealthChecker); !ok || s.Kind() != providers.KindPishgamSmart || s.(*SmartAdapter).Smart() == nil {
		t.Errorf("smart adapter %#v", s)
	}

	// Without the dev/test guard the official endpoint builds (prod).
	prod := providers.NewRegistry()
	Register(prod, Options{})
	if _, err := prod.Build(providers.Account{ID: "p", Kind: providers.KindPishgamWS}, deps); err != nil {
		t.Fatalf("prod default endpoint: %v", err)
	}
	// A bad stored config fails the factory.
	_, err = prod.Build(providers.Account{ID: "p", Kind: providers.KindPishgamWS, Config: json.RawMessage(`{"x":1}`)}, deps)
	if err == nil {
		t.Fatal("bad config built")
	}
	var dummy *providers.Error
	if errors.As(err, &dummy) {
		t.Error("config errors are plain errors, not provider errors")
	}
}

func TestIsOfficialEndpoint(t *testing.T) {
	for u, want := range map[string]bool{
		"https://smsapi.pishgamrayan.com":      true,
		"https://SMSAPI.pishgamrayan.com:443/": true,
		"http://smsapi.pishgamrayan.com":       true,
		"http://127.0.0.1:8284":                false,
		"https://smsapi.pishgamrayan.com.evil": false,
	} {
		if got := isOfficialEndpoint(u); got != want {
			t.Errorf("isOfficialEndpoint(%q) = %v", u, got)
		}
	}
}
