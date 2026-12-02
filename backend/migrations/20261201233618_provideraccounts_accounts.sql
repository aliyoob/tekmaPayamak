-- +goose Up
-- Upstream provider accounts (internal/provideraccounts). config is the
-- core.yaml ProviderConfig object exactly as the admin sent it (with
-- "kind"); the secret is encrypted with platform/secretbox
-- (aad provider_accounts:<id>). config_version/config_updated_at change only
-- with config, secret or status (providers.Account.Version); runtime state
-- (circuit, balance, check) never touches them.
CREATE TABLE provider_accounts (
    id                    uuid PRIMARY KEY,
    kind                  text        NOT NULL,
    name                  text        NOT NULL,
    status                text        NOT NULL CHECK (status IN ('active', 'disabled')),
    config                jsonb       NOT NULL,
    secret_enc            text,
    max_qps               integer CHECK (max_qps > 0),
    max_concurrency       integer CHECK (max_concurrency > 0),
    config_version        bigint      NOT NULL DEFAULT 1,
    config_updated_at     timestamptz NOT NULL,
    circuit               text CHECK (circuit IN ('closed', 'open', 'half_open')),
    circuit_changed_at    timestamptz,
    last_balance          bigint,
    last_balance_at       timestamptz,
    last_check_at         timestamptz,
    last_check_ok         boolean,
    last_check_error      text,
    last_check_egress_ip  text,
    created_at            timestamptz NOT NULL,
    updated_at            timestamptz NOT NULL,
    CONSTRAINT provider_accounts_name_key UNIQUE (name)
);

-- Upstream credit readings (balance chart, daily reconciliation).
CREATE TABLE provider_balance_snapshots (
    id                   uuid PRIMARY KEY,
    provider_account_id  uuid        NOT NULL REFERENCES provider_accounts (id),
    balance              bigint      NOT NULL,
    taken_at             timestamptz NOT NULL
);

CREATE INDEX provider_balance_snapshots_idx ON provider_balance_snapshots (provider_account_id, taken_at DESC, id DESC);

-- +goose Down
DROP TABLE provider_balance_snapshots;
DROP TABLE provider_accounts;
