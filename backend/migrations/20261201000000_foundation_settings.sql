-- +goose Up
-- System-wide settings editable from the admin panel (e.g. advertising
-- sending window, default limits). Owner: core (iam/tenant/billing session).
CREATE TABLE app_settings (
    key         text PRIMARY KEY,
    value       jsonb       NOT NULL,
    updated_by  uuid,
    updated_at  timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE app_settings;
