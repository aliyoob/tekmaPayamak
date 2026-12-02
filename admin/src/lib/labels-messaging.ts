/**
 * Persian labels for the enums of messaging.yaml and smpp.yaml (core.yaml's
 * are in labels.ts). Typed as Record<Enum, …> so a value added to a spec
 * breaks `pnpm typecheck` until it has a label.
 */
import type {
  AmbiguousDecision,
  ChargeState,
  CircuitState,
  ContentRuleAction,
  ContentRuleMatch,
  ContentRuleScope,
  Encoding,
  MessageStatus,
  Operator,
  RequestKind,
  RequestSource,
  TrafficClass,
  WebhookDeliveryStatus,
  WebhookEvent,
} from '@/api/messaging/model';
import type { SmppBindRole, SmppBindState } from '@/api/smpp/model';
import type { Tone } from './labels';

export const messageStatusTone: Record<MessageStatus, Tone> = {
  ACCEPTED: 'neutral',
  DEFERRED: 'neutral',
  QUEUED: 'neutral',
  SUBMITTING: 'info',
  SUBMITTED: 'info',
  QUEUED_AT_PROVIDER: 'info',
  SENT_TO_OPERATOR: 'info',
  DELIVERED: 'success',
  UNDELIVERED: 'danger',
  EXPIRED: 'danger',
  UNKNOWN: 'warning',
  REJECTED_BLACKLIST: 'danger',
  REJECTED_CONTENT: 'danger',
  REJECTED_SENDER: 'danger',
  REJECTED_INVALID: 'danger',
  FAILED_PROVIDER: 'danger',
  FAILED: 'danger',
  AMBIGUOUS: 'warning',
  CANCELED: 'neutral',
};

/** Where a message stands, for progress bars and grouped counts. */
export type MessagePhase = 'pending' | 'inFlight' | 'delivered' | 'failed' | 'ambiguous' | 'canceled';

export const messagePhase: Record<MessageStatus, MessagePhase> = {
  ACCEPTED: 'pending',
  DEFERRED: 'pending',
  QUEUED: 'pending',
  SUBMITTING: 'inFlight',
  SUBMITTED: 'inFlight',
  QUEUED_AT_PROVIDER: 'inFlight',
  SENT_TO_OPERATOR: 'inFlight',
  DELIVERED: 'delivered',
  UNDELIVERED: 'failed',
  EXPIRED: 'failed',
  UNKNOWN: 'failed',
  REJECTED_BLACKLIST: 'failed',
  REJECTED_CONTENT: 'failed',
  REJECTED_SENDER: 'failed',
  REJECTED_INVALID: 'failed',
  FAILED_PROVIDER: 'failed',
  FAILED: 'failed',
  AMBIGUOUS: 'ambiguous',
  CANCELED: 'canceled',
};

export const messagePhaseLabel: Record<MessagePhase, string> = {
  pending: 'در صف',
  inFlight: 'در حال ارسال',
  delivered: 'تحویل‌شده',
  failed: 'ناموفق',
  ambiguous: 'نامشخص',
  canceled: 'لغوشده',
};

/** Tailwind background of each phase in progress bars and legends. */
export const messagePhaseColor: Record<MessagePhase, string> = {
  pending: 'bg-muted-foreground/40',
  inFlight: 'bg-info',
  delivered: 'bg-success',
  failed: 'bg-destructive',
  ambiguous: 'bg-warning',
  canceled: 'bg-muted-foreground/20',
};

/** Statuses a message can still be canceled from (cancelMessageRequest). */
export const CANCELABLE_STATUSES: readonly MessageStatus[] = ['ACCEPTED', 'QUEUED', 'DEFERRED'];

export const trafficClassLabel: Record<TrafficClass, string> = {
  otp: 'رمز یک‌بارمصرف',
  transactional: 'خدماتی',
  bulk: 'انبوه (تبلیغاتی)',
};

export const chargeStateLabel: Record<ChargeState, string> = {
  none: 'بدون هزینه',
  held: 'رزروشده',
  captured: 'کسرشده',
  released: 'آزادشده',
  refunded: 'بازگشت‌داده‌شده',
  uncollected: 'وصول‌نشده (نیازمند تطبیق)',
};
export const chargeStateTone: Record<ChargeState, Tone> = {
  none: 'neutral',
  held: 'warning',
  captured: 'success',
  released: 'neutral',
  refunded: 'info',
  uncollected: 'danger',
};

export const encodingLabel: Record<Encoding, string> = {
  gsm7: 'لاتین (GSM-7)',
  ucs2: 'فارسی (UCS-2)',
};

export const requestKindLabel: Record<RequestKind, string> = {
  sms: 'ارسال گروهی',
  p2p: 'نظیربه‌نظیر',
  otp: 'رمز یک‌بارمصرف',
};

export const requestSourceLabel: Record<RequestSource, string> = {
  api: 'API',
  panel: 'پنل',
};

export const operatorLabel: Record<Operator, string> = {
  mci: 'همراه اول',
  irancell: 'ایرانسل',
  rightel: 'رایتل',
  mvno: 'اپراتورهای مجازی',
};

export const ambiguousDecisionLabel: Record<AmbiguousDecision, string> = {
  failed: 'ارسال نشده است',
  resend: 'دوباره ارسال شود',
  sent: 'ارسال شده است',
};
export const ambiguousDecisionHelp: Record<AmbiguousDecision, string> = {
  failed: 'پیام «ناموفق» می‌شود و مبلغ رزروشده به کیف پول مشتری برمی‌گردد.',
  resend: 'پیام دوباره در صف ارسال قرار می‌گیرد و رزرو باقی می‌ماند. اگر پیام در واقع رسیده باشد، گیرنده آن را دو بار دریافت می‌کند.',
  sent: 'پیام «ارسال‌شده» ثبت و هزینه از کیف پول کسر می‌شود؛ گزارش تحویل در صورت داشتن شناسه دسته پیگیری می‌شود.',
};

export const contentRuleMatchLabel: Record<ContentRuleMatch, string> = {
  keyword: 'کلیدواژه',
  regex: 'عبارت منظم (RE2)',
};
export const contentRuleActionLabel: Record<ContentRuleAction, string> = {
  block: 'رد درخواست',
  review: 'پذیرش و علامت‌گذاری برای بازبینی',
};
export const contentRuleActionTone: Record<ContentRuleAction, Tone> = {
  block: 'danger',
  review: 'warning',
};
export const contentRuleScopeLabel: Record<ContentRuleScope, string> = {
  all: 'همه خطوط',
  advertising: 'فقط خطوط تبلیغاتی',
};

export const routingCircuitStateLabel: Record<CircuitState, string> = {
  closed: 'بسته (سالم)',
  open: 'باز (قطع)',
  half_open: 'نیمه‌باز (آزمون)',
};
export const routingCircuitStateTone: Record<CircuitState, Tone> = {
  closed: 'success',
  open: 'danger',
  half_open: 'warning',
};

export const webhookEventLabel: Record<WebhookEvent, string> = {
  'message.status_changed': 'تغییر وضعیت پیام',
  'inbound.received': 'دریافت پیام ورودی',
};

export const webhookDeliveryStatusLabel: Record<WebhookDeliveryStatus, string> = {
  pending: 'در انتظار / تلاش دوباره',
  succeeded: 'موفق',
  failed: 'ناموفق (پایان تلاش‌ها)',
};
export const webhookDeliveryStatusTone: Record<WebhookDeliveryStatus, Tone> = {
  pending: 'warning',
  succeeded: 'success',
  failed: 'danger',
};

export const smppBindStateLabel: Record<SmppBindState, string> = {
  connecting: 'در حال اتصال',
  bound: 'متصل',
  backoff: 'در انتظار تلاش دوباره',
  closed: 'بسته',
};
export const smppBindStateTone: Record<SmppBindState, Tone> = {
  connecting: 'info',
  bound: 'success',
  backoff: 'danger',
  closed: 'neutral',
};
export const smppBindRoleLabel: Record<SmppBindRole, string> = {
  trx: 'TRX (ارسال و دریافت)',
  tx: 'TX (ارسال)',
  rx: 'RX (دریافت)',
};

/** MessageEvent.source values messaging writes; unknown ones are shown as is. */
export const eventSourceLabel: Record<string, string> = {
  intake: 'دریافت درخواست',
  submit: 'ارسال به ارائه‌دهنده',
  'dlr.poll': 'گزارش تحویل (استعلام)',
  'dlr.push': 'گزارش تحویل (ارسال ارائه‌دهنده)',
  'dlr.expiry': 'انقضای گزارش تحویل',
  cancel: 'لغو',
  admin: 'تصمیم ادمین',
  sweeper: 'پایش خودکار',
  sandbox: 'شبیه‌سازی (کلید آزمایشی)',
  failover: 'جابه‌جایی ارائه‌دهنده',
};

/** InboundMessage.keyword values; unknown ones are shown as is. */
export const inboundKeywordLabel: Record<string, string> = {
  optout: 'لغو۱۱ (انصراف)',
};

/** Blacklist/opt-out `source` values; unknown ones are shown as is. */
export const complianceSourceLabel: Record<string, string> = {
  manual: 'ثبت دستی',
  admin: 'ثبت دستی',
  operator: 'اعلام اپراتور',
  keyword: 'پاسخ لغو۱۱',
  import: 'درون‌ریزی',
};
