import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { db } from '@/mocks/db';
import { mockRouter, navigationState } from '@/test/router';
import { captureRequests, renderWithProviders } from '@/test/utils';
import { TenantDetail } from './tenant-detail';
import { CreateTenantDialog, TenantsList } from './tenants-list';

describe('TenantsList', () => {
  it('lists tenants with Persian status labels and hides create for read-only admins', async () => {
    renderWithProviders(<TenantsList />, { as: 'readonly@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'فهرست مشتریان' });
    await waitFor(() => expect(within(table).getAllByRole('row').length).toBeGreaterThan(5));
    expect(within(table).getAllByText(/فعال|در انتظار احراز هویت|تعلیق‌شده|بسته‌شده/).length).toBeGreaterThan(0);
    expect(screen.queryByRole('button', { name: /مشتری جدید/ })).not.toBeInTheDocument();
  });

  it('applies the KYC filter from the URL', async () => {
    navigationState.searchParams = new URLSearchParams('kycStatus=pending');
    renderWithProviders(<TenantsList />, { as: 'admin@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'فهرست مشتریان' });
    await waitFor(() => expect(within(table).getAllByText('در انتظار بررسی').length).toBeGreaterThan(0));
    expect(within(table).queryByText('تأییدشده')).not.toBeInTheDocument();
  });
});

describe('CreateTenantDialog', () => {
  it('validates in Persian and posts a normalized mobile', async () => {
    const user = userEvent.setup();
    const posts = captureRequests('post', '/tenants');
    renderWithProviders(<CreateTenantDialog open onOpenChange={() => {}} />, { as: 'support@tekma.dev' });

    await user.click(await screen.findByRole('button', { name: 'ایجاد مشتری' }));
    expect(await screen.findByText('نام باید دست‌کم ۲ نویسه باشد.')).toBeInTheDocument();
    expect(screen.getByText(/شماره موبایل معتبر ایرانی/)).toBeInTheDocument();

    await user.type(screen.getByLabelText(/نام مشتری/), 'شرکت نمونه پارس');
    await user.type(screen.getByLabelText(/موبایل رابط/), '۰۹۱۲ ۳۴۵ ۶۷۸۹');
    await user.type(screen.getByLabelText(/کد ملی/), '۱۲۳۴۵۶۷۸۹۰۱');
    await user.click(screen.getByRole('button', { name: 'ایجاد مشتری' }));

    await waitFor(() => expect(mockRouter.push).toHaveBeenCalledWith(expect.stringMatching(/^\/tenants\/[0-9a-f-]{36}$/)));
    expect(posts[0]?.body).toEqual({
      name: 'شرکت نمونه پارس',
      type: 'company',
      contactMobile: '989123456789',
      nationalId: '12345678901',
      refundUndelivered: false,
    });
  });

  it('shows the duplicate national id conflict in Persian', async () => {
    const user = userEvent.setup();
    const existing = db.tenants.find((t) => t.nationalId)!;
    renderWithProviders(<CreateTenantDialog open onOpenChange={() => {}} />, { as: 'admin@tekma.dev' });
    await user.type(await screen.findByLabelText(/نام مشتری/), 'تکراری');
    await user.type(screen.getByLabelText(/موبایل رابط/), '09121112233');
    await user.type(screen.getByLabelText(/کد ملی/), existing.nationalId!);
    await user.click(screen.getByRole('button', { name: 'ایجاد مشتری' }));
    expect(await screen.findByText('مشتری دیگری با این شناسه/کد ملی ثبت شده است.')).toBeInTheDocument();
  });
});

describe('TenantDetail profile (PATCH sends only changed fields)', () => {
  it('sends the changed field, and null for a cleared override', async () => {
    const user = userEvent.setup();
    const tenant = db.tenants.find((t) => t.dailyMessageLimit !== null)!;
    const patches = captureRequests('patch', '/tenants/:tenantId');
    renderWithProviders(<TenantDetail tenantId={tenant.id} />, { as: 'admin@tekma.dev' });

    const name = await screen.findByLabelText(/نام مشتری/);
    await user.clear(name);
    await user.type(name, 'نام تازه');
    await user.clear(screen.getByLabelText('سقف پیام روزانه'));
    await user.click(screen.getByRole('button', { name: 'ذخیره تغییرات' }));

    await screen.findByText('تغییرات ذخیره شد.', {}, { timeout: 3000 }).catch(() => undefined);
    await waitFor(() => expect(patches).toHaveLength(1));
    expect(patches[0]!.body).toEqual({ name: 'نام تازه', dailyMessageLimit: null });
    expect(db.tenants.find((t) => t.id === tenant.id)).toMatchObject({ name: 'نام تازه', dailyMessageLimit: null });
  });

  it('blocks activation without verified KYC in the status dialog', async () => {
    const user = userEvent.setup();
    const tenant = db.tenants.find((t) => t.kycStatus !== 'verified' && t.status === 'pending_kyc')!;
    renderWithProviders(<TenantDetail tenantId={tenant.id} />, { as: 'admin@tekma.dev' });
    await user.click(await screen.findByRole('button', { name: /تغییر وضعیت/ }));
    await user.click(screen.getByRole('combobox', { name: /وضعیت جدید/ }));
    expect(screen.getByRole('option', { name: /فعال — نیازمند تأیید KYC/ })).toHaveAttribute('aria-disabled', 'true');
  });
});
