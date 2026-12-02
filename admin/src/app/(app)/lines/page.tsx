import type { Metadata } from 'next';
import { Suspense } from 'react';
import { LinesPage } from '@/features/lines/lines-table';

export const metadata: Metadata = { title: 'خطوط' };

export default function Page() {
  return (
    <Suspense>
      <LinesPage />
    </Suspense>
  );
}
