import type { Metadata } from 'next';
import { ComingSoon } from '@/features/placeholders/coming-soon';

export const metadata: Metadata = { title: 'ارسال هوشمند' };

export default function SmartPage() {
  return (
    <ComingSoon
      title="ارسال هوشمند (Smart)"
      permission="smart.manage"
      sprint="اسپرینت‌های ۵ و ۶"
      dependsOn="ماژول smart و آداپتور ارسال هوشمند پیشگام رایان"
      features={[
        'رسم چندضلعی روی نقشه و انتخاب شهر، استان یا فرودگاه',
        'اعتبارسنجی اپراتور و پیش‌فاکتور',
        'کمپین دوره‌ای (درصدی و تعدادی)، باشگاه‌ها و لیست خاکستری',
        'آمار روزانه و مالی',
      ]}
    />
  );
}
