package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/pishgamrayan/pishgamsim"
)

func TestWirePishgamRayan(t *testing.T) {
	sim := httptest.NewServer(pishgamsim.New(pishgamsim.Options{}).Handler())
	defer sim.Close()

	for _, env := range []config.Env{config.EnvDev, config.EnvProd} {
		cfg := config.Config{Env: env, ProviderBaseURLAllowlist: []string{sim.URL}}
		a := newApp(ProcessWorker, cfg, slog.New(slog.DiscardHandler))
		if err := a.wirePishgamRayan(context.Background()); err != nil {
			t.Fatal(err)
		}
		for _, k := range []providers.Kind{providers.KindPishgamWS, providers.KindPishgamSmart} {
			if a.Providers.Placement(k) != providers.PlacementAnyProcess {
				t.Errorf("%s: placement %s", k, a.Providers.Placement(k))
			}
			if err := a.Providers.CheckConfig(k, json.RawMessage(`{"kind":"`+string(k)+`","timeoutSeconds":10}`)); err != nil {
				t.Errorf("%s: CheckConfig %v", k, err)
			}
		}

		// The simulator (allowlisted) builds and answers.
		acc := providers.Account{ID: "ws-" + string(env), Kind: providers.KindPishgamWS, Version: "1",
			Config: json.RawMessage(`{"kind":"pishgamrayan_ws","baseUrl":"` + sim.URL + `"}`), Secret: pishgamsim.DefaultToken}
		ad, err := a.ProviderManager.Get(acc)
		if err != nil {
			t.Fatalf("%s: %v", env, err)
		}
		if err := ad.(providers.HealthChecker).Health(context.Background()); err != nil {
			t.Errorf("%s: health %v", env, err)
		}

		// The official endpoint: refused in dev/test, buildable in prod.
		official := providers.Account{ID: "off-" + string(env), Kind: providers.KindPishgamWS, Version: "1"}
		_, err = a.ProviderManager.Get(official)
		if env == config.EnvDev && (err == nil || !strings.Contains(err.Error(), "official PishgamRayan endpoint")) {
			t.Errorf("dev built an adapter for the real API: %v", err)
		}
		if env == config.EnvProd && err != nil {
			t.Errorf("prod: %v", err)
		}

		// A host that is not allowlisted never receives the token.
		other := providers.Account{ID: "other-" + string(env), Kind: providers.KindPishgamWS, Version: "1",
			Config: json.RawMessage(`{"baseUrl":"https://evil.example"}`), Secret: "t"}
		if _, err := a.ProviderManager.Get(other); err == nil {
			t.Errorf("%s: built for a host outside the allowlist", env)
		}
		a.closeProviders()
	}
}
