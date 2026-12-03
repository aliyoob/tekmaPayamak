/**
 * Persian messages for the Portal API's stable problem codes
 * (backend/api/portal/openapi.yaml). The UI never shows the server's English
 * `title`/`detail` for a known code. Add new codes here, in one place.
 */
import { toPersianDigits } from '@tekma/ui/format';
import type { FieldValues, Path, UseFormSetError } from 'react-hook-form';
import { ApiError, isApiError } from '@/api/fetcher';
import type { ProblemFieldError } from '@/api/generated/model';

export const problemMessages: Record<string, string> = {
  // transport / generic
  network_error: 'ارتباط با سرور برقرار نشد. اتصال اینترنت را بررسی کنید.',
  upstream_unavailable: 'سرور در دسترس نیست. چند لحظه بعد دوباره تلاش کنید.',
  upstream_timeout: 'پاسخ سرور طول کشید. نتیجه را با بازخوانی صفحه بررسی کنید.',
  portal_api_not_configured: 'نشانی API روی سرور پنل تنظیم نشده است (PORTAL_API_ORIGIN).',
  internal: 'خطای داخلی سرور. دوباره تلاش کنید.',
  invalid_json: 'درخواست قالب درستی ندارد.',
  invalid_request: 'پارامترهای درخواست نامعتبر است.',
  payload_too_large: 'حجم فایل یا درخواست بیش از حد مجاز است.',
  unsupported_file: 'این نوع فایل پذیرفته نیست.',
  validation_failed: 'برخی مقادیر نامعتبرند؛ خطاهای فرم را ببینید.',
  not_found: 'مورد درخواستی پیدا نشد.',
  rate_limited: 'تعداد درخواست‌ها زیاد است. کمی بعد دوباره تلاش کنید.',
  forbidden: 'نقش شما در این حساب اجازه این کار را ندارد.',
  method_not_allowed: 'این عملیات پشتیبانی نمی‌شود.',
  csrf_failed: 'نشست امنیتی منقضی شده است. صفحه را بازخوانی کنید.',
  idempotency_key_reused: 'این فرم قبلاً با مقادیر دیگری ارسال شده است. صفحه را بازخوانی کنید.',
  gateway_error: 'درگاه یا سرویس استعلام پاسخ نداد. کمی بعد دوباره تلاش کنید.',

  // auth / session
  unauthorized: 'نشست شما به پایان رسیده است. دوباره وارد شوید.',
  no_account: 'عضو هیچ حسابی نیستید.',
  invalid_credentials: 'موبایل یا رمز عبور نادرست است.',
  too_many_attempts: 'تلاش‌های ناموفق زیاد بود. کمی بعد دوباره امتحان کنید.',
  invalid_code: 'کد واردشده درست نیست.',
  challenge_expired: 'مهلت این کد تمام شده است. کد تازه بگیرید.',
  mobile_registered: 'با این موبایل قبلاً ثبت‌نام شده است. وارد شوید.',
  weak_password: 'رمز عبور ضعیف است. رمزی طولانی‌تر و غیرقابل‌حدس انتخاب کنید.',
  invalid_mobile: 'شماره موبایل ایران را درست وارد کنید.',
  token_expired: 'این پیوند منقضی شده یا قبلاً استفاده شده است.',
  no_email: 'ایمیلی برای حساب ثبت نشده است.',
  email_verified: 'ایمیل شما قبلاً تأیید شده است.',
  totp_enabled: 'تأیید دومرحله‌ای از قبل روشن است.',
  no_pending_totp: 'راه‌اندازی تأیید دومرحله‌ای شروع نشده است. دوباره شروع کنید.',
  invitation_expired: 'مهلت این دعوت تمام شده است.',

  // team
  owner_immutable: 'نقش مالک حساب قابل تغییر یا حذف نیست.',
  self_change: 'نقش خودتان را نمی‌توانید تغییر دهید.',
  already_member: 'این موبایل از قبل عضو حساب است.',
  already_invited: 'برای این موبایل دعوت فعالی وجود دارد.',

  // kyc
  kyc_required: 'برای این کار ابتدا احراز هویت را کامل کنید.',
  kyc_level_required: 'برای این کار سطح احراز بالاتری لازم است.',
  kyc_already_verified: 'احراز هویت این حساب کامل است.',
  kyc_in_review: 'پرونده احراز شما در حال بررسی است.',
  kyc_in_progress: 'استعلام در حال انجام است؛ چند لحظه صبر کنید.',
  kyc_incomplete: 'مراحل احراز هنوز کامل نیست.',
  kyc_attempts_exceeded: 'سقف تلاش امروز پر شد. فردا دوباره امتحان کنید.',
  invalid_national_code: 'کد ملی نامعتبر است.',
  invalid_birth_date: 'تاریخ تولد نامعتبر است.',
  invalid_company_id: 'شناسه ملی شرکت نامعتبر است.',
  postal_invalid: 'کد پستی معتبر نیست.',
  company_inactive: 'وضعیت ثبتی شرکت فعال نیست.',
  company_required: 'این بخش برای حساب‌های حقوقی است.',
  not_company_account: 'این بخش برای حساب‌های حقوقی است.',
  consent_required: 'برای ادامه، رضایت استعلام را تأیید کنید.',
  liveness_expired: 'مهلت احراز زنده تمام شد. دوباره شروع کنید.',
  document_locked: 'این مدرک در حال بررسی است و تغییر نمی‌کند.',
  under_age: 'برای احراز باید دست‌کم ۱۸ سال داشته باشید.',
  level1_required: 'ابتدا احراز پایه (سطح ۱) را کامل کنید.',
  liveness_passed: 'احراز چهره شما قبلاً انجام شده است.',
  liveness_completed: 'این نشست احراز چهره تمام شده است؛ دوباره شروع کنید.',
  liveness_unavailable: 'احراز چهره فعلاً در دسترس نیست؛ مدارک را بارگذاری کنید.',
  commitment_signed: 'تعهدنامه قبلاً امضا شده است.',
  too_many_documents: 'تعداد مدارک بیش از حد مجاز است؛ موارد اضافه را حذف کنید.',
  inquiry_unavailable: 'سامانه استعلام فعلاً در دسترس نیست؛ کمی بعد دوباره تلاش کنید.',
  otp_unavailable: 'ارسال کد فعلاً ممکن نیست؛ کمی بعد دوباره تلاش کنید.',

  // wallet
  amount_out_of_range: 'مبلغ خارج از محدوده مجاز است.',
  daily_topup_limit: 'سقف شارژ روزانه حساب‌های تازه پر شده است.',
  duplicate_reference: 'این شماره پیگیری قبلاً ثبت شده است.',
  insufficient_funds: 'موجودی کیف پول کافی نیست.',
  gateway_unavailable: 'درگاه پرداخت فعلاً در دسترس نیست؛ کمی بعد دوباره تلاش کنید.',

  // messaging / templates / lines
  invalid_recipients: 'گیرنده معتبری پیدا نشد.',
  daily_limit_exceeded: 'سقف ارسال روزانه حساب پر شده است.',
  tenant_inactive: 'حساب شما فعلاً اجازه ارسال واقعی ندارد.',
  content_rejected: 'متن پیام با قوانین محتوا رد شد.',
  line_not_allowed: 'این خط برای حساب شما فعال نیست.',
  template_not_approved: 'این الگو هنوز تأیید نشده است.',
  template_params: 'تعداد متغیرهای الگو درست نیست.',
  not_cancelable: 'این درخواست دیگر قابل لغو نیست.',
  request_open: 'یک درخواست باز دیگر دارید.',
  request_closed: 'این درخواست بسته شده است.',

  // contacts
  contact_exists: 'این مخاطب از قبل وجود دارد.',
  group_exists: 'گروهی با این نام وجود دارد.',
  no_mobile_column: 'ستون موبایل در فایل پیدا نشد.',

  // developers / support
  api_key_revoked: 'این کلید باطل شده است.',
  invalid_url: 'نشانی باید کامل، https و عمومی باشد.',
  ticket_closed: 'این تیکت بسته شده است.',
};

const fieldErrorMessages: Record<string, string> = {
  required: 'این فیلد الزامی است.',
  too_short: 'کوتاه‌تر از حد مجاز است.',
  too_long: 'بلندتر از حد مجاز است.',
  too_small: 'کمتر از حد مجاز است.',
  too_large: 'بیشتر از حد مجاز است.',
  out_of_range: 'خارج از محدوده مجاز است.',
  invalid_format: 'قالب درست نیست.',
  invalid_value: 'مقدار نامعتبر است.',
  invalid_type: 'نوع مقدار نادرست است.',
  unknown_field: 'این فیلد شناخته‌شده نیست.',
  invalid_email: 'ایمیل نامعتبر است.',
  duplicate: 'مقدار تکراری است.',
  not_allowed: 'این مقدار مجاز نیست.',
};

export function fieldErrorMessage(fe: ProblemFieldError): string {
  return fieldErrorMessages[fe.code] ?? problemMessages[fe.code] ?? 'مقدار نامعتبر است.';
}

/** A Persian sentence for any thrown value (ApiError or not). */
export function errorMessage(error: unknown): string {
  if (isApiError(error)) {
    if (error.code === 'too_many_attempts' || error.code === 'rate_limited') {
      const base = problemMessages[error.code]!;
      return error.retryAfter ? `${base} (${toPersianDigits(error.retryAfter)} ثانیه دیگر)` : base;
    }
    const known = problemMessages[error.code];
    if (known) return known;
    if (error.status >= 500 || error.status === 0) return problemMessages.internal!;
    return `خطای پیش‌بینی‌نشده (${error.code}).`;
  }
  if (error instanceof Error && error.name === 'AbortError') return 'درخواست لغو شد.';
  return 'خطای پیش‌بینی‌نشده رخ داد.';
}

/** The request id of a failed call, to quote to support. */
export function errorRequestId(error: unknown): string | undefined {
  return isApiError(error) ? error.problem?.requestId : undefined;
}

/**
 * Puts server field errors (`errors[].field` = JSON path, e.g. `mobile`) on
 * the matching react-hook-form fields. `fieldMap` renames API paths to form
 * paths where they differ. Returns the errors that matched no field, so the
 * form can show them in its <FormError>.
 */
export function applyFieldErrors<T extends FieldValues>(
  error: unknown,
  setError: UseFormSetError<T>,
  options: { fields: readonly string[]; fieldMap?: Record<string, string> },
): ProblemFieldError[] {
  if (!isApiError(error)) return [];
  const unmatched: ProblemFieldError[] = [];
  for (const fe of error.fieldErrors) {
    const mapped = options.fieldMap?.[fe.field] ?? fe.field;
    if (options.fields.includes(mapped)) setError(mapped as Path<T>, { type: 'server', message: fieldErrorMessage(fe) });
    else unmatched.push(fe);
  }
  return unmatched;
}

/**
 * Domain codes that belong to one form field (e.g. `invalid_mobile` → mobile):
 * returns true when it set the field error, so the caller skips the toast.
 */
export function applyCodeToField<T extends FieldValues>(error: unknown, setError: UseFormSetError<T>, map: Partial<Record<string, Path<T>>>): boolean {
  if (!(error instanceof ApiError)) return false;
  const field = map[error.code];
  if (!field) return false;
  setError(field, { type: 'server', message: errorMessage(error) });
  return true;
}
