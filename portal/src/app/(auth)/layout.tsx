import { Logo, ThemeToggle } from '@tekma/ui';
import Link from 'next/link';
import type { ReactNode } from 'react';

/** Centered card on a soft gradient: login, signup, reset, email verification, welcome. */
export default function AuthLayout({ children }: { children: ReactNode }) {
  return (
    <main className="relative isolate flex min-h-svh flex-col items-center overflow-hidden px-4 pt-10 pb-8 sm:justify-center sm:pt-12">
      <div aria-hidden className="pointer-events-none absolute inset-0 -z-10 bg-background">
        <div className="absolute -top-56 left-1/2 size-[44rem] -translate-x-1/2 rounded-full bg-[radial-gradient(closest-side,color-mix(in_oklch,var(--primary)_20%,transparent),transparent)]" />
        <div className="absolute -start-40 -bottom-56 size-[36rem] rounded-full bg-[radial-gradient(closest-side,color-mix(in_oklch,var(--tone-violet)_16%,transparent),transparent)]" />
        <div className="absolute -end-48 top-1/3 size-[30rem] rounded-full bg-[radial-gradient(closest-side,color-mix(in_oklch,var(--tone-sky)_12%,transparent),transparent)]" />
        <div className="absolute inset-0 [mask-image:radial-gradient(ellipse_at_top,black_15%,transparent_65%)] bg-[linear-gradient(to_right,var(--border)_1px,transparent_1px),linear-gradient(to_bottom,var(--border)_1px,transparent_1px)] bg-[size:44px_44px] opacity-70" />
      </div>
      <div className="absolute end-4 top-4">
        <ThemeToggle />
      </div>
      <Link href="/login" className="mb-8 rounded-xl outline-none focus-visible:ring-3 focus-visible:ring-ring/40" aria-label="تکما پیامک">
        <Logo size="lg" />
      </Link>
      <div className="flex w-full max-w-[27rem] flex-1 flex-col sm:flex-none">{children}</div>
      <footer className="mt-10 text-center text-xs text-muted-foreground/80">© تکما پیامک</footer>
    </main>
  );
}
