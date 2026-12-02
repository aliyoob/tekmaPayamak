-- +goose Up
-- Customer portal users (internal/customers, docs/customer-panel-plan.md §5):
-- people who log in to the portal with their mobile, their memberships in
-- customer accounts (tenants) with a role, invitations, sessions, the TOTP
-- step of a login and email verification links. Separate from admin users
-- (internal/iam): own tables, cookie and permissions.

-- mobile is canonical 989XXXXXXXXX and the login identifier. password_hash is
-- argon2id (PHC string). totp_secret_enc / totp_pending_secret_enc are
-- platform/secretbox ciphertexts (AAD "customer_users:<id>:totp" /
-- ":totp_pending"). failed_logins counts consecutive failed credential checks
-- (password, TOTP code, current password); 5 lock the user until
-- locked_until.
CREATE TABLE customer_users (
    id                       uuid PRIMARY KEY,
    mobile                   text        NOT NULL,
    name                     text        NOT NULL,
    email                    text,
    email_verified_at        timestamptz,
    password_hash            text        NOT NULL,
    totp_secret_enc          text,
    totp_pending_secret_enc  text,
    totp_last_step           bigint      NOT NULL DEFAULT 0,
    totp_enabled_at          timestamptz,
    failed_logins            integer     NOT NULL DEFAULT 0,
    locked_until             timestamptz,
    last_login_at            timestamptz,
    created_at               timestamptz NOT NULL,
    updated_at               timestamptz NOT NULL,
    CONSTRAINT customer_users_mobile_key UNIQUE (mobile),
    CONSTRAINT customer_users_email_verified CHECK (email_verified_at IS NULL OR email IS NOT NULL)
);

-- A user's role in one account. Exactly one owner per account (unique
-- partial index; signup creates it, nobody becomes owner later).
CREATE TABLE customer_memberships (
    tenant_id   uuid        NOT NULL REFERENCES tenants (id),
    user_id     uuid        NOT NULL REFERENCES customer_users (id),
    role        text        NOT NULL CHECK (role IN ('owner', 'admin', 'finance', 'sender', 'developer', 'viewer')),
    invited_by  uuid REFERENCES customer_users (id),
    created_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, user_id)
);
CREATE UNIQUE INDEX customer_memberships_one_owner ON customer_memberships (tenant_id) WHERE role = 'owner';
CREATE INDEX customer_memberships_user_idx ON customer_memberships (user_id);

-- Invitations by mobile, valid 7 days. A pending invitation whose
-- expires_at passed is 'expired' in effect; it is marked so when the same
-- mobile is invited again (one pending invitation per account and mobile).
CREATE TABLE customer_invitations (
    id          uuid PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id),
    mobile      text        NOT NULL,
    role        text        NOT NULL CHECK (role IN ('admin', 'finance', 'sender', 'developer', 'viewer')),
    status      text        NOT NULL CHECK (status IN ('pending', 'accepted', 'declined', 'revoked', 'expired')),
    invited_by  uuid        NOT NULL REFERENCES customer_users (id),
    created_at  timestamptz NOT NULL,
    expires_at  timestamptz NOT NULL,
    decided_at  timestamptz,
    decided_by  uuid REFERENCES customer_users (id)
);
CREATE UNIQUE INDEX customer_invitations_pending_key ON customer_invitations (tenant_id, mobile) WHERE status = 'pending';
CREATE INDEX customer_invitations_mobile_idx ON customer_invitations (mobile, id DESC) WHERE status = 'pending';
CREATE INDEX customer_invitations_tenant_idx ON customer_invitations (tenant_id, id DESC);

-- Sessions: only the SHA-256 of the cookie token is stored. tenant_id is the
-- active account (NULL when the user belongs to none). The idle timeout is
-- 7 days for remember sessions and 12 hours otherwise, counted from
-- last_seen_at; expires_at is the absolute end.
CREATE TABLE customer_sessions (
    id            uuid PRIMARY KEY,
    token_hash    text        NOT NULL,
    user_id       uuid        NOT NULL REFERENCES customer_users (id),
    tenant_id     uuid REFERENCES tenants (id),
    csrf_token    text        NOT NULL,
    remember      boolean     NOT NULL,
    ip            text,
    user_agent    text,
    created_at    timestamptz NOT NULL,
    last_seen_at  timestamptz NOT NULL,
    expires_at    timestamptz NOT NULL,
    revoked_at    timestamptz,
    CONSTRAINT customer_sessions_token_key UNIQUE (token_hash)
);
CREATE INDEX customer_sessions_user_idx ON customer_sessions (user_id, id DESC) WHERE revoked_at IS NULL;

-- The second step of a login with two-step verification on (5 minutes, 5
-- wrong codes). id is a random UUID given to the client.
CREATE TABLE customer_login_challenges (
    id           uuid PRIMARY KEY,
    user_id      uuid        NOT NULL REFERENCES customer_users (id),
    remember     boolean     NOT NULL,
    method       text        NOT NULL CHECK (method IN ('password', 'otp')),
    attempts     integer     NOT NULL DEFAULT 0,
    ip           text,
    created_at   timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL,
    consumed_at  timestamptz
);
CREATE INDEX customer_login_challenges_expiry_idx ON customer_login_challenges (expires_at);

-- Email verification links (token SHA-256 only), valid 24 hours, for the
-- address the user had when the link was made.
CREATE TABLE customer_email_tokens (
    token_hash  text PRIMARY KEY,
    user_id     uuid        NOT NULL REFERENCES customer_users (id),
    email       text        NOT NULL,
    created_at  timestamptz NOT NULL,
    expires_at  timestamptz NOT NULL,
    used_at     timestamptz
);
CREATE INDEX customer_email_tokens_user_idx ON customer_email_tokens (user_id, created_at DESC);

-- +goose Down
DROP TABLE customer_email_tokens;
DROP TABLE customer_login_challenges;
DROP TABLE customer_sessions;
DROP TABLE customer_invitations;
DROP TABLE customer_memberships;
DROP TABLE customer_users;
