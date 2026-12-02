/**
 * Persian labels for every enum of core.yaml. Typed as Record<Enum, string>
 * so adding a value to the spec breaks `pnpm typecheck` until it has a label.
 */
import type {
  AdminStatus,
  ApiScope,
  ApprovalStatus,
  AuditLogActorType,
  CircuitState,
  KycDocumentType,
  KycStatus,
  LedgerEntryAccount,
  LedgerEntryKind,
  LineClass,
  LineStatus,
  LineType,
  MessageStatus,
  Permission,
  PriceChannel,
  PriceEncoding,
  PriceLineClass,
  PriceOperator,
  ProviderAccountStatus,
  ProviderConfigSMPPBindType,
  ProviderConfigSMPPConcatMode,
  ProviderErrorClass,
  ProviderErrorScope,
  ProviderKind,
  ProviderPlacement,
  ProviderRejectionStatus,
  RoleName,
  TemplateKind,
  TemplateStatus,
  TenantStatus,
  TenantType,
  TopupMethod,
  HoldStatus,
} from '@/api/core/model';
import { toPersianDigits } from './format';

export type Tone = 'neutral' | 'success' | 'warning' | 'danger' | 'info';

export const tenantStatusLabel: Record<TenantStatus, string> = {
  pending_kyc: 'در انتظار احراز هویت',
  active: 'فعال',
  suspended: 'تعلیق‌شده',
  closed: 'بسته‌شده',
};
export const tenantStatusTone: Record<TenantStatus, Tone> = {
  pending_kyc: 'warning',
  active: 'success',
  suspended: 'danger',
  closed: 'neutral',
};

export const tenantTypeLabel: Record<TenantType, string> = {
  individual: 'حقیقی',
  company: 'حقوقی',
};

export const kycStatusLabel: Record<KycStatus, string> = {
  not_submitted: 'ارسال‌نشده',
  checking: 'در حال استعلام',
  pending: 'در انتظار بررسی',
  verified: 'تأییدشده',
  rejected: 'ردشده',
};
export const kycStatusTone: Record<KycStatus, Tone> = {
  not_submitted: 'neutral',
  checking: 'info',
  pending: 'warning',
  verified: 'success',
  rejected: 'danger',
};

/** «سطح ۲» (0 signup, 1 basic automatic checks, 2 full). */
export function kycLevelLabel(level: number): string {
  return `سطح ${toPersianDigits(level)}`;
}
export const kycLevelHint: Record<number, string> = {
  0: 'فقط ثبت‌نام؛ ارسال آزمایشی',
  1: 'احراز پایه (استعلام خودکار)؛ ارسال واقعی روی خط اشتراکی',
  2: 'احراز کامل؛ ارسال تبلیغاتی، خط اختصاصی و سقف‌های کامل',
};

export const kycDocumentTypeLabel: Record<KycDocumentType, string> = {
  national_card: 'کارت ملی',
  birth_certificate: 'شناسنامه',
  official_gazette: 'روزنامه رسمی',
  company_registration: 'آگهی تأسیس / ثبت شرکت',
  business_license: 'جواز کسب',
  other: 'سایر',
};

export const apiScopeLabel: Record<ApiScope, string> = {
  'sms:send': 'ارسال پیامک',
  'otp:send': 'ارسال رمز یک‌بارمصرف',
  'voice:send': 'ارسال صوتی',
  'messages:read': 'خواندن پیام‌ها و وضعیت',
  'inbound:read': 'خواندن پیام‌های دریافتی',
  'account:read': 'خواندن اطلاعات حساب',
};

export const lineClassLabel: Record<LineClass, string> = {
  advertising: 'تبلیغاتی',
  service: 'خدماتی',
  otp: 'رمز یک‌بارمصرف',
};
export const lineTypeLabel: Record<LineType, string> = {
  sms: 'پیامک',
  voice: 'صوتی',
};
export const lineStatusLabel: Record<LineStatus, string> = {
  active: 'فعال',
  inactive: 'غیرفعال',
  expired: 'منقضی',
};
export const lineStatusTone: Record<LineStatus, Tone> = {
  active: 'success',
  inactive: 'neutral',
  expired: 'danger',
};

export const providerKindLabel: Record<ProviderKind, string> = {
  pishgamrayan_ws: 'پیشگام رایان — وب‌سرویس',
  pishgamrayan_smart: 'پیشگام رایان — ارسال هوشمند',
  smpp: 'SMPP مستقیم',
  fake: 'شبیه‌ساز (فقط توسعه)',
};
export const providerPlacementLabel: Record<ProviderPlacement, string> = {
  any_process: 'در API و worker',
  gateway: 'فقط در درگاه SMPP',
};
export const providerAccountStatusLabel: Record<ProviderAccountStatus, string> = {
  active: 'فعال',
  disabled: 'غیرفعال',
};
export const circuitStateLabel: Record<CircuitState, string> = {
  closed: 'سالم',
  open: 'قطع (مدار باز)',
  half_open: 'در حال آزمون (نیمه‌باز)',
};
export const circuitStateTone: Record<CircuitState, Tone> = {
  closed: 'success',
  open: 'danger',
  half_open: 'warning',
};
export const smppBindTypeLabel: Record<ProviderConfigSMPPBindType, string> = {
  trx: 'Transceiver (TRX)',
  tx_rx: 'فرستنده و گیرنده جدا (TX + RX)',
};
export const smppConcatModeLabel: Record<ProviderConfigSMPPConcatMode, string> = {
  udh8: 'UDH با مرجع ۸ بیتی',
  udh16: 'UDH با مرجع ۱۶ بیتی',
  sar: 'SAR TLV',
  payload: 'message_payload',
};
export const providerErrorClassLabel: Record<ProviderErrorClass, string> = {
  permanent: 'دائمی',
  transient: 'موقت',
  account_blocked: 'حساب مسدود',
  outside_window: 'خارج از بازه مجاز',
  rate_limited: 'محدودیت نرخ',
  ambiguous: 'نامشخص',
};
export const providerErrorScopeLabel: Record<ProviderErrorScope, string> = {
  request: 'درخواست',
  recipient: 'گیرنده',
  sender_line: 'خط فرستنده',
  template: 'الگو',
  capability: 'قابلیت حساب',
  account: 'کل حساب',
};
export const providerRejectionStatusLabel: Record<ProviderRejectionStatus, string> = {
  REJECTED_BLACKLIST: 'رد: لیست سیاه',
  REJECTED_CONTENT: 'رد: محتوا',
  REJECTED_SENDER: 'رد: خط فرستنده',
  REJECTED_INVALID: 'رد: شماره نامعتبر',
  FAILED_PROVIDER: 'خطای ارائه‌دهنده',
  FAILED: 'ناموفق',
};
export const messageStatusLabel: Record<MessageStatus, string> = {
  ACCEPTED: 'پذیرفته‌شده',
  DEFERRED: 'معوق',
  QUEUED: 'در صف',
  SUBMITTING: 'در حال ارسال',
  SUBMITTED: 'ارسال‌شده به ارائه‌دهنده',
  QUEUED_AT_PROVIDER: 'در صف ارائه‌دهنده',
  SENT_TO_OPERATOR: 'ارسال‌شده به اپراتور',
  DELIVERED: 'تحویل‌شده',
  UNDELIVERED: 'تحویل‌نشده',
  EXPIRED: 'منقضی',
  UNKNOWN: 'نامعلوم',
  REJECTED_BLACKLIST: 'رد: لیست سیاه',
  REJECTED_CONTENT: 'رد: محتوا',
  REJECTED_SENDER: 'رد: خط فرستنده',
  REJECTED_INVALID: 'رد: شماره نامعتبر',
  FAILED_PROVIDER: 'خطای ارائه‌دهنده',
  FAILED: 'ناموفق',
  AMBIGUOUS: 'نامشخص (نیازمند بررسی)',
  CANCELED: 'لغوشده',
};

export const adminStatusLabel: Record<AdminStatus, string> = {
  active: 'فعال',
  disabled: 'غیرفعال',
  locked: 'قفل‌شده',
};
export const adminStatusTone: Record<AdminStatus, Tone> = {
  active: 'success',
  disabled: 'neutral',
  locked: 'danger',
};

export const roleLabel: Record<RoleName, string> = {
  super_admin: 'مدیر کل',
  finance: 'مالی',
  support: 'پشتیبانی',
  compliance: 'بازبینی و انطباق',
  operations: 'عملیات فنی',
  read_only: 'فقط‌خواندنی',
};
export const roleDescription: Record<RoleName, string> = {
  super_admin: 'همه مجوزها، از جمله مدیریت ادمین‌ها',
  finance: 'کیف پول، شارژ و اصلاحیه، تعرفه‌ها و گزارش‌های مالی',
  support: 'مشتریان، کلیدهای API، تیکت‌های پشتیبانی و درخواست‌های خط، و مشاهده خطوط و الگوها',
  compliance: 'احراز هویت مشتریان (بررسی، تصمیم و خروجی برای مراجع)، بازبینی الگوها و محتوا',
  operations: 'ارائه‌دهنده‌ها، خطوط، پیام‌ها، صوتی و ارسال هوشمند',
  read_only: 'مشاهده همه بخش‌ها بدون امکان تغییر',
};

export const permissionLabel: Record<Permission, string> = {
  'tenants.read': 'مشاهده مشتریان',
  'tenants.write': 'ایجاد و ویرایش مشتریان',
  'tenants.kyc': 'مشاهده پرونده و مدارک احراز هویت (KYC)',
  'apikeys.manage': 'مدیریت کلیدهای API',
  'lines.read': 'مشاهده خطوط',
  'lines.write': 'مدیریت خطوط',
  'providers.read': 'مشاهده ارائه‌دهنده‌ها',
  'providers.manage': 'مدیریت ارائه‌دهنده‌ها',
  'wallet.read': 'مشاهده کیف پول و دفتر کل',
  'wallet.topup.create': 'ثبت شارژ دستی',
  'wallet.topup.approve': 'تأیید شارژ دستی',
  'wallet.adjust.create': 'ثبت اصلاحیه',
  'wallet.adjust.approve': 'تأیید اصلاحیه',
  'pricelists.read': 'مشاهده تعرفه‌ها',
  'pricelists.write': 'مدیریت تعرفه‌ها',
  'templates.read': 'مشاهده الگوها',
  'templates.review': 'بازبینی الگوها',
  'admins.read': 'مشاهده ادمین‌ها',
  'admins.manage': 'مدیریت ادمین‌ها',
  'audit.read': 'مشاهده لاگ ممیزی',
  'settings.read': 'مشاهده تنظیمات',
  'settings.manage': 'تغییر تنظیمات',
  'messages.read': 'مشاهده پیام‌ها',
  'messages.manage': 'مدیریت پیام‌ها',
  'moderation.review': 'بازبینی محتوا',
  'smart.manage': 'مدیریت ارسال هوشمند',
  'voice.manage': 'مدیریت ارسال صوتی',
  'reports.read': 'مشاهده گزارش‌ها',
  'kyc.review': 'تصمیم درباره احراز هویت و مدارک',
  'kyc.export': 'خروجی پرونده هویتی برای مراجع',
  'support.manage': 'تیکت‌های مشتریان و درخواست‌های خط',
};

export const approvalStatusLabel: Record<ApprovalStatus, string> = {
  pending: 'در انتظار تأیید',
  approved: 'تأییدشده',
  rejected: 'ردشده',
};
export const approvalStatusTone: Record<ApprovalStatus, Tone> = {
  pending: 'warning',
  approved: 'success',
  rejected: 'danger',
};

export const topupMethodLabel: Record<TopupMethod, string> = {
  bank_transfer: 'واریز بانکی',
  pos: 'کارت‌خوان',
  cash: 'نقدی',
  other: 'سایر',
};

export const ledgerKindLabel: Record<LedgerEntryKind, string> = {
  topup: 'شارژ',
  topup_online: 'شارژ آنلاین',
  adjustment: 'اصلاحیه',
  hold: 'رزرو',
  capture: 'کسر',
  release: 'آزادسازی رزرو',
  refund: 'بازگشت وجه',
};
export const ledgerAccountLabel: Record<LedgerEntryAccount, string> = {
  available: 'قابل استفاده',
  held: 'رزروشده',
};
export const holdStatusLabel: Record<HoldStatus, string> = {
  open: 'باز',
  closed: 'بسته',
};

export const priceChannelLabel: Record<PriceChannel, string> = {
  sms: 'پیامک',
  otp: 'رمز یک‌بارمصرف',
  voice_tts: 'صوتی (متن به گفتار)',
  voice_file: 'صوتی (فایل)',
  voice_otp: 'رمز یک‌بارمصرف صوتی',
  smart: 'ارسال هوشمند',
};
export const priceOperatorLabel: Record<PriceOperator, string> = {
  any: 'همه اپراتورها',
  mci: 'همراه اول',
  irancell: 'ایرانسل',
  rightel: 'رایتل',
  mvno: 'اپراتورهای مجازی',
};
export const priceEncodingLabel: Record<PriceEncoding, string> = {
  any: 'همه',
  gsm7: 'لاتین (GSM-7)',
  ucs2: 'فارسی (UCS-2)',
};
export const priceLineClassLabel: Record<PriceLineClass, string> = {
  any: 'همه کلاس‌ها',
  advertising: 'تبلیغاتی',
  service: 'خدماتی',
  otp: 'رمز یک‌بارمصرف',
};

export const templateKindLabel: Record<TemplateKind, string> = {
  otp: 'رمز یک‌بارمصرف',
  text: 'متنی',
};
export const templateStatusLabel: Record<TemplateStatus, string> = {
  pending: 'در انتظار بازبینی',
  approved: 'تأییدشده',
  rejected: 'ردشده',
};
export const templateStatusTone: Record<TemplateStatus, Tone> = approvalStatusTone;

export const auditActorTypeLabel: Record<AuditLogActorType, string> = {
  admin: 'ادمین',
  system: 'سیستم',
  api_key: 'کلید API',
};

/** Typed Object.keys for the label maps (enum option lists for selects). */
export function optionsOf<K extends string>(labels: Record<K, string>): { value: K; label: string }[] {
  return (Object.keys(labels) as K[]).map((value) => ({ value, label: labels[value] }));
}
