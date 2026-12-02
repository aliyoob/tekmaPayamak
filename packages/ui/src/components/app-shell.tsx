'use client';

import { Menu, PanelRightClose, PanelRightOpen } from 'lucide-react';
import { Dialog as DialogPrimitive } from 'radix-ui';
import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import { cn } from '../lib/cn';
import { AppLink } from './link';
import { Logo } from './logo';
import { Hint } from './popover';
import { Sheet, SheetContent } from './sheet';

// -------------------------------------------------------------- context

interface ShellContextValue {
  /** Desktop sidebar shows icons only. */
  collapsed: boolean;
  /** Rendering inside the mobile drawer. */
  inDrawer: boolean;
  /** Close the mobile drawer (after navigating). */
  closeDrawer: () => void;
}

const ShellContext = createContext<ShellContextValue>({ collapsed: false, inDrawer: false, closeDrawer: () => {} });

/** Sidebar state for custom sidebar content (NavItem and AccountSwitcher use it). */
export function useShell() {
  return useContext(ShellContext);
}

const COLLAPSE_KEY = 'tekma.sidebar.collapsed';

// ------------------------------------------------------------- AppShell

export interface AppShellProps {
  /** Sidebar navigation: <NavSection>/<NavItem> elements. */
  nav: ReactNode;
  /** Bottom of the sidebar, e.g. <AccountSwitcher>. */
  sidebarFooter?: ReactNode;
  /** Top bar, end side (left in RTL): WalletPill, NotificationBell, ThemeToggle. */
  topbarEnd?: ReactNode;
  /** Top bar, start side after the menu button (e.g. a search or the account name on mobile). */
  topbarStart?: ReactNode;
  /** Slim state banners above the page (full width of the content column). */
  banners?: ReactNode;
  /** Brand in the sidebar header (default: <Logo />); links to `homeHref`. */
  logo?: (collapsed: boolean) => ReactNode;
  homeHref?: string;
  /** Extra content in the mobile drawer under the nav (e.g. the theme toggle). */
  drawerExtra?: ReactNode;
  children: ReactNode;
  /** Page container classes (default max width 1400px). */
  contentClassName?: string;
}

/**
 * The signed-in layout: fixed sidebar on the right (collapsible to icons,
 * remembered per browser), a thin top bar with a hairline border, banners,
 * and the page container. Under `lg` the sidebar becomes a drawer opened by
 * the menu button. Includes the «پرش به محتوا» skip link and `<main id="main">`.
 */
export function AppShell({
  nav,
  sidebarFooter,
  topbarEnd,
  topbarStart,
  banners,
  logo,
  homeHref = '/',
  drawerExtra,
  children,
  contentClassName,
}: AppShellProps) {
  const [collapsed, setCollapsed] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(false);

  useEffect(() => {
    try {
      // eslint-disable-next-line react-hooks/set-state-in-effect -- read the remembered choice after hydration
      if (window.localStorage.getItem(COLLAPSE_KEY) === '1') setCollapsed(true);
    } catch {
      // storage unavailable: keep the default
    }
  }, []);

  const toggleCollapsed = useCallback(() => {
    setCollapsed((c) => {
      try {
        window.localStorage.setItem(COLLAPSE_KEY, c ? '0' : '1');
      } catch {
        // ignore
      }
      return !c;
    });
  }, []);

  const closeDrawer = useCallback(() => setDrawerOpen(false), []);
  const desktopCtx = useMemo(() => ({ collapsed, inDrawer: false, closeDrawer }), [collapsed, closeDrawer]);
  const drawerCtx = useMemo(() => ({ collapsed: false, inDrawer: true, closeDrawer }), [closeDrawer]);
  const brand = (c: boolean) => (logo ? logo(c) : <Logo compact={c} />);

  return (
    <div className="min-h-svh bg-background">
      <a
        href="#main"
        className="fixed start-4 top-3 z-[60] -translate-y-20 rounded-xl bg-primary px-4 py-2.5 text-sm font-medium text-primary-foreground shadow-pop transition-transform focus-visible:translate-y-0"
      >
        پرش به محتوا
      </a>

      {/* Desktop sidebar */}
      <ShellContext.Provider value={desktopCtx}>
        <aside
          aria-label="منوی اصلی"
          data-collapsed={collapsed || undefined}
          className={cn(
            'fixed inset-y-0 start-0 z-40 hidden flex-col border-e border-sidebar-border bg-sidebar text-sidebar-foreground transition-[width] duration-200 ease-out lg:flex',
            collapsed ? 'w-[5.25rem]' : 'w-[17rem]',
          )}
        >
          <div
            className={cn('flex h-16 shrink-0 items-center border-b border-sidebar-border', collapsed ? 'justify-center px-2' : 'justify-between ps-6 pe-3')}
          >
            {!collapsed && (
              <AppLink href={homeHref} className="rounded-lg outline-none focus-visible:ring-3 focus-visible:ring-ring/40" aria-label="تکما پیامک، پیشخوان">
                {brand(false)}
              </AppLink>
            )}
            <Hint label={collapsed ? 'باز کردن منو' : 'جمع کردن منو'} side="left">
              <button
                type="button"
                onClick={toggleCollapsed}
                aria-label={collapsed ? 'باز کردن منو' : 'جمع کردن منو'}
                aria-expanded={!collapsed}
                className="grid size-9 place-items-center rounded-lg text-muted-foreground transition-colors outline-none hover:bg-muted hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/40"
              >
                {collapsed ? <PanelRightOpen className="size-5 ltr:-scale-x-100" /> : <PanelRightClose className="size-5 ltr:-scale-x-100" />}
              </button>
            </Hint>
          </div>
          <nav aria-label="بخش‌ها" className={cn('thin-scrollbar flex flex-1 flex-col gap-1 overflow-y-auto py-4', collapsed ? 'px-3' : 'px-4')}>
            {nav}
          </nav>
          {sidebarFooter && <div className={cn('shrink-0 border-t border-sidebar-border', collapsed ? 'p-3' : 'p-4')}>{sidebarFooter}</div>}
        </aside>
      </ShellContext.Provider>

      {/* Mobile drawer */}
      <Sheet open={drawerOpen} onOpenChange={setDrawerOpen}>
        <SheetContent side="start" className="w-[86%] max-w-[19rem] gap-0 bg-sidebar p-0" aria-describedby={undefined}>
          <DialogPrimitive.Title className="sr-only">منوی اصلی</DialogPrimitive.Title>
          <ShellContext.Provider value={drawerCtx}>
            <div className="flex h-16 shrink-0 items-center border-b border-sidebar-border ps-5 pe-14">
              <AppLink href={homeHref} onClick={closeDrawer} className="rounded-lg outline-none focus-visible:ring-3 focus-visible:ring-ring/40">
                {brand(false)}
              </AppLink>
            </div>
            <nav aria-label="بخش‌ها" className="thin-scrollbar flex flex-1 flex-col gap-1 overflow-y-auto px-4 py-4">
              {nav}
            </nav>
            {drawerExtra && <div className="shrink-0 px-4 pb-3">{drawerExtra}</div>}
            {sidebarFooter && <div className="shrink-0 border-t border-sidebar-border p-4">{sidebarFooter}</div>}
          </ShellContext.Provider>
        </SheetContent>
      </Sheet>

      <div className={cn('flex min-h-svh flex-col transition-[padding] duration-200 ease-out', collapsed ? 'lg:ps-[5.25rem]' : 'lg:ps-[17rem]')}>
        <header className="sticky top-0 z-30 flex h-16 shrink-0 items-center gap-3 border-b bg-topbar px-4 backdrop-blur-md sm:px-6 lg:px-8">
          <button
            type="button"
            onClick={() => setDrawerOpen(true)}
            aria-label="باز کردن منو"
            aria-expanded={drawerOpen}
            className="-ms-1.5 grid size-10 place-items-center rounded-xl text-foreground transition-colors outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/40 lg:hidden"
          >
            <Menu className="size-5" />
          </button>
          <AppLink
            href={homeHref}
            className="rounded-lg outline-none focus-visible:ring-3 focus-visible:ring-ring/40 lg:hidden"
            aria-label="تکما پیامک، پیشخوان"
          >
            {brand(true)}
          </AppLink>
          <div className="flex min-w-0 flex-1 items-center gap-3">{topbarStart}</div>
          <div className="flex items-center gap-1.5 sm:gap-3">{topbarEnd}</div>
        </header>
        <main id="main" tabIndex={-1} className="flex-1 outline-none">
          <div className={cn('mx-auto flex w-full max-w-[1400px] flex-col gap-4 p-4 sm:gap-6 sm:p-6 lg:p-8', contentClassName)}>
            {banners && <div className="flex flex-col gap-3 empty:hidden">{banners}</div>}
            {children}
          </div>
        </main>
      </div>
    </div>
  );
}

// ------------------------------------------------------------- NavItem

export interface NavItemProps {
  href: string;
  /** A lucide icon element. */
  icon: ReactNode;
  label: string;
  /** Current page: solid indigo pill, `aria-current="page"`. */
  active?: boolean;
  /** Small count or dot at the end (e.g. unread tickets). */
  badge?: ReactNode;
}

/** A sidebar link: icon + short label; icon-only with a tooltip when collapsed. */
export function NavItem({ href, icon, label, active = false, badge }: NavItemProps) {
  const { collapsed, closeDrawer, inDrawer } = useShell();
  const link = (
    <AppLink
      href={href}
      aria-current={active ? 'page' : undefined}
      aria-label={collapsed ? label : undefined}
      onClick={inDrawer ? closeDrawer : undefined}
      className={cn(
        'group/nav relative flex h-11 shrink-0 items-center gap-3 rounded-xl text-sm font-medium transition-[background-color,color,box-shadow] duration-150 outline-none focus-visible:ring-3 focus-visible:ring-ring/40',
        collapsed ? 'justify-center px-0' : 'px-3.5',
        active ? 'bg-primary text-primary-foreground shadow-primary' : 'text-sidebar-foreground hover:bg-muted hover:text-foreground',
      )}
    >
      <span
        className={cn(
          'grid shrink-0 place-items-center [&_svg]:size-5',
          active ? 'text-primary-foreground' : 'text-muted-foreground group-hover/nav:text-foreground',
        )}
      >
        {icon}
      </span>
      {!collapsed && <span className="truncate">{label}</span>}
      {badge !== undefined && badge !== null && badge !== false && (
        <span
          className={cn(
            collapsed
              ? 'absolute end-2 top-2 size-2 overflow-hidden rounded-full bg-tone-rose text-[0px]'
              : 'ms-auto grid h-5 min-w-5 place-items-center rounded-full px-1.5 text-[0.6875rem] font-bold tabular-nums-fa',
            !collapsed && (active ? 'bg-white/20 text-primary-foreground' : 'bg-tone-rose-soft text-tone-rose'),
          )}
        >
          {badge}
        </span>
      )}
    </AppLink>
  );
  return collapsed ? (
    <Hint label={label} side="left">
      {link}
    </Hint>
  ) : (
    link
  );
}

/** A group of nav items with an optional small heading (a divider when collapsed). */
export function NavSection({ title, children, className }: { title?: string; children: ReactNode; className?: string }) {
  const { collapsed } = useShell();
  return (
    <div role="group" aria-label={title} className={cn('flex flex-col gap-1 [&+&]:mt-4', className)}>
      {title &&
        (collapsed ? (
          <span aria-hidden className="mx-auto my-2 h-px w-8 bg-border" />
        ) : (
          <span className="px-3.5 pt-1 pb-1.5 text-[0.6875rem] font-medium tracking-wide text-muted-foreground/80">{title}</span>
        ))}
      {children}
    </div>
  );
}
