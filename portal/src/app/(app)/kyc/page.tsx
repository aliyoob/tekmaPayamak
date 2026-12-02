import type { Metadata } from 'next';
import { KycPage } from '@/features/kyc/kyc-page';

export const metadata: Metadata = { title: 'احراز هویت' };

export default function Page() {
  return <KycPage />;
}
