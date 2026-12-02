import { cn } from '@tekma/ui';
import type { ReactNode } from 'react';

/** The card of the auth pages: short title, one muted line, the form. */
export function AuthCard({
  title,
  subtitle,
  children,
  footer,
  className,
}: {
  title: ReactNode;
  subtitle?: ReactNode;
  children: ReactNode;
  footer?: ReactNode;
  className?: string;
}) {
  return (
    <div className="flex w-full flex-col gap-4">
      <section className={cn('rounded-3xl border bg-card/95 p-6 shadow-pop backdrop-blur-sm sm:p-8', className)}>
        <header className="mb-6 text-center">
          <h1 className="text-xl font-black tracking-tight sm:text-[1.375rem]">{title}</h1>
          {subtitle && <p className="mt-2 text-sm leading-6 text-muted-foreground">{subtitle}</p>}
        </header>
        {children}
      </section>
      {footer && <div className="text-center text-sm text-muted-foreground">{footer}</div>}
    </div>
  );
}
