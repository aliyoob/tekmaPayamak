-- +goose Up
-- Customer price lists with immutable, effective-dated versions; system-wide
-- VAT/levy rates; our purchase costs per provider account (internal/billing,
-- billing.Pricer). Items are JSON arrays of core.yaml PriceItem /
-- ProviderCostItem. provider_account_id refers to provideraccounts (no
-- cross-module FK during the parallel phase).
CREATE TABLE price_lists (
    id          uuid PRIMARY KEY,
    name        text        NOT NULL,
    is_default  boolean     NOT NULL DEFAULT false,
    created_by  uuid,
    created_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL,
    CONSTRAINT price_lists_name_key UNIQUE (name)
);

-- At most one default list (the service keeps exactly one once any exists).
CREATE UNIQUE INDEX price_lists_one_default ON price_lists ((true)) WHERE is_default;

CREATE TABLE price_list_versions (
    id              uuid PRIMARY KEY,
    price_list_id   uuid        NOT NULL REFERENCES price_lists (id),
    version         integer     NOT NULL CHECK (version >= 1),
    effective_from  timestamptz NOT NULL,
    items           jsonb       NOT NULL,
    note            text,
    created_by      uuid,
    created_at      timestamptz NOT NULL,
    CONSTRAINT price_list_versions_key UNIQUE (price_list_id, version)
);

CREATE INDEX price_list_versions_effective_idx ON price_list_versions (price_list_id, effective_from DESC, version DESC);

CREATE TABLE tax_rates (
    id                uuid PRIMARY KEY,
    effective_from    timestamptz NOT NULL,
    vat_basis_points  integer     NOT NULL CHECK (vat_basis_points BETWEEN 0 AND 10000),
    levy_per_part     bigint      NOT NULL CHECK (levy_per_part >= 0),
    note              text,
    created_by        uuid,
    created_at        timestamptz NOT NULL
);

CREATE INDEX tax_rates_effective_idx ON tax_rates (effective_from DESC, created_at DESC);

CREATE TABLE provider_costs (
    id                   uuid PRIMARY KEY,
    provider_account_id  uuid        NOT NULL,
    version              integer     NOT NULL CHECK (version >= 1),
    effective_from       timestamptz NOT NULL,
    items                jsonb       NOT NULL,
    note                 text,
    created_by           uuid,
    created_at           timestamptz NOT NULL,
    CONSTRAINT provider_costs_key UNIQUE (provider_account_id, version)
);

CREATE INDEX provider_costs_effective_idx ON provider_costs (provider_account_id, effective_from DESC, version DESC);

-- +goose Down
DROP TABLE provider_costs;
DROP TABLE tax_rates;
DROP TABLE price_list_versions;
DROP TABLE price_lists;
