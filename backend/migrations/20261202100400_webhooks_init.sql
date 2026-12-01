-- +goose Up
-- Outbound customer webhooks (Standard Webhooks). Owner: messaging session
-- (internal/webhooks). tenant_id references core's tenants by UUID only: no
-- cross-module foreign keys during the parallel phase.

-- One customer endpoint. secret_enc is the platform/secretbox ciphertext of
-- the "whsec_…" signing secret (AAD "webhook_endpoint:" || id); the plaintext
-- is shown only on create and rotate.
CREATE TABLE webhook_endpoints (
    id          uuid PRIMARY KEY,
    tenant_id   uuid        NOT NULL,
    url         text        NOT NULL,
    secret_enc  text        NOT NULL,
    events      text[]      NOT NULL,
    description text,
    enabled     boolean     NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX webhook_endpoints_tenant ON webhook_endpoints (tenant_id, created_at DESC, id DESC);

-- One attempt series of one event to one endpoint. A replay creates a new
-- row with the same event_id (the webhook-id header), so receivers dedupe.
CREATE TABLE webhook_deliveries (
    id               uuid PRIMARY KEY,
    endpoint_id      uuid        NOT NULL REFERENCES webhook_endpoints (id) ON DELETE CASCADE,
    tenant_id        uuid        NOT NULL,
    event_id         text        NOT NULL,
    event_type       text        NOT NULL,
    payload          jsonb       NOT NULL,
    status           text        NOT NULL CHECK (status IN ('pending', 'succeeded', 'failed')),
    attempts         integer     NOT NULL DEFAULT 0,
    last_status_code integer,
    last_error       text,
    next_attempt_at  timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    delivered_at     timestamptz
);
CREATE INDEX webhook_deliveries_endpoint ON webhook_deliveries (endpoint_id, created_at DESC, id DESC);
CREATE INDEX webhook_deliveries_tenant ON webhook_deliveries (tenant_id, created_at DESC, id DESC);
CREATE INDEX webhook_deliveries_status ON webhook_deliveries (status, next_attempt_at);

-- +goose Down
DROP TABLE webhook_deliveries;
DROP TABLE webhook_endpoints;
