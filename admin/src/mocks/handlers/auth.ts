import type {
  LoginChallenge,
  LoginRequest,
  Me,
  PasswordChangeRequest,
  TotpConfirmRequest,
  TotpDisableRequest,
  TotpEnrollment,
  TotpEnrollRequest,
  TotpVerifyRequest,
} from '@/api/core/model';
import { db, MOCK_BAD_TOTP, newId, nowIso, publicAdmin, type MockAdmin } from '../db';
import { audit, getSession, json, noContent, permissionsOf, problem, publicRoute, route, setSession, startSession, validation } from '../http';

export function meOf(admin: MockAdmin, csrfToken: string): Me {
  return {
    admin: publicAdmin(admin),
    permissions: permissionsOf(admin),
    csrfToken,
    mustChangePassword: admin.mustChangePassword,
  };
}

/** Failed password checks per identifier (login) or email (disabling TOTP), like core's lockout. */
const failedAttempts = new Map<string, number>();
const MAX_FAILED_ATTEMPTS = 5;

const tooManyAttempts = () => problem(429, 'too_many_attempts', { headers: { 'Retry-After': '60' } });

const BASE32 = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';

function newTotpSecret() {
  const bytes = crypto.getRandomValues(new Uint8Array(32));
  return Array.from(bytes, (b) => BASE32[b % 32]).join('');
}

function enrollmentFor(admin: MockAdmin, secret: string): TotpEnrollment {
  return {
    secret,
    otpauthUrl: `otpauth://totp/Tekma%20Payamak:${encodeURIComponent(admin.email)}?secret=${secret}&issuer=Tekma%20Payamak&algorithm=SHA1&digits=6&period=30`,
  };
}

const codeFormatError = () => problem(400, 'invalid_json', { errors: [{ field: 'code', code: 'invalid_value', message: 'must be 6 digits' }] });

function logIn(admin: MockAdmin): Me {
  admin.lastLoginAt = nowIso();
  const s = startSession(admin.id);
  audit(admin, 'admin.login', 'admin', admin.id);
  return meOf(admin, s.csrfToken);
}

export const authHandlers = [
  /**
   * Two-step verification is optional: `done` (session started) unless the
   * admin turned TOTP on (`totp_verify`) or settings.requireAdminTotp makes
   * an admin without it enroll first (`totp_enroll`).
   */
  publicRoute<LoginRequest>('post', '/auth/login', ({ body }) => {
    const id = (body?.identifier ?? '').trim().toLowerCase();
    const attempts = failedAttempts.get(id) ?? 0;
    if (attempts >= MAX_FAILED_ATTEMPTS) return tooManyAttempts();
    const admin = db.admins.find((a) => a.email === id || a.mobile === id.replace(/^0/, '98'));
    if (!admin || admin.password !== body?.password || admin.status !== 'active') {
      failedAttempts.set(id, attempts + 1);
      return problem(401, 'invalid_credentials');
    }
    failedAttempts.delete(id);
    if (!admin.totpEnrolled && !db.settings.requireAdminTotp) {
      return json<LoginChallenge>({ next: 'done', me: logIn(admin) });
    }
    const challengeId = newId();
    const next = admin.totpEnrolled ? 'totp_verify' : 'totp_enroll';
    const expiresAt = Date.now() + 5 * 60_000;
    db.challenges.set(challengeId, { adminId: admin.id, next, expiresAt });
    return json<LoginChallenge>({ challengeId, next, expiresAt: new Date(expiresAt).toISOString() });
  }),

  publicRoute<TotpEnrollRequest>('post', '/auth/totp/enroll', ({ body }) => {
    const ch = db.challenges.get(body?.challengeId ?? '');
    if (!ch || ch.expiresAt < Date.now()) return problem(401, 'challenge_expired');
    if (ch.next !== 'totp_enroll') return problem(409, 'enrollment_not_required');
    const admin = db.admins.find((a) => a.id === ch.adminId)!;
    return json(enrollmentFor(admin, 'JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP'));
  }),

  publicRoute<TotpVerifyRequest>('post', '/auth/totp/verify', ({ body }) => {
    const ch = db.challenges.get(body?.challengeId ?? '');
    if (!ch || ch.expiresAt < Date.now()) return problem(401, 'challenge_expired');
    if (!/^\d{6}$/.test(body?.code ?? '')) return codeFormatError();
    if (body.code === MOCK_BAD_TOTP) return problem(401, 'invalid_code');
    db.challenges.delete(body.challengeId);
    const admin = db.admins.find((a) => a.id === ch.adminId)!;
    admin.totpEnrolled = true;
    return json(logIn(admin));
  }),

  // ------------------------------------------ own two-step verification

  route('post', '/auth/totp/setup', null, ({ admin }) => {
    if (admin.totpEnrolled) return problem(409, 'totp_already_enabled');
    admin.pendingTotpSecret = newTotpSecret();
    return json(enrollmentFor(admin, admin.pendingTotpSecret));
  }),

  route<Record<string, never>, TotpConfirmRequest>('post', '/auth/totp/confirm', null, ({ admin, body }) => {
    if (!/^\d{6}$/.test(body?.code ?? '')) return codeFormatError();
    if (admin.totpEnrolled) return problem(409, 'totp_already_enabled');
    if (!admin.pendingTotpSecret) return problem(409, 'totp_setup_not_started');
    if (body.code === MOCK_BAD_TOTP) return problem(422, 'invalid_code');
    delete admin.pendingTotpSecret;
    admin.totpEnrolled = true;
    audit(admin, 'admin.enable_totp', 'admin', admin.id);
    return noContent();
  }),

  route<Record<string, never>, TotpDisableRequest>('post', '/auth/totp/disable', null, ({ admin, body }) => {
    if (!body?.currentPassword) return validation([{ field: 'currentPassword', code: 'required', message: 'required' }]);
    if (!admin.totpEnrolled) return problem(409, 'totp_not_enabled');
    if (db.settings.requireAdminTotp) return problem(409, 'totp_required');
    const attempts = failedAttempts.get(admin.email) ?? 0;
    if (attempts >= MAX_FAILED_ATTEMPTS) return tooManyAttempts();
    if (body.currentPassword !== admin.password) {
      failedAttempts.set(admin.email, attempts + 1);
      return problem(422, 'invalid_current_password');
    }
    failedAttempts.delete(admin.email);
    admin.totpEnrolled = false;
    audit(admin, 'admin.disable_totp', 'admin', admin.id);
    return noContent();
  }),

  // ------------------------------------------------------------- session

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
