# Portal build — messaging agent (done)

Branch `claude/customer-panel-1b4d0a`. Scope: `docs/handoff/portal-build-brief.md`, row "messaging".
All 39 portal operations of the messaging, lines, contacts, support and dashboard tags and the 9 operations
of `api/admin/support.yaml` are implemented and tested. Nothing of this scope is uncommitted.

## Modules and migrations

| Path | What |
|---|---|
| `internal/messaging/{quote,panel,panel_lists,panel_dashboard,panel_export}.go` | `Quote` (read-only preview through intake's pipeline and shared `pricer`), `SendPanel` (split 5000 recipients / 1000 P2P bodies in one transaction, Idempotency-Key `u:<user>:<key>#<part>` per tenant), `Blocked`, `Dashboard` (Tehran days), `WebhookFailing`, `ExportMessages` |
| `internal/messaging/intake.go` | KYC level gate: live sends on advertising lines need level 2 → 422 `kyc_level_required` (Public API too); keyless idempotency; panel sandbox sends allowed for `pending_kyc` accounts |
| `internal/contacts` | phone book, groups, ≤20 fields, search with total, import CSV (UTF-8/UTF-16/Windows-1256) and `.xlsx` (own bounded reader), export CSV with BOM, `Expand` + `{name}`/`{field}` rendering |
| `internal/support`, `internal/support/supportadmin` | tickets, messages, attachments (sniffed JPEG/PNG/PDF ≤10 MB, attach within 24h, hourly cleanup), admin API |
| `internal/lines/requests.go` | dedicated line / service conversion requests with checklist and `OnUpdated` hook |
| `internal/templates/portal.go` | customer template requests (≤20 pending), `GetForTenant`, `RejectedSince` |
| `internal/app/wire_contacts.go` | `App.Contacts()`, notifications (`ticket_answered`, `line_request_updated`), cleanup worker + periodic job, admin routes, admin upload route |
| migrations | `20261203121000_messaging_panel_idempotency`, `20261203121100_contacts_init`, `20261203121200_support_init`, `20261203121300_lines_line_requests` |

## Tests

- Module integration: `contacts`, `support`, `supportadmin`, `lines`, `messaging/flowtest` (`panel_test.go`,
  `panel_dashboard_test.go`), `app` (`wire_contacts_test.go`).
- Portal handlers through the shared harness: `msg_send_test.go`, `contacts_handlers_test.go`,
  `support_lines_dashboard_test.go`, `support_admin_test.go` (real admin router, 2 MB staff upload) — every operation
  of the five tags, with another account's ids answering 404 and its lists containing none of the first account's data.

## For the admin frontend (`api/admin/support.yaml`)

- Generate the client from `backend/api/admin/support.yaml` (self-contained; `Problem` copied). Every operation
  needs `support.manage` (roles `support` and `super_admin`).
- Ticket queue: `GET /support/tickets?status&category&tenantId&limit&cursor` (recently active first, cursor
  paging); `GET /support/tickets/{ticketId}` returns the conversation with `authorId` / `authorName`
  (customers see staff answers as «پشتیبانی تکما», never the admin's name).
- Answer: upload files first with `POST /support/attachments` (multipart field `file`, JPEG/PNG/PDF detected from
  content, ≤10 MB → 413 `payload_too_large`, other types → 422 `unsupported_file`), then
  `POST /support/tickets/{id}/messages {body, attachmentIds}` within 24h. The ticket becomes `answered` and the
  customer is notified; answering a closed ticket reopens it as `answered`. `POST …/status {status}` sets
  open/answered/closed. `GET /support/attachments/{id}` downloads with `Content-Disposition: attachment`.
- Line requests: `GET /line-requests?status|open=true&kind&tenantId&limit&cursor`, `GET /line-requests/{id}`,
  `PATCH /line-requests/{id} {status?, checklist?, adminNote? (null clears)}`. Status moves among
  submitted / in_review / waiting_operator, or to approved / rejected (final; reject needs `adminNote` → 422
  `note_required`); `canceled` is the customer's; a closed request → 409 `request_closed`. Checklist keys:
  kyc_level2, company, commitment_letter, consent_list, promissory_note, enamad, operator_approval (the PATCH replaces
  the list). A status change notifies the customer. Approving does not create the line: do that in Lines.

## Gotchas

- Intake answers 403 `tenant_inactive` to API keys; the portal checks live sends first (409 `kyc_required` /
  `tenant_inactive`) and maps a late 403 to 409. `template_not_found` is a 404 in the portal.
- Body references to another account's ids (group, attachment, line, template ids) answer 404, like path ids.
- portalapi helpers of this area are prefixed `msg` (shared package).
- devcore tenants report KYC level 2 when verified, mirroring migration `tenant_kyc_levels`.
- The dashboard wallet comes from `App.KYC().Payments.Wallet` (top-up bounds, low-balance flag), falling back to the
  ledger balance; `email_unverified` reads `GetMe`.
