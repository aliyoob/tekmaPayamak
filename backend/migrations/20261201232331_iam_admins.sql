-- +goose Up
-- Admin users, credentials, login challenges and sessions (internal/iam).
-- Roles are a fixed set defined in code (iam.RolePermissions), stored as a
-- text array on the user.
CREATE TABLE admin_users (
    id                        uuid PRIMARY KEY,
    name                      text        NOT NULL,
    email                     text        NOT NULL,
    mobile                    text,
    roles                     text[]      NOT NULL,
    status                    text        NOT NULL DEFAULT 'active'
                              CHECK (status IN ('active', 'disabled', 'locked')),
    password_hash             text        NOT NULL,
    -- Set while the current password is a temporary one (createAdmin,
    -- resetAdminPassword, CLI); cleared by a successful password change.
    must_change_password      boolean     NOT NULL DEFAULT false,
    temp_password_expires_at  timestamptz,
    -- TOTP secret encrypted with platform/secretbox (aad admin_users:<id>:totp);
    -- NULL = not enrolled (enroll at next login).
    totp_secret_enc           text,
    totp_enrolled_at          timestamptz,
    -- Last accepted TOTP time step, to refuse replays of the same code.
    totp_last_step            bigint      NOT NULL DEFAULT 0,
    failed_logins             integer     NOT NULL DEFAULT 0,
    locked_until              timestamptz,
    last_login_at             timestamptz,
    created_by                uuid,
    created_at                timestamptz NOT NULL,
    updated_at                timestamptz NOT NULL,
    CHECK (cardinality(roles) >= 1)
);

CREATE UNIQUE INDEX admin_users_email_key ON admin_users (lower(email));
CREATE UNIQUE INDEX admin_users_mobile_key ON admin_users (mobile) WHERE mobile IS NOT NULL;

-- Who issued a working credential for whom: the creator (createAdmin) and
-- every admin who reset the password (resetAdminPassword). Four-eyes rule:
-- an admin never approves a request of someone listed as issuer of their
-- own account.
CREATE TABLE admin_credential_issuers (
    admin_id   uuid        NOT NULL REFERENCES admin_users (id),
    issuer_id  uuid        NOT NULL REFERENCES admin_users (id),
    kind       text        NOT NULL CHECK (kind IN ('create', 'reset')),
    issued_at  timestamptz NOT NULL
);

CREATE INDEX admin_credential_issuers_idx ON admin_credential_issuers (admin_id, issuer_id);

-- Previous password hashes (for password_reused).
CREATE TABLE admin_password_history (
    admin_id      uuid        NOT NULL REFERENCES admin_users (id),
    password_hash text        NOT NULL,
    created_at    timestamptz NOT NULL
);

CREATE INDEX admin_password_history_idx ON admin_password_history (admin_id, created_at DESC);

-- Step-1 login challenges (password accepted, TOTP pending). id is the
-- SHA-256 (hex) of the opaque challengeId handed to the client.
CREATE TABLE admin_login_challenges (
    id                  text PRIMARY KEY,
    admin_id            uuid        NOT NULL REFERENCES admin_users (id),
    next                text        NOT NULL CHECK (next IN ('totp_verify', 'totp_enroll')),
    pending_secret_enc  text,
    temp_password       boolean     NOT NULL,
    attempts            integer     NOT NULL DEFAULT 0,
    ip                  text,
    created_at          timestamptz NOT NULL,
    expires_at          timestamptz NOT NULL,
    consumed_at         timestamptz
);

CREATE INDEX admin_login_challenges_admin_idx ON admin_login_challenges (admin_id);
CREATE INDEX admin_login_challenges_expires_idx ON admin_login_challenges (expires_at);

-- Sessions. token_hash is the SHA-256 (hex) of the cookie value.
CREATE TABLE admin_sessions (
    id                    uuid PRIMARY KEY,
    token_hash            text        NOT NULL UNIQUE,
    admin_id              uuid        NOT NULL REFERENCES admin_users (id),
    csrf_token            text        NOT NULL,
    must_change_password  boolean     NOT NULL,
    ip                    text,
    user_agent            text,
    created_at            timestamptz NOT NULL,
    last_seen_at          timestamptz NOT NULL,
    expires_at            timestamptz NOT NULL,
    revoked_at            timestamptz
);

CREATE INDEX admin_sessions_admin_idx ON admin_sessions (admin_id) WHERE revoked_at IS NULL;
CREATE INDEX admin_sessions_expires_idx ON admin_sessions (expires_at);

-- +goose Down
DROP TABLE admin_sessions;
DROP TABLE admin_login_challenges;
DROP TABLE admin_password_history;
DROP TABLE admin_credential_issuers;
DROP TABLE admin_users;
