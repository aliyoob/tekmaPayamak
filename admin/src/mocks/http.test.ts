// @vitest-environment node
import { readFileSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { Permission, RoleName } from '@/api/core/model';
import { ALL_PERMISSIONS, ROLE_PERMISSIONS } from './http';

/** The `x-role-permissions` block of RoleName in core.yaml (one `role: [a, b]` line per role). */
function specRolePermissions(): Record<string, string[]> {
  const yaml = readFileSync(path.resolve(import.meta.dirname, '../../../backend/api/admin/core.yaml'), 'utf8');
  const block = yaml.split('x-role-permissions:')[1]!.split('\n').slice(1);
  const out: Record<string, string[]> = {};
  for (const line of block) {
    const m = /^\s+(\w+): \[(.*)\]\s*$/.exec(line);
    if (!m) break;
    out[m[1]!] = m[2]!.split(',').map((p) => p.trim().replace(/^'|'$/g, ''));
  }
  return out;
}

describe('mock RBAC mirrors core.yaml', () => {
  it('knows every Permission value', () => {
    expect([...ALL_PERMISSIONS].sort()).toEqual(Object.values(Permission).sort());
  });

  it('grants each role exactly its x-role-permissions', () => {
    const spec = specRolePermissions();
    expect(Object.keys(spec).sort()).toEqual(Object.values(RoleName).sort());
    for (const role of Object.values(RoleName)) {
      const expected = spec[role]![0] === '*' ? Object.values(Permission) : spec[role]!;
      expect([...ROLE_PERMISSIONS[role]].sort(), role).toEqual([...expected].sort());
    }
  });
});
