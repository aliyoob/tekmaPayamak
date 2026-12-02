import type { Metadata } from 'next';
import { Suspense } from 'react';
import { BlacklistPage } from '@/features/compliance/blacklist-page';

export const metadata: Metadata = { title: 'لیست سیاه و انصراف‌ها' };

export default function Page() {
  return (
    <Suspense>
      <BlacklistPage />
    </Suspense>
  );
}
