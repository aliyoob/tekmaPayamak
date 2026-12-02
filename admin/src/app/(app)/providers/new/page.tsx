import type { Metadata } from 'next';
import { Suspense } from 'react';
import { NewProviderPage } from '@/features/providers/providers-pages';

export const metadata: Metadata = { title: 'حساب ارائه‌دهنده جدید' };

export default function Page() {
  return (
    <Suspense>
      <NewProviderPage />
    </Suspense>
  );
}
