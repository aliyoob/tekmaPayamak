import type { Metadata } from 'next';
import { Suspense } from 'react';
import { AdjustmentsPage } from '@/features/wallet/approval-tables';

export const metadata: Metadata = { title: 'اصلاحیه‌ها' };

export default function Page() {
  return (
    <Suspense>
      <AdjustmentsPage />
    </Suspense>
  );
}
