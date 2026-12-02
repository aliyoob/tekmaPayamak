// Package pishgamrayan implements the PishgamRayan adapters: the web
// service (providers.KindPishgamWS: SMS, OTP templates, DLR and inbound
// polling, account inspection, voice) and SmartSMS
// (providers.KindPishgamSmart: providers.Adapter + HealthChecker, with a
// typed client for the future internal/smart module).
//
// Ground truth: "راهنمای مرجع و جامع وب‌سرویس ارسال پیامک پیشگام رایان" (API
// 2.3) and the SmartSMS guide (API 2.8); docs/execution-plan.md §2 and
// §5.1–5.2 summarise them and fix the status-code classification.
//
// Layers:
//
//   - transport: one authenticated JSON call ("Authorization: <token>", no
//     Bearer) with the shared HTTP client used unchanged and the account's
//     timeoutSeconds as a per-request context deadline. Mutating calls run
//     under context.WithoutCancel once started, so a soft-stop cancel never
//     turns an executed send into an AMBIGUOUS one; a lost answer after the
//     request was written is ClassAmbiguous for them.
//   - Client (WebServiceAPI) and SmartClient (SmartAPI): typed methods for
//     every documented endpoint. Every error is a classified
//     *providers.Error; StatusOf exposes the raw statusCode.
//   - WSAdapter / SmartAdapter: the providers contract on top.
//
// Status codes are classified per method (success is 0, 1, 2, 32, 41 or 50
// depending on the method; see codes.go). Dates are Jalali strings in
// Tehran time at the wire only (platform/jalali). The adapters are
// stateless; there is no migration.
//
// Never point an adapter at the real API from dev or tests: use the
// simulator in package pishgamsim (cmd/pishgamsim). Register with
// Options.DenyOfficialEndpoint refuses it in TEKMA_ENV dev/test.
//
// Owner: pishgamrayan session (see /CLAUDE.md ownership table).
package pishgamrayan
