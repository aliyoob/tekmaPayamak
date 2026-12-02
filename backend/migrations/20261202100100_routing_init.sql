-- +goose Up
-- Routing (owner: messaging session, module routing).

-- Admin-editable rules that reorder or restrict the provider accounts a
-- sender line already lists (lines.Line.ProviderAccountIDs). The first
-- enabled rule (lowest priority, then oldest) whose conditions all match
-- applies. A NULL condition matches anything.
CREATE TABLE routing_rules (
    id            uuid PRIMARY KEY,
    name          text        NOT NULL,
    priority      integer     NOT NULL,
    tenant_id     uuid,
    traffic_class text CHECK (traffic_class IN ('otp', 'transactional', 'bulk')),
    operator      smallint,
    line_number   text,
    account_ids   uuid[]      NOT NULL,
    exclusive     boolean     NOT NULL DEFAULT false,
    enabled       boolean     NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX routing_rules_priority ON routing_rules (priority, created_at);

-- Circuit breakers keyed by (account, error scope, subject): subject is the
-- sender line for sender_line, the template id for template, the submit
-- kind for capability and '' for account. Shared by every process; the
-- account-scope state is mirrored to provideraccounts via RecordCircuit.
CREATE TABLE routing_circuits (
    account_id uuid        NOT NULL,
    scope      text        NOT NULL,
    subject    text        NOT NULL DEFAULT '',
    state      text        NOT NULL CHECK (state IN ('closed', 'open', 'half_open')),
    open_until timestamptz,
    failures   integer     NOT NULL DEFAULT 0,
    reason     text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, scope, subject)
);

-- +goose Down
DROP TABLE routing_circuits;
DROP TABLE routing_rules;
