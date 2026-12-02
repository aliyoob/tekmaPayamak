-- +goose Up
-- Customer phone book (owner: contacts; docs/customer-panel-plan.md §6).
-- A contact is unique per tenant and canonical mobile (989XXXXXXXXX).
-- fields holds the values of the tenant's custom fields (contact_fields
-- keys → text).
CREATE TABLE contacts (
    id         uuid PRIMARY KEY,
    tenant_id  uuid        NOT NULL REFERENCES tenants (id),
    msisdn     text        NOT NULL,
    name       text,
    fields     jsonb       NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CONSTRAINT contacts_tenant_msisdn UNIQUE (tenant_id, msisdn)
);
CREATE INDEX contacts_tenant_created ON contacts (tenant_id, created_at DESC, id DESC);

-- Groups: names unique per tenant, case-insensitively.
CREATE TABLE contact_groups (
    id         uuid PRIMARY KEY,
    tenant_id  uuid        NOT NULL REFERENCES tenants (id),
    name       text        NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);
CREATE UNIQUE INDEX contact_groups_tenant_name ON contact_groups (tenant_id, lower(name));

-- Memberships go with their group or contact.
CREATE TABLE contact_group_members (
    group_id   uuid        NOT NULL REFERENCES contact_groups (id) ON DELETE CASCADE,
    contact_id uuid        NOT NULL REFERENCES contacts (id) ON DELETE CASCADE,
    added_at   timestamptz NOT NULL,
    PRIMARY KEY (group_id, contact_id)
);
CREATE INDEX contact_group_members_contact ON contact_group_members (contact_id);

-- Custom field definitions (at most 20 per tenant, enforced by the
-- service), usable as {key} placeholders in message bodies.
CREATE TABLE contact_fields (
    tenant_id uuid    NOT NULL REFERENCES tenants (id),
    key       text    NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{0,29}$'),
    label     text    NOT NULL,
    position  integer NOT NULL,
    PRIMARY KEY (tenant_id, key)
);

-- +goose Down
DROP TABLE contact_fields;
DROP TABLE contact_group_members;
DROP TABLE contact_groups;
DROP TABLE contacts;
