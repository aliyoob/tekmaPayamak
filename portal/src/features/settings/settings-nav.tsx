'use client';

import { AppLink, Card, cn, PageHeader } from '@tekma/ui';
import { usePathname } from 'next/navigation';
import type { ReactNode } from 'react';
import { SETTINGS_SECTIONS } from './labels';

/** The settings frame: header, a sub-nav on the start side (a scrolling row on mobile), the section. */
export function SettingsFrame({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  const current = SETTINGS_SECTIONS.find((s) => s.href === pathname) ?? SETTINGS_SECTIONS[0]!;
  return (
    <>
      <PageHeader
        title="تنظیمات کاربری"
        subtitle="پروفایل، امنیت و اعلان‌های شما"
        breadcrumbs={[{ label: 'خانه', href: '/' }, { label: 'تنظیمات', href: '/settings' }, { label: current.label }]}
      />
      <div className="grid items-start gap-4 sm:gap-6 lg:grid-cols-[13rem_minmax(0,1fr)]">
        <Card className="p-1.5 lg:sticky lg:top-20">
          <nav aria-label="بخش‌های تنظیمات">
            <ul className="no-scrollbar flex gap-1 overflow-x-auto lg:flex-col">
              {SETTINGS_SECTIONS.map((s) => {
                const active = s.href === current.href;
                const Icon = s.icon;
                return (
                  <li key={s.href} className="shrink-0">
                    <AppLink
                      href={s.href}
                      aria-current={active ? 'page' : undefined}
                      className={cn(
                        'flex h-10 items-center gap-2.5 rounded-xl px-3 text-sm font-medium whitespace-nowrap transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/40',
                        active ? 'bg-primary text-primary-foreground shadow-primary' : 'text-muted-foreground hover:bg-muted hover:text-foreground',
                      )}
                    >
                      <Icon className="size-4" aria-hidden />
                      {s.label}
                    </AppLink>
                  </li>
                );
              })}
            </ul>
          </nav>
        </Card>
        <div className="flex min-w-0 animate-fade-up flex-col gap-4 sm:gap-6">{children}</div>
      </div>
    </>
  );
}

/** A settings card: title, one muted line, content. */
export function SettingsCard({
  title,
  description,
  action,
  children,
  className,
}: {
  title: ReactNode;
  description?: ReactNode;
  action?: ReactNode;
  children: ReactNode;
  className?: string;
}) {
  return (
    <Card className={cn('p-4 sm:p-6', className)}>
      <div className="mb-5 flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 className="text-[0.9375rem] font-bold">{title}</h2>
          {description && <p className="mt-1 text-[0.8125rem] text-muted-foreground">{description}</p>}
        </div>
        {action}
      </div>
      {children}
    </Card>
  );
}
