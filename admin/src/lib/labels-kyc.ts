/**
 * Persian labels for the enums of kyc.yaml (KYC queue and case files,
 * online payments). Typed as Record<Enum, …> so a value added to the spec
 * breaks `pnpm typecheck` until it has a label.
 */
import type {
  AccountType,
  KycCheckKind,
  KycCheckOutcome,
  KycCompanyCompanyStatus,
  KycConsentKind,
  KycDocumentStatus,
  KycDocumentType,
  KycHistoryEntryActorType,
  KycLivenessSessionStatus,
  KycPersonRole,
  KycQueueFilter,
  KycReasonCode,
  KycReviewDecision,
  KycRiskFlag,
  KycSubjectStatus,
  PaymentStatus,
} from '@/api/kyc/model';
import type { Tone } from './labels';

/** Reason codes as the reviewer reads them. */
export const kycReasonLabel: Record<KycReasonCode, string> = {
  invalid_national_code: 'کد ملی در ثبت احوال پیدا نشد',
  identity_mismatch: 'کد ملی و تاریخ تولد مطابقت ندارد',
  deceased: 'کد ملی متعلق به فرد فوت‌شده است',
  under_age: 'کمتر از ۱۸ سال',
  shahkar_mismatch: 'موبایل به نام این کد ملی نیست (شاهکار)',
  postal_invalid: 'کد پستی نامعتبر',
  company_not_found: 'شرکت در سامانه اشخاص حقوقی پیدا نشد',
  company_inactive: 'شرکت فعال نیست (منحل یا در حال تصفیه)',
  not_signatory: 'نماینده صاحب امضای شرکت نیست',
  document_unreadable: 'مدرک خوانا نیست',
  document_missing: 'مدارک ناقص است',
  name_mismatch: 'نام در مدارک با نام ثبت‌شده مطابقت ندارد',
  liveness_failed: 'زنده‌سنجی ناموفق',
  provider_unavailable: 'سامانه استعلام در دسترس نبود',
  other: 'سایر (نیاز به اصلاح پرونده)',
};

/** What the customer reads for each reason (internal/kyc reasons.go), shown before deciding. */
export const kycReasonCustomerText: Record<KycReasonCode, string> = {
  invalid_national_code: 'کد ملی واردشده در ثبت احوال پیدا نشد.',
  identity_mismatch: 'کد ملی و تاریخ تولد با اطلاعات ثبت احوال مطابقت ندارد.',
  deceased: 'این کد ملی در ثبت احوال به نام فرد فوت‌شده ثبت شده است.',
  under_age: 'برای احراز هویت باید دست‌کم ۱۸ سال داشته باشید.',
  shahkar_mismatch: 'این شماره موبایل به نام کد ملی شما ثبت نشده است.',
  postal_invalid: 'کد پستی معتبر نیست.',
  company_not_found: 'شناسه ملی شرکت در سامانه اشخاص حقوقی پیدا نشد.',
  company_inactive: 'شرکت در سامانه اشخاص حقوقی فعال نیست (منحل یا در حال تصفیه).',
  not_signatory: 'نماینده جزو صاحبان امضای مجاز شرکت نیست.',
  document_unreadable: 'مدرک بارگذاری‌شده خوانا نیست.',
  document_missing: 'مدارک لازم کامل نیست.',
  name_mismatch: 'نام در مدارک با نام ثبت‌شده مطابقت ندارد.',
  liveness_failed: 'زنده‌سنجی موفق نبود.',
  provider_unavailable: 'سامانه استعلام در دسترس نبود؛ پرونده شما برای بررسی کارشناس ارسال شد.',
  other: 'پرونده شما نیاز به اصلاح دارد.',
};

/** Reasons an admin picks when rejecting a document (the rest come from inquiries). */
export const DOCUMENT_REJECT_REASONS: readonly KycReasonCode[] = ['document_unreadable', 'name_mismatch', 'document_missing', 'not_signatory', 'other'];
/** Reasons an admin picks when rejecting a case. */
export const CASE_REJECT_REASONS: readonly KycReasonCode[] = [
  'document_unreadable',
  'document_missing',
  'name_mismatch',
  'shahkar_mismatch',
  'identity_mismatch',
  'not_signatory',
  'company_inactive',
  'company_not_found',
  'liveness_failed',
  'invalid_national_code',
  'deceased',
  'under_age',
  'other',
];

export const kycRiskFlagLabel: Record<KycRiskFlag, string> = {
  shared_national_code: 'کد ملی در حساب دیگر',
  repeated_shahkar_failures: 'شاهکار ناموفق مکرر',
  ip_burst: 'ثبت‌نام‌های پشت‌سرهم از یک IP',
  liveness_failed: 'زنده‌سنجی ناموفق',
  company_inactive: 'شرکت غیرفعال',
};
export const kycRiskFlagHint: Record<KycRiskFlag, string> = {
  shared_national_code: 'کد ملی این شخص در حساب دیگری هم استفاده شده است.',
  repeated_shahkar_failures: 'دست‌کم دو بار تطبیق موبایل و کد ملی (شاهکار) ناموفق بوده است.',
  ip_burst: 'IP پذیرش رضایت‌نامه در یک روز در دست‌کم سه حساب دیگر هم استفاده شده است.',
  liveness_failed: 'زنده‌سنجی این حساب ناموفق بوده است.',
  company_inactive: 'شرکت منحل یا در حال تصفیه است.',
};

export const kycQueueFilterLabel: Record<KycQueueFilter, string> = {
  queue: 'صف بررسی (در انتظار و درخواست بررسی)',
  in_review: 'فقط درخواست‌های بررسی',
  all: 'همه حساب‌ها',
  not_submitted: 'ارسال‌نشده',
  checking: 'در حال استعلام',
  pending: 'در انتظار بررسی',
  verified: 'تأییدشده',
  rejected: 'ردشده',
};

export const accountTypeLabel: Record<AccountType, string> = {
  individual: 'حقیقی',
  company: 'حقوقی',
};

export const kycCheckKindLabel: Record<KycCheckKind, string> = {
  civil_registry: 'ثبت احوال',
  shahkar: 'شاهکار (موبایل و کد ملی)',
  legal_entity: 'اشخاص حقوقی',
  signatory: 'صاحبان امضا',
  postal: 'کد پستی',
  iban: 'شبا',
  liveness: 'زنده‌سنجی',
};

export const kycCheckOutcomeLabel: Record<KycCheckOutcome, string> = {
  pass: 'موفق',
  fail: 'ناموفق',
  review: 'نیازمند بررسی',
  error: 'خطای سرویس‌دهنده',
};
export const kycCheckOutcomeTone: Record<KycCheckOutcome, Tone> = {
  pass: 'success',
  fail: 'danger',
  review: 'warning',
  error: 'neutral',
};

export const kycSubjectStatusLabel: Record<KycSubjectStatus, string> = {
  checking: 'در حال استعلام',
  verified: 'تأییدشده',
  pending: 'نیازمند بررسی',
  rejected: 'ردشده',
  superseded: 'جایگزین‌شده',
};
export const kycSubjectStatusTone: Record<KycSubjectStatus, Tone> = {
  checking: 'info',
  verified: 'success',
  pending: 'warning',
  rejected: 'danger',
  superseded: 'neutral',
};

export const kycPersonRoleLabel: Record<KycPersonRole, string> = {
  holder: 'صاحب حساب',
  representative: 'نماینده شرکت',
};

export const kycCompanyStatusLabel: Record<NonNullable<KycCompanyCompanyStatus>, string> = {
  active: 'فعال',
  dissolved: 'منحل',
  liquidating: 'در حال تصفیه',
  unknown: 'نامعلوم',
};
export const kycCompanyStatusTone: Record<NonNullable<KycCompanyCompanyStatus>, Tone> = {
  active: 'success',
  dissolved: 'danger',
  liquidating: 'danger',
  unknown: 'neutral',
};

/** Document types of the portal (a superset of core's KycDocumentType). */
export const kycCaseDocumentTypeLabel: Record<KycDocumentType, string> = {
  national_card: 'کارت ملی',
  birth_certificate: 'شناسنامه',
  official_gazette: 'روزنامه رسمی',
  company_registration: 'آگهی تأسیس / ثبت شرکت',
  business_license: 'جواز کسب',
  selfie: 'سلفی',
  liveness_video: 'ویدیوی زنده‌سنجی',
  commitment_letter: 'تعهدنامه',
  letterhead_introduction: 'معرفی‌نامه روی سربرگ',
  enamad: 'اینماد',
  promissory_note: 'سفته',
  other: 'سایر',
};

export const kycDocumentStatusLabel: Record<KycDocumentStatus, string> = {
  pending: 'در انتظار بررسی',
  accepted: 'پذیرفته',
  rejected: 'ردشده',
};
export const kycDocumentStatusTone: Record<KycDocumentStatus, Tone> = {
  pending: 'warning',
  accepted: 'success',
  rejected: 'danger',
};

export const kycLivenessStatusLabel: Record<KycLivenessSessionStatus, string> = {
  started: 'شروع‌شده',
  passed: 'موفق',
  failed: 'ناموفق',
  expired: 'منقضی',
};
export const kycLivenessStatusTone: Record<KycLivenessSessionStatus, Tone> = {
  started: 'info',
  passed: 'success',
  failed: 'danger',
  expired: 'neutral',
};

export const kycConsentKindLabel: Record<KycConsentKind, string> = {
  inquiry: 'رضایت استعلام هویت',
  company_inquiry: 'رضایت استعلام شرکت',
  commitment: 'تعهدنامه',
};

export const kycReviewDecisionLabel: Record<KycReviewDecision, string> = {
  approve: 'تأیید',
  reject: 'رد',
  first_approval: 'تأیید اول (چهارچشم)',
};
export const kycReviewDecisionTone: Record<KycReviewDecision, Tone> = {
  approve: 'success',
  reject: 'danger',
  first_approval: 'info',
};

export const kycActorTypeLabel: Record<KycHistoryEntryActorType, string> = {
  admin: 'ادمین',
  system: 'سیستم',
  api_key: 'کلید API',
  customer: 'مشتری',
};

/** Audit actions of a case history; unknown actions are shown as their code. */
export const kycHistoryActionLabel: Record<string, string> = {
  'kyc.person_submit': 'ارسال اطلاعات هویتی',
  'kyc.person_result': 'نتیجه استعلام شخص',
  'kyc.company_submit': 'ارسال اطلاعات شرکت',
  'kyc.company_result': 'نتیجه استعلام شرکت',
  'kyc.check': 'استعلام',
  'kyc.liveness_start': 'شروع زنده‌سنجی',
  'kyc.liveness_result': 'نتیجه زنده‌سنجی',
  'kyc.commitment_sign': 'امضای تعهدنامه',
  'kyc.document_upload': 'بارگذاری مدرک',
  'kyc.document_delete': 'حذف مدرک',
  'kyc.document_review': 'بررسی مدرک',
  'kyc.review_submit': 'درخواست بررسی',
  'kyc.first_approval': 'تأیید اول (چهارچشم)',
  'kyc.approve': 'تأیید احراز هویت',
  'kyc.reject': 'رد احراز هویت',
  'kyc.export': 'خروجی پرونده برای مراجع',
  'kyc.case_view': 'مشاهده پرونده',
  'kyc.document_view': 'مشاهده مدرک',
  'kyc.liveness_view': 'مشاهده زنده‌سنجی',
  'kyc.maintenance': 'نگهداری خودکار',
  'tenant.kyc_upload': 'بارگذاری مدرک توسط ادمین',
  'tenant.kyc_delete': 'حذف مدرک توسط ادمین',
  'tenant.kyc_download': 'دریافت مدرک توسط ادمین',
  'tenant.kyc_approve': 'تأیید مدارک (بخش مشتریان)',
  'tenant.kyc_reject': 'رد یا لغو تأیید (بخش مشتریان)',
};

/** Steps a decision may still miss (409 kyc_incomplete, `detail: "missing: a, b"`). */
const missingStepLabel: Record<string, string> = {
  identity: 'احراز شخص (کد ملی و استعلام)',
  company: 'ثبت و استعلام شرکت',
  commitment: 'امضای تعهدنامه',
  liveness: 'زنده‌سنجی',
  mobile: 'تأیید موبایل',
  documents: 'مدارک',
};

/** «امضای تعهدنامه، مدرک «روزنامه رسمی»» from the kyc_incomplete detail. */
export function missingStepsText(detail: string | null | undefined): string | null {
  const list = /missing:\s*(.+)$/.exec(detail ?? '')?.[1];
  if (!list) return null;
  return list
    .split(',')
    .map((k) => k.trim())
    .filter(Boolean)
    .map((k) => {
      if (k.startsWith('documents.')) {
        const type = k.slice('documents.'.length) as KycDocumentType;
        return `مدرک «${kycCaseDocumentTypeLabel[type] ?? type}»`;
      }
      return missingStepLabel[k] ?? k;
    })
    .join('، ');
}

/** Persian explanation of a four-eyes refusal by the server's detail. */
export function fourEyesText(detail: string | null | undefined): string | null {
  const d = detail ?? '';
  if (d.includes('yourself')) return 'تأیید اول را خودتان ثبت کرده‌اید؛ تأیید دوم باید با ادمین دیگری باشد.';
  if (d.includes('first approver created your account')) return 'ادمین تأییدکننده اول حساب شما را ساخته یا رمزتان را بازنشانی کرده است.';
  if (d.includes("created the first approver's account")) return 'شما حساب ادمین تأییدکننده اول را ساخته یا رمزش را بازنشانی کرده‌اید.';
  if (d.includes('same admin issued')) return 'هر دو تأییدکننده را یک ادمین ساخته است؛ تأیید دوم باید با ادمینی مستقل باشد.';
  return null;
}

export const paymentStatusLabel: Record<PaymentStatus, string> = {
  pending: 'در انتظار پرداخت',
  paid: 'پرداخت‌شده',
  failed: 'ناموفق',
  canceled: 'لغوشده',
  expired: 'منقضی',
};
export const paymentStatusTone: Record<PaymentStatus, Tone> = {
  pending: 'info',
  paid: 'success',
  failed: 'danger',
  canceled: 'neutral',
  expired: 'neutral',
};

export const paymentGatewayLabel: Record<string, string> = {
  zibal: 'زیبال',
  vandar: 'وندار',
  fake: 'درگاه آزمایشی',
};

/** Masked national code for screens: «۰۰۱۲•••۶۷۹». */
export function maskNationalCode(code: string): string {
  if (code.length < 7) return '•'.repeat(code.length);
  return `${code.slice(0, 4)}${'•'.repeat(code.length - 7)}${code.slice(-3)}`;
}
