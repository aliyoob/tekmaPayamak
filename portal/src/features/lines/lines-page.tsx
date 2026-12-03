'use client';

import { useQueryClient } from '@tanstack/react-query';
import {
  Badge,
  Button,
  Card,
  cn,
  ConfirmDialog,
  EmptyState,
  Hint,
  JalaliDate,
  PageHeader,
  Skeleton,
  StatusBadge,
  Stepper,
  toast,
  toPersianDigits,
  useCopy,
  type StepItem,
} from '@tekma/ui';
import { Ban, Check, Copy, Inbox, MessageSquareQuote, Plus, RadioTower, Star } from 'lucide-react';
import { useState } from 'react';
import { getListLineRequestsQueryKey, useCancelLineRequest, useListLineRequests, useListLines } from '@/api/generated/lines/lines';
import type { Line, LineRequest } from '@/api/generated/model';
import { useCan } from '@/features/auth/session';
import { lineClassLabel } from '@/lib/labels';
import { checklistLabel, lineStatusLabel, OPEN_STATUSES, REQUEST_FLOW, requestKindLabel, requestStatusLabel } from './labels';
import { LineRequestDialog } from './line-request-dialog';

const CLASS_TONE = { advertising: 'orange', service: 'sky', otp: 'violet' } as const;

/** «خطوط»: the lines the account sends from, and dedicated-line / conversion requests. */
export function LinesPage() {
  const { can } = useCan();
  const [requesting, setRequesting] = useState(false);
  const lines = useListLines();
  const requests = useListLineRequests({
    query: { refetchInterval: (q) => (q.state.data?.items.some((r) => r.status === 'submitted') ? 5_000 : false) },
  });
  const canRequest = can('lines.request');
  const lineList = lines.data?.items ?? [];

  return (
    <>
      <PageHeader
        title="خطوط"
        subtitle="خطوط ارسال و درخواست خط اختصاصی"
        actions={
          canRequest && (
            <Button onClick={() => setRequesting(true)}>
              <Plus />
              درخواست خط
            </Button>
          )
        }
      />

      <section aria-label="خطوط من" className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
        {lines.isPending
          ? Array.from({ length: 3 }, (_, i) => <Skeleton key={i} className="h-40 rounded-card" />)
          : lineList.map((l) => <LineCard key={l.id} line={l} />)}
        {!lines.isPending && !lineList.length && (
          <Card className="sm:col-span-2 xl:col-span-3">
            <EmptyState icon={<RadioTower />} title="هنوز خطی ندارید" />
          </Card>
        )}
      </section>

      <section aria-labelledby="line-requests" className="flex flex-col gap-4">
        <h2 id="line-requests" className="px-1 text-[0.9375rem] font-bold">
          درخواست‌ها
        </h2>
        {requests.isPending ? (
          <Skeleton className="h-48 rounded-card" />
        ) : !requests.data?.items.length ? (
          <Card>
            <EmptyState
              size="compact"
              icon={<MessageSquareQuote />}
              title="درخواستی ثبت نکرده‌اید"
              action={
                canRequest ? (
                  <Button variant="secondary" size="sm" onClick={() => setRequesting(true)}>
                    <Plus />
                    درخواست خط
                  </Button>
                ) : undefined
              }
            />
          </Card>
        ) : (
          requests.data.items.map((r) => <RequestCard key={r.id} request={r} lines={lineList} canCancel={canRequest} />)
        )}
      </section>

      <LineRequestDialog open={requesting} onOpenChange={setRequesting} lines={lineList} />
    </>
  );
}

function LineCard({ line: l }: { line: Line }) {
  const { copy, copied } = useCopy();
  const status = lineStatusLabel[l.status];
  return (
    <Card className="relative flex flex-col gap-5 overflow-hidden p-5">
      <span
        aria-hidden
        className="pointer-events-none absolute -top-16 -left-16 size-40 rounded-full bg-[radial-gradient(closest-side,var(--primary-soft),transparent)]"
      />
      <div className="relative flex items-start justify-between gap-3">
        <div className="flex flex-col gap-1">
          <span className="text-xs text-muted-foreground">{l.shared ? 'خط اشتراکی' : 'خط اختصاصی'}</span>
          <span dir="ltr" className="text-end font-mono text-2xl font-black tracking-wide tabular-nums-fa">
            {toPersianDigits(l.number)}
          </span>
        </div>
        <Hint label={copied ? 'کپی شد' : 'کپی شماره'}>
          <Button variant="ghost" size="icon-sm" aria-label="کپی شماره خط" onClick={() => void copy(l.number)}>
            {copied ? <Check /> : <Copy />}
          </Button>
        </Hint>
      </div>
      <div className="relative flex flex-wrap items-center gap-1.5">
        <Badge tone={CLASS_TONE[l.class]}>{lineClassLabel[l.class]}</Badge>
        {l.isDefault && (
          <Badge tone="solid">
            <Star />
            پیش‌فرض
          </Badge>
        )}
        {l.inbound && (
          <Badge tone="outline">
            <Inbox />
            دریافت پیام
          </Badge>
        )}
        <StatusBadge tone={status.tone} className="ms-auto">
          {status.label}
        </StatusBadge>
      </div>
    </Card>
  );
}

function RequestCard({ request: r, lines, canCancel }: { request: LineRequest; lines: Line[]; canCancel: boolean }) {
  const queryClient = useQueryClient();
  const [confirm, setConfirm] = useState(false);
  const cancel = useCancelLineRequest({
    mutation: {
      onSuccess: () => {
        toast.success('درخواست لغو شد.');
        void queryClient.invalidateQueries({ queryKey: getListLineRequestsQueryKey() });
      },
    },
  });
  const status = requestStatusLabel[r.status];
  const open = OPEN_STATUSES.includes(r.status);
  const done = r.checklist.filter((c) => c.done).length;
  const failedAt = REQUEST_FLOW.indexOf(r.status);
  const steps: StepItem[] = REQUEST_FLOW.map((s, i) => {
    const label = requestStatusLabel[s].label;
    if (r.status === 'rejected' || r.status === 'canceled') {
      return { key: s, label: i === 1 ? requestStatusLabel[r.status].label : label, state: i === 0 ? 'done' : i === 1 ? 'failed' : 'todo' };
    }
    return {
      key: s,
      label,
      state: i < failedAt ? 'done' : i === failedAt ? (s === 'approved' ? 'done' : s === 'waiting_operator' ? 'waiting' : 'current') : 'todo',
    };
  });
  const line = r.lineId ? lines.find((l) => l.id === r.lineId) : undefined;
  const title =
    r.kind === 'dedicated' ? `${requestKindLabel.dedicated}${r.prefix ? ` ${toPersianDigits(r.prefix)}` : ''}` : requestKindLabel.service_conversion;

  return (
    <Card className="flex flex-col gap-5 p-4 sm:p-6">
      <div className="flex flex-wrap items-start gap-3">
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <h3 className="font-bold">{title}</h3>
          <span className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
            {r.preferredNumber && (
              <>
                <span dir="ltr" className="font-mono tabular-nums-fa">
                  {toPersianDigits(r.preferredNumber)}
                </span>
                ·
              </>
            )}
            {line && (
              <>
                <span dir="ltr" className="font-mono tabular-nums-fa">
                  {toPersianDigits(line.number)}
                </span>
                ·
              </>
            )}
            <JalaliDate value={r.createdAt} format="relative" />
          </span>
        </div>
        <StatusBadge tone={status.tone}>{status.label}</StatusBadge>
      </div>

      <Stepper steps={steps} />

      <div className="grid gap-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
        <div className="flex flex-col gap-3 rounded-2xl border p-4">
          <div className="flex items-center justify-between gap-3 text-sm">
            <span className="font-medium">مدارک و شرایط</span>
            <span className="text-xs text-muted-foreground tabular-nums-fa">
              {toPersianDigits(done)} از {toPersianDigits(r.checklist.length)}
            </span>
          </div>
          <div className="h-1.5 overflow-hidden rounded-full bg-muted" aria-hidden>
            <div className="h-full rounded-full bg-tone-green transition-[width]" style={{ width: `${(done / Math.max(1, r.checklist.length)) * 100}%` }} />
          </div>
          <ul className="flex flex-col gap-2">
            {r.checklist.map((c) => (
              <li key={c.key} className="flex items-center gap-2 text-[0.8125rem]">
                <span
                  className={cn(
                    'grid size-5 shrink-0 place-items-center rounded-full',
                    c.done ? 'bg-tone-green text-white dark:text-background' : 'border border-dashed border-input',
                  )}
                  aria-hidden
                >
                  {c.done && <Check className="size-3" strokeWidth={3} />}
                </span>
                <span className={c.done ? 'text-foreground' : 'text-muted-foreground'}>{checklistLabel[c.key] ?? c.key}</span>
                <span className="sr-only">{c.done ? 'انجام شد' : 'مانده'}</span>
              </li>
            ))}
          </ul>
        </div>
        <div className="flex flex-col gap-3">
          {r.adminNote && (
            <div className="rounded-2xl bg-tone-sky-soft p-4 text-[0.8125rem] leading-6">
              <span className="mb-1 block text-xs font-bold text-tone-sky">پیام کارشناس</span>
              <span className="text-foreground/85">{r.adminNote}</span>
            </div>
          )}
          {r.note && (
            <div className="rounded-2xl bg-muted/50 p-4 text-[0.8125rem] leading-6">
              <span className="mb-1 block text-xs text-muted-foreground">توضیح شما</span>
              {r.note}
            </div>
          )}
          {open && canCancel && (
            <Button variant="destructive-soft" size="sm" className="mt-auto self-end" onClick={() => setConfirm(true)}>
              <Ban />
              لغو درخواست
            </Button>
          )}
        </div>
      </div>
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        tone="danger"
        title="لغو درخواست خط؟"
        description="برای ادامه باید درخواست تازه ثبت کنید."
        confirmLabel="لغو درخواست"
        onConfirm={() => cancel.mutateAsync({ lineRequestId: r.id })}
      />
    </Card>
  );
}
