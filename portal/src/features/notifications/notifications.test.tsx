import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { DEMO } from '@/mocks/db';
import { renderWithProviders } from '@/test/utils';
import { NotificationsPage } from './notifications-page';

describe('/notifications', () => {
  it('lists notifications by day and marks all read', async () => {
    renderWithProviders(<NotificationsPage />, { as: DEMO.owner.mobile });
    expect(await screen.findByText('تیکت شما پاسخ داده شد')).toBeInTheDocument();
    expect(screen.getByText('امروز')).toBeInTheDocument();
    expect(screen.getByText(/اعلان خوانده‌نشده/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: /همه خوانده شد/ }));
    expect(await screen.findByText('همه اعلان‌ها خوانده شده‌اند')).toBeInTheDocument();
  });

  it('filters unread ones', async () => {
    renderWithProviders(<NotificationsPage />, { as: DEMO.owner.mobile });
    await screen.findByText('تیکت شما پاسخ داده شد');
    await userEvent.click(screen.getByRole('radio', { name: /خوانده‌نشده/ }));
    expect(await screen.findByText('تیکت شما پاسخ داده شد')).toBeInTheDocument();
    expect(screen.queryByText('ورود از دستگاه تازه')).toBeNull();
  });
});
