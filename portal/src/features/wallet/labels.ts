/** Persian labels of the wallet area: ledger kinds, payment failures, price-list enums. */
import type { Tone } from '@tekma/ui';
import { ArrowDownToLine, ArrowUpFromLine, Banknote, CreditCard, Gift, Landmark, Lock, LockOpen, RotateCcw, Scale, Send, type LucideIcon } from 'lucide-react';
import type { PriceRowChannel, PriceRowEncoding, PriceRowLineClass, PriceRowOperator } from '@/api/generated/model';
import { lineClassLabel, operatorLabel } from '@/lib/labels';

export interface LedgerKindInfo {
  label: string;
  icon: LucideIcon;
  tone: Tone;
}

const LEDGER_KINDS: Record<string, LedgerKindInfo> = {
  topup: { label: 'واریز بانکی', icon: Landmark, tone: 'green' },
  topup_online: { label: 'شارژ آنلاین', icon: CreditCard, tone: 'green' },
  hold: { label: 'رزرو برای ارسال', icon: Lock, tone: 'orange' },
  capture: { label: 'هزینه ارسال', icon: Send, tone: 'indigo' },
  release: { label: 'آزادسازی رزرو', icon: LockOpen, tone: 'sky' },
  refund: { label: 'بازگشت وجه', icon: RotateCcw, tone: 'violet' },
  adjustment: { label: 'اصلاح حساب', icon: Scale, tone: 'slate' },
  gift: { label: 'اعتبار هدیه', icon: Gift, tone: 'violet' },
};

export function ledgerKind(kind: string, amount: number): LedgerKindInfo {
  return LEDGER_KINDS[kind] ?? { label: kind, icon: amount >= 0 ? ArrowDownToLine : ArrowUpFromLine, tone: 'slate' };
}

export const failureText: Record<string, string> = {
  canceled_by_user: 'پرداخت را در صفحه بانک لغو کردید.',
  bank_declined: 'بانک تراکنش را نپذیرفت.',
  gateway_error: 'درگاه پرداخت پاسخ نداد.',
  insufficient_funds: 'موجودی کارت کافی نبود.',
  expired: 'مهلت پرداخت تمام شد.',
};

export const failureMessage = (code: string | null | undefined) => (code && failureText[code]) || 'پرداخت انجام نشد.';

export const methodInfo = {
  online: { label: 'پرداخت آنلاین', hint: 'فوری، با همه کارت‌های شتاب', icon: CreditCard },
  bank: { label: 'واریز بانکی', hint: 'ثبت فیش؛ پس از بررسی شارژ می‌شود', icon: Banknote },
} as const;

export type TopupMethod = keyof typeof methodInfo;

export const channelLabel: Record<PriceRowChannel, string> = {
  sms: 'پیامک',
  otp: 'کد یکبارمصرف',
  voice_tts: 'تماس صوتی (متن)',
  voice_file: 'تماس صوتی (فایل)',
  voice_otp: 'کد صوتی',
  smart: 'پیامک هوشمند',
};

export const priceOperatorLabel = (o: PriceRowOperator) => (o === 'any' ? 'همه اپراتورها' : operatorLabel[o]);
export const encodingLabel: Record<PriceRowEncoding, string> = { any: 'همه', gsm7: 'لاتین', ucs2: 'فارسی' };
export const priceLineClassLabel = (c: PriceRowLineClass) => (c === 'any' ? 'همه خطوط' : lineClassLabel[c]);

/** Wallet problem codes not (yet) in src/lib/errors.ts. */
export const walletProblems: Record<string, string> = {
  gateway_unavailable: 'درگاه پرداخت فعلاً در دسترس نیست؛ کمی بعد دوباره تلاش کنید.',
};
