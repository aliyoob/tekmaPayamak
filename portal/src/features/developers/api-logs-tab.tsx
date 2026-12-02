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
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  StatusBadge,
  Switch,
  toPersianDigits,
  useCursorPagination,
  type JalaliRange,
} from '@tekma/ui';
import { ScrollText } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useListApiKeys, useListApiLogs } from '@/api/generated/developers/developers';
import type { ApiLog, ListApiLogsParams } from '@/api/generated/model';
import { httpTone } from './labels';

const col = createColumnHelper<ApiLog>();
const METHOD_TONE: Record<string, 'sky' | 'green' | 'orange' | 'rose' | 'slate'> = {
  GET: 'sky',
  POST: 'green',
  PATCH: 'orange',
  PUT: 'orange',
  DELETE: 'rose',
};

const columns = [
  col.accessor('path', {
    header: 'درخواست',
    cell: (c) => (
      <span dir="ltr" className="flex items-center gap-2 font-mono text-[0.8125rem]">
        <Badge tone={METHOD_TONE[c.row.original.method] ?? 'slate'} className="font-mono">
          {c.row.original.method}
        </Badge>
        <span className="truncate">{c.getValue()}</span>
      </span>
    ),
    meta: { mobileTitle: true },
  }),
  col.accessor('status', {
    header: 'وضعیت',
    cell: (c) => (
      <span className="flex items-center gap-2">
        <StatusBadge tone={httpTone(c.getValue())} className="font-mono">
          {toPersianDigits(c.getValue())}
        </StatusBadge>
        {c.row.original.errorCode && (
          <code dir="ltr" className="text-xs text-muted-foreground">
            {c.row.original.errorCode}
          </code>
        )}
      </span>
    ),
  }),
  col.accessor('durationMs', {
    header: 'زمان پاسخ',
    cell: (c) => <span className="text-muted-foreground tabular-nums-fa">{toPersianDigits(c.getValue())} ms</span>,
    meta: { hideOnMobile: true },
  }),
  col.accessor('keyPrefix', {
    header: 'کلید',
    cell: (c) => (
      <code dir="ltr" className="font-mono text-xs text-muted-foreground">
        {c.getValue()}…
      </code>
    ),
    meta: { hideOnMobile: true },
  }),
  col.accessor('ip', {
    header: 'IP',
    cell: (c) => (
      <span dir="ltr" className="font-mono text-xs text-muted-foreground">
        {c.getValue()}
      </span>
    ),
    meta: { hideOnMobile: true },
  }),
  col.accessor('createdAt', { header: 'زمان', cell: (c) => <JalaliDate value={c.getValue()} format="datetime" className="text-muted-foreground" /> }),
];

export function ApiLogsTab() {
  const keys = useListApiKeys();
  const [keyId, setKeyId] = useState('all');
  const [errorsOnly, setErrorsOnly] = useState(false);
  const [range, setRange] = useState<JalaliRange | null>(null);
  const pager = useCursorPagination();
  const params = useMemo<ListApiLogsParams>(() => {
    const p: ListApiLogsParams = {};
    if (keyId !== 'all') p.apiKeyId = keyId;
    if (errorsOnly) p.errorsOnly = true;
    if (range) {
      const { from, to } = jalaliRangeToInstants(range);
      p.from = from.toISOString();
      p.to = to.toISOString();
    }
    return p;
  }, [keyId, errorsOnly, range]);
  const list = useListApiLogs({ ...params, limit: 25, cursor: pager.cursor }, { query: { placeholderData: (p) => p } });

  return (
    <Card className="flex flex-col gap-4 p-4 sm:p-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center">
        <Select
          value={keyId}
          onValueChange={(v) => {
            setKeyId(v);
            pager.reset();
          }}
        >
          <SelectTrigger className="sm:w-60" aria-label="کلید">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">همه کلیدها</SelectItem>
            {keys.data?.items.map((k) => (
              <SelectItem key={k.id} value={k.id}>
                {k.name}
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
          className="sm:w-60"
        />
        <label className="flex items-center gap-2.5 text-sm sm:ms-auto">
          <Switch
            checked={errorsOnly}
            onCheckedChange={(v) => {
              setErrorsOnly(v);
              pager.reset();
            }}
          />
          فقط خطاها
        </label>
      </div>
      <DataTable
        columns={columns}
        data={list.data?.items}
        loading={list.isPending}
        fetching={list.isFetching && list.isPlaceholderData}
        getRowId={(l) => l.id}
        caption="لاگ فراخوانی API"
        pagination={{ ...pager, nextCursor: list.data?.nextCursor }}
        empty={
          <EmptyState
            size="compact"
            icon={<ScrollText />}
            title={errorsOnly ? 'خطایی ثبت نشده است' : 'فراخوانی‌ای ثبت نشده است'}
            description="لاگ ۳۰ روز اخیر نگه داشته می‌شود."
          />
        }
      />
    </Card>
  );
}
