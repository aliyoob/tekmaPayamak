import { describe, expect, it, vi } from 'vitest';
import { getMe, login, verifyTotp } from '@/api/core/auth/auth';
import { createTenant, listTenants } from '@/api/core/tenants/tenants';
import { ApiError, getCsrfToken, onSessionProblem, setCsrfToken } from '@/api/fetcher';
import { DEMO_ACCOUNTS, MOCK_PASSWORD } from '@/mocks/db';
import { loginAs } from '@/mocks/http';

describe('apiFetch', () => {
  it('logs in with the password alone when two-step verification is off', async () => {
    const res = await login({ identifier: DEMO_ACCOUNTS[0]!.email, password: MOCK_PASSWORD });
    expect(res.next).toBe('done');
    expect(res.challengeId).toBeUndefined();
    expect(res.me?.permissions).toContain('admins.manage');
    expect(res.me?.csrfToken).toBeTruthy();
  });

  it('logs in with password + TOTP and receives the CSRF token', async () => {
    const totpAccount = DEMO_ACCOUNTS.find((a) => a.totp)!;
    const challenge = await login({ identifier: totpAccount.email, password: MOCK_PASSWORD });
    expect(challenge.next).toBe('totp_verify');
    expect(challenge.me).toBeUndefined();
    const me = await verifyTotp({ challengeId: challenge.challengeId!, code: '123456' });
    expect(me.admin.email).toBe(totpAccount.email);
    expect(me.csrfToken).toBeTruthy();
  });

  it('turns problem+json into ApiError with the stable code', async () => {
    const err = await login({ identifier: 'admin@tekma.dev', password: 'wrong' }).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(401);
    expect((err as ApiError).code).toBe('invalid_credentials');
  });

  it('sends X-CSRF-Token on mutations', async () => {
    const s = loginAs('admin@tekma.dev');
    const body = { name: 'شرکت آزمون', type: 'company' as const, contactMobile: '09121234567' };
    const denied = await createTenant(body).catch((e: unknown) => e);
    expect((denied as ApiError).code).toBe('csrf_failed');
    setCsrfToken(s.csrfToken);
    const t = await createTenant(body);
    expect(t.contactMobile).toBe('989121234567');
    expect(getCsrfToken()).toBe(s.csrfToken);
  });

  it('notifies session listeners on 401 unauthorized but not on login failures', async () => {
    const listener = vi.fn();
    const off = onSessionProblem(listener);
    await login({ identifier: 'x@y.z', password: 'nope' }).catch(() => {});
    expect(listener).not.toHaveBeenCalled();
    await getMe().catch(() => {});
    expect(listener).toHaveBeenCalledWith('unauthorized', expect.any(ApiError));
    off();
  });

  it('paginates with cursors', async () => {
    loginAs('readonly@tekma.dev');
    const first = await listTenants({ limit: 10 });
    expect(first.items).toHaveLength(10);
    expect(first.nextCursor).toBeTruthy();
    const second = await listTenants({ limit: 10, cursor: first.nextCursor! });
    expect(second.items[0]!.id).not.toBe(first.items[0]!.id);
  });
});
