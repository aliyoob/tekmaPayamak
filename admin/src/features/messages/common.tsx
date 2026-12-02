'use client';

import { XIcon } from 'lucide-react';
import Link from 'next/link';
import type { MessageStatus } from '@/api/messaging/model';
import { StatusBadge } from '@/components/common/values';
import { TenantPicker } from '@/components/forms/tenant-picker';
import { Button } from '@/components/ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useCan } from '@/features/auth/session';
import { useProviderAccountsMap } from '@/features/lines/provider-accounts-select';
import { formatNumber, shortId, toPersianDigits } from '@/lib/format';
import { messageStatusLabel, optionsOf } from '@/lib/labels';
import { messagePhase, messagePhaseColor, messagePhaseLabel, messageStatusTone, type MessagePhase } from '@/lib/labels-messaging';
import { cn } from '@/lib/utils';

export function MessageStatusBadge({ status, className }: { status: MessageStatus; className?: string }) {
  return (
    <StatusBadge tone={messageStatusTone[status]} className={className}>
      {messageStatusLabel[status]}
    </StatusBadge>
  );
}

/** Provider account name by id (from the cached account list), linked when the admin may read providers. */
export function ProviderAccountName({ id, link = true }: { id: string | null | undefined; link?: boolean }) {
  const { map, allowed } = useProviderAccountsMap();
  if (!id) return <span className="text-muted-foreground">—</span>;
  const name = map.get(id)?.name;
  if (!name || !allowed)
    return (
      <span dir="ltr" className="font-mono text-xs">
        {shortId(id)}
      </span>
    );
  return link ? (
    <Link href={`/providers/${id}`} className="text-primary hover:underline">
      {name}
    </Link>
  ) : (
    <span>{name}</span>
  );
}

/** Select of provider accounts for list filters (hidden without providers.read). */
export function AccountFilter({ value, onChange, className }: { value: string; onChange: (id: string) => void; className?: string }) {
  const { accounts, allowed } = useProviderAccountsMap();
  if (!allowed) return null;
  return (
    <Select value={value || 'all'} onValueChange={(v) => onChange(v === 'all' ? '' : v)}>
      <SelectTrigger className={cn('w-full sm:w-48', className)} aria-label="حساب ارائه‌دهنده">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="all">همه ارائه‌دهنده‌ها</SelectItem>
        {accounts.map((a) => (
          <SelectItem key={a.id} value={a.id}>
            {a.name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

export function MessageStatusFilter({ value, onChange }: { value: string; onChange: (s: string) => void }) {
  return (
    <Select value={value || 'all'} onValueChange={(v) => onChange(v === 'all' ? '' : v)}>
      <SelectTrigger className="w-full sm:w-52" aria-label="وضعیت پیام">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="all">همه وضعیت‌ها</SelectItem>
        {optionsOf(messageStatusLabel).map((o) => (
          <SelectItem key={o.value} value={o.value}>
            {o.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

const PHASES: MessagePhase[] = ['delivered', 'inFlight', 'pending', 'ambiguous', 'failed', 'canceled'];

/** Messages per phase from a `statusCounts` map (unknown statuses count as failed). */
export function phaseCounts(statusCounts: Record<string, number>) {
  const out: Record<MessagePhase, number> = { pending: 0, inFlight: 0, delivered: 0, failed: 0, ambiguous: 0, canceled: 0 };
  for (const [status, n] of Object.entries(statusCounts)) {
    out[messagePhase[status as MessageStatus] ?? 'failed'] += n;
  }
  return out;
}

/**
 * Stacked progress of a send request by phase, with an accessible summary.
 * The denominator is the number of messages (sum of `statusCounts`); `total`
 * (AdminMessageRequest.recipients) is used only before any message exists.
 */
export function RequestProgress({ statusCounts, total, showLegend }: { statusCounts: Record<string, number>; total: number; showLegend?: boolean }) {
  const counts = phaseCounts(statusCounts);
  const messages = Object.values(counts).reduce((a, b) => a + b, 0);
  const sum = Math.max(messages || total, 1);
  const done = counts.delivered + counts.failed + counts.canceled;
  const summary = PHASES.filter((p) => counts[p] > 0)
    .map((p) => `${messagePhaseLabel[p]} ${formatNumber(counts[p])}`)
    .join('، ');
  return (
    <div className="flex min-w-36 flex-col gap-1.5">
      <Tooltip>
        <TooltipTrigger asChild>
          <div
            role="meter"
            aria-label="پیشرفت درخواست"
            aria-valuemin={0}
            aria-valuemax={sum}
            aria-valuenow={done}
            aria-valuetext={summary || 'بدون پیام'}
            tabIndex={0}
            className="flex h-2 w-full overflow-hidden rounded-full bg-muted"
          >
            {PHASES.map((p) =>
              counts[p] > 0 ? <span key={p} className={cn('h-full', messagePhaseColor[p])} style={{ width: `${(counts[p] / sum) * 100}%` }} /> : null,
            )}
          </div>
        </TooltipTrigger>
        <TooltipContent>{summary || 'بدون پیام'}</TooltipContent>
      </Tooltip>
      {showLegend ? (
        <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
          {PHASES.map((p) => (
            <li key={p} className="flex items-center gap-1.5">
              <span aria-hidden className={cn('size-2 rounded-full', messagePhaseColor[p])} />
              {messagePhaseLabel[p]}: <span className="tabular-nums text-foreground">{formatNumber(counts[p])}</span>
            </li>
          ))}
        </ul>
      ) : (
        <span className="text-xs text-muted-foreground tabular-nums">
          {toPersianDigits(done)} از {toPersianDigits(sum)} به پایان رسیده
          {counts.ambiguous > 0 && <span className="text-warning"> · {toPersianDigits(counts.ambiguous)} نامشخص</span>}
        </span>
      )}
    </div>
  );
}

/** Tenant filter for lists; hidden for admins without tenants.read (they cannot search tenants). */
export function TenantFilter({ value, onChange }: { value: string; onChange: (id: string) => void }) {
  const { can } = useCan();
  if (!can('tenants.read')) return null;
  return (
    <div className="flex items-center gap-1 sm:w-72">
      <TenantPicker value={value || null} onChange={(id) => onChange(id ?? '')} placeholder="همه مشتریان" />
      {value && (
        <Button type="button" variant="ghost" size="icon-sm" aria-label="حذف فیلتر مشتری" onClick={() => onChange('')}>
          <XIcon />
        </Button>
      )}
    </div>
  );
}
