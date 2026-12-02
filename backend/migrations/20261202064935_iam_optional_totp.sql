-- +goose Up
-- Two-step verification (TOTP) is optional per admin. An admin turns it on
-- from their account: /auth/totp/setup stores a pending secret here
-- (encrypted with platform/secretbox, aad admin_users:<id>:totp_pending)
-- until /auth/totp/confirm accepts a code from it and moves it to
-- totp_secret_enc. The settings key require_admin_totp makes it mandatory.
ALTER TABLE admin_users ADD COLUMN totp_pending_secret_enc text;

-- +goose Down
ALTER TABLE admin_users DROP COLUMN totp_pending_secret_enc;
