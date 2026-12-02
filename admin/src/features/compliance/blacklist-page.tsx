'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { keepPreviousData, useQueryClient } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { PlusIcon, SearchIcon, Trash2Icon } from 'lucide-react';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import { useId, useState } from 'react';
import { Controller, useForm } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';
import {
  getListBlacklistQueryKey,
  getListOptoutsQueryKey,
  useAddBlacklistEntry,
  useAddOptout,
  useListBlacklist,
  useListOptouts,
  useRemoveBlacklistEntry,
  useRemoveOptout,
} from '@/api/messaging/compliance/compliance';
import type { BlacklistEntry, Optout } from '@/api/messaging/model';
import { ConfirmDialog } from '@/components/common/dialogs';
import { Can, ErrorAlert, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, Phone } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { FormField } from '@/components/forms/form-field';
import { TenantName, TenantPicker } from '@/components/forms/tenant-picker';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group';
import { Spinner } from '@/components/ui/spinner';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Textarea } from '@/components/ui/textarea';
import { useCan } from '@/features/auth/session';
import { TenantFilter } from '@/features/messages/common';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useUrlFilters } from '@/hooks/use-url-filters';
import { applyFieldErrors } from '@/lib/errors';
import { formatMobile, normalizeMobile, toEnglishDigits } from '@/lib/format';
import { complianceSourceLabel } from '@/lib/labels-messaging';

const mobileField = z
  .string()
  .trim()
  .min(1, 'شماره را وارد کنید.')
  .refine((v) => normalizeMobile(v) !== null, 'شماره موبایل ایران نامعتبر است (مثلاً ۰۹۱۲۳۴۵۶۷۸۹).')
  .transform((v) => normalizeMobile(v)!);

/** Exact-number search box; filters only on a complete mobile number. */
function useMsisdnSearch(initial: string, onCommit: (v: string) => void) {
  const [text, setText] = useState(initial);
  const debounced = useDebouncedValue(toEnglishDigits(text.trim()));
  const msisdn = debounced ? normalizeMobile(debounced) : null;
  return {
    msisdn,
    invalid: debounced !== '' && !msisdn,
    input: (
      <InputGroup className="sm:max-w-60">
        <InputGroupInput
          aria-label="شماره موبایل"
          placeholder="جست‌وجوی دقیق شماره"
          dir="ltr"
          inputMode="tel"
          value={text}
          onChange={(e) => {
            setText(e.target.value);
            onCommit(toEnglishDigits(e.target.value.trim()));
          }}
        />
        <InputGroupAddon>
          <SearchIcon />
        </InputGroupAddon>
      </InputGroup>
    ),
  };
}

// ---------------------------------------------------------------- blacklist

const blacklistSchema = z.object({ msisdn: mobileField, reason: z.string().max(500, 'حداکثر ۵۰۰ حرف.') });
type BlacklistInput = z.input<typeof blacklistSchema>;
type BlacklistValues = z.output<typeof blacklistSchema>;

function AddBlacklistForm({ onDone }: { onDone: () => void }) {
  const queryClient = useQueryClient();
  const form = useForm<BlacklistInput, unknown, BlacklistValues>({ resolver: zodResolver(blacklistSchema), defaultValues: { msisdn: '', reason: '' } });
  const add = useAddBlacklistEntry({ mutation: { meta: { inlineErrors: true } } });
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const p = useId();
  const e = form.formState.errors;
  return (
    <form
      noValidate
      className="flex flex-col gap-4"
      onSubmit={form.handleSubmit((v) =>
        add.mutate(
          { data: { msisdn: v.msisdn, ...(v.reason.trim() ? { reason: v.reason.trim() } : {}) } },
          {
            onSuccess: (entry) => {
              void queryClient.invalidateQueries({ queryKey: getListBlacklistQueryKey() });
              toast.success(`شماره ${formatMobile(entry.msisdn)} به لیست سیاه اضافه شد.`);
              onDone();
            },
            onError: (err) => setUnmatched(applyFieldErrors(err, form.setError, { fields: ['msisdn', 'reason'] })),
          },
        ),
      )}
    >
      <FormField label="شماره موبایل" htmlFor={`${p}-msisdn`} error={e.msisdn} required description="هر قالب رایج پذیرفته می‌شود: ۰۹۱۲…، ‎+98912…">
        <Input id={`${p}-msisdn`} dir="ltr" inputMode="tel" aria-invalid={!!e.msisdn} {...form.register('msisdn')} />
      </FormField>
      <FormField label="دلیل" htmlFor={`${p}-reason`} error={e.reason} description="مثلاً شکایت مشترک یا اعلام اپراتور.">
        <Textarea id={`${p}-reason`} rows={2} aria-invalid={!!e.reason} {...form.register('reason')} />
      </FormField>
      {add.error ? <ErrorAlert error={add.error} extraErrors={unmatched} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" disabled={add.isPending}>
          {add.isPending && <Spinner />}
          افزودن به لیست سیاه
        </Button>
      </DialogFooter>
    </form>
  );
}

function BlacklistTab() {
  const { can } = useCan();
  const queryClient = useQueryClient();
  const filters = useUrlFilters(['msisdn'] as const);
  const search = useMsisdnSearch(filters.get('msisdn'), (v) => filters.set({ msisdn: v }));
  const pager = useCursorPagination(search.msisdn ?? '');
  const q = useListBlacklist(
    { ...(search.msisdn ? { msisdn: search.msisdn } : {}), cursor: pager.cursor, limit: 50 },
    { query: { placeholderData: keepPreviousData } },
  );
  const remove = useRemoveBlacklistEntry({ mutation: { meta: { inlineErrors: true } } });
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<BlacklistEntry | null>(null);

  const columns: ColumnDef<BlacklistEntry>[] = [
    { header: 'شماره', cell: ({ row: { original: b } }) => <Phone value={b.msisdn} className="font-medium" /> },
    {
      header: 'دلیل',
      cell: ({ row: { original: b } }) => <span dir="auto">{b.reason ?? <span className="text-muted-foreground">—</span>}</span>,
      meta: { className: 'hidden md:table-cell' },
    },
    { header: 'منبع', cell: ({ row: { original: b } }) => complianceSourceLabel[b.source] ?? b.source, meta: { className: 'hidden sm:table-cell' } },
    { header: 'تاریخ', cell: ({ row: { original: b } }) => <DateTime value={b.createdAt} /> },
    ...(can('moderation.review')
      ? [
          {
            id: 'actions',
            header: () => <span className="sr-only">عملیات</span>,
            cell: ({ row: { original: b } }) => (
              <Button variant="ghost" size="icon-sm" aria-label={`حذف ${formatMobile(b.msisdn)} از لیست سیاه`} onClick={() => setRemoving(b)}>
                <Trash2Icon />
              </Button>
            ),
            meta: { className: 'text-end' },
          } satisfies ColumnDef<BlacklistEntry>,
        ]
      : []),
  ];

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div role="search" aria-label="جست‌وجوی لیست سیاه">
          {search.input}
        </div>
        <Can permission="moderation.review">
          <Button onClick={() => setAdding(true)}>
            <PlusIcon /> افزودن شماره
          </Button>
        </Can>
      </div>
      {search.invalid && (
        <p role="alert" className="text-sm text-destructive">
          شماره موبایل ایران را کامل وارد کنید.
        </p>
      )}
      <DataTable
        caption="لیست سیاه سراسری"
        columns={columns}
        data={q.data?.items}
        isLoading={q.isPending}
        error={q.error}
        onRetry={() => void q.refetch()}
        getRowId={(b) => b.msisdn}
        emptyTitle={search.msisdn ? 'این شماره در لیست سیاه نیست' : 'لیست سیاه خالی است'}
        footer={
          <CursorPager
            page={pager.page}
            hasPrev={pager.hasPrev}
            nextCursor={q.data?.nextCursor}
            onPrev={pager.prev}
            onNext={pager.next}
            isFetching={q.isFetching}
          />
        }
      />
      <Dialog open={adding} onOpenChange={setAdding}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>افزودن به لیست سیاه</DialogTitle>
            <DialogDescription>به شماره‌های لیست سیاه هیچ پیامکی جز رمز یک‌بارمصرف فرستاده نمی‌شود، از طرف هیچ مشتری‌ای.</DialogDescription>
          </DialogHeader>
          {adding && <AddBlacklistForm onDone={() => setAdding(false)} />}
        </DialogContent>
      </Dialog>
      <ConfirmDialog
        open={!!removing}
        onOpenChange={(o) => {
          if (!o) {
            setRemoving(null);
            remove.reset();
          }
        }}
        title="حذف از لیست سیاه"
        description={removing ? `ارسال به ${formatMobile(removing.msisdn)} دوباره مجاز می‌شود.` : undefined}
        confirmLabel="حذف"
        destructive
        pending={remove.isPending}
        error={remove.error}
        onConfirm={() =>
          removing &&
          remove.mutate(
            { msisdn: removing.msisdn },
            {
              onSuccess: () => {
                void queryClient.invalidateQueries({ queryKey: getListBlacklistQueryKey() });
                toast.success('شماره از لیست سیاه حذف شد.');
                setRemoving(null);
              },
            },
          )
        }
      />
    </div>
  );
}

// ---------------------------------------------------------------- opt-outs

const optoutSchema = z.object({ tenantId: z.string().min(1, 'مشتری را انتخاب کنید.'), msisdn: mobileField });
type OptoutInput = z.input<typeof optoutSchema>;
type OptoutValues = z.output<typeof optoutSchema>;

function AddOptoutForm({ onDone, tenantId }: { onDone: () => void; tenantId?: string }) {
  const queryClient = useQueryClient();
  const form = useForm<OptoutInput, unknown, OptoutValues>({ resolver: zodResolver(optoutSchema), defaultValues: { tenantId: tenantId ?? '', msisdn: '' } });
  const add = useAddOptout({ mutation: { meta: { inlineErrors: true } } });
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const p = useId();
  const e = form.formState.errors;
  return (
    <form
      noValidate
      className="flex flex-col gap-4"
      onSubmit={form.handleSubmit((v) =>
        add.mutate(
          { data: { tenantId: v.tenantId, msisdn: v.msisdn } },
          {
            onSuccess: (o) => {
              void queryClient.invalidateQueries({ queryKey: getListOptoutsQueryKey() });
              toast.success(`شماره ${formatMobile(o.msisdn)} از تبلیغات این مشتری خارج شد.`);
              onDone();
            },
            onError: (err) => setUnmatched(applyFieldErrors(err, form.setError, { fields: ['tenantId', 'msisdn'] })),
          },
        ),
      )}
    >
      <Controller
        control={form.control}
        name="tenantId"
        render={({ field }) => (
          <FormField label="مشتری" htmlFor={`${p}-tenant`} error={e.tenantId} required>
            <TenantPicker id={`${p}-tenant`} value={field.value} onChange={(v) => field.onChange(v ?? '')} invalid={!!e.tenantId} />
          </FormField>
        )}
      />
      <FormField label="شماره موبایل" htmlFor={`${p}-msisdn`} error={e.msisdn} required>
        <Input id={`${p}-msisdn`} dir="ltr" inputMode="tel" aria-invalid={!!e.msisdn} {...form.register('msisdn')} />
      </FormField>
      {add.error ? <ErrorAlert error={add.error} extraErrors={unmatched} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" disabled={add.isPending}>
          {add.isPending && <Spinner />}
          ثبت انصراف
        </Button>
      </DialogFooter>
    </form>
  );
}

function OptoutsTab() {
  const { can } = useCan();
  const queryClient = useQueryClient();
  const filters = useUrlFilters(['msisdn', 'tenantId'] as const);
  const search = useMsisdnSearch(filters.get('msisdn'), (v) => filters.set({ msisdn: v }));
  const tenantId = filters.get('tenantId');
  const pager = useCursorPagination(`${search.msisdn}|${tenantId}`);
  const q = useListOptouts(
    { ...(search.msisdn ? { msisdn: search.msisdn } : {}), ...(tenantId ? { tenantId } : {}), cursor: pager.cursor, limit: 50 },
    { query: { placeholderData: keepPreviousData } },
  );
  const remove = useRemoveOptout({ mutation: { meta: { inlineErrors: true } } });
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<Optout | null>(null);

  const columns: ColumnDef<Optout>[] = [
    { header: 'شماره', cell: ({ row: { original: o } }) => <Phone value={o.msisdn} className="font-medium" /> },
    { header: 'مشتری', cell: ({ row: { original: o } }) => <TenantName id={o.tenantId} /> },
    { header: 'منبع', cell: ({ row: { original: o } }) => complianceSourceLabel[o.source] ?? o.source, meta: { className: 'hidden sm:table-cell' } },
    { header: 'تاریخ', cell: ({ row: { original: o } }) => <DateTime value={o.createdAt} />, meta: { className: 'hidden sm:table-cell' } },
    ...(can('moderation.review')
      ? [
          {
            id: 'actions',
            header: () => <span className="sr-only">عملیات</span>,
            cell: ({ row: { original: o } }) => (
              <Button variant="ghost" size="icon-sm" aria-label={`حذف انصراف ${formatMobile(o.msisdn)}`} onClick={() => setRemoving(o)}>
                <Trash2Icon />
              </Button>
            ),
            meta: { className: 'text-end' },
          } satisfies ColumnDef<Optout>,
        ]
      : []),
  ];

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center sm:justify-between">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center" role="search" aria-label="جست‌وجوی انصراف‌ها">
          {search.input}
          <TenantFilter value={tenantId} onChange={(v) => filters.set({ tenantId: v })} />
        </div>
        <Can permission="moderation.review">
          <Button onClick={() => setAdding(true)}>
            <PlusIcon /> ثبت انصراف
          </Button>
        </Can>
      </div>
      {search.invalid && (
        <p role="alert" className="text-sm text-destructive">
          شماره موبایل ایران را کامل وارد کنید.
        </p>
      )}
      <DataTable
        caption="انصراف از تبلیغات (لغو۱۱)"
        columns={columns}
        data={q.data?.items}
        isLoading={q.isPending}
        error={q.error}
        onRetry={() => void q.refetch()}
        getRowId={(o) => `${o.tenantId}:${o.msisdn}`}
        emptyTitle="انصرافی پیدا نشد"
        footer={
          <CursorPager
            page={pager.page}
            hasPrev={pager.hasPrev}
            nextCursor={q.data?.nextCursor}
            onPrev={pager.prev}
            onNext={pager.next}
            isFetching={q.isFetching}
          />
        }
      />
      <Dialog open={adding} onOpenChange={setAdding}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>ثبت انصراف از تبلیغات</DialogTitle>
            <DialogDescription>شماره دیگر پیامک تبلیغاتی این مشتری را دریافت نمی‌کند؛ پیام‌های خدماتی و رمز یک‌بارمصرف ادامه دارند.</DialogDescription>
          </DialogHeader>
          {adding && <AddOptoutForm onDone={() => setAdding(false)} tenantId={tenantId || undefined} />}
        </DialogContent>
      </Dialog>
      <ConfirmDialog
        open={!!removing}
        onOpenChange={(o) => {
          if (!o) {
            setRemoving(null);
            remove.reset();
          }
        }}
        title="حذف انصراف"
        description={removing ? `ارسال تبلیغاتی این مشتری به ${formatMobile(removing.msisdn)} دوباره مجاز می‌شود.` : undefined}
        confirmLabel="حذف"
        destructive
        pending={remove.isPending}
        error={remove.error}
        onConfirm={() =>
          removing &&
          remove.mutate(
            { tenantId: removing.tenantId, msisdn: removing.msisdn },
            {
              onSuccess: () => {
                void queryClient.invalidateQueries({ queryKey: getListOptoutsQueryKey() });
                toast.success('انصراف حذف شد.');
                setRemoving(null);
              },
            },
          )
        }
      />
    </div>
  );
}

const TABS = ['blacklist', 'optouts'] as const;
type Tab = (typeof TABS)[number];

export function BlacklistPage() {
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const requested = params.get('tab') as Tab | null;
  const tab: Tab = requested && TABS.includes(requested) ? requested : 'blacklist';
  return (
    <RequirePermission permission="messages.read">
      <PageHeader
        title="لیست سیاه و انصراف‌ها"
        description="لیست سیاه سراسری همه ارسال‌ها (جز رمز یک‌بارمصرف) را متوقف می‌کند؛ انصراف (لغو۱۱) فقط تبلیغات یک مشتری را."
      />
      <Tabs value={tab} onValueChange={(v) => router.replace(`${pathname}?tab=${v}`, { scroll: false })} className="gap-4">
        <TabsList>
          <TabsTrigger value="blacklist">لیست سیاه سراسری</TabsTrigger>
          <TabsTrigger value="optouts">انصراف از تبلیغات (لغو۱۱)</TabsTrigger>
        </TabsList>
        <TabsContent value="blacklist">{tab === 'blacklist' && <BlacklistTab />}</TabsContent>
        <TabsContent value="optouts">{tab === 'optouts' && <OptoutsTab />}</TabsContent>
      </Tabs>
    </RequirePermission>
  );
}
