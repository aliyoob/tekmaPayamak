import type { AdminCreate, AdminUpdate, RoleName } from '@/api/core/model';
import { db, MOCK_TEMP_PASSWORD, newId, nowIso, publicAdmin, type MockAdmin } from '../db';
import { applyPatch, audit, bounded, canonicalMobile, isIranMobile, json, noContent, paginate, problem, ROLE_PERMISSIONS, route, validation } from '../http';

function tempPassword() {
  return `${MOCK_TEMP_PASSWORD}-${Math.floor(Math.random() * 9000 + 1000)}`;
}

export const adminHandlers = [
  route('get', '/admins', 'admins.read', ({ url }) => {
    const q = url.searchParams.get('q')?.trim().toLowerCase();
    const items = db.admins.filter((a) => !q || a.name.toLowerCase().includes(q) || a.email.toLowerCase().includes(q)).map(publicAdmin);
    return json(paginate(items, url));
  }),

  route<Record<string, never>, AdminCreate>('post', '/admins', 'admins.manage', ({ admin, body }) => {
    const errors = [];
    if (!body?.name || body.name.trim().length < 2) errors.push({ field: 'name', code: 'too_short', message: 'min 2' });
    if (!body?.email || !/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(body.email)) errors.push({ field: 'email', code: 'invalid_email', message: 'invalid email' });
    if (body?.mobile && !isIranMobile(body.mobile)) errors.push({ field: 'mobile', code: 'invalid_mobile', message: 'invalid mobile' });
    if (!body?.roles?.length) errors.push({ field: 'roles', code: 'required', message: 'min 1' });
    if (errors.length) return validation(errors);
    const mobile = body.mobile ? canonicalMobile(body.mobile) : null;
    if (db.admins.some((a) => a.email === body.email.toLowerCase() || (mobile && a.mobile === mobile))) {
      return problem(409, 'admin_exists');
    }
    const password = tempPassword();
    const created: MockAdmin = {
      id: newId(),
      name: body.name.trim(),
      email: body.email.toLowerCase(),
      mobile,
      roles: body.roles,
      status: 'active',
      totpEnrolled: false,
      mustChangePassword: true,
      lastLoginAt: null,
      createdAt: nowIso(),
      password,
      createdBy: admin.id,
      passwordResetBy: [],
    };
    db.admins.push(created);
    audit(admin, 'admin.create', 'admin', created.id, null, { email: created.email, roles: created.roles });
    return json(
      { admin: publicAdmin(created), temporaryPassword: password, temporaryPasswordExpiresAt: new Date(Date.now() + 72 * 3_600_000).toISOString() },
      201,
    );
  }),

  route<{ adminId: string }>('get', '/admins/:adminId', 'admins.read', ({ params }) => {
    const a = db.admins.find((x) => x.id === params.adminId);
    return a ? json(publicAdmin(a)) : problem(404, 'not_found');
  }),

  route<{ adminId: string }, AdminUpdate>('patch', '/admins/:adminId', 'admins.manage', ({ admin, params, body }) => {
    const target = db.admins.find((x) => x.id === params.adminId);
    if (!target) return problem(404, 'not_found');
    if (target.id === admin.id && (body.roles !== undefined || body.status === 'disabled')) {
      return problem(409, 'self_change_forbidden');
    }
    if (body.roles !== undefined && body.roles.length === 0) return validation([{ field: 'roles', code: 'required', message: 'min 1' }]);
    if (body.mobile && !isIranMobile(body.mobile)) return validation([{ field: 'mobile', code: 'invalid_mobile', message: 'invalid mobile' }]);
    const before = publicAdmin(target);
    applyPatch(target, body, ['name', 'roles']);
    if ('mobile' in body) target.mobile = body.mobile ? canonicalMobile(body.mobile) : null;
    if (body.status) target.status = body.status;
    audit(admin, 'admin.update', 'admin', target.id, before, publicAdmin(target));
    return json(publicAdmin(target));
  }),

  route<{ adminId: string }>('post', '/admins/:adminId/reset-totp', 'admins.manage', ({ admin, params }) => {
    const target = db.admins.find((x) => x.id === params.adminId);
    if (!target) return problem(404, 'not_found');
    if (target.id === admin.id) return problem(409, 'self_change_forbidden');
    // Lost device: two-step verification is off until the admin turns it on
    // again (or enrolls at the next login when requireAdminTotp is on).
    target.totpEnrolled = false;
    delete target.pendingTotpSecret;
    audit(admin, 'admin.reset_totp', 'admin', target.id);
    return noContent();
  }),

  route<{ adminId: string }>('post', '/admins/:adminId/reset-password', 'admins.manage', ({ admin, params }) => {
    const target = db.admins.find((x) => x.id === params.adminId);
    if (!target) return problem(404, 'not_found');
    if (target.id === admin.id) return problem(409, 'self_change_forbidden');
    const password = tempPassword();
    target.password = password;
    target.mustChangePassword = true;
    target.passwordResetBy.push(admin.id);
    audit(admin, 'admin.reset_password', 'admin', target.id);
    return json({ temporaryPassword: password, expiresAt: new Date(Date.now() + 72 * 3_600_000).toISOString() });
  }),

  route('get', '/roles', 'admins.read', () =>
    json(bounded((Object.keys(ROLE_PERMISSIONS) as RoleName[]).map((name) => ({ name, permissions: ROLE_PERMISSIONS[name] })))),
  ),
];
