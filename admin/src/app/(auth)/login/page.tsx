import type { Metadata } from 'next';
import { Suspense } from 'react';
import { LoginFlow } from '@/features/auth/login-flow';

export const metadata: Metadata = { title: 'ورود' };

export default function LoginPage() {
  return (
    <Suspense>
      <LoginFlow />
    </Suspense>
  );
}
