import { http, HttpResponse } from 'msw';
import { getMe, login, loginWithTotp, logout, startOtp, switchAccount } from '@/api/generated/auth/auth';
import { listContacts } from '@/api/generated/contacts/contacts';
import { getWallet } from '@/api/generated/wallet/wallet';
import { markNotificationsRead } from '@/api/generated/notifications/notifications';
import { ApiError, getCsrfToken, onSessionProblem, setCsrfRefresher, setCsrfToken } from '@/api/fetcher';
import { DEMO, DEMO_PASSWORD } from '@/mocks/db';
import { loginAs } from '@/mocks/http';
import { server } from '@/mocks/server';

describe('apiFetch', () => {
  it('logs in with mobile and password and receives the CSRF token', async () => {
    const res = await login({ mobile: DEMO.owner.local, password: DEMO_PASSWORD });
    expect(res.next).toBe('done');
    expect(res.me?.user.mobile).toBe(DEMO.owner.mobile);
    expect(res.me?.account?.name).toBe('فروشگاه نارنج');
    expect(res.me?.permissions).toContain('wallet.pay');
    expect(res.me?.csrfToken).toBeTruthy();
  });

  it('asks for the authenticator code when two-step verification is on', async () => {
    const first = await login({ mobile: DEMO.totp.local, password: DEMO_PASSWORD });
    expect(first.next).toBe('totp');
    expect(first.me).toBeUndefined();
    const me = await loginWithTotp({ challengeId: first.challengeId!, code: '123456' });
    expect(me.user.name).toBe(DEMO.totp.name);
  });

  it('turns problem+json into ApiError with the stable code and Retry-After', async () => {
    const err = await login({ mobile: DEMO.owner.local, password: 'wrong-password' }).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(401);
    expect((err as ApiError).code).toBe('invalid_credentials');

    await startOtp({ mobile: DEMO.fresh.local, purpose: 'login' });
    const limited = (await startOtp({ mobile: DEMO.fresh.local, purpose: 'login' }).catch((e: unknown) => e)) as ApiError;
    expect(limited.code).toBe('rate_limited');
    expect(limited.retryAfter).toBeGreaterThan(0);
  });

  it('sends X-CSRF-Token on mutations only', async () => {
    const s = loginAs(DEMO.owner.mobile);
    const denied = await markNotificationsRead({}).catch((e: unknown) => e);
    expect((denied as ApiError).code).toBe('csrf_failed');
    setCsrfToken(s.csrfToken);
    await expect(markNotificationsRead({})).resolves.toBeUndefined();
    // GETs never need it.
    setCsrfToken(null);
    await expect(getWallet()).resolves.toMatchObject({ currency: 'IRR' });
  });

  it('refreshes a stale CSRF token from /auth/me once and retries', async () => {
    const s = loginAs(DEMO.owner.mobile);
    setCsrfToken('stale');
    const refresher = vi.fn(async () => (await getMe()).csrfToken);
    setCsrfRefresher(refresher);
    await markNotificationsRead({ ids: [] });
    expect(refresher).toHaveBeenCalledTimes(1);
    expect(getCsrfToken()).toBe(s.csrfToken);
    setCsrfRefresher(null);
  });

  it('reports an expired session, but not a wrong password', async () => {
    const listener = vi.fn();
    const off = onSessionProblem(listener);
    await login({ mobile: '09120000000', password: 'nope-nope' }).catch(() => {});
    expect(listener).not.toHaveBeenCalled();
    await getMe().catch(() => {});
    expect(listener).toHaveBeenCalledWith('unauthorized', expect.any(ApiError));
    off();
  });

  it('reports a session without an active account', async () => {
    server.use(
      http.get('*/portal/v1/wallet', () =>
        HttpResponse.json(
          { type: 'x', title: 'Forbidden', status: 403, code: 'no_account' },
          { status: 403, headers: { 'content-type': 'application/problem+json' } },
        ),
      ),
    );
    const listener = vi.fn();
    const off = onSessionProblem(listener);
    await getWallet().catch(() => {});
    expect(listener).toHaveBeenCalledWith('no_account', expect.any(ApiError));
    off();
  });

  it('switches the active account and scopes data to it', async () => {
    const s = loginAs(DEMO.owner.mobile);
    setCsrfToken(s.csrfToken);
    const me = await getMe();
    const other = me.accounts.find((a) => a.accountId !== me.account?.id)!;
    expect(other.role).toBe('developer');
    const switched = await switchAccount({ accountId: other.accountId });
    expect(switched.account?.id).toBe(other.accountId);
    expect(switched.permissions).not.toContain('contacts.read');
    const err = (await listContacts().catch((e: unknown) => e)) as ApiError;
    expect(err.code).toBe('forbidden');
  });

  it('maps network failures to network_error', async () => {
    server.use(http.get('*/portal/v1/auth/me', () => HttpResponse.error()));
    const err = (await getMe().catch((e: unknown) => e)) as ApiError;
    expect(err.code).toBe('network_error');
  });

  it('ends the session on logout', async () => {
    const s = loginAs(DEMO.owner.mobile);
    setCsrfToken(s.csrfToken);
    await logout();
    expect(((await getMe().catch((e: unknown) => e)) as ApiError).code).toBe('unauthorized');
  });
});
