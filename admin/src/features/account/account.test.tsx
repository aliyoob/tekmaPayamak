import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { db, DEMO_ACCOUNTS, MOCK_PASSWORD } from '@/mocks/db';
import { captureRequests, renderWithProviders } from '@/test/utils';
import { AccountPage } from './account-page';

const adminOf = (email: string) => db.admins.find((a) => a.email === email)!;
/** Seeded with two-step verification on; finance cannot read settings. */
const TOTP_ADMIN = DEMO_ACCOUNTS.find((a) => a.totp)!.email;

describe('AccountPage — two-step verification', () => {
  it('turns two-step verification on: QR + secret, wrong code, then the right one', async () => {
    const user = userEvent.setup();
    const confirms = captureRequests('post', '/auth/totp/confirm');
    renderWithProviders(<AccountPage />, { as: 'admin@tekma.dev' });

    expect(await screen.findByTestId('totp-status')).toHaveTextContent('خاموش است');
    await user.click(screen.getByRole('button', { name: /روشن کردن تأیید دومرحله‌ای/ }));

    const dialog = await screen.findByRole('dialog', { name: 'روشن کردن تأیید دومرحله‌ای' });
    expect(await within(dialog).findByTitle('کد QR فعال‌سازی تأیید دومرحله‌ای')).toBeInTheDocument();
    const secret = adminOf('admin@tekma.dev').pendingTotpSecret!;
    expect(within(dialog).getByText(secret.replace(/(.{4})/g, '$1 ').trim())).toBeInTheDocument();

    // Local check first: no request for an incomplete code.
    const code = within(dialog).getByLabelText('کد شش‌رقمی برنامه');
    await user.type(code, '۱۲۳');
    await user.click(within(dialog).getByRole('button', { name: 'تأیید و روشن کردن' }));
    expect(await within(dialog).findByText('کد باید شش رقم باشد.')).toBeInTheDocument();
    expect(confirms).toHaveLength(0);

    // 000000 is the mock's wrong code → 422 invalid_code on the field, still off.
    await user.clear(code);
    await user.type(code, '000000');
    await user.click(within(dialog).getByRole('button', { name: 'تأیید و روشن کردن' }));
    expect(await within(dialog).findByText('کد تأیید نادرست است.')).toBeInTheDocument();
    expect(code).toHaveValue('');
    expect(adminOf('admin@tekma.dev').totpEnrolled).toBe(false);

    await user.type(code, '۶۵۴۳۲۱');
    await user.click(within(dialog).getByRole('button', { name: 'تأیید و روشن کردن' }));

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(confirms.at(-1)!.body).toEqual({ code: '654321' });
    expect(adminOf('admin@tekma.dev').totpEnrolled).toBe(true);
    // /auth/me is refetched, so the card shows the new state.
    await waitFor(() => expect(screen.getByTestId('totp-status')).toHaveTextContent('روشن است'));
    expect(screen.getByRole('button', { name: /خاموش کردن تأیید دومرحله‌ای/ })).toBeInTheDocument();
  });

  it('turns two-step verification off with the current password', async () => {
    const user = userEvent.setup();
    renderWithProviders(<AccountPage />, { as: TOTP_ADMIN });

    expect(await screen.findByTestId('totp-status')).toHaveTextContent('روشن است');
    await user.click(screen.getByRole('button', { name: /خاموش کردن تأیید دومرحله‌ای/ }));
    const dialog = await screen.findByRole('dialog', { name: 'خاموش کردن تأیید دومرحله‌ای' });

    await user.click(within(dialog).getByRole('button', { name: 'خاموش کردن' }));
    expect(await within(dialog).findByText('رمز عبور فعلی را وارد کنید.')).toBeInTheDocument();

    const password = within(dialog).getByLabelText('رمز عبور فعلی');
    await user.type(password, 'not-my-password');
    await user.click(within(dialog).getByRole('button', { name: 'خاموش کردن' }));
    expect(await within(dialog).findByText('رمز عبور فعلی نادرست است.')).toBeInTheDocument();
    expect(adminOf(TOTP_ADMIN).totpEnrolled).toBe(true);

    await user.clear(password);
    await user.type(password, MOCK_PASSWORD);
    await user.click(within(dialog).getByRole('button', { name: 'خاموش کردن' }));

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(adminOf(TOTP_ADMIN).totpEnrolled).toBe(false);
    await waitFor(() => expect(screen.getByTestId('totp-status')).toHaveTextContent('خاموش است'));
  });

  it('explains totp_required when the settings make two-step verification mandatory', async () => {
    db.settings.requireAdminTotp = true;
    const user = userEvent.setup();
    // Without settings.read the page cannot know in advance: the server's 409 says so.
    renderWithProviders(<AccountPage />, { as: TOTP_ADMIN });

    await user.click(await screen.findByRole('button', { name: /خاموش کردن تأیید دومرحله‌ای/ }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByLabelText('رمز عبور فعلی'), MOCK_PASSWORD);
    await user.click(within(dialog).getByRole('button', { name: 'خاموش کردن' }));

    expect(await within(dialog).findByText('تأیید دومرحله‌ای اجباری است')).toBeInTheDocument();
    expect(within(dialog).getByText(/تنظیمات سامانه تأیید دومرحله‌ای را برای همه ادمین‌ها اجباری کرده است/)).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: 'خاموش کردن' })).toBeDisabled();
    expect(adminOf(TOTP_ADMIN).totpEnrolled).toBe(true);
  });

  it('hides the off switch when the admin can see that the setting makes it mandatory', async () => {
    db.settings.requireAdminTotp = true;
    adminOf('admin@tekma.dev').totpEnrolled = true;
    renderWithProviders(<AccountPage />, { as: 'admin@tekma.dev' });

    expect(await screen.findByText(/خاموش کردن آن ممکن نیست/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /خاموش کردن تأیید دومرحله‌ای/ })).not.toBeInTheDocument();
  });

  it('links to the existing password change page', async () => {
    renderWithProviders(<AccountPage />, { as: 'support@tekma.dev' });
    expect(await screen.findByRole('link', { name: /تغییر رمز عبور/ })).toHaveAttribute('href', '/change-password');
  });
});
