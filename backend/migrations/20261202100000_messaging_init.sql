-- +goose Up
-- Messaging core (owner: messaging). One message_requests row per API/panel
-- send; one messages row per recipient. Cross-module references (tenant,
-- line, template, api key, provider account, billing hold) are stored as
-- plain values: no cross-module foreign keys during the parallel phase.
-- Monthly partitioning of messages/message_events is planned (plan §7) and
-- left to a later migration once volumes justify it.

CREATE TABLE message_requests (
    id               uuid PRIMARY KEY,
    tenant_id        uuid        NOT NULL,
    api_key_id       uuid,
    live             boolean     NOT NULL,
    source           text        NOT NULL CHECK (source IN ('api', 'panel')),
    kind             text        NOT NULL CHECK (kind IN ('sms', 'p2p', 'otp')),
    traffic_class    text        NOT NULL CHECK (traffic_class IN ('otp', 'transactional', 'bulk')),
    line_id          uuid,
    line_number      text        NOT NULL,
    line_class       text        NOT NULL,
    body             text,
    template_id      uuid,
    template_parts   integer     NOT NULL DEFAULT 0,
    params           jsonb,
    send_at          timestamptz,
    client_ref       text,
    recipients_total integer     NOT NULL,
    rejected_total   integer     NOT NULL,
    hold_id          text,
    hold_amount      bigint      NOT NULL DEFAULT 0,
    flagged          boolean     NOT NULL DEFAULT false,
    idempotency_key  text,
    request_hash     text,
    response         jsonb,
    canceled_at      timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now()
);
-- Idempotency-Key of the Public API: unique per API key, stored atomically
-- with the request it created.
CREATE UNIQUE INDEX message_requests_idempotency
    ON message_requests (api_key_id, idempotency_key) WHERE idempotency_key IS NOT NULL;
CREATE INDEX message_requests_tenant ON message_requests (tenant_id, created_at DESC, id DESC);
CREATE INDEX message_requests_created ON message_requests (created_at DESC, id DESC);

CREATE TABLE messages (
    id                 uuid PRIMARY KEY,
    request_id         uuid        NOT NULL REFERENCES message_requests (id),
    tenant_id          uuid        NOT NULL,
    live               boolean     NOT NULL,
    seq                integer     NOT NULL,
    msisdn             text        NOT NULL,
    operator           smallint    NOT NULL,
    body               text,
    encoding           smallint    NOT NULL,
    parts              integer     NOT NULL,
    traffic_class      text        NOT NULL,
    line_number        text        NOT NULL,
    status             text        NOT NULL,
    status_at          timestamptz NOT NULL,
    not_before         timestamptz,
    account_id         uuid,
    tried_accounts     uuid[]      NOT NULL DEFAULT '{}',
    attempts           integer     NOT NULL DEFAULT 0,
    provider_batch_ref text,
    provider_ref       text,
    error_code         text,
    error_message      text,
    price_net          bigint      NOT NULL DEFAULT 0,
    price_vat          bigint      NOT NULL DEFAULT 0,
    price_levy         bigint      NOT NULL DEFAULT 0,
    cost               bigint      NOT NULL DEFAULT 0,
    price_list_id      text,
    hold_id            text,
    charge_state       text        NOT NULL
        CHECK (charge_state IN ('none', 'held', 'captured', 'released', 'refunded', 'uncollected')),
    submitted_at       timestamptz,
    final_at           timestamptz,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (request_id, seq)
);
CREATE INDEX messages_tenant ON messages (tenant_id, created_at DESC, id DESC);
CREATE INDEX messages_created ON messages (created_at DESC, id DESC);
CREATE INDEX messages_msisdn ON messages (msisdn, created_at DESC);
CREATE INDEX messages_open ON messages (status, status_at)
    WHERE status IN ('ACCEPTED', 'DEFERRED', 'QUEUED', 'SUBMITTING', 'AMBIGUOUS');
CREATE INDEX messages_batch ON messages (provider_batch_ref, msisdn) WHERE provider_batch_ref IS NOT NULL;
CREATE INDEX messages_provider_ref ON messages (account_id, provider_ref) WHERE provider_ref IS NOT NULL;

-- Timeline of every status change (admin message detail).
CREATE TABLE message_events (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    message_id  uuid        NOT NULL,
    from_status text,
    to_status   text        NOT NULL,
    source      text        NOT NULL,
    raw_code    text,
    detail      text,
    at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX message_events_message ON message_events (message_id, id);

-- Global blacklist (admin, operator lists). Applies to every traffic class
-- except OTP (see docs/handoff/messaging.md).
CREATE TABLE blacklist (
    msisdn     text PRIMARY KEY,
    reason     text,
    source     text        NOT NULL,
    created_by uuid,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Per-tenant opt-outs (لغو11 replies, admin). Apply to advertising lines.
CREATE TABLE optouts (
    tenant_id  uuid        NOT NULL,
    msisdn     text        NOT NULL,
    source     text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, msisdn)
);
CREATE INDEX optouts_msisdn ON optouts (msisdn);

CREATE TABLE content_rules (
    id         uuid PRIMARY KEY,
    name       text        NOT NULL,
    pattern    text        NOT NULL,
    match      text        NOT NULL CHECK (match IN ('keyword', 'regex')),
    action     text        NOT NULL CHECK (action IN ('block', 'review')),
    scope      text        NOT NULL CHECK (scope IN ('all', 'advertising')),
    enabled    boolean     NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Daily message counter per tenant (Tehran calendar day) for
-- Tenant.DailyMessageLimit. Live traffic only.
CREATE TABLE tenant_daily_usage (
    tenant_id uuid   NOT NULL,
    day       date   NOT NULL,
    messages  bigint NOT NULL,
    PRIMARY KEY (tenant_id, day)
);

-- Submit pacing per tenant for Tenant.MaxTPS: the next free send slot.
CREATE TABLE tenant_send_pacing (
    tenant_id uuid PRIMARY KEY,
    next_slot timestamptz NOT NULL
);

-- +goose Down
DROP TABLE tenant_send_pacing;
DROP TABLE tenant_daily_usage;
DROP TABLE content_rules;
DROP TABLE optouts;
DROP TABLE blacklist;
DROP TABLE message_events;
DROP TABLE messages;
DROP TABLE message_requests;
