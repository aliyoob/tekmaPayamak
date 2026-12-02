import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { db } from '@/mocks/db';
import { navigationState } from '@/test/router';
import { renderWithProviders } from '@/test/utils';
import { OnlinePaymentsPage, OnlinePaymentsTable } from './online-payments';

describe('Online payments', () => {
  it('filters by status from the URL and opens a payment', async () => {
    const user = userEvent.setup();
    navigationState.searchParams = new URLSearchParams('status=paid');
    renderWithProviders(<OnlinePaymentsPage />, { as: 'finance@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'پرداخت‌های آنلاین' });
    const paid = db.kyc.payments.filter((p) => p.status === 'paid');
    await waitFor(() => expect(within(table).getAllByRole('row')).toHaveLength(Math.min(paid.length, 50) + 1));
    expect(within(table).getAllByText('پرداخت‌شده')).toHaveLength(Math.min(paid.length, 50));

    const first = paid[0]!;
    await user.click(within(table).getByRole('button', { name: `جزئیات پرداخت ${first.id.slice(0, 8)}` }));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText('شماره پیگیری بانک')).toBeInTheDocument();
    expect(within(dialog).getByText(first.refNumber!.replace(/\d/g, (d) => '۰۱۲۳۴۵۶۷۸۹'[Number(d)]!))).toBeInTheDocument();
  });

  it('lists only the tenant’s payments on its wallet tab', async () => {
    const tenantId = db.kyc.payments[0]!.tenantId;
    renderWithProviders(<OnlinePaymentsTable tenantId={tenantId} showTenant={false} />, { as: 'readonly@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'پرداخت‌های آنلاین' });
    const mine = db.kyc.payments.filter((p) => p.tenantId === tenantId);
    await waitFor(() => expect(within(table).getAllByRole('row')).toHaveLength(mine.length + 1));
    expect(within(table).queryByRole('columnheader', { name: 'مشتری' })).not.toBeInTheDocument();
  });

  it('is hidden without wallet.read', async () => {
    renderWithProviders(<OnlinePaymentsPage />, { as: 'compliance@tekma.dev' });
    expect(await screen.findByText('دسترسی ندارید')).toBeInTheDocument();
  });
});
