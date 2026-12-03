import type { Metadata } from 'next';
import { Suspense } from 'react';
import { TicketsPage } from '@/features/support/tickets-page';

export const metadata: Metadata = { title: 'تیکت‌های مشتریان' };

export default function Page() {
  return (
    <Suspense>
      <TicketsPage />
    </Suspense>
  );
}
