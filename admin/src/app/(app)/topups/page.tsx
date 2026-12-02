import type { Metadata } from 'next';
import { Suspense } from 'react';
import { TopupsPage } from '@/features/wallet/approval-tables';

export const metadata: Metadata = { title: 'شارژهای دستی' };

export default function Page() {
  return (
    <Suspense>
      <TopupsPage />
    </Suspense>
  );
}
