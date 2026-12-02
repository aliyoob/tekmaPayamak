import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { db } from '@/mocks/db';
import { navigationState } from '@/test/router';
import { captureRequests, renderWithProviders } from '@/test/utils';
import { LineRequestDetailPage } from './line-request-detail';
import { LineRequestsPage } from './line-requests-page';
import { TicketDetailPage } from './ticket-detail';
import { TicketsPage } from './tickets-page';

describe('TicketsPage', () => {
  it('shows the open tickets by default with their waiting time', async () => {
    renderWithProviders(<TicketsPage />, { as: 'support@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'صف تیکت‌های مشتریان' });
    const open = db.support.tickets.filter((t) => t.status === 'open');
    await waitFor(() => expect(within(table).getAllByRole('row')).toHaveLength(open.length + 1));
    expect(within(table).getAllByText('در انتظار پاسخ ما').length).toBe(open.length);
    expect(within(table).queryByText('بسته')).not.toBeInTheDocument();
    // The oldest seeded open ticket has waited three days.
    expect(within(table).getByText('۳ روز')).toBeInTheDocument();
  });

  it('filters by category from the URL', async () => {
    navigationState.searchParams = new URLSearchParams('status=all&category=billing');
    renderWithProviders(<TicketsPage />, { as: 'admin@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'صف تیکت‌های مشتریان' });
    const billing = db.support.tickets.filter((t) => t.category === 'billing');
    await waitFor(() => expect(within(table).getAllByRole('row')).toHaveLength(billing.length + 1));
  });

  it('is hidden from admins without support.manage', async () => {
    renderWithProviders(<TicketsPage />, { as: 'readonly@tekma.dev' });
    expect(await screen.findByText('دسترسی ندارید')).toBeInTheDocument();
    expect(screen.getByText(/تیکت‌های مشتریان و درخواست‌های خط/)).toBeInTheDocument();
  });
});

describe('TicketDetailPage', () => {
  it('shows the conversation and opens an attachment inline', async () => {
    const user = userEvent.setup();
    const ticket = db.support.tickets.find((t) => t.messages.some((m) => m.attachments.some((a) => a.contentType === 'image/png')))!;
    const file = ticket.messages.flatMap((m) => m.attachments).find((a) => a.contentType === 'image/png')!;
    renderWithProviders(<TicketDetailPage ticketId={ticket.id} />, { as: 'support@tekma.dev' });

    const list = await screen.findByRole('list', { name: 'پیام‌های تیکت' });
    expect(within(list).getAllByRole('listitem', { name: '' }).length).toBeGreaterThanOrEqual(ticket.messages.length);
    expect(within(list).getAllByText('مشتری').length).toBe(ticket.messages.filter((m) => m.author === 'customer').length);

    await user.click(screen.getByRole('button', { name: `مشاهده ${file.fileName}` }));
    const dialog = await screen.findByRole('dialog');
    expect(await within(dialog).findByRole('img', { name: file.fileName })).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: /دریافت فایل/ })).toBeEnabled();
  });

  it('uploads an attachment and answers the ticket', async () => {
    const user = userEvent.setup({ applyAccept: false });
    const ticket = db.support.tickets.find((t) => t.status === 'open')!;
    const replies = captureRequests('post', '/support/tickets/:ticketId/messages');
    renderWithProviders(<TicketDetailPage ticketId={ticket.id} />, { as: 'support@tekma.dev' });

    await user.click(await screen.findByRole('button', { name: 'ارسال پاسخ' }));
    expect(await screen.findByText('متن پاسخ را بنویسید.')).toBeInTheDocument();

    await user.type(screen.getByLabelText('پاسخ به مشتری'), 'سلام، مشکل برطرف شد.');
    await user.upload(screen.getByLabelText('افزودن پیوست'), [
      new File(['png'], 'fix.png', { type: 'image/png' }),
      new File(['txt'], 'notes.txt', { type: 'text/plain' }),
    ]);
    const chips = screen.getByRole('list', { name: 'پیوست‌های پاسخ' });
    expect(within(chips).getByText('فقط فایل JPEG، PNG یا PDF پذیرفته می‌شود.')).toBeInTheDocument();
    await waitFor(() => expect(within(chips).queryByText('در حال بارگذاری…')).not.toBeInTheDocument());

    await user.click(screen.getByRole('button', { name: 'ارسال پاسخ' }));
    await waitFor(() => expect(replies).toHaveLength(1));
    // Only the PNG was uploaded (the text file was refused before upload).
    const uploaded = db.support.files.filter((f) => f.author === 'staff');
    expect(uploaded).toHaveLength(1);
    expect(replies[0]!.body).toEqual({ body: 'سلام، مشکل برطرف شد.', attachmentIds: [uploaded[0]!.id] });
    await waitFor(() => expect(screen.getAllByText('پاسخ داده‌شده').length).toBeGreaterThan(0));
    const saved = db.support.tickets.find((t) => t.id === ticket.id)!;
    expect(saved.status).toBe('answered');
    expect(saved.messages.at(-1)).toMatchObject({ author: 'staff', body: 'سلام، مشکل برطرف شد.', attachments: [{ id: uploaded[0]!.id }] });
    expect(await screen.findByText('سلام، مشکل برطرف شد.')).toBeInTheDocument();
    expect(screen.queryByRole('list', { name: 'پیوست‌های پاسخ' })).not.toBeInTheDocument();
  });

  it('closes a ticket from the status menu', async () => {
    const user = userEvent.setup();
    const ticket = db.support.tickets.find((t) => t.status === 'answered')!;
    const posts = captureRequests('post', '/support/tickets/:ticketId/status');
    renderWithProviders(<TicketDetailPage ticketId={ticket.id} />, { as: 'admin@tekma.dev' });
    await user.click(await screen.findByRole('button', { name: /تغییر وضعیت/ }));
    await user.click(await screen.findByRole('menuitem', { name: /بستن تیکت/ }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]!.body).toEqual({ status: 'closed' });
    expect(await screen.findByText(/این تیکت بسته است/)).toBeInTheDocument();
  });
});

describe('Line requests', () => {
  it('lists only the open requests by default', async () => {
    renderWithProviders(<LineRequestsPage />, { as: 'support@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'فهرست درخواست‌های خط' });
    const open = db.support.lineRequests.filter((r) => ['submitted', 'in_review', 'waiting_operator'].includes(r.status));
    await waitFor(() => expect(within(table).getAllByRole('row')).toHaveLength(open.length + 1));
    expect(within(table).queryByText('تأییدشده')).not.toBeInTheDocument();
  });

  it('ticks a checklist item (the PATCH replaces the whole list)', async () => {
    const user = userEvent.setup();
    const r = db.support.lineRequests.find((x) => x.status === 'submitted')!;
    const patches = captureRequests('patch', '/line-requests/:lineRequestId');
    renderWithProviders(<LineRequestDetailPage lineRequestId={r.id} />, { as: 'support@tekma.dev' });
    await user.click(await screen.findByRole('checkbox', { name: 'تعهدنامه روی سربرگ' }));
    await waitFor(() => expect(patches).toHaveLength(1));
    expect(patches[0]!.body).toEqual({ checklist: r.checklist.map((i) => (i.key === 'commitment_letter' ? { ...i, done: true } : i)) });
    await waitFor(() => expect(screen.getByRole('checkbox', { name: 'تعهدنامه روی سربرگ' })).toBeChecked());
  });

  it('rejects with a reason the customer sees', async () => {
    const user = userEvent.setup();
    const r = db.support.lineRequests.find((x) => x.status === 'submitted' && !x.adminNote)!;
    const patches = captureRequests('patch', '/line-requests/:lineRequestId');
    renderWithProviders(<LineRequestDetailPage lineRequestId={r.id} />, { as: 'support@tekma.dev' });
    await user.click(await screen.findByRole('button', { name: /^رد درخواست$/ }));
    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByRole('button', { name: 'رد درخواست' }));
    expect(await within(dialog).findByText(/دلیل رد را \(حداقل ۳ حرف\)/)).toBeInTheDocument();
    expect(patches).toHaveLength(0);

    await user.type(within(dialog).getByLabelText('دلیل رد (برای مشتری)'), 'روزنامه رسمی شرکت لازم است.');
    await user.click(within(dialog).getByRole('button', { name: 'رد درخواست' }));
    await waitFor(() => expect(patches).toHaveLength(1));
    expect(patches[0]!.body).toEqual({ status: 'rejected', adminNote: 'روزنامه رسمی شرکت لازم است.' });
    expect(await screen.findByText('چک‌لیست، یادداشت و وضعیت قفل است.')).toBeInTheDocument();
    expect(screen.getByRole('checkbox', { name: 'تعهدنامه روی سربرگ' })).toBeDisabled();
  });

  it('refreshes a request another admin closed meanwhile (409 request_closed)', async () => {
    const user = userEvent.setup();
    const r = db.support.lineRequests.find((x) => x.status === 'submitted')!;
    renderWithProviders(<LineRequestDetailPage lineRequestId={r.id} />, { as: 'admin@tekma.dev' });
    const start = await screen.findByRole('button', { name: 'شروع بررسی' });
    r.status = 'approved';
    await user.click(start);
    expect(await screen.findByText(/تأیید درخواست خطی نمی‌سازد/)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'خطوط' })).toHaveAttribute('href', '/lines');
  });
});
