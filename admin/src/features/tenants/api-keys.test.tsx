import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { db } from '@/mocks/db';
import { captureRequests, renderWithProviders } from '@/test/utils';
import { ApiKeysTab, parseIpList } from './api-keys-tab';

describe('ApiKeysTab', () => {
  it('issues a key and shows the secret once, closable only after confirming', async () => {
    const user = userEvent.setup();
    const tenant = db.tenants.find((t) => t.status === 'active')!;
    const posts = captureRequests('post', '/tenants/:tenantId/api-keys');
    renderWithProviders(<ApiKeysTab tenant={tenant} />, { as: 'support@tekma.dev' });

    await user.click(await screen.findByRole('button', { name: /صدور کلید/ }));
    await user.type(screen.getByLabelText(/نام کلید/), 'سرور تست');
    await user.click(screen.getByRole('switch', { name: /کلید واقعی/ }));
    await user.type(screen.getByLabelText('IPهای مجاز'), '10.0.0.0/8{enter}bad-ip');
    await user.click(screen.getByRole('button', { name: 'صدور کلید' }));
    expect(await screen.findByText(/نشانی نامعتبر: bad-ip/)).toBeInTheDocument();

    await user.clear(screen.getByLabelText('IPهای مجاز'));
    await user.type(screen.getByLabelText('IPهای مجاز'), '10.0.0.0/8');
    await user.click(screen.getByRole('button', { name: 'صدور کلید' }));

    const secret = await screen.findByTestId('one-time-secret');
    expect(secret.textContent).toMatch(/^sk_test_/);
    expect(posts[0]!.body).toMatchObject({ name: 'سرور تست', live: false, allowedIps: ['10.0.0.0/8'] });

    const dialog = screen.getByRole('dialog', { name: 'کلید API صادر شد' });
    const close = within(dialog).getByRole('button', { name: 'بستن' });
    expect(close).toBeDisabled();
    await user.click(within(dialog).getByRole('checkbox', { name: 'مقدار را ذخیره کردم' }));
    await user.click(close);
    await waitFor(() => expect(screen.queryByTestId('one-time-secret')).not.toBeInTheDocument());
  });

  it('hides management actions without apikeys.manage', async () => {
    const tenant = db.apiKeys[0] ? db.tenants.find((t) => t.id === db.apiKeys[0]!.tenantId)! : db.tenants[0]!;
    renderWithProviders(<ApiKeysTab tenant={tenant} />, { as: 'readonly@tekma.dev' });
    await screen.findByRole('table', { name: 'کلیدهای API مشتری' });
    expect(screen.queryByRole('button', { name: /صدور کلید/ })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /عملیات کلید/ })).not.toBeInTheDocument();
  });
});

describe('parseIpList', () => {
  it('accepts IPv4/IPv6 with optional CIDR, separated by lines, commas or spaces', () => {
    expect(parseIpList('1.2.3.4, 10.0.0.0/8\n2001:db8::/32')).toEqual({ ips: ['1.2.3.4', '10.0.0.0/8', '2001:db8::/32'], invalid: [] });
    expect(parseIpList('300.1.1.1 abc').invalid).toEqual(['300.1.1.1', 'abc']);
  });
});
