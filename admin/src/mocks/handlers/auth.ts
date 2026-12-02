import type { LoginRequest, Me, PasswordChangeRequest, TotpEnrollRequest, TotpVerifyRequest } from '@/api/core/model';
import { db, MOCK_BAD_TOTP, newId, nowIso, type MockAdmin } from '../db';
import { audit, getSession, json, noContent, permissionsOf, problem, publicRoute, route, setSession, startSession, validation } from '../http';

function publicAdmin(a: MockAdmin) {
  const { password: _p, createdBy: _c, passwordResetBy: _r, ...rest } = a;
  return rest;
}

export function meOf(admin: MockAdmin, csrfToken: string): Me {
  return {
    admin: publicAdmin(admin),
    permissions: permissionsOf(admin),
    csrfToken,
    mustChangePassword: admin.mustChangePassword,
  };
}

const failedAttempts = new Map<string, number>();

export const authHandlers = [
  publicRoute<LoginRequest>('post', '/auth/login', ({ body }) => {
    const id = (body?.identifier ?? '').trim().toLowerCase();
    const attempts = failedAttempts.get(id) ?? 0;
    if (attempts >= 5) {
      return problem(429, 'too_many_attempts', { headers: { 'Retry-After': '60' } });
    }
    const admin = db.admins.find((a) => a.email === id || a.mobile === id.replace(/^0/, '98'));
    if (!admin || admin.password !== body?.password || admin.status !== 'active') {
      failedAttempts.set(id, attempts + 1);
      return problem(401, 'invalid_credentials');
    }
    failedAttempts.delete(id);
    const challengeId = newId();
    const next = admin.totpEnrolled ? 'totp_verify' : 'totp_enroll';
    db.challenges.set(challengeId, { adminId: admin.id, next, expiresAt: Date.now() + 5 * 60_000 });
    return json({ challengeId, next, expiresAt: new Date(Date.now() + 5 * 60_000).toISOString() });
  }),

  publicRoute<TotpEnrollRequest>('post', '/auth/totp/enroll', ({ body }) => {
    const ch = db.challenges.get(body?.challengeId ?? '');
    if (!ch || ch.expiresAt < Date.now()) return problem(401, 'challenge_expired');
    if (ch.next !== 'totp_enroll') return problem(409, 'enrollment_not_required');
    const admin = db.admins.find((a) => a.id === ch.adminId)!;
    const secret = 'JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP';
    return json({
      secret,
      otpauthUrl: `otpauth://totp/Tekma%20Payamak:${encodeURIComponent(admin.email)}?secret=${secret}&issuer=Tekma%20Payamak&algorithm=SHA1&digits=6&period=30`,
    });
  }),

  publicRoute<TotpVerifyRequest>('post', '/auth/totp/verify', ({ body }) => {
    const ch = db.challenges.get(body?.challengeId ?? '');
    if (!ch || ch.expiresAt < Date.now()) return problem(401, 'challenge_expired');
    if (!/^\d{6}$/.test(body?.code ?? '')) {
      return problem(400, 'invalid_json', { errors: [{ field: 'code', code: 'invalid_value', message: 'must be 6 digits' }] });
    }
    if (body.code === MOCK_BAD_TOTP) return problem(401, 'invalid_code');
    db.challenges.delete(body.challengeId);
    const admin = db.admins.find((a) => a.id === ch.adminId)!;
    admin.totpEnrolled = true;
    admin.lastLoginAt = nowIso();
    const s = startSession(admin.id);
    audit(admin, 'admin.login', 'admin', admin.id);
    return json(meOf(admin, s.csrfToken));
  }),

  route('post', '/auth/logout', null, () => {
    setSession(null);
    return noContent();
  }),

  route('get', '/auth/me', null, ({ admin }) => json(meOf(admin, getSession()!.csrfToken))),

  route<Record<string, never>, PasswordChangeRequest>('post', '/auth/password', null, ({ admin, body }) => {
    if (!body?.currentPassword || !body.newPassword) {
      return validation([{ field: 'newPassword', code: 'required', message: 'required' }]);
    }
    if (body.currentPassword !== admin.password) return problem(422, 'invalid_current_password');
    if (body.newPassword.length < 12) {
      return validation([{ field: 'newPassword', code: 'too_short', message: 'at least 12 characters' }]);
    }
    if (/^(.)\1+$/.test(body.newPassword) || /^(?:password|123456)/i.test(body.newPassword)) {
      return problem(422, 'weak_password');
    }
    if (body.newPassword === admin.password) return problem(422, 'password_reused');
    admin.password = body.newPassword;
    admin.mustChangePassword = false;
    audit(admin, 'admin.password.change', 'admin', admin.id);
    return noContent();
  }),
];
