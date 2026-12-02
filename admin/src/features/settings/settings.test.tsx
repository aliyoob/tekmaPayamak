import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { db } from '@/mocks/db';
import { captureRequests, renderWithProviders } from '@/test/utils';
import { describeWindow, SettingsPage } from './settings-page';

describe('SettingsPage', () => {
  it('PUTs the full settings object with minutes and canonical mobiles', async () => {
    const user = userEvent.setup();
    const puts = captureRequests('put', '/settings');
    renderWithProviders(<SettingsPage />, { as: 'admin@tekma.dev' });

    const start = await screen.findByLabelText('از ساعت');
    await user.clear(start);
    await user.type(start, '۰۹:۳۰');
    await user.click(screen.getByRole('button', { name: /افزودن شماره/ }));
    const inputs = screen.getAllByLabelText(/موبایل هشدار/);
    await user.type(inputs[inputs.length - 1]!, '۰۹۳۵ ۱۱۱ ۲۲۳۳');
    await user.click(screen.getByRole('button', { name: /ذخیره تنظیمات/ }));

    await waitFor(() => expect(puts).toHaveLength(1));
    expect(puts[0]!.body).toMatchObject({
      advertisingWindow: { start: 570, end: 1320 },
      defaultDailyMessageLimit: 100_000,
      blockLinksOnAdvertising: true,
    });
    expect((puts[0]!.body as { alertMobiles: string[] }).alertMobiles).toContain('989351112233');
    await waitFor(() => expect(db.settings.advertisingWindow.start).toBe(570));
  });

  it('is read-only without settings.manage', async () => {
    renderWithProviders(<SettingsPage />, { as: 'ops@tekma.dev' });
    expect(await screen.findByLabelText('از ساعت')).toBeDisabled();
    expect(screen.queryByRole('button', { name: /ذخیره تنظیمات/ })).not.toBeInTheDocument();
  });

  it('explains the advertising window rules', () => {
    expect(describeWindow(480, 1320)).toBe('ارسال تبلیغاتی از ۰۸:۰۰ تا ۲۲:۰۰ به وقت تهران مجاز است.');
    expect(describeWindow(1320, 480)).toContain('(روز بعد)');
    expect(describeWindow(600, 600)).toBe('ارسال تبلیغاتی همیشه بسته است.');
    expect(describeWindow(0, 1440)).toBe('ارسال تبلیغاتی در تمام شبانه‌روز مجاز است.');
  });
});
