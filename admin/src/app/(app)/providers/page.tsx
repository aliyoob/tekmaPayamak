import type { Metadata } from 'next';
import { Suspense } from 'react';
import { ProvidersPage } from '@/features/providers/providers-pages';

export const metadata: Metadata = { title: 'ارائه‌دهنده‌ها' };

export default function Page() {
  return (
    <Suspense>
      <ProvidersPage />
    </Suspense>
  );
}
