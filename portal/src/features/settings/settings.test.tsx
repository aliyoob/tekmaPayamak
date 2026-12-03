import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { DEMO } from '@/mocks/db';
import { renderWithProviders } from '@/test/utils';
import { describeAgent } from './labels';
import { SecuritySection } from './security-section';

describe('describeAgent', () => {
  it.each([
    ['Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) Safari/604.1', 'mobile', 'Safari · iPhone'],
    ['Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/131.0 Safari/537.36', 'desktop', 'Chrome · Windows'],
    ['Mozilla/5.0 (Linux; Android 14) Chrome/131.0 Mobile Safari/537.36', 'mobile', 'Chrome · Android'],
    ['', 'desktop', 'دستگاه ناشناس'],
  ])('%s', (ua, device, label) => expect(describeAgent(ua)).toEqual({ device, label }));
});

describe('/settings/security', () => {
  it('shows a wrong current password on its field', async () => {
    renderWithProviders(<SecuritySection />, { as: DEMO.owner.mobile });
    await userEvent.type(screen.getByLabelText('رمز فعلی'), 'wrong-pass');
    await userEvent.type(screen.getByLabelText('رمز تازه'), 'Better-Pass-2026');
    await userEvent.type(screen.getByLabelText('تکرار رمز تازه'), 'Better-Pass-2026');
    await userEvent.click(screen.getByRole('button', { name: /تغییر رمز/ }));
    expect(await screen.findByText('موبایل یا رمز عبور نادرست است.')).toBeInTheDocument();
  });

  it('starts two-step setup with a QR code', async () => {
    renderWithProviders(<SecuritySection />, { as: DEMO.owner.mobile });
    await userEvent.click(await screen.findByRole('button', { name: /روشن کردن/ }));
    expect(await screen.findByTitle('کد QR تأیید دومرحله‌ای')).toBeInTheDocument();
  });
});
