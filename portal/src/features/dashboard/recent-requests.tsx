'use client';

import {
  Badge,
  Button,
  Card,
  CardAction,
  CardContent,
  CardHeader,
  CardTitle,
  createColumnHelper,
  DataTable,
  EmptyState,
  JalaliDate,
  Money,
  Num,
  StatusBadge,
  toPersianDigits,
} from '@tekma/ui';
import { ChevronLeft, Inbox } from 'lucide-react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useMemo } from 'react';
import type { MessageRequest } from '@/api/generated/model';

const FAILED = ['UNDELIVERED', 'EXPIRED', 'REJECTED_BLACKLIST', 'REJECTED_CONTENT', 'REJECTED_SENDER', 'REJECTED_INVALID', 'FAILED_PROVIDER', 'FAILED'];

/** Progress of a send request from its status counts. */
export function requestProgress(r: MessageRequest) {
  const counts = r.statusCounts as Record<string, number>;
  const accepted = Math.max(0, r.recipients - r.rejected);
  const delivered = counts.DELIVERED ?? 0;
  const failed = FAILED.reduce((n, k) => n + (counts[k] ?? 0), 0);
  const scheduled = !!r.sendAt && new Date(r.sendAt).getTime() > Date.now();
  return { accepted, delivered, failed, pending: Math.max(0, accepted - delivered - failed), scheduled, canceled: !!r.canceledAt };
}

function Progress({ r }: { r: MessageRequest }) {
  const p = requestProgress(r);
  if (p.canceled) return <StatusBadge tone="neutral">لغو شد</StatusBadge>;
  if (p.scheduled) return <StatusBadge tone="info">زمان‌بندی‌شده</StatusBadge>;
  const pct = p.accepted ? Math.round((p.delivered / p.accepted) * 100) : 0;
  return (
    <div className="flex min-w-32 items-center gap-2.5">
      <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted" aria-hidden>
        <div className="h-full rounded-full bg-tone-green transition-[width]" style={{ width: `${pct}%` }} />
      </div>
      <span className="w-10 text-end text-xs font-medium tabular-nums-fa">{toPersianDigits(pct)}٪</span>
    </div>
  );
}

const col = createColumnHelper<MessageRequest>();

/** The last five send requests (from /dashboard), linking to the reports. */
export function RecentRequests({
  items,
  loading,
  canSeeMoney,
  canSend,
}: {
  items: MessageRequest[] | undefined;
  loading: boolean;
  canSeeMoney: boolean;
  canSend: boolean;
}) {
  const router = useRouter();
  const columns = useMemo(
    () => [
      col.accessor('bodyPreview', {
        header: 'متن',
        meta: { mobileTitle: true, className: 'max-w-80' },
        cell: (c) => (
          <div className="flex min-w-0 items-center gap-2">
            {c.row.original.kind === 'otp' && (
              <Badge tone="violet" className="shrink-0">
                کد تأیید
              </Badge>
            )}
            {c.row.original.sandbox && (
              <Badge tone="amber" className="shrink-0">
                آزمایشی
              </Badge>
            )}
            <span className="truncate" title={c.getValue()}>
              {c.getValue()}
            </span>
          </div>
        ),
      }),
      col.accessor('sender', {
        header: 'خط',
        cell: (c) => (
          <span dir="ltr" className="font-mono text-[0.8125rem] text-muted-foreground">
            {c.getValue()}
          </span>
        ),
      }),
      col.accessor('recipients', { header: 'گیرندگان', cell: (c) => <Num value={c.getValue()} /> }),
      col.display({ id: 'progress', header: 'تحویل', cell: (c) => <Progress r={c.row.original} /> }),
      ...(canSeeMoney ? [col.accessor('totalPrice', { header: 'هزینه', cell: (c) => <Money rial={c.getValue() ?? 0} /> })] : []),
      col.accessor('createdAt', { header: 'زمان', cell: (c) => <JalaliDate value={c.getValue()} format="relative" className="text-muted-foreground" /> }),
    ],
    [canSeeMoney],
  );
  return (
    <Card>
      <CardHeader>
        <CardTitle>آخرین ارسال‌ها</CardTitle>
        <CardAction>
          <Button asChild variant="ghost" size="sm" className="text-primary">
            <Link href="/messages">
              همه گزارش‌ها
              <ChevronLeft className="ltr:rotate-180" />
            </Link>
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent>
        <DataTable
          columns={columns}
          data={items}
          loading={loading}
          skeletonRows={5}
          getRowId={(r) => r.id}
          onRowClick={(r) => router.push(`/messages?requestId=${r.id}`)}
          caption="آخرین درخواست‌های ارسال"
          empty={
            <EmptyState
              size="compact"
              icon={<Inbox />}
              tone="slate"
              title="هنوز ارسالی ندارید"
              action={
                canSend ? (
                  <Button asChild variant="soft">
                    <Link href="/send">ارسال پیامک</Link>
                  </Button>
                ) : undefined
              }
            />
          }
        />
      </CardContent>
    </Card>
  );
}
