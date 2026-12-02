import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { db } from '@/mocks/db';
import { captureRequests, renderWithProviders } from '@/test/utils';
import { RoutingPage, ruleFormToCreate, ruleFormToPatch } from './routing-page';

const base = {
  name: 'قاعده',
  priority: 10,
  tenantId: '',
  trafficClass: 'any' as const,
  operator: 'any' as const,
  lineNumber: '',
  accountIds: ['a1'],
  exclusive: false,
  enabled: true,
};

describe('routing rule body', () => {
  it('omits "any" conditions on create', () => {
    expect(ruleFormToCreate(base)).toEqual({ name: 'قاعده', priority: 10, accountIds: ['a1'], exclusive: false, enabled: true });
    expect(ruleFormToCreate({ ...base, trafficClass: 'otp', operator: 'mci', lineNumber: '5000123', tenantId: 't1' })).toMatchObject({
      trafficClass: 'otp',
      operator: 'mci',
      lineNumber: '5000123',
      tenantId: 't1',
    });
  });

  it('clears a condition with null on update and sends only changed fields', () => {
    const values = { ...base, trafficClass: 'any' as const, operator: 'irancell' as const, priority: 5 };
    expect(ruleFormToPatch(values, { trafficClass: true, operator: true })).toEqual({ trafficClass: null, operator: 'irancell' });
    expect(ruleFormToPatch({ ...base, lineNumber: '' }, { lineNumber: true, tenantId: true })).toEqual({ lineNumber: null, tenantId: null });
    expect(ruleFormToPatch(values, {})).toEqual({});
  });
});

describe('RoutingPage', () => {
  it('creates a rule with the chosen accounts in order', async () => {
    const user = userEvent.setup();
    const posts = captureRequests('post', '/routing-rules');
    const [first, second] = db.providerAccounts;
    renderWithProviders(<RoutingPage />, { as: 'ops@tekma.dev' });
    await user.click(await screen.findByRole('button', { name: /قاعده جدید/ }));
    const dialog = await screen.findByRole('dialog', { name: 'قاعده مسیریابی جدید' });
    await user.type(within(dialog).getByLabelText(/^نام/), 'ایرانسل از پیشگام');
    await user.click(within(dialog).getByRole('button', { name: 'افزودن قاعده' }));
    expect(await within(dialog).findByText('دست‌کم یک حساب ارائه‌دهنده انتخاب کنید.')).toBeInTheDocument();

    await user.click(within(dialog).getByLabelText(/اپراتور گیرنده/));
    await user.click(await screen.findByRole('option', { name: 'ایرانسل' }));
    await user.click(await within(dialog).findByRole('checkbox', { name: new RegExp(second!.name) }));
    await user.click(within(dialog).getByRole('checkbox', { name: new RegExp(first!.name) }));
    await user.click(within(dialog).getByRole('button', { name: 'افزودن قاعده' }));

    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]!.body).toEqual({
      name: 'ایرانسل از پیشگام',
      priority: 100,
      operator: 'irancell',
      accountIds: [second!.id, first!.id],
      exclusive: false,
      enabled: true,
    });
  });

  it('closes an open circuit breaker by hand', async () => {
    const user = userEvent.setup();
    const posts = captureRequests('post', '/routing/circuits/reset');
    const open = db.messaging.circuits.find((c) => c.state === 'open')!;
    renderWithProviders(<RoutingPage />, { as: 'ops@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'مدارشکن‌ها' });
    const row = (await within(table).findByText('باز (قطع)')).closest('tr')!;
    await user.click(within(row).getByRole('button', { name: /بستن مدار/ }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'بستن مدار' }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]!.body).toEqual({ accountId: open.accountId, scope: open.scope, subject: open.subject });
    await waitFor(() => expect(within(table).queryByText('باز (قطع)')).not.toBeInTheDocument());
  });

  it('is read-only without providers.manage', async () => {
    renderWithProviders(<RoutingPage />, { as: 'readonly@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'قواعد مسیریابی' });
    await waitFor(() => expect(within(table).getAllByRole('row').length).toBeGreaterThan(1));
    expect(screen.queryByRole('button', { name: /قاعده جدید/ })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /بستن مدار/ })).not.toBeInTheDocument();
  });
});
