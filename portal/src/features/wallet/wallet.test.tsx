import { screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { Payment } from '@/api/generated/model';
import { DEMO } from '@/mocks/db';
import { getSession, loginAs } from '@/mocks/http';
import { renderWithProviders } from '@/test/utils';
import { amountError, estimateMessages, formatTomanInput, parseTomanInput, presetLabel, presetsWithin } from './amount';
import { PaymentReturn } from './payment-return';

describe('top-up amounts', () => {
  it('offers only presets inside the wallet limits (rial)', () => {
    expect(presetsWithin(100_000, 500_000_000)).toEqual([50_000, 100_000, 200_000, 500_000, 1_000_000, 2_000_000]);
    expect(presetsWithin(1_000_000, 5_000_000)).toEqual([100_000, 200_000, 500_000]);
  });

  it('labels presets in thousands and millions', () => {
    expect(presetLabel(50_000)).toBe('۵۰ هزار');
    expect(presetLabel(1_000_000)).toBe('۱ میلیون');
    expect(presetLabel(2_500_000)).toBe('۲٫۵ میلیون');
  });

  it('parses Persian input with separators and formats it back', () => {
    expect(parseTomanInput('۱۲۵٬۰۰۰')).toBe(125_000);
    expect(parseTomanInput('125,000')).toBe(125_000);
    expect(parseTomanInput('abc')).toBeNull();
    expect(formatTomanInput('125000')).toBe('۱۲۵٬۰۰۰');
    expect(formatTomanInput('')).toBe('');
  });

  it('validates toman against rial limits', () => {
    const limits = { topupMin: 100_000, topupMax: 500_000_000 };
    expect(amountError(null, limits)).toBe('مبلغ را وارد کنید.');
    expect(amountError(5_000, limits)).toBe('حداقل ۱۰٬۰۰۰ تومان');
    expect(amountError(60_000_000, limits)).toBe('حداکثر ۵۰٬۰۰۰٬۰۰۰ تومان');
    expect(amountError(10_000, limits)).toBeNull();
  });

  it('estimates messages from the unit price', () => {
    expect(estimateMessages(5_000_000, 1_184)).toBe(4_222);
    expect(estimateMessages(5_000_000, null)).toBeNull();
  });
});

const API = 'http://localhost:3001/portal/v1';

async function startPayment(outcome?: 'ok' | 'canceled' | 'failed' | 'delayed') {
  const s = loginAs(DEMO.owner.mobile);
  const res = await fetch(`${API}/payments`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': s.csrfToken, 'Idempotency-Key': crypto.randomUUID() },
    body: JSON.stringify({ amount: 5_000_000 }),
  });
  const p = (await res.json()) as Payment;
  if (outcome) {
    const token = p.redirectUrl!.split('/').pop();
    await fetch(`${API}/_mock/gateway/${token}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ outcome }) });
  }
  return p;
}

describe('payment return page', () => {
  it('verifies once and shows a paid payment with its invoice', async () => {
    const p = await startPayment('ok');
    renderWithProviders(<PaymentReturn paymentId={p.id} />, { as: DEMO.owner.mobile });
    expect(await screen.findByText('پرداخت موفق بود')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /مشاهده فاکتور/ })).toHaveAttribute('href', expect.stringMatching(/^\/wallet\/invoices\//));
    expect(screen.getByText('شماره مرجع')).toBeInTheDocument();
  });

  it('shows a canceled payment with a retry for the same amount', async () => {
    const p = await startPayment('canceled');
    renderWithProviders(<PaymentReturn paymentId={p.id} />, { as: DEMO.owner.mobile });
    expect(await screen.findByText('پرداخت لغو شد')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /تلاش دوباره/ })).toHaveAttribute('href', '/wallet?topup=1&amount=500000');
  });

  it('shows a failed payment', async () => {
    const p = await startPayment('failed');
    renderWithProviders(<PaymentReturn paymentId={p.id} />, { as: DEMO.owner.mobile });
    expect(await screen.findByText('پرداخت ناموفق بود')).toBeInTheDocument();
    expect(screen.getByText(/بانک تراکنش را نپذیرفت/)).toBeInTheDocument();
  });

  it('keeps an unanswered payment pending with a re-check', async () => {
    const p = await startPayment();
    renderWithProviders(<PaymentReturn paymentId={p.id} />, { as: DEMO.owner.mobile });
    expect(await screen.findByText('در انتظار تأیید بانک')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /بررسی دوباره/ })).toBeInTheDocument();
  });

  it('answers 404 for a payment of another account', async () => {
    const p = await startPayment('ok');
    loginAs(DEMO.fresh.mobile);
    expect(getSession()?.userId).toBeTruthy();
    renderWithProviders(<PaymentReturn paymentId={p.id} />, { as: DEMO.fresh.mobile });
    expect(await screen.findByText('پرداخت پیدا نشد')).toBeInTheDocument();
  });
});
