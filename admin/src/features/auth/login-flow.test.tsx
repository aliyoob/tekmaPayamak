import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { getCsrfToken } from '@/api/fetcher';
import { db } from '@/mocks/db';
import { DEMO_ACCOUNTS, MOCK_PASSWORD, MOCK_TEMP_PASSWORD } from '@/mocks/demo-accounts';
import { mockRouter, navigationState } from '@/test/router';
import { renderWithProviders } from '@/test/utils';
import { LoginFlow, safeNext } from './login-flow';

async function enterPassword(user: ReturnType<typeof userEvent.setup>, identifier: string, password: string) {
  await user.type(screen.getByLabelText('ایمیل یا شماره موبایل'), identifier);
  await user.type(screen.getByLabelText('رمز عبور'), password);
  await user.click(screen.getByRole('button', { name: 'ادامه' }));
}

/** The seeded admin with two-step verification on (the others log in with the password alone). */
const TOTP_ADMIN = DEMO_ACCOUNTS.find((a) => a.totp)!.email;

describe('LoginFlow', () => {
  it('logs in with the password alone when two-step verification is off (next = done)', async () => {
    navigationState.searchParams = new URLSearchParams('next=/tenants');
    const user = userEvent.setup();
    const { queryClient } = renderWithProviders(<LoginFlow />);

    await enterPassword(user, 'admin@tekma.dev', MOCK_PASSWORD);

    await waitFor(() => expect(mockRouter.replace).toHaveBeenCalledWith('/tenants'));
    expect(screen.queryByLabelText('کد شش‌رقمی برنامه احراز هویت')).not.toBeInTheDocument();
    expect(getCsrfToken()).toBeTruthy();
    expect(queryClient.getQueryData(['/admin/v1/auth/me'])).toMatchObject({ admin: { email: 'admin@tekma.dev' }, mustChangePassword: false });
  });

  it('sends a temporary password straight to the password change (next = done)', async () => {
    const user = userEvent.setup();
    renderWithProviders(<LoginFlow />);
    await enterPassword(user, 'new@tekma.dev', MOCK_TEMP_PASSWORD);
    await waitFor(() => expect(mockRouter.replace).toHaveBeenCalledWith('/change-password'));
    expect(screen.queryByText('فعال‌سازی تأیید دومرحله‌ای')).not.toBeInTheDocument();
  });

  it('logs in with password + TOTP and goes to the requested page', async () => {
    navigationState.searchParams = new URLSearchParams('next=/tenants');
    const user = userEvent.setup();
    const { queryClient } = renderWithProviders(<LoginFlow />);

    await enterPassword(user, TOTP_ADMIN, MOCK_PASSWORD);
    const code = await screen.findByLabelText('کد شش‌رقمی برنامه احراز هویت');
    expect(mockRouter.replace).not.toHaveBeenCalled();
    // Persian digits typed on a Persian keyboard are accepted.
    await user.type(code, '۱۲۳۴۵۶');
    await user.click(screen.getByRole('button', { name: 'ورود' }));

    await waitFor(() => expect(mockRouter.replace).toHaveBeenCalledWith('/tenants'));
    expect(getCsrfToken()).toBeTruthy();
    expect(queryClient.getQueryData(['/admin/v1/auth/me'])).toMatchObject({ admin: { email: TOTP_ADMIN } });
  });

  it('shows a Persian message for wrong credentials', async () => {
    const user = userEvent.setup();
    renderWithProviders(<LoginFlow />);
    await enterPassword(user, 'admin@tekma.dev', 'wrong-password');
    expect(await screen.findByText('نام کاربری یا رمز عبور نادرست است.')).toBeInTheDocument();
  });

  it('rejects a wrong TOTP code and stays on the code step', async () => {
    const user = userEvent.setup();
    renderWithProviders(<LoginFlow />);
    await enterPassword(user, TOTP_ADMIN, MOCK_PASSWORD);
    await user.type(await screen.findByLabelText('کد شش‌رقمی برنامه احراز هویت'), '000000');
    await user.click(screen.getByRole('button', { name: 'ورود' }));
    expect(await screen.findByText('کد تأیید نادرست است.')).toBeInTheDocument();
    expect(mockRouter.replace).not.toHaveBeenCalled();
  });

  it('enrolls TOTP with a QR code when the settings require it, then forces the password change', async () => {
    db.settings.requireAdminTotp = true;
    const user = userEvent.setup();
    renderWithProviders(<LoginFlow />);
    await enterPassword(user, 'new@tekma.dev', MOCK_TEMP_PASSWORD);

    expect(await screen.findByText('فعال‌سازی تأیید دومرحله‌ای')).toBeInTheDocument();
    expect(screen.getByText(/اجباری کرده است/)).toBeInTheDocument();
    expect(await screen.findByTitle('کد QR فعال‌سازی تأیید دومرحله‌ای')).toBeInTheDocument();
    expect(screen.getByText(/JBSW Y3DP/)).toBeInTheDocument();

    await user.type(screen.getByLabelText('نخستین کد شش‌رقمی برنامه'), '654321');
    await user.click(screen.getByRole('button', { name: 'فعال‌سازی و ورود' }));
    await waitFor(() => expect(mockRouter.replace).toHaveBeenCalledWith('/change-password'));
    expect(db.admins.find((a) => a.email === 'new@tekma.dev')!.totpEnrolled).toBe(true);
  });

  it('validates the code length before calling the API', async () => {
    const user = userEvent.setup();
    renderWithProviders(<LoginFlow />);
    await enterPassword(user, TOTP_ADMIN, MOCK_PASSWORD);
    await user.type(await screen.findByLabelText('کد شش‌رقمی برنامه احراز هویت'), '123');
    await user.click(screen.getByRole('button', { name: 'ورود' }));
    expect(await screen.findByText('کد باید شش رقم باشد.')).toBeInTheDocument();
  });
});

describe('safeNext', () => {
  it('only allows same-origin paths', () => {
    expect(safeNext('/tenants?status=active')).toBe('/tenants?status=active');
    expect(safeNext('//evil.example')).toBe('/');
    expect(safeNext('https://evil.example')).toBe('/');
    expect(safeNext('/login')).toBe('/');
    expect(safeNext(null)).toBe('/');
  });
});
