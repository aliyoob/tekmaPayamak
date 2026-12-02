-- +goose Up
-- Customer portal actions are audited with actor_type 'customer' (a portal
-- user acting in one account), and every entry may name the customer
-- account it concerns (tenant_id), which the portal's account activity log
-- lists. Adding a column and swapping a CHECK does not rewrite rows, so the
-- append-only trigger is untouched.
ALTER TABLE audit_logs DROP CONSTRAINT audit_logs_actor_type_check;
ALTER TABLE audit_logs ADD CONSTRAINT audit_logs_actor_type_check
    CHECK (actor_type IN ('admin', 'system', 'api_key', 'customer'));
ALTER TABLE audit_logs ADD COLUMN tenant_id uuid;
CREATE INDEX audit_logs_tenant_idx ON audit_logs (tenant_id, id DESC) WHERE tenant_id IS NOT NULL;

-- +goose Down
DROP INDEX audit_logs_tenant_idx;
ALTER TABLE audit_logs DROP COLUMN tenant_id;
ALTER TABLE audit_logs DROP CONSTRAINT audit_logs_actor_type_check;
ALTER TABLE audit_logs ADD CONSTRAINT audit_logs_actor_type_check
    CHECK (actor_type IN ('admin', 'system', 'api_key'));
