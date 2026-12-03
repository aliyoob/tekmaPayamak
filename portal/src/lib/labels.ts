/**
 * Persian labels (and StatusBadge tones) for the API's enums, defined once.
 * Pages import from here instead of writing their own maps.
 */
import { toPersianDigits, type StatusTone } from '@tekma/ui';
import type {
  AccountStatus,
  AccountType,
  KycStatus,
  LineClass,
  MessageStatus,
  PaymentStatus,
  Permission,
  Role,
  TemplateStatus,
  TicketCategory,
  TicketStatus,
  TopupStatus,
} from '@/api/generated/model';

export type Labeled = { label: string; tone: StatusTone };

export const roleLabel: Record<Role, string> = {
  owner: 'مالک',
  admin: 'مدیر',
  finance: 'مالی',
  sender: 'ارسال‌کننده',
  developer: 'توسعه‌دهنده',
  viewer: 'فقط‌خواندنی',
};

export const permissionLabel: Record<Permission, string> = {
  'account.manage': 'مدیریت حساب',
  'activity.read': 'مشاهده فعالیت‌ها',
  'team.manage': 'مدیریت تیم',
  'kyc.manage': 'احراز هویت',
  'wallet.read': 'مشاهده کیف پول',
  'wallet.pay': 'پرداخت',
  'messages.send': 'ارسال پیامک',
  'messages.read': 'مشاهده گزارش‌ها',
  'templates.manage': 'مدیریت الگوها',
  'contacts.read': 'مشاهده دفترچه تلفن',
  'contacts.manage': 'مدیریت دفترچه تلفن',
  'lines.request': 'درخواست خط',
  'developers.manage': 'کلیدها و وب‌هوک‌ها',
  'support.use': 'پشتیبانی',
};

export const accountTypeLabel: Record<AccountType, string> = { individual: 'حقیقی', company: 'حقوقی' };

export const accountStatusLabel: Record<AccountStatus, Labeled> = {
  pending_kyc: { label: 'در انتظار احراز', tone: 'warning' },
  active: { label: 'فعال', tone: 'success' },
  suspended: { label: 'معلق', tone: 'danger' },
  closed: { label: 'بسته', tone: 'neutral' },
};

export const kycStatusLabel: Record<KycStatus, Labeled> = {
  not_submitted: { label: 'ارسال نشده', tone: 'neutral' },
  checking: { label: 'در حال استعلام', tone: 'pending' },
  pending: { label: 'در حال بررسی', tone: 'info' },
  verified: { label: 'تأیید شده', tone: 'success' },
  rejected: { label: 'رد شده', tone: 'danger' },
};

/** «سطح ۱» */
export const kycLevelLabel = (level: number) => `سطح ${toPersianDigits(level)}`;

/** What each level unlocks, in a few words. */
export const kycLevelHint: Record<number, string> = {
  0: 'فقط ارسال آزمایشی',
  1: 'ارسال واقعی و شارژ آنلاین',
  2: 'خط اختصاصی و سقف بالاتر',
};

export const messageStatusLabel: Record<MessageStatus, Labeled> = {
  ACCEPTED: { label: 'پذیرفته شد', tone: 'pending' },
  DEFERRED: { label: 'به تعویق افتاد', tone: 'warning' },
  QUEUED: { label: 'در صف', tone: 'pending' },
  SUBMITTING: { label: 'در حال ارسال', tone: 'pending' },
  SUBMITTED: { label: 'ارسال شد', tone: 'info' },
  QUEUED_AT_PROVIDER: { label: 'در صف مخابرات', tone: 'info' },
  SENT_TO_OPERATOR: { label: 'به اپراتور رسید', tone: 'info' },
  DELIVERED: { label: 'تحویل شد', tone: 'success' },
  UNDELIVERED: { label: 'تحویل نشد', tone: 'danger' },
  EXPIRED: { label: 'منقضی شد', tone: 'danger' },
  UNKNOWN: { label: 'نامشخص', tone: 'neutral' },
  REJECTED_BLACKLIST: { label: 'لیست سیاه', tone: 'danger' },
  REJECTED_CONTENT: { label: 'رد محتوا', tone: 'danger' },
  REJECTED_SENDER: { label: 'رد خط فرستنده', tone: 'danger' },
  REJECTED_INVALID: { label: 'شماره نامعتبر', tone: 'danger' },
  FAILED_PROVIDER: { label: 'خطای ارسال', tone: 'danger' },
  FAILED: { label: 'ناموفق', tone: 'danger' },
  AMBIGUOUS: { label: 'در حال پیگیری', tone: 'warning' },
  CANCELED: { label: 'لغو شد', tone: 'neutral' },
};

/** Message statuses grouped for charts and request progress. */
export const messageStatusGroup = (s: MessageStatus): 'delivered' | 'failed' | 'pending' | 'canceled' =>
  s === 'DELIVERED' ? 'delivered' : s === 'CANCELED' ? 'canceled' : messageStatusLabel[s].tone === 'danger' ? 'failed' : 'pending';

export type Operator = 'mci' | 'irancell' | 'rightel' | 'mvno' | 'unknown';

export const operatorLabel: Record<Operator, string> = {
  mci: 'همراه اول',
  irancell: 'ایرانسل',
  rightel: 'رایتل',
  mvno: 'سایر اپراتورها',
  unknown: 'نامشخص',
};

export const lineClassLabel: Record<LineClass, string> = { advertising: 'تبلیغاتی', service: 'خدماتی', otp: 'رمز یکبارمصرف' };

export const templateStatusLabel: Record<TemplateStatus, Labeled> = {
  pending: { label: 'در انتظار تأیید', tone: 'warning' },
  approved: { label: 'تأیید شده', tone: 'success' },
  rejected: { label: 'رد شده', tone: 'danger' },
};

export const paymentStatusLabel: Record<PaymentStatus, Labeled> = {
  pending: { label: 'در انتظار پرداخت', tone: 'pending' },
  paid: { label: 'پرداخت شد', tone: 'success' },
  failed: { label: 'ناموفق', tone: 'danger' },
  canceled: { label: 'لغو شد', tone: 'neutral' },
  expired: { label: 'منقضی شد', tone: 'neutral' },
};

export const topupStatusLabel: Record<TopupStatus, Labeled> = {
  pending: { label: 'در انتظار بررسی', tone: 'warning' },
  approved: { label: 'تأیید شد', tone: 'success' },
  rejected: { label: 'رد شد', tone: 'danger' },
};

export const ticketStatusLabel: Record<TicketStatus, Labeled> = {
  open: { label: 'باز', tone: 'info' },
  answered: { label: 'پاسخ داده شد', tone: 'success' },
  closed: { label: 'بسته', tone: 'neutral' },
};

export const ticketCategoryLabel: Record<TicketCategory, string> = {
  technical: 'فنی',
  billing: 'مالی',
  kyc: 'احراز هویت',
  lines: 'خطوط',
  other: 'سایر',
};
