-- +goose Up
-- Customer requests for a dedicated line or a service-class conversion
-- (owner: lines; docs/customer-panel-plan.md §4.2), followed up by staff
-- with the operator. checklist is [{"key": …, "done": bool}].
CREATE TABLE line_requests (
    id               uuid PRIMARY KEY,
    tenant_id        uuid        NOT NULL REFERENCES tenants (id),
    kind             text        NOT NULL CHECK (kind IN ('dedicated', 'service_conversion')),
    prefix           text        CHECK (prefix IN ('1000', '2000', '3000', '9000', '5000')),
    preferred_number text,
    line_id          uuid REFERENCES sender_lines (id),
    note             text,
    status           text        NOT NULL
        CHECK (status IN ('submitted', 'in_review', 'waiting_operator', 'approved', 'rejected', 'canceled')),
    admin_note       text,
    checklist        jsonb       NOT NULL DEFAULT '[]',
    created_by       uuid,
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    closed_at        timestamptz
);
-- One open request per tenant and kind.
CREATE UNIQUE INDEX line_requests_one_open ON line_requests (tenant_id, kind)
    WHERE status IN ('submitted', 'in_review', 'waiting_operator');
CREATE INDEX line_requests_tenant ON line_requests (tenant_id, created_at DESC, id DESC);
CREATE INDEX line_requests_queue ON line_requests (status, created_at DESC, id DESC);

-- +goose Down
DROP TABLE line_requests;
