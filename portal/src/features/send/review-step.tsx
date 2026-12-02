'use client';

import { Badge, Button, cn, formatDateTime, formatNumber, FormError, IconTile, Money, Skeleton, Switch, toPersianDigits, formatMobile } from '@tekma/ui';
import {
  CalendarClock,
  ChevronDown,
  CircleAlert,
  CircleCheck,
  FlaskConical,
  Link2,
  Megaphone,
  MessageSquareText,
  RadioTower,
  TriangleAlert,
  Users,
  Wallet,
  Zap,
} from 'lucide-react';
import Link from 'next/link';
import { useState, type ReactNode } from 'react';
import type { Line, SmsQuote, SmsWarning } from '@/api/generated/model';
import type { SendDraft } from './draft';
import { encodingLabel, issueReasonLabel, warningLabel } from './labels';
import { Hint, LineOption } from './message-step';

const WARNING_ICON: Partial<Record<SmsWarning, ReactNode>> = {
  advertising_window: <CalendarClock />,
  opt_out_missing: <Megaphone />,
  links: <Link2 />,
  low_balance: <Wallet />,
};

export function ReviewStep({
  draft,
  update,
  quote,
  quoteLoading,
  quoteError,
  line,
  canSendLive,
  canPay,
  sendError,
}: {
  draft: SendDraft;
  update: (patch: Partial<SendDraft>) => void;
  quote: SmsQuote | undefined;
  quoteLoading: boolean;
  quoteError: string | null;
  line: Line | undefined;
  canSendLive: boolean;
  canPay: boolean;
  sendError: string | null;
}) {
  const warnings = (quote?.warnings ?? []).filter((w) => warningLabel[w]);
  return (
    <div className="flex flex-col gap-5">
      <dl className="grid gap-3 sm:grid-cols-2">
        <SummaryItem icon={<Users />} tone="indigo" label="گیرندگان">
          {quote ? (
            <span className="flex items-baseline gap-1.5">
              <span className="text-base font-black tabular-nums-fa">{formatNumber(quote.recipients)}</span>
              <span className="text-xs text-muted-foreground">گیرنده</span>
              {!!quote.issuesTotal && <span className="text-xs text-tone-rose tabular-nums-fa">({toPersianDigits(quote.issuesTotal)} کنار گذاشته شد)</span>}
            </span>
          ) : (
            <Skeleton className="h-5 w-24" />
          )}
        </SummaryItem>
        <SummaryItem icon={<RadioTower />} tone="sky" label="خط">
          {line ? <LineOption line={line} /> : '—'}
        </SummaryItem>
        <SummaryItem icon={draft.when === 'now' ? <Zap /> : <CalendarClock />} tone={draft.when === 'now' ? 'green' : 'violet'} label="زمان">
          {draft.when === 'now' || !draft.sendAt ? 'همین حالا' : <span className="tabular-nums-fa">{formatDateTime(draft.sendAt)}</span>}
        </SummaryItem>
        <SummaryItem icon={<MessageSquareText />} tone="orange" label="پیام">
          {quote ? (
            <span className="tabular-nums-fa">
              {toPersianDigits(quote.partsPerMessage ?? 1)} بخش · {encodingLabel[quote.encoding]} · {toPersianDigits(quote.characters)} کاراکتر
            </span>
          ) : (
            <Skeleton className="h-5 w-32" />
          )}
        </SummaryItem>
      </dl>

      <CostCard quote={quote} loading={quoteLoading} sandbox={draft.sandbox} canPay={canPay} />

      {quoteError && <FormError>{quoteError}</FormError>}

      {warnings.length > 0 && (
        <div className="flex flex-col gap-2">
          {warnings.map((w) => {
            const l = warningLabel[w]!;
            return (
              <Hint key={w} tone={l.tone === 'info' ? 'sky' : 'amber'} icon={WARNING_ICON[w] ?? <TriangleAlert />}>
                {l.text}
              </Hint>
            );
          })}
        </div>
      )}

      {quote && quote.issues.length > 0 && <Issues quote={quote} />}

      <div className={cn('flex items-start gap-3 rounded-2xl border p-4', draft.sandbox && 'border-tone-violet/30 bg-tone-violet-soft/50')}>
        <IconTile tone="violet" size="sm">
          <FlaskConical />
        </IconTile>
        <label htmlFor="send-sandbox" className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="text-sm font-bold">ارسال آزمایشی</span>
          <span className="text-xs leading-5 text-muted-foreground">
            {canSendLive ? (
              'بدون هزینه و بدون ارسال واقعی؛ نتیجه شبیه‌سازی می‌شود.'
            ) : (
              <>
                تا تکمیل احراز هویت فقط ارسال آزمایشی ممکن است.{' '}
                <Link href="/kyc" className="font-bold text-primary underline-offset-4 hover:underline">
                  تکمیل احراز
                </Link>
              </>
            )}
          </span>
        </label>
        <Switch id="send-sandbox" checked={draft.sandbox} disabled={!canSendLive} onCheckedChange={(sandbox) => update({ sandbox })} />
      </div>

      {sendError && <FormError>{sendError}</FormError>}
    </div>
  );
}

function SummaryItem({
  icon,
  tone,
  label,
  children,
}: {
  icon: ReactNode;
  tone: 'indigo' | 'sky' | 'green' | 'violet' | 'orange';
  label: string;
  children: ReactNode;
}) {
  return (
    <div className="flex items-center gap-3 rounded-2xl border p-3.5">
      <IconTile tone={tone} size="sm">
        {icon}
      </IconTile>
      <div className="flex min-w-0 flex-col gap-1">
        <dt className="text-xs text-muted-foreground">{label}</dt>
        <dd className="min-w-0 truncate text-sm font-medium">{children}</dd>
      </div>
    </div>
  );
}

export function CostCard({
  quote,
  loading,
  sandbox,
  canPay,
  approximate,
}: {
  quote: SmsQuote | undefined;
  loading: boolean;
  sandbox: boolean;
  canPay: boolean;
  approximate?: boolean;
}) {
  if (loading || !quote) {
    return (
      <div className="flex flex-col gap-3 rounded-2xl border p-5" aria-busy>
        <Skeleton className="h-4 w-24" />
        <Skeleton className="h-8 w-40" />
        <Skeleton className="h-3.5 w-full" />
        <Skeleton className="h-3.5 w-3/4" />
      </div>
    );
  }
  const after = quote.balance - quote.total;
  return (
    <section aria-label="هزینه ارسال" className="overflow-hidden rounded-2xl border">
      <div className="flex flex-wrap items-end justify-between gap-3 bg-[linear-gradient(135deg,var(--primary-soft),transparent)] p-5">
        <div className="flex flex-col gap-1">
          <span className="text-xs text-muted-foreground">جمع کل{approximate ? ' (تقریبی)' : ''}</span>
          {sandbox ? (
            <span className="flex items-center gap-2 text-2xl font-black text-tone-violet">
              رایگان
              <Badge tone="violet">آزمایشی</Badge>
            </span>
          ) : (
            <Money rial={quote.total} className="text-2xl font-black sm:text-[1.75rem]" />
          )}
        </div>
        <span className="text-xs text-muted-foreground tabular-nums-fa">
          {formatNumber(quote.recipients)} گیرنده × {toPersianDigits(quote.partsPerMessage ?? 1)} بخش = {formatNumber(quote.parts)} پیامک
        </span>
      </div>
      {!sandbox && (
        <dl className="flex flex-col gap-2.5 border-t p-5 text-sm">
          <CostRow label="مبلغ خالص" rial={quote.net} />
          <CostRow label="مالیات بر ارزش افزوده" rial={quote.vat} />
          <CostRow label="عوارض" rial={quote.levy} />
          <div className="my-1 border-t border-dashed" />
          <CostRow label="موجودی فعلی" rial={quote.balance} muted />
          <CostRow label="موجودی پس از ارسال" rial={after} strong tone={after < 0 ? 'text-tone-rose' : undefined} />
        </dl>
      )}
      {!sandbox && (
        <div
          className={cn('flex flex-wrap items-center gap-2 border-t px-5 py-3 text-sm', quote.sufficient ? 'bg-tone-green-soft/60' : 'bg-tone-rose-soft/70')}
        >
          {quote.sufficient ? (
            <span className="flex items-center gap-2 text-tone-green">
              <CircleCheck className="size-4" />
              موجودی کافی است
            </span>
          ) : (
            <>
              <span className="flex items-center gap-2 text-tone-rose">
                <CircleAlert className="size-4" />
                موجودی کافی نیست
              </span>
              {canPay && (
                <Button asChild size="sm" className="ms-auto">
                  <Link href="/wallet">
                    <Wallet />
                    افزایش موجودی
                  </Link>
                </Button>
              )}
            </>
          )}
        </div>
      )}
    </section>
  );
}

function CostRow({ label, rial, muted, strong, tone }: { label: string; rial: number; muted?: boolean; strong?: boolean; tone?: string }) {
  return (
    <div className="flex items-center justify-between gap-3">
      <dt className={cn('text-muted-foreground', strong && 'font-medium text-foreground')}>{label}</dt>
      <dd>
        <Money rial={rial} className={cn(muted && 'text-muted-foreground', strong && 'font-bold', tone)} />
      </dd>
    </div>
  );
}

function Issues({ quote }: { quote: SmsQuote }) {
  const [open, setOpen] = useState(false);
  const total = quote.issuesTotal ?? quote.issues.length;
  return (
    <div className="rounded-2xl border">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
        className="flex w-full items-center gap-2 rounded-2xl px-4 py-3 text-start text-sm outline-none hover:bg-muted/40 focus-visible:ring-3 focus-visible:ring-ring/30"
      >
        <CircleAlert className="size-4 text-tone-rose" />
        <span className="flex-1">
          <span className="font-bold tabular-nums-fa">{toPersianDigits(total)}</span> گیرنده کنار گذاشته شد
        </span>
        <ChevronDown className={cn('size-4 text-muted-foreground transition-transform', open && 'rotate-180')} />
      </button>
      {open && (
        <ul className="thin-scrollbar flex max-h-60 animate-fade-up flex-col divide-y overflow-y-auto border-t">
          {quote.issues.map((i) => (
            <li key={`${i.index}-${i.recipient}`} className="flex items-center justify-between gap-3 px-4 py-2 text-[0.8125rem]">
              <span dir="ltr" className="min-w-0 truncate font-mono tabular-nums-fa">
                {formatMobile(i.recipient)}
              </span>
              <Badge tone={i.reason === 'duplicate' ? 'amber' : 'rose'}>{issueReasonLabel[i.reason] ?? i.reason}</Badge>
            </li>
          ))}
          {total > quote.issues.length && (
            <li className="px-4 py-2 text-xs text-muted-foreground">و {toPersianDigits(total - quote.issues.length)} مورد دیگر</li>
          )}
        </ul>
      )}
    </div>
  );
}
