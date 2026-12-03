import { describe, expect, it } from 'vitest';
import { ROLE_PERMISSIONS } from '@/mocks/http';
import { isActive, visibleNav } from './nav';

const labelsFor = (role: keyof typeof ROLE_PERMISSIONS) =>
  visibleNav((p) => ROLE_PERMISSIONS[role].includes(p))
    .flatMap((g) => g.items)
    .map((i) => i.href);

describe('RBAC navigation', () => {
  it('shows finance only money pages', () => {
    const hrefs = labelsFor('finance');
    expect(hrefs).toEqual(expect.arrayContaining(['/', '/tenants', '/topups', '/adjustments', '/pricing', '/reports', '/audit']));
    expect(hrefs).not.toContain('/providers');
    expect(hrefs).not.toContain('/admins');
    expect(hrefs).not.toContain('/settings');
    expect(hrefs).not.toContain('/messages');
    expect(hrefs).not.toContain('/blacklist');
  });

  it('shows operations providers and lines but not money', () => {
    const hrefs = labelsFor('operations');
    expect(hrefs).toEqual(
      expect.arrayContaining(['/providers', '/routing', '/lines', '/settings', '/messages', '/message-requests', '/ambiguous', '/inbound', '/smart', '/voice']),
    );
    expect(hrefs).not.toContain('/topups');
    expect(hrefs).not.toContain('/tenants');
  });

  it('shows pages with several permissions when any one is held', () => {
    // operations: messages.read only → webhook deliveries; support: tenants.read → endpoints.
    expect(labelsFor('operations')).toContain('/webhooks');
    expect(labelsFor('support')).toContain('/webhooks');
    expect(labelsFor('compliance')).toEqual(expect.arrayContaining(['/blacklist', '/content-rules', '/webhooks']));
    expect(labelsFor('compliance')).not.toContain('/routing');
  });

  it('shows the support queues only with support.manage', () => {
    expect(labelsFor('support')).toEqual(expect.arrayContaining(['/tickets', '/line-requests']));
    expect(labelsFor('super_admin')).toEqual(expect.arrayContaining(['/tickets', '/line-requests']));
    for (const role of ['finance', 'compliance', 'operations', 'read_only'] as const) {
      expect(labelsFor(role)).not.toContain('/tickets');
      expect(labelsFor(role)).not.toContain('/line-requests');
    }
  });

  it('shows the KYC queue with tenants.kyc and online payments with wallet.read', () => {
    expect(labelsFor('compliance')).toContain('/kyc');
    expect(labelsFor('support')).not.toContain('/kyc');
    expect(labelsFor('read_only')).not.toContain('/kyc');
    expect(labelsFor('finance')).toContain('/online-payments');
    expect(labelsFor('read_only')).toContain('/online-payments');
    expect(labelsFor('compliance')).not.toContain('/online-payments');
  });

  it('marks nested routes active', () => {
    expect(isActive('/tenants/123', '/tenants')).toBe(true);
    expect(isActive('/tenantsx', '/tenants')).toBe(false);
    expect(isActive('/lines', '/')).toBe(false);
  });
});
