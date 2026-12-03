'use client';

import { useSearchParams } from 'next/navigation';
import { Suspense } from 'react';
import { VerifyEmail } from '@/features/auth/verify-email';

function Verify() {
  const params = useSearchParams();
  return <VerifyEmail token={params.get('token')} />;
}

export default function VerifyEmailPage() {
  return (
    <Suspense>
      <Verify />
    </Suspense>
  );
}
