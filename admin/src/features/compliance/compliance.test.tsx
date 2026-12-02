import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vitest';
import { db } from '@/mocks/db';
import { server } from '@/mocks/server';
import { navigationState } from '@/test/router';
import { captureRequests, renderWithProviders } from '@/test/utils';
import { BlacklistPage } from './blacklist-page';
import { ContentRuleForm, ContentRulesPage } from './content-rules-page';

describe('BlacklistPage', () => {
  it('adds a number typed in Persian digits in canonical form', async () => {
    const user = userEvent.setup();
    const posts = captureRequests('post', '/blacklist');
    renderWithProviders(<BlacklistPage />, { as: 'compliance@tekma.dev' });
    await user.click(await screen.findByRole('button', { name: /افزودن شماره/ }));
    const dialog = await screen.findByRole('dialog', { name: 'افزودن به لیست سیاه' });

    await user.type(within(dialog).getByLabelText(/شماره موبایل/), '۰۲۱۲۲۳۳۴۴۵۵');
    await user.click(within(dialog).getByRole('button', { name: 'افزودن به لیست سیاه' }));
    expect(await within(dialog).findByText(/شماره موبایل ایران نامعتبر است/)).toBeInTheDocument();
    expect(posts).toHaveLength(0);

    await user.clear(within(dialog).getByLabelText(/شماره موبایل/));
    await user.type(within(dialog).getByLabelText(/شماره موبایل/), '۰۹۳۵ ۱۱۱ ۲۲۳۳');
    await user.type(within(dialog).getByLabelText('دلیل'), 'شکایت مشترک');
    await user.click(within(dialog).getByRole('button', { name: 'افزودن به لیست سیاه' }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]!.body).toEqual({ msisdn: '989351112233', reason: 'شکایت مشترک' });
    expect(db.messaging.blacklist[0]!.msisdn).toBe('989351112233');
  });

  it('puts the server field error on the number field', async () => {
    const user = userEvent.setup();
    server.use(
      http.post('*/admin/v1/blacklist', () =>
        HttpResponse.json(
          {
            type: 'x',
            title: 'Validation failed',
            status: 422,
            code: 'validation_failed',
            errors: [{ field: 'msisdn', code: 'invalid_number', message: 'not an Iranian mobile number' }],
          },
          { status: 422, headers: { 'Content-Type': 'application/problem+json' } },
        ),
      ),
    );
    renderWithProviders(<BlacklistPage />, { as: 'admin@tekma.dev' });
    await user.click(await screen.findByRole('button', { name: /افزودن شماره/ }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByLabelText(/شماره موبایل/), '09121234567');
    await user.click(within(dialog).getByRole('button', { name: 'افزودن به لیست سیاه' }));
    expect(await within(dialog).findByText('شماره موبایل ایران نامعتبر است.')).toBeInTheDocument();
  });

  it('removes an entry after confirmation, and is read-only without moderation.review', async () => {
    const user = userEvent.setup();
    const entry = db.messaging.blacklist[0]!;
    const deletes = captureRequests('delete', '/blacklist/:msisdn');
    const { unmount } = renderWithProviders(<BlacklistPage />, { as: 'compliance@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'لیست سیاه سراسری' });
    const remove = await within(table).findAllByRole('button', { name: /حذف .* از لیست سیاه/ });
    await user.click(remove[0]!);
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'حذف' }));
    await waitFor(() => expect(deletes).toHaveLength(1));
    expect(db.messaging.blacklist.some((b) => b.msisdn === entry.msisdn)).toBe(false);
    unmount();

    renderWithProviders(<BlacklistPage />, { as: 'readonly@tekma.dev' });
    const ro = await screen.findByRole('table', { name: 'لیست سیاه سراسری' });
    await waitFor(() => expect(within(ro).getAllByRole('row').length).toBeGreaterThan(2));
    expect(screen.queryByRole('button', { name: /افزودن شماره/ })).not.toBeInTheDocument();
    expect(within(ro).queryByRole('button', { name: /حذف/ })).not.toBeInTheDocument();
  });

  it('lists opt-outs on its tab', async () => {
    navigationState.searchParams = new URLSearchParams('tab=optouts');
    renderWithProviders(<BlacklistPage />, { as: 'support@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'انصراف از تبلیغات (لغو۱۱)' });
    await waitFor(() => expect(within(table).getAllByText('پاسخ لغو۱۱').length).toBeGreaterThan(0));
  });
});

describe('Content rules', () => {
  it('shows an invalid regex on the pattern field (errors[] from the spec)', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ContentRuleForm onDone={() => {}} />, { as: 'compliance@tekma.dev' });
    await user.type(await screen.findByLabelText(/^نام/), 'الگوی خراب');
    await user.click(screen.getByLabelText('نوع تطبیق'));
    await user.click(await screen.findByRole('option', { name: 'عبارت منظم (RE2)' }));
    await user.type(screen.getByLabelText(/^الگو/), '(abc');
    await user.click(screen.getByRole('button', { name: 'افزودن قاعده' }));
    expect(await screen.findByText('عبارت منظم معتبر نیست (نحو RE2 زبان Go).')).toBeInTheDocument();
  });

  it('maps a bare validation_failed on a regex rule to the pattern field', async () => {
    const user = userEvent.setup();
    server.use(
      http.post('*/admin/v1/content-rules', () =>
        HttpResponse.json(
          { type: 'x', title: 'Validation failed', status: 422, code: 'validation_failed', detail: 'pattern is not a valid regular expression' },
          { status: 422, headers: { 'Content-Type': 'application/problem+json' } },
        ),
      ),
    );
    renderWithProviders(<ContentRuleForm onDone={() => {}} />, { as: 'admin@tekma.dev' });
    await user.type(await screen.findByLabelText(/^نام/), 'خراب');
    await user.click(screen.getByLabelText('نوع تطبیق'));
    await user.click(await screen.findByRole('option', { name: 'عبارت منظم (RE2)' }));
    await user.type(screen.getByLabelText(/^الگو/), '(?<x');
    await user.click(screen.getByRole('button', { name: 'افزودن قاعده' }));
    expect(await screen.findByText('عبارت منظم معتبر نیست (نحو RE2 زبان Go).')).toBeInTheDocument();
  });

  it('toggles a rule with a PATCH of `enabled` only', async () => {
    const user = userEvent.setup();
    const rule = db.messaging.contentRules.find((r) => r.enabled)!;
    const patches = captureRequests('patch', '/content-rules/:ruleId');
    renderWithProviders(<ContentRulesPage />, { as: 'compliance@tekma.dev' });
    await user.click(await screen.findByRole('switch', { name: `غیرفعال کردن قاعده ${rule.name}` }));
    await waitFor(() => expect(patches).toHaveLength(1));
    expect(patches[0]!.body).toEqual({ enabled: false });
  });

  it('edits only the changed fields', async () => {
    const user = userEvent.setup();
    const rule = db.messaging.contentRules[0]!;
    const patches = captureRequests('patch', '/content-rules/:ruleId');
    renderWithProviders(<ContentRuleForm rule={rule} onDone={() => {}} />, { as: 'compliance@tekma.dev' });
    const name = await screen.findByLabelText(/^نام/);
    await user.clear(name);
    await user.type(name, 'قمار آنلاین');
    await user.click(screen.getByRole('button', { name: 'ذخیره تغییرات' }));
    await waitFor(() => expect(patches).toHaveLength(1));
    expect(patches[0]!.body).toEqual({ name: 'قمار آنلاین' });
  });
});
