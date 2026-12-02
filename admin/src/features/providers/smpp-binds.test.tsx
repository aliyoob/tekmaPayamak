import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { db } from '@/mocks/db';
import { captureRequests, renderWithProviders } from '@/test/utils';
import { ProviderDetail } from './providers-pages';
import { SmppBindsCard } from './smpp-binds';

const smppAccounts = () => db.providerAccounts.filter((a) => a.kind === 'smpp');

describe('SmppBindsCard', () => {
  it('shows each bind of an active account with its state and last error', async () => {
    const acc = smppAccounts().find((a) => a.status === 'active')!;
    renderWithProviders(<SmppBindsCard accountId={acc.id} accountActive />, { as: 'readonly@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'وضعیت bindهای SMPP' });
    const rows = within(table).getAllByRole('row').slice(1);
    expect(rows).toHaveLength(2);
    expect(within(rows[0]!).getByText('متصل')).toBeInTheDocument();
    expect(within(rows[0]!).getByText(/TX \(ارسال\)/)).toBeInTheDocument();
    expect(within(rows[1]!).getByText('در انتظار تلاش دوباره')).toBeInTheDocument();
    expect(within(rows[1]!).getByText(/ESME_RBINDFAIL/)).toBeInTheDocument();
    expect(screen.getByText('۱ از ۲ متصل.')).toBeInTheDocument();
    // read_only: no rebind
    expect(screen.queryByRole('button', { name: /اتصال دوباره/ })).not.toBeInTheDocument();
  });

  it('marks binds of a disabled account as stale', async () => {
    const acc = smppAccounts().find((a) => a.status === 'disabled')!;
    renderWithProviders(<SmppBindsCard accountId={acc.id} accountActive={false} />, { as: 'ops@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'وضعیت bindهای SMPP' });
    expect(within(table).getAllByText('قدیمی')).toHaveLength(2);
    expect(within(table).getAllByText('بسته')).toHaveLength(2);
    // The "gateway is down" warning is for active accounts only.
    expect(screen.queryByText('گزارش تازه‌ای از درگاه نرسیده است')).not.toBeInTheDocument();
  });

  it('requests a rebind after confirmation', async () => {
    const user = userEvent.setup();
    const acc = smppAccounts().find((a) => a.status === 'active')!;
    const posts = captureRequests('post', '/provider-accounts/:providerAccountId/smpp/rebind');
    renderWithProviders(<SmppBindsCard accountId={acc.id} accountActive />, { as: 'ops@tekma.dev' });
    await user.click(await screen.findByRole('button', { name: /اتصال دوباره/ }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'اتصال دوباره' }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(db.messaging.rebinds.map((r) => r.accountId)).toEqual([acc.id]);
    await waitFor(() => expect(screen.getAllByText('در حال اتصال').length).toBeGreaterThan(0));
  });
});

describe('ProviderDetail', () => {
  it('shows SMPP connections only on SMPP accounts', async () => {
    const smpp = smppAccounts()[0]!;
    const { unmount } = renderWithProviders(<ProviderDetail accountId={smpp.id} />, { as: 'ops@tekma.dev' });
    expect(await screen.findByText('اتصال‌های SMPP')).toBeInTheDocument();
    unmount();
    const ws = db.providerAccounts.find((a) => a.kind === 'pishgamrayan_ws')!;
    renderWithProviders(<ProviderDetail accountId={ws.id} />, { as: 'ops@tekma.dev' });
    expect(await screen.findByText('پیکربندی')).toBeInTheDocument();
    expect(screen.queryByText('اتصال‌های SMPP')).not.toBeInTheDocument();
  });
});
