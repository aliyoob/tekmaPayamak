-- +goose Up
-- DLR polling schedule (owner: messaging session, module dlr). One row per
-- submitted (or AMBIGUOUS with a batch id) message of a pull provider;
-- deleted when the message reaches a final status.
CREATE TABLE dlr_polls (
    message_id   uuid PRIMARY KEY,
    account_id   uuid        NOT NULL,
    batch_ref    text        NOT NULL DEFAULT '',
    provider_ref text        NOT NULL DEFAULT '',
    msisdn       text        NOT NULL,
    submitted_at timestamptz NOT NULL,
    next_poll_at timestamptz NOT NULL,
    attempts     integer     NOT NULL DEFAULT 0,
    not_found    integer     NOT NULL DEFAULT 0,
    fast         boolean     NOT NULL DEFAULT false,
    -- push: the provider reports by EventSink (SMPP) or has no DLR at all;
    -- the row only expires the message after 72h, it is never polled.
    push         boolean     NOT NULL DEFAULT false
);
CREATE INDEX dlr_polls_due ON dlr_polls (account_id, next_poll_at);

-- +goose Down
DROP TABLE dlr_polls;
