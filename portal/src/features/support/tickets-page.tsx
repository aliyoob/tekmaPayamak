'use client';

import {
  Button,
  Card,
  EmptyState,
  IconTile,
  JalaliDate,
  PageHeader,
  SegmentedControl,
  Skeleton,
  StatusBadge,
  toPersianDigits,
  useCursorPagination,
} from '@tekma/ui';
import { ChevronLeft, ChevronRight, Headset, Plus } from 'lucide-react';
import Link from 'next/link';
import { createElement, useState } from 'react';
import { useListTickets } from '@/api/generated/support/support';
import type { TicketStatus } from '@/api/generated/model';
import { useCan } from '@/features/auth/session';
import { NoAccess } from '@/features/messages/no-access';
import { ticketCategoryLabel, ticketStatusLabel } from '@/lib/labels';
import { CATEGORY_ICON, CATEGORY_TONE } from './labels';
import { NewTicketDialog } from './new-ticket-dialog';

type Filter = 'all' | TicketStatus;

/** «پشتیبانی»: tickets by status and a new-ticket dialog. */
export function TicketsPage() {
  const { me, can } = useCan();
  const [filter, setFilter] = useState<Filter>('all');
  const [creating, setCreating] = useState(false);
  const pager = useCursorPagination();
  const list = useListTickets(
    { ...(filter !== 'all' ? { status: filter } : {}), limit: 15, cursor: pager.cursor },
    { query: { placeholderData: (p) => p, refetchInterval: 30_000 } },
  );
  if (me && !can('support.use')) return <NoAccess />;
  const items = list.data?.items;

  return (
    <>
      <PageHeader
        title="پشتیبانی"
        subtitle="تیکت‌ها و گفت‌وگو با کارشناسان"
        actions={
          <Button onClick={() => setCreating(true)}>
            <Plus />
            تیکت جدید
          </Button>
        }
      />

      <Card className="flex flex-col">
        <div className="border-b p-4 sm:px-6">
          <SegmentedControl
            aria-label="وضعیت تیکت"
            value={filter}
            onValueChange={(v) => {
              setFilter(v);
              pager.reset();
            }}
            className="max-w-full overflow-x-auto"
            options={[
              { value: 'all', label: 'همه' },
              { value: 'open', label: ticketStatusLabel.open.label },
              { value: 'answered', label: ticketStatusLabel.answered.label },
              { value: 'closed', label: ticketStatusLabel.closed.label },
            ]}
          />
        </div>
        {list.isPending ? (
          <div className="flex flex-col gap-3 p-4 sm:p-6">
            {Array.from({ length: 4 }, (_, i) => (
              <Skeleton key={i} className="h-16 rounded-2xl" />
            ))}
          </div>
        ) : !items?.length ? (
          <EmptyState
            icon={<Headset />}
            title={filter === 'all' ? 'هنوز تیکتی ثبت نکرده‌اید' : 'تیکتی با این وضعیت نیست'}
            action={
              filter === 'all' ? (
                <Button onClick={() => setCreating(true)}>
                  <Plus />
                  تیکت جدید
                </Button>
              ) : undefined
            }
          />
        ) : (
          <ul className={list.isFetching && list.isPlaceholderData ? 'divide-y opacity-70' : 'divide-y'}>
            {items.map((t) => {
              const s = ticketStatusLabel[t.status];
              return (
                <li key={t.id}>
                  <Link
                    href={`/support/${t.id}`}
                    className="group flex items-center gap-3 px-4 py-4 transition-colors outline-none hover:bg-muted/40 focus-visible:bg-accent sm:px-6"
                  >
                    <IconTile tone={CATEGORY_TONE[t.category]} size="sm">
                      {createElement(CATEGORY_ICON[t.category])}
                    </IconTile>
                    <span className="flex min-w-0 flex-1 flex-col gap-1">
                      <span className="flex items-center gap-2">
                        <span className="truncate font-bold">{t.subject}</span>
                        {t.status === 'answered' && <span aria-label="پاسخ تازه" className="size-2 shrink-0 rounded-full bg-tone-green" />}
                      </span>
                      <span className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                        <span dir="ltr" className="font-mono tabular-nums-fa">
                          #{toPersianDigits(t.number)}
                        </span>
                        ·<span>{ticketCategoryLabel[t.category]}</span>·
                        <JalaliDate value={t.lastMessageAt} format="relative" />
                      </span>
                    </span>
                    <StatusBadge tone={s.tone}>{s.label}</StatusBadge>
                    <ChevronLeft className="size-4 text-muted-foreground transition-transform group-hover:-translate-x-0.5 ltr:rotate-180" />
                  </Link>
                </li>
              );
            })}
          </ul>
        )}
        {(pager.hasPrev || list.data?.nextCursor) && (
          <nav aria-label="صفحه‌بندی" className="flex items-center justify-end gap-2 border-t p-4 sm:px-6">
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
      </Card>

      <NewTicketDialog open={creating} onOpenChange={setCreating} />
    </>
  );
}
