import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { db } from '@/mocks/db';
import { navigationState } from '@/test/router';
import { captureRequests, renderWithProviders } from '@/test/utils';
import { WebhookEndpointsPanel, WebhooksPage } from './webhooks-page';

describe('Webhook endpoints', () => {
  it('creates an endpoint for a tenant and shows the secret once', async () => {
    const user = userEvent.setup();
    const tenant = db.tenants.find((t) => t.status === 'active')!;
    const posts = captureRequests('post', '/webhook-endpoints');
    renderWithProviders(<WebhookEndpointsPanel tenantId={tenant.id} />, { as: 'support@tekma.dev' });
    await user.click(await screen.findByRole('button', { name: /وب‌هوک جدید/ }));
    const dialog = await screen.findByRole('dialog', { name: 'وب‌هوک جدید' });

    await user.type(within(dialog).getByLabelText(/نشانی/), 'http://crm.example.ir/hook');
    await user.click(within(dialog).getByRole('button', { name: 'ایجاد وب‌هوک' }));
    expect(await within(dialog).findByText(/نشانی کامل با https وارد کنید/)).toBeInTheDocument();

    await user.clear(within(dialog).getByLabelText(/نشانی/));
    await user.type(within(dialog).getByLabelText(/نشانی/), 'https://crm.example.ir/hook');
    await user.click(within(dialog).getByRole('checkbox', { name: /دریافت پیام ورودی/ }));
    await user.click(within(dialog).getByRole('button', { name: 'ایجاد وب‌هوک' }));

    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]!.body).toEqual({
      tenantId: tenant.id,
      url: 'https://crm.example.ir/hook',
      events: ['message.status_changed', 'inbound.received'],
      enabled: true,
    });
    const secret = await screen.findByTestId('one-time-secret');
    expect(secret.textContent).toMatch(/^whsec_/);
  });

  it('shows invalid_url on the URL field', async () => {
    const user = userEvent.setup();
    const tenant = db.tenants.find((t) => t.status === 'active')!;
    renderWithProviders(<WebhookEndpointsPanel tenantId={tenant.id} />, { as: 'admin@tekma.dev' });
    await user.click(await screen.findByRole('button', { name: /وب‌هوک جدید/ }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByLabelText(/نشانی/), 'https://10.1.2.3/hook');
    await user.click(within(dialog).getByRole('button', { name: 'ایجاد وب‌هوک' }));
    expect(await within(dialog).findAllByText('نشانی وب‌هوک باید یک نشانی کامل https و عمومی باشد.')).not.toHaveLength(0);
  });

  it('rotates the signing secret after confirmation', async () => {
    const user = userEvent.setup();
    const ep = db.messaging.webhookEndpoints[0]!;
    const posts = captureRequests('post', '/webhook-endpoints/:endpointId/rotate-secret');
    renderWithProviders(<WebhookEndpointsPanel tenantId={ep.tenantId} />, { as: 'admin@tekma.dev' });
    await user.click(await screen.findByRole('button', { name: `تعویض کلید امضای ${ep.url}` }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'تعویض کلید' }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect((await screen.findByTestId('one-time-secret')).textContent).toMatch(/^whsec_/);
  });
});

describe('WebhooksPage', () => {
  it('replays a failed delivery', async () => {
    const user = userEvent.setup();
    navigationState.searchParams = new URLSearchParams('tab=deliveries&status=failed');
    const failed = db.messaging.webhookDeliveries.filter((d) => d.status === 'failed');
    const posts = captureRequests('post', '/webhook-deliveries/:deliveryId/replay');
    renderWithProviders(<WebhooksPage />, { as: 'ops@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'ارسال‌های وب‌هوک' });
    await waitFor(() => expect(within(table).getAllByRole('button', { name: /ارسال دوباره رویداد/ })).toHaveLength(failed.length));
    await user.click(within(table).getAllByRole('button', { name: /ارسال دوباره رویداد/ })[0]!);
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'ارسال دوباره' }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(db.messaging.webhookDeliveries[0]!.eventId).toBe(failed[0]!.eventId);
    expect(db.messaging.webhookDeliveries[0]!.status).toBe('pending');
  });

  it('shows only the deliveries tab to admins without tenants.read', async () => {
    renderWithProviders(<WebhooksPage />, { as: 'ops@tekma.dev' });
    expect(await screen.findByRole('tab', { name: 'ارسال‌ها' })).toBeInTheDocument();
    expect(screen.queryByRole('tab', { name: 'نشانی‌ها' })).not.toBeInTheDocument();
  });

  it('shows endpoints without replay to support (no messages.manage)', async () => {
    navigationState.searchParams = new URLSearchParams('tab=deliveries');
    renderWithProviders(<WebhooksPage />, { as: 'support@tekma.dev' });
    expect(await screen.findByRole('tab', { name: 'نشانی‌ها' })).toBeInTheDocument();
    const table = await screen.findByRole('table', { name: 'ارسال‌های وب‌هوک' });
    await waitFor(() => expect(within(table).getAllByRole('row').length).toBeGreaterThan(2));
    expect(within(table).queryByRole('button', { name: /ارسال دوباره/ })).not.toBeInTheDocument();
  });
});
