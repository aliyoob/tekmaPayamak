import type { Metadata } from 'next';
import { AccountSection } from '@/features/settings/account-section';

export const metadata: Metadata = { title: 'حساب' };

export default function Page() {
  return <AccountSection />;
}
