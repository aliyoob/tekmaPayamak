/** Persian labels of the settings area and a small user-agent reader for the sessions list. */
import { Bell, Building2, KeyRound, MonitorSmartphone, UserRound, type LucideIcon } from 'lucide-react';
import type { NotificationPreferences } from '@/api/generated/model';

export interface SettingsSection {
  href: string;
  label: string;
  icon: LucideIcon;
}

export const SETTINGS_SECTIONS: SettingsSection[] = [
  { href: '/settings', label: 'پروفایل', icon: UserRound },
  { href: '/settings/security', label: 'امنیت', icon: KeyRound },
  { href: '/settings/sessions', label: 'نشست‌ها', icon: MonitorSmartphone },
  { href: '/settings/notifications', label: 'اعلان‌ها', icon: Bell },
  { href: '/settings/account', label: 'حساب', icon: Building2 },
];

export type PrefEvent = Exclude<keyof NotificationPreferences, 'lowBalanceThreshold'>;

/** Rows of the preferences matrix, in order. */
export const PREF_EVENTS: { key: PrefEvent; label: string; hint: string }[] = [
  { key: 'lowBalance', label: 'کمبود موجودی', hint: 'وقتی موجودی از آستانه کمتر شود' },
  { key: 'kyc', label: 'احراز هویت', hint: 'تأیید، رد یا نیاز به مدرک' },
  { key: 'templates', label: 'الگوها', hint: 'تأیید یا رد الگو' },
  { key: 'webhooks', label: 'وب‌هوک', hint: 'خطای پیاپی در ارسال' },
  { key: 'tickets', label: 'پشتیبانی', hint: 'پاسخ تازه به تیکت' },
  { key: 'loginAlert', label: 'ورود تازه', hint: 'ورود از دستگاه ناشناس' },
];

export type DeviceKind = 'mobile' | 'tablet' | 'desktop';

/** «Chrome · Windows» and the device kind from a user agent (best effort, display only). */
export function describeAgent(ua: string): { device: DeviceKind; label: string } {
  const s = ua || '';
  const browser = /Edg\//.test(s)
    ? 'Edge'
    : /OPR\/|Opera/.test(s)
      ? 'Opera'
      : /Firefox\//.test(s)
        ? 'Firefox'
        : /Chrome\//.test(s)
          ? 'Chrome'
          : /Safari\//.test(s)
            ? 'Safari'
            : null;
  const os = /iPhone/.test(s)
    ? 'iPhone'
    : /iPad/.test(s)
      ? 'iPad'
      : /Android/.test(s)
        ? 'Android'
        : /Windows/.test(s)
          ? 'Windows'
          : /Mac OS X|Macintosh/.test(s)
            ? 'macOS'
            : /Linux/.test(s)
              ? 'Linux'
              : null;
  const device: DeviceKind = /iPad|Tablet/.test(s) ? 'tablet' : /iPhone|Android.*Mobile|Mobile/.test(s) ? 'mobile' : 'desktop';
  const label = [browser, os].filter(Boolean).join(' · ') || 'دستگاه ناشناس';
  return { device, label };
}
