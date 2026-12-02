import type { Metadata } from 'next';
import { Suspense } from 'react';
import { DevelopersPage } from '@/features/developers/developers-page';

export const metadata: Metadata = { title: 'توسعه‌دهندگان' };

export default function Page() {
  return (
    <Suspense>
      <DevelopersPage />
    </Suspense>
  );
}
