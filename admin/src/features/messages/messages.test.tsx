import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http } from 'msw';
import { describe, expect, it } from 'vitest';
import { db } from '@/mocks/db';
import { server } from '@/mocks/server';
import { navigationState } from '@/test/router';
import { captureRequests, renderWithProviders } from '@/test/utils';
import { AmbiguousQueuePage } from './ambiguous-queue';
import { phaseCounts } from './common';
import { MessageDetail } from './message-detail';
import { cancelableCount, MessageRequestDetail } from './message-requests';
import { MessagesPage } from './messages-list';

/** Records the query strings of GET requests to a path (the stateful mock still answers). */
function captureQueries(path: string) {
  const queries: URLSearchParams[] = [];
  server.use(
    http.get(`*/admin/v1${path}`, ({ request }) => {
      queries.push(new URL(request.url).searchParams);
      return undefined;
    }),
  );
  return queries;
}

describe('MessagesPage', () => {
  it('applies the status filter from the URL', async () => {
    navigationState.searchParams = new URLSearchParams('status=DELIVERED');
    const queries = captureQueries('/messages');
    renderWithProviders(<MessagesPage />, { as: 'support@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'فهرست پیام‌ها' });
    await waitFor(() => expect(within(table).getAllByText('تحویل‌شده').length).toBeGreaterThan(1));
    expect(within(table).queryByText('تحویل‌نشده')).not.toBeInTheDocument();
    expect(queries.at(-1)?.get('status')).toBe('DELIVERED');
  });

  it('searches a recipient typed with Persian digits in canonical form', async () => {
    const user = userEvent.setup();
    const target = db.messaging.messages.find((m) => m.recipient !== '989120000000')!;
    const local = `۰${target.recipient.slice(2).replace(/\d/g, (d) => '۰۱۲۳۴۵۶۷۸۹'[Number(d)]!)}`;
    const queries = captureQueries('/messages');
    renderWithProviders(<MessagesPage />, { as: 'ops@tekma.dev' });
    await user.type(await screen.findByLabelText('شماره گیرنده'), local);
    await waitFor(() => expect(queries.some((q) => q.get('recipient') === target.recipient)).toBe(true), { timeout: 3000 });
    const table = screen.getByRole('table', { name: 'فهرست پیام‌ها' });
    await waitFor(() => expect(within(table).getAllByRole('link', { name: /جزئیات پیام/ })).toHaveLength(1));
  });
});

describe('MessageDetail', () => {
  it('shows the status timeline with sources and raw provider codes', async () => {
    const msg = db.messaging.messages.find((m) => m.status === 'DELIVERED' && !m.sandbox)!;
    renderWithProviders(<MessageDetail messageId={msg.id} />, { as: 'support@tekma.dev' });
    const timeline = await screen.findByRole('list', { name: 'تاریخچه وضعیت' });
    const items = within(timeline).getAllByRole('listitem');
    expect(items).toHaveLength(msg.events.length);
    expect(within(items[0]!).getByText('پذیرفته‌شده')).toBeInTheDocument();
    expect(within(items.at(-1)!).getByText('تحویل‌شده')).toBeInTheDocument();
    expect(within(items.at(-1)!).getByText('1')).toBeInTheDocument(); // raw code of the DLR
    expect(within(items.at(-1)!).getByText(/منبع: گزارش تحویل \(ارسال ارائه‌دهنده\)/)).toBeInTheDocument();
    // support has messages.read only: no resolve action anywhere.
    expect(screen.queryByRole('button', { name: /تعیین تکلیف/ })).not.toBeInTheDocument();
  });

  it('hides OTP bodies', async () => {
    const otp = db.messaging.messages.find((m) => m.trafficClass === 'otp')!;
    renderWithProviders(<MessageDetail messageId={otp.id} />, { as: 'ops@tekma.dev' });
    expect(await screen.findByText(/متن پیام‌های رمز یک‌بارمصرف و الگویی نمایش داده نمی‌شود/)).toBeInTheDocument();
  });

  it('shows not_found in Persian', async () => {
    renderWithProviders(<MessageDetail messageId="00000000-0000-4000-8000-000000000000" />, { as: 'ops@tekma.dev' });
    expect(await screen.findByText('مورد درخواستی پیدا نشد.')).toBeInTheDocument();
  });
});

describe('AMBIGUOUS resolution', () => {
  it('lists only AMBIGUOUS messages and resolves one as not sent', async () => {
    const user = userEvent.setup();
    const ambiguous = db.messaging.messages.filter((m) => m.status === 'AMBIGUOUS');
    expect(ambiguous.length).toBeGreaterThan(1);
    const posts = captureRequests('post', '/messages/:messageId/resolve');
    renderWithProviders(<AmbiguousQueuePage />, { as: 'ops@tekma.dev' });

    const table = await screen.findByRole('table', { name: 'صف پیام‌های نامشخص' });
    await waitFor(() => expect(within(table).getAllByRole('button', { name: /تعیین تکلیف/ })).toHaveLength(ambiguous.length));
    await user.click(within(table).getAllByRole('button', { name: /تعیین تکلیف/ })[0]!);

    const dialog = await screen.findByRole('dialog', { name: 'تعیین تکلیف پیام نامشخص' });
    await user.click(within(dialog).getByRole('button', { name: 'ثبت تصمیم' }));
    expect(within(dialog).getByText('یکی از گزینه‌ها را انتخاب کنید.')).toBeInTheDocument();
    expect(posts).toHaveLength(0);

    await user.click(within(dialog).getByRole('radio', { name: /ارسال نشده است/ }));
    await user.type(within(dialog).getByLabelText(/یادداشت/), 'در پنل ارائه‌دهنده نبود');
    await user.click(within(dialog).getByRole('button', { name: 'ثبت تصمیم' }));

    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]!.body).toEqual({ decision: 'failed', note: 'در پنل ارائه‌دهنده نبود' });
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await waitFor(() => expect(within(table).getAllByRole('button', { name: /تعیین تکلیف/ })).toHaveLength(ambiguous.length - 1));
    expect(db.messaging.messages.filter((m) => m.status === 'FAILED' && m.chargeState === 'released').length).toBeGreaterThan(0);
  });

  it('warns about duplicates on resend and explains not_ambiguous', async () => {
    const user = userEvent.setup();
    const msg = db.messaging.messages.find((m) => m.status === 'AMBIGUOUS')!;
    renderWithProviders(<MessageDetail messageId={msg.id} />, { as: 'admin@tekma.dev' });
    await user.click(await screen.findByRole('button', { name: /تعیین تکلیف/ }));
    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByRole('radio', { name: /دوباره ارسال شود/ }));
    expect(within(dialog).getByText(/گیرنده آن را دو بار دریافت می‌کند/, { selector: '[data-slot="alert-description"]' })).toBeInTheDocument();

    // A delivery report resolved it meanwhile.
    msg.status = 'DELIVERED';
    await user.click(within(dialog).getByRole('button', { name: 'ثبت تصمیم' }));
    expect(await within(dialog).findByText(/وضعیت این پیام دیگر «نامشخص» نیست/)).toBeInTheDocument();
  });
});

describe('MessageRequestDetail', () => {
  it('cancels the messages that were not submitted yet', async () => {
    const user = userEvent.setup();
    const req = db.messaging.requests.find((r) => db.messaging.messages.some((m) => m.requestId === r.id && m.status === 'ACCEPTED'))!;
    const pending = db.messaging.messages.filter((m) => m.requestId === req.id && ['ACCEPTED', 'QUEUED', 'DEFERRED'].includes(m.status)).length;
    const posts = captureRequests('post', '/message-requests/:requestId/cancel');
    renderWithProviders(<MessageRequestDetail requestId={req.id} />, { as: 'ops@tekma.dev' });

    const cancel = await screen.findByRole('button', { name: /لغو پیام‌های ارسال‌نشده/ });
    expect(screen.getByRole('meter', { name: 'پیشرفت درخواست' })).toBeInTheDocument();
    await user.click(cancel);
    const confirm = await screen.findByRole('alertdialog');
    expect(within(confirm).getByText(new RegExp(new Intl.NumberFormat('fa-IR').format(pending)))).toBeInTheDocument();
    await user.click(within(confirm).getByRole('button', { name: 'لغو پیام‌ها' }));

    await waitFor(() => expect(posts).toHaveLength(1));
    await waitFor(() => expect(screen.getByRole('button', { name: /لغو پیام‌های ارسال‌نشده/ })).toBeDisabled());
    expect(db.messaging.messages.filter((m) => m.requestId === req.id && m.status === 'CANCELED')).toHaveLength(pending);
  });

  it('hides cancel from admins without messages.manage', async () => {
    const req = db.messaging.requests[0]!;
    renderWithProviders(<MessageRequestDetail requestId={req.id} />, { as: 'support@tekma.dev' });
    expect(await screen.findByRole('heading', { name: 'پیام‌های این درخواست' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /لغو پیام‌های ارسال‌نشده/ })).not.toBeInTheDocument();
  });
});

describe('progress helpers', () => {
  it('groups status counts into phases', () => {
    expect(phaseCounts({ DELIVERED: 3, SENT_TO_OPERATOR: 2, QUEUED: 1, AMBIGUOUS: 1, UNDELIVERED: 2, CANCELED: 4, SOMETHING_NEW: 1 })).toEqual({
      delivered: 3,
      inFlight: 2,
      pending: 1,
      ambiguous: 1,
      failed: 3,
      canceled: 4,
    });
    expect(cancelableCount({ statusCounts: { ACCEPTED: 2, QUEUED: 1, DEFERRED: 3, SUBMITTING: 5 } })).toBe(6);
  });
});
