import {
  BookUser,
  ChartColumnBig,
  CodeXml,
  Headset,
  LayoutGrid,
  LayoutTemplate,
  RadioTower,
  Send,
  Settings,
  ShieldCheck,
  Users,
  Wallet,
  type LucideIcon,
} from 'lucide-react';
import type { Permission } from '@/api/generated/model';

export interface NavEntry {
  href: string;
  label: string;
  icon: LucideIcon;
  /** Hidden unless the role holds it; `session` = every member. */
  permission: Permission | 'session';
}

/**
 * The sidebar, in groups. Pages under a nav item (e.g. /wallet/payments/…)
 * highlight it. Hide-only: pages still handle 403 themselves.
 */
export const NAV: NavEntry[][] = [
  [
    { href: '/', label: 'پیشخوان', icon: LayoutGrid, permission: 'session' },
    { href: '/send', label: 'ارسال پیامک', icon: Send, permission: 'messages.send' },
    { href: '/messages', label: 'گزارش‌ها', icon: ChartColumnBig, permission: 'messages.read' },
    { href: '/templates', label: 'الگوها', icon: LayoutTemplate, permission: 'messages.read' },
    { href: '/contacts', label: 'دفترچه تلفن', icon: BookUser, permission: 'contacts.read' },
    { href: '/lines', label: 'خطوط', icon: RadioTower, permission: 'session' },
  ],
  [
    { href: '/wallet', label: 'کیف پول', icon: Wallet, permission: 'wallet.read' },
    { href: '/kyc', label: 'احراز هویت', icon: ShieldCheck, permission: 'kyc.manage' },
    { href: '/developers', label: 'توسعه‌دهندگان', icon: CodeXml, permission: 'developers.manage' },
    { href: '/team', label: 'تیم', icon: Users, permission: 'session' },
  ],
  [
    { href: '/support', label: 'پشتیبانی', icon: Headset, permission: 'support.use' },
    { href: '/settings', label: 'تنظیمات', icon: Settings, permission: 'session' },
  ],
];

export function visibleNav(permissions: readonly Permission[]): NavEntry[][] {
  return NAV.map((group) => group.filter((e) => e.permission === 'session' || permissions.includes(e.permission))).filter((g) => g.length > 0);
}

/** The nav entry a path belongs to (longest prefix; `/` only for the dashboard itself). */
export function activeHref(pathname: string): string | null {
  let best: string | null = null;
  for (const group of NAV) {
    for (const e of group) {
      const match = e.href === '/' ? pathname === '/' : pathname === e.href || pathname.startsWith(`${e.href}/`);
      if (match && (!best || e.href.length > best.length)) best = e.href;
    }
  }
  return best;
}
