-- +goose Up
-- Idempotency-Key of keyless sends (customer panel): unique per tenant
-- among requests without an API key. Panel keys embed the user
-- ("u:<user id>:<key>#<chunk>"), so they are per tenant and user. API key
-- sends keep message_requests_idempotency.
CREATE UNIQUE INDEX message_requests_panel_idempotency
    ON message_requests (tenant_id, idempotency_key) WHERE idempotency_key IS NOT NULL AND api_key_id IS NULL;

-- +goose Down
DROP INDEX message_requests_panel_idempotency;
