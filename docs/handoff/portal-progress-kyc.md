# Portal build — kyc agent (KYC, payments, wallet)

Scope (from `portal-build-brief.md`): `internal/kyc/**`, `internal/payments/**`,
`internal/app/wire_kyc.go`, `internal/portalapi/area_kyc.go` + `{kyc,wallet}_*.go`,
migrations `*_kyc_*`, `*_payments_*`, `api/admin/kyc.yaml` (+ generated package),
`internal/tenant/kyc*.go`, `internal/billing/portal*.go`, the KYC/ledger additions in
`api/admin/core.yaml` and their adminapi mapping. **Status: complete; nothing uncommitted.**

## Commits

| Hash | What |
|---|---|
| `2499e7d`, `16d1d71` | `internal/kyc` (contract, service, admin side), `kyc/fake`, tenant KYC helpers, migration `20261203131500_kyc_init.sql` |
| `1715c81` | `internal/payments` (+ `payments/fake` and its page), `internal/billing/portal.go`, migration `20261203131600_payments_init.sql` |
| `17ddc38` | `wire_kyc.go`: services, `App.KYC()`, workers, periodic jobs, queues by process |
| `cffb730` | fake gateway page in neutral wording («درگاه پرداخت آزمایشی تکما», badge «شبیه‌ساز») |
| `1b22583` | portal handlers: the 24 kyc and wallet operations, fake page route via `extraRoutes` (dev/test) |
| `91c67de`, `d3da728` | portal handler tests (shared harness) incl. cross-account 404s |
| `d0cc038` | additive spec fixes of the kyc/wallet tags (error codes), portalgen regenerated |
| `528cdd0` | `api/admin/kyc.yaml`, `internal/kyc/kycadmin` (+ `kycadmingen`), mounted with `a.AddAdminRoutes("kyc", …)`, tests |
| `516e5b5` | `core.yaml`: `KycStatus.checking`, `Tenant.kycLevel`, `LedgerEntry.kind` `topup_online`; coreapi regenerated; `tenantView` maps the level |

## Portal operations (all implemented and tested through the real router)

kyc: getKyc, lookupPostalCode, submitKycPerson, submitKycCompany, startLiveness,
completeLiveness, listKycDocuments, uploadKycDocument, deleteKycDocument, getCommitment,
acceptCommitment (no body → 202 challenge; with code → 200), submitKycReview.
wallet: getWallet, listLedger, getPriceList, listPayments, createPayment, getPayment,
verifyPayment, listTopups, createTopup, uploadTopupReceipt, listInvoices, getInvoice.
Error codes per operation are in the spec descriptions (commit `d0cc038`).

## Admin API (`api/admin/kyc.yaml`) — notes for the admin frontend

| Operation | Permission | Notes |
|---|---|---|
| `GET /kyc/cases` listKycCases | tenants.kyc | default filter `queue` (pending + review requests), also `in_review`, `all`, a KYC status; `level`, `accountType`, `flag`; longest waiting first; opaque cursor |
| `GET /kyc/cases/{tenantId}` getKycCase | tenants.kyc | shows the **decrypted national code and birth date**; every view is audited (`kyc.case_view`) — fetch on open, not in lists or prefetch |
| `GET …/documents/{documentId}/content` | tenants.kyc | stored type, `Content-Disposition: inline`, `no-store`, CSP (sandbox except PDF); fetch with credentials and show from a blob URL in an in-page viewer (no download button by default); audited |
| `GET …/liveness/{sessionId}/media` | tenants.kyc | webm/mp4/jpeg/png, same headers; audited |
| `POST …/documents/{documentId}/review` | kyc.review | `{decision: accept\|reject, reason}`; reject needs a `KycReasonCode`; 409 `already_decided` |
| `POST …/decision` | kyc.review | `{decision, level, reason, note, legalName}`; company level 2 = two admins: first answer has `awaitingSecondApproval: true` and `summary.firstApprovalBy` is set; same or linked admin → 409 `four_eyes_violation`; 409 `kyc_incomplete` (missing steps in `detail`), `invalid_kyc_transition`, `kyc_in_progress`; 422 `legal_name_required` (manual cases without a registry name) |
| `GET …/export` | kyc.export | identity file JSON (case + sending summary); audited |
| `GET /online-payments`, `/online-payments/{id}` | wallet.read | filters `tenantId`, `status` |

Show reasons as fixed Persian texts by code (the portal has the same list; `kyc.Reason.Text()`
in Go has the customer wording). `KycCase.history` holds audit entries of the account's KYC.
Core's `reviewTenantKyc` still works (admin-uploaded documents → level 2) and is the way
to revoke a verified account.

## Dev scenarios (`KYC_PROVIDER=fake`)

Valid sample national codes: `0012345679`, `0023456787`, `0034567895`, `0045678901`,
`1234567891`, `0087654326`, `0065432101`, `0098765434`. Company ids (last digit = check
digit): `10100000141` (active, signatory), `10100000160` (dissolved), `10100000249`
(liquidating), `10100000118` (not registered), `10100000137` (not a signatory).

| Input | Result |
|---|---|
| birth day not below, postal not starting with 0 | level 1, Persian name and address from the simulator |
| birth day 13, or the owner's mobile ends in 9999 | Shahkar mismatch → `pending` (`shahkar_mismatch`), manual path |
| birth day 14 / 17 / 18 | `rejected`: `deceased` / `identity_mismatch` / `invalid_national_code` |
| birth day 15 | timeout on every try → after 6 attempts (≈25 min) `pending` (`provider_unavailable`) |
| birth day 16 | timeout on the first try only (retry visible) |
| birth date under 18 | 422 `under_age`, nothing queried |
| postal code starting with 0 | `rejected` (`postal_invalid`) |
| company id ending 0 / 9 / 8 / 7 | dissolved / liquidating (`company_inactive`) / `company_not_found` / not a signatory (gazette + letter + two admins) |
| liveness, birth day 19 | fails → documents + review; any other upload passes |

`PAYMENT_GATEWAY=fake`: the page at `/portal/v1/_fake/gateway/{token}` offers success,
cancel, error and a 2-minute delayed settlement, then redirects to
`<PORTAL_PUBLIC_URL>/wallet/payments/{id}/return?status=ok|canceled|failed`; cmd/worker's
reconciliation settles delayed or abandoned-tab payments and expires unpaid ones after 30
minutes. In the API process (no workers) tests drive checks with
`App.KYC().KYC.RunCheck(ctx, subjectID, false)`.

## Deferred (not built)

- Real inquiry adapters (jibit, zibal) and PSPs (zibal, vandar): sprint 6.
- Invoice seller data (placeholder «تکما پیامک») and the Moadian tax id (`invoices.tax_id`)
  until settings hold the company's legal data.
- A settings key for "no automatic activation at level 1" (`kyc.Options.NoAutoActivate`
  exists; settings are core's).
- `kyc_checks.raw_enc` is purged after 90 days but the fakes record no raw answers.
- A dissolved company is rejected without revoking the representative's level 1 (admins
  revoke with core's reviewTenantKyc).
- Documents and liveness recordings stay `bytea` until `platform/blobstore`.

## Gotchas

- The payments migration also changes billing's ledger (`ledger_transactions.kind` accepts
  `topup_online`, partial unique index on its refs); its Down fails once online top-ups
  exist. `PGLedger.Credit` still rejects that kind; online credits use `CreditOnline`.
- `tenants` keeps `CHECK (status <> 'active' OR kyc_status = 'verified')`: company checks
  and level-2 reviews of a verified account keep `kyc_status = verified`; progress shows in
  the steps.
- A commitment challenge locked by wrong codes answers 429 `too_many_attempts`
  (`*notify.RateLimitError`).
