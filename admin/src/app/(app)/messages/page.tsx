import type { Metadata } from 'next';
import { ComingSoon } from '@/features/placeholders/coming-soon';

export const metadata: Metadata = { title: 'پیام‌ها' };

export default function MessagesPage() {
  return (
    <ComingSoon
      title="پیام‌ها"
      permission="messages.read"
      sprint="اسپرینت ۳"
      dependsOn="messaging.yaml (session messaging)"
      features={[
        'جست‌وجوی پیام با فیلتر مشتری، گیرنده، خط، وضعیت و بازه شمسی',
        'جزئیات پیام با timeline کامل و کدهای خام ارائه‌دهنده',
        'درخواست‌های گروهی: پیشرفت، توقف و ادامه',
        'صف AMBIGUOUS: تصمیم کسر یا آزادسازی',
        'صندوق ورودی خطوط و خروجی Excel',
      ]}
    />
  );
}
