import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { MOCK_TEMP_PASSWORD } from '@/mocks/demo-accounts';
import { mockRouter } from '@/test/router';
import { renderWithProviders } from '@/test/utils';
import { ChangePasswordForm } from './change-password-form';

describe('ChangePasswordForm (forced change after a temporary password)', () => {
  it('explains the forced change and validates locally', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ChangePasswordForm />, { as: 'new@tekma.dev' });
    expect(await screen.findByText('تغییر رمز موقت')).toBeInTheDocument();

    await user.type(screen.getByLabelText('رمز موقت'), MOCK_TEMP_PASSWORD);
    await user.type(screen.getByLabelText('رمز جدید'), 'short');
    await user.type(screen.getByLabelText('تکرار رمز جدید'), 'different');
    await user.click(screen.getByRole('button', { name: 'ذخیره رمز جدید' }));

    expect(await screen.findByText('رمز جدید باید دست‌کم ۱۲ نویسه باشد.')).toBeInTheDocument();
    expect(screen.getByText('تکرار رمز با رمز جدید یکسان نیست.')).toBeInTheDocument();
  });

  it('maps invalid_current_password to the current-password field', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ChangePasswordForm />, { as: 'new@tekma.dev' });
    await user.type(await screen.findByLabelText('رمز موقت'), 'not-the-temp-password');
    await user.type(screen.getByLabelText('رمز جدید'), 'a-long-new-passphrase');
    await user.type(screen.getByLabelText('تکرار رمز جدید'), 'a-long-new-passphrase');
    await user.click(screen.getByRole('button', { name: 'ذخیره رمز جدید' }));
    expect(await screen.findByText('رمز عبور فعلی نادرست است.')).toBeInTheDocument();
  });

  it('changes the password and enters the panel', async () => {
    const user = userEvent.setup();
    const { queryClient } = renderWithProviders(<ChangePasswordForm />, { as: 'new@tekma.dev' });
    await user.type(await screen.findByLabelText('رمز موقت'), MOCK_TEMP_PASSWORD);
    await user.type(screen.getByLabelText('رمز جدید'), 'a-long-new-passphrase');
    await user.type(screen.getByLabelText('تکرار رمز جدید'), 'a-long-new-passphrase');
    await user.click(screen.getByRole('button', { name: 'ذخیره رمز جدید' }));
    await waitFor(() => expect(mockRouter.replace).toHaveBeenCalledWith('/'));
    expect(queryClient.getQueryData(['/admin/v1/auth/me'])).toMatchObject({ mustChangePassword: false });
  });
});
