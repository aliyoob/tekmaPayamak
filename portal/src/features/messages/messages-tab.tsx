'use client';

import {
  Button,
  Card,
  createColumnHelper,
  DataTable,
  EmptyState,
  Input,
  JalaliDate,
  JalaliRangePicker,
  jalaliRangeToInstants,
  MobileText,
  Money,
  Num,
  SegmentedControl,
  Skeleton,
  StatusBadge,
  toPersianDigits,
  useCursorPagination,
  useDebouncedValue,
  type JalaliRange,
} from '@tekma/ui';
import { Download, Layers, MessageSquareOff, Search, X } from 'lucide-react';
import { useMemo, useState } from 'react';
import { exportMessages, useGetMessageRequest, useListMessages } from '@/api/generated/messaging/messaging';
import type { ListMessagesParams, Message, MessageStatus } from '@/api/generated/model';
import { messageStatusLabel, operatorLabel, type Operator } from '@/lib/labels';
import { ChipGroup } from './chip-group';
import { datedFilename, useDownload } from './download';
import { isPending, STATUS_FILTERS } from './labels';
import { MessageSheet } from './message-sheet';
import { RequestCard } from './request-card';

type Mode = 'all' | 'live' | 'sandbox';
const col = createColumnHelper<Message>();

const columns = [
  col.accessor('recipient', {
    header: 'گیرنده',
    cell: (c) => <MobileText value={c.getValue()} masked className="font-medium" />,
    meta: { mobileTitle: true },
  }),
  col.accessor('status', {
    header: 'وضعیت',
    cell: (c) => {
      const l = messageStatusLabel[c.getValue()];
      return <StatusBadge tone={l.tone}>{l.label}</StatusBadge>;
    },
  }),
  col.accessor('operator', {
    header: 'اپراتور',
    cell: (c) => <span className="text-muted-foreground">{operatorLabel[(c.getValue() ?? 'unknown') as Operator]}</span>,
    meta: { hideOnMobile: true },
  }),
  col.accessor('sender', {
    header: 'خط',
    cell: (c) => (
      <span dir="ltr" className="font-mono text-[0.8125rem] text-muted-foreground tabular-nums-fa">
        {toPersianDigits(c.getValue())}
      </span>
    ),
    meta: { hideOnMobile: true },
  }),
  col.accessor('parts', { header: 'بخش', cell: (c) => <Num value={c.getValue()} />, meta: { className: 'text-center', hideOnMobile: true } }),
  col.accessor('price', {
    header: 'هزینه',
    cell: (c) => (c.row.original.sandbox ? <span className="text-xs text-tone-violet">آزمایشی</span> : <Money rial={c.getValue()} />),
  }),
  col.accessor('createdAt', { header: 'زمان', cell: (c) => <JalaliDate value={c.getValue()} format="datetime" className="text-muted-foreground" /> }),
];

export function MessagesTab({ requestId, onClearRequest }: { requestId: string | null; onClearRequest: () => void }) {
  const [recipient, setRecipient] = useState('');
  const [status, setStatus] = useState<MessageStatus | 'all'>('all');
  const [range, setRange] = useState<JalaliRange | null>(null);
  const [mode, setMode] = useState<Mode>('all');
  const [openId, setOpenId] = useState<string | null>(null);
  const pager = useCursorPagination();
  const q = useDebouncedValue(recipient.trim(), 350);
  const dl = useDownload();

  const filters = useMemo<ListMessagesParams>(() => {
    const p: ListMessagesParams = {};
    if (q) p.recipient = q;
    if (status !== 'all') p.status = status;
    if (requestId) p.requestId = requestId;
    if (mode !== 'all') p.sandbox = mode === 'sandbox';
    if (range) {
      const { from, to } = jalaliRangeToInstants(range);
      p.from = from.toISOString();
      p.to = to.toISOString();
    }
    return p;
  }, [q, status, requestId, mode, range]);
  const filterKey = JSON.stringify(filters);
  const [seenKey, setSeenKey] = useState(filterKey);
  if (seenKey !== filterKey) {
    // Filters changed: back to the first page (render-time reset, no effect).
    setSeenKey(filterKey);
    pager.reset();
  }

  const list = useListMessages(
    { ...filters, limit: 20, cursor: pager.cursor },
    { query: { refetchInterval: (query) => (query.state.data?.items.some((m) => isPending(m.status)) ? 5_000 : false), placeholderData: (prev) => prev } },
  );
  const request = useGetMessageRequest(requestId ?? '', { query: { enabled: !!requestId, refetchInterval: 5_000 } });
  const filtered = !!(q || status !== 'all' || range || mode !== 'all' || requestId);

  return (
    <div className="flex flex-col gap-4 sm:gap-6">
      {requestId && (request.data ? <RequestCard request={request.data} /> : request.isPending ? <Skeleton className="h-40 rounded-card" /> : null)}

      <Card className="flex flex-col gap-4 p-4 sm:p-6">
        <div className="flex flex-col gap-3 lg:flex-row lg:items-center">
          <Input
            start={<Search />}
            value={recipient}
            onChange={(e) => setRecipient(e.target.value)}
            placeholder="جست‌وجوی شماره گیرنده"
            inputMode="tel"
            aria-label="جست‌وجوی شماره گیرنده"
            wrapperClassName="lg:max-w-xs lg:flex-1"
          />
          <JalaliRangePicker value={range} onChange={setRange} className="lg:w-60" />
          <SegmentedControl
            aria-label="نوع ارسال"
            size="sm"
            value={mode}
            onValueChange={setMode}
            options={[
              { value: 'all', label: 'همه' },
              { value: 'live', label: 'واقعی' },
              { value: 'sandbox', label: 'آزمایشی' },
            ]}
            className="w-fit"
          />
          <Button
            variant="outline"
            className="lg:ms-auto"
            loading={dl.pending}
            onClick={() => void dl.run(() => exportMessages(filters), datedFilename('messages'))}
          >
            <Download />
            خروجی CSV
          </Button>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <ChipGroup aria-label="وضعیت" value={status} onValueChange={setStatus} options={STATUS_FILTERS} className="min-w-0 flex-1" />
          {requestId && (
            <button
              type="button"
              onClick={onClearRequest}
              className="inline-flex h-8 items-center gap-1.5 rounded-full bg-primary-soft px-3 text-xs font-medium text-primary outline-none hover:opacity-80 focus-visible:ring-3 focus-visible:ring-ring/40"
            >
              <Layers className="size-3.5" />
              فقط این درخواست
              <X className="size-3.5" aria-label="حذف فیلتر درخواست" />
            </button>
          )}
        </div>

        <DataTable
          columns={columns}
          data={list.data?.items}
          loading={list.isPending}
          fetching={list.isFetching && !list.isPending && list.isPlaceholderData}
          getRowId={(m) => m.id}
          onRowClick={(m) => setOpenId(m.id)}
          caption="پیام‌ها"
          pagination={{ ...pager, nextCursor: list.data?.nextCursor }}
          mobileCard={(m) => {
            const l = messageStatusLabel[m.status];
            return (
              <div className="flex flex-col gap-2">
                <div className="flex items-center justify-between gap-3">
                  <MobileText value={m.recipient} masked className="font-bold" />
                  <StatusBadge tone={l.tone}>{l.label}</StatusBadge>
                </div>
                <div className="flex items-center justify-between gap-3 text-xs text-muted-foreground">
                  <JalaliDate value={m.createdAt} format="datetime" />
                  {m.sandbox ? <span className="text-tone-violet">آزمایشی</span> : <Money rial={m.price} />}
                </div>
              </div>
            );
          }}
          empty={
            <EmptyState
              size="compact"
              icon={<MessageSquareOff />}
              title={filtered ? 'پیامی با این فیلترها نیست' : 'هنوز پیامی ارسال نکرده‌اید'}
              action={
                filtered ? (
                  <Button
                    variant="secondary"
                    size="sm"
                    onClick={() => {
                      setRecipient('');
                      setStatus('all');
                      setRange(null);
                      setMode('all');
                      if (requestId) onClearRequest();
                    }}
                  >
                    پاک کردن فیلترها
                  </Button>
                ) : undefined
              }
            />
          }
        />
      </Card>

      <MessageSheet messageId={openId} onOpenChange={(o) => !o && setOpenId(null)} />
    </div>
  );
}
