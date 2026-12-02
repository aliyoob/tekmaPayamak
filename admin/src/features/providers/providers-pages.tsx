'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { keepPreviousData, useQueryClient } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { ActivityIcon, CalendarClockIcon, KeyRoundIcon, PencilIcon, PlusIcon, PowerIcon, RefreshCwIcon, SendIcon, ServerCogIcon } from 'lucide-react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useId, useState, type ReactNode } from 'react';
import { Controller, useForm } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';
import { getListProviderCostVersionsQueryKey, useCreateProviderCostVersion, useListProviderCostVersions } from '@/api/core/price-lists/price-lists';
import {
  getGetProviderAccountQueryKey,
  getListProviderAccountsQueryKey,
  useCheckProviderAccount,
  useGetProviderAccount,
  useListProviderAccounts,
  useListProviderBalanceSnapshots,
  useListProviderKinds,
  useSetProviderAccountSecret,
  useTestSendProviderAccount,
  useUpdateProviderAccount,
} from '@/api/core/provider-accounts/provider-accounts';
import { useGetSettings } from '@/api/core/settings/settings';
import type { ProviderAccount, ProviderCheck, ProviderConfig, ProviderTestSendResult } from '@/api/core/model';
import { Can, ErrorAlert, QueryError, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, DetailGrid, DetailItem, Mono, Money, Num, StatusBadge } from '@/components/common/values';
import { DataTable } from '@/components/data-table/data-table';
import { FormField } from '@/components/forms/form-field';
import { JalaliDateTimePicker } from '@/components/forms/jalali-date-picker';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Skeleton } from '@/components/ui/skeleton';
import { Spinner } from '@/components/ui/spinner';
import { Textarea } from '@/components/ui/textarea';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useCan } from '@/features/auth/session';
import { SyncLinesForm } from '@/features/lines/line-dialogs';
import { LinesTable } from '@/features/lines/lines-table';
import { fromCostItems, itemRowsSchema, newRow, PriceItemsEditor, PriceItemsView, toCostItems } from '@/features/pricing/price-items-editor';
import { formatMobile, formatNumber, formatToman, normalizeMobile, toPersianDigits } from '@/lib/format';
import {
  circuitStateLabel,
  circuitStateTone,
  messageStatusLabel,
  providerAccountStatusLabel,
  providerErrorClassLabel,
  providerErrorScopeLabel,
  providerKindLabel,
  smppBindTypeLabel,
  smppConcatModeLabel,
} from '@/lib/labels';
import { ProviderAccountForm } from './provider-form';
import { SmppBindsCard } from './smpp-binds';
import { OFFICIAL_PISHGAM_URL, secretLabel } from './provider-config';

function useGatewayOnly(kind: ProviderAccount['kind'] | undefined) {
  const kinds = useListProviderKinds({ query: { staleTime: 5 * 60_000 } });
  return kinds.data?.items.find((k) => k.kind === kind)?.placement === 'gateway';
}

function CircuitBadge({ a }: { a: ProviderAccount }) {
  if (a.status === 'disabled') return <StatusBadge tone="neutral">{providerAccountStatusLabel.disabled}</StatusBadge>;
  const c = a.circuit ?? 'closed';
  return <StatusBadge tone={circuitStateTone[c]}>{circuitStateLabel[c]}</StatusBadge>;
}

function LastCheck({ a }: { a: ProviderAccount }) {
  if (!a.lastCheck) return <span className="text-muted-foreground">بررسی نشده</span>;
  return (
    <div className="flex flex-col gap-0.5">
      <span className={a.lastCheck.ok ? 'text-success' : 'text-destructive'}>{a.lastCheck.ok ? 'موفق' : (a.lastCheck.error ?? 'ناموفق')}</span>
      <span className="text-xs text-muted-foreground">
        <DateTime value={a.lastCheck.checkedAt} relative />
        {a.lastCheck.egressIp && (
          <>
            {' '}
            · IP خروجی <Mono className="whitespace-nowrap">{a.lastCheck.egressIp}</Mono>
          </>
        )}
      </span>
    </div>
  );
}

export function ProvidersPage() {
  const q = useListProviderAccounts();
  const columns: ColumnDef<ProviderAccount>[] = [
    {
      header: 'حساب',
      cell: ({ row: { original: a } }) => (
        <div className="flex flex-col">
          <Link href={`/providers/${a.id}`} className="font-medium text-primary hover:underline">
            {a.name}
          </Link>
          <span className="text-xs text-muted-foreground">{providerKindLabel[a.kind]}</span>
        </div>
      ),
    },
    { header: 'وضعیت', cell: ({ row }) => <CircuitBadge a={row.original} /> },
    { header: 'آخرین آزمون', cell: ({ row }) => <LastCheck a={row.original} />, meta: { className: 'hidden md:table-cell' } },
    {
      header: 'اعتبار',
      cell: ({ row: { original: a } }) => (
        <div className="flex flex-col">
          <Money rial={a.lastBalance} />
          {a.lastBalanceAt && <DateTime value={a.lastBalanceAt} relative className="text-xs text-muted-foreground" />}
        </div>
      ),
      meta: { className: 'hidden sm:table-cell' },
    },
    {
      header: 'رمز',
      cell: ({ row }) => (row.original.hasSecret ? <Badge variant="secondary">ثبت‌شده</Badge> : <Badge variant="outline">ندارد</Badge>),
      meta: { className: 'hidden lg:table-cell' },
    },
  ];
  return (
    <RequirePermission permission="providers.read">
      <PageHeader
        title="ارائه‌دهنده‌ها"
        description="حساب‌های بالادستی ارسال (پیشگام رایان، SMPP و شبیه‌ساز)، سلامت و اعتبار."
        actions={
          <Can permission="providers.manage">
            <Button asChild>
              <Link href="/providers/new">
                <PlusIcon /> حساب جدید
              </Link>
            </Button>
          </Can>
        }
      />
      <DataTable
        caption="حساب‌های ارائه‌دهنده"
        columns={columns}
        data={q.data?.items}
        isLoading={q.isPending}
        error={q.error}
        onRetry={() => void q.refetch()}
        getRowId={(a) => a.id}
        emptyTitle="حسابی تعریف نشده است"
      />
    </RequirePermission>
  );
}

export function NewProviderPage() {
  const router = useRouter();
  return (
    <RequirePermission permission="providers.manage">
      <PageHeader breadcrumbs={[{ label: 'ارائه‌دهنده‌ها', href: '/providers' }, { label: 'حساب جدید' }]} title="حساب ارائه‌دهنده جدید" />
      <Card>
        <CardContent>
          <ProviderAccountForm onDone={(a) => router.push(a ? `/providers/${a.id}` : '/providers')} />
        </CardContent>
      </Card>
    </RequirePermission>
  );
}

// --------------------------------------------------------------- detail

function configRows(c: ProviderConfig): [string, ReactNode][] {
  switch (c.kind) {
    case 'pishgamrayan_ws':
    case 'pishgamrayan_smart':
      return [
        ['نشانی وب‌سرویس', <Mono key="u">{c.baseUrl || `${OFFICIAL_PISHGAM_URL} (رسمی)`}</Mono>],
        ['مهلت درخواست', `${toPersianDigits(c.timeoutSeconds ?? 30)} ثانیه`],
      ];
    case 'smpp':
      return [
        ['میزبان و پورت', <Mono key="h">{`${c.host}:${c.port ?? 2775}`}</Mono>],
        ['system_id / system_type', <Mono key="s">{`${c.systemId} / ${c.systemType || '—'}`}</Mono>],
        ['نوع و تعداد bind', `${smppBindTypeLabel[c.bindType ?? 'trx']} × ${toPersianDigits(c.binds ?? 1)}`],
        ['TPS و پنجره', `${formatNumber(c.tps ?? 50)} / ${formatNumber(c.windowSize ?? 10)}`],
        ['enquire_link', `${toPersianDigits(c.enquireLinkSeconds ?? 30)} ثانیه`],
        ['TON/NPI مبدأ و مقصد', <Mono key="t">{`${c.sourceTon ?? 0}/${c.sourceNpi ?? 0} → ${c.destTon ?? 1}/${c.destNpi ?? 1}`}</Mono>],
        ['پیام چندبخشی', smppConcatModeLabel[c.concatMode ?? 'udh8']],
        ['یادداشت IP خروجی', c.egressNote || '—'],
      ];
    case 'fake':
      return [
        ['تحویل خودکار', c.autoDeliver ? `بله، پس از ${c.autoDeliverAfter || '0s'}` : 'خیر'],
        [
          'گیرنده‌های ردشونده',
          Object.keys(c.reject ?? {}).length
            ? Object.entries(c.reject ?? {})
                .map(([m, s]) => `${formatMobile(m)}: ${s}`)
                .join('، ')
            : '—',
        ],
        ['سقف گیرنده / بخش', `${formatNumber(c.maxRecipientsPerCall ?? 100)} / ${formatNumber(c.maxTotalParts ?? 100)}`],
      ];
  }
}

function CheckResult({ r }: { r: ProviderCheck }) {
  return (
    <div className="flex flex-col gap-3" aria-live="polite">
      <StatusBadge tone={r.ok ? 'success' : 'danger'}>{r.ok ? 'اتصال و احراز هویت موفق' : 'ناموفق'}</StatusBadge>
      <DetailGrid className="lg:grid-cols-2">
        <DetailItem label="IP خروجی ما از دید ارائه‌دهنده">{r.egressIp ? <Mono className="text-base">{r.egressIp}</Mono> : 'گزارش نمی‌شود'}</DetailItem>
        <DetailItem label="زمان پاسخ">{toPersianDigits(r.latencyMs)} میلی‌ثانیه</DetailItem>
        <DetailItem label="اعتبار">{r.balance === null || r.balance === undefined ? 'پشتیبانی نمی‌شود' : formatToman(r.balance)}</DetailItem>
        {(r.error || r.errorCode) && (
          <DetailItem label="خطا">
            {r.error} {r.errorCode && <Mono>({r.errorCode})</Mono>}
          </DetailItem>
        )}
      </DetailGrid>
      {r.egressIp && !r.ok && <p className="text-sm text-muted-foreground">اگر خطا مربوط به IP است، همین IP را با IP ثبت‌شده نزد ارائه‌دهنده مقایسه کنید.</p>}
      {r.lines && r.lines.length > 0 && (
        <div>
          <p className="mb-1 text-xs text-muted-foreground">خطوط ثبت‌شده نزد ارائه‌دهنده:</p>
          <ul className="flex flex-wrap gap-1.5">
            {r.lines.map((l) => (
              <li key={l.number} className="rounded bg-muted px-1.5 py-0.5">
                <Mono>{l.number}</Mono>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}

const testSendSchema = z.object({
  recipient: z.string().refine((v) => normalizeMobile(v) !== null, 'شماره موبایل معتبر نیست.'),
  sender: z.string(),
  body: z.string().trim().min(1, 'متن پیام را بنویسید.').max(1000),
});
type TestSendValues = z.infer<typeof testSendSchema>;

function TestSendForm({ account, onDone }: { account: ProviderAccount; onDone: () => void }) {
  const { can } = useCan();
  const settings = useGetSettings({ query: { enabled: can('settings.read') } });
  const send = useTestSendProviderAccount({ mutation: { meta: { inlineErrors: true } } });
  const [result, setResult] = useState<ProviderTestSendResult | null>(null);
  const form = useForm<TestSendValues>({ resolver: zodResolver(testSendSchema), defaultValues: { recipient: '', sender: '', body: 'پیام آزمایشی تکما' } });
  const p = useId();
  const e = form.formState.errors;
  const team = settings.data?.alertMobiles ?? [];

  return (
    <form
      noValidate
      className="flex flex-col gap-4"
      onSubmit={form.handleSubmit((v) =>
        send.mutate(
          {
            providerAccountId: account.id,
            data: { recipient: normalizeMobile(v.recipient)!, body: v.body, ...(v.sender.trim() ? { sender: v.sender.trim() } : {}) },
          },
          { onSuccess: setResult },
        ),
      )}
    >
      <Controller
        control={form.control}
        name="recipient"
        render={({ field }) => (
          <FormField label="گیرنده (شماره تیم)" htmlFor={`${p}-r`} error={e.recipient} required description="فقط موبایل‌های هشدار تنظیمات مجازند.">
            {team.length > 0 ? (
              <Select value={field.value} onValueChange={field.onChange}>
                <SelectTrigger id={`${p}-r`} className="w-full" aria-invalid={!!e.recipient}>
                  <SelectValue placeholder="انتخاب کنید" />
                </SelectTrigger>
                <SelectContent>
                  {team.map((m) => (
                    <SelectItem key={m} value={m}>
                      <span dir="ltr">{formatMobile(m)}</span>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : (
              <Input id={`${p}-r`} dir="ltr" inputMode="tel" aria-invalid={!!e.recipient} value={field.value} onChange={field.onChange} />
            )}
          </FormField>
        )}
      />
      <FormField label="خط فرستنده" htmlFor={`${p}-s`} description="خالی = نخستین خط فعال متصل به این حساب">
        <Input id={`${p}-s`} dir="ltr" inputMode="numeric" {...form.register('sender')} />
      </FormField>
      <FormField label="متن" htmlFor={`${p}-b`} error={e.body} required>
        <Textarea id={`${p}-b`} rows={3} maxLength={1000} aria-invalid={!!e.body} {...form.register('body')} />
      </FormField>
      {send.error ? <ErrorAlert error={send.error} /> : null}
      {result && (
        <div className="flex flex-col gap-2 rounded-lg border p-3 text-sm" aria-live="polite">
          <StatusBadge tone={result.accepted ? 'success' : 'danger'}>
            {result.accepted ? 'ارائه‌دهنده پیام را پذیرفت' : 'پذیرفته نشد'}
            {result.status && ` — ${messageStatusLabel[result.status]}`}
          </StatusBadge>
          <DetailGrid className="lg:grid-cols-2">
            <DetailItem label="خط فرستنده">
              <Mono>{result.sender ?? '—'}</Mono>
            </DetailItem>
            <DetailItem label="زمان پاسخ">{toPersianDigits(result.latencyMs)} میلی‌ثانیه</DetailItem>
            {result.providerRef && (
              <DetailItem label="شناسه ارائه‌دهنده">
                <Mono>{result.providerRef}</Mono>
              </DetailItem>
            )}
            {result.rawCode && (
              <DetailItem label="کد خام">
                <Mono>{result.rawCode}</Mono>
              </DetailItem>
            )}
            {result.errorClass && <DetailItem label="نوع خطا">{providerErrorClassLabel[result.errorClass]}</DetailItem>}
            {result.errorScope && <DetailItem label="دامنه خطا">{providerErrorScopeLabel[result.errorScope]}</DetailItem>}
            {(result.error || result.errorCode) && (
              <DetailItem label="خطا">
                {result.error} {result.errorCode && <Mono>({result.errorCode})</Mono>}
              </DetailItem>
            )}
          </DetailGrid>
          <p className="text-xs text-muted-foreground">تحویل را روی گوشی گیرنده تأیید کنید؛ این ارسال در گزارش پیام‌ها ثبت نمی‌شود.</p>
        </div>
      )}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          بستن
        </Button>
        <Button type="submit" disabled={send.isPending}>
          {send.isPending ? <Spinner /> : <SendIcon />}
          ارسال آزمایشی
        </Button>
      </DialogFooter>
    </form>
  );
}

function SecretForm({ account, onDone }: { account: ProviderAccount; onDone: () => void }) {
  const queryClient = useQueryClient();
  const [secret, setSecret] = useState('');
  const set = useSetProviderAccountSecret({ mutation: { meta: { inlineErrors: true } } });
  const p = useId();
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        if (!secret) return;
        set.mutate(
          { providerAccountId: account.id, data: { secret } },
          {
            onSuccess: () => {
              void queryClient.invalidateQueries({ queryKey: getGetProviderAccountQueryKey(account.id) });
              toast.success('رمز ذخیره شد؛ آداپتور با پیکربندی تازه بازسازی می‌شود.');
              onDone();
            },
          },
        );
      }}
    >
      <FormField label={secretLabel[account.kind]} htmlFor={p} description="فقط‌نوشتنی؛ برای همان نشانی/میزبان ذخیره‌شده فعلی استفاده می‌شود.">
        <Input id={p} type="password" dir="ltr" autoComplete="new-password" value={secret} onChange={(e) => setSecret(e.target.value)} />
      </FormField>
      {set.error ? <ErrorAlert error={set.error} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" disabled={!secret || set.isPending}>
          {set.isPending && <Spinner />}
          ذخیره رمز
        </Button>
      </DialogFooter>
    </form>
  );
}

/** Minimal accessible area chart of balance snapshots (newest first from the API). */
function BalanceChart({ accountId }: { accountId: string }) {
  const q = useListProviderBalanceSnapshots(accountId, { limit: 60 });
  if (q.isPending) return <Skeleton className="h-40 w-full" />;
  if (q.error) return <QueryError error={q.error} onRetry={() => void q.refetch()} />;
  const pts = [...(q.data?.items ?? [])].reverse();
  if (pts.length < 2) return <p className="text-sm text-muted-foreground">داده کافی برای نمودار نیست.</p>;
  const W = 600;
  const H = 140;
  const values = pts.map((s) => s.balance);
  const min = Math.min(...values);
  const max = Math.max(...values);
  const span = max - min || 1;
  // RTL: time flows right-to-left, newest point on the left.
  const x = (i: number) => W - (i / (pts.length - 1)) * W;
  const y = (v: number) => H - 8 - ((v - min) / span) * (H - 16);
  const line = pts.map((s, i) => `${i ? 'L' : 'M'}${x(i).toFixed(1)},${y(s.balance).toFixed(1)}`).join(' ');
  const last = pts[pts.length - 1]!;
  return (
    <figure className="flex flex-col gap-2">
      <svg
        viewBox={`0 0 ${W} ${H}`}
        className="h-40 w-full"
        role="img"
        aria-label={`نمودار اعتبار؛ کمینه ${formatToman(min)}، بیشینه ${formatToman(max)}، آخرین ${formatToman(last.balance)}`}
      >
        <path d={`${line} L${x(pts.length - 1)},${H} L${x(0)},${H} Z`} className="fill-primary/10" />
        <path d={line} className="fill-none stroke-primary" strokeWidth={2} vectorEffect="non-scaling-stroke" />
      </svg>
      <figcaption className="flex flex-wrap justify-between gap-2 text-xs text-muted-foreground">
        <span>
          از <DateTime value={pts[0]!.takenAt} dateOnly /> تا <DateTime value={last.takenAt} dateOnly />
        </span>
        <span>
          کمینه {formatToman(min)} · بیشینه {formatToman(max)}
        </span>
      </figcaption>
    </figure>
  );
}

const costSchema = z.object({
  effectiveFrom: z
    .string()
    .nullable()
    .refine((v) => !v || new Date(v).getTime() >= Date.now() - 60_000, 'تاریخ گذشته مجاز نیست.'),
  note: z.string().max(1000),
  rows: itemRowsSchema,
});
type CostInput = z.input<typeof costSchema>;
type CostValues = z.output<typeof costSchema>;

function CostVersionForm({ accountId, base, onDone }: { accountId: string; base?: { items: Parameters<typeof fromCostItems>[0] }; onDone: () => void }) {
  const queryClient = useQueryClient();
  const form = useForm<CostInput, unknown, CostValues>({
    resolver: zodResolver(costSchema),
    defaultValues: { effectiveFrom: null, note: '', rows: base ? fromCostItems(base.items) : [newRow()] },
  });
  const create = useCreateProviderCostVersion({ mutation: { meta: { inlineErrors: true } } });
  const p = useId();
  const e = form.formState.errors;
  return (
    <form
      noValidate
      className="flex flex-col gap-4"
      onSubmit={form.handleSubmit((v) =>
        create.mutate(
          {
            providerAccountId: accountId,
            data: {
              items: toCostItems(v.rows),
              ...(v.effectiveFrom ? { effectiveFrom: v.effectiveFrom } : {}),
              ...(v.note.trim() ? { note: v.note.trim() } : {}),
            },
          },
          {
            onSuccess: () => {
              void queryClient.invalidateQueries({ queryKey: getListProviderCostVersionsQueryKey(accountId) });
              toast.success('نسخه قیمت خرید ثبت شد.');
              onDone();
            },
          },
        ),
      )}
    >
      <Controller
        control={form.control}
        name="effectiveFrom"
        render={({ field }) => (
          <FormField label="شروع اعتبار" htmlFor={`${p}-ef`} error={e.effectiveFrom}>
            <JalaliDateTimePicker id={`${p}-ef`} value={field.value} onChange={field.onChange} fromToday placeholder="همین حالا" />
          </FormField>
        )}
      />
      <FormField label="یادداشت" htmlFor={`${p}-n`}>
        <Input id={`${p}-n`} {...form.register('note')} />
      </FormField>
      <PriceItemsEditor control={form.control} name="rows" errors={e.rows} unitLabel="قیمت خرید" />
      {create.error ? <ErrorAlert error={create.error} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" disabled={create.isPending}>
          {create.isPending && <Spinner />}
          ثبت نسخه
        </Button>
      </DialogFooter>
    </form>
  );
}

function CostVersions({ accountId }: { accountId: string }) {
  const [open, setOpen] = useState(false);
  const q = useListProviderCostVersions(accountId, { limit: 20 }, { query: { placeholderData: keepPreviousData } });
  const latest = q.data?.items[0];
  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">قیمت خرید از این حساب</CardTitle>
        <CardDescription>برای محاسبه هزینه و حاشیه سود؛ مانند تعرفه‌ها نسخه‌دار و تاریخ‌دار است.</CardDescription>
        <Can permission="pricelists.write">
          <CardAction>
            <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
              <CalendarClockIcon /> نسخه جدید
            </Button>
          </CardAction>
        </Can>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {q.isPending && <Skeleton className="h-24 w-full" />}
        {q.error ? <QueryError error={q.error} onRetry={() => void q.refetch()} /> : null}
        {q.data?.items.length === 0 && <p className="text-sm text-muted-foreground">هنوز قیمت خریدی ثبت نشده است.</p>}
        {q.data?.items.map((v) => (
          <div key={v.id} className="flex flex-col gap-2">
            <p className="text-sm">
              نسخه {toPersianDigits(v.version)} — از <DateTime value={v.effectiveFrom} />
              {v.note && <span className="text-muted-foreground"> — {v.note}</span>}
            </p>
            <PriceItemsView items={fromCostItems(v.items).map((r) => ({ ...r, unit: r.unit! }))} unitLabel="قیمت خرید" />
          </div>
        ))}
      </CardContent>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-4xl">
          <DialogHeader>
            <DialogTitle>نسخه جدید قیمت خرید</DialogTitle>
            <DialogDescription>با آخرین نسخه پر شده است.</DialogDescription>
          </DialogHeader>
          {open && <CostVersionForm accountId={accountId} base={latest} onDone={() => setOpen(false)} />}
        </DialogContent>
      </Dialog>
    </Card>
  );
}

type DialogKind = 'edit' | 'secret' | 'test' | 'sync' | null;

function GatewayAware({ gateway, children }: { gateway: boolean; children: ReactNode }) {
  if (!gateway) return <>{children}</>;
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span tabIndex={0}>{children}</span>
      </TooltipTrigger>
      <TooltipContent>این حساب فقط در درگاه SMPP ساخته می‌شود؛ وضعیت اتصال را در بخش «اتصال‌های SMPP» همین صفحه ببینید.</TooltipContent>
    </Tooltip>
  );
}

export function ProviderDetail({ accountId }: { accountId: string }) {
  const { can } = useCan();
  const queryClient = useQueryClient();
  const q = useGetProviderAccount(accountId);
  const gateway = useGatewayOnly(q.data?.kind);
  const check = useCheckProviderAccount({ mutation: { meta: { inlineErrors: true } } });
  const toggle = useUpdateProviderAccount({ mutation: {} });
  const [dialog, setDialog] = useState<DialogKind>(null);

  if (q.isPending) return <Skeleton className="h-96 w-full" />;
  if (q.error) return <QueryError error={q.error} onRetry={() => void q.refetch()} />;
  const a = q.data;
  const manage = can('providers.manage');

  return (
    <RequirePermission permission="providers.read">
      <PageHeader
        breadcrumbs={[{ label: 'ارائه‌دهنده‌ها', href: '/providers' }, { label: a.name }]}
        title={a.name}
        description={providerKindLabel[a.kind]}
        meta={
          <>
            <CircuitBadge a={a} />
            {a.circuitChangedAt && (
              <span className="text-xs text-muted-foreground">
                از <DateTime value={a.circuitChangedAt} relative />
              </span>
            )}
            {gateway && <Badge variant="outline">فقط درگاه SMPP</Badge>}
          </>
        }
        actions={
          manage && (
            <>
              <GatewayAware gateway={gateway}>
                <Button
                  variant="outline"
                  disabled={gateway || check.isPending}
                  onClick={() =>
                    check.mutate(
                      { providerAccountId: a.id },
                      {
                        onSuccess: () => {
                          void queryClient.invalidateQueries({ queryKey: getGetProviderAccountQueryKey(a.id) });
                          void queryClient.invalidateQueries({ queryKey: getListProviderAccountsQueryKey() });
                        },
                      },
                    )
                  }
                >
                  {check.isPending ? <Spinner /> : <ActivityIcon />} بررسی اتصال
                </Button>
              </GatewayAware>
              <GatewayAware gateway={gateway}>
                <Button variant="outline" disabled={gateway} onClick={() => setDialog('test')}>
                  <SendIcon /> ارسال آزمایشی
                </Button>
              </GatewayAware>
              <Button variant="outline" onClick={() => setDialog('secret')}>
                <KeyRoundIcon /> {a.hasSecret ? 'تعویض رمز' : 'ثبت رمز'}
              </Button>
              <Button variant="outline" onClick={() => setDialog('edit')}>
                <PencilIcon /> ویرایش
              </Button>
              <Button
                variant={a.status === 'active' ? 'destructive' : 'default'}
                disabled={toggle.isPending}
                onClick={() =>
                  toggle.mutate(
                    { providerAccountId: a.id, data: { status: a.status === 'active' ? 'disabled' : 'active' } },
                    {
                      onSuccess: (na) => {
                        queryClient.setQueryData(getGetProviderAccountQueryKey(na.id), na);
                        void queryClient.invalidateQueries({ queryKey: getListProviderAccountsQueryKey() });
                        toast.success(na.status === 'active' ? 'حساب فعال شد.' : 'حساب غیرفعال شد.');
                      },
                    },
                  )
                }
              >
                {toggle.isPending ? <Spinner /> : <PowerIcon />}
                {a.status === 'active' ? 'غیرفعال کردن' : 'فعال کردن'}
              </Button>
            </>
          )
        }
      />

      {(check.data || check.error) && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">نتیجه بررسی اتصال</CardTitle>
          </CardHeader>
          <CardContent>{check.error ? <ErrorAlert error={check.error} /> : check.data ? <CheckResult r={check.data} /> : null}</CardContent>
        </Card>
      )}

      <div className="grid gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <ServerCogIcon className="size-4" /> وضعیت
            </CardTitle>
          </CardHeader>
          <CardContent>
            <DetailGrid className="lg:grid-cols-2">
              <DetailItem label="وضعیت حساب">{providerAccountStatusLabel[a.status]}</DetailItem>
              <DetailItem label="رمز / توکن">{a.hasSecret ? 'ثبت شده (قابل مشاهده نیست)' : 'ثبت نشده'}</DetailItem>
              <DetailItem label="آخرین آزمون">
                <LastCheck a={a} />
              </DetailItem>
              <DetailItem label="اعتبار">
                <Money rial={a.lastBalance} /> {a.lastBalanceAt && <DateTime value={a.lastBalanceAt} relative className="text-xs text-muted-foreground" />}
              </DetailItem>
              <DetailItem label="حداکثر درخواست در ثانیه">{a.maxQps ? <Num value={a.maxQps} /> : 'پیش‌فرض'}</DetailItem>
              <DetailItem label="حداکثر هم‌زمانی">{a.maxConcurrency ? <Num value={a.maxConcurrency} /> : 'پیش‌فرض'}</DetailItem>
              <DetailItem label="آخرین تغییر پیکربندی">
                <DateTime value={a.configUpdatedAt} />
              </DetailItem>
              <DetailItem label="آخرین به‌روزرسانی">
                <DateTime value={a.updatedAt} relative />
              </DetailItem>
            </DetailGrid>
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle className="text-base">پیکربندی</CardTitle>
            <CardDescription>رمز بخشی از پیکربندی نیست و هرگز بازگردانده نمی‌شود.</CardDescription>
          </CardHeader>
          <CardContent>
            <DetailGrid className="lg:grid-cols-2">
              {configRows(a.config).map(([label, value]) => (
                <DetailItem key={label} label={label}>
                  {value}
                </DetailItem>
              ))}
            </DetailGrid>
          </CardContent>
        </Card>
      </div>

      {a.kind === 'smpp' && <SmppBindsCard accountId={a.id} accountActive={a.status === 'active'} />}

      {a.lastBalance !== null && a.lastBalance !== undefined && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">روند اعتبار</CardTitle>
          </CardHeader>
          <CardContent>
            <BalanceChart accountId={a.id} />
          </CardContent>
        </Card>
      )}

      {can('pricelists.read') && <CostVersions accountId={a.id} />}

      {can('lines.read') && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">خطوط متصل</CardTitle>
            <Can permission="lines.write">
              {!gateway && (
                <CardAction>
                  <Button size="sm" variant="outline" onClick={() => setDialog('sync')}>
                    <RefreshCwIcon /> همگام‌سازی خطوط
                  </Button>
                </CardAction>
              )}
            </Can>
          </CardHeader>
          <CardContent>
            <LinesTable fixedFilters={{ providerAccountId: a.id }} />
          </CardContent>
        </Card>
      )}

      <Dialog open={!!dialog} onOpenChange={(o) => !o && setDialog(null)}>
        <DialogContent className={dialog === 'edit' ? 'max-h-[90svh] overflow-y-auto sm:max-w-3xl' : 'sm:max-w-xl'}>
          <DialogHeader>
            <DialogTitle>
              {dialog === 'edit' && `ویرایش ${a.name}`}
              {dialog === 'secret' && (a.hasSecret ? 'تعویض رمز' : 'ثبت رمز')}
              {dialog === 'test' && 'ارسال آزمایشی'}
              {dialog === 'sync' && 'همگام‌سازی خطوط'}
            </DialogTitle>
            <DialogDescription>
              {dialog === 'edit' && 'تغییر پیکربندی، رمز یا وضعیت، آداپتور در حال اجرا را بازسازی می‌کند (برای SMPP یعنی bind دوباره).'}
              {dialog === 'secret' && 'مقدار فعلی بازنویسی می‌شود.'}
              {dialog === 'test' && 'مستقیم از این حساب، بدون مسیریابی و بدون کسر از کیف پول مشتری؛ روی حساب غیرفعال هم کار می‌کند.'}
              {dialog === 'sync' && 'فهرست خطوط این حساب از ارائه‌دهنده خوانده می‌شود.'}
            </DialogDescription>
          </DialogHeader>
          {dialog === 'edit' && <ProviderAccountForm account={a} onDone={() => setDialog(null)} />}
          {dialog === 'secret' && <SecretForm account={a} onDone={() => setDialog(null)} />}
          {dialog === 'test' && <TestSendForm account={a} onDone={() => setDialog(null)} />}
          {dialog === 'sync' && <SyncLinesForm initialAccountId={a.id} onDone={() => setDialog(null)} />}
        </DialogContent>
      </Dialog>
    </RequirePermission>
  );
}
