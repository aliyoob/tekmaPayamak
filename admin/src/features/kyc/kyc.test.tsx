import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http } from 'msw';
import { describe, expect, it, vi } from 'vitest';
import type { KycCase } from '@/api/kyc/model';
import { db } from '@/mocks/db';
import { server } from '@/mocks/server';
import { captureRequests, renderWithProviders } from '@/test/utils';
import { KycCasePage } from './kyc-case';
import { KycQueuePage } from './kyc-queue';

const saved = vi.hoisted(() => [] as { blob: Blob; name: string }[]);
vi.mock('@/lib/download', () => ({
  saveBlob: (blob: Blob, name: string) => saved.push({ blob, name }),
  openBlob: () => {},
}));

const cases = () => Object.values(db.kyc.cases);
const findCase = (pred: (c: KycCase) => boolean) => cases().find(pred)!;
const views = (action: string) => db.auditLogs.filter((a) => a.action === action).length;

describe('KycQueuePage', () => {
  it('lists the queue oldest first without loading any case file', async () => {
    const opened: string[] = [];
    server.use(
      http.get('*/admin/v1/kyc/cases/:tenantId', ({ params }) => {
        opened.push(String(params.tenantId));
        return undefined;
      }),
    );
    renderWithProviders(<KycQueuePage />, { as: 'compliance@tekma.dev' });
    const table = await screen.findByRole('table', { name: 'صف پرونده‌های احراز هویت' });
    const queued = db.tenants.filter((t) => t.kycStatus === 'pending' || db.kyc.cases[t.id]?.summary.reviewRequested);
    await waitFor(() => expect(within(table).getAllByRole('row')).toHaveLength(queued.length + 1));
    expect(within(table).getByText('شاهکار ناموفق مکرر')).toBeInTheDocument();
    expect(within(table).getByText('در انتظار تأیید دوم')).toBeInTheDocument();
    const shahkar = findCase((c) => c.summary.reason === 'shahkar_mismatch');
    expect(within(table).getByRole('link', { name: shahkar.summary.tenantName })).toHaveAttribute('href', `/kyc/${shahkar.summary.tenantId}`);
    expect(opened).toEqual([]);
  });

  it('is hidden from admins without tenants.kyc', async () => {
    renderWithProviders(<KycQueuePage />, { as: 'support@tekma.dev' });
    expect(await screen.findByText('دسترسی ندارید')).toBeInTheDocument();
  });
});

describe('KycCasePage', () => {
  it('shows the subject masked, the checks, and documents in the in-page viewer only', async () => {
    const user = userEvent.setup();
    const c = findCase((x) => x.summary.reason === 'shahkar_mismatch');
    renderWithProviders(<KycCasePage tenantId={c.summary.tenantId} />, { as: 'compliance@tekma.dev' });

    expect(await screen.findByRole('heading', { name: c.summary.tenantName })).toBeInTheDocument();
    expect(views('kyc.case_view')).toBe(1);
    const code = c.person!.nationalCode;
    expect(screen.queryByText(code.replace(/\d/g, (d) => '۰۱۲۳۴۵۶۷۸۹'[Number(d)]!))).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'نمایش کد ملی' }));
    expect(screen.getByText(code.replace(/\d/g, (d) => '۰۱۲۳۴۵۶۷۸۹'[Number(d)]!))).toBeInTheDocument();

    const checks = screen.getByRole('table', { name: 'استعلام‌های پرونده' });
    expect(within(checks).getAllByText('موبایل به نام این کد ملی نیست (شاهکار)').length).toBeGreaterThan(0);
    expect(within(checks).getByText('از حافظه')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'مشاهده کارت ملی' }));
    const dialog = await screen.findByRole('dialog');
    expect(await within(dialog).findByRole('img')).toBeInTheDocument();
    expect(within(dialog).queryByRole('button', { name: /دریافت/ })).not.toBeInTheDocument();
    expect(views('kyc.document_view')).toBe(1);
  });

  it('rejects a document with a reason code without reloading the case', async () => {
    const user = userEvent.setup();
    const c = findCase((x) => x.summary.reason === 'shahkar_mismatch');
    const doc = c.documents.find((d) => d.type === 'selfie')!;
    const posts = captureRequests('post', '/kyc/cases/:tenantId/documents/:documentId/review');
    renderWithProviders(<KycCasePage tenantId={c.summary.tenantId} />, { as: 'compliance@tekma.dev' });

    const list = await screen.findByRole('list', { name: 'مدارک پرونده' });
    const item = within(list).getByText('سلفی').closest('li')!;
    await user.click(within(item).getByRole('button', { name: /رد مدرک/ }));
    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByRole('button', { name: 'رد مدرک' }));
    expect(within(dialog).getByText('دلیل را انتخاب کنید.')).toBeInTheDocument();
    await user.click(within(dialog).getByRole('combobox', { name: 'دلیل رد' }));
    await user.click(await screen.findByRole('option', { name: 'مدرک خوانا نیست' }));
    expect(within(dialog).getByText(/مشتری می‌بیند: «مدرک بارگذاری‌شده خوانا نیست.»/)).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'رد مدرک' }));

    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]!.body).toEqual({ decision: 'reject', reason: 'document_unreadable' });
    await waitFor(() => expect(within(item).getByText('ردشده')).toBeInTheDocument());
    expect(doc.status).toBe('rejected');
    expect(views('kyc.case_view')).toBe(1);
  });

  it('records the first company level-2 approval and waits for a second admin', async () => {
    const user = userEvent.setup();
    const c = findCase((x) => x.summary.accountType === 'company' && x.summary.reviewLevel === 2 && !x.summary.firstApprovalBy);
    const posts = captureRequests('post', '/kyc/cases/:tenantId/decision');
    renderWithProviders(<KycCasePage tenantId={c.summary.tenantId} />, { as: 'admin@tekma.dev' });

    expect(await screen.findByText(/تأیید شما «تأیید اول» ثبت می‌شود/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'ثبت تأیید اول' }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'تأیید' }));

    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]!.body).toEqual({ decision: 'approve', level: 2 });
    expect(await screen.findByText('در انتظار تأیید دوم')).toBeInTheDocument();
    const me = db.admins.find((a) => a.email === 'admin@tekma.dev')!;
    expect(screen.getByText(new RegExp(`تأیید اول توسط ${me.name}`))).toBeInTheDocument();
    expect(db.tenants.find((t) => t.id === c.summary.tenantId)!.kycLevel).toBe(1);
  });

  it('blocks the first approver from giving the second approval', async () => {
    const c = findCase((x) => !!x.summary.firstApprovalBy);
    renderWithProviders(<KycCasePage tenantId={c.summary.tenantId} />, { as: 'compliance@tekma.dev' });
    expect(await screen.findByText(/تأیید اول را خودتان ثبت کرده‌اید/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'ثبت تأیید دوم' })).toBeDisabled();
  });

  it('grants level 2 with an independent second approval', async () => {
    const user = userEvent.setup();
    const c = findCase((x) => !!x.summary.firstApprovalBy);
    const first = db.admins.find((a) => a.id === c.summary.firstApprovalBy)!;
    renderWithProviders(<KycCasePage tenantId={c.summary.tenantId} />, { as: 'admin@tekma.dev' });
    expect(await screen.findAllByText(new RegExp(`تأیید اول توسط ${first.name}`))).not.toHaveLength(0);
    await user.click(screen.getByRole('button', { name: 'ثبت تأیید دوم' }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'تأیید' }));
    await waitFor(() => expect(db.tenants.find((t) => t.id === c.summary.tenantId)!.kycLevel).toBe(2));
    await waitFor(() => expect(screen.queryByText('در انتظار تأیید دوم')).not.toBeInTheDocument());
  });

  it('asks for the legal name when the registry gave none', async () => {
    const user = userEvent.setup();
    const c = findCase((x) => x.summary.reason === 'provider_unavailable');
    const posts = captureRequests('post', '/kyc/cases/:tenantId/decision');
    renderWithProviders(<KycCasePage tenantId={c.summary.tenantId} />, { as: 'compliance@tekma.dev' });

    await user.click(await screen.findByRole('button', { name: 'تأیید سطح ۱' }));
    expect(await screen.findByText('نام رسمی را (دست‌کم ۲ نویسه) وارد کنید.')).toBeInTheDocument();
    await user.type(screen.getByLabelText('نام رسمی صاحب حساب'), 'مریم احمدی');
    await user.click(screen.getByRole('button', { name: 'تأیید سطح ۱' }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'تأیید' }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]!.body).toEqual({ decision: 'approve', level: 1, legalName: 'مریم احمدی' });
    await waitFor(() => expect(db.tenants.find((t) => t.id === c.summary.tenantId)!.kycStatus).toBe('verified'));
  });

  it('explains what an incomplete case still needs', async () => {
    const user = userEvent.setup();
    const c = findCase((x) => x.summary.reason === 'shahkar_mismatch');
    renderWithProviders(<KycCasePage tenantId={c.summary.tenantId} />, { as: 'compliance@tekma.dev' });
    await user.click(await screen.findByRole('combobox', { name: 'سطح' }));
    await user.click(await screen.findByRole('option', { name: /سطح ۲/ }));
    await user.click(screen.getByRole('button', { name: 'تأیید سطح ۲' }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'تأیید' }));
    expect(await screen.findByText('پرونده هنوز کامل نیست و این تصمیم ممکن نیست.')).toBeInTheDocument();
    expect(screen.getByText('هنوز لازم است: امضای تعهدنامه.')).toBeInTheDocument();
  });

  it('rejects a case with a reason code', async () => {
    const user = userEvent.setup();
    const c = findCase((x) => x.summary.reason === 'shahkar_mismatch');
    const posts = captureRequests('post', '/kyc/cases/:tenantId/decision');
    renderWithProviders(<KycCasePage tenantId={c.summary.tenantId} />, { as: 'compliance@tekma.dev' });
    await user.click(await screen.findByRole('radio', { name: 'رد' }));
    await user.click(screen.getByRole('button', { name: 'رد پرونده' }));
    expect(await screen.findByText('دلیل رد را انتخاب کنید.')).toBeInTheDocument();
    await user.click(screen.getByRole('combobox', { name: 'دلیل رد' }));
    await user.click(await screen.findByRole('option', { name: 'موبایل به نام این کد ملی نیست (شاهکار)' }));
    await user.type(screen.getByLabelText(/یادداشت داخلی/), 'موبایل به نام همسر است.');
    await user.click(screen.getByRole('button', { name: 'رد پرونده' }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'رد پرونده' }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]!.body).toEqual({ decision: 'reject', reason: 'shahkar_mismatch', note: 'موبایل به نام همسر است.' });
    await waitFor(() => expect(db.tenants.find((t) => t.id === c.summary.tenantId)!.kycStatus).toBe('rejected'));
  });

  it('exports the identity file after an audited confirmation', async () => {
    const user = userEvent.setup();
    const c = findCase((x) => x.summary.kycLevel === 2 && x.summary.kycStatus === 'verified');
    renderWithProviders(<KycCasePage tenantId={c.summary.tenantId} />, { as: 'compliance@tekma.dev' });
    await user.click(await screen.findByRole('button', { name: /خروجی برای مراجع/ }));
    const dialog = await screen.findByRole('alertdialog');
    expect(within(dialog).getByText(/در لاگ ممیزی ثبت می‌شود/)).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'دریافت خروجی' }));
    await waitFor(() => expect(saved).toHaveLength(1));
    expect(saved[0]!.name).toMatch(/^kyc-export-[0-9a-f]{8}-\d{4}-\d{2}-\d{2}\.json$/);
    expect(views('kyc.export')).toBe(1);
  });

  it('never requests a case file without tenants.kyc', async () => {
    const c = findCase((x) => x.summary.reason === 'shahkar_mismatch');
    const opened: string[] = [];
    server.use(
      http.get('*/admin/v1/kyc/cases/:tenantId', ({ params }) => {
        opened.push(String(params.tenantId));
        return undefined;
      }),
    );
    renderWithProviders(<KycCasePage tenantId={c.summary.tenantId} />, { as: 'readonly@tekma.dev' });
    expect(await screen.findByText('دسترسی ندارید')).toBeInTheDocument();
    expect(opened).toEqual([]);
  });
});
