-- +goose Up
-- Post-merge cross-module foreign keys (integrator). During the parallel
-- phase every module stored other modules' ids as plain UUIDs (migrations
-- were applied out of order, so none could reference another module's
-- table); requested in docs/handoff/core.md and docs/handoff/messaging.md.
--
-- ON DELETE: tenants, provider accounts, lines, templates, API keys and
-- price lists are never hard-deleted (they are retired by status), and the
-- rows that reference them are history, money or compliance records, so
-- the default NO ACTION applies: a hard delete of a referenced row fails
-- instead of orphaning or silently erasing history. CASCADE only for rows
-- that are runtime state of their parent and mean nothing without it: the
-- DLR poll schedule of a message, circuit breakers and inbound poll cursors
-- of an account, and a tenant's send pacing and daily usage counters.
-- No extra indexes: parents are never deleted, and every CASCADE column
-- leads its table's primary key.
--
-- Not covered, on purpose: uuid[] columns (sender_lines.provider_account_ids,
-- routing_rules.account_ids, messages.tried_accounts: core validates line
-- accounts on write; FK integrity there would need a join table); text
-- columns holding ids (messages.hold_id, message_requests.hold_id,
-- messages.price_list_id, smpp_* account_id/message_id, audit_logs); admin
-- attribution columns (created_by, decided_by, reviewed_by, uploaded_by,
-- kyc_reviewed_by: CLI and system actions have no admin row).
--
-- The tables are small before launch, so each constraint is added and
-- validated in this one transaction. A database with orphaned ids fails
-- here naming the constraint (e.g. a dev database filled through the old
-- messaging devcore stand-ins): recreate that dev database.

-- tenant → billing
ALTER TABLE tenants
    ADD CONSTRAINT tenants_price_list_id_fkey FOREIGN KEY (price_list_id) REFERENCES price_lists (id);

-- lines, templates → tenant, provideraccounts
ALTER TABLE sender_lines
    ADD CONSTRAINT sender_lines_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id);
ALTER TABLE templates
    ADD CONSTRAINT templates_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id);
ALTER TABLE template_provider_refs
    ADD CONSTRAINT template_provider_refs_provider_account_id_fkey
        FOREIGN KEY (provider_account_id) REFERENCES provider_accounts (id);

-- billing → tenant, provideraccounts
ALTER TABLE wallets
    ADD CONSTRAINT wallets_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id);
ALTER TABLE ledger_transactions
    ADD CONSTRAINT ledger_transactions_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id);
ALTER TABLE ledger_entries
    ADD CONSTRAINT ledger_entries_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id);
ALTER TABLE holds
    ADD CONSTRAINT holds_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id);
ALTER TABLE refunds
    ADD CONSTRAINT refunds_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id);
ALTER TABLE topups
    ADD CONSTRAINT topups_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id);
ALTER TABLE adjustments
    ADD CONSTRAINT adjustments_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id);
ALTER TABLE provider_costs
    ADD CONSTRAINT provider_costs_provider_account_id_fkey
        FOREIGN KEY (provider_account_id) REFERENCES provider_accounts (id);

-- messaging → tenant, lines, templates, provideraccounts
ALTER TABLE message_requests
    ADD CONSTRAINT message_requests_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    ADD CONSTRAINT message_requests_api_key_id_fkey FOREIGN KEY (api_key_id) REFERENCES api_keys (id),
    ADD CONSTRAINT message_requests_line_id_fkey FOREIGN KEY (line_id) REFERENCES sender_lines (id),
    ADD CONSTRAINT message_requests_template_id_fkey FOREIGN KEY (template_id) REFERENCES templates (id);
ALTER TABLE messages
    ADD CONSTRAINT messages_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    ADD CONSTRAINT messages_account_id_fkey FOREIGN KEY (account_id) REFERENCES provider_accounts (id);
ALTER TABLE optouts
    ADD CONSTRAINT optouts_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id);
ALTER TABLE tenant_daily_usage
    ADD CONSTRAINT tenant_daily_usage_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id) ON DELETE CASCADE;
ALTER TABLE tenant_send_pacing
    ADD CONSTRAINT tenant_send_pacing_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id) ON DELETE CASCADE;

-- routing → tenant, provideraccounts
ALTER TABLE routing_rules
    ADD CONSTRAINT routing_rules_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id);
ALTER TABLE routing_circuits
    ADD CONSTRAINT routing_circuits_account_id_fkey
        FOREIGN KEY (account_id) REFERENCES provider_accounts (id) ON DELETE CASCADE;

-- dlr → messaging, provideraccounts
ALTER TABLE dlr_polls
    ADD CONSTRAINT dlr_polls_message_id_fkey FOREIGN KEY (message_id) REFERENCES messages (id) ON DELETE CASCADE,
    ADD CONSTRAINT dlr_polls_account_id_fkey FOREIGN KEY (account_id) REFERENCES provider_accounts (id);

-- inbound → provideraccounts, tenant
ALTER TABLE inbound_messages
    ADD CONSTRAINT inbound_messages_account_id_fkey FOREIGN KEY (account_id) REFERENCES provider_accounts (id),
    ADD CONSTRAINT inbound_messages_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id);
ALTER TABLE inbound_cursors
    ADD CONSTRAINT inbound_cursors_account_id_fkey
        FOREIGN KEY (account_id) REFERENCES provider_accounts (id) ON DELETE CASCADE;

-- webhooks → tenant
ALTER TABLE webhook_endpoints
    ADD CONSTRAINT webhook_endpoints_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id);
ALTER TABLE webhook_deliveries
    ADD CONSTRAINT webhook_deliveries_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id);

-- +goose Down
ALTER TABLE webhook_deliveries DROP CONSTRAINT webhook_deliveries_tenant_id_fkey;
ALTER TABLE webhook_endpoints DROP CONSTRAINT webhook_endpoints_tenant_id_fkey;
ALTER TABLE inbound_cursors DROP CONSTRAINT inbound_cursors_account_id_fkey;
ALTER TABLE inbound_messages
    DROP CONSTRAINT inbound_messages_tenant_id_fkey,
    DROP CONSTRAINT inbound_messages_account_id_fkey;
ALTER TABLE dlr_polls
    DROP CONSTRAINT dlr_polls_account_id_fkey,
    DROP CONSTRAINT dlr_polls_message_id_fkey;
ALTER TABLE routing_circuits DROP CONSTRAINT routing_circuits_account_id_fkey;
ALTER TABLE routing_rules DROP CONSTRAINT routing_rules_tenant_id_fkey;
ALTER TABLE tenant_send_pacing DROP CONSTRAINT tenant_send_pacing_tenant_id_fkey;
ALTER TABLE tenant_daily_usage DROP CONSTRAINT tenant_daily_usage_tenant_id_fkey;
ALTER TABLE optouts DROP CONSTRAINT optouts_tenant_id_fkey;
ALTER TABLE messages
    DROP CONSTRAINT messages_account_id_fkey,
    DROP CONSTRAINT messages_tenant_id_fkey;
ALTER TABLE message_requests
    DROP CONSTRAINT message_requests_template_id_fkey,
    DROP CONSTRAINT message_requests_line_id_fkey,
    DROP CONSTRAINT message_requests_api_key_id_fkey,
    DROP CONSTRAINT message_requests_tenant_id_fkey;
ALTER TABLE provider_costs DROP CONSTRAINT provider_costs_provider_account_id_fkey;
ALTER TABLE adjustments DROP CONSTRAINT adjustments_tenant_id_fkey;
ALTER TABLE topups DROP CONSTRAINT topups_tenant_id_fkey;
ALTER TABLE refunds DROP CONSTRAINT refunds_tenant_id_fkey;
ALTER TABLE holds DROP CONSTRAINT holds_tenant_id_fkey;
ALTER TABLE ledger_entries DROP CONSTRAINT ledger_entries_tenant_id_fkey;
ALTER TABLE ledger_transactions DROP CONSTRAINT ledger_transactions_tenant_id_fkey;
ALTER TABLE wallets DROP CONSTRAINT wallets_tenant_id_fkey;
ALTER TABLE template_provider_refs DROP CONSTRAINT template_provider_refs_provider_account_id_fkey;
ALTER TABLE templates DROP CONSTRAINT templates_tenant_id_fkey;
ALTER TABLE sender_lines DROP CONSTRAINT sender_lines_tenant_id_fkey;
ALTER TABLE tenants DROP CONSTRAINT tenants_price_list_id_fkey;
