/**
 * Persian messages for the API's stable problem codes (core.yaml). The UI
 * never shows the server's English `title`/`detail` for a known code.
 */
import type { FieldValues, Path, UseFormSetError } from 'react-hook-form';
import type { ProblemFieldError } from '@/api/core/model';
import { ApiError, isApiError } from '@/api/fetcher';
import { permissionLabel } from './labels';
import { toPersianDigits } from './format';

export const problemMessages: Record<string, string> = {
  // transport / generic
  network_error: 'ارتباط با سرور برقرار نشد. اتصال شبکه را بررسی کنید.',
  upstream_unavailable: 'سرور پنل به API مدیریت دسترسی ندارد. چند لحظه بعد دوباره تلاش کنید؛ اگر تکرار شد به تیم فنی خبر دهید.',
  upstream_timeout: 'پاسخ API مدیریت بیش از حد طول کشید. نتیجه را با بازخوانی صفحه بررسی کنید و در صورت نیاز دوباره تلاش کنید.',
  admin_api_not_configured: 'نشانی API مدیریت روی سرور پنل تنظیم نشده است (ADMIN_API_ORIGIN). به تیم فنی خبر دهید.',
  internal: 'خطای داخلی سرور. دوباره تلاش کنید؛ اگر تکرار شد به تیم فنی خبر دهید.',
  invalid_json: 'درخواست ارسالی قالب درستی ندارد.',
  invalid_request: 'پارامترهای درخواست نامعتبر است.',
  payload_too_large: 'حجم درخواست بیش از حد مجاز است.',
  file_too_large: 'حجم فایل بیش از ۱۰ مگابایت است.',
  unsupported_file_type: 'فقط فایل JPEG، PNG یا PDF پذیرفته می‌شود.',
  validation_failed: 'برخی مقادیر نامعتبرند. خطاهای فرم را بررسی کنید.',
  not_found: 'مورد درخواستی پیدا نشد.',
  rate_limited: 'تعداد درخواست‌ها زیاد است. کمی بعد دوباره تلاش کنید.',

  // auth / session
  unauthorized: 'نشست شما به پایان رسیده است. دوباره وارد شوید.',
  invalid_credentials: 'نام کاربری یا رمز عبور نادرست است.',
  temporary_password_expired: 'رمز موقت منقضی شده است. از مدیر سامانه رمز موقت جدید بخواهید.',
  too_many_attempts: 'تلاش‌های ناموفق زیاد بود و حساب موقتاً قفل شد. بعداً دوباره تلاش کنید.',
  invalid_code: 'کد تأیید نادرست است.',
  challenge_expired: 'مهلت ورود به پایان رسید. دوباره رمز عبور را وارد کنید.',
  enrollment_not_required: 'این حساب قبلاً تأیید دومرحله‌ای را فعال کرده است.',
  totp_already_enabled: 'تأیید دومرحله‌ای برای حساب شما از قبل روشن است.',
  totp_setup_not_started: 'راه‌اندازی تأیید دومرحله‌ای شروع نشده یا کلید آن عوض شده است. دوباره از ابتدا شروع کنید.',
  totp_not_enabled: 'تأیید دومرحله‌ای برای حساب شما روشن نیست.',
  totp_required:
    'تنظیمات سامانه تأیید دومرحله‌ای را برای همه ادمین‌ها اجباری کرده است، پس نمی‌توانید آن را خاموش کنید. اگر گوشی یا برنامه احراز هویت را گم کرده‌اید، از مدیری با مجوز «مدیریت ادمین‌ها» بخواهید آن را بازنشانی کند تا در ورود بعدی دوباره راه‌اندازی‌اش کنید.',
  forbidden: 'شما مجوز انجام این کار را ندارید.',
  password_change_required: 'پیش از ادامه باید رمز عبور موقت را تغییر دهید.',
  invalid_current_password: 'رمز عبور فعلی نادرست است.',
  weak_password: 'رمز عبور جدید ضعیف است. رمزی طولانی‌تر و غیرقابل‌حدس انتخاب کنید.',
  password_reused: 'این رمز عبور قبلاً استفاده شده است. رمز دیگری انتخاب کنید.',
  csrf_failed: 'نشست امنیتی نامعتبر است. صفحه را بازخوانی کنید.',
  csrf_invalid: 'نشست امنیتی نامعتبر است. صفحه را بازخوانی کنید.',
  method_not_allowed: 'این عملیات روی این نشانی پشتیبانی نمی‌شود.',

  // admins
  admin_exists: 'ادمینی با این ایمیل یا موبایل وجود دارد.',
  self_change_forbidden: 'این تغییر روی حساب خودتان مجاز نیست.',

  // tenants / kyc / api keys
  tenant_exists: 'مشتری دیگری با این شناسه/کد ملی ثبت شده است.',
  kyc_required: 'فعال‌سازی مشتری فقط پس از تأیید احراز هویت (KYC) ممکن است.',
  kyc_already_verified: 'احراز هویت این مشتری تأیید شده و مدارک قابل تغییر نیستند.',
  note_required: 'برای رد، نوشتن دلیل (حداقل ۳ حرف) الزامی است.',
  invalid_kyc_transition: 'این تصمیم در وضعیت فعلی احراز هویت مجاز نیست.',
  kyc_documents_missing: 'هیچ مدرکی برای تأیید بارگذاری نشده است.',
  api_key_revoked: 'این کلید ابطال شده و قابل ویرایش نیست.',

  // lines
  line_exists: 'این شماره خط قبلاً ثبت شده است.',
  invalid_assignment: 'خطی که به مشتری اختصاص دارد نمی‌تواند هم‌زمان اشتراکی باشد.',

  // provider accounts
  not_supported: 'این ارائه‌دهنده از این قابلیت پشتیبانی نمی‌کند.',
  gateway_only: 'این حساب فقط در درگاه SMPP ساخته می‌شود و این عملیات از پنل ممکن نیست.',
  provider_error: 'ارائه‌دهنده خطا برگرداند.',
  secret_missing: 'برای این حساب هنوز توکن/رمز ثبت نشده است.',
  recipient_not_allowed: 'ارسال آزمایشی فقط به شماره‌های تیم (موبایل‌های هشدار در تنظیمات) مجاز است.',
  invalid_config: 'پیکربندی حساب نامعتبر است.',
  base_url_not_allowed: 'این نشانی وب‌سرویس در فهرست مجاز سرور نیست.',
  unknown_kind: 'این نوع ارائه‌دهنده در این نسخه سرور فعال نیست.',
  provider_account_exists: 'حسابی با این نام وجود دارد.',
  kind_mismatch: 'نوع ارائه‌دهنده حساب قابل تغییر نیست.',
  secret_required_on_endpoint_change: 'با تغییر نشانی/میزبان/پورت/شناسه اتصال، باید توکن یا رمز را هم دوباره وارد کنید.',

  // wallet
  reference_required: 'برای واریز بانکی و کارت‌خوان، شماره پیگیری الزامی است.',
  duplicate_reference: 'این شماره پیگیری قبلاً برای شارژ دیگری ثبت شده است.',
  idempotency_key_reused: 'این فرم قبلاً با مقادیر دیگری ارسال شده است. فرم را ببندید و دوباره باز کنید.',
  four_eyes_violation:
    'طبق قاعده چهارچشم، تصمیم‌گیرنده باید مستقل از ثبت‌کننده باشد: نه خود او، نه ادمینی که حساب او را ساخته یا رمزش را بازنشانی کرده یا حسابش را او ساخته، و نه دو ادمینی که یک نفر حساب هر دو را ساخته است.',
  already_decided: 'درباره این درخواست قبلاً تصمیم گرفته شده است.',
  invalid_amount: 'مبلغ نمی‌تواند صفر باشد.',
  insufficient_funds: 'موجودی قابل استفاده برای این کسر کافی نیست؛ درخواست در انتظار باقی ماند.',

  // prices
  price_list_exists: 'تعرفه‌ای با این نام وجود دارد.',
  default_required: 'همیشه یک تعرفه پیش‌فرض لازم است؛ ابتدا تعرفه دیگری را پیش‌فرض کنید.',
  effective_from_in_past: 'تاریخ شروع اعتبار نمی‌تواند در گذشته باشد.',
  duplicate_price_item: 'هر ترکیب کانال، اپراتور، زبان و کلاس خط فقط یک بار مجاز است.',

  // templates
  invalid_placeholders: 'جای‌نگهدارها باید پشت سر هم از {0} شروع شوند.',
  template_not_approved: 'شناسه ارائه‌دهنده فقط برای الگوی تأییدشده ثبت می‌شود.',

  // messaging (messaging.yaml)
  not_ambiguous: 'وضعیت این پیام دیگر «نامشخص» نیست (احتمالاً گزارش تحویل رسیده است). صفحه را بازخوانی کنید.',
  tenant_inactive:
    'این مشتری اکنون اجازه ارسال ندارد (تعلیق، بسته یا احراز هویت نشده)؛ ارسال دوباره ممکن نیست. «ارسال نشده است» یا «ارسال شده است» را انتخاب کنید.',
  not_cancelable: 'هیچ پیامی از این درخواست قابل لغو نیست؛ همه پیام‌ها ارسال یا تمام شده‌اند.',
  content_rejected: 'متن پیام با یکی از قواعد محتوا رد شد.',
  unknown_account: 'یکی از حساب‌های ارائه‌دهنده انتخاب‌شده وجود ندارد.',
  invalid_url: 'نشانی وب‌هوک باید یک نشانی کامل https و عمومی باشد.',
  invalid_events: 'حداقل یک رویداد معتبر برای وب‌هوک انتخاب کنید.',
  endpoint_deleted: 'وب‌هوک مقصد این ارسال حذف شده و ارسال دوباره ممکن نیست.',

  // smpp (smpp.yaml)
  not_smpp: 'این حساب از نوع SMPP نیست.',

  // support (support.yaml)
  unsupported_file: 'فقط فایل JPEG، PNG یا PDF تا ۱۰ مگابایت پذیرفته می‌شود.',
  request_closed: 'این درخواست بسته شده (تأیید، رد یا لغو) و دیگر قابل تغییر نیست. صفحه را بازخوانی کنید.',

  // kyc (kyc.yaml)
  kyc_incomplete: 'پرونده هنوز کامل نیست و این تصمیم ممکن نیست.',
  kyc_in_progress: 'استعلام‌های خودکار این پرونده در جریان است؛ پس از پایان آن‌ها تصمیم بگیرید.',
  legal_name_required: 'ثبت احوال نامی برنگردانده است؛ نام رسمی صاحب حساب را وارد کنید.',
};

const fieldErrorMessages: Record<string, string> = {
  required: 'این فیلد الزامی است.',
  too_short: 'مقدار کوتاه‌تر از حد مجاز است.',
  too_long: 'مقدار بلندتر از حد مجاز است.',
  too_small: 'مقدار کمتر از حد مجاز است.',
  too_large: 'مقدار بیشتر از حد مجاز است.',
  out_of_range: 'مقدار خارج از محدوده مجاز است.',
  invalid_format: 'قالب مقدار نادرست است.',
  invalid_value: 'مقدار نامعتبر است.',
  invalid_type: 'نوع مقدار نادرست است.',
  unknown_field: 'این فیلد شناخته‌شده نیست.',
  invalid_mobile: 'شماره موبایل نامعتبر است.',
  invalid_number: 'شماره موبایل ایران نامعتبر است.',
  invalid_regex: 'عبارت منظم معتبر نیست (نحو RE2 زبان Go).',
  invalid_email: 'ایمیل نامعتبر است.',
  duplicate: 'مقدار تکراری است.',
  not_allowed: 'این مقدار مجاز نیست.',
  too_few_items: 'تعداد موارد کمتر از حد مجاز است.',
  too_many_items: 'تعداد موارد بیشتر از حد مجاز است.',
  duplicate_items: 'موارد تکراری مجاز نیست.',
  empty_body: 'بدنه درخواست خالی است.',
  malformed_json: 'بدنه درخواست JSON معتبر نیست.',
  not_single: 'بدنه درخواست باید فقط یک مقدار JSON باشد.',
  null_body: 'بدنه درخواست نمی‌تواند null باشد.',
};

export function fieldErrorMessage(fe: ProblemFieldError): string {
  return problemMessages[fe.code] ?? fieldErrorMessages[fe.code] ?? fe.message ?? 'مقدار نامعتبر است.';
}

function forbiddenMessage(error: ApiError): string {
  const detail = error.problem?.detail ?? '';
  const perm = (Object.keys(permissionLabel) as (keyof typeof permissionLabel)[]).find((p) => detail.includes(p));
  return perm ? `شما مجوز «${permissionLabel[perm]}» را ندارید.` : problemMessages.forbidden!;
}

/** A Persian sentence for any thrown value (ApiError or not). */
export function errorMessage(error: unknown): string {
  if (isApiError(error)) {
    if (error.code === 'forbidden') return forbiddenMessage(error);
    if (error.code === 'too_many_attempts' || error.code === 'rate_limited') {
      const base = problemMessages[error.code]!;
      return error.retryAfter ? `${base} (پس از ${toPersianDigits(error.retryAfter)} ثانیه)` : base;
    }
    if (error.code === 'provider_error' && error.problem?.detail) {
      return `${problemMessages.provider_error} (${error.problem.detail})`;
    }
    const known = problemMessages[error.code];
    if (known) return known;
    if (error.status >= 500) return problemMessages.internal!;
    return `خطای پیش‌بینی‌نشده (${error.code}).`;
  }
  if (error instanceof Error && error.name === 'AbortError') return 'درخواست لغو شد.';
  return 'خطای پیش‌بینی‌نشده رخ داد.';
}

export function errorRequestId(error: unknown): string | undefined {
  return isApiError(error) ? error.problem?.requestId : undefined;
}

/**
 * Puts server field errors (`errors[].field` = JSON path, e.g. `config.port`)
 * on the matching react-hook-form fields. `fieldMap` renames API paths to form
 * paths where they differ. Returns the errors that matched no form field, so
 * the caller can show them in the form-level alert.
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
    if (options.fields.includes(mapped)) {
      setError(mapped as Path<T>, { type: 'server', message: fieldErrorMessage(fe) });
    } else {
      unmatched.push(fe);
    }
  }
  return unmatched;
}
