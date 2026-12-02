'use client';

import type { ReactNode } from 'react';
import { cn } from '../lib/cn';
import { AppLink } from './link';

export interface Crumb {
  label: string;
  href?: string;
}

export interface PageHeaderProps {
  title: ReactNode;
  /** One short muted line under the title. */
  subtitle?: ReactNode;
  /** «خانه / …» trail; the last crumb is the current page. Defaults to [خانه, title] when title is a string. */
  breadcrumbs?: Crumb[] | false;
  /** Buttons at the end (left in RTL): the primary action last, secondary ones before it. */
  actions?: ReactNode;
  /** Extra content under the title row (tabs, filters, a stepper). */
  children?: ReactNode;
  className?: string;
}

/**
 * The card at the top of every page: breadcrumb, bold title, one-line
 * subtitle, actions on the end side. Renders the page's <h1>.
 */
export function PageHeader({ title, subtitle, breadcrumbs, actions, children, className }: PageHeaderProps) {
  const crumbs: Crumb[] | null =
    breadcrumbs === false ? null : (breadcrumbs ?? (typeof title === 'string' ? [{ label: 'خانه', href: '/' }, { label: title }] : null));
  return (
    <header data-slot="page-header" className={cn('rounded-card border bg-card p-4 shadow-card sm:p-6', className)}>
      {crumbs && crumbs.length > 0 && (
        <nav aria-label="مسیر صفحه" className="mb-3">
          <ol className="flex flex-wrap items-center gap-1.5 text-[0.8125rem] text-muted-foreground">
            {crumbs.map((c, i) => {
              const last = i === crumbs.length - 1;
              return (
                <li key={`${c.label}-${i}`} className="flex items-center gap-1.5">
                  {c.href && !last ? (
                    <AppLink
                      href={c.href}
                      className="rounded transition-colors outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40"
                    >
                      {c.label}
                    </AppLink>
                  ) : (
                    <span aria-current={last ? 'page' : undefined} className={cn(last && 'text-foreground/80')}>
                      {c.label}
                    </span>
                  )}
                  {!last && (
                    <span aria-hidden className="text-muted-foreground/60">
                      /
                    </span>
                  )}
                </li>
              );
            })}
          </ol>
        </nav>
      )}
      <div className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
        <div className="min-w-0">
          <h1 className="text-2xl leading-tight font-black tracking-tight sm:text-[1.75rem]">{title}</h1>
          {subtitle && <p className="mt-2 text-sm text-muted-foreground">{subtitle}</p>}
        </div>
        {actions && <div className="flex flex-wrap items-center gap-2 sm:flex-nowrap sm:justify-end [&>*]:max-sm:flex-1">{actions}</div>}
      </div>
      {children && <div className="mt-5">{children}</div>}
    </header>
  );
}
