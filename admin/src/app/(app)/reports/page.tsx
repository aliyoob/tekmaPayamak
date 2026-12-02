import type { Metadata } from 'next';
import { ComingSoon } from '@/features/placeholders/coming-soon';

export const metadata: Metadata = { title: 'گزارش‌ها' };

export default function ReportsPage() {
  return (
    <ComingSoon
      title="گزارش‌ها"
      permission="reports.read"
      sprint="اسپرینت ۴"
      dependsOn="ماژول reports"
      features={['تحویل به تفکیک اپراتور و ارائه‌دهنده', 'دلایل خطا', 'درآمد، هزینه و حاشیه سود', 'مشتریان برتر']}
    />
  );
}
