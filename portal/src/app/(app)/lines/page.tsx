import type { Metadata } from 'next';
import { LinesPage } from '@/features/lines/lines-page';

export const metadata: Metadata = { title: 'خطوط' };

export default function Page() {
  return <LinesPage />;
}
