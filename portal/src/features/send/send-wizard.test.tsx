import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { db, DEMO } from '@/mocks/db';
import { renderWithProviders } from '@/test/utils';
import { SendWizard } from './send-wizard';

const next = () => screen.getByRole('button', { name: /ادامه/ });

describe('SendWizard (mock mode)', () => {
  it('sends to pasted numbers: audience → message → timing → review → success', async () => {
    const user = userEvent.setup();
    renderWithProviders(<SendWizard />, { as: DEMO.owner.mobile });

    // 1. Audience: numbers with a duplicate and an invalid one.
    const numbers = await screen.findByLabelText('شماره موبایل گیرندگان');
    await user.click(numbers);
    await user.paste('09121234567\n۰۹۳۵۱۱۱۲۲۳۳, 989121234567\n0912');
    const chips = screen.getByText('معتبر').parentElement!;
    expect(within(chips).getByText('۲')).toBeInTheDocument();
    expect(screen.getByText('نامعتبر')).toBeInTheDocument();
    expect(screen.getByText('تکراری')).toBeInTheDocument();
    await user.click(next());

    // 2. Message: the default line is chosen; the counter follows the text.
    const body = await screen.findByLabelText('متن پیام');
    await user.type(body, 'سلام، سفارش شما ارسال شد.');
    expect(screen.getByText(/۲۵ کاراکتر/)).toBeInTheDocument();
    expect(screen.getAllByText('۱ بخش').length).toBeGreaterThan(0);
    await waitFor(() => expect(next()).toBeEnabled());
    await user.click(next());

    // 3. Timing: now.
    expect(screen.getByText('همین حالا')).toBeInTheDocument();
    await user.click(next());

    // 4. Review: the quote (2 valid recipients, the invalid one skipped) and the send.
    const submit = await screen.findByRole('button', { name: /ارسال به ۲ گیرنده/ }, { timeout: 3000 });
    await waitFor(() => expect(submit).toBeEnabled(), { timeout: 3000 });
    expect(screen.getByText('موجودی کافی است')).toBeInTheDocument();
    expect(screen.getAllByText(/کنار گذاشته شد/).length).toBeGreaterThan(0);
    const before = db.requests.length;
    await user.click(submit);

    expect(await screen.findByText('پیام‌ها در صف ارسال قرار گرفتند')).toBeInTheDocument();
    expect(db.requests.length).toBe(before + 1);
    expect(db.requests[0]).toMatchObject({ source: 'panel', recipients: 3, rejected: 1, sandbox: false });
    expect(screen.getByRole('link', { name: /پیگیری ارسال/ })).toHaveAttribute('href', `/messages?requestId=${db.requests[0]!.id}`);
  });

  it('forces a sandbox send before KYC level 1', async () => {
    const user = userEvent.setup();
    renderWithProviders(<SendWizard />, { as: DEMO.fresh.mobile });
    await user.click(await screen.findByLabelText('شماره موبایل گیرندگان'));
    await user.paste('09121234567');
    await user.click(next());
    await user.type(await screen.findByLabelText('متن پیام'), 'test');
    await waitFor(() => expect(next()).toBeEnabled());
    await user.click(next());
    await user.click(next());

    expect(await screen.findByRole('switch')).toBeChecked();
    expect(screen.getByRole('switch')).toBeDisabled();
    const submit = await screen.findByRole('button', { name: /ارسال آزمایشی/ });
    await waitFor(() => expect(submit).toBeEnabled(), { timeout: 3000 });
    await user.click(submit);
    expect(await screen.findByText('ارسال آزمایشی ثبت شد')).toBeInTheDocument();
    expect(db.requests[0]).toMatchObject({ sandbox: true, totalPrice: 0 });
  });
});
