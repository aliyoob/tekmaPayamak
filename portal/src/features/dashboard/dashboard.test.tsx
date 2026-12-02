import { screen, within } from '@testing-library/react';
import { DEMO } from '@/mocks/db';
import { renderWithProviders } from '@/test/utils';
import { DashboardPage } from './dashboard-page';
import { weekly } from './traffic-chart';

describe('dashboard', () => {
  it('shows the KPIs, the operators and recent requests of an active account', async () => {
    renderWithProviders(<DashboardPage />, { as: DEMO.owner.mobile });
    const kpis = await screen.findByRole('region', { name: 'شاخص‌های امروز' });
    // The money cards appear once the session (permissions) is loaded.
    expect(await within(kpis).findByRole('heading', { name: 'موجودی کیف پول' })).toBeInTheDocument();
    expect(await within(kpis).findByText('۲٬۴۵۸٬۰۰۰')).toBeInTheDocument();
    expect(within(kpis).getAllByText(/دیروز/).length).toBeGreaterThanOrEqual(3);
    expect(await screen.findByText('همراه اول')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'آخرین ارسال‌ها' })).toBeInTheDocument();
    // The established account has no getting-started checklist, but a pending invitation.
    expect(screen.queryByText('شروع کار با تکما')).not.toBeInTheDocument();
    expect(await screen.findByText('کافه کتاب پاییز')).toBeInTheDocument();
  });

  it('guides a new account through the first steps', async () => {
    renderWithProviders(<DashboardPage />, { as: DEMO.fresh.mobile });
    expect(await screen.findByText('شروع کار با تکما')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'شروع احراز' })).toHaveAttribute('href', '/kyc');
    expect(await screen.findByText('هنوز پیامکی ارسال نکرده‌اید')).toBeInTheDocument();
  });

  it('sums the series into weeks ending today', () => {
    const series = Array.from({ length: 30 }, (_, i) => ({ date: `d${i}`, sent: 1, delivered: 1, cost: 10 }));
    const w = weekly(series);
    expect(w).toHaveLength(5);
    expect(w.at(-1)).toEqual({ date: 'd23', sent: 7, delivered: 7, cost: 70 });
    expect(w[0]).toEqual({ date: 'd0', sent: 2, delivered: 2, cost: 20 });
  });
});
