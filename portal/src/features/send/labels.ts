import type { StatusTone } from '@tekma/ui';
import type { SmsWarning } from '@/api/generated/model';
import type { SmsEncoding } from './sms';

export const encodingLabel: Record<SmsEncoding, string> = { ucs2: 'فارسی', gsm7: 'انگلیسی' };

/** RecipientIssue.reason → a few words. */
export const issueReasonLabel: Record<string, string> = {
  invalid: 'نامعتبر',
  landline: 'تلفن ثابت',
  foreign: 'خارجی',
  duplicate: 'تکراری',
  opted_out: 'لغو۱۱ داده',
  blacklisted: 'لیست سیاه',
};

/** Quote warnings worth showing (scheduled and sandbox are shown elsewhere). */
export const warningLabel: Partial<Record<SmsWarning, { text: string; tone: StatusTone }>> = {
  advertising_window: { text: 'خارج از ساعت ارسال تبلیغاتی است؛ پیام‌ها با شروع بازه ارسال می‌شوند.', tone: 'warning' },
  opt_out_missing: { text: 'پیام تبلیغاتی باید «لغو۱۱» داشته باشد.', tone: 'warning' },
  links: { text: 'متن پیوند دارد؛ برخی اپراتورها آن را کندتر تحویل می‌دهند.', tone: 'info' },
  low_balance: { text: 'پس از این ارسال موجودی برای ارسال مشابه کافی نیست.', tone: 'warning' },
};
