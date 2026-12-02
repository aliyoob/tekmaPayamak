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
  });

  it('shows operations providers and lines but not money', () => {
    const hrefs = labelsFor('operations');
    expect(hrefs).toEqual(expect.arrayContaining(['/providers', '/lines', '/settings', '/messages', '/smart', '/voice']));
    expect(hrefs).not.toContain('/topups');
    expect(hrefs).not.toContain('/tenants');
  });

  it('marks nested routes active', () => {
    expect(isActive('/tenants/123', '/tenants')).toBe(true);
    expect(isActive('/tenantsx', '/tenants')).toBe(false);
    expect(isActive('/lines', '/')).toBe(false);
  });
});
