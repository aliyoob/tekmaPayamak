-- +goose Up
-- Online top-ups through a payment gateway, their invoices, and the
-- customer side of bank-transfer top-ups (internal/payments,
-- docs/customer-panel-plan.md §8).

-- One online payment. The wallet is credited exactly once when the gateway
-- verifies it: ledger kind topup_online, ref payment:<id>, in the same
-- transaction that marks it paid and issues its invoice.
CREATE TABLE payments (
    id                     uuid PRIMARY KEY,
    tenant_id              uuid        NOT NULL REFERENCES tenants (id),
    user_id                uuid,
    amount                 bigint      NOT NULL CHECK (amount > 0),
    gateway                text        NOT NULL,
    status                 text        NOT NULL CHECK (status IN ('pending', 'paid', 'failed', 'canceled', 'expired')),
    token                  text,
    redirect_url           text,
    ref_number             text,
    card_masked            text,
    failure_code           text,
    -- Idempotency-Key of createPayment, unique per account; request_hash
    -- detects a key reused with another amount.
    idempotency_key        text        NOT NULL,
    request_hash           text        NOT NULL,
    ledger_transaction_id  uuid,
    invoice_id             uuid,
    verify_attempts        integer     NOT NULL DEFAULT 0,
    last_checked_at        timestamptz,
    ip                     text,
    created_at             timestamptz NOT NULL,
    updated_at             timestamptz NOT NULL,
    paid_at                timestamptz,
    closed_at              timestamptz,
    CONSTRAINT payments_idempotency_key UNIQUE (tenant_id, idempotency_key),
    CHECK (status <> 'paid' OR (paid_at IS NOT NULL AND ledger_transaction_id IS NOT NULL))
);

CREATE UNIQUE INDEX payments_gateway_token_key ON payments (gateway, token) WHERE token IS NOT NULL;
CREATE INDEX payments_tenant_idx ON payments (tenant_id, id DESC);
CREATE INDEX payments_status_idx ON payments (status, id DESC);
CREATE INDEX payments_pending_idx ON payments (created_at) WHERE status = 'pending';

-- Gapless invoice numbers per Jalali year (row locked while issuing).
CREATE TABLE invoice_counters (
    year  integer PRIMARY KEY,
    last  bigint  NOT NULL
);

-- Invoices of paid top-ups (prepayment: VAT is charged per message when
-- the credit is used). The buyer is a snapshot of the account's KYC at
-- issue time; a national code is encrypted (secretbox).
CREATE TABLE invoices (
    id                    uuid PRIMARY KEY,
    number                text        NOT NULL UNIQUE,
    tenant_id             uuid        NOT NULL REFERENCES tenants (id),
    payment_id            uuid UNIQUE REFERENCES payments (id),
    kind                  text        NOT NULL CHECK (kind IN ('prepayment')),
    amount                bigint      NOT NULL CHECK (amount > 0),
    description           text        NOT NULL,
    ref_number            text,
    seller                jsonb       NOT NULL,
    buyer_name            text        NOT NULL,
    buyer_national_id_enc text,
    buyer_economic_code   text,
    buyer_address         text,
    buyer_postal_code     text,
    -- The 22-digit tax id of the Moadian system, once reported.
    tax_id                text,
    issued_at             timestamptz NOT NULL
);

CREATE INDEX invoices_tenant_idx ON invoices (tenant_id, id DESC);

-- State of the fake payment gateway (payments/fake, dev and test only):
-- shared by cmd/api, which serves its page, and cmd/worker, which
-- reconciles. Unused in staging and prod.
CREATE TABLE payment_fake_sessions (
    token          text PRIMARY KEY,
    payment_id     uuid        NOT NULL,
    amount         bigint      NOT NULL,
    callback_url   text        NOT NULL,
    status         text        NOT NULL CHECK (status IN ('created', 'paid', 'canceled', 'failed')),
    settle_at      timestamptz,
    verify_count   integer     NOT NULL DEFAULT 0,
    ref_number     text,
    card_masked    text,
    created_at     timestamptz NOT NULL,
    updated_at     timestamptz NOT NULL
);

-- Bank-transfer top-ups submitted by customers: the receipt files they
-- uploaded (billing_files has no account) and their top-ups (billing's
-- topups, decided by admins) with the transfer date and the
-- Idempotency-Key of createTopup.
CREATE TABLE customer_receipts (
    file_id     uuid PRIMARY KEY REFERENCES billing_files (id) ON DELETE CASCADE,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id),
    user_id     uuid        NOT NULL,
    created_at  timestamptz NOT NULL
);

CREATE INDEX customer_receipts_tenant_idx ON customer_receipts (tenant_id, created_at DESC);

CREATE TABLE customer_topups (
    topup_id         uuid PRIMARY KEY REFERENCES topups (id),
    tenant_id        uuid        NOT NULL REFERENCES tenants (id),
    user_id          uuid        NOT NULL,
    paid_at          timestamptz NOT NULL,
    idempotency_key  text        NOT NULL,
    request_hash     text        NOT NULL,
    created_at       timestamptz NOT NULL,
    CONSTRAINT customer_topups_idempotency_key UNIQUE (tenant_id, idempotency_key)
);

-- Billing's ledger accepts online top-ups (billing.KindTopupOnline):
-- ref payment:<id> is unique per account like the admin refs.
ALTER TABLE ledger_transactions DROP CONSTRAINT ledger_transactions_kind_check;
ALTER TABLE ledger_transactions ADD CONSTRAINT ledger_transactions_kind_check
    CHECK (kind IN ('topup', 'adjustment', 'hold', 'capture', 'release', 'refund', 'topup_online'));
CREATE UNIQUE INDEX ledger_transactions_online_ref_key ON ledger_transactions (tenant_id, kind, ref)
    WHERE kind = 'topup_online';

-- +goose Down
-- Fails once online top-ups were posted (the ledger is append-only).
DROP INDEX ledger_transactions_online_ref_key;
ALTER TABLE ledger_transactions DROP CONSTRAINT ledger_transactions_kind_check;
ALTER TABLE ledger_transactions ADD CONSTRAINT ledger_transactions_kind_check
    CHECK (kind IN ('topup', 'adjustment', 'hold', 'capture', 'release', 'refund'));
DROP TABLE customer_topups;
DROP TABLE customer_receipts;
DROP TABLE payment_fake_sessions;
DROP TABLE invoices;
DROP TABLE invoice_counters;
DROP TABLE payments;
