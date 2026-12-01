-- +goose Up
-- Append-only admin audit log (internal/audit). Rows are never updated or
-- deleted: a trigger rejects UPDATE and DELETE for every role, so even a
-- bug in application code cannot rewrite history. Retention (if ever
-- needed) is done by an operator dropping the trigger deliberately.
CREATE TABLE audit_logs (
    id          uuid PRIMARY KEY,
    actor_type  text        NOT NULL CHECK (actor_type IN ('admin', 'system', 'api_key')),
    actor_id    text,
    actor_name  text,
    action      text        NOT NULL,
    entity_type text        NOT NULL,
    entity_id   text,
    before      jsonb,
    after       jsonb,
    ip          text,
    request_id  text,
    created_at  timestamptz NOT NULL
);

CREATE INDEX audit_logs_created_idx ON audit_logs (created_at DESC, id DESC);
CREATE INDEX audit_logs_actor_idx ON audit_logs (actor_id, id DESC);
CREATE INDEX audit_logs_entity_idx ON audit_logs (entity_type, entity_id, id DESC);
CREATE INDEX audit_logs_action_idx ON audit_logs (action, id DESC);

-- +goose StatementBegin
CREATE FUNCTION audit_logs_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'audit_logs is append-only';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER audit_logs_no_update_delete
    BEFORE UPDATE OR DELETE ON audit_logs
    FOR EACH ROW EXECUTE FUNCTION audit_logs_append_only();

CREATE TRIGGER audit_logs_no_truncate
    BEFORE TRUNCATE ON audit_logs
    FOR EACH STATEMENT EXECUTE FUNCTION audit_logs_append_only();

-- +goose Down
DROP TABLE audit_logs;
DROP FUNCTION audit_logs_append_only();
