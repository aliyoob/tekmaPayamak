import type { Metadata } from 'next';
import { Suspense } from 'react';
import { TenantDetail } from '@/features/tenants/tenant-detail';

export const metadata: Metadata = { title: 'مشتری' };

export default async function Page({ params }: { params: Promise<{ tenantId: string }> }) {
  const { tenantId } = await params;
  return (
    <Suspense>
      <TenantDetail tenantId={tenantId} />
    </Suspense>
  );
}
