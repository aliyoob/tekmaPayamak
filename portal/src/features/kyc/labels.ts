/**
 * Persian texts of the KYC area: steps, reason codes (with the fix), document
 * types, what each level unlocks, consent texts and the area's problem codes.
 */
import type { StatusTone } from '@tekma/ui';
import {
  BadgeCheck,
  Building2,
  Camera,
  FileSignature,
  FileStack,
  KeyRound,
  LayoutDashboard,
  Megaphone,
  RadioTower,
  Rocket,
  Send,
  ShieldCheck,
  Smartphone,
  UserRound,
  Wallet,
  type LucideIcon,
} from 'lucide-react';
import { isApiError } from '@/api/fetcher';
import type { KycDocumentStatus, KycDocumentType, KycReasonCode, KycStepKey } from '@/api/generated/model';
import { errorMessage } from '@/lib/errors';

export const stepLabel: Record<KycStepKey, string> = {
  mobile: 'موبایل',
  identity: 'هویت',
  company: 'شرکت',
  documents: 'مدارک',
  liveness: 'احراز چهره',
  commitment: 'تعهدنامه',
  review: 'بررسی',
};

export const stepIcon: Record<KycStepKey, LucideIcon> = {
  mobile: Smartphone,
  identity: UserRound,
  company: Building2,
  documents: FileStack,
  liveness: Camera,
  commitment: FileSignature,
  review: ShieldCheck,
};

/** A fixed sentence for each reason code, and how to fix it. */
export const reasonText: Record<KycReasonCode, { text: string; fix: string }> = {
  invalid_national_code: { text: 'کد ملی در ثبت احوال پیدا نشد.', fix: 'کد ملی را با کارت ملی مقایسه و دوباره وارد کنید.' },
  identity_mismatch: { text: 'کد ملی و تاریخ تولد با ثبت احوال یکی نیست.', fix: 'تاریخ تولد را مطابق شناسنامه وارد کنید.' },
  deceased: { text: 'این کد ملی در ثبت احوال فعال نیست.', fix: 'اگر اشتباهی رخ داده، با پشتیبانی تماس بگیرید.' },
  under_age: { text: 'برای احراز باید دست‌کم ۱۸ سال داشته باشید.', fix: 'حساب را به نام فردی بالای ۱۸ سال ثبت کنید.' },
  shahkar_mismatch: { text: 'این شماره موبایل به نام کد ملی شما ثبت نشده است.', fix: 'مدارک هویتی را بارگذاری کنید تا کارشناس بررسی کند.' },
  postal_invalid: { text: 'کد پستی معتبر نیست.', fix: 'کد پستی ۱۰ رقمی محل سکونت را وارد کنید.' },
  company_not_found: { text: 'شناسه ملی شرکت در سامانه اشخاص حقوقی پیدا نشد.', fix: 'شناسه ملی ۱۱ رقمی را از روزنامه رسمی بررسی کنید.' },
  company_inactive: { text: 'شرکت در سامانه اشخاص حقوقی فعال نیست.', fix: 'فقط شرکت‌های فعال قابل احرازند.' },
  not_signatory: { text: 'شما جزو صاحبان امضای شرکت نیستید.', fix: 'روزنامه رسمی و معرفی‌نامه روی سربرگ را بارگذاری کنید.' },
  document_unreadable: { text: 'مدرک بارگذاری‌شده خوانا نیست.', fix: 'تصویر واضح و کامل مدرک را دوباره بارگذاری کنید.' },
  document_missing: { text: 'مدارک لازم کامل نیست.', fix: 'مدارک خواسته‌شده را بارگذاری کنید.' },
  name_mismatch: { text: 'نام در مدارک با نام ثبت‌شده یکی نیست.', fix: 'مدرکی به نام صاحب حساب بارگذاری کنید.' },
  liveness_failed: { text: 'احراز چهره موفق نبود.', fix: 'کارت ملی و سلفی را بارگذاری کنید تا کارشناس بررسی کند.' },
  provider_unavailable: { text: 'سامانه استعلام در دسترس نبود.', fix: 'پرونده برای بررسی کارشناس ارسال شد؛ نیازی به کاری نیست.' },
  other: { text: 'پرونده نیاز به اصلاح دارد.', fix: 'جزئیات را از پشتیبانی بپرسید.' },
};

export const documentLabel: Record<KycDocumentType, { label: string; hint: string }> = {
  national_card: { label: 'کارت ملی', hint: 'هر دو روی کارت، خوانا' },
  selfie: { label: 'سلفی با کارت ملی', hint: 'چهره و کارت در یک قاب' },
  official_gazette: { label: 'روزنامه رسمی', hint: 'آخرین آگهی تغییرات صاحبان امضا' },
  letterhead_introduction: { label: 'معرفی‌نامه', hint: 'روی سربرگ، با مهر و امضا' },
  business_license: { label: 'مجوز کسب‌وکار', hint: 'برای خطوط خدماتی' },
  enamad: { label: 'نماد اعتماد', hint: 'برای خطوط خدماتی' },
  other: { label: 'سایر مدارک', hint: 'در صورت درخواست کارشناس' },
};

export const documentStatusLabel: Record<KycDocumentStatus, { label: string; tone: StatusTone }> = {
  pending: { label: 'در انتظار بررسی', tone: 'warning' },
  accepted: { label: 'پذیرفته شد', tone: 'success' },
  rejected: { label: 'رد شد', tone: 'danger' },
};

export interface LevelInfo {
  level: 0 | 1 | 2;
  title: string;
  icon: LucideIcon;
  unlocks: { icon: LucideIcon; text: string }[];
}

/** What each level unlocks (plan §4.2), in a few words. */
export const LEVELS: LevelInfo[] = [
  {
    level: 0,
    title: 'ثبت‌نام',
    icon: Smartphone,
    unlocks: [
      { icon: LayoutDashboard, text: 'پنل و تعرفه‌ها' },
      { icon: KeyRound, text: 'کلید آزمایشی API' },
      { icon: Send, text: 'ارسال آزمایشی به خودتان' },
    ],
  },
  {
    level: 1,
    title: 'احراز پایه',
    icon: BadgeCheck,
    unlocks: [
      { icon: Wallet, text: 'شارژ آنلاین کیف پول' },
      { icon: Send, text: 'ارسال واقعی با خط اشتراکی' },
      { icon: KeyRound, text: 'کلید اصلی API' },
    ],
  },
  {
    level: 2,
    title: 'احراز کامل',
    icon: ShieldCheck,
    unlocks: [
      { icon: Megaphone, text: 'ارسال تبلیغاتی، سقف کامل' },
      { icon: RadioTower, text: 'خط اختصاصی و خدماتی' },
      { icon: Rocket, text: 'همه امکانات پنل' },
    ],
  },
];

/** Consent to the level-1 inquiries (server version 1405-09-v1). */
export const INQUIRY_CONSENT =
  'به تکما پیامک اجازه می‌دهم کد ملی، تاریخ تولد، موبایل صاحب حساب و کد پستی مرا برای احراز هویت از ثبت احوال، شاهکار و پست استعلام کند. این اطلاعات رمزنگاری‌شده و فقط برای احراز هویت و الزامات قانونی نگهداری می‌شود.';

/** Consent to the legal-entity inquiry. */
export const COMPANY_CONSENT =
  'به تکما پیامک اجازه می‌دهم اطلاعات ثبتی، وضعیت و صاحبان امضای شرکت را از سامانه اشخاص حقوقی استعلام کند و نمایندگی مرا با آن تطبیق دهد.';

/** Area problem codes not (yet) in src/lib/errors.ts. */
const kycProblems: Record<string, string> = {
  under_age: 'برای احراز باید دست‌کم ۱۸ سال داشته باشید.',
  level1_required: 'ابتدا احراز پایه (سطح ۱) را کامل کنید.',
  liveness_passed: 'احراز چهره شما قبلاً انجام شده است.',
  liveness_completed: 'این نشست احراز چهره تمام شده است؛ دوباره شروع کنید.',
  liveness_unavailable: 'احراز چهره فعلاً در دسترس نیست؛ مدارک را بارگذاری کنید.',
  commitment_signed: 'تعهدنامه قبلاً امضا شده است.',
  too_many_documents: 'تعداد مدارک بیش از حد مجاز است؛ موارد اضافه را حذف کنید.',
  inquiry_unavailable: 'سامانه استعلام فعلاً در دسترس نیست؛ کمی بعد دوباره تلاش کنید.',
  otp_unavailable: 'ارسال کد فعلاً ممکن نیست؛ کمی بعد دوباره تلاش کنید.',
};

export function kycErrorMessage(error: unknown): string {
  if (isApiError(error) && kycProblems[error.code]) return kycProblems[error.code]!;
  return errorMessage(error);
}

/** `409 kyc_incomplete` lists what is missing in `detail` («missing: commitment, documents.selfie»). */
export function missingFromDetail(detail: string | undefined): string[] {
  if (!detail) return [];
  const m = /missing:?\s*(.+)$/i.exec(detail);
  return (m ? m[1]! : detail)
    .split(/[,\s]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

/** «documents.selfie» → «سلفی با کارت ملی»; «commitment» → «تعهدنامه». */
export function missingLabel(item: string): string {
  const [step, doc] = item.split('.');
  if (step === 'documents' && doc && doc in documentLabel) return documentLabel[doc as KycDocumentType].label;
  if (step && step in stepLabel) return stepLabel[step as KycStepKey];
  return item;
}
