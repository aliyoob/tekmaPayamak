import type { Metadata } from 'next';
import { Suspense } from 'react';
import { AmbiguousQueuePage } from '@/features/messages/ambiguous-queue';

export const metadata: Metadata = { title: 'پیام‌های نامشخص' };

export default function Page() {
  return (
    <Suspense>
      <AmbiguousQueuePage />
    </Suspense>
  );
}
