import type { Metadata } from 'next';
import { Suspense } from 'react';
import { MessagesPage } from '@/features/messages/messages-list';

export const metadata: Metadata = { title: 'پیام‌ها' };

export default function Page() {
  return (
    <Suspense>
      <MessagesPage />
    </Suspense>
  );
}
