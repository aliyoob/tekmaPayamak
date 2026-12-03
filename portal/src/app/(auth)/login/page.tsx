'use client';

import { Suspense } from 'react';
import { LoginFlow } from '@/features/auth/login-flow';
import { useSignedInRedirect } from '@/features/auth/use-signed-in-redirect';

function Login() {
  const next = useSignedInRedirect();
  return <LoginFlow next={next} />;
}

export default function LoginPage() {
  return (
    <Suspense>
      <Login />
    </Suspense>
  );
}
