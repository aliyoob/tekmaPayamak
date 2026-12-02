-- +goose Up
-- Public API call log (internal/tenant apilogs*.go), shown to customers in
-- the portal's developer section: one row per call authenticated with an API
-- key — method, path (phone numbers masked), status, duration, client IP and
-- the problem code of an error. Never request or response bodies. Kept 30
-- days (periodic cleanup). id is a UUIDv7, so id order is time order. No
-- foreign keys on purpose: this is a high-volume, retention-deleted log of
-- tenants and keys that are never deleted.
CREATE TABLE api_call_logs (
    id           uuid PRIMARY KEY,
    tenant_id    uuid        NOT NULL,
    api_key_id   uuid        NOT NULL,
    method       text        NOT NULL,
    path         text        NOT NULL,
    status       smallint    NOT NULL,
    error_code   text,
    duration_ms  integer     NOT NULL,
    ip           text,
    created_at   timestamptz NOT NULL
);
CREATE INDEX api_call_logs_tenant_idx ON api_call_logs (tenant_id, id DESC);
CREATE INDEX api_call_logs_key_idx ON api_call_logs (api_key_id, id DESC);
CREATE INDEX api_call_logs_created_idx ON api_call_logs (created_at);

-- +goose Down
DROP TABLE api_call_logs;
