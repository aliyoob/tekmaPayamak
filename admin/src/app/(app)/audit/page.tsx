import type { Metadata } from 'next';
import { Suspense } from 'react';
import { AuditPage } from '@/features/audit/audit-table';

export const metadata: Metadata = { title: 'لاگ ممیزی' };

export default function Page() {
  return (
    <Suspense>
      <AuditPage />
    </Suspense>
  );
}
