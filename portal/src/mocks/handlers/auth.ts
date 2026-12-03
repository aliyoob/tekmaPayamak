/**
 * /auth/*: signup, password and OTP login, two-step verification, sessions,
 * profile, account switching and invitations. Mock rules: any 5-digit SMS
 * code works except 00000, any 6-digit authenticator code except 000000.
 */
import type {
  ChangePasswordRequest,
  EmailVerifyRequest,
  LoginOtpRequest,
  LoginRequest,
  LoginResult,
  Me,
  OtpChallenge,
  OtpStartRequest,
  PasswordResetRequest,
  ProfileUpdate,
  Session,
  SignupRequest,
  SwitchAccountRequest,
  TotpCodeRequest,
  TotpDisableRequest,
  TotpLoginRequest,
  TotpSetup,
} from '@/api/generated/model';
import { DEMO, MOCK_BAD_OTP, MOCK_BAD_TOTP, db, newId, nowIso, publicAccount, publicUser, type MockUser } from '../db';
import {
  canonicalMobile,
  getSession,
  json,
  noContent,
  problem,
  publicRoute,
  ROLE_PERMISSIONS,
  roleIn,
  route,
  setSession,
  startSession,
  validation,
  type MockSession,
} from '../http';

export const OTP_TTL_SECONDS = 120;
export const OTP_RESEND_SECONDS = 30;

export function meOf(user: MockUser, session: MockSession): Me {
  const role = roleIn(user.id, session.accountId);
  const account = session.accountId ? db.accounts.find((a) => a.id === session.accountId) : undefined;
  return {
    user: publicUser(user),
    account: account ? publicAccount(account) : null,
    accounts: db.memberships
      .filter((m) => m.userId === user.id)
      .map((m) => {
        const a = db.accounts.find((x) => x.id === m.accountId)!;
        return { accountId: a.id, name: a.name, role: m.role, type: a.type, kycLevel: a.kycLevel, status: a.status };
      }),
    role,
    permissions: role ? ROLE_PERMISSIONS[role] : [],
    csrfToken: session.csrfToken,
    invitations: db.invitations
      .filter((i) => i.mobile === user.mobile && i.status === 'pending')
      .map((i) => ({
        id: i.id,
        accountName: db.accounts.find((a) => a.id === i.accountId)?.name ?? '',
        role: i.role,
        invitedBy: i.invitedBy,
        expiresAt: i.expiresAt,
      })),
  };
}

const COMMON = new Set(['12345678', '123456789', 'password', 'password1', 'qwerty123', '11111111', 'tekma123']);
const isWeak = (p: string | undefined) => !p || p.length < 8 || /^\d+$/.test(p) || COMMON.has(p.toLowerCase());

const failed = new Map<string, number>();
const MAX_FAILED = 5;
const lastOtpAt = new Map<string, number>();

/** Test helper: forget throttling state between tests. */
export function resetAuthThrottles() {
  failed.clear();
  lastOtpAt.clear();
}

type CodeCheck = { ok: true; mobile: string } | { ok: false; response: Response };

function checkCode(challengeId: string | undefined, code: string | undefined, purpose: 'signup' | 'login' | 'reset'): CodeCheck {
  const ch = challengeId ? db.otpChallenges.get(challengeId) : undefined;
  if (!ch || ch.purpose !== purpose) return { ok: false, response: problem(401, 'invalid_code') };
  if (Date.now() > ch.expiresAt) return { ok: false, response: problem(401, 'challenge_expired') };
  if (ch.attempts >= MAX_FAILED) return { ok: false, response: problem(429, 'too_many_attempts', { headers: { 'Retry-After': '60' } }) };
  if (!code || !/^\d{5}$/.test(code)) return { ok: false, response: validation([{ field: 'code', code: 'invalid_format', message: 'must be 5 digits' }]) };
  if (code === MOCK_BAD_OTP) {
    ch.attempts += 1;
    return { ok: false, response: problem(401, 'invalid_code') };
  }
  db.otpChallenges.delete(challengeId!);
  return { ok: true, mobile: ch.mobile };
}

function finishLogin(user: MockUser, remember: boolean): LoginResult {
  if (user.totpEnabled) {
    const challengeId = newId();
    db.totpChallenges.set(challengeId, { userId: user.id, remember, expiresAt: Date.now() + 5 * 60_000 });
    return { next: 'totp', challengeId };
  }
  const s = startSession(user, remember);
  return { next: 'done', me: meOf(user, s) };
}

export const authHandlers = [
  publicRoute<OtpStartRequest>('post', '/auth/otp', ({ body }) => {
    const mobile = canonicalMobile(body?.mobile);
    if (!mobile) return problem(422, 'invalid_mobile', { errors: [{ field: 'mobile', code: 'invalid_mobile', message: 'not an Iranian mobile' }] });
    if (!body || !['signup', 'login', 'reset'].includes(body.purpose))
      return validation([{ field: 'purpose', code: 'invalid_value', message: 'unknown purpose' }]);
    const key = `${body.purpose}:${mobile}`;
    const since = (Date.now() - (lastOtpAt.get(key) ?? 0)) / 1000;
    if (since < OTP_RESEND_SECONDS) {
      return problem(429, 'rate_limited', { headers: { 'Retry-After': String(Math.ceil(OTP_RESEND_SECONDS - since)) } });
    }
    lastOtpAt.set(key, Date.now());
    const challengeId = newId();
    db.otpChallenges.set(challengeId, { mobile, purpose: body.purpose, expiresAt: Date.now() + OTP_TTL_SECONDS * 1000, attempts: 0 });
    return json<OtpChallenge>({ challengeId, expiresInSeconds: OTP_TTL_SECONDS, resendInSeconds: OTP_RESEND_SECONDS, codeLength: 5 }, 202);
  }),

  publicRoute<SignupRequest>('post', '/auth/signup', ({ body }) => {
    const errors = [];
    if (!body?.name || body.name.trim().length < 2) errors.push({ field: 'name', code: 'too_short', message: 'at least 2 characters' });
    if (body?.acceptTerms !== true) errors.push({ field: 'acceptTerms', code: 'invalid_value', message: 'must be true' });
    if (body?.accountType === 'company' && body.accountName !== undefined && body.accountName.trim().length < 2) {
      errors.push({ field: 'accountName', code: 'too_short', message: 'at least 2 characters' });
    }
    if (errors.length) return validation(errors);
    const check = checkCode(body.challengeId, body.code, 'signup');
    if (!check.ok) return check.response;
    if (db.users.some((u) => u.mobile === check.mobile)) return problem(409, 'mobile_registered');
    if (isWeak(body.password)) return problem(422, 'weak_password', { errors: [{ field: 'password', code: 'weak_password', message: 'too weak' }] });
    const now = nowIso();
    const user: MockUser = {
      id: newId(),
      name: body.name.trim(),
      mobile: check.mobile,
      email: null,
      emailVerified: false,
      totpEnabled: false,
      createdAt: now,
      password: body.password,
    };
    const account = {
      id: newId(),
      name: body.accountType === 'company' && body.accountName ? body.accountName.trim() : user.name,
      type: body.accountType,
      status: 'pending_kyc' as const,
      kycStatus: 'not_submitted' as const,
      kycLevel: 0,
      legalName: null,
      canSend: false,
      dailyMessageLimit: 0,
      maxTps: 5,
      createdAt: now,
      available: 0,
      held: 0,
      lowBalanceThreshold: 500_000,
      commitmentSigned: false,
      livenessPassed: false,
    };
    db.users.push(user);
    db.accounts.push(account);
    db.memberships.push({ userId: user.id, accountId: account.id, role: 'owner', joinedAt: now });
    db.notifications.unshift({
      id: newId(),
      accountId: account.id,
      userId: user.id,
      kind: 'kyc_pending',
      title: 'به تکما پیامک خوش آمدید',
      body: 'برای ارسال واقعی، احراز هویت را کامل کنید.',
      link: '/kyc',
      readAt: null,
      createdAt: now,
    });
    const s = startSession(user);
    return json<Me>(meOf(user, s), 201);
  }),

  publicRoute<LoginRequest>('post', '/auth/login', ({ body }) => {
    const mobile = canonicalMobile(body?.mobile) ?? String(body?.mobile ?? '');
    const attempts = failed.get(mobile) ?? 0;
    if (attempts >= MAX_FAILED) return problem(429, 'too_many_attempts', { headers: { 'Retry-After': '900' } });
    const user = db.users.find((u) => u.mobile === mobile);
    if (!user || user.password !== body?.password) {
      failed.set(mobile, attempts + 1);
      return problem(401, 'invalid_credentials');
    }
    failed.delete(mobile);
    return json<LoginResult>(finishLogin(user, !!body.remember));
  }),

  publicRoute<LoginOtpRequest>('post', '/auth/login/otp', ({ body }) => {
    const check = checkCode(body?.challengeId, body?.code, 'login');
    if (!check.ok) return check.response;
    const user = db.users.find((u) => u.mobile === check.mobile);
    if (!user) return problem(401, 'invalid_code');
    return json<LoginResult>(finishLogin(user, !!body.remember));
  }),

  publicRoute<TotpLoginRequest>('post', '/auth/login/totp', ({ body }) => {
    const ch = body?.challengeId ? db.totpChallenges.get(body.challengeId) : undefined;
    if (!ch) return problem(401, 'invalid_code');
    if (Date.now() > ch.expiresAt) return problem(401, 'challenge_expired');
    if (!body.code || !/^\d{6}$/.test(body.code)) return validation([{ field: 'code', code: 'invalid_format', message: 'must be 6 digits' }]);
    if (body.code === MOCK_BAD_TOTP) return problem(401, 'invalid_code');
    db.totpChallenges.delete(body.challengeId);
    const user = db.users.find((u) => u.id === ch.userId)!;
    return json<Me>(meOf(user, startSession(user, ch.remember)));
  }),

  publicRoute<PasswordResetRequest>('post', '/auth/password/reset', ({ body }) => {
    const check = checkCode(body?.challengeId, body?.code, 'reset');
    if (!check.ok) return check.response;
    if (isWeak(body.newPassword)) return problem(422, 'weak_password', { errors: [{ field: 'newPassword', code: 'weak_password', message: 'too weak' }] });
    const user = db.users.find((u) => u.mobile === check.mobile);
    if (user) user.password = body.newPassword;
    return noContent();
  }),

  publicRoute<EmailVerifyRequest>('post', '/auth/email/verify', ({ body }) => {
    const token = body?.token ?? '';
    if (token.length < 10) return validation([{ field: 'token', code: 'too_short', message: 'too short' }]);
    if (token.startsWith('expired')) return problem(410, 'token_expired');
    if (token.startsWith('unknown')) return problem(404, 'not_found');
    // Mock: the token belongs to the signed-in user, or to the demo owner.
    const s = getSession();
    const user = db.users.find((u) => u.id === s?.userId) ?? db.users.find((u) => u.mobile === DEMO.owner.mobile);
    if (user) user.emailVerified = true;
    return noContent();
  }),

  route('post', '/auth/logout', 'auth', () => {
    setSession(null);
    return noContent();
  }),

  route('get', '/auth/me', 'auth', ({ user, session }) => json<Me>(meOf(user, session))),

  route<ProfileUpdate>('patch', '/auth/profile', 'auth', ({ body, user, session }) => {
    if (body?.name !== undefined) {
      if (body.name.trim().length < 2) return validation([{ field: 'name', code: 'too_short', message: 'at least 2 characters' }]);
      user.name = body.name.trim();
    }
    if (body && Object.prototype.hasOwnProperty.call(body, 'email')) {
      if (body.email && !/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(body.email))
        return validation([{ field: 'email', code: 'invalid_format', message: 'not an email' }]);
      if (body.email !== user.email) {
        user.email = body.email ?? null;
        user.emailVerified = false;
      }
    }
    return json<Me>(meOf(user, session));
  }),

  route('post', '/auth/email/resend', 'auth', ({ user }) => {
    if (!user.email) return problem(409, 'no_email');
    if (user.emailVerified) return problem(409, 'email_verified');
    return noContent();
  }),

  route<ChangePasswordRequest>('post', '/auth/password', 'auth', ({ body, user }) => {
    if (body?.currentPassword !== user.password) return problem(401, 'invalid_credentials');
    if (isWeak(body.newPassword)) return problem(422, 'weak_password', { errors: [{ field: 'newPassword', code: 'weak_password', message: 'too weak' }] });
    user.password = body.newPassword;
    db.otherSessions = db.otherSessions.filter((s) => s.userId !== user.id);
    return noContent();
  }),

  route<SwitchAccountRequest>('post', '/auth/switch-account', 'auth', ({ body, user, session }) => {
    const m = db.memberships.find((x) => x.userId === user.id && x.accountId === body?.accountId);
    if (!m) return problem(404, 'not_found');
    const next = { ...session, accountId: m.accountId };
    setSession(next);
    return json<Me>(meOf(user, next));
  }),

  route('get', '/auth/sessions', 'auth', ({ user, session, request }) => {
    const current: Session = {
      id: session.id,
      current: true,
      ip: '127.0.0.1',
      userAgent: request.headers.get('user-agent') ?? navigatorAgent(),
      remember: session.remember,
      createdAt: session.createdAt,
      lastSeenAt: nowIso(),
    };
    const others: Session[] = db.otherSessions.filter((s) => s.userId === user.id).map(({ userId: _u, ...s }) => ({ ...s, current: false }));
    return json({ items: [current, ...others], nextCursor: null });
  }),

  route<unknown, { sessionId: string }>('delete', '/auth/sessions/:sessionId', 'auth', ({ params, user, session }) => {
    if (params.sessionId === session.id) {
      setSession(null);
      return noContent();
    }
    const before = db.otherSessions.length;
    db.otherSessions = db.otherSessions.filter((s) => !(s.id === params.sessionId && s.userId === user.id));
    return db.otherSessions.length === before ? problem(404, 'not_found') : noContent();
  }),

  route('post', '/auth/totp/setup', 'auth', ({ user }) => {
    if (user.totpEnabled) return problem(409, 'totp_enabled');
    const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
    const secret = Array.from(crypto.getRandomValues(new Uint8Array(32)), (b) => alphabet[b % 32]).join('');
    db.pendingTotpSecrets.set(user.id, secret);
    const label = encodeURIComponent(`Tekma Payamak:${user.mobile}`);
    return json<TotpSetup>({ secret, otpauthUrl: `otpauth://totp/${label}?secret=${secret}&issuer=Tekma%20Payamak&algorithm=SHA1&digits=6&period=30` });
  }),

  route<TotpCodeRequest>('post', '/auth/totp/confirm', 'auth', ({ body, user }) => {
    if (!db.pendingTotpSecrets.has(user.id)) return problem(409, 'no_pending_totp');
    if (!body?.code || !/^\d{6}$/.test(body.code) || body.code === MOCK_BAD_TOTP) return problem(422, 'invalid_code');
    db.pendingTotpSecrets.delete(user.id);
    user.totpEnabled = true;
    return noContent();
  }),

  route<TotpDisableRequest>('post', '/auth/totp/disable', 'auth', ({ body, user }) => {
    if (body?.password !== user.password) return problem(401, 'invalid_credentials');
    if (!user.totpEnabled) return problem(409, 'totp_not_enabled');
    user.totpEnabled = false;
    return noContent();
  }),

  route<unknown, { invitationId: string }>('post', '/auth/invitations/:invitationId/accept', 'auth', ({ params, user, session }) => {
    const inv = db.invitations.find((i) => i.id === params.invitationId && i.mobile === user.mobile && i.status === 'pending');
    if (!inv) return problem(404, 'not_found');
    if (new Date(inv.expiresAt).getTime() < Date.now()) return problem(410, 'invitation_expired');
    inv.status = 'accepted';
    db.memberships.push({ userId: user.id, accountId: inv.accountId, role: inv.role, joinedAt: nowIso() });
    const next = { ...session, accountId: inv.accountId };
    setSession(next);
    return json<Me>(meOf(user, next));
  }),

  route<unknown, { invitationId: string }>('post', '/auth/invitations/:invitationId/decline', 'auth', ({ params, user }) => {
    const inv = db.invitations.find((i) => i.id === params.invitationId && i.mobile === user.mobile && i.status === 'pending');
    if (!inv) return problem(404, 'not_found');
    inv.status = 'declined';
    return noContent();
  }),
];

function navigatorAgent() {
  return typeof navigator !== 'undefined' ? navigator.userAgent : 'node';
}
