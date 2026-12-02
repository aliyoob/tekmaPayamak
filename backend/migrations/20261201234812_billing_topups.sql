-- +goose Up
-- Manual top-ups and adjustments (two-step, four-eyes), their receipt
-- files (bytea, at most 10 MiB), and Admin API idempotency keys for
-- createTopup / createAdjustment (internal/billing).
CREATE TABLE billing_files (
    id            uuid PRIMARY KEY,
    file_name     text        NOT NULL,
    content_type  text        NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'application/pdf')),
    size          bigint      NOT NULL,
    sha256        text        NOT NULL,
    content       bytea       NOT NULL,
    uploaded_by   uuid        NOT NULL,
    created_at    timestamptz NOT NULL,
    -- Set when a top-up references the file; unattached files are deleted
    -- after 24h.
    attached_at   timestamptz
);

CREATE INDEX billing_files_unattached_idx ON billing_files (created_at) WHERE attached_at IS NULL;

CREATE TABLE topups (
    id                     uuid PRIMARY KEY,
    tenant_id              uuid        NOT NULL,
    amount                 bigint      NOT NULL CHECK (amount > 0),
    method                 text        NOT NULL CHECK (method IN ('bank_transfer', 'pos', 'cash', 'other')),
    reference              text,
    receipt_file_id        uuid REFERENCES billing_files (id),
    note                   text,
    status                 text        NOT NULL CHECK (status IN ('pending', 'approved', 'rejected')),
    created_by             uuid        NOT NULL,
    decided_by             uuid,
    decided_at             timestamptz,
    decision_note          text,
    ledger_transaction_id  uuid,
    created_at             timestamptz NOT NULL
);

CREATE INDEX topups_tenant_idx ON topups (tenant_id, id DESC);
CREATE INDEX topups_status_idx ON topups (status, id DESC);
-- A bank tracking number is used once per method among live top-ups.
CREATE UNIQUE INDEX topups_reference_key ON topups (method, reference)
    WHERE status IN ('pending', 'approved') AND reference IS NOT NULL;

CREATE TABLE adjustments (
    id                     uuid PRIMARY KEY,
    tenant_id              uuid        NOT NULL,
    amount                 bigint      NOT NULL CHECK (amount <> 0),
    reason                 text        NOT NULL,
    status                 text        NOT NULL CHECK (status IN ('pending', 'approved', 'rejected')),
    created_by             uuid        NOT NULL,
    decided_by             uuid,
    decided_at             timestamptz,
    decision_note          text,
    ledger_transaction_id  uuid,
    created_at             timestamptz NOT NULL
);

CREATE INDEX adjustments_tenant_idx ON adjustments (tenant_id, id DESC);
CREATE INDEX adjustments_status_idx ON adjustments (status, id DESC);

-- Idempotency-Key of money-creating admin operations: same admin, same
-- operation, same key within 24h → the stored response.
CREATE TABLE admin_idempotency_keys (
    admin_id      uuid        NOT NULL,
    operation     text        NOT NULL,
    key           text        NOT NULL,
    request_hash  text        NOT NULL,
    response      jsonb,
    created_at    timestamptz NOT NULL,
    PRIMARY KEY (admin_id, operation, key)
);

-- +goose Down
DROP TABLE admin_idempotency_keys;
DROP TABLE adjustments;
DROP TABLE topups;
DROP TABLE billing_files;
