// Package systemtest holds the full-system integration test: it boots the
// real wiring of every binary in one test process and drives the platform
// the way an operator and a customer would, end to end.
//
// What runs (TestFullSystem):
//
//   - one database from dbtest (fresh, fully migrated);
//   - app.New for app.ProcessAPI, serving adminapi.NewRouter and
//     publicapi.NewRouter on httptest servers (as cmd/api does);
//   - app.New + StartWorkers for app.ProcessWorker (cmd/worker, the River
//     leader) and app.ProcessSMPPGateway (cmd/smpp-gateway);
//   - the PishgamRayan simulator (pishgamsim) on an httptest server, listed
//     in PROVIDER_BASE_URL_ALLOWLIST, and the SMSC simulator (smscsim) on a
//     loopback TCP port. Nothing ever reaches a real provider;
//   - the customer's webhook receiver, which verifies every signature.
//
// The operator side goes through the Admin API only (after the first
// super admin, which cmd/api create-admin makes with a service call):
// password + TOTP login, the forced password change, a second admin for
// four-eyes, tenant + KYC, tax rate and price list, a top-up refused to
// the requester and to the admin who created its account and approved by
// an independently provisioned admin, provider accounts, lines, an OTP template with its
// provider ref, API keys, a webhook endpoint, an AMBIGUOUS resolution, an
// SMPP rebind, a tenant suspension and an account disable. The customer
// side goes through the Public API: sends on both providers, P2P, OTP,
// idempotency, sandbox, DLRs (polled from PishgamRayan, pushed over SMPP),
// inbound on both providers with a «لغو11» opt-out, signed webhooks, and
// the wallet and ledger effects (holds captured, rejections released).
//
// Files: harness_test.go boots the system and holds the HTTP clients;
// system_test.go the operator setup; traffic_test.go the customer's
// traffic and the operator's controls; checks_test.go the assertions.
//
// The test needs TEST_DATABASE_URL (make test-integration) and is skipped
// without it; it takes about a minute. SYSTEMTEST_LOG=1 streams the
// processes' logs to stderr; on failure the tail of the captured logs is
// printed either way.
package systemtest
