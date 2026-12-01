# Admin API specs (`/admin/v1`)

| File | Owner | Served by |
|---|---|---|
| `core.yaml` | core session | `cmd/api` (ADMIN_ADDR), routes generated into `internal/adminapi` |
| `messaging.yaml` (to be added) | messaging session | `cmd/api`, mounted with `a.AddAdminRoutes("messaging", …)` |
| `smpp.yaml` (to be added) | smpp session | `cmd/api`, `a.AddAdminRoutes("smpp", …)`: bind status and rebind, read from the state `cmd/smpp-gateway` persists |
| `pishgamrayan.yaml` (only if needed) | pishgamrayan session | `cmd/api`, `a.AddAdminRoutes("pishgamrayan", …)` |
| `README.md` (this file) | integrator | — |

`core.yaml` owns the shared shapes: `Permission` (= `iam.Perm*`), `RoleName`, `Problem`,
`MessageStatus` (= `providers.Status`) and the per-kind provider account config schemas.
Provider adapters accept exactly the config keys defined there, `kind` included (see
"Provider accounts"). The other specs are self-contained for code generation (modules may
not import `internal/adminapi`): they copy the `Problem` schema and use `x-permission`
values from core's `Permission` enum.

The admin panel (`admin/**`) generates its client and MSW mocks from these files with
orval. The Go server is generated with `oapi-codegen` v2 (strict server) via `go tool`.

## Contract rules every consumer relies on

These are summarized in `core.yaml` `info.description`; the details are here.

### Authorization (`x-permission`)

- Every operation outside `/auth/*` has `x-permission: <Permission>`: the one
  permission the caller must hold. The values are the `Permission` enum, which mirrors
  `internal/iam` (`iam.Permission`, `iam.PermTenantsRead`, …) one to one.
  `RoleName.x-role-permissions` mirrors `iam.RolePermissions`.
- Missing permission → 403 problem `forbidden` (detail names the permission).
  Session opened with a temporary password → 403 `password_change_required` on every
  operation outside `/auth/*` until `POST /auth/password` succeeds (`Me.mustChangePassword`).
- The panel hides menus and buttons using `Me.permissions`; the server is the authority.
- Adding a permission: add it to the `Permission` enum here and to `internal/iam` in the
  same change (core owns both). Never rename a value.

### Errors

- Every operation declares `default` plus its expected codes, all as
  `application/problem+json` `Problem` (`platform/httpx.WriteError`).
- 400 `invalid_json`: the body is not exactly one JSON value of the schema; `errors[0].code`
  is one of `empty_body`, `malformed_json`, `not_single`, `null_body`, `invalid_type` (with
  the dotted field path), `unknown_field`, `invalid_value`. Messages are fixed strings; Go
  type names never reach the client (`httpx.DecodeJSON`, `httpx.RequestErrorHandler`).
- 400 `invalid_request`: a path/query/header parameter that does not parse.
- 413 `payload_too_large`: the body exceeds the server limit.
- 422 `validation_failed` with `errors[]` (`field` is the JSON path, e.g. `config.port`),
  or a domain code listed in the operation's description.
- 409: conflicts with the current state (codes listed per operation, e.g. `kyc_required`,
  `four_eyes_violation`, `already_decided`, `gateway_only`).

### PATCH = three states

For every PATCH body: absent = unchanged, `null` = clear (reset to the system default
where one exists, e.g. `TenantUpdate.priceListId: null` = default price list,
`dailyMessageLimit: null` = `settings.defaultDailyMessageLimit`), value = set. Only
fields marked `nullable` accept `null`. The panel must send only the fields the user
changed (react-hook-form `dirtyFields`) and an explicit `null` only when the user
cleared a field; sending the whole form would overwrite untouched values.

The Go server must therefore be generated with `nullable-type: true` (below); with the
default options `{}` and `{"priceListId": null}` decode to the same nil pointer.

### Money, idempotency and four-eyes

- `createTopup` and `createAdjustment` require `Idempotency-Key` (the panel creates a
  UUID when the form opens). Same key from the same admin for the same operation within
  24h → the original response; same key with a different body → 422
  `idempotency_key_reused`. Store keys in Postgres under a unique constraint (ADR 0001 §3).
- Top-ups and manual adjustments are two-step: create (`wallet.topup.create` /
  `wallet.adjust.create`) → a different, independent admin decides
  (`wallet.topup.approve` / `wallet.adjust.approve`). `decideTopup` and
  `decideAdjustment` answer 409 `four_eyes_violation` (for approve and reject alike) when
  the approver is the requester, or the approver's account was created by the requester
  (`createAdmin`) or had its password reset by the requester (`resetAdminPassword`):
  the requester then held a working temporary password for that account and could
  approve their own request through it. Core therefore records who created each admin
  and who issued each password reset.
  Approval posts the ledger transaction with ref `topup:<id>` / `adjustment:<id>`
  (billing ledger refs are idempotent, see `billing.Ledger`).
- `TopupCreate.reference` is required for `bank_transfer` and `pos`, and unique per
  method among pending + approved top-ups (409 `duplicate_reference`).
- Receipt: `POST /topup-receipts` (multipart) → `StoredFile.id` →
  `TopupCreate.receiptFileId`; download with `GET /topups/{id}/receipt`.

### Admin accounts

- `createAdmin` and `resetAdminPassword` return a temporary password once (with its
  expiry); the admin enrolls TOTP and is forced to change it at first login. Because the
  issuing admin sees that password, the four-eyes rule above excludes the target from
  approving that admin's requests.
- Planned, not in this version: deliver temporary passwords out of band (`notify`, to
  the target's mobile or email) instead of returning them, so the issuing admin never
  holds a working credential.
- `changePassword`, `resetAdminPassword`, `resetAdminTotp`, disabling an admin and
  changing roles revoke the target's other sessions. Admins cannot change their own
  roles or disable/reset themselves (409 `self_change_forbidden`).
- `admins.manage` belongs only to `super_admin`.

### Tenants and KYC

- `kycStatus`: `not_submitted → pending` (first document upload) `→ verified | rejected`;
  uploading after `rejected` resubmits (`pending`). `reject` on a `verified` tenant
  revokes KYC and suspends an active tenant.
- `active` requires `kycStatus = verified` (409 `kyc_required`;
  `tenant.CheckStatusChange`). Approving KYC activates a `pending_kyc` tenant.
- `refundUndelivered` (default `false`): refund UNDELIVERED/EXPIRED/UNKNOWN messages.
- Document download needs `tenants.kyc` and is audited.

### API keys (sandbox)

`ApiKey.live: false` (an `sk_test_` key, `tenant.APIKeyPrincipal.Live = false`) is a
sandbox key in every environment, prod included: messaging never calls a real provider
for it and simulates the outcome in-process (as the fake provider would), never holds or
charges the wallet, and does not count it against the tenant's limits
(`dailyMessageLimit`). It does not depend on the `fake` kind being registered.

### Lines

- `Line.inbound` (required; `lines.Line.Inbound`): collect MO messages to this number
  (pull providers poll active lines with it set — `lines.Directory.ListInbound`; push
  deliveries are accepted). It also carries opt-out replies (لغو11). Only meaningful for
  `sms` lines: `voice` lines are always `false` (`true` → 422 `validation_failed`).
- `createLine` without `inbound` → `true` for `sms`, `false` for `voice`;
  `syncProviderLines` creates lines with the same default (and `inactive`); `updateLine`
  may change it.

### Provider accounts

- `config` is a `oneOf` with `discriminator: kind` (`ProviderConfigPishgamWS`,
  `ProviderConfigPishgamSmart`, `ProviderConfigSMPP`, `ProviderConfigFake`). The account
  kind is `config.kind`; `ProviderAccount.kind` repeats it.
- Wire format: `providers.Account.Config` is the `ProviderConfig` object exactly as
  stored, **including `kind`**. Adapters (through `providers.DecodeConfig`) accept `kind`
  and reject a value other than their own `Kind()`, accept exactly the keys `core.yaml`
  defines for their kind (unknown keys are an error), and apply the `core.yaml`
  `default` for every absent optional key, so core may store the object with or without
  defaults filled in (the dev-only fake instead keeps its running value for an absent
  key, see `ProviderConfigFake`). A rejected config fails the adapter build
  (`Manager.Get` returns the error until the config is fixed).
- Validation on create/update: the generated types check the schema, then
  `a.Providers.CheckConfig(kind, config)` runs the adapter's own config rules (each kind
  registers them with `providers.WithConfigCheck`) without building an adapter, so SMPP
  configs are validated in `cmd/api` too → 422 `invalid_config`. Never validate by
  building the adapter (`Manager.Get` refuses gateway kinds outside the gateway).
- `ProviderConfigFake` lists the fake's real options (`fake.ParseConfig`): `autoDeliver`,
  `autoDeliverAfter` (Go duration), `reject` (canonical MSISDN →
  `ProviderRejectionStatus`), `maxRecipientsPerCall`, `maxTotalParts`, `inboundPageSize`
  (0 = no limit). The kind exists only with `TEKMA_ENV=dev|test`.
- Secrets are write-only (`setProviderAccountSecret`, or `secret` in create/update).
  Changing an endpoint-identifying field (`baseUrl`; `host`, `port`, `systemId`) requires
  `secret` in the same PATCH (422 `secret_required_on_endpoint_change`), so a stored
  secret is never sent to a new endpoint.
- `baseUrl`: omitted = the official endpoint `https://smsapi.pishgamrayan.com`, always
  allowed. Any other value must be listed in `PROVIDER_BASE_URL_ALLOWLIST`
  (comma-separated absolute http(s) URLs; `config.ProviderBaseURLAllowlist`), else 422
  `base_url_not_allowed`. Staging and prod accept only https entries on non-loopback,
  non-private hosts, and an empty list in prod means only the official endpoint; dev
  lists the local `cmd/pishgamsim`.
- `timeoutSeconds` (1..60, default 30): adapters use `providers.FactoryDeps.HTTPClient`
  unchanged and apply the value only as a per-request context deadline, so the
  effective timeout is `min(timeoutSeconds, PROVIDER_HTTP_TIMEOUT)`. Config validation
  keeps `PROVIDER_HTTP_TIMEOUT` below `WORKER_SOFT_STOP_TIMEOUT`, so no account setting
  can outlast the workers' soft stop.
- `configUpdatedAt` is the source of `providers.Account.Version`: it changes only when
  config, secret or status change, so a change rebuilds the running adapters (an SMPP
  re-bind). `updatedAt` is any change of the account, including name and caps edits and
  runtime state; never derive the adapter version from it.
- Runtime state for the panel: `circuit` + `circuitChangedAt`, `lastBalance` +
  `lastBalanceAt`, `lastCheck` (`{checkedAt, ok, error, egressIp}`, null when never
  checked) — `provideraccounts.Record`.
- `/check`, `/test-send` and `/sync-lines` use the stored config and secret only. Kinds
  whose `placement` is `gateway` (SMPP, built only in `cmd/smpp-gateway`) answer 409
  `gateway_only` there; `GET /provider-accounts/kinds` exposes the placement so the panel
  can disable those buttons.
- `test-send` goes straight to the adapter (no routing, no tenant wallet, not tracked);
  the recipient must be in `settings.alertMobiles` (team numbers). Its result carries
  `status` (`MessageStatus`), `errorClass` (`providers.ErrorClass`) and `errorScope`
  (`providers.ErrorScope`, the effective scope).

### Prices

- Price lists are effective-dated, immutable versions (`POST /price-lists/{id}/versions`).
  The version in effect at t has the greatest `effectiveFrom ≤ t`; ties → higher version
  number. `effectiveFrom` may not be in the past. `GET /price-lists/{id}?at=` returns
  `effective` and `next`.
- VAT and the per-part levy are system-wide and effective-dated (`/tax-rates`), not per
  list. `billing.Pricer` reads the rate in effect at `QuoteRequest.At`.
- Our purchase cost lives per provider account (`/provider-accounts/{id}/cost-versions`,
  table `provider_costs`, feeds `billing.Quote.Cost`); price items carry only `unitNet`.

### Lists

All list responses are `{items, nextCursor}`; bounded lists (roles, kinds, provider
accounts, a tenant's API keys and KYC documents) take no cursor and return
`nextCursor: null`.

## Go server generation (core)

Generated code lives in a core-owned package, e.g. `backend/internal/adminapi/coreapi/`.
The Makefile `gen` target runs `go generate ./...` in every directory that holds an
`oapi-codegen.yaml`, so add both files below.

`backend/internal/adminapi/coreapi/oapi-codegen.yaml`:

```yaml
package: coreapi
output: core.gen.go
generate:
  models: true
  chi-server: true
  strict-server: true
output-options:
  # Three-state PATCH fields: nullable.Nullable[T] distinguishes absent / null / value.
  nullable-type: true
compatibility:
  # Enum constants are always <Type><Value> (PermissionTenantsRead, RoleNameFinance, …),
  # so adding an enum later never renames existing constants.
  always-prefix-enum-values: true
```

`backend/internal/adminapi/coreapi/generate.go`:

```go
// Package coreapi is generated from api/admin/core.yaml. Do not edit core.gen.go.
package coreapi

//go:generate go tool oapi-codegen -config oapi-codegen.yaml ../../../api/admin/core.yaml
```

Dependencies to add to `backend/go.mod` (versions verified to compile the generated
code with oapi-codegen v2.9.0; runtime v1.1.x lacks `runtime.JSONMarshal`):

```
github.com/oapi-codegen/runtime v1.9.1
github.com/oapi-codegen/nullable v1.2.0
```

### Handler patterns

```go
// PATCH: absent / null / value
if body.PriceListId.IsSpecified() {
	if body.PriceListId.IsNull() {
		upd.PriceListID = "" // back to the default list
	} else {
		id, _ := body.PriceListId.Get()
		upd.PriceListID = id.String()
	}
}

// Responses: nullable fields are nullable.Nullable[T] too.
out.KycReviewedAt = nullable.NewNullNullable[time.Time]()
out.KycReviewedAt = nullable.NewNullableWithValue(t.KYCReviewedAt)

// Provider config union
var cfg coreapi.ProviderConfig
_ = cfg.FromProviderConfigSMPP(coreapi.ProviderConfigSMPP{Host: "…", Port: 2775, SystemId: "…"}) // sets kind
v, err := body.Config.ValueByDiscriminator() // coreapi.ProviderConfigSMPP, …
```

### Wiring: problem+json everywhere

The generated defaults write `text/plain` via `http.Error` and echo Go error text. Point
all three hooks at `platform/httpx`, which maps body-decoding and binding errors exactly
like `httpx.DecodeJSON` (fixed, client-safe messages) and renders `*httpx.Error` values
returned by handlers as problems. Generated strict handlers do not limit the body size, so
wrap the router with `http.MaxBytesHandler` and pass the same limit:

```go
const maxBody = 1 << 20

reqErr := httpx.RequestErrorHandler(log, maxBody) // 400 invalid_json / invalid_request, 413
strict := coreapi.NewStrictHandlerWithOptions(srv, []coreapi.StrictMiddlewareFunc{permissionMiddleware},
	coreapi.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  reqErr,
		ResponseErrorHandlerFunc: httpx.ResponseErrorHandler(log), // *httpx.Error → problem, else 500
	})
h := coreapi.HandlerWithOptions(strict, coreapi.ChiServerOptions{
	BaseRouter:       adminRouter, // behind httpx.StandardMiddleware, session, CSRF, mustChangePassword
	ErrorHandlerFunc: reqErr,
})
return http.MaxBytesHandler(h, maxBody) // the handler served on ADMIN_ADDR
```

### Enforcing `x-permission`

Strict middlewares receive the Go operation name (`"GetSettings"` for operationId
`getSettings`). Keep a table `map[string]iam.Permission` in `internal/adminapi` and
check it in a `StrictMiddlewareFunc` (or wrap routes with `iam.RequirePermission`).
Add a unit test that loads `core.yaml` and fails when:

- an operation outside `/auth/*` has no `x-permission`, or its value is not a defined
  `iam.Permission`;
- the table and the spec disagree;
- the `Permission` enum differs from `iam.AllPermissions()`, or
  `RoleName.x-role-permissions` differs from `iam.RolePermissions`.

Unknown operations must fail closed (403).

## Client generation (admin)

Suggested orval config (one output per spec file, so `Problem` etc. never collide):

```js
// admin/orval.config.ts
export default {
  core: {
    input: '../backend/api/admin/core.yaml',
    output: {
      target: './src/api/core/endpoints.ts',
      schemas: './src/api/core/model',
      client: 'react-query',
      mode: 'tags-split',
      mock: true, // MSW handlers for offline work
    },
  },
};
```

The panel builds against specs merged into `main` and their MSW mocks; it does not need
core's server running. The discriminated `ProviderConfig` union gives one form per
provider kind; `x-enum-varnames` gives readable enum keys (`Permission.TenantsRead`).

## Validation

```sh
cd backend
go tool oapi-codegen -generate types,chi-server,strict-server -package x api/admin/core.yaml > /tmp/x.go
npx -y @redocly/cli@1 lint api/admin/core.yaml   # zero errors; the info-license warning is accepted
```

## messaging.yaml (and later smpp.yaml)

- Same conventions: `/admin/v1` server, session security, `Problem` with the same JSON
  shape, `{items, nextCursor}`, `x-permission` on every operation using values from
  `core.yaml`'s `Permission` enum (new values: request them from core via
  `docs/handoff/messaging.md`), explicit 401/403/404/409/422 + `default`.
- Keep the file self-contained for Go generation: modules must not import
  `internal/adminapi` (where core's generated types live), so do not `$ref` `core.yaml`
  from schemas that oapi-codegen must resolve; copy `Problem`/`ProblemFieldError`
  verbatim instead. Generate into the module's own package with the same
  `oapi-codegen.yaml` options as above.
- SMPP connection runtime state (live bind status, rebind) is owned by the smpp session;
  its endpoints belong in its own spec served through `a.AddAdminRoutes("smpp", …)`.
  SMPP connection settings themselves are `ProviderConfigSMPP` in `core.yaml`.
