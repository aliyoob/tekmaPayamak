import type { Metadata } from 'next';
import { Suspense } from 'react';
import { TemplatesPage } from '@/features/templates/templates-table';

export const metadata: Metadata = { title: 'الگوها' };

export default function Page() {
  return (
    <Suspense>
      <TemplatesPage />
    </Suspense>
  );
}
