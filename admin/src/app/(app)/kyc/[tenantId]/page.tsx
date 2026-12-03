import type { Metadata } from 'next';
import { KycCasePage } from '@/features/kyc/kyc-case';

export const metadata: Metadata = { title: 'پرونده احراز هویت' };

export default async function Page({ params }: { params: Promise<{ tenantId: string }> }) {
  const { tenantId } = await params;
  return <KycCasePage tenantId={tenantId} />;
}
