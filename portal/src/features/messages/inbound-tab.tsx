'use client';

import {
  Badge,
  Card,
  createColumnHelper,
  DataTable,
  EmptyState,
  JalaliDate,
  JalaliRangePicker,
  jalaliRangeToInstants,
  MobileText,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  toPersianDigits,
  useCursorPagination,
  type JalaliRange,
} from '@tekma/ui';
import { BellOff, Inbox } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useListLines } from '@/api/generated/lines/lines';
import { useListInbound } from '@/api/generated/messaging/messaging';
import type { InboundMessage, ListInboundParams } from '@/api/generated/model';

const col = createColumnHelper<InboundMessage>();
const columns = [
  col.accessor('from', { header: 'فرستنده', cell: (c) => <MobileText value={c.getValue()} className="font-medium" />, meta: { mobileTitle: true } }),
  col.accessor('body', {
    header: 'متن',
    cell: (c) => (
      <span className="flex items-center gap-2">
        <span dir="auto" className="line-clamp-2 min-w-0">
          {c.getValue()}
        </span>
        {c.row.original.optOut && (
          <Badge tone="rose" className="shrink-0">
            <BellOff />
            انصراف
          </Badge>
        )}
      </span>
    ),
    meta: { className: 'w-full min-w-64' },
  }),
  col.accessor('line', {
    header: 'خط',
    cell: (c) => (
      <span dir="ltr" className="font-mono text-[0.8125rem] text-muted-foreground tabular-nums-fa">
        {toPersianDigits(c.getValue())}
      </span>
    ),
  }),
  col.accessor('receivedAt', { header: 'زمان', cell: (c) => <JalaliDate value={c.getValue()} format="datetime" className="text-muted-foreground" /> }),
];

export function InboundTab() {
  const lines = useListLines({ query: { staleTime: 60_000 } });
  const inboundLines = lines.data?.items.filter((l) => l.inbound) ?? [];
  const [line, setLine] = useState('all');
  const [range, setRange] = useState<JalaliRange | null>(null);
  const pager = useCursorPagination();
  const params = useMemo<ListInboundParams>(() => {
    const p: ListInboundParams = {};
    if (line !== 'all') p.line = line;
    if (range) {
      const { from, to } = jalaliRangeToInstants(range);
      p.from = from.toISOString();
      p.to = to.toISOString();
    }
    return p;
  }, [line, range]);
  const list = useListInbound({ ...params, limit: 20, cursor: pager.cursor }, { query: { placeholderData: (prev) => prev, refetchInterval: 30_000 } });

  return (
    <Card className="flex flex-col gap-4 p-4 sm:p-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center">
        <Select
          value={line}
          onValueChange={(v) => {
            setLine(v);
            pager.reset();
          }}
        >
          <SelectTrigger className="sm:w-56" aria-label="خط">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">همه خطوط</SelectItem>
            {inboundLines.map((l) => (
              <SelectItem key={l.id} value={l.number}>
                <span dir="ltr" className="font-mono tabular-nums-fa">
                  {toPersianDigits(l.number)}
                </span>
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <JalaliRangePicker
          value={range}
          onChange={(r) => {
            setRange(r);
            pager.reset();
          }}
          className="sm:w-64"
        />
      </div>
      <DataTable
        columns={columns}
        data={list.data?.items}
        loading={list.isPending}
        fetching={list.isFetching && list.isPlaceholderData}
        getRowId={(i) => i.id}
        caption="پیام‌های دریافتی"
        pagination={{ ...pager, nextCursor: list.data?.nextCursor }}
        mobileCard={(i) => (
          <div className="flex flex-col gap-2">
            <div className="flex items-center justify-between gap-3">
              <MobileText value={i.from} className="font-bold" />
              <JalaliDate value={i.receivedAt} format="relative" className="text-xs text-muted-foreground" />
            </div>
            <p dir="auto" className="text-sm leading-6">
              {i.body}
            </p>
            {i.optOut && (
              <Badge tone="rose">
                <BellOff />
                انصراف از دریافت
              </Badge>
            )}
          </div>
        )}
        empty={
          <EmptyState
            size="compact"
            icon={<Inbox />}
            title={inboundLines.length || lines.isPending ? 'پیامی دریافت نشده است' : 'هیچ‌کدام از خطوط شما دریافت پیام ندارد'}
          />
        }
      />
    </Card>
  );
}
