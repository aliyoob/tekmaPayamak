import type { Metadata } from 'next';
import { Suspense } from 'react';
import { MessageRequestsPage } from '@/features/messages/message-requests';

export const metadata: Metadata = { title: 'درخواست‌های ارسال' };

export default function Page() {
  return (
    <Suspense>
      <MessageRequestsPage />
    </Suspense>
  );
}
