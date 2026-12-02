import type { StatusTone } from '@tekma/ui';
import type { ApiScope, WebhookDeliveryStatus, WebhookEvent } from '@/api/generated/model';

export const SCOPES: { value: ApiScope; label: string }[] = [
  { value: 'sms:send', label: 'ارسال پیامک' },
  { value: 'otp:send', label: 'ارسال کد تأیید' },
  { value: 'messages:read', label: 'گزارش پیام‌ها' },
  { value: 'inbound:read', label: 'پیام‌های دریافتی' },
  { value: 'account:read', label: 'موجودی و خطوط' },
  { value: 'voice:send', label: 'پیام صوتی' },
];
export const scopeLabel = Object.fromEntries(SCOPES.map((s) => [s.value, s.label])) as Record<ApiScope, string>;

export const EVENTS: { value: WebhookEvent; label: string; hint: string }[] = [
  { value: 'message.status_changed', label: 'تغییر وضعیت پیام', hint: 'تحویل، عدم تحویل، …' },
  { value: 'inbound.received', label: 'پیام دریافتی', hint: 'پاسخ مخاطبان و لغو۱۱' },
];
export const eventLabel = Object.fromEntries(EVENTS.map((e) => [e.value, e.label])) as Record<WebhookEvent, string>;

export const deliveryStatusLabel: Record<WebhookDeliveryStatus, { label: string; tone: StatusTone }> = {
  pending: { label: 'در حال ارسال', tone: 'pending' },
  delivered: { label: 'تحویل شد', tone: 'success' },
  failed: { label: 'ناموفق', tone: 'danger' },
};

/** HTTP status → badge tone. */
export function httpTone(status: number | null | undefined): StatusTone {
  if (!status) return 'neutral';
  if (status < 300) return 'success';
  if (status < 500) return 'warning';
  return 'danger';
}

const IPV4 = /^(25[0-5]|2[0-4]\d|1?\d?\d)(\.(25[0-5]|2[0-4]\d|1?\d?\d)){3}(\/([12]?\d|3[0-2]))?$/;
const IPV6 = /^[0-9a-f:]+(\/\d{1,3})?$/i;
/** An IPv4/IPv6 address or CIDR range. */
export const isIpOrCidr = (v: string) => IPV4.test(v) || (v.includes(':') && IPV6.test(v));
