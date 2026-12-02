'use client';

import { CircleDotIcon, FlaskConicalIcon, GavelIcon, ReceiptTextIcon } from 'lucide-react';
import Link from 'next/link';
import { useState } from 'react';
import { isApiError } from '@/api/fetcher';
import { useGetMessage } from '@/api/messaging/messages/messages';
import type { AdminMessage, MessageEvent } from '@/api/messaging/model';
import { Can, QueryError, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { CopyButton, DateTime, DetailGrid, DetailItem, Mono, Money, Num, Phone, StatusBadge } from '@/components/common/values';
import { TenantName } from '@/components/forms/tenant-picker';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Skeleton } from '@/components/ui/skeleton';
import { shortId, toPersianDigits } from '@/lib/format';
import { messageStatusLabel } from '@/lib/labels';
import { chargeStateLabel, chargeStateTone, encodingLabel, eventSourceLabel, messageStatusTone, trafficClassLabel } from '@/lib/labels-messaging';
import { cn } from '@/lib/utils';
import { MessageStatusBadge, ProviderAccountName } from './common';
import { ResolveAmbiguousDialog } from './resolve-dialog';

const toneDot = {
  neutral: 'bg-muted-foreground',
  success: 'bg-success',
  warning: 'bg-warning',
  danger: 'bg-destructive',
  info: 'bg-info',
} as const;

/** The message's status history, oldest first, with raw provider codes. */
export function MessageTimeline({ events }: { events: MessageEvent[] }) {
  if (events.length === 0) return <p className="text-sm text-muted-foreground">رویدادی ثبت نشده است.</p>;
  return (
    <ol className="relative flex flex-col gap-5 border-s ps-6" aria-label="تاریخچه وضعیت">
      {events.map((e) => (
        <li key={e.id} className="relative">
          <span
            aria-hidden
            className={cn('absolute -start-[1.95rem] top-1 size-3 rounded-full ring-4 ring-background', toneDot[messageStatusTone[e.toStatus]])}
          />
          <div className="flex flex-col gap-1">
            <div className="flex flex-wrap items-center gap-2">
              {e.fromStatus && (
                <>
                  <span className="text-sm text-muted-foreground">{messageStatusLabel[e.fromStatus]}</span>
                  <span aria-label="به" className="text-muted-foreground">
                    ←
                  </span>
                </>
              )}
              <MessageStatusBadge status={e.toStatus} />
              <DateTime value={e.at} className="text-xs text-muted-foreground" />
            </div>
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
              <span>منبع: {eventSourceLabel[e.source] ?? <Mono>{e.source}</Mono>}</span>
              {e.rawCode !== null && (
                <span>
                  کد خام ارائه‌دهنده: <Mono className="text-foreground">{e.rawCode}</Mono>
                </span>
              )}
            </div>
            {e.detail && (
              <p dir="auto" className="text-sm [overflow-wrap:anywhere]">
                {e.detail}
              </p>
            )}
          </div>
        </li>
      ))}
    </ol>
  );
}

function PriceBreakdown({ m }: { m: AdminMessage }) {
  return (
    <dl className="grid grid-cols-2 gap-x-6 gap-y-2 text-sm">
      <dt className="text-muted-foreground">مبلغ خالص</dt>
      <dd className="text-end">
        <Money rial={m.priceNet} />
      </dd>
      <dt className="text-muted-foreground">مالیات بر ارزش افزوده</dt>
      <dd className="text-end">
        <Money rial={m.priceVat} />
      </dd>
      <dt className="text-muted-foreground">عوارض</dt>
      <dd className="text-end">
        <Money rial={m.priceLevy} />
      </dd>
      <dt className="border-t pt-2 font-medium">جمع (قیمت مشتری)</dt>
      <dd className="border-t pt-2 text-end font-medium">
        <Money rial={m.priceGross} />
      </dd>
      <dt className="text-muted-foreground">هزینه پیش‌بینی‌شده ارائه‌دهنده</dt>
      <dd className="text-end">
        <Money rial={m.cost} />
      </dd>
      <dt className="text-muted-foreground">وضعیت مالی</dt>
      <dd className="text-end">
        <StatusBadge tone={chargeStateTone[m.chargeState]}>{chargeStateLabel[m.chargeState]}</StatusBadge>
      </dd>
    </dl>
  );
}

export function MessageDetail({ messageId }: { messageId: string }) {
  const q = useGetMessage(messageId);
  const [resolveOpen, setResolveOpen] = useState(false);

  return (
    <RequirePermission permission="messages.read">
      {q.isPending ? (
        <div className="flex flex-col gap-4">
          <Skeleton className="h-10 w-72" />
          <Skeleton className="h-96 w-full" />
        </div>
      ) : q.error ? (
        <QueryError error={q.error} onRetry={isApiError(q.error) && q.error.status === 404 ? undefined : () => void q.refetch()} />
      ) : (
        <MessageDetailBody detail={q.data} onResolve={() => setResolveOpen(true)} />
      )}
      <ResolveAmbiguousDialog message={q.data?.message ?? null} open={resolveOpen} onOpenChange={setResolveOpen} />
    </RequirePermission>
  );
}

function MessageDetailBody({
  detail: { message: m, body, events },
  onResolve,
}: {
  detail: { message: AdminMessage; body: string | null; events: MessageEvent[] };
  onResolve: () => void;
}) {
  return (
    <>
      <PageHeader
        breadcrumbs={[{ label: 'پیام‌ها', href: '/messages' }, { label: `پیام ${shortId(m.id)}` }]}
        title={
          <span className="flex flex-wrap items-center gap-2">
            پیام به <Phone value={m.recipient} />
          </span>
        }
        description={
          <span title={encodingLabel[m.encoding]}>
            {trafficClassLabel[m.trafficClass]} · {toPersianDigits(m.parts)} بخش · {m.encoding === 'ucs2' ? 'فارسی' : 'لاتین'}
          </span>
        }
        meta={
          <>
            <MessageStatusBadge status={m.status} />
            {m.sandbox && (
              <Badge variant="outline" className="gap-1">
                <FlaskConicalIcon className="size-3" /> کلید آزمایشی (بدون ارسال واقعی)
              </Badge>
            )}
            <span className="text-xs text-muted-foreground">
              آخرین تغییر: <DateTime value={m.statusAt} relative />
            </span>
          </>
        }
        actions={
          m.status === 'AMBIGUOUS' && (
            <Can permission="messages.manage">
              <Button onClick={onResolve}>
                <GavelIcon /> تعیین تکلیف
              </Button>
            </Can>
          )
        }
      />

      {m.status === 'AMBIGUOUS' && (
        <Alert className="border-warning/50">
          <CircleDotIcon className="text-warning" />
          <AlertTitle>این پیام نیازمند تصمیم است</AlertTitle>
          <AlertDescription>
            ارسال به ارائه‌دهنده بی‌پاسخ ماند و معلوم نیست پیام رسیده یا نه. مبلغ آن تا تصمیم ادمین رزرو است.{' '}
            <Link href="/ambiguous" className="text-primary hover:underline">
              صف پیام‌های نامشخص
            </Link>
          </AlertDescription>
        </Alert>
      )}

      <div className="grid gap-4 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardHeader>
            <CardTitle className="text-base">مشخصات</CardTitle>
          </CardHeader>
          <CardContent>
            <DetailGrid className="lg:grid-cols-2">
              <DetailItem label="مشتری">
                <TenantName id={m.tenantId} />
              </DetailItem>
              <DetailItem label="درخواست ارسال">
                <Link href={`/message-requests/${m.requestId}`} className="text-primary hover:underline">
                  <Mono>{shortId(m.requestId)}</Mono>
                </Link>
              </DetailItem>
              <DetailItem label="خط فرستنده">
                <Mono>{toPersianDigits(m.sender)}</Mono>
              </DetailItem>
              <DetailItem label="گیرنده">
                <span className="flex items-center gap-1">
                  <Phone value={m.recipient} />
                  <CopyButton value={m.recipient} label="کپی شماره" />
                </span>
              </DetailItem>
              <DetailItem label="حساب ارائه‌دهنده">
                <ProviderAccountName id={m.accountId} />
              </DetailItem>
              <DetailItem label="حساب‌های امتحان‌شده (به ترتیب)">
                {m.triedAccountIds.length ? (
                  <span className="flex flex-wrap items-center gap-1">
                    {m.triedAccountIds.map((id, i) => (
                      <span key={id} className="flex items-center gap-1">
                        {i > 0 && <span className="text-muted-foreground">←</span>}
                        <ProviderAccountName id={id} />
                      </span>
                    ))}
                  </span>
                ) : (
                  '—'
                )}
              </DetailItem>
              <DetailItem label="تلاش روی حساب فعلی">
                <Num value={m.attempts} />
              </DetailItem>
              <DetailItem label="شناسه پیام نزد ارائه‌دهنده">{m.providerRef ? <Mono>{m.providerRef}</Mono> : '—'}</DetailItem>
              <DetailItem label="شناسه دسته ارسال">{m.providerBatchRef ? <Mono>{m.providerBatchRef}</Mono> : '—'}</DetailItem>
              {(m.errorCode || m.errorMessage) && (
                <DetailItem label="خطا" className="sm:col-span-2">
                  <span className="flex flex-col gap-0.5">
                    {m.errorCode && <Mono className="text-destructive">{m.errorCode}</Mono>}
                    {m.errorMessage && <span dir="auto">{m.errorMessage}</span>}
                  </span>
                </DetailItem>
              )}
              <DetailItem label="ثبت">
                <DateTime value={m.createdAt} />
              </DetailItem>
              <DetailItem label="ارسال به ارائه‌دهنده">
                <DateTime value={m.submittedAt} />
              </DetailItem>
              <DetailItem label="وضعیت نهایی">
                <DateTime value={m.finalAt} />
              </DetailItem>
              <DetailItem label="شناسه پیام">
                <span className="flex items-center gap-1">
                  <Mono className="text-xs">{m.id}</Mono>
                  <CopyButton value={m.id} label="کپی شناسه" />
                </span>
              </DetailItem>
            </DetailGrid>
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <ReceiptTextIcon className="size-4" /> هزینه
            </CardTitle>
            <CardDescription>مبالغ به تومان؛ ریال در راهنمای هر مبلغ.</CardDescription>
          </CardHeader>
          <CardContent>
            <PriceBreakdown m={m} />
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">متن پیام</CardTitle>
          {body === null && <CardDescription>متن پیام‌های رمز یک‌بارمصرف و الگویی نمایش داده نمی‌شود.</CardDescription>}
        </CardHeader>
        {body !== null && (
          <CardContent>
            <p dir="auto" className="rounded-lg bg-muted/50 p-3 text-sm whitespace-pre-wrap [overflow-wrap:anywhere]">
              {body}
            </p>
          </CardContent>
        )}
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">تاریخچه وضعیت</CardTitle>
          <CardDescription>هر تغییر وضعیت با منبع آن و کد خام ارائه‌دهنده (در صورت وجود).</CardDescription>
        </CardHeader>
        <CardContent>
          <MessageTimeline events={events} />
        </CardContent>
      </Card>
    </>
  );
}
