# Public API spec (`/v1`)

| File | Owner | Served by |
|---|---|---|
| `openapi.yaml` | messaging session | `cmd/api` (PUBLIC_ADDR), `internal/publicapi` |

OpenAPI 3.0.3, spec-first. The Go server (models, chi server, strict server,
`nullable-type: true`, `always-prefix-enum-values: true`) is generated into
`internal/publicapi/publicgen` by `make gen` (`go tool oapi-codegen`, config in
`internal/publicapi/publicgen/oapi-codegen.yaml`). `publicgen/spec_test.go`
validates the spec and checks the generated server against it.

Conventions (details in `info.description`): `Authorization: Bearer sk_live_…`
(or a sandbox `sk_test_…` key), `Idempotency-Key` on sends, `RateLimit-*`
headers and 429 `rate_limited`, problem+json errors with stable codes (same
`Problem` shape as the Admin API), canonical `989XXXXXXXXX` numbers in
responses, integer rial, RFC 3339 UTC times, `{items, nextCursor}` lists.

The messaging part of the Admin API is `../admin/messaging.yaml`
(generated into `internal/messaging/msgadmin/msgadmingen`).
