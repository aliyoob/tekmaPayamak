import type { ReactNode } from 'react';

/** Remounts on navigation: a subtle fade-up for each page (off with reduced motion). */
export default function PageTransition({ children }: { children: ReactNode }) {
  return <div className="flex animate-fade-up flex-col gap-4 sm:gap-6">{children}</div>;
}
