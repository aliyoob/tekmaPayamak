import type { Metadata } from 'next';
import { Suspense } from 'react';
import { MessagesPage } from '@/features/messages/messages-page';

export const metadata: Metadata = { title: 'گزارش‌ها' };

export default function Page() {
  // useSearchParams (tab, requestId) needs a Suspense boundary in a static route.
  return (
    <Suspense>
      <MessagesPage />
    </Suspense>
  );
}
