import type { Metadata } from 'next';
import { Suspense } from 'react';
import { WebhooksPage } from '@/features/webhooks/webhooks-page';

export const metadata: Metadata = { title: 'وب‌هوک‌ها' };

export default function Page() {
  return (
    <Suspense>
      <WebhooksPage />
    </Suspense>
  );
}
