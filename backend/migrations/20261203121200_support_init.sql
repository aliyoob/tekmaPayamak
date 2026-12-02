-- +goose Up
-- Customer support tickets (owner: support; docs/customer-panel-plan.md §6).
-- number is the human-friendly ticket number shown to customers and staff.
CREATE SEQUENCE support_ticket_number START WITH 1001;

CREATE TABLE support_tickets (
    id              uuid PRIMARY KEY,
    number          bigint      NOT NULL DEFAULT nextval('support_ticket_number') UNIQUE,
    tenant_id       uuid        NOT NULL REFERENCES tenants (id),
    subject         text        NOT NULL,
    category        text        NOT NULL CHECK (category IN ('technical', 'billing', 'kyc', 'lines', 'other')),
    status          text        NOT NULL CHECK (status IN ('open', 'answered', 'closed')),
    -- The customer user who opened it (notified of answers).
    created_by      uuid,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    last_message_at timestamptz NOT NULL,
    closed_at       timestamptz
);
ALTER SEQUENCE support_ticket_number OWNED BY support_tickets.number;
CREATE INDEX support_tickets_tenant ON support_tickets (tenant_id, last_message_at DESC, id DESC);
CREATE INDEX support_tickets_queue ON support_tickets (status, last_message_at DESC, id DESC);

-- author_id is a customer user (author customer) or an admin (staff).
CREATE TABLE support_messages (
    id          uuid PRIMARY KEY,
    ticket_id   uuid        NOT NULL REFERENCES support_tickets (id),
    author      text        NOT NULL CHECK (author IN ('customer', 'staff')),
    author_id   uuid,
    author_name text        NOT NULL,
    body        text        NOT NULL,
    created_at  timestamptz NOT NULL
);
CREATE INDEX support_messages_ticket ON support_messages (ticket_id, created_at, id);

-- Attachments are uploaded first and attached to a message within 24h
-- (unattached ones are deleted by support.attachment_cleanup). tenant_id is
-- the uploading customer account (NULL for staff uploads).
CREATE TABLE support_attachments (
    id           uuid PRIMARY KEY,
    tenant_id    uuid REFERENCES tenants (id),
    message_id   uuid REFERENCES support_messages (id),
    uploaded_by  text        NOT NULL CHECK (uploaded_by IN ('customer', 'staff')),
    uploader_id  uuid,
    file_name    text        NOT NULL,
    content_type text        NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'application/pdf')),
    size         bigint      NOT NULL,
    data         bytea       NOT NULL,
    created_at   timestamptz NOT NULL
);
CREATE INDEX support_attachments_message ON support_attachments (message_id) WHERE message_id IS NOT NULL;
CREATE INDEX support_attachments_unattached ON support_attachments (created_at) WHERE message_id IS NULL;

-- +goose Down
DROP TABLE support_attachments;
DROP TABLE support_messages;
DROP TABLE support_tickets;
