-- +goose Up
-- SMPP connector state (owner: smpp session, internal/providers/smpp).
-- account_id / message_id are provider_accounts.id / messages.id; no
-- cross-module foreign keys during the parallel phase (CLAUDE.md), and they
-- are text so the adapter never fails to persist an id it was given.

-- One row per recipient message the SMSC accepted at least in part.
CREATE TABLE smpp_messages (
    account_id      text        NOT NULL,
    message_id      text        NOT NULL,
    provider_ref    text        NOT NULL,              -- first acknowledged segment's SMSC id
    msisdn          text        NOT NULL,              -- canonical 989XXXXXXXXX
    segments        smallint    NOT NULL CHECK (segments BETWEEN 1 AND 255),
    reported_status text        NOT NULL,              -- last aggregate the sink accepted (or the submit status)
    submitted_at    timestamptz NOT NULL,
    PRIMARY KEY (account_id, message_id)
);
CREATE INDEX smpp_messages_submitted_at ON smpp_messages (submitted_at);

-- One row per planned segment (submit_sm) of an smpp_messages row.
CREATE TABLE smpp_segments (
    account_id      text        NOT NULL,
    message_id      text        NOT NULL,
    seq_no          smallint    NOT NULL CHECK (seq_no BETWEEN 1 AND 255),
    smsc_message_id text,                              -- NULL: never acknowledged
    status          text        NOT NULL,              -- latest status of this segment (providers.Status)
    raw_code        text        NOT NULL DEFAULT '',
    updated_at      timestamptz NOT NULL,
    PRIMARY KEY (account_id, message_id, seq_no),
    FOREIGN KEY (account_id, message_id) REFERENCES smpp_messages (account_id, message_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX smpp_segments_smsc_id ON smpp_segments (account_id, smsc_message_id)
    WHERE smsc_message_id IS NOT NULL;

-- Parts of concatenated MO messages until every part arrived.
CREATE TABLE smpp_mo_parts (
    account_id  text        NOT NULL,
    line        text        NOT NULL,
    source      text        NOT NULL,
    ref         integer     NOT NULL,
    total       smallint    NOT NULL,
    seq_no      smallint    NOT NULL,
    coding      smallint    NOT NULL,
    data        bytea       NOT NULL,
    received_at timestamptz NOT NULL,
    PRIMARY KEY (account_id, line, source, ref, total, seq_no)
);
CREATE INDEX smpp_mo_parts_received_at ON smpp_mo_parts (received_at);

-- Bind runtime state, written by cmd/smpp-gateway every few seconds and read
-- by cmd/api (api/admin/smpp.yaml).
CREATE TABLE smpp_bind_status (
    account_id    text        NOT NULL,
    role          text        NOT NULL CHECK (role IN ('trx', 'tx', 'rx')),
    bind_index    smallint    NOT NULL,
    instance      text        NOT NULL,
    state         text        NOT NULL CHECK (state IN ('connecting', 'bound', 'backoff', 'closed')),
    state_since   timestamptz NOT NULL,
    last_error    text        NOT NULL DEFAULT '',
    last_error_at timestamptz,
    smsc_system   text        NOT NULL DEFAULT '',
    window_size   integer     NOT NULL DEFAULT 0,
    in_flight     integer     NOT NULL DEFAULT 0,
    submitted     bigint      NOT NULL DEFAULT 0,
    accepted      bigint      NOT NULL DEFAULT 0,
    refused       bigint      NOT NULL DEFAULT 0,
    throttled     bigint      NOT NULL DEFAULT 0,
    no_response   bigint      NOT NULL DEFAULT 0,
    receipts      bigint      NOT NULL DEFAULT 0,
    mo            bigint      NOT NULL DEFAULT 0,
    binds         bigint      NOT NULL DEFAULT 0,
    bind_errors   bigint      NOT NULL DEFAULT 0,
    updated_at    timestamptz NOT NULL,
    PRIMARY KEY (account_id, role, bind_index)
);

-- Admin "rebind" requests, executed by the gateway holding the binds.
CREATE TABLE smpp_rebind_requests (
    account_id   text        PRIMARY KEY,
    requested_at timestamptz NOT NULL,
    requested_by text        NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE smpp_rebind_requests;
DROP TABLE smpp_bind_status;
DROP TABLE smpp_mo_parts;
DROP TABLE smpp_segments;
DROP TABLE smpp_messages;
