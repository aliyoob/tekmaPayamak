import type { Metadata } from 'next';
import { ChangePasswordForm } from '@/features/auth/change-password-form';

export const metadata: Metadata = { title: 'تغییر رمز عبور' };

export default function ChangePasswordPage() {
  return <ChangePasswordForm />;
}
