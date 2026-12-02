'use client';

import { Suspense } from 'react';
import { SignupWizard } from '@/features/auth/signup-wizard';
import { useSignedInRedirect } from '@/features/auth/use-signed-in-redirect';

function Signup() {
  useSignedInRedirect();
  return <SignupWizard />;
}

export default function SignupPage() {
  return (
    <Suspense>
      <Signup />
    </Suspense>
  );
}
