-- +goose Up
-- System messages (internal/notify): one-time SMS codes, in-panel
-- notifications of the customer portal with their SMS/email deliveries,
-- notification preferences, the low-balance alert cooldown and, in dev/test
-- only, the outbox of every system SMS/email. User ids are customer_users
-- ids stored as plain UUIDs (customers is another module).

-- One-time codes: 5 digits, 2 minutes, 5 wrong attempts. code_hash is
-- SHA-256 of (id, purpose, code); codes are never stored or logged in clear.
-- sent = false: a challenge for an unknown mobile that was never sent and
-- never verifies (no enumeration). Rows count against the hourly limits
-- (per mobile, per IP) and are deleted after a day.
CREATE TABLE notify_otp_challenges (
    id           uuid PRIMARY KEY,
    purpose      text        NOT NULL CHECK (purpose IN ('signup', 'login', 'reset', 'commitment')),
    msisdn       text        NOT NULL,
    ip           text,
    code_hash    text        NOT NULL,
    sent         boolean     NOT NULL,
    attempts     integer     NOT NULL DEFAULT 0,
    created_at   timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL,
    consumed_at  timestamptz
);
CREATE INDEX notify_otp_challenges_msisdn_idx ON notify_otp_challenges (msisdn, created_at DESC);
CREATE INDEX notify_otp_challenges_ip_idx ON notify_otp_challenges (ip, created_at DESC) WHERE ip IS NOT NULL;
CREATE INDEX notify_otp_challenges_created_idx ON notify_otp_challenges (created_at);

-- In-panel notifications of an account. user_id set: for that member only;
-- NULL: for every member whose role grants the audience permission
-- (customers.Permission). Read state is per user.
CREATE TABLE notifications (
    id          uuid PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id),
    user_id     uuid,
    audience    text,
    kind        text        NOT NULL,
    title       text        NOT NULL,
    body        text,
    link        text,
    created_at  timestamptz NOT NULL,
    CONSTRAINT notifications_addressed CHECK (user_id IS NOT NULL OR audience IS NOT NULL)
);
CREATE INDEX notifications_tenant_idx ON notifications (tenant_id, id DESC);

CREATE TABLE notification_reads (
    notification_id  uuid        NOT NULL REFERENCES notifications (id) ON DELETE CASCADE,
    user_id          uuid        NOT NULL,
    read_at          timestamptz NOT NULL,
    PRIMARY KEY (notification_id, user_id)
);
CREATE INDEX notification_reads_user_idx ON notification_reads (user_id);

-- A member's channel choices in one account (absent = the defaults).
-- channels: {"<group>": {"sms": bool, "email": bool}} for the groups
-- lowBalance, kyc, templates, webhooks, tickets, loginAlert.
CREATE TABLE notification_preferences (
    user_id                uuid        NOT NULL,
    tenant_id              uuid        NOT NULL REFERENCES tenants (id),
    channels               jsonb       NOT NULL,
    low_balance_threshold  bigint      NOT NULL CHECK (low_balance_threshold >= 0),
    updated_at             timestamptz NOT NULL,
    PRIMARY KEY (user_id, tenant_id)
);

-- One SMS or email to send (River job notify.deliver). tenant_id/user_id
-- are NULL for system messages addressed to a bare mobile (an invitation).
-- Email has no transport yet: outside dev/test it is recorded as 'skipped'.
CREATE TABLE notify_deliveries (
    id               uuid PRIMARY KEY,
    notification_id  uuid REFERENCES notifications (id) ON DELETE SET NULL,
    tenant_id        uuid,
    user_id          uuid,
    channel          text        NOT NULL CHECK (channel IN ('sms', 'email')),
    recipient        text        NOT NULL,
    subject          text,
    body             text        NOT NULL,
    status           text        NOT NULL CHECK (status IN ('pending', 'sent', 'failed', 'skipped')),
    attempts         integer     NOT NULL DEFAULT 0,
    error            text,
    created_at       timestamptz NOT NULL,
    sent_at          timestamptz
);
CREATE INDEX notify_deliveries_created_idx ON notify_deliveries (created_at);

-- Dev/test only: every system SMS and email a process would send, so codes
-- and links can be read without a phone (GET /portal/v1/_dev/outbox).
CREATE TABLE notify_dev_outbox (
    id          uuid PRIMARY KEY,
    channel     text        NOT NULL CHECK (channel IN ('sms', 'email')),
    recipient   text        NOT NULL,
    subject     text,
    body        text        NOT NULL,
    created_at  timestamptz NOT NULL
);
CREATE INDEX notify_dev_outbox_recipient_idx ON notify_dev_outbox (recipient, id DESC);

-- Last low-balance alert of an account (at most one a day).
CREATE TABLE notify_low_balance_alerts (
    tenant_id   uuid PRIMARY KEY REFERENCES tenants (id),
    alerted_at  timestamptz NOT NULL
);

-- +goose Down
DROP TABLE notify_low_balance_alerts;
DROP TABLE notify_dev_outbox;
DROP TABLE notify_deliveries;
DROP TABLE notification_preferences;
DROP TABLE notification_reads;
DROP TABLE notifications;
DROP TABLE notify_otp_challenges;
