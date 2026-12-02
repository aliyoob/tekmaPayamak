# Customer portal build — resume point (paused 2026-12-02)

The build was paused at the user's request. Branch `claude/customer-panel-1b4d0a`, worktree
`.claude/worktrees/customer-panel-1b4d0a`. Read this file, then the per-area progress notes, then
continue with "Next steps".

## State

- **Foundation (orchestrator, committed):** `backend/api/portal/openapi.yaml` (the `/portal/v1`
  contract) → `internal/portalapi/portalgen`; `internal/portalapi/{portalapi,gate,server,validate}.go`
  (session cookie, CSRF, x-permission from the spec, spec validation); shared test harness
  `internal/portalapi/harness_test.go` (`newPortalEnv`, `portalClient`, `env.signup` via the dev outbox);
  contracts `internal/customers/contract.go`, `internal/notify/contract.go`; config `PORTAL_ADDR`
  (+87), `PORTAL_TRUSTED_PROXIES`, `PORTAL_PUBLIC_URL`, `PAYMENT_GATEWAY`, `KYC_PROVIDER`; dev session
  `portal` (tekma_portal_dev, 8580–8587) in Makefile/.env.example/CLAUDE.md; tenant KYC levels +
  `checking`; audit actor `customer` + `tenant_id`; iam `kyc.review`/`kyc.export`/`support.manage`;
  admin decision notifications (`adminapi/notifications.go`, hooks on billing.Wallet and
  templates.Service); working briefs `docs/handoff/portal-build-brief.md` and
  `docs/handoff/portal-frontend-brief.md` (ownership, rules, design spec — still binding).
- **Four agents were running and were asked to checkpoint.** Their progress notes:
  `docs/handoff/portal-progress-identity.md` (customers, notify, API call log, auth/account/team/
  notifications/developers handlers), `portal-progress-kyc.md` (kyc + fake, payments + fake, wallet
  handlers, admin `kyc.yaml`), `portal-progress-messaging.md` (panel send/quote, KYC level gate,
  contacts, support, line requests, admin `support.yaml`, messaging/dashboard handlers),
  `portal-progress-frontend.md` (pnpm workspace, `@tekma/ui`, portal shell, auth pages, dashboard,
  mocks). If a note is missing, the agent stopped before writing it: check `git log` and
  `git status` for that area's paths.

## Next steps (in order)

1. Read the four progress notes; finish each area's remaining items (re-spawn one agent per area
   with the same brief + "resume from docs/handoff/portal-progress-<area>.md"; same ownership).
2. When the frontend foundation is done, spawn two page agents (disjoint routes/features):
   - pages A: `/kyc` wizard (person, company, liveness, documents, commitment, review), `/wallet`
     (top-up wizard, `/wallet/payments/[id]/return`, ledger, invoices printable, receipts), `/settings`
     (profile, password, 2FA, sessions, notification preferences), `/team`, `/notifications`;
   - pages B: `/send` wizard (audience: numbers/groups/file/P2P → body with parts counter →
     schedule → quote review → confirm), `/messages` (messages, requests, inbound tabs; timeline;
     CSV export), `/templates` (+ OTP test send), `/contacts` (groups, fields, import), `/lines`
     (+ line requests), `/developers` (API keys, webhooks + deliveries, API logs, docs), `/support`.
   Both own their `src/features/<area>`, routes and `src/mocks/handlers/<area>.ts` only.
3. Admin agent: regenerate the admin client (`core.yaml` gained permissions, `checking`,
   `kycLevel`; new `kyc.yaml`, `support.yaml`), fix labels, and add pages: KYC queue + case view +
   decision, tickets, line requests, online payments. `admin/` checks must pass.
4. Orchestrator: `internal/portalapi/isolation_test.go` (every spec operation called by account A
   with account B's ids → 404, list answers contain none of B's ids; B's data unchanged; fails if an
   operation is not covered); extend `internal/systemtest` with signup → KYC (fake) → online top-up
   (fake gateway page) → portal send → delivered (add the portal server to `bootSystem`); a dev seed
   for the demo (system notify tenant, provider account on pishgamsim, shared lines, price list,
   demo customer at level 1 with balance) writing demo credentials to a gitignored `.env.*` file.
5. Definition of done: `make check`; `TEST_DATABASE_URL=postgres://localhost:5432/postgres?sslmode=disable make test-integration`;
   `pnpm lint && pnpm typecheck && pnpm test && pnpm build` in `admin/` and `portal/`.
6. Run the stack (`make env session=portal`, db, migrate, run-api/worker/pishgamsim, portal
   `pnpm dev:real` on 3001), check every main page in the browser pane at desktop and 375px, light
   and dark; fix what looks off; stop every server.
7. Write `docs/handoff/portal.md` (Persian): what was built, deferred items with reasons, how to
   run and log in; fold the briefs and progress notes into it and delete them.
