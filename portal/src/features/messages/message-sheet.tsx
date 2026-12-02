'use client';

import {
  Badge,
  cn,
  formatDateTime,
  formatRelative,
  JalaliDate,
  MobileText,
  Money,
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  Skeleton,
  StatusBadge,
  toPersianDigits,
} from '@tekma/ui';
import { useGetMessage } from '@/api/generated/messaging/messaging';
import type { MessageEvent } from '@/api/generated/model';
import { SmsBubble } from '@/features/send/phone-preview';
import { messageStatusLabel, operatorLabel, type Operator } from '@/lib/labels';
import { isPending } from './labels';

const DOT: Record<string, string> = {
  success: 'bg-tone-green ring-tone-green-soft',
  danger: 'bg-tone-rose ring-tone-rose-soft',
  warning: 'bg-tone-orange ring-tone-amber-soft',
  info: 'bg-tone-sky ring-tone-sky-soft',
  pending: 'bg-tone-violet ring-tone-violet-soft',
  primary: 'bg-tone-indigo ring-tone-indigo-soft',
  neutral: 'bg-tone-slate ring-tone-slate-soft',
};

/** «۳ ثانیه بعد» between two timeline steps. */
function gap(prev: string, next: string): string | null {
  const s = Math.round((new Date(next).getTime() - new Date(prev).getTime()) / 1000);
  if (s <= 0) return null;
  if (s < 60) return `${toPersianDigits(s)} ثانیه بعد`;
  if (s < 3600) return `${toPersianDigits(Math.round(s / 60))} دقیقه بعد`;
  return `${toPersianDigits(Math.round(s / 3600))} ساعت بعد`;
}

export function StatusTimeline({ events }: { events: MessageEvent[] }) {
  return (
    <ol className="relative flex flex-col">
      {events.map((e, i) => {
        const l = messageStatusLabel[e.to];
        const last = i === events.length - 1;
        const after = i > 0 ? gap(events[i - 1]!.at, e.at) : null;
        return (
          <li key={`${e.to}-${e.at}-${i}`} className="relative flex gap-3 pb-5 last:pb-0">
            {!last && <span aria-hidden className="absolute start-[0.4375rem] top-5 bottom-0 w-px bg-border" />}
            <span
              aria-hidden
              className={cn('relative mt-1.5 size-3.5 shrink-0 rounded-full ring-4', DOT[l.tone], last && isPending(e.to) && 'animate-pulse')}
            />
            <div className="flex min-w-0 flex-1 flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5">
              <span className={cn('text-sm', last ? 'font-bold' : 'font-medium')}>{l.label}</span>
              <span className="text-xs text-muted-foreground tabular-nums-fa">
                {after ? `${after} · ` : ''}
                {formatDateTime(e.at)}
              </span>
            </div>
          </li>
        );
      })}
    </ol>
  );
}

/** Side sheet with one message: recipient, body, price and its status timeline. */
export function MessageSheet({ messageId, onOpenChange }: { messageId: string | null; onOpenChange: (open: boolean) => void }) {
  const q = useGetMessage(messageId ?? '', {
    query: { enabled: !!messageId, refetchInterval: (query) => (query.state.data && isPending(query.state.data.status) ? 3_000 : false) },
  });
  const m = q.data;
  const l = m ? messageStatusLabel[m.status] : null;
  return (
    <Sheet open={!!messageId} onOpenChange={onOpenChange}>
      <SheetContent side="end" className="data-[side=end]:max-w-md">
        <SheetHeader className="border-b">
          <SheetTitle>جزئیات پیام</SheetTitle>
          <SheetDescription className="sr-only">متن، هزینه و مراحل تحویل پیام</SheetDescription>
          {m && l ? (
            <div className="mt-2 flex items-center justify-between gap-3">
              <MobileText value={m.recipient} className="text-lg font-black" />
              <StatusBadge tone={l.tone}>{l.label}</StatusBadge>
            </div>
          ) : (
            <Skeleton className="mt-2 h-7 w-48" />
          )}
        </SheetHeader>
        <div className="thin-scrollbar flex flex-1 flex-col gap-6 overflow-y-auto p-5">
          {!m ? (
            <div className="flex flex-col gap-4" aria-busy>
              <Skeleton className="h-24 w-4/5 rounded-2xl" />
              <Skeleton className="h-32 rounded-2xl" />
              <Skeleton className="h-40 rounded-2xl" />
            </div>
          ) : (
            <>
              <div className="rounded-2xl bg-muted/40 p-4">
                <SmsBubble body={m.body} />
              </div>
              <dl className="grid grid-cols-2 gap-x-4 gap-y-3 rounded-2xl border p-4 text-sm">
                <Info label="خط">
                  <span dir="ltr" className="font-mono tabular-nums-fa">
                    {toPersianDigits(m.sender)}
                  </span>
                </Info>
                <Info label="اپراتور">{operatorLabel[(m.operator ?? 'unknown') as Operator]}</Info>
                <Info label="بخش">{toPersianDigits(m.parts)}</Info>
                <Info label="هزینه">{m.sandbox ? <Badge tone="violet">آزمایشی</Badge> : <Money rial={m.price} />}</Info>
                <Info label="ثبت">
                  <JalaliDate value={m.createdAt} format="datetime" />
                </Info>
                <Info label="آخرین تغییر">{formatRelative(m.statusAt)}</Info>
                {m.errorCode && (
                  <div className="col-span-2 flex flex-col gap-1">
                    <dt className="text-xs text-muted-foreground">کد خطا</dt>
                    <dd>
                      <code dir="ltr" className="rounded-md bg-tone-rose-soft px-1.5 py-0.5 font-mono text-xs text-tone-rose">
                        {m.errorCode}
                      </code>
                    </dd>
                  </div>
                )}
              </dl>
              <section aria-label="مراحل تحویل" className="flex flex-col gap-4">
                <h3 className="text-sm font-bold">مراحل تحویل</h3>
                <StatusTimeline events={m.events} />
              </section>
            </>
          )}
        </div>
      </SheetContent>
    </Sheet>
  );
}

function Info({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="min-w-0 truncate font-medium">{children}</dd>
    </div>
  );
}
