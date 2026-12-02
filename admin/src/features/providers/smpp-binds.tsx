'use client';

import { useQueryClient } from '@tanstack/react-query';
import { CableIcon, RefreshCwIcon, TriangleAlertIcon } from 'lucide-react';
import { useState } from 'react';
import { toast } from 'sonner';
import type { SmppBind } from '@/api/smpp/model';
import { getListSmppBindsQueryKey, useListSmppBinds, useRebindSmppAccount } from '@/api/smpp/smpp/smpp';
import { ConfirmDialog } from '@/components/common/dialogs';
import { Can, EmptyState, QueryError } from '@/components/common/feedback';
import { DateTime, Mono, Num, StatusBadge } from '@/components/common/values';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Skeleton } from '@/components/ui/skeleton';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { formatNumber, toPersianDigits } from '@/lib/format';
import { smppBindRoleLabel, smppBindStateLabel, smppBindStateTone } from '@/lib/labels-messaging';

/** The gateway reports every 5 s; poll a little slower than that. */
const POLL_MS = 5_000;

function Counters({ b }: { b: SmppBind }) {
  const c = b.counters;
  const rows: [string, number][] =
    b.role === 'rx'
      ? [
          ['گزارش تحویل', c.receipts],
          ['پیام دریافتی', c.mo],
        ]
      : [
          ['ارسال', c.submitted],
          ['پذیرفته', c.accepted],
          ['رد', c.refused],
          ['محدودیت نرخ', c.throttled],
          ['بی‌پاسخ', c.noResponse],
          ...(b.role === 'trx'
            ? ([
                ['گزارش تحویل', c.receipts],
                ['دریافتی', c.mo],
              ] as [string, number][])
            : []),
        ];
  return (
    <dl className="grid grid-cols-2 gap-x-3 gap-y-0.5 text-xs sm:grid-cols-3">
      {rows.map(([label, n]) => (
        <div key={label} className="flex gap-1">
          <dt className="text-muted-foreground">{label}:</dt>
          <dd className="tabular-nums">{formatNumber(n)}</dd>
        </div>
      ))}
    </dl>
  );
}

/** Live bind status of an SMPP account (smpp.yaml), with a manual rebind. */
export function SmppBindsCard({ accountId, accountActive }: { accountId: string; accountActive: boolean }) {
  const queryClient = useQueryClient();
  const q = useListSmppBinds({ accountId }, { query: { refetchInterval: POLL_MS, refetchIntervalInBackground: false } });
  const rebind = useRebindSmppAccount({ mutation: { meta: { inlineErrors: true } } });
  const [confirm, setConfirm] = useState(false);
  const binds = q.data?.items ?? [];
  const bound = binds.filter((b) => b.state === 'bound' && !b.stale).length;
  const allStale = binds.length > 0 && binds.every((b) => b.stale);

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <CableIcon className="size-4" /> اتصال‌های SMPP
        </CardTitle>
        <CardDescription>
          وضعیت هر bind به گزارش درگاه SMPP (هر ۵ ثانیه)؛ این صفحه هم هر ۵ ثانیه به‌روز می‌شود.
          {binds.length > 0 && (
            <>
              {' '}
              <span className="tabular-nums" aria-live="polite">
                {toPersianDigits(bound)} از {toPersianDigits(binds.length)} متصل.
              </span>
            </>
          )}
        </CardDescription>
        <Can permission="providers.manage">
          <CardAction>
            <Button size="sm" variant="outline" onClick={() => setConfirm(true)} disabled={rebind.isPending}>
              <RefreshCwIcon /> اتصال دوباره
            </Button>
          </CardAction>
        </Can>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {allStale && accountActive && (
          <Alert variant="destructive">
            <TriangleAlertIcon />
            <AlertTitle>گزارش تازه‌ای از درگاه نرسیده است</AlertTitle>
            <AlertDescription>
              بیش از ۱۵ ثانیه است که درگاه SMPP وضعیت این حساب را گزارش نکرده؛ احتمالاً <Mono>cmd/smpp-gateway</Mono> اجرا نیست. وضعیت زیر آخرین وضعیت شناخته‌شده
              است.
            </AlertDescription>
          </Alert>
        )}
        {q.error ? (
          <QueryError error={q.error} onRetry={() => void q.refetch()} />
        ) : q.isPending ? (
          <Skeleton className="h-24 w-full" />
        ) : binds.length === 0 ? (
          <EmptyState
            title="گزارشی از درگاه نیست"
            description={
              accountActive
                ? 'درگاه SMPP هنوز bindی برای این حساب گزارش نکرده است (درگاه اجرا نیست یا حساب تازه ساخته شده).'
                : 'حساب غیرفعال است و bindی ندارد.'
            }
          />
        ) : (
          <div className="overflow-x-auto rounded-xl border">
            <Table>
              <caption className="sr-only">وضعیت bindهای SMPP</caption>
              <TableHeader>
                <TableRow className="bg-muted/40 hover:bg-muted/40">
                  <TableHead>Bind</TableHead>
                  <TableHead>وضعیت</TableHead>
                  <TableHead className="hidden md:table-cell">پنجره</TableHead>
                  <TableHead className="hidden lg:table-cell">شمارنده‌ها</TableHead>
                  <TableHead className="hidden sm:table-cell">آخرین گزارش</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {binds.map((b) => (
                  <TableRow key={`${b.role}-${b.index}`} className={b.stale ? 'opacity-70' : undefined}>
                    <TableCell>
                      <div className="flex flex-col">
                        <span className="font-medium">
                          #{toPersianDigits(b.index + 1)} · {smppBindRoleLabel[b.role]}
                        </span>
                        <Mono className="text-xs text-muted-foreground">{b.instance}</Mono>
                        {b.smscSystemId && (
                          <span className="text-xs text-muted-foreground">
                            SMSC: <Mono>{b.smscSystemId}</Mono>
                          </span>
                        )}
                      </div>
                    </TableCell>
                    <TableCell className="whitespace-normal">
                      <div className="flex max-w-72 flex-col items-start gap-1">
                        <div className="flex flex-wrap items-center gap-1">
                          <StatusBadge tone={smppBindStateTone[b.state]}>{smppBindStateLabel[b.state]}</StatusBadge>
                          {b.stale && <StatusBadge tone="warning">قدیمی</StatusBadge>}
                        </div>
                        <span className="text-xs text-muted-foreground">
                          از <DateTime value={b.stateSince} relative />
                        </span>
                        {b.lastError && (
                          <span className="text-xs">
                            <span className="text-muted-foreground">آخرین خطا</span> {b.lastErrorAt && <DateTime value={b.lastErrorAt} relative />}:{' '}
                            <Mono className="text-destructive">{b.lastError}</Mono>
                          </span>
                        )}
                      </div>
                    </TableCell>
                    <TableCell className="hidden md:table-cell">
                      {b.role === 'rx' ? (
                        <span className="text-muted-foreground">—</span>
                      ) : (
                        <span className="tabular-nums">
                          <Num value={b.inFlight} /> / <Num value={b.windowSize} />
                        </span>
                      )}
                    </TableCell>
                    <TableCell className="hidden lg:table-cell">
                      <Counters b={b} />
                    </TableCell>
                    <TableCell className="hidden sm:table-cell">
                      <DateTime value={b.updatedAt} relative />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
      </CardContent>
      <ConfirmDialog
        open={confirm}
        onOpenChange={(o) => {
          setConfirm(o);
          if (!o) rebind.reset();
        }}
        title="اتصال دوباره SMPP"
        description={
          <p>
            درگاه همه bindهای این حساب را قطع و بی‌درنگ دوباره وصل می‌کند (حدود ۲ ثانیه). پیام‌هایی که روی اتصال قطع‌شده در انتظار پاسخ‌اند مثل هر قطعی اتصال
            پیگیری می‌شوند.
          </p>
        }
        confirmLabel="اتصال دوباره"
        pending={rebind.isPending}
        error={rebind.error}
        onConfirm={() =>
          rebind.mutate(
            { providerAccountId: accountId },
            {
              onSuccess: () => {
                setConfirm(false);
                toast.success('درخواست اتصال دوباره ثبت شد؛ درگاه تا چند ثانیه دیگر آن را اجرا می‌کند.');
                void queryClient.invalidateQueries({ queryKey: getListSmppBindsQueryKey({ accountId }) });
              },
            },
          )
        }
      />
    </Card>
  );
}
