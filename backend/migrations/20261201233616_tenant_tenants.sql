-- +goose Up
-- Tenants (customer organizations), KYC documents and Public API keys
-- (internal/tenant). price_list_id refers to billing's price_lists (no
-- cross-module FK during the parallel phase).
CREATE TABLE tenants (
    id                   uuid PRIMARY KEY,
    name                 text        NOT NULL,
    type                 text        NOT NULL CHECK (type IN ('individual', 'company')),
    national_id          text,
    contact_name         text,
    contact_mobile       text        NOT NULL,
    contact_email        text,
    status               text        NOT NULL DEFAULT 'pending_kyc'
                         CHECK (status IN ('pending_kyc', 'active', 'suspended', 'closed')),
    kyc_status           text        NOT NULL DEFAULT 'not_submitted'
                         CHECK (kyc_status IN ('not_submitted', 'pending', 'verified', 'rejected')),
    kyc_note             text,
    kyc_reviewed_at      timestamptz,
    kyc_reviewed_by      uuid,
    price_list_id        uuid,
    daily_message_limit  bigint CHECK (daily_message_limit > 0),
    max_tps              integer CHECK (max_tps > 0),
    refund_undelivered   boolean     NOT NULL DEFAULT false,
    note                 text,
    created_by           uuid,
    created_at           timestamptz NOT NULL,
    updated_at           timestamptz NOT NULL,
    -- Invariant (tenant.CheckStatusChange): active only while KYC is verified.
    CONSTRAINT tenants_active_requires_kyc CHECK (status <> 'active' OR kyc_status = 'verified')
);

CREATE UNIQUE INDEX tenants_national_id_key ON tenants (national_id) WHERE national_id IS NOT NULL;
CREATE INDEX tenants_status_idx ON tenants (status, id DESC);
CREATE INDEX tenants_kyc_status_idx ON tenants (kyc_status, id DESC);

-- KYC documents, stored in the database (bytea, at most 10 MiB each).
CREATE TABLE tenant_kyc_documents (
    id            uuid PRIMARY KEY,
    tenant_id     uuid        NOT NULL REFERENCES tenants (id),
    type          text        NOT NULL CHECK (type IN ('national_card', 'birth_certificate', 'official_gazette',
                                                       'company_registration', 'business_license', 'other')),
    file_name     text        NOT NULL,
    content_type  text        NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'application/pdf')),
    size          bigint      NOT NULL,
    sha256        text        NOT NULL,
    content       bytea       NOT NULL,
    note          text,
    uploaded_by   uuid        NOT NULL,
    created_at    timestamptz NOT NULL
);

CREATE INDEX tenant_kyc_documents_tenant_idx ON tenant_kyc_documents (tenant_id, id DESC);

-- Public API keys. prefix ("sk_live_<lookup>") identifies the key and is
-- unique; only the SHA-256 of the full key is stored.
CREATE TABLE api_keys (
    id            uuid PRIMARY KEY,
    tenant_id     uuid        NOT NULL REFERENCES tenants (id),
    name          text        NOT NULL,
    prefix        text        NOT NULL UNIQUE,
    secret_hash   text        NOT NULL,
    scopes        text[]      NOT NULL,
    allowed_ips   text[]      NOT NULL DEFAULT '{}',
    live          boolean     NOT NULL,
    last_used_at  timestamptz,
    expires_at    timestamptz,
    revoked_at    timestamptz,
    created_by    uuid,
    created_at    timestamptz NOT NULL,
    updated_at    timestamptz NOT NULL
);

CREATE INDEX api_keys_tenant_idx ON api_keys (tenant_id, id DESC);

-- +goose Down
DROP TABLE api_keys;
DROP TABLE tenant_kyc_documents;
DROP TABLE tenants;
