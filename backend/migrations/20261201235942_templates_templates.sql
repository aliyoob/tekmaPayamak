-- +goose Up
-- Message templates (OTP patterns) with review and per-provider-account
-- template ids (internal/templates). tenant_id and provider_account_id
-- refer to other modules (no cross-module FKs during the parallel phase).
CREATE TABLE templates (
    id             uuid PRIMARY KEY,
    tenant_id      uuid        NOT NULL,
    kind           text        NOT NULL CHECK (kind IN ('otp', 'text')),
    title          text,
    body           text        NOT NULL,
    param_count    integer     NOT NULL CHECK (param_count >= 0),
    status         text        NOT NULL CHECK (status IN ('pending', 'approved', 'rejected')),
    reject_reason  text,
    reviewed_by    uuid,
    reviewed_at    timestamptz,
    created_by     uuid,
    created_at     timestamptz NOT NULL,
    updated_at     timestamptz NOT NULL
);

CREATE INDEX templates_tenant_idx ON templates (tenant_id, id DESC);
CREATE INDEX templates_status_idx ON templates (status, id DESC);

CREATE TABLE template_provider_refs (
    template_id          uuid        NOT NULL REFERENCES templates (id),
    provider_account_id  uuid        NOT NULL,
    external_id          text        NOT NULL,
    updated_at           timestamptz NOT NULL,
    PRIMARY KEY (template_id, provider_account_id)
);

-- +goose Down
DROP TABLE template_provider_refs;
DROP TABLE templates;
