package app

import (
	"context"
	"strings"
	"testing"

	"tekmapayamak/internal/billing/billingtest"
	"tekmapayamak/internal/platform/config"
)

// TestWireMessagingRequiresCore checks that messaging has no stand-in
// fallback: in every environment, wiring fails with an error naming each
// core contract field that is still nil, and registers nothing.
func TestWireMessagingRequiresCore(t *testing.T) {
	all := "Ledger, Pricer, Tenants, Lines, Templates, ProviderAccounts, Settings"
	for _, env := range []config.Env{config.EnvDev, config.EnvTest, config.EnvStaging, config.EnvProd} {
		a := testApp(ProcessWorker)
		a.Cfg.Env = env
		err := a.wireMessaging(context.Background())
		if err == nil || !strings.Contains(err.Error(), all) {
			t.Fatalf("%s: wireMessaging without core = %v, want an error naming %s", env, err, all)
		}
		if a.Messaging() != nil || a.EventSink != nil || len(a.workerRegs) != 0 || len(a.adminMounts) != 0 {
			t.Fatalf("%s: a failed wireMessaging must not register anything", env)
		}
	}

	// Only the missing fields are named.
	a := testApp(ProcessWorker)
	a.Ledger = billingtest.NewMemLedger()
	err := a.requireCoreContracts()
	if err == nil || strings.Contains(err.Error(), "Ledger") || !strings.Contains(err.Error(), "Pricer, Tenants") {
		t.Fatalf("requireCoreContracts with a ledger = %v", err)
	}
}
