'use client';

import { Bell, CheckCheck, ChevronDown, Moon, Sun, Wallet } from 'lucide-react';
import { useTheme } from 'next-themes';
import { useSyncExternalStore, type ReactNode } from 'react';
import { cn } from '../lib/cn';
import { formatRelative, formatToman, toPersianDigits } from '../lib/format';
import { toneClasses, type Tone } from './display';
import { AppLink } from './link';
import { Popover, PopoverContent, PopoverTrigger } from './popover';
import { Skeleton } from './skeleton';

const noop = () => () => {};
/** False during SSR and hydration, true after: for theme-dependent UI. */
function useMounted() {
  return useSyncExternalStore(
    noop,
    () => true,
    () => false,
  );
}

// ---------------------------------------------------------- ThemeToggle

/** Light/dark segmented toggle (sun / moon); the active one is a filled indigo square. */
export function ThemeToggle({ className }: { className?: string }) {
  const { resolvedTheme, setTheme } = useTheme();
  const mounted = useMounted();
  const current = mounted ? resolvedTheme : undefined;
  const item = (value: 'light' | 'dark', label: string, icon: ReactNode) => (
    <button
      type="button"
      role="radio"
      aria-checked={current === value}
      aria-label={label}
      onClick={() => setTheme(value)}
      className={cn(
        'grid size-8 place-items-center rounded-lg transition-[background-color,color,box-shadow] outline-none focus-visible:ring-3 focus-visible:ring-ring/40 [&_svg]:size-[1.125rem]',
        current === value ? 'bg-primary text-primary-foreground shadow-primary' : 'text-muted-foreground hover:text-foreground',
      )}
    >
      {icon}
    </button>
  );
  return (
    <div role="radiogroup" aria-label="پوسته" className={cn('flex items-center gap-0.5 rounded-xl bg-muted p-1', className)}>
      {item('light', 'روشن', <Sun />)}
      {item('dark', 'تیره', <Moon />)}
    </div>
  );
}

// ------------------------------------------------------------ WalletPill

export interface WalletPillProps {
  /** Available balance in rial (API). */
  balance: number | null | undefined;
  href?: string;
  loading?: boolean;
  /** Below the low-balance threshold: amount in red with a dot. */
  low?: boolean;
  className?: string;
}

/** Top-bar wallet balance in toman, linking to the wallet (quick top-up). */
export function WalletPill({ balance, href = '/wallet', loading = false, low = false, className }: WalletPillProps) {
  return (
    <AppLink
      href={href}
      aria-label={loading ? 'کیف پول' : `کیف پول: ${formatToman(balance)}${low ? '، موجودی کم' : ''}`}
      className={cn(
        'group/wallet flex h-10 items-center gap-2 rounded-xl border bg-card ps-1.5 pe-2.5 shadow-card transition-colors outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/40',
        className,
      )}
    >
      <span className={cn('relative grid size-7 place-items-center rounded-lg [&_svg]:size-4', low ? toneClasses.rose : toneClasses.indigo)}>
        <Wallet />
        {low && <span className="absolute -end-0.5 -top-0.5 size-2 rounded-full bg-tone-rose ring-2 ring-card" />}
      </span>
      {loading ? (
        <Skeleton className="h-4 w-16" />
      ) : (
        <span className={cn('text-sm font-bold whitespace-nowrap tabular-nums-fa', low && 'text-tone-rose')}>
          {formatToman(balance, { unit: false })}
          <span className="ms-1 text-[0.6875rem] font-normal text-muted-foreground max-sm:hidden">تومان</span>
        </span>
      )}
      <ChevronDown className="size-4 text-muted-foreground max-sm:hidden" aria-hidden />
    </AppLink>
  );
}

// ------------------------------------------------------ NotificationBell

export interface BellItem {
  id: string;
  title: string;
  body?: string | null;
  createdAt: string;
  read: boolean;
  href?: string | null;
  icon?: ReactNode;
  tone?: Tone;
}

export interface NotificationBellProps {
  unread: number;
  /** Latest notifications (≈6); undefined while loading. */
  items: readonly BellItem[] | undefined;
  loading?: boolean;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  /** Navigate to `item.href` and mark it read. */
  onItemClick?: (item: BellItem) => void;
  onMarkAllRead?: () => void;
  viewAllHref?: string;
}

/** Bell with an unread dot; the popover lists the latest notifications. */
export function NotificationBell({
  unread,
  items,
  loading = false,
  open,
  onOpenChange,
  onItemClick,
  onMarkAllRead,
  viewAllHref = '/notifications',
}: NotificationBellProps) {
  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={unread > 0 ? `اعلان‌ها، ${toPersianDigits(unread)} خوانده‌نشده` : 'اعلان‌ها'}
          className="relative grid size-10 place-items-center rounded-xl text-foreground transition-colors outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/40 aria-expanded:bg-muted"
        >
          <Bell className="size-5" />
          {unread > 0 && <span aria-hidden className="absolute end-[0.5rem] top-[0.4375rem] size-2 rounded-full bg-tone-rose ring-2 ring-card" />}
        </button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-[min(24rem,calc(100vw-2rem))] overflow-hidden p-0">
        <div className="flex items-center justify-between gap-3 border-b px-4 py-3">
          <p className="text-sm font-bold">
            اعلان‌ها
            {unread > 0 && (
              <span className="ms-2 rounded-full bg-tone-rose-soft px-2 py-0.5 text-xs text-tone-rose tabular-nums-fa">{toPersianDigits(unread)}</span>
            )}
          </p>
          {onMarkAllRead && unread > 0 && (
            <button
              type="button"
              onClick={onMarkAllRead}
              className="flex items-center gap-1 rounded-md text-xs font-medium text-primary outline-none hover:underline focus-visible:underline"
            >
              <CheckCheck className="size-4" />
              همه خوانده شد
            </button>
          )}
        </div>
        <div className="thin-scrollbar max-h-[22rem] overflow-y-auto">
          {loading || !items ? (
            <div className="flex flex-col gap-4 p-4">
              {Array.from({ length: 3 }, (_, i) => (
                <div key={i} className="flex gap-3">
                  <Skeleton className="size-9 shrink-0 rounded-xl" />
                  <div className="flex flex-1 flex-col gap-2">
                    <Skeleton className="h-3.5 w-3/4" />
                    <Skeleton className="h-3 w-1/3" />
                  </div>
                </div>
              ))}
            </div>
          ) : items.length === 0 ? (
            <div className="flex flex-col items-center gap-2 px-6 py-10 text-center">
              <span className={cn('grid size-11 place-items-center rounded-2xl', toneClasses.slate)}>
                <Bell className="size-5" />
              </span>
              <p className="text-sm text-muted-foreground">اعلان تازه‌ای ندارید</p>
            </div>
          ) : (
            <ul className="divide-y">
              {items.map((it) => (
                <li key={it.id}>
                  <button
                    type="button"
                    onClick={() => onItemClick?.(it)}
                    className={cn(
                      'flex w-full gap-3 px-4 py-3.5 text-start transition-colors outline-none hover:bg-muted/60 focus-visible:bg-accent',
                      !it.read && 'bg-primary-soft/35',
                    )}
                  >
                    <span className={cn('grid size-9 shrink-0 place-items-center rounded-xl [&_svg]:size-4', toneClasses[it.tone ?? 'indigo'])}>
                      {it.icon ?? <Bell />}
                    </span>
                    <span className="flex min-w-0 flex-1 flex-col gap-1">
                      <span className={cn('text-sm leading-6', !it.read && 'font-bold')}>{it.title}</span>
                      {it.body && <span className="line-clamp-2 text-xs leading-5 text-muted-foreground">{it.body}</span>}
                      <span className="text-[0.6875rem] text-muted-foreground">{formatRelative(it.createdAt)}</span>
                    </span>
                    {!it.read && <span aria-label="خوانده‌نشده" className="mt-2 size-2 shrink-0 rounded-full bg-primary" />}
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
        <AppLink
          href={viewAllHref}
          onClick={() => onOpenChange?.(false)}
          className="block border-t px-4 py-3 text-center text-[0.8125rem] font-medium text-primary transition-colors outline-none hover:bg-muted/60 focus-visible:bg-accent"
        >
          مشاهده همه اعلان‌ها
        </AppLink>
      </PopoverContent>
    </Popover>
  );
}
