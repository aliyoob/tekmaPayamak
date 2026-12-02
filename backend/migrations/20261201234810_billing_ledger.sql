-- +goose Up
-- Double-entry ledger (internal/billing, billing.Ledger). Amounts are rial
-- (bigint). Sign convention: an entry's amount is positive when it credits
-- the account (for a tenant's wallet: money the tenant can use), negative
-- when it debits it; the entries of every transaction sum to zero
-- (deferred constraint trigger). Accounts:
--   wallet_available, wallet_held  the tenant's wallet (tenant_id set)
--   revenue, vat_payable, levy_payable  platform accounts fed by captures
--   cash          counter-account of approved top-ups (money received)
--   adjustments   counter-account of manual adjustments
-- wallets caches each tenant's balances and is the row locked (FOR UPDATE)
-- by every mutation, so concurrent postings for one tenant serialize.
CREATE TABLE wallets (
    tenant_id   uuid PRIMARY KEY,
    available   bigint      NOT NULL DEFAULT 0 CHECK (available >= 0),
    held        bigint      NOT NULL DEFAULT 0 CHECK (held >= 0),
    updated_at  timestamptz NOT NULL
);

CREATE TABLE ledger_transactions (
    id          uuid PRIMARY KEY,
    tenant_id   uuid        NOT NULL,
    kind        text        NOT NULL CHECK (kind IN ('topup', 'adjustment', 'hold', 'capture', 'release', 'refund')),
    ref         text,
    hold_id     uuid,
    memo        text,
    created_at  timestamptz NOT NULL
);

CREATE INDEX ledger_transactions_tenant_idx ON ledger_transactions (tenant_id, id DESC);
-- Top-up and adjustment refs (topup:<id>, adjustment:<id>) are unique.
CREATE UNIQUE INDEX ledger_transactions_admin_ref_key ON ledger_transactions (tenant_id, kind, ref)
    WHERE kind IN ('topup', 'adjustment');

CREATE TABLE ledger_entries (
    id              uuid PRIMARY KEY,
    transaction_id  uuid        NOT NULL REFERENCES ledger_transactions (id),
    tenant_id       uuid        NOT NULL,
    account         text        NOT NULL CHECK (account IN ('wallet_available', 'wallet_held', 'revenue', 'vat_payable',
                                                            'levy_payable', 'cash', 'adjustments')),
    amount          bigint      NOT NULL CHECK (amount <> 0),
    created_at      timestamptz NOT NULL
);

CREATE INDEX ledger_entries_tx_idx ON ledger_entries (transaction_id);
CREATE INDEX ledger_entries_wallet_idx ON ledger_entries (tenant_id, id DESC)
    WHERE account IN ('wallet_available', 'wallet_held');

-- Holds (reservations). ref is unique per tenant (HoldRequest.Ref).
CREATE TABLE holds (
    id          uuid PRIMARY KEY,
    tenant_id   uuid        NOT NULL,
    ref         text        NOT NULL,
    amount      bigint      NOT NULL CHECK (amount > 0),
    captured    bigint      NOT NULL DEFAULT 0 CHECK (captured >= 0),
    released    bigint      NOT NULL DEFAULT 0 CHECK (released >= 0),
    status      text        NOT NULL CHECK (status IN ('open', 'closed')),
    expires_at  timestamptz,
    created_at  timestamptz NOT NULL,
    closed_at   timestamptz,
    CONSTRAINT holds_ref_key UNIQUE (tenant_id, ref),
    CHECK (captured + released <= amount)
);

CREATE INDEX holds_tenant_idx ON holds (tenant_id, id DESC);
CREATE INDEX holds_expiry_idx ON holds (expires_at) WHERE status = 'open' AND expires_at IS NOT NULL;

-- Applied Capture / Release / ReleaseRemaining refs, unique per (hold, kind).
CREATE TABLE hold_operations (
    hold_id         uuid        NOT NULL REFERENCES holds (id),
    kind            text        NOT NULL CHECK (kind IN ('capture', 'release', 'release_remaining')),
    ref             text        NOT NULL,
    amount          bigint      NOT NULL,
    net             bigint      NOT NULL DEFAULT 0,
    vat             bigint      NOT NULL DEFAULT 0,
    levy            bigint      NOT NULL DEFAULT 0,
    transaction_id  uuid,
    created_at      timestamptz NOT NULL,
    PRIMARY KEY (hold_id, kind, ref)
);

-- Applied Refund refs, unique per tenant.
CREATE TABLE refunds (
    tenant_id       uuid        NOT NULL,
    ref             text        NOT NULL,
    net             bigint      NOT NULL,
    vat             bigint      NOT NULL,
    levy            bigint      NOT NULL,
    transaction_id  uuid        NOT NULL,
    created_at      timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, ref)
);

-- +goose StatementBegin
CREATE FUNCTION ledger_check_balanced() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    total bigint;
BEGIN
    SELECT coalesce(sum(amount), 0) INTO total FROM ledger_entries WHERE transaction_id = NEW.transaction_id;
    IF total <> 0 THEN
        RAISE EXCEPTION 'ledger transaction % is unbalanced by %', NEW.transaction_id, total;
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER ledger_entries_balanced
    AFTER INSERT ON ledger_entries
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION ledger_check_balanced();

-- +goose StatementBegin
CREATE FUNCTION ledger_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% is append-only', TG_TABLE_NAME;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER ledger_entries_append_only BEFORE UPDATE OR DELETE ON ledger_entries
    FOR EACH ROW EXECUTE FUNCTION ledger_append_only();
CREATE TRIGGER ledger_transactions_append_only BEFORE UPDATE OR DELETE ON ledger_transactions
    FOR EACH ROW EXECUTE FUNCTION ledger_append_only();

-- +goose Down
DROP TABLE refunds;
DROP TABLE hold_operations;
DROP TABLE holds;
DROP TABLE ledger_entries;
DROP TABLE ledger_transactions;
DROP TABLE wallets;
DROP FUNCTION ledger_append_only();
DROP FUNCTION ledger_check_balanced();
