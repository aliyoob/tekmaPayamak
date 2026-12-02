import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { db } from '@/mocks/db';
import { captureRequests, renderWithProviders } from '@/test/utils';
import { TopupsTable } from './approval-tables';
import { CreateAdjustmentDialog, CreateTopupDialog } from './wallet-forms';

const admin = () => db.admins.find((a) => a.email === 'admin@tekma.dev')!;
const finance = () => db.admins.find((a) => a.email === 'finance@tekma.dev')!;

describe('top-up four-eyes', () => {
  it('disables deciding your own request', async () => {
    const own = db.topups.find((t) => t.status === 'pending' && t.createdBy === admin().id)!;
    renderWithProviders(<TopupsTable status="pending" tenantId={own.tenantId} />, { as: 'admin@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'شارژهای دستی' });
    await waitFor(() => expect(within(table).getAllByRole('button', { name: /بررسی/ }).length).toBeGreaterThan(0));
    const ownRow = within(table)
      .getAllByRole('row')
      .find((r) => within(r).queryByText('شما'))!;
    expect(within(ownRow).getByRole('button', { name: /بررسی/ })).toBeDisabled();
  });

  it('shows the four_eyes_violation answer in Persian (approver created by the requester)', async () => {
    const user = userEvent.setup();
    // finance@ was created by admin@, so it may not decide admin@'s requests.
    const t = db.topups.find((x) => x.status === 'pending' && x.createdBy === admin().id)!;
    expect(finance().createdBy).toBe(admin().id);
    renderWithProviders(<TopupsTable status="pending" tenantId={t.tenantId} />, { as: 'finance@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'شارژهای دستی' });
    const button = await within(table).findAllByRole('button', { name: /بررسی/ });
    await user.click(button[0]!);
    await user.click(await screen.findByRole('button', { name: 'ثبت تصمیم' }));
    expect(await screen.findByText(/طبق قاعده چهارچشم/)).toBeInTheDocument();
  });

  it('requires a note to reject, then approves another admin’s request and credits the wallet', async () => {
    const user = userEvent.setup();
    const t = db.topups.find((x) => x.status === 'pending' && x.createdBy === finance().id)!;
    const before = db.wallets[t.tenantId]!.available;
    renderWithProviders(<TopupsTable status="pending" tenantId={t.tenantId} />, { as: 'admin@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'شارژهای دستی' });
    const rows = await within(table).findAllByRole('button', { name: /بررسی/ });
    await user.click(rows.find((b) => !b.hasAttribute('disabled'))!);

    await user.click(await screen.findByRole('radio', { name: /رد/ }));
    await user.click(screen.getByRole('button', { name: 'ثبت تصمیم' }));
    expect(await screen.findByText('برای رد، دلیل را (حداقل ۳ حرف) بنویسید.')).toBeInTheDocument();

    await user.click(screen.getByRole('radio', { name: /تأیید و واریز/ }));
    await user.click(screen.getByRole('button', { name: 'ثبت تصمیم' }));
    await waitFor(() => expect(db.topups.find((x) => x.id === t.id)?.status).toBe('approved'));
    expect(db.wallets[t.tenantId]!.available).toBe(before + t.amount);
  });
});

describe('create forms', () => {
  it('sends an Idempotency-Key and rial amounts from toman input', async () => {
    const user = userEvent.setup();
    const tenant = db.tenants.find((t) => t.status === 'active')!;
    const posts = captureRequests('post', '/topups');
    renderWithProviders(<CreateTopupDialog open onOpenChange={() => {}} tenantId={tenant.id} />, { as: 'finance@tekma.dev' });

    await user.type(await screen.findByLabelText(/مبلغ/), '۱۲٬۵۰۰');
    expect(screen.getByText(/معادل ۱۲۵٬۰۰۰ ریال/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'ثبت شارژ' }));
    expect(await screen.findByText('برای واریز بانکی و کارت‌خوان، شماره پیگیری الزامی است.')).toBeInTheDocument();

    await user.type(screen.getByLabelText(/شماره پیگیری/), '۹۸۷۶۵۴۳۲۱۰');
    await user.click(screen.getByRole('button', { name: 'ثبت شارژ' }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]!.body).toEqual({ tenantId: tenant.id, amount: 125_000, method: 'bank_transfer', reference: '9876543210' });
    expect(posts[0]!.headers.get('Idempotency-Key')).toMatch(/^[0-9a-f-]{36}$/);
    expect(posts[0]!.headers.get('X-CSRF-Token')).toBeTruthy();
  });

  it('sends a debit adjustment as a negative amount', async () => {
    const user = userEvent.setup();
    const tenant = db.tenants.find((t) => t.status === 'active')!;
    const posts = captureRequests('post', '/adjustments');
    renderWithProviders(<CreateAdjustmentDialog open onOpenChange={() => {}} tenantId={tenant.id} />, { as: 'finance@tekma.dev' });
    await user.click(await screen.findByRole('combobox', { name: 'نوع' }));
    await user.click(await screen.findByRole('option', { name: /کسر از موجودی/ }));
    await user.type(screen.getByLabelText(/مبلغ/), '500');
    await user.type(screen.getByLabelText(/دلیل/), 'اصلاح کسر تکراری');
    await user.click(screen.getByRole('button', { name: 'ثبت اصلاحیه' }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]!.body).toMatchObject({ amount: -5000, reason: 'اصلاح کسر تکراری' });
  });
});
