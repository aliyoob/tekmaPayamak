'use client';

import { Suspense } from 'react';
import { ForgotPassword } from '@/features/auth/forgot-password';
import { useSignedInRedirect } from '@/features/auth/use-signed-in-redirect';

function Forgot() {
  useSignedInRedirect();
  return <ForgotPassword />;
}

export default function ForgotPasswordPage() {
  return (
    <Suspense>
      <Forgot />
    </Suspense>
  );
}
