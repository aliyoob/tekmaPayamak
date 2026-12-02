import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { MockGateway } from '@/features/wallet/mock-gateway';
import { IS_MOCK } from '@/lib/config';

export const metadata: Metadata = { title: 'درگاه آزمایشی' };

/** Mock mode only: the fake bank page of src/mocks/seed-wallet.ts. Real mode uses the backend's /portal/v1/_fake/gateway in dev. */
export default async function Page({ params }: { params: Promise<{ token: string }> }) {
  if (!IS_MOCK) notFound();
  const { token } = await params;
  return <MockGateway token={token} />;
}
