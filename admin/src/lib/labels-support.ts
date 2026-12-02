/**
 * Persian labels for the enums of support.yaml (customer tickets and line
 * requests). Typed as Record<Enum, …> so a value added to the spec breaks
 * `pnpm typecheck` until it has a label.
 */
import type { ChecklistKey, LineRequest, LineRequestKind, LineRequestStatus, LineRequestUpdateStatus, TicketCategory, TicketStatus } from '@/api/support/model';
import type { Tone } from './labels';

export const ticketStatusLabel: Record<TicketStatus, string> = {
  open: 'در انتظار پاسخ ما',
  answered: 'پاسخ داده‌شده',
  closed: 'بسته',
};
export const ticketStatusTone: Record<TicketStatus, Tone> = {
  open: 'warning',
  answered: 'info',
  closed: 'neutral',
};
/** What each status means for the staff (status change dialog). */
export const ticketStatusHint: Record<TicketStatus, string> = {
  open: 'منتظر پاسخ پشتیبانی',
  answered: 'منتظر پاسخ مشتری',
  closed: 'پیگیری تمام شده است؛ مشتری با پیام تازه آن را دوباره باز می‌کند.',
};

export const ticketCategoryLabel: Record<TicketCategory, string> = {
  technical: 'فنی',
  billing: 'مالی و صورتحساب',
  kyc: 'احراز هویت',
  lines: 'خطوط',
  other: 'سایر',
};

export const lineRequestKindLabel: Record<LineRequestKind, string> = {
  dedicated: 'خط اختصاصی',
  service_conversion: 'تبدیل به خدماتی',
};

export const lineRequestStatusLabel: Record<LineRequestStatus, string> = {
  submitted: 'ثبت‌شده',
  in_review: 'در حال بررسی',
  waiting_operator: 'در انتظار اپراتور',
  approved: 'تأییدشده',
  rejected: 'ردشده',
  canceled: 'لغو توسط مشتری',
};
export const lineRequestStatusTone: Record<LineRequestStatus, Tone> = {
  submitted: 'warning',
  in_review: 'info',
  waiting_operator: 'info',
  approved: 'success',
  rejected: 'danger',
  canceled: 'neutral',
};

/** Button label of each staff transition. */
export const lineRequestActionLabel: Record<LineRequestUpdateStatus, string> = {
  submitted: 'بازگرداندن به «ثبت‌شده»',
  in_review: 'شروع بررسی',
  waiting_operator: 'ارسال برای اپراتور',
  approved: 'تأیید درخواست',
  rejected: 'رد درخواست',
};

export const checklistKeyLabel: Record<ChecklistKey, string> = {
  kyc_level2: 'احراز هویت سطح ۲',
  company: 'حساب حقوقی (شرکت)',
  commitment_letter: 'تعهدنامه روی سربرگ',
  consent_list: 'فهرست شماره‌های رضایت‌داده',
  promissory_note: 'سفته',
  enamad: 'اینماد یا مجوز کسب‌وکار',
  operator_approval: 'تأیید اپراتور',
};
export const checklistKeyHint: Record<ChecklistKey, string> = {
  kyc_level2: 'سامانه هنگام ثبت درخواست از سطح احراز مشتری پر می‌کند.',
  company: 'خطوط ۱۰۰۰ و ۳۰۰۰ فقط برای حساب حقوقی است.',
  commitment_letter: 'تعهدنامه تایپ‌شده با مهر و امضا.',
  consent_list: 'فهرست ۴۰۰ تا ۵۰۰ شماره که رضایت دریافت پیام داده‌اند.',
  promissory_note: 'سفته ضمانت (مثلاً ۵۰۰ میلیون ریال).',
  enamad: 'برای خطوط خدماتی که اپراتور آن را می‌خواهد (حداقل ۶ ماه اعتبار).',
  operator_approval: 'پاسخ نهایی اپراتور به درخواست.',
};

/** Open statuses: staff still work on the request (the rest are final). */
export const OPEN_LINE_REQUEST_STATUSES: readonly LineRequestStatus[] = ['submitted', 'in_review', 'waiting_operator'];

export function isLineRequestOpen(status: LineRequestStatus) {
  return OPEN_LINE_REQUEST_STATUSES.includes(status);
}

/** Statuses the staff may move an open request to (never the current one, never `canceled`). */
export function lineRequestTargets(status: LineRequestStatus): LineRequestUpdateStatus[] {
  if (!isLineRequestOpen(status)) return [];
  return (['submitted', 'in_review', 'waiting_operator', 'approved', 'rejected'] as const).filter((s) => s !== status);
}

/** «۳ از ۷» checklist progress. */
export function checklistProgress(r: Pick<LineRequest, 'checklist'>) {
  const done = r.checklist.filter((i) => i.done).length;
  return { done, total: r.checklist.length };
}

const HOUR = 3_600_000;

/** Tone of a waiting time: under 4 hours calm, up to a working day a warning, beyond that late. */
export function waitingTone(ms: number): Tone {
  if (ms >= 24 * HOUR) return 'danger';
  if (ms >= 4 * HOUR) return 'warning';
  return 'neutral';
}
