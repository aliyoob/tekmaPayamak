import type { Metadata } from 'next';
import { Suspense } from 'react';
import { WalletPage } from '@/features/wallet/wallet-page';

export const metadata: Metadata = { title: 'کیف پول' };

export default function Page() {
  // useSearchParams (tab, ?topup=1) needs a Suspense boundary for the static shell.
  return (
    <Suspense>
      <WalletPage />
    </Suspense>
  );
}
