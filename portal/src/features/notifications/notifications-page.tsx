'use client';

import { useInfiniteQuery, useQueryClient, type InfiniteData } from '@tanstack/react-query';
import {
  addJalaliDays,
  Button,
  Card,
  cn,
  EmptyState,
  formatJalaliDay,
  formatRelative,
  formatTime,
  jalaliKey,
  PageHeader,
  SegmentedControl,
  Skeleton,
  toast,
  toJalali,
  toneClasses,
  toPersianDigits,
} from '@tekma/ui';
import { Bell, BellOff, CheckCheck, ChevronLeft } from 'lucide-react';
import { useRouter } from 'next/navigation';
import { createElement, useMemo, useState } from 'react';
import type { Notification, NotificationPage } from '@/api/generated/model';
import { getListNotificationsQueryKey, listNotifications, useMarkNotificationsRead } from '@/api/generated/notifications/notifications';
import { notificationVisual } from '@/features/shell/notification-kinds';
import { errorMessage } from '@/lib/errors';

type Filter = 'all' | 'unread';
const LIMIT = 20;
const PREFIX = ['/portal/v1/notifications'];

function dayLabel(iso: string, today: number, yesterday: number): string {
  const j = toJalali(new Date(iso));
  const k = jalaliKey(j);
  if (k === today) return 'امروز';
  if (k === yesterday) return 'دیروز';
  return formatJalaliDay(j);
}

/** /notifications — every in-panel notification, unread filter, mark all read; items open their link. */
export function NotificationsPage() {
  const router = useRouter();
  const queryClient = useQueryClient();
  const [filter, setFilter] = useState<Filter>('all');
  const unreadOnly = filter === 'unread';
  const key = [...getListNotificationsQueryKey({ limit: LIMIT, ...(unreadOnly ? { unread: true } : {}) }), 'infinite'];
  const q = useInfiniteQuery({
    queryKey: key,
    queryFn: ({ pageParam, signal }) =>
      listNotifications({ limit: LIMIT, ...(unreadOnly ? { unread: true } : {}), ...(pageParam ? { cursor: pageParam } : {}) }, { signal }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor ?? undefined,
  });
  const items = useMemo(() => q.data?.pages.flatMap((p) => p.items) ?? [], [q.data]);
  const unread = q.data?.pages[0]?.unread ?? 0;

  const mark = useMarkNotificationsRead({
    mutation: {
      meta: { inlineErrors: true },
      // Optimistic in every cached list (this page and the bell); rolled back on error.
      onMutate: async ({ data }) => {
        await queryClient.cancelQueries({ queryKey: PREFIX });
        const snapshot = queryClient.getQueriesData({ queryKey: PREFIX });
        const ids = data.ids ? new Set(data.ids) : null;
        const now = new Date().toISOString();
        const readPage = (p: NotificationPage): NotificationPage => {
          const marked = p.items.filter((n) => !n.readAt && (!ids || ids.has(n.id))).length;
          return {
            ...p,
            items: p.items.map((n) => (!n.readAt && (!ids || ids.has(n.id)) ? { ...n, readAt: now } : n)),
            unread: ids ? Math.max(0, p.unread - marked) : 0,
          };
        };
        for (const [k, v] of snapshot) {
          if (!v) continue;
          if ('pages' in (v as object)) {
            const inf = v as InfiniteData<NotificationPage>;
            queryClient.setQueryData(k, { ...inf, pages: inf.pages.map(readPage) });
          } else queryClient.setQueryData(k, readPage(v as NotificationPage));
        }
        return { snapshot };
      },
      onError: (e, _v, ctx) => {
        ctx?.snapshot.forEach(([k, v]) => queryClient.setQueryData(k, v));
        toast.error(errorMessage(e));
      },
      onSettled: () => queryClient.invalidateQueries({ queryKey: PREFIX }),
    },
  });

  const open = (n: Notification) => {
    if (!n.readAt) mark.mutate({ data: { ids: [n.id] } });
    if (n.link) router.push(n.link);
  };

  const [{ today, yesterday }] = useState(() => {
    const now = new Date();
    return { today: jalaliKey(toJalali(now)), yesterday: jalaliKey(addJalaliDays(toJalali(now), -1)) };
  });
  const groups: { label: string; items: Notification[] }[] = [];
  for (const n of items) {
    const label = dayLabel(n.createdAt, today, yesterday);
    const last = groups[groups.length - 1];
    if (last && last.label === label) last.items.push(n);
    else groups.push({ label, items: [n] });
  }

  return (
    <>
      <PageHeader
        title="اعلان‌ها"
        subtitle={unread > 0 ? `${toPersianDigits(unread)} اعلان خوانده‌نشده` : 'همه اعلان‌ها خوانده شده‌اند'}
        actions={
          <Button variant="secondary" onClick={() => mark.mutate({ data: {} })} disabled={unread === 0}>
            <CheckCheck />
            همه خوانده شد
          </Button>
        }
      />
      <Card className="p-4 sm:p-6">
        <div className="mb-5 flex items-center justify-between gap-3">
          <SegmentedControl<Filter>
            aria-label="فیلتر اعلان‌ها"
            value={filter}
            onValueChange={setFilter}
            options={[
              { value: 'all', label: 'همه' },
              {
                value: 'unread',
                label: (
                  <span className="flex items-center gap-1.5">
                    خوانده‌نشده
                    {unread > 0 && (
                      <span className="rounded-full bg-tone-rose px-1.5 text-[0.6875rem] leading-4 text-white tabular-nums-fa">{toPersianDigits(unread)}</span>
                    )}
                  </span>
                ),
              },
            ]}
          />
        </div>

        {q.isPending ? (
          <ul className="flex flex-col gap-3" aria-busy>
            {[0, 1, 2, 3].map((i) => (
              <li key={i} className="flex gap-3 rounded-2xl p-3">
                <Skeleton className="size-10 shrink-0 rounded-xl" />
                <div className="flex flex-1 flex-col gap-2">
                  <Skeleton className="h-4 w-2/3" />
                  <Skeleton className="h-3 w-1/3" />
                </div>
              </li>
            ))}
          </ul>
        ) : q.isError ? (
          <EmptyState
            size="compact"
            icon={<Bell />}
            tone="rose"
            title="اعلان‌ها بارگذاری نشد"
            description={errorMessage(q.error)}
            action={
              <Button variant="secondary" onClick={() => void q.refetch()}>
                تلاش دوباره
              </Button>
            }
          />
        ) : items.length === 0 ? (
          <EmptyState
            size="compact"
            icon={unreadOnly ? <CheckCheck /> : <BellOff />}
            tone={unreadOnly ? 'green' : 'slate'}
            title={unreadOnly ? 'اعلان خوانده‌نشده‌ای ندارید' : 'هنوز اعلانی ندارید'}
          />
        ) : (
          <div className="flex flex-col gap-6">
            {groups.map((g) => (
              <section key={g.label} aria-label={g.label} className="flex flex-col gap-2">
                <h2 className="px-1 text-xs font-bold text-muted-foreground">{g.label}</h2>
                <ul className="flex flex-col gap-1">
                  {g.items.map((n) => {
                    const v = notificationVisual[n.kind];
                    return (
                      <li key={n.id}>
                        <button
                          type="button"
                          onClick={() => open(n)}
                          className={cn(
                            'group flex w-full items-start gap-3 rounded-2xl p-3 text-start transition-colors outline-none hover:bg-muted/60 focus-visible:ring-3 focus-visible:ring-ring/30',
                            !n.readAt && 'bg-primary-soft/35',
                          )}
                        >
                          <span
                            className={cn('grid size-10 shrink-0 place-items-center rounded-xl [&_svg]:size-5', toneClasses[v?.tone ?? 'indigo'])}
                            aria-hidden
                          >
                            {createElement(v?.icon ?? Bell)}
                          </span>
                          <span className="flex min-w-0 flex-1 flex-col gap-1">
                            <span className={cn('text-sm leading-6', !n.readAt && 'font-bold')}>{n.title}</span>
                            {n.body && <span className="text-[0.8125rem] leading-6 text-muted-foreground">{n.body}</span>}
                            <span className="text-xs text-muted-foreground" title={formatTime(n.createdAt)}>
                              {formatRelative(n.createdAt)}
                            </span>
                          </span>
                          <span className="flex shrink-0 items-center gap-2 self-center">
                            {!n.readAt && <span aria-label="خوانده‌نشده" className="size-2 rounded-full bg-primary" />}
                            {n.link && (
                              <ChevronLeft
                                className="size-4 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100 ltr:rotate-180"
                                aria-hidden
                              />
                            )}
                          </span>
                        </button>
                      </li>
                    );
                  })}
                </ul>
              </section>
            ))}
            {q.hasNextPage && (
              <Button variant="secondary" className="self-center" onClick={() => void q.fetchNextPage()} loading={q.isFetchingNextPage}>
                اعلان‌های قدیمی‌تر
              </Button>
            )}
          </div>
        )}
      </Card>
    </>
  );
}
