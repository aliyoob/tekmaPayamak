'use client';

import { useQueryClient } from '@tanstack/react-query';
import { FlaskConicalIcon, KeyRoundIcon, LogOutIcon, MenuIcon, MonitorIcon, MoonIcon, ShieldCheckIcon, SunIcon } from 'lucide-react';
import Link from 'next/link';
import { usePathname, useRouter } from 'next/navigation';
import { useTheme } from 'next-themes';
import { useEffect, useState, type ReactNode } from 'react';
import { useLogout } from '@/api/core/auth/auth';
import type { Me } from '@/api/core/model';
import { isApiError } from '@/api/fetcher';
import { ErrorAlert } from '@/components/common/feedback';
import { FullPageSpinner } from '@/components/common/full-page-spinner';
import { Avatar, AvatarFallback } from '@/components/ui/avatar';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { ScrollArea } from '@/components/ui/scroll-area';
import { Sheet, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { forgetSession, hasPermission, useMe } from '@/features/auth/session';
import { APP_NAME, IS_MOCK } from '@/lib/config';
import { roleLabel } from '@/lib/labels';
import { cn } from '@/lib/utils';
import { isActive, visibleNav } from './nav';

function Brand({ compact }: { compact?: boolean }) {
  return (
    <Link href="/" className="flex items-center gap-2 px-2 font-bold whitespace-nowrap">
      <span className="grid size-8 place-items-center rounded-lg bg-primary text-primary-foreground" aria-hidden>
        ت
      </span>
      <span className="flex flex-col leading-tight">
        <span>تکما پیامک</span>
        {!compact && <span className="text-xs font-normal text-muted-foreground">پنل مدیریت</span>}
      </span>
    </Link>
  );
}

function NavLinks({ me, onNavigate }: { me: Me; onNavigate?: () => void }) {
  const pathname = usePathname();
  const groups = visibleNav((p) => hasPermission(me, p));
  return (
    <nav aria-label="منوی اصلی" className="flex flex-col gap-5 px-3 py-4">
      {groups.map((g) => (
        <div key={g.label} className="flex flex-col gap-1">
          <p className="px-2 text-xs font-medium text-muted-foreground">{g.label}</p>
          <ul className="flex flex-col gap-0.5">
            {g.items.map((item) => {
              const active = isActive(pathname, item.href);
              return (
                <li key={item.href}>
                  <Link
                    href={item.href}
                    onClick={onNavigate}
                    aria-current={active ? 'page' : undefined}
                    className={cn(
                      'flex items-center gap-2.5 rounded-lg px-2 py-1.5 text-sm transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/50',
                      active ? 'bg-sidebar-accent font-medium text-sidebar-accent-foreground' : 'text-sidebar-foreground hover:bg-sidebar-accent/60',
                    )}
                  >
                    <item.icon className="size-4 shrink-0" aria-hidden />
                    <span className="flex-1">{item.label}</span>
                    {item.soon && (
                      <Badge variant="outline" className="h-4 px-1.5 text-[10px] font-normal">
                        به‌زودی
                      </Badge>
                    )}
                  </Link>
                </li>
              );
            })}
          </ul>
        </div>
      ))}
    </nav>
  );
}

function ThemeMenu() {
  const { theme, setTheme } = useTheme();
  return (
    <DropdownMenu>
      <Tooltip>
        <TooltipTrigger asChild>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon" aria-label="پوسته">
              <SunIcon className="dark:hidden" />
              <MoonIcon className="hidden dark:block" />
            </Button>
          </DropdownMenuTrigger>
        </TooltipTrigger>
        <TooltipContent>پوسته</TooltipContent>
      </Tooltip>
      <DropdownMenuContent align="end">
        <DropdownMenuRadioGroup value={theme ?? 'system'} onValueChange={setTheme}>
          <DropdownMenuRadioItem value="light">
            <SunIcon /> روشن
          </DropdownMenuRadioItem>
          <DropdownMenuRadioItem value="dark">
            <MoonIcon /> تیره
          </DropdownMenuRadioItem>
          <DropdownMenuRadioItem value="system">
            <MonitorIcon /> مطابق سیستم
          </DropdownMenuRadioItem>
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function UserMenu({ me }: { me: Me }) {
  const router = useRouter();
  const queryClient = useQueryClient();
  const logout = useLogout({
    mutation: {
      meta: { inlineErrors: true },
      onSettled: () => {
        forgetSession(queryClient);
        router.replace('/login');
      },
    },
  });
  const initials = me.admin.name.trim().slice(0, 1);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" className="h-9 gap-2 px-2" aria-label={`حساب کاربری ${me.admin.name}`}>
          <Avatar className="size-7">
            <AvatarFallback className="bg-primary/10 text-primary">{initials}</AvatarFallback>
          </Avatar>
          <span className="hidden max-w-40 truncate text-sm sm:inline">{me.admin.name}</span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-64">
        <DropdownMenuLabel className="flex flex-col gap-1">
          <span className="truncate">{me.admin.name}</span>
          <span dir="ltr" className="truncate text-end text-xs font-normal text-muted-foreground">
            {me.admin.email}
          </span>
          <span className="flex flex-wrap gap-1 pt-1">
            {me.admin.roles.map((r) => (
              <Badge key={r} variant="secondary" className="font-normal">
                {roleLabel[r]}
              </Badge>
            ))}
          </span>
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        <DropdownMenuItem asChild>
          <Link href="/account">
            <ShieldCheckIcon /> حساب من و تأیید دومرحله‌ای
          </Link>
        </DropdownMenuItem>
        <DropdownMenuItem asChild>
          <Link href="/change-password">
            <KeyRoundIcon /> تغییر رمز عبور
          </Link>
        </DropdownMenuItem>
        <DropdownMenuItem variant="destructive" disabled={logout.isPending} onSelect={() => logout.mutate()}>
          <LogOutIcon /> خروج
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export function MockBadge() {
  if (!IS_MOCK) return null;
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Badge variant="outline" className="gap-1 border-warning/50 text-[color-mix(in_oklch,var(--warning),black_35%)] dark:text-warning">
          <FlaskConicalIcon /> داده آزمایشی
        </Badge>
      </TooltipTrigger>
      <TooltipContent className="max-w-64">
        پاسخ‌ها را شبیه‌ساز داخل مرورگر (MSW) می‌دهد و با بازخوانی صفحه به حالت اول برمی‌گردد. برای اتصال به سرور واقعی از pnpm dev:real استفاده کنید.
      </TooltipContent>
    </Tooltip>
  );
}

/** Session guard + layout of every signed-in page. */
export function AppShell({ children }: { children: ReactNode }) {
  const me = useMe();
  const router = useRouter();
  const pathname = usePathname();
  const [menuOpen, setMenuOpen] = useState(false);

  const unauthorized = me.isError && isApiError(me.error) && me.error.status === 401;
  const mustChange = me.data?.mustChangePassword;

  useEffect(() => {
    if (unauthorized) router.replace(`/login?next=${encodeURIComponent(pathname)}`);
    else if (mustChange) router.replace('/change-password');
  }, [unauthorized, mustChange, router, pathname]);

  if (me.isPending || unauthorized || mustChange) return <FullPageSpinner />;
  if (me.isError) {
    return (
      <div className="mx-auto flex min-h-svh max-w-lg items-center p-6">
        <ErrorAlert error={me.error} title="اطلاعات حساب بارگذاری نشد" onRetry={() => void me.refetch()} />
      </div>
    );
  }

  return (
    <div className="flex min-h-svh">
      <a
        href="#main"
        className="sr-only focus:not-sr-only focus:fixed focus:start-2 focus:top-2 focus:z-50 focus:rounded-md focus:bg-background focus:p-2 focus:shadow"
      >
        پرش به محتوای اصلی
      </a>
      <aside className="sticky top-0 hidden h-svh w-64 shrink-0 flex-col border-e bg-sidebar lg:flex">
        <div className="flex h-14 items-center border-b px-3">
          <Brand />
        </div>
        <ScrollArea className="flex-1">
          <NavLinks me={me.data} />
        </ScrollArea>
      </aside>

      <Sheet open={menuOpen} onOpenChange={setMenuOpen}>
        <SheetContent side="right" className="w-72 bg-sidebar p-0">
          <SheetHeader className="border-b">
            <SheetTitle className="sr-only">{APP_NAME}</SheetTitle>
            <Brand />
          </SheetHeader>
          <ScrollArea className="h-[calc(100svh-4.5rem)]">
            <NavLinks me={me.data} onNavigate={() => setMenuOpen(false)} />
          </ScrollArea>
        </SheetContent>
      </Sheet>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-30 flex h-14 items-center gap-2 border-b bg-background/85 px-3 backdrop-blur supports-[backdrop-filter]:bg-background/70 sm:px-6">
          <Button variant="ghost" size="icon" className="lg:hidden" aria-label="باز کردن منو" onClick={() => setMenuOpen(true)}>
            <MenuIcon />
          </Button>
          <div className="lg:hidden">
            <Brand compact />
          </div>
          <div className="flex-1" />
          <MockBadge />
          <ThemeMenu />
          <UserMenu me={me.data} />
        </header>
        <main id="main" tabIndex={-1} className="mx-auto flex w-full max-w-7xl flex-1 flex-col gap-6 p-4 outline-none sm:p-6">
          {children}
        </main>
      </div>
    </div>
  );
}
