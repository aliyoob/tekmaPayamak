-- +goose Up
-- Sender-number inventory (internal/lines). tenant_id and
-- provider_account_ids refer to other modules' tables (no cross-module FKs
-- during the parallel phase).
CREATE TABLE sender_lines (
    id                    uuid PRIMARY KEY,
    number                text        NOT NULL,
    type                  text        NOT NULL CHECK (type IN ('sms', 'voice')),
    class                 text        NOT NULL CHECK (class IN ('advertising', 'service', 'otp')),
    status                text        NOT NULL CHECK (status IN ('active', 'inactive', 'expired')),
    tenant_id             uuid,
    shared                boolean     NOT NULL DEFAULT false,
    -- Collect MO to this number; only meaningful for sms lines.
    inbound               boolean     NOT NULL,
    -- Upstream accounts serving the number, in preference order.
    provider_account_ids  uuid[]      NOT NULL DEFAULT '{}',
    expires_at            timestamptz,
    note                  text,
    created_at            timestamptz NOT NULL,
    updated_at            timestamptz NOT NULL,
    CONSTRAINT sender_lines_number_key UNIQUE (number),
    CONSTRAINT sender_lines_assignment CHECK (NOT (shared AND tenant_id IS NOT NULL)),
    CONSTRAINT sender_lines_voice_inbound CHECK (type = 'sms' OR NOT inbound)
);

CREATE INDEX sender_lines_tenant_idx ON sender_lines (tenant_id) WHERE tenant_id IS NOT NULL;
CREATE INDEX sender_lines_accounts_idx ON sender_lines USING gin (provider_account_ids);

-- +goose Down
DROP TABLE sender_lines;
