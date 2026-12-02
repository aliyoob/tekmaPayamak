import type { StatusTone } from '@tekma/ui';
import type { LineRequestKind, LineRequestStatus, LineStatus } from '@/api/generated/model';

export const lineStatusLabel: Record<LineStatus, { label: string; tone: StatusTone }> = {
  active: { label: 'فعال', tone: 'success' },
  inactive: { label: 'غیرفعال', tone: 'neutral' },
  expired: { label: 'منقضی', tone: 'danger' },
};

export const requestStatusLabel: Record<LineRequestStatus, { label: string; tone: StatusTone }> = {
  submitted: { label: 'ثبت شد', tone: 'info' },
  in_review: { label: 'در حال بررسی', tone: 'pending' },
  waiting_operator: { label: 'در انتظار اپراتور', tone: 'warning' },
  approved: { label: 'تأیید شد', tone: 'success' },
  rejected: { label: 'رد شد', tone: 'danger' },
  canceled: { label: 'لغو شد', tone: 'neutral' },
};

export const requestKindLabel: Record<LineRequestKind, string> = {
  dedicated: 'خط اختصاصی',
  service_conversion: 'تبدیل به خدماتی',
};

export const checklistLabel: Record<string, string> = {
  kyc_level2: 'احراز سطح ۲',
  company: 'حساب حقوقی',
  commitment_letter: 'تعهدنامه',
  consent_list: 'رضایت‌نامه مخاطبان',
  promissory_note: 'سفته ضمانت',
  enamad: 'نماد اعتماد',
  operator_approval: 'تأیید اپراتور',
};

/** The happy path of a request, for the stepper. */
export const REQUEST_FLOW: LineRequestStatus[] = ['submitted', 'in_review', 'waiting_operator', 'approved'];

export const OPEN_STATUSES: LineRequestStatus[] = ['submitted', 'in_review', 'waiting_operator'];

/** Dedicated number prefixes; 1000 and 3000 are for companies only. */
export const PREFIXES = [
  { value: '2000', hint: 'خدماتی' },
  { value: '3000', hint: 'حقوقی', company: true },
  { value: '1000', hint: 'حقوقی', company: true },
  { value: '9000', hint: 'کد تأیید' },
  { value: '5000', hint: 'تبلیغاتی' },
] as const;
