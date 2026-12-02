package devcore

import (
	"context"
	"fmt"

	"tekmapayamak/internal/platform/db"
)

// Shadow rows. Since the post-merge migration
// 20261202120000_foundation_crossmodule_fks.sql, messaging's and billing's
// tables reference core's tables by foreign key (messages.tenant_id →
// tenants, messages.account_id → provider_accounts, message_requests.line_id
// → sender_lines, …). The stand-ins keep their records in devcore_* tables,
// so every Create* also inserts a minimal row with the same id into the real
// table it stands in for. Nothing reads those rows: they only satisfy the
// foreign keys. They are inert for the real modules (an inactive, unshared
// line with a "devcore:" number; a disabled provider account; a pending
// template; an API key whose prefix no real key can have) and idempotent
// (ON CONFLICT DO NOTHING), so a caller may shadow an id it created itself.

// shadowTenant inserts a tenants row for id (pending KYC, never active).
func shadowTenant(ctx context.Context, q db.Querier, id, name string) error {
	if _, err := q.Exec(ctx, `
		INSERT INTO tenants (id, name, type, contact_mobile, created_at, updated_at)
		VALUES ($1, $2, 'company', '989000000000', now(), now()) ON CONFLICT (id) DO NOTHING`, id, "devcore "+name); err != nil {
		return fmt.Errorf("devcore: shadow tenant: %w", err)
	}
	return nil
}

// shadowAPIKey inserts an api_keys row for id, owned by tenantID (which must
// have a tenants row), that no raw key authenticates against.
func shadowAPIKey(ctx context.Context, q db.Querier, id, tenantID string, live bool) error {
	if _, err := q.Exec(ctx, `
		INSERT INTO api_keys (id, tenant_id, name, prefix, secret_hash, scopes, live, revoked_at, created_at, updated_at)
		VALUES ($1, $2, 'devcore', $3, '', '{}', $4, now(), now(), now())
		ON CONFLICT (id) DO NOTHING`, id, tenantID, "devcore:"+id, live); err != nil {
		return fmt.Errorf("devcore: shadow api key: %w", err)
	}
	return nil
}

// shadowAccount inserts a disabled provider_accounts row for id (skipped
// when id is not a UUID: no uuid column can reference it then).
func shadowAccount(ctx context.Context, q db.Querier, id, kind string) error {
	if !validUUID(id) {
		return nil
	}
	if _, err := q.Exec(ctx, `
		INSERT INTO provider_accounts (id, kind, name, status, config, config_updated_at, created_at, updated_at)
		VALUES ($1, $2, $3, 'disabled', '{}', now(), now(), now())
		ON CONFLICT (id) DO NOTHING`, id, kind, "devcore "+id); err != nil {
		return fmt.Errorf("devcore: shadow provider account: %w", err)
	}
	return nil
}

// shadowLine inserts an inactive, unassigned sender_lines row for id.
func shadowLine(ctx context.Context, q db.Querier, id, typ string) error {
	if _, err := q.Exec(ctx, `
		INSERT INTO sender_lines (id, number, type, class, status, inbound, created_at, updated_at)
		VALUES ($1, $2, $3, 'service', 'inactive', false, now(), now())
		ON CONFLICT (id) DO NOTHING`, id, "devcore:"+id, typ); err != nil {
		return fmt.Errorf("devcore: shadow line: %w", err)
	}
	return nil
}

// shadowTemplate inserts a pending templates row for id, owned by tenantID
// (which must have a tenants row).
func shadowTemplate(ctx context.Context, q db.Querier, id, tenantID, kind string) error {
	if _, err := q.Exec(ctx, `
		INSERT INTO templates (id, tenant_id, kind, body, param_count, status, created_at, updated_at)
		VALUES ($1, $2, $3, '', 0, 'pending', now(), now()) ON CONFLICT (id) DO NOTHING`, id, tenantID, kind); err != nil {
		return fmt.Errorf("devcore: shadow template: %w", err)
	}
	return nil
}
