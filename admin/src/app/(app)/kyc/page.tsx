import type { Metadata } from 'next';
import { Suspense } from 'react';
import { KycQueuePage } from '@/features/kyc/kyc-queue';

export const metadata: Metadata = { title: 'صف احراز هویت' };

export default function Page() {
  return (
    <Suspense>
      <KycQueuePage />
    </Suspense>
  );
}
