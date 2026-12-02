import type { Metadata } from 'next';
import { ComingSoon } from '@/features/placeholders/coming-soon';

export const metadata: Metadata = { title: 'ارسال صوتی' };

export default function VoicePage() {
  return (
    <ComingSoon
      title="ارسال صوتی"
      permission="voice.manage"
      sprint="اسپرینت ۵"
      dependsOn="ماژول voice"
      features={['آپلود فایل صوتی و وضعیت تأیید', 'ارسال متن به گفتار (TTS) و فایل', 'رمز یک‌بارمصرف صوتی', 'گزارش تماس‌ها']}
    />
  );
}
