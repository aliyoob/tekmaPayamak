// Package devcore holds Postgres-backed stand-ins for the core session's
// contracts: billing.Ledger and billing.Pricer, tenant.Directory,
// lines.Directory, templates.Directory, provideraccounts.Store and
// settings.Reader.
//
// They were built so the messaging pipeline could be developed before
// core existed. Now that app.wireCore sets every core contract field,
// they are test fakes only: messaging's flow tests (internal/messaging/
// flowtest) and admin tests (internal/messaging/msgadmin) use them to
// drive the pipeline with small, explicit fixtures. No binary uses them —
// app.wireMessaging requires the real core modules in every environment,
// and TestNoProductionImports fails if a non-test file imports this
// package. The end-to-end tests (internal/publicapi) run on the real core.
//
// RunLedgerSuite is messaging's billing.Ledger conformance suite: devcore's
// Ledger and core's billing.PGLedger
// (internal/billing/devcore_suite_test.go) both pass it, so the behaviour
// messaging relies on holds for the ledger it runs on.
//
// Storage: devcore_* tables created at runtime by Setup (CREATE TABLE IF
// NOT EXISTS), not goose migrations, so they never reach a real
// environment's schema history. Every method takes the caller's
// db.Querier or pgx.Tx, so its writes commit or roll back with the
// caller's transaction, exactly as the real implementations must (the
// ledger in particular). The one exception is Tenants.AuthenticateAPIKey,
// whose contract has no querier: it reads through Tenants.DB.
//
// Settings reads the real foundation table app_settings with the key names
// and JSON shapes fixed by the settings.Key* constants.
package devcore

import (
	"context"
	"fmt"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
)

// Core bundles one stand-in per core contract.
type Core struct {
	Ledger    Ledger
	Pricer    Pricer
	Tenants   Tenants
	Lines     Lines
	Templates Templates
	Accounts  ProviderAccounts
	Settings  Settings
}

// New returns the stand-ins with DefaultPricer. q is used only by
// Tenants.AuthenticateAPIKey, whose contract takes no querier (normally the
// process pool). Call Setup once before use.
func New(q db.Querier) *Core {
	return &Core{
		Pricer:  DefaultPricer(),
		Tenants: Tenants{DB: q},
	}
}

// schema creates every devcore table. It runs as one simple-protocol
// statement list, which Postgres executes as a single implicit transaction
// (or inside the caller's transaction), so the advisory xact lock (key
// 7224430011) covers all of it: two processes starting at once would
// otherwise race on pg_type.
const schema = `
SELECT pg_advisory_xact_lock(7224430011);

CREATE TABLE IF NOT EXISTS devcore_wallets (
    tenant_id  text   PRIMARY KEY,
    available  bigint NOT NULL DEFAULT 0 CHECK (available >= 0),
    revenue    bigint NOT NULL DEFAULT 0,
    vat        bigint NOT NULL DEFAULT 0,
    levy       bigint NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS devcore_holds (
    id          uuid        PRIMARY KEY,
    tenant_id   text        NOT NULL,
    ref         text        NOT NULL,
    amount      bigint      NOT NULL CHECK (amount > 0),
    captured    bigint      NOT NULL DEFAULT 0,
    released    bigint      NOT NULL DEFAULT 0,
    closed      boolean     NOT NULL DEFAULT false,
    expires_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, ref),
    CHECK (captured >= 0 AND released >= 0 AND captured + released <= amount)
);

CREATE TABLE IF NOT EXISTS devcore_hold_ops (
    hold_id    uuid        NOT NULL,
    kind       text        NOT NULL,
    ref        text        NOT NULL,
    amount     bigint      NOT NULL,
    net        bigint      NOT NULL DEFAULT 0,
    vat        bigint      NOT NULL DEFAULT 0,
    levy       bigint      NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (hold_id, kind, ref)
);

CREATE TABLE IF NOT EXISTS devcore_refunds (
    tenant_id  text        NOT NULL,
    ref        text        NOT NULL,
    net        bigint      NOT NULL,
    vat        bigint      NOT NULL,
    levy       bigint      NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, ref)
);

CREATE TABLE IF NOT EXISTS devcore_tenants (
    id                  uuid        PRIMARY KEY,
    name                text        NOT NULL,
    status              text        NOT NULL,
    kyc_status          text        NOT NULL,
    daily_message_limit bigint      NOT NULL,
    max_tps             integer     NOT NULL,
    price_list_id       text        NOT NULL DEFAULT '',
    refund_undelivered  boolean     NOT NULL DEFAULT false,
    created_at          timestamptz NOT NULL DEFAULT now(),
    CHECK (status <> 'active' OR kyc_status = 'verified')
);

CREATE TABLE IF NOT EXISTS devcore_api_keys (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL,
    prefix      text        NOT NULL UNIQUE,
    secret_hash bytea       NOT NULL,
    scopes      text[]      NOT NULL DEFAULT '{}',
    live        boolean     NOT NULL,
    allowed_ips text[]      NOT NULL DEFAULT '{}',
    revoked     boolean     NOT NULL DEFAULT false,
    expires_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS devcore_lines (
    id                   uuid    PRIMARY KEY,
    number               text    NOT NULL UNIQUE,
    type                 text    NOT NULL,
    class                text    NOT NULL,
    status               text    NOT NULL,
    tenant_id            uuid,
    shared               boolean NOT NULL DEFAULT false,
    inbound              boolean NOT NULL DEFAULT false,
    provider_account_ids text[]  NOT NULL DEFAULT '{}'
);

CREATE TABLE IF NOT EXISTS devcore_templates (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL,
    kind        text        NOT NULL,
    body        text        NOT NULL,
    param_count integer     NOT NULL,
    status      text        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS devcore_template_refs (
    template_id uuid NOT NULL,
    account_id  text NOT NULL,
    external_id text NOT NULL,
    PRIMARY KEY (template_id, account_id)
);

CREATE TABLE IF NOT EXISTS devcore_provider_accounts (
    id                 text        PRIMARY KEY,
    kind               text        NOT NULL,
    name               text        NOT NULL,
    config             jsonb,
    secret             text        NOT NULL DEFAULT '',
    status             text        NOT NULL,
    max_qps            integer     NOT NULL DEFAULT 0,
    max_concurrency    integer     NOT NULL DEFAULT 0,
    config_updated_at  timestamptz NOT NULL,
    circuit            text        NOT NULL DEFAULT '',
    circuit_changed_at timestamptz,
    last_balance       bigint      NOT NULL DEFAULT 0,
    last_balance_at    timestamptz,
    check_at           timestamptz,
    check_ok           boolean     NOT NULL DEFAULT false,
    check_error        text        NOT NULL DEFAULT '',
    check_egress_ip    text        NOT NULL DEFAULT ''
);
`

// Setup creates the devcore_* tables if they do not exist. It is
// idempotent and safe to run concurrently from several processes (an
// advisory transaction lock serializes the DDL). q may be the pool or a
// transaction.
func Setup(ctx context.Context, q db.Querier) error {
	if _, err := q.Exec(ctx, schema); err != nil {
		return fmt.Errorf("devcore: setup: %w", err)
	}
	return nil
}

// validUUID reports whether s parses as a UUID; ids that do not are treated
// as unknown rather than sent to a uuid column (which would fail with a
// cast error instead of the contract's not-found error).
func validUUID(s string) bool {
	_, err := ids.Parse(s)
	return err == nil
}
