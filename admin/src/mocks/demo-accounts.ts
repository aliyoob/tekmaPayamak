/**
 * Demo logins of the mock backend (no faker import: the login page shows
 * them in mock mode without pulling the seed data into the bundle).
 */
import type { RoleName } from '@/api/core/model';

export const MOCK_PASSWORD = 'tekma-dev-pass';
export const MOCK_TEMP_PASSWORD = 'Temp-Pass-2026';
/** Any six digits work as a TOTP code in mock mode, except this one. */
export const MOCK_BAD_TOTP = '000000';

export interface DemoAccount {
  email: string;
  roles: RoleName[];
  label: string;
  /** Two-step verification is on: login asks for a TOTP code (`next = totp_verify`). */
  totp?: boolean;
}

export const DEMO_ACCOUNTS: DemoAccount[] = [
  { email: 'admin@tekma.dev', roles: ['super_admin'], label: 'مدیر کل' },
  { email: 'finance@tekma.dev', roles: ['finance'], label: 'مالی (با تأیید دومرحله‌ای)', totp: true },
  { email: 'support@tekma.dev', roles: ['support'], label: 'پشتیبانی' },
  { email: 'compliance@tekma.dev', roles: ['compliance'], label: 'بازبینی و انطباق' },
  { email: 'ops@tekma.dev', roles: ['operations'], label: 'عملیات فنی' },
  { email: 'readonly@tekma.dev', roles: ['read_only'], label: 'فقط‌خواندنی' },
  { email: 'new@tekma.dev', roles: ['support'], label: 'ادمین جدید (رمز موقت)' },
];
