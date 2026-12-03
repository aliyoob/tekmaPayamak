'use client';

import { Button, Card, formatDateTime, formatNumber, Money, toPersianDigits } from '@tekma/ui';
import { CalendarCheck2, CheckCheck, FlaskConical, Hourglass, ListChecks, Plus } from 'lucide-react';
import Link from 'next/link';
import type { ReactNode } from 'react';
import type { SmsSendResult } from '@/api/generated/model';

export function SendSuccess({ result, onNew }: { result: SmsSendResult; onNew: () => void }) {
  const scheduled = result.status === 'scheduled';
  const deferred = result.status === 'deferred';
  const icon = result.sandbox ? <FlaskConical /> : scheduled ? <CalendarCheck2 /> : deferred ? <Hourglass /> : <CheckCheck />;
  const title = result.sandbox
    ? 'ارسال آزمایشی ثبت شد'
    : scheduled
      ? 'ارسال زمان‌بندی شد'
      : deferred
        ? 'در انتظار بازه ارسال تبلیغاتی'
        : 'پیام‌ها در صف ارسال قرار گرفتند';
  const subtitle =
    scheduled && result.sendAt
      ? `ارسال در ${formatDateTime(result.sendAt)}`
      : deferred
        ? 'با شروع ساعت مجاز ارسال می‌شود.'
        : 'وضعیت تحویل را در گزارش‌ها ببینید.';
  const href = result.requestIds.length === 1 ? `/messages?requestId=${result.requestIds[0]}` : '/messages?tab=requests';

  return (
    <Card className="overflow-hidden">
      <div className="flex flex-col items-center gap-5 bg-[radial-gradient(60%_80%_at_50%_0%,var(--tone-green-soft),transparent)] px-5 py-12 text-center sm:py-16">
        <span
          aria-hidden
          className="grid size-16 animate-fade-up place-items-center rounded-3xl bg-tone-green-soft text-tone-green shadow-card ring-8 ring-tone-green-soft/50 [&_svg]:size-8"
        >
          {icon}
        </span>
        <div className="flex flex-col gap-1.5" role="status">
          <h2 className="text-xl font-black sm:text-2xl">{title}</h2>
          <p className="text-sm text-muted-foreground">{subtitle}</p>
        </div>
        <dl className="grid w-full max-w-xl grid-cols-2 gap-3 sm:grid-cols-4">
          <Stat label="پذیرفته">{formatNumber(result.accepted)}</Stat>
          <Stat label="کنار گذاشته">{formatNumber(result.rejected)}</Stat>
          <Stat label="پیامک">{formatNumber(result.totalParts)}</Stat>
          <Stat label="هزینه">{result.sandbox ? 'رایگان' : <Money rial={result.totalPrice} />}</Stat>
        </dl>
        {result.requestIds.length > 1 && <p className="text-xs text-muted-foreground">در {toPersianDigits(result.requestIds.length)} درخواست ثبت شد.</p>}
        <div className="flex w-full flex-col-reverse gap-2 sm:w-auto sm:flex-row">
          <Button variant="secondary" onClick={onNew}>
            <Plus />
            ارسال جدید
          </Button>
          <Button asChild>
            <Link href={href}>
              <ListChecks />
              پیگیری ارسال
            </Link>
          </Button>
        </div>
      </div>
    </Card>
  );
}

function Stat({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-1 rounded-2xl border bg-card px-3 py-3">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-base font-black tabular-nums-fa">{children}</dd>
    </div>
  );
}
