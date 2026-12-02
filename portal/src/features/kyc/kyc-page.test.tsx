import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { DEMO } from '@/mocks/db';
import { renderWithProviders } from '@/test/utils';
import { KycPage } from './kyc-page';

describe('/kyc', () => {
  it('starts a fresh account on the identity form with inline checksum validation', async () => {
    renderWithProviders(<KycPage />, { as: DEMO.fresh.mobile });
    expect(await screen.findByRole('heading', { name: 'مشخصات هویتی' })).toBeInTheDocument();
    expect(screen.getByText('احراز پایه')).toBeInTheDocument();
    const code = screen.getByLabelText(/کد ملی/);
    await userEvent.type(code, '0012345678');
    await userEvent.click(screen.getByRole('button', { name: /بعدی/ }));
    expect(await screen.findByText(/این کد ملی معتبر نیست/)).toBeInTheDocument();
  });

  it('asks a level-1 company for its national ID', async () => {
    renderWithProviders(<KycPage />, { as: DEMO.owner.mobile });
    expect(await screen.findByRole('heading', { name: 'اطلاعات شرکت' })).toBeInTheDocument();
    expect(screen.getByText('اطلاعات احرازشده')).toBeInTheDocument();
  });

  it('shows a level-2 case in review', async () => {
    renderWithProviders(<KycPage />, { as: DEMO.totp.mobile });
    expect(await screen.findByText('پرونده شما در صف بررسی است')).toBeInTheDocument();
    expect(screen.getByText('روزنامه رسمی')).toBeInTheDocument();
  });
});
