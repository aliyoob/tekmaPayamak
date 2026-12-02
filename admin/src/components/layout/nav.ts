import {
  AudioLinesIcon,
  BadgePercentIcon,
  BarChart3Icon,
  FileTextIcon,
  HistoryIcon,
  LayoutDashboardIcon,
  MapPinnedIcon,
  MessagesSquareIcon,
  PhoneIcon,
  ReceiptIcon,
  ServerCogIcon,
  SettingsIcon,
  ShieldCheckIcon,
  SlidersHorizontalIcon,
  UsersIcon,
  WalletIcon,
  type LucideIcon,
} from 'lucide-react';
import type { Permission } from '@/api/core/model';

export interface NavItem {
  href: string;
  label: string;
  icon: LucideIcon;
  /** Shown when the admin holds this permission (undefined = every admin). */
  permission?: Permission;
  /** Placeholder for a later sprint. */
  soon?: boolean;
}

export interface NavGroup {
  label: string;
  items: NavItem[];
}

export const NAV: NavGroup[] = [
  {
    label: 'عمومی',
    items: [{ href: '/', label: 'داشبورد', icon: LayoutDashboardIcon }],
  },
  {
    label: 'مشتریان و ارسال',
    items: [
      { href: '/tenants', label: 'مشتریان', icon: UsersIcon, permission: 'tenants.read' },
      { href: '/lines', label: 'خطوط', icon: PhoneIcon, permission: 'lines.read' },
      { href: '/templates', label: 'الگوها', icon: FileTextIcon, permission: 'templates.read' },
      { href: '/messages', label: 'پیام‌ها', icon: MessagesSquareIcon, permission: 'messages.read', soon: true },
      { href: '/smart', label: 'ارسال هوشمند', icon: MapPinnedIcon, permission: 'smart.manage', soon: true },
      { href: '/voice', label: 'ارسال صوتی', icon: AudioLinesIcon, permission: 'voice.manage', soon: true },
    ],
  },
  {
    label: 'مالی',
    items: [
      { href: '/topups', label: 'شارژهای دستی', icon: WalletIcon, permission: 'wallet.read' },
      { href: '/adjustments', label: 'اصلاحیه‌ها', icon: ReceiptIcon, permission: 'wallet.read' },
      { href: '/pricing', label: 'تعرفه‌ها و مالیات', icon: BadgePercentIcon, permission: 'pricelists.read' },
      { href: '/reports', label: 'گزارش‌ها', icon: BarChart3Icon, permission: 'reports.read', soon: true },
    ],
  },
  {
    label: 'فنی',
    items: [{ href: '/providers', label: 'ارائه‌دهنده‌ها', icon: ServerCogIcon, permission: 'providers.read' }],
  },
  {
    label: 'مدیریت',
    items: [
      { href: '/admins', label: 'ادمین‌ها', icon: ShieldCheckIcon, permission: 'admins.read' },
      { href: '/roles', label: 'نقش‌ها و مجوزها', icon: SlidersHorizontalIcon, permission: 'admins.read' },
      { href: '/audit', label: 'لاگ ممیزی', icon: HistoryIcon, permission: 'audit.read' },
      { href: '/settings', label: 'تنظیمات', icon: SettingsIcon, permission: 'settings.read' },
    ],
  },
];

export function visibleNav(can: (p: Permission) => boolean): NavGroup[] {
  return NAV.map((g) => ({ ...g, items: g.items.filter((i) => !i.permission || can(i.permission)) })).filter((g) => g.items.length > 0);
}

export function isActive(pathname: string, href: string) {
  return href === '/' ? pathname === '/' : pathname === href || pathname.startsWith(`${href}/`);
}
