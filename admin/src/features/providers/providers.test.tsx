import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { ProviderConfig } from '@/api/core/model';
import { db } from '@/mocks/db';
import { captureRequests, renderWithProviders } from '@/test/utils';
import { configToForm, endpointOf, formToConfig, OFFICIAL_PISHGAM_URL } from './provider-config';
import { ProviderAccountForm } from './provider-form';
import { ProviderDetail } from './providers-pages';

describe('provider config model', () => {
  it('round-trips each kind and omits empty optional keys', () => {
    const ws: ProviderConfig = { kind: 'pishgamrayan_ws', timeoutSeconds: 20 };
    expect(formToConfig(configToForm(ws))).toEqual(ws);
    expect(formToConfig({ kind: 'pishgamrayan_smart', baseUrl: '', timeoutSeconds: null })).toEqual({ kind: 'pishgamrayan_smart' });

    const smpp: ProviderConfig = { kind: 'smpp', host: 'smsc.example', port: 2775, systemId: 'id1', bindType: 'tx_rx', concatMode: 'sar' };
    expect(formToConfig(configToForm(smpp))).toMatchObject(smpp);

    const fake = formToConfig({
      kind: 'fake',
      autoDeliver: false,
      autoDeliverAfter: '',
      reject: [{ msisdn: '09120000000', status: 'REJECTED_BLACKLIST' }],
      maxRecipientsPerCall: null,
      maxTotalParts: 0,
      inboundPageSize: null,
    });
    // autoDeliver: false must be sent explicitly (the fake keeps its running value for absent keys).
    expect(fake).toEqual({ kind: 'fake', autoDeliver: false, maxTotalParts: 0, reject: { '989120000000': 'REJECTED_BLACKLIST' } });
  });

  it('identifies the endpoint a secret belongs to', () => {
    expect(endpointOf({ kind: 'pishgamrayan_ws' })).toBe(OFFICIAL_PISHGAM_URL);
    expect(endpointOf({ kind: 'pishgamrayan_ws', baseUrl: `${OFFICIAL_PISHGAM_URL}/` })).toBe(OFFICIAL_PISHGAM_URL);
    expect(endpointOf({ kind: 'smpp', host: 'h', port: 2776, systemId: 's' })).toBe('h:2776/s');
  });
});

describe('ProviderAccountForm', () => {
  it('requires the secret when the endpoint changes', async () => {
    const user = userEvent.setup();
    const account = db.providerAccounts.find((a) => a.kind === 'pishgamrayan_ws')!;
    const patches = captureRequests('patch', '/provider-accounts/:providerAccountId');
    renderWithProviders(<ProviderAccountForm account={account} onDone={() => {}} />, { as: 'ops@tekma.dev' });

    await user.type(await screen.findByLabelText('نشانی وب‌سرویس'), 'http://127.0.0.1:8084');
    await user.click(screen.getByRole('button', { name: 'ذخیره تغییرات' }));
    expect(await screen.findByText(/باید توکن یا رمز را هم دوباره وارد کنید/)).toBeInTheDocument();
    expect(patches).toHaveLength(0);

    await user.type(screen.getByLabelText(/توکن وب‌سرویس جدید/), 'new-token');
    await user.click(screen.getByRole('button', { name: 'ذخیره تغییرات' }));
    await waitFor(() => expect(patches).toHaveLength(1));
    expect(patches[0]!.body).toEqual({ config: { kind: 'pishgamrayan_ws', baseUrl: 'http://127.0.0.1:8084', timeoutSeconds: 30 }, secret: 'new-token' });
  });

  it('shows base_url_not_allowed on the URL field', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ProviderAccountForm onDone={() => {}} />, { as: 'ops@tekma.dev' });
    await user.type(await screen.findByLabelText(/نام حساب/), 'پیشگام دوم');
    await user.type(screen.getByLabelText('نشانی وب‌سرویس'), 'https://evil.example');
    await user.type(screen.getByLabelText(/توکن وب‌سرویس/), 'tok');
    await user.click(screen.getByRole('button', { name: 'ایجاد حساب' }));
    expect(await screen.findByText('این نشانی وب‌سرویس در فهرست مجاز سرور نیست.')).toBeInTheDocument();
  });
});

describe('ProviderDetail', () => {
  it('runs a check and shows the egress IP', async () => {
    const user = userEvent.setup();
    const account = db.providerAccounts.find((a) => a.kind === 'pishgamrayan_ws')!;
    renderWithProviders(<ProviderDetail accountId={account.id} />, { as: 'ops@tekma.dev' });
    await user.click(await screen.findByRole('button', { name: /بررسی اتصال/ }));
    expect(await screen.findByText('اتصال و احراز هویت موفق')).toBeInTheDocument();
    expect(screen.getAllByText('185.112.36.14').length).toBeGreaterThan(0);
  });

  it('disables check and test send for gateway-only (SMPP) accounts', async () => {
    const account = db.providerAccounts.find((a) => a.kind === 'smpp')!;
    renderWithProviders(<ProviderDetail accountId={account.id} />, { as: 'ops@tekma.dev' });
    await waitFor(() => expect(screen.getByRole('button', { name: /بررسی اتصال/ })).toBeDisabled());
    expect(screen.getByRole('button', { name: /ارسال آزمایشی/ })).toBeDisabled();
  });
});
