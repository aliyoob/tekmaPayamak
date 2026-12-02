# Portal build — progress of the messaging agent (paused)

Branch `claude/customer-panel-1b4d0a`. Scope: `docs/handoff/portal-build-brief.md`, row "messaging".
Everything listed as done is committed, compiles (`go build`, `go vet`) and its package tests pass.
Nothing of this scope is left uncommitted.

## Commits

| Commit | What |
|---|---|
| `49e42be` | messaging: `Quote`, `SendPanel`, KYC level gate, keyless idempotency index, `RequestFilter.Live`, devcore level 2 |
| `c863fcd` | `internal/contacts` + migration `20261203121100_contacts_init.sql`, `messaging.Service.Blocked` |
| `ecf271a` | `internal/support` + migration `20261203121200_support_init.sql` (+ cleanup job) |
| `3c4dd04` | `internal/lines/requests.go` + migration `20261203121300_lines_line_requests.sql` |
| `7c93b35` | `api/admin/support.yaml`, `internal/support/supportadmin` (+ `supportadmingen`) |
| `b3d2701` | `internal/templates/portal.go` |
| `3e13373` | `internal/app/wire_contacts.go` (`App.Contacts()`) |
| `c13b155` | wip: portal handlers (31 of 39), `messaging.Dashboard`, `messaging.ExportMessages` |

## Done

### Domain (tested: unit + integration with `dbtest`)

- **messaging** (`quote.go`, `panel.go`, `panel_lists.go`): `Quote` (read-only transaction, same pipeline and shared
  `pricer` as intake → `TestQuoteMatchesPanelSend`), `SendPanel` (split 5000 recipients / 1000 P2P bodies, all parts in
  one transaction, cross-part duplicates dropped, Idempotency-Key `u:<user>:<key>#<part>` unique per tenant among
  keyless requests via `message_requests_panel_idempotency`), intake: `kyc_level_required` (422) for live sends on
  advertising lines below level 2 — Public API too; panel sandbox allowed for `pending_kyc` accounts; Public API
  unchanged otherwise (its suites pass).
- **contacts**: CRUD, groups, ≤20 fields (removing one drops its values), search (name / mobile fragment, Persian
  digits, Arabic ي/ك folded) with total, bulk delete, import CSV (UTF-8/BOM, UTF-16, Windows-1256, `,;\t،`) and
  `.xlsx` (own zip-bomb-safe reader, no new dependency) with Persian headers, upsert/dedupe, ≤20,000 rows, first 100
  issues, optional group; export CSV with BOM that re-imports; `optedOut` from opt-outs + blacklist; `Expand` +
  `Render`/`HasPlaceholders` for `{name}` / `{field}`.
- **support**: tickets (number from 1001), messages, attachments (sniffed JPEG/PNG/PDF, 10 MB, attach within 24h,
  hourly cleanup job `support.attachment_cleanup`), staff reply → `answered` + `ticket_answered` notification,
  10 tickets/account/hour.
- **lines requests**: checklist, statuses, `kyc_level_required`, `company_required`, `request_open`,
  `request_closed`, staff updates with `OnUpdated` hook → `line_request_updated` notification (wired).
- **Admin `support.yaml`**: all 9 operations (`support.manage`), spec/permission sync test, integration test.

### Portal operations (handlers committed, **no handler tests yet**)

| Tag | Implemented | Stub (`messaging_stubs.go`) |
|---|---|---|
| messaging (13) | quoteSms, sendSms, sendOtpTest, listMessages, exportMessages, getMessage, listMessageRequests, getMessageRequest, cancelMessageRequest, listInbound, listTemplates, createTemplate, getTemplate | — |
| lines (4) | listLines, listLineRequests, createLineRequest, cancelLineRequest | — |
| contacts (14) | all | — |
| support (7) | — | listTickets, createTicket, uploadTicketAttachment, downloadTicketAttachment, getTicket, replyTicket, closeTicket |
| dashboard (1) | — | getDashboard |

## Left to do (in order)

1. `internal/portalapi/support_handlers.go`: the 7 ticket operations on `s.msg.tickets` (actor
   `support.Actor{Author: AuthorCustomer, ID: p.UserID, Name: p.UserName, TenantID: p.TenantID}`; staff author names
   shown as `support.StaffDisplayName`; upload via `msgReadUpload(req.Body, support.MaxAttachment)`; download with a
   custom visitor like `supportadmin.FileResponse` — `Content-Disposition: attachment`, `nosniff`, sandbox CSP). Then
   delete them from `messaging_stubs.go`.
2. `internal/portalapi/dashboard_handlers.go`: `s.msg.messages.Dashboard(ctx, tid, s.now())` (today/yesterday,
   30-day series, byOperator 7 days — SQL written, **untested**), recent requests via `ListRequests` with
   `RequestFilter{Live: &true}` limit 5, wallet only with `wallet.read` (call `s.GetWallet` — kyc agent's handler —
   and fall back to `Ledger.Balance` on `not_implemented`), alerts: tenant `KYCStatus` (not_submitted→`kyc_required`,
   checking/pending/rejected), `low_balance` from the wallet, `templates.RejectedSince` (7 days),
   `email_unverified` from `s.GetMe` (`User.Email` set and not verified), `messages.WebhookFailing` (24h). Then delete
   `messaging_stubs.go`.
3. Handler tests in `internal/portalapi/msg_*_test.go` with the shared harness (`newPortalEnv`, `signup` once the
   identity agent's dev outbox exists): quote = send charge, >5000 split, group send with `{name}`, KYC gates (409
   `kyc_required`, 422 `kyc_level_required`), contacts import/export through multipart, tickets with attachments, line
   requests, cross-tenant 404 for every id-taking operation. Integration test for `messaging.Dashboard` and
   `ExportMessages` (flowtest).
4. Final report per the brief.

## Spec changes to make / report

- `createTemplate` description says parameters are `{1}, {2}, …`; the system (core.yaml, Public API, intake) uses
  `{0}, {1}, …` and the handler validates that (422 `validation_failed`, field `body`, code
  `invalid_placeholders`). Fix the description to `{0}`, `{1}`, … (not changed yet).
- No other portal spec change so far.

## Requests for files I do not own

- **adminapi gate** (`internal/adminapi/gate.go` / `permissions.go`, core): mounted routes get a 1 MiB body limit, so
  `POST /admin/v1/support/attachments` cannot receive the documented 10 MB. Allow `maxUploadBody` for that mounted
  route (e.g. an allowlist of mounted upload paths, or let mounts declare upload routes).
- **admin panel**: generate the client from `api/admin/support.yaml` (ticket queue, line requests).

## Gotchas

- Error codes: intake answers 403 `tenant_inactive` to API keys; the portal maps it to 409 (`msgSendErr`) and checks
  live sends first (`checkLive` → 409 `kyc_required` / `tenant_inactive`). `template_not_found` → 404 in the portal.
- Body references to another account's ids (group ids, attachment ids, lineId) answer **404**, like path ids.
- portalapi helpers of this area are prefixed `msg` (shared package with two other agents).
- Contacts export writes its own BOM (`contacts.Export`); messages export gets it from `msgCSVResponse{bom: true}`.
- devcore tenants now report KYC level 2 when verified (mirrors migration `tenant_kyc_levels`); `msgadmin`,
  `flowtest`, `publicapi` suites pass with the gate.
- `make check` touches go.mod: `golang.org/x/text` is now used directly by `contacts` (still marked `// indirect`;
  `go mod tidy` at merge fixes the marker).
- Migrations of this scope: `20261203121000_messaging_panel_idempotency`, `20261203121100_contacts_init`,
  `20261203121200_support_init`, `20261203121300_lines_line_requests`.
