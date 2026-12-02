# Portal build — kyc agent progress (paused 2026-12-02)

Scope (from `portal-build-brief.md`): `internal/kyc/**`, `internal/payments/**`,
`internal/app/wire_kyc.go`, `internal/portalapi/area_kyc.go` + `{kyc,wallet}_*.go`,
migrations `*_kyc_*`, `*_payments_*`, `api/admin/kyc.yaml` (+ generated package),
`internal/tenant/kyc*.go`, `internal/billing/portal*.go`, the `KycStatus`/`kycLevel`
additions in `api/admin/core.yaml` and their adminapi mapping.

## Commits

| Hash | What |
|---|---|
| `2499e7d` | `feat(kyc)`: tenant KYC helpers, `internal/kyc` (contract, service, admin side), `kyc/fake`, migration `20261203131500_kyc_init.sql` |
| `16d1d71` | `style(kyc)`: gofmt |
| `1715c81` | `feat(payments)`: `internal/payments` (+ `payments/fake` with its page), `internal/billing/portal.go`, migration `20261203131600_payments_init.sql` |

Nothing of mine is uncommitted. Everything committed builds, vets and passes
(`go test ./internal/kyc/... ./internal/payments/...` with `TEST_DATABASE_URL`).

## Done (domain layer, tested)

- **`internal/tenant/kyc_portal.go`**: document helpers with review state
  (`ListKYCDocuments`, `GetKYCDocument`, `InsertKYCDocument` without status side effects,
  `DeleteKYCDocumentTx`, `SetKYCDocumentStatus`, `KYCDocumentContent`), `LockKYC`,
  `ReadRecord`, `ApplyKYC` (status/level/legal data/activation, `CheckStatusChange` enforced).
- **`internal/kyc`**: `Inquirer` contract exactly as plan §4.6 (+ optional
  `SignatoryInquirer`, `LivenessMediaSubmitter`, `CostReporter`), `Error{Class, Reason}`
  (temporary → retry, permanent → reason, review → manual). Service:
  `SubmitPerson`, `LookupPostal`, `RunCheck` (job `kyc.check`, queue `kyc`, backoff 30s…15m,
  6 attempts then manual review `provider_unavailable`), `SubmitCompany`,
  `StartLiveness`/`CompleteLiveness`, `ListDocuments`/`UploadDocument`/`DeleteDocument`,
  `Commitment`/`StartCommitment`/`AcceptCommitment` (OTP `notify.PurposeCommitment` to the
  tenant's `contact_mobile`), `SubmitReview`, `State` (ordered steps, one `current`),
  automatic level 2 (`maybeLevel2`), admin `ListCases` (risk flags
  `shared_national_code`, `repeated_shahkar_failures`, `ip_burst`, `liveness_failed`,
  `company_inactive`), `Case` (audited view), `DocumentContent`, `LivenessMedia` (audited),
  `ReviewDocument`, `Decide` (company level 2 = four-eyes: first approval recorded, second
  independent admin grants), `Export` (audited, with sending summary), `Buyer` (invoice
  identity), `Maintain` (job `kyc.maintenance`). 24h result cache, 3 attempts/day per
  account and per national-code hash, national code/birth date/postal/address encrypted
  with `a.Box`, keyed hash key in `kyc_secrets` (created on first use).
- **`internal/kyc/fake`**: scriptable simulator, dev rules below.
- **`internal/billing/portal.go`**: `KindTopupOnline`, `PGLedger.CreditOnline` (ref
  `payment:<id>`, replay-safe, `ErrRefConflict`), `Wallet.StoreReceiptTx`,
  `Wallet.CreateTopupTx`, `Pricing.TenantPrices` (unit VAT + levy per row).
- **`internal/payments`**: `Gateway` contract (`Create`, `Verify`, `Inquiry`, optional
  `Refunder`), service `Wallet`, `Create` (Idempotency-Key, KYC ≥ 1, 100k–500M rial, 5M
  rial/day for accounts < 30 days, 10/hour), `Verify` (row lock + ledger ref → credit
  once; invoice `1405-000001` gapless per Jalali year in the same tx; audit; notify
  `payment_paid`), `Reconcile` (job `payments.reconcile`, queue `payments`; verifies after
  1 min, expires after 30 min), `Get`/`List` (also admin, all tenants), invoices,
  `UploadReceipt`/`CreateTopup`/`ListTopups` (customer bank transfers into billing's
  top-ups; admins decide with the existing `DecideTopup`, so `OnTopupDecided` notifies).
- **`internal/payments/fake`**: DB-backed (`payment_fake_sessions`, shared by api and
  worker) with `Mount(chi.Router)` serving `/_fake/gateway/{token}` (Persian RTL bank-style
  page, amount in toman, «پرداخت موفق», «انصراف», «خطا», «با تأخیر در تسویه») →
  303 to `<PortalOrigin>/wallet/payments/{id}/return?status=ok|canceled|failed`;
  `Complete`, `FailNext`, `SessionOf` for tests.

## Left (concrete)

1. **`internal/app/wire_kyc.go`** (still the stub): build `kyc.New` (Inquirer =
   `kycfake.New(a.Clock)` when `Cfg.KYCProvider == "fake"`, nil when ""; Jobs = `a.Jobs`;
   Notifier = lazy `a.NotifierOrNop()`; OTP = `func() notify.OTP { if cs := a.Customers(); cs != nil { return cs.OTP }; return nil }`;
   FourEyes = `iam.NewService(a.DB, a.Box, a.Clock, a.Log, iam.Config{}).CredentialLinkBetween`
   → `&kyc.FourEyesError{Link: string(link)}` when linked), `payments.New` (Gateway =
   `payfake.New(a.DB, a.Clock, a.Cfg.PortalOrigin())` when `Cfg.PaymentGateway == "fake"`;
   Buyer = adapter over `kyc.Service.Buyer`; PortalOrigin = `a.Cfg.PortalOrigin()`).
   Register unconditionally: workers `kyc.CheckWorker`, `kyc.MaintenanceWorker`,
   `payments.ReconcileWorker`; periodic `payments.reconcile` (every minute, queue
   `payments`, `UniqueOpts{ByState: dlr.OneAtATime}`) and `kyc.maintenance` (daily, queue
   `kyc`). Gate `a.AddQueue(kyc.QueueKYC, 4)` and `a.AddQueue(payments.QueuePayments, 2)` by
   `a.Process == ProcessWorker`. Accessor `App.KYC()` (sync.Map like `wire_customers.go`)
   returning `{KYC, FakeInquirer, Payments, FakeGateway}`. Mount admin routes with
   `a.AddAdminRoutes("kyc", …)`.
2. **Portal handlers** `internal/portalapi/area_kyc.go` (+ `kyc_*.go`, `wallet_*.go`) for
   the 24 operations — all are still the 501 stubs. Map: getKyc→`State`,
   lookupPostalCode→`LookupPostal`, submitKycPerson→`SubmitPerson` (202),
   submitKycCompany→`SubmitCompany` (202), startLiveness→`StartLiveness` (201),
   completeLiveness→`CompleteLiveness` (multipart `file`), list/upload/deleteKycDocument,
   getCommitment, acceptCommitment (no body → `StartCommitment` 202 `OtpChallenge`; body →
   `AcceptCommitment` 200), submitKycReview→`SubmitReview`; getWallet→`payments.Wallet`,
   listLedger→`billing.Wallet.ListEntries(tenant)`, getPriceList→`Pricing.TenantPrices`
   (`vatPercent = bp/100`), list/get/create/verifyPayment, list/createTopup,
   uploadTopupReceipt, list/getInvoice. Mount `FakeGateway.Mount` via `s.extraRoutes`
   only in dev/test. Error mapping: comments on `kyc/errors.go` and `payments/service.go`
   (`*kyc.LimitError`/`*payments.LimitError` → `tooMany(ctx, code, RetryAfter)`,
   `*kyc.IncompleteError` → 409 `kyc_incomplete` with `Missing` in detail,
   `*kyc.ProviderError`/`*payments.GatewayError` → 502 `gateway_error`,
   `notify.ErrInvalidCode`/`ErrChallengeExpired`/`kyc.ErrMobileMismatch` → 401
   `invalid_code`/`challenge_expired`, `*notify.RateLimitError` → 429).
3. **`api/admin/kyc.yaml`** + generated package (`internal/kyc/kycadmin/kycadmingen`) +
   server `internal/kyc/kycadmin` (pattern: `internal/messaging/msgadmin`, with
   `OperationPermissions` and the spec test). Planned operations: `GET /kyc/cases`
   (tenants.kyc; status/level/type/flag filters), `GET /kyc/cases/{tenantId}`
   (tenants.kyc), `GET …/documents/{documentId}/content` (tenants.kyc, inline),
   `GET …/liveness/{sessionId}/media` (tenants.kyc), `POST …/documents/{documentId}/review`
   (kyc.review), `POST …/decision` (kyc.review; 202 when awaiting the second approval),
   `GET …/export` (kyc.export), `GET /online-payments` and `/online-payments/{paymentId}`
   (wallet.read). Paths avoid core.yaml's `/tenants/{id}/kyc/*`.
4. **`api/admin/core.yaml`**: add `checking` to `KycStatus`, optional `kycLevel` to
   `Tenant`, and `topup_online` to `LedgerEntry.kind`; regenerate `internal/adminapi/coreapi`;
   map `KycLevel` in `internal/adminapi/tenants.go` `tenantView`.
5. **Portal spec additive fixes** (my tags only, then regenerate portalgen): 422
   `under_age` (submitKycPerson), 409 `level1_required` (submitKycCompany), 409
   `liveness_unavailable` / `liveness_passed` / `liveness_completed`, 409
   `inquiry_unavailable` (lookupPostalCode), 409 `commitment_signed`, 503
   `otp_unavailable`, 409 `too_many_documents`, 409 `gateway_unavailable` (createPayment);
   note that `KycState.status` stays `verified` during a level-2 review (the review step is
   `waiting`).
6. **Tests still to write**: portal handler tests through the shared harness
   (`internal/portalapi/harness_test.go`; prefix helpers `kyc`/`wallet`), including
   cross-tenant 404 for documentId, livenessId, paymentId, invoiceId; kycadmin route tests
   (inject `iam.WithAdmin` like msgadmin's test).

## Gotchas

- The payments migration also changes billing's ledger: `ledger_transactions.kind` accepts
  `topup_online` and a partial unique index covers its refs. Its Down fails once online
  top-ups exist (append-only ledger). `PGLedger.Credit` still rejects `topup_online`; use
  `CreditOnline`.
- `tenant_kyc_documents` allows only JPEG/PNG/PDF and `uploaded_by` is NOT NULL: pass the
  customer user id. Liveness recordings (webm/mp4) live in `kyc_liveness_sessions.media`.
- `tenants` has `CHECK (status <> 'active' OR kyc_status = 'verified')`: a verified tenant
  never goes back to `pending`/`checking`, so company checks and level-2 reviews of a
  verified account keep `kyc_status = verified` and show progress in the steps only.
- Company level 1 = the representative's person check (as the brief says); the company
  check needs level 1 and is part of level 2. A dissolved company is rejected
  (`company_inactive`) without revoking the representative's level 1.
- In `ProcessAPI` (portal harness) River workers do not run: drive checks with
  `KYC().KYC.RunCheck(ctx, subjectID, false)` (subject ids: `kyc_subjects` where
  `status = 'checking'`) and payments with `Payments.Verify` / `Reconcile`.
- The fake gateway page uses plain GET links (the gate's CSRF check applies to non-GET
  requests that carry a session cookie); it must be mounted only in dev/test.
- `kyc.State.Address` comes from the postal inquiry; the person must exist before
  `SubmitReview` at level 0; admin approval without a registry name needs `LegalName`.
- Invoice seller is a placeholder (`Party{Name: "تکما پیامک"}`) until the company's legal
  data is in settings; `invoices.tax_id` (Moadian) is reserved, not filled.

## Dev scenarios (`KYC_PROVIDER=fake`)

Valid sample national codes: `0012345679`, `0023456787`, `0034567895`, `0045678901`,
`1234567891`, `0087654326`, `0065432101`, `0098765434`. Sample company ids (last digit =
check digit): `10100000141` (active), `10100000160` (dissolved), `10100000249`
(liquidating), `10100000118` (not registered), `10100000137` (not a signatory).

| Input | Result |
|---|---|
| any valid code, birth day not listed below, postal not starting with 0 | level 1 verified, Persian name and address from the simulator |
| birth day 13 (or owner mobile ending 9999) | Shahkar mismatch → `pending` (`shahkar_mismatch`), manual path |
| birth day 14 | `rejected` (`deceased`) |
| birth day 15 | provider timeout on every try → after 6 attempts `pending` (`provider_unavailable`) |
| birth day 16 | timeout on the first try only, then verified (retry visible) |
| birth day 17 | `rejected` (`identity_mismatch`) |
| birth day 18 | `rejected` (`invalid_national_code`) |
| birth date under 18 years | 422 `under_age` before any inquiry |
| postal code starting with 0 | `rejected` (`postal_invalid`); lookup → 422 `postal_invalid` |
| company id ending 0 / 9 | company `rejected` (`company_inactive`) |
| company id ending 8 | company `rejected` (`company_not_found`) |
| company id ending 7 | representative not a signatory → gazette + introduction letter + review (two admins) |
| liveness, birth day 19 | liveness fails → documents + review |
| liveness, any other upload | passes; with the commitment signed → level 2 |

Simulated costs (rial, Jibit prices): registry 45,000, Shahkar 12,000, company 50,000,
signatory 50,000, IBAN 20,000, liveness 200,000, postal 0.

`PAYMENT_GATEWAY=fake`: the page offers success, cancel, error and a 2-minute delayed
settlement; reconciliation (cmd/worker) settles delayed and abandoned-tab payments and
expires unpaid ones after 30 minutes.
