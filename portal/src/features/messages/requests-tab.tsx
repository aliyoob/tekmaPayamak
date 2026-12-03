'use client';

import { Button, Card, EmptyState, JalaliRangePicker, jalaliRangeToInstants, Skeleton, useCursorPagination, type JalaliRange } from '@tekma/ui';
import { ChevronLeft, ChevronRight, Layers, Send } from 'lucide-react';
import Link from 'next/link';
import { useMemo, useState } from 'react';
import { useListMessageRequests } from '@/api/generated/messaging/messaging';
import type { ListMessageRequestsParams } from '@/api/generated/model';
import { useCan } from '@/features/auth/session';
import { requestProgress } from './labels';
import { RequestCard } from './request-card';

export function RequestsTab({ onShowMessages }: { onShowMessages: (id: string) => void }) {
  const { can } = useCan();
  const [range, setRange] = useState<JalaliRange | null>(null);
  const pager = useCursorPagination();
  const params = useMemo<ListMessageRequestsParams>(() => {
    if (!range) return {};
    const { from, to } = jalaliRangeToInstants(range);
    return { from: from.toISOString(), to: to.toISOString() };
  }, [range]);
  const list = useListMessageRequests(
    { ...params, limit: 10, cursor: pager.cursor },
    {
      query: {
        placeholderData: (prev) => prev,
        refetchInterval: (q) => (q.state.data?.items.some((r) => requestProgress(r).pending > 0 && !r.canceledAt) ? 5_000 : false),
      },
    },
  );
  const items = list.data?.items;

  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-center gap-3">
        <JalaliRangePicker
          value={range}
          onChange={(r) => {
            setRange(r);
            pager.reset();
          }}
          className="w-full bg-card sm:w-64"
        />
      </div>

      {list.isPending ? (
        Array.from({ length: 3 }, (_, i) => <Skeleton key={i} className="h-44 rounded-card" />)
      ) : !items?.length ? (
        <Card>
          <EmptyState
            icon={<Layers />}
            title={range ? 'در این بازه درخواستی نیست' : 'هنوز درخواستی ثبت نشده است'}
            action={
              !range && can('messages.send') ? (
                <Button asChild>
                  <Link href="/send">
                    <Send className="rtl:-scale-x-100" />
                    ارسال پیامک
                  </Link>
                </Button>
              ) : undefined
            }
          />
        </Card>
      ) : (
        <ul className={list.isFetching && list.isPlaceholderData ? 'flex flex-col gap-4 opacity-70 transition-opacity' : 'flex flex-col gap-4'}>
          {items.map((r) => (
            <li key={r.id}>
              <RequestCard request={r} onShowMessages={onShowMessages} />
            </li>
          ))}
        </ul>
      )}

      {(pager.hasPrev || list.data?.nextCursor) && (
        <nav aria-label="صفحه‌بندی" className="flex items-center justify-end gap-2">
          <Button variant="outline" size="sm" disabled={!pager.hasPrev} onClick={pager.prev}>
            <ChevronRight className="ltr:rotate-180" />
            قبلی
          </Button>
          <Button variant="outline" size="sm" disabled={!list.data?.nextCursor} onClick={() => list.data?.nextCursor && pager.next(list.data.nextCursor)}>
            بعدی
            <ChevronLeft className="ltr:rotate-180" />
          </Button>
        </nav>
      )}
    </div>
  );
}
