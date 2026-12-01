-- +goose Up
-- Inbound (MO) messages (owner: messaging session, module inbound).
CREATE TABLE inbound_messages (
    id           uuid PRIMARY KEY,
    account_id   uuid        NOT NULL,
    line_number  text        NOT NULL,
    tenant_id    uuid,
    from_msisdn  text        NOT NULL,
    text         text        NOT NULL,
    received_at  timestamptz NOT NULL,
    provider_ref text        NOT NULL,
    keyword      text,
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (line_number, provider_ref)
);
CREATE INDEX inbound_messages_tenant ON inbound_messages (tenant_id, received_at DESC, id DESC);
CREATE INDEX inbound_messages_received ON inbound_messages (received_at DESC, id DESC);

-- Poll cursor per (account, line): the end of the last window whose rows
-- committed. The next window starts 2 minutes earlier (overlap).
CREATE TABLE inbound_cursors (
    account_id  uuid        NOT NULL,
    line_number text        NOT NULL,
    polled_to   timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, line_number)
);

-- +goose Down
DROP TABLE inbound_cursors;
DROP TABLE inbound_messages;
