import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { db } from '@/mocks/db';
import { renderWithProviders } from '@/test/utils';
import { AdminsPage, RolesPage } from './admins-page';

describe('AdminsPage', () => {
  it('creates an admin and shows the temporary password once', async () => {
    const user = userEvent.setup();
    renderWithProviders(<AdminsPage />, { as: 'admin@tekma.dev' });
    await user.click(await screen.findByRole('button', { name: /ادمین جدید/ }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByLabelText(/نام/), 'مریم کاظمی');
    await user.type(within(dialog).getByLabelText(/ایمیل/), 'maryam@tekma.dev');
    await user.click(within(dialog).getByRole('checkbox', { name: /مالی/ }));
    await user.click(within(dialog).getByRole('button', { name: 'ایجاد ادمین' }));

    const secret = await screen.findByTestId('one-time-secret');
    const created = db.admins.find((a) => a.email === 'maryam@tekma.dev')!;
    expect(secret.textContent).toBe(created.password);
    expect(created).toMatchObject({ roles: ['finance'], mustChangePassword: true, totpEnrolled: false });
  });

  it('does not let an admin change their own roles or status', async () => {
    const user = userEvent.setup();
    renderWithProviders(<AdminsPage />, { as: 'admin@tekma.dev' });
    const me = db.admins.find((a) => a.email === 'admin@tekma.dev')!;
    await user.click(await screen.findByRole('button', { name: `عملیات ${me.name}` }));
    expect(screen.getByRole('menuitem', { name: /خاموش کردن تأیید دومرحله‌ای/ })).toHaveAttribute('data-disabled');
    await user.click(screen.getByRole('menuitem', { name: /ویرایش/ }));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByRole('checkbox', { name: /مدیر کل/ })).toBeDisabled();
  });

  it("turns another admin's two-step verification off (lost device)", async () => {
    const user = userEvent.setup();
    renderWithProviders(<AdminsPage />, { as: 'admin@tekma.dev' });
    const finance = db.admins.find((a) => a.email === 'finance@tekma.dev')!;
    const support = db.admins.find((a) => a.email === 'support@tekma.dev')!;
    const financeRow = (await screen.findByText(finance.name)).closest('tr')!;
    expect(within(financeRow).getByText(/تأیید دومرحله‌ای: روشن/)).toBeInTheDocument();
    const supportRow = screen.getByText(support.name).closest('tr')!;
    expect(within(supportRow).getByText(/تأیید دومرحله‌ای: خاموش/)).toBeInTheDocument();

    // Nothing to turn off for an admin without it.
    await user.click(within(supportRow).getByRole('button', { name: `عملیات ${support.name}` }));
    expect(screen.getByRole('menuitem', { name: /خاموش کردن تأیید دومرحله‌ای/ })).toHaveAttribute('data-disabled');
    await user.keyboard('{Escape}');

    await user.click(within(financeRow).getByRole('button', { name: `عملیات ${finance.name}` }));
    await user.click(screen.getByRole('menuitem', { name: /خاموش کردن تأیید دومرحله‌ای/ }));
    const confirm = await screen.findByRole('alertdialog');
    expect(within(confirm).getByText(/گم کرده است/)).toBeInTheDocument();
    await user.click(within(confirm).getByRole('button', { name: 'خاموش کردن' }));

    await waitFor(() => expect(finance.totpEnrolled).toBe(false));
    await waitFor(() => expect(within(screen.getByText(finance.name).closest('tr')!).getByText(/تأیید دومرحله‌ای: خاموش/)).toBeInTheDocument());
  });

  it('hides management for read-only admins', async () => {
    renderWithProviders(<AdminsPage />, { as: 'readonly@tekma.dev' });
    await screen.findByRole('table', { name: 'ادمین‌ها' });
    await waitFor(() => expect(screen.getAllByRole('row').length).toBeGreaterThan(2));
    expect(screen.queryByRole('button', { name: /ادمین جدید/ })).not.toBeInTheDocument();
  });
});

describe('RolesPage', () => {
  it('renders the role × permission matrix', async () => {
    renderWithProviders(<RolesPage />, { as: 'readonly@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'ماتریس نقش‌ها و مجوزها' });
    const row = within(table)
      .getByRole('rowheader', { name: /مدیریت ادمین‌ها/ })
      .closest('tr')!;
    // only super_admin holds admins.manage
    expect(within(row).getAllByLabelText('دارد')).toHaveLength(1);
  });
});
