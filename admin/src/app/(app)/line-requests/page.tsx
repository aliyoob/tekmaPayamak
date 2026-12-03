import type { Metadata } from 'next';
import { Suspense } from 'react';
import { LineRequestsPage } from '@/features/support/line-requests-page';

export const metadata: Metadata = { title: 'درخواست‌های خط' };

export default function Page() {
  return (
    <Suspense>
      <LineRequestsPage />
    </Suspense>
  );
}
