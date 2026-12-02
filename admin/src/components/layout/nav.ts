import {
  AudioLinesIcon,
  BadgePercentIcon,
  BarChart3Icon,
  BanIcon,
  CircleHelpIcon,
  FileTextIcon,
  ClipboardListIcon,
  CreditCardIcon,
  FilterIcon,
  HistoryIcon,
  IdCardIcon,
  InboxIcon,
  LayoutDashboardIcon,
  LifeBuoyIcon,
  ListChecksIcon,
  MapPinnedIcon,
  MessagesSquareIcon,
  PhoneIcon,
  ReceiptIcon,
  RouteIcon,
  ServerCogIcon,
  SettingsIcon,
  ShieldCheckIcon,
  SlidersHorizontalIcon,
  UsersIcon,
  WalletIcon,
  WebhookIcon,
  type LucideIcon,
} from 'lucide-react';
import type { Permission } from '@/api/core/model';

export interface NavItem {
  href: string;
  label: string;
  icon: LucideIcon;
  /** Shown when the admin holds this permission (undefined = every admin). */
  permission?: Permission;
  /** Shown when the admin holds any of these (pages whose tabs need different permissions). */
  anyPermission?: readonly Permission[];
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
    label: 'مشتریان',
    items: [
      { href: '/tenants', label: 'مشتریان', icon: UsersIcon, permission: 'tenants.read' },
      { href: '/kyc', label: 'صف احراز هویت', icon: IdCardIcon, permission: 'tenants.kyc' },
      { href: '/lines', label: 'خطوط', icon: PhoneIcon, permission: 'lines.read' },
      { href: '/templates', label: 'الگوها', icon: FileTextIcon, permission: 'templates.read' },
    ],
  },
  {
    label: 'پشتیبانی',
    items: [
      { href: '/tickets', label: 'تیکت‌های مشتریان', icon: LifeBuoyIcon, permission: 'support.manage' },
      { href: '/line-requests', label: 'درخواست‌های خط', icon: ClipboardListIcon, permission: 'support.manage' },
    ],
  },
  {
    label: 'ارسال و دریافت',
    items: [
      { href: '/messages', label: 'پیام‌ها', icon: MessagesSquareIcon, permission: 'messages.read' },
      { href: '/message-requests', label: 'درخواست‌های ارسال', icon: ListChecksIcon, permission: 'messages.read' },
      { href: '/ambiguous', label: 'پیام‌های نامشخص', icon: CircleHelpIcon, permission: 'messages.read' },
      { href: '/inbound', label: 'پیام‌های دریافتی', icon: InboxIcon, permission: 'messages.read' },
      { href: '/smart', label: 'ارسال هوشمند', icon: MapPinnedIcon, permission: 'smart.manage', soon: true },
      { href: '/voice', label: 'ارسال صوتی', icon: AudioLinesIcon, permission: 'voice.manage', soon: true },
    ],
  },
  {
    label: 'انطباق و محتوا',
    items: [
      { href: '/blacklist', label: 'لیست سیاه و انصراف', icon: BanIcon, permission: 'messages.read' },
      { href: '/content-rules', label: 'قواعد محتوا', icon: FilterIcon, permission: 'messages.read' },
    ],
  },
  {
    label: 'مالی',
    items: [
      { href: '/topups', label: 'شارژهای دستی', icon: WalletIcon, permission: 'wallet.read' },
      { href: '/online-payments', label: 'پرداخت‌های آنلاین', icon: CreditCardIcon, permission: 'wallet.read' },
      { href: '/adjustments', label: 'اصلاحیه‌ها', icon: ReceiptIcon, permission: 'wallet.read' },
      { href: '/pricing', label: 'تعرفه‌ها و مالیات', icon: BadgePercentIcon, permission: 'pricelists.read' },
      { href: '/reports', label: 'گزارش‌ها', icon: BarChart3Icon, permission: 'reports.read', soon: true },
    ],
  },
  {
    label: 'فنی',
    items: [
      { href: '/providers', label: 'ارائه‌دهنده‌ها', icon: ServerCogIcon, permission: 'providers.read' },
      { href: '/routing', label: 'مسیریابی', icon: RouteIcon, permission: 'providers.read' },
      { href: '/webhooks', label: 'وب‌هوک‌ها', icon: WebhookIcon, anyPermission: ['tenants.read', 'messages.read'] },
    ],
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
  const allowed = (i: NavItem) => (!i.permission || can(i.permission)) && (!i.anyPermission || i.anyPermission.some(can));
  return NAV.map((g) => ({ ...g, items: g.items.filter(allowed) })).filter((g) => g.items.length > 0);
}

export function isActive(pathname: string, href: string) {
  return href === '/' ? pathname === '/' : pathname === href || pathname.startsWith(`${href}/`);
}
