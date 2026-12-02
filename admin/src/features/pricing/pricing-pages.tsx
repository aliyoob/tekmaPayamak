'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { keepPreviousData, useQueryClient } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { CalendarClockIcon, PencilIcon, PlusIcon, StarIcon } from 'lucide-react';
import Link from 'next/link';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import { useId, useState } from 'react';
import { Controller, useForm } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';
import {
  getGetPriceListQueryKey,
  getListPriceListsQueryKey,
  getListPriceListVersionsQueryKey,
  getListTaxRatesQueryKey,
  useCreatePriceList,
  useCreatePriceListVersion,
  useCreateTaxRate,
  useGetPriceList,
  useListPriceLists,
  useListPriceListVersions,
  useListTaxRates,
  useUpdatePriceList,
} from '@/api/core/price-lists/price-lists';
import type { PriceListSummary, PriceListVersion, TaxRate } from '@/api/core/model';
import { Can, ErrorAlert, QueryError, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, Money, StatusBadge } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { FormField } from '@/components/forms/form-field';
import { JalaliDateTimePicker } from '@/components/forms/jalali-date-picker';
import { TomanInput } from '@/components/forms/inputs';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { FieldGroup } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Skeleton } from '@/components/ui/skeleton';
import { Spinner } from '@/components/ui/spinner';
import { Switch } from '@/components/ui/switch';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Textarea } from '@/components/ui/textarea';
import { AdminName } from '@/features/admins/admin-name';
import { useCan } from '@/features/auth/session';
import { applyFieldErrors } from '@/lib/errors';
import { formatPercentFromBasisPoints, parseLocalizedNumber, toPersianDigits } from '@/lib/format';
import { fromPriceItems, itemRowsSchema, newRow, PriceItemsEditor, PriceItemsView, toPriceItems } from './price-items-editor';

export function useCurrentTaxRate() {
  const { can } = useCan();
  const q = useListTaxRates({ limit: 50 }, { query: { enabled: can('pricelists.read'), staleTime: 5 * 60_000 } });
  return q.data?.items.find((r) => r.current);
}

/** effectiveFrom must not be in the past: allow a one-minute grace for "now". */
const effectiveFromSchema = z
  .string()
  .nullable()
  .refine((v) => !v || new Date(v).getTime() >= Date.now() - 60_000, 'تاریخ شروع اعتبار نمی‌تواند در گذشته باشد.');

// ----------------------------------------------------------- versions

const versionSchema = z.object({ effectiveFrom: effectiveFromSchema, note: z.string().max(1000), rows: itemRowsSchema });
type VersionInput = z.input<typeof versionSchema>;
type VersionValues = z.output<typeof versionSchema>;

function VersionForm({ priceListId, base, onDone }: { priceListId: string; base?: PriceListVersion; onDone: () => void }) {
  const queryClient = useQueryClient();
  const tax = useCurrentTaxRate();
  const form = useForm<VersionInput, unknown, VersionValues>({
    resolver: zodResolver(versionSchema),
    defaultValues: { effectiveFrom: null, note: '', rows: base ? fromPriceItems(base.items) : [newRow()] },
  });
  const create = useCreatePriceListVersion({ mutation: { meta: { inlineErrors: true } } });
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const p = useId();
  const e = form.formState.errors;

  return (
    <form
      noValidate
      className="flex flex-col gap-4"
      onSubmit={form.handleSubmit((v) =>
        create.mutate(
          {
            priceListId,
            data: {
              items: toPriceItems(v.rows),
              ...(v.effectiveFrom ? { effectiveFrom: v.effectiveFrom } : {}),
              ...(v.note.trim() ? { note: v.note.trim() } : {}),
            },
          },
          {
            onSuccess: (ver) => {
              void queryClient.invalidateQueries({ queryKey: getListPriceListVersionsQueryKey(priceListId) });
              void queryClient.invalidateQueries({ queryKey: getGetPriceListQueryKey(priceListId) });
              void queryClient.invalidateQueries({ queryKey: getListPriceListsQueryKey() });
              toast.success(`نسخه ${toPersianDigits(ver.version)} ثبت شد.`);
              onDone();
            },
            onError: (err) =>
              setUnmatched(
                applyFieldErrors(err, form.setError, {
                  fields: ['effectiveFrom', 'note', ...v.rows.map((_, i) => `rows.${i}.channel`)],
                  fieldMap: Object.fromEntries(v.rows.map((_, i) => [`items.${i}`, `rows.${i}.channel`])),
                }),
              ),
          },
        ),
      )}
    >
      <FieldGroup className="grid gap-4 sm:grid-cols-2">
        <Controller
          control={form.control}
          name="effectiveFrom"
          render={({ field }) => (
            <FormField
              label="شروع اعتبار"
              htmlFor={`${p}-ef`}
              error={e.effectiveFrom}
              description="خالی = همین حالا. نسخه‌ها تغییرناپذیرند؛ اشتباه را با نسخه تازه در همان زمان اصلاح کنید."
              className="sm:col-span-2"
            >
              <JalaliDateTimePicker
                id={`${p}-ef`}
                value={field.value}
                onChange={field.onChange}
                fromToday
                placeholder="همین حالا"
                invalid={!!e.effectiveFrom}
              />
            </FormField>
          )}
        />
        <FormField label="یادداشت" htmlFor={`${p}-note`} className="sm:col-span-2">
          <Input id={`${p}-note`} maxLength={1000} {...form.register('note')} />
        </FormField>
      </FieldGroup>
      <PriceItemsEditor control={form.control} name="rows" errors={e.rows} unitLabel="قیمت خالص" tax={tax} />
      {e.rows?.root?.message || e.rows?.message ? <p className="text-sm text-destructive">{e.rows?.root?.message ?? e.rows?.message}</p> : null}
      {create.error ? <ErrorAlert error={create.error} extraErrors={unmatched} /> : null}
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

const listSchema = z.object({
  name: z.string().trim().min(2, 'دست‌کم ۲ نویسه.').max(100),
  isDefault: z.boolean(),
  effectiveFrom: effectiveFromSchema,
  rows: itemRowsSchema,
});
type ListInput = z.input<typeof listSchema>;
type ListValues = z.output<typeof listSchema>;

function CreateListForm({ onDone }: { onDone: () => void }) {
  const router = useRouter();
  const queryClient = useQueryClient();
  const tax = useCurrentTaxRate();
  const form = useForm<ListInput, unknown, ListValues>({
    resolver: zodResolver(listSchema),
    defaultValues: { name: '', isDefault: false, effectiveFrom: null, rows: [newRow()] },
  });
  const create = useCreatePriceList({ mutation: { meta: { inlineErrors: true } } });
  const p = useId();
  const e = form.formState.errors;
  return (
    <form
      noValidate
      className="flex flex-col gap-4"
      onSubmit={form.handleSubmit((v) =>
        create.mutate(
          { data: { name: v.name, isDefault: v.isDefault, items: toPriceItems(v.rows), ...(v.effectiveFrom ? { effectiveFrom: v.effectiveFrom } : {}) } },
          {
            onSuccess: (l) => {
              void queryClient.invalidateQueries({ queryKey: getListPriceListsQueryKey() });
              toast.success(`تعرفه «${l.name}» ساخته شد.`);
              onDone();
              router.push(`/pricing/${l.id}`);
            },
          },
        ),
      )}
    >
      <FieldGroup className="grid gap-4 sm:grid-cols-2">
        <FormField label="نام تعرفه" htmlFor={`${p}-n`} error={e.name} required>
          <Input id={`${p}-n`} aria-invalid={!!e.name} {...form.register('name')} />
        </FormField>
        <Controller
          control={form.control}
          name="isDefault"
          render={({ field }) => (
            <FormField
              label="تعرفه پیش‌فرض"
              htmlFor={`${p}-d`}
              orientation="horizontal"
              className="rounded-lg border p-3"
              description="مشتریان بدون تعرفه اختصاصی"
            >
              <Switch id={`${p}-d`} checked={field.value} onCheckedChange={field.onChange} />
            </FormField>
          )}
        />
        <Controller
          control={form.control}
          name="effectiveFrom"
          render={({ field }) => (
            <FormField label="شروع اعتبار نسخه ۱" htmlFor={`${p}-ef`} error={e.effectiveFrom} className="sm:col-span-2">
              <JalaliDateTimePicker id={`${p}-ef`} value={field.value} onChange={field.onChange} fromToday placeholder="همین حالا" />
            </FormField>
          )}
        />
      </FieldGroup>
      <PriceItemsEditor control={form.control} name="rows" errors={e.rows} unitLabel="قیمت خالص" tax={tax} />
      {create.error ? <ErrorAlert error={create.error} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" disabled={create.isPending}>
          {create.isPending && <Spinner />}
          ایجاد تعرفه
        </Button>
      </DialogFooter>
    </form>
  );
}

// ------------------------------------------------------------ tax rates

const taxSchema = z.object({
  effectiveFrom: effectiveFromSchema,
  vatPercent: z.string().refine((v) => {
    const n = parseLocalizedNumber(v);
    return n !== null && n >= 0 && n <= 100 && Number.isInteger(Math.round(n * 100));
  }, 'درصدی بین ۰ تا ۱۰۰ وارد کنید.'),
  levyPerPart: z
    .number()
    .int()
    .min(0)
    .nullable()
    .refine((v) => v !== null, 'مبلغ عوارض را وارد کنید.'),
  note: z.string().max(1000),
});
type TaxInput = z.input<typeof taxSchema>;
type TaxValues = z.output<typeof taxSchema>;

function TaxRateForm({ onDone }: { onDone: () => void }) {
  const queryClient = useQueryClient();
  const form = useForm<TaxInput, unknown, TaxValues>({
    resolver: zodResolver(taxSchema),
    defaultValues: { effectiveFrom: null, vatPercent: '', levyPerPart: null, note: '' },
  });
  const create = useCreateTaxRate({ mutation: { meta: { inlineErrors: true } } });
  const p = useId();
  const e = form.formState.errors;
  return (
    <form
      noValidate
      className="flex flex-col gap-4"
      onSubmit={form.handleSubmit((v) =>
        create.mutate(
          {
            data: {
              vatBasisPoints: Math.round(parseLocalizedNumber(v.vatPercent)! * 100),
              levyPerPart: v.levyPerPart!,
              ...(v.effectiveFrom ? { effectiveFrom: v.effectiveFrom } : {}),
              ...(v.note.trim() ? { note: v.note.trim() } : {}),
            },
          },
          {
            onSuccess: () => {
              void queryClient.invalidateQueries({ queryKey: getListTaxRatesQueryKey() });
              toast.success('نرخ جدید ثبت شد.');
              onDone();
            },
          },
        ),
      )}
    >
      <FieldGroup className="grid gap-4 sm:grid-cols-2">
        <FormField label="مالیات بر ارزش افزوده (درصد)" htmlFor={`${p}-v`} error={e.vatPercent} required>
          <Input id={`${p}-v`} dir="ltr" inputMode="decimal" placeholder="10" aria-invalid={!!e.vatPercent} {...form.register('vatPercent')} />
        </FormField>
        <Controller
          control={form.control}
          name="levyPerPart"
          render={({ field }) => (
            <FormField label="عوارض هر بخش پیامک" htmlFor={`${p}-l`} error={e.levyPerPart} required>
              <TomanInput id={`${p}-l`} value={field.value} onChange={field.onChange} onBlur={field.onBlur} invalid={!!e.levyPerPart} />
            </FormField>
          )}
        />
        <Controller
          control={form.control}
          name="effectiveFrom"
          render={({ field }) => (
            <FormField label="شروع اعتبار" htmlFor={`${p}-ef`} error={e.effectiveFrom} className="sm:col-span-2">
              <JalaliDateTimePicker id={`${p}-ef`} value={field.value} onChange={field.onChange} fromToday placeholder="همین حالا" />
            </FormField>
          )}
        />
        <FormField label="مرجع / یادداشت" htmlFor={`${p}-n`} className="sm:col-span-2" description="مثلاً «قانون بودجه ۱۴۰۵»">
          <Textarea id={`${p}-n`} rows={2} {...form.register('note')} />
        </FormField>
      </FieldGroup>
      {create.error ? <ErrorAlert error={create.error} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" disabled={create.isPending}>
          {create.isPending && <Spinner />}
          ثبت نرخ
        </Button>
      </DialogFooter>
    </form>
  );
}

function TaxRatesSection() {
  const [open, setOpen] = useState(false);
  const pager = useCursorPagination('tax');
  const q = useListTaxRates({ cursor: pager.cursor, limit: 25 }, { query: { placeholderData: keepPreviousData } });
  const columns: ColumnDef<TaxRate>[] = [
    {
      header: 'شروع اعتبار',
      cell: ({ row: { original: r } }) => (
        <div className="flex items-center gap-2">
          <DateTime value={r.effectiveFrom} />
          {r.current && <StatusBadge tone="success">جاری</StatusBadge>}
          {new Date(r.effectiveFrom) > new Date() && <StatusBadge tone="info">زمان‌بندی‌شده</StatusBadge>}
        </div>
      ),
    },
    { header: 'مالیات بر ارزش افزوده', cell: ({ row }) => formatPercentFromBasisPoints(row.original.vatBasisPoints) },
    { header: 'عوارض هر بخش', cell: ({ row }) => <Money rial={row.original.levyPerPart} /> },
    { header: 'یادداشت', cell: ({ row }) => row.original.note ?? '—', meta: { className: 'hidden md:table-cell' } },
    { header: 'ثبت', cell: ({ row }) => <AdminName id={row.original.createdBy} />, meta: { className: 'hidden lg:table-cell' } },
  ];
  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">مالیات و عوارض قانونی</CardTitle>
        <CardDescription>برای همه تعرفه‌ها؛ نرخِ در اعتبار در لحظه قیمت‌گذاری پیام اعمال می‌شود.</CardDescription>
        <Can permission="pricelists.write">
          <CardAction>
            <Button size="sm" onClick={() => setOpen(true)}>
              <CalendarClockIcon /> نرخ جدید
            </Button>
          </CardAction>
        </Can>
      </CardHeader>
      <CardContent>
        <DataTable
          caption="نرخ‌های مالیات و عوارض"
          columns={columns}
          data={q.data?.items}
          isLoading={q.isPending}
          error={q.error}
          onRetry={() => void q.refetch()}
          getRowId={(r) => r.id}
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
      </CardContent>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>زمان‌بندی نرخ مالیات و عوارض</DialogTitle>
            <DialogDescription>مثلاً پس از تغییر قانون بودجه؛ تاریخ گذشته پذیرفته نیست.</DialogDescription>
          </DialogHeader>
          {open && <TaxRateForm onDone={() => setOpen(false)} />}
        </DialogContent>
      </Dialog>
    </Card>
  );
}

function PriceListsSection() {
  const [open, setOpen] = useState(false);
  const pager = useCursorPagination('lists');
  const q = useListPriceLists({ cursor: pager.cursor, limit: 50 }, { query: { placeholderData: keepPreviousData } });
  const columns: ColumnDef<PriceListSummary>[] = [
    {
      header: 'تعرفه',
      cell: ({ row: { original: l } }) => (
        <Link href={`/pricing/${l.id}`} className="inline-flex items-center gap-1.5 font-medium text-primary hover:underline">
          {l.name}
          {l.isDefault && (
            <Badge variant="secondary" className="gap-1">
              <StarIcon /> پیش‌فرض
            </Badge>
          )}
        </Link>
      ),
    },
    {
      header: 'نسخه در اعتبار',
      cell: ({ row }) =>
        row.original.effectiveVersion ? toPersianDigits(row.original.effectiveVersion) : <span className="text-muted-foreground">هنوز آغاز نشده</span>,
    },
    { header: 'نسخه بعدی از', cell: ({ row }) => <DateTime value={row.original.nextEffectiveFrom} />, meta: { className: 'hidden sm:table-cell' } },
    { header: 'آخرین تغییر', cell: ({ row }) => <DateTime value={row.original.updatedAt} relative />, meta: { className: 'hidden md:table-cell' } },
  ];
  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">تعرفه‌های فروش</CardTitle>
        <CardDescription>قیمت خالص هر بخش؛ هر تغییر یک نسخه تازه با تاریخ اعتبار است.</CardDescription>
        <Can permission="pricelists.write">
          <CardAction>
            <Button size="sm" onClick={() => setOpen(true)}>
              <PlusIcon /> تعرفه جدید
            </Button>
          </CardAction>
        </Can>
      </CardHeader>
      <CardContent>
        <DataTable
          caption="تعرفه‌ها"
          columns={columns}
          data={q.data?.items}
          isLoading={q.isPending}
          error={q.error}
          onRetry={() => void q.refetch()}
          getRowId={(l) => l.id}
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
      </CardContent>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-4xl">
          <DialogHeader>
            <DialogTitle>تعرفه جدید</DialogTitle>
            <DialogDescription>با نسخه ۱ ساخته می‌شود.</DialogDescription>
          </DialogHeader>
          {open && <CreateListForm onDone={() => setOpen(false)} />}
        </DialogContent>
      </Dialog>
    </Card>
  );
}

export function PricingPage() {
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const tab = params.get('tab') === 'tax' ? 'tax' : 'lists';
  return (
    <RequirePermission permission="pricelists.read">
      <PageHeader title="تعرفه‌ها و مالیات" description="قیمت فروش به مشتریان، و مالیات بر ارزش افزوده و عوارض قانونی." />
      <Tabs value={tab} onValueChange={(v) => router.replace(v === 'tax' ? `${pathname}?tab=tax` : pathname, { scroll: false })} className="gap-4">
        <TabsList>
          <TabsTrigger value="lists">تعرفه‌ها</TabsTrigger>
          <TabsTrigger value="tax">مالیات و عوارض</TabsTrigger>
        </TabsList>
        <TabsContent value="lists">
          <PriceListsSection />
        </TabsContent>
        <TabsContent value="tax">
          <TaxRatesSection />
        </TabsContent>
      </Tabs>
    </RequirePermission>
  );
}

// --------------------------------------------------------------- detail

function VersionCard({ v, title, tone, tax }: { v: PriceListVersion; title: string; tone: 'success' | 'info' | 'neutral'; tax?: TaxRate }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2 text-base">
          {title} <StatusBadge tone={tone}>نسخه {toPersianDigits(v.version)}</StatusBadge>
        </CardTitle>
        <CardDescription>
          از <DateTime value={v.effectiveFrom} />
          {v.note && ` — ${v.note}`}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <PriceItemsView items={fromPriceItems(v.items).map((r) => ({ ...r, unit: r.unit! }))} unitLabel="قیمت خالص" tax={tax} />
      </CardContent>
    </Card>
  );
}

function RenameForm({ id, name, onDone }: { id: string; name: string; onDone: () => void }) {
  const queryClient = useQueryClient();
  const [value, setValue] = useState(name);
  const update = useUpdatePriceList({ mutation: { meta: { inlineErrors: true } } });
  const p = useId();
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        if (value.trim().length < 2) return;
        update.mutate(
          { priceListId: id, data: { name: value.trim() } },
          {
            onSuccess: (l) => {
              queryClient.setQueryData(getGetPriceListQueryKey(id), l);
              void queryClient.invalidateQueries({ queryKey: getListPriceListsQueryKey() });
              onDone();
            },
          },
        );
      }}
    >
      <FormField label="نام" htmlFor={p} error={value.trim().length < 2 ? 'دست‌کم ۲ نویسه.' : undefined}>
        <Input id={p} value={value} onChange={(e) => setValue(e.target.value)} maxLength={100} />
      </FormField>
      {update.error ? <ErrorAlert error={update.error} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" disabled={update.isPending}>
          {update.isPending && <Spinner />}
          ذخیره
        </Button>
      </DialogFooter>
    </form>
  );
}

export function PriceListDetail({ priceListId }: { priceListId: string }) {
  const queryClient = useQueryClient();
  const tax = useCurrentTaxRate();
  const list = useGetPriceList(priceListId);
  const pager = useCursorPagination(priceListId);
  const versions = useListPriceListVersions(priceListId, { cursor: pager.cursor, limit: 20 }, { query: { placeholderData: keepPreviousData } });
  const makeDefault = useUpdatePriceList({ mutation: {} });
  const [dialog, setDialog] = useState<'version' | 'rename' | null>(null);

  if (list.isPending) return <Skeleton className="h-96 w-full" />;
  if (list.error) return <QueryError error={list.error} onRetry={() => void list.refetch()} />;
  const l = list.data;
  const latest = versions.data?.items[0];

  return (
    <RequirePermission permission="pricelists.read">
      <PageHeader
        breadcrumbs={[{ label: 'تعرفه‌ها', href: '/pricing' }, { label: l.name }]}
        title={l.name}
        meta={l.isDefault ? <StatusBadge tone="info">تعرفه پیش‌فرض</StatusBadge> : undefined}
        actions={
          <Can permission="pricelists.write">
            <Button variant="outline" onClick={() => setDialog('rename')}>
              <PencilIcon /> تغییر نام
            </Button>
            {!l.isDefault && (
              <Button
                variant="outline"
                disabled={makeDefault.isPending}
                onClick={() =>
                  makeDefault.mutate(
                    { priceListId: l.id, data: { isDefault: true } },
                    {
                      onSuccess: (nl) => {
                        queryClient.setQueryData(getGetPriceListQueryKey(l.id), nl);
                        void queryClient.invalidateQueries({ queryKey: getListPriceListsQueryKey() });
                        toast.success('تعرفه پیش‌فرض شد.');
                      },
                    },
                  )
                }
              >
                {makeDefault.isPending ? <Spinner /> : <StarIcon />} پیش‌فرض کردن
              </Button>
            )}
            <Button onClick={() => setDialog('version')}>
              <CalendarClockIcon /> نسخه جدید
            </Button>
          </Can>
        }
      />
      {tax && (
        <p className="text-sm text-muted-foreground">
          ستون «با مالیات و عوارض» با نرخ جاری محاسبه شده است: مالیات {formatPercentFromBasisPoints(tax.vatBasisPoints)} و عوارض{' '}
          <Money rial={tax.levyPerPart} /> برای هر بخش پیامک.
        </p>
      )}
      {l.effective ? (
        <VersionCard v={l.effective} title="در اعتبار" tone="success" tax={tax} />
      ) : (
        <p className="text-sm text-muted-foreground">هنوز نسخه‌ای از این تعرفه آغاز نشده است.</p>
      )}
      {l.next && <VersionCard v={l.next} title="زمان‌بندی‌شده" tone="info" tax={tax} />}

      <Card>
        <CardHeader>
          <CardTitle className="text-base">تاریخچه نسخه‌ها</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-2">
          {versions.error ? <QueryError error={versions.error} onRetry={() => void versions.refetch()} /> : null}
          {versions.isPending && <Skeleton className="h-24 w-full" />}
          {versions.data?.items.map((v) => (
            <Collapsible key={v.id} className="rounded-lg border">
              <CollapsibleTrigger className="flex w-full flex-wrap items-center gap-2 p-3 text-start text-sm hover:bg-muted/50">
                <span className="font-medium">نسخه {toPersianDigits(v.version)}</span>
                <span className="text-muted-foreground">
                  از <DateTime value={v.effectiveFrom} />
                </span>
                {v.id === l.effective?.id && <StatusBadge tone="success">در اعتبار</StatusBadge>}
                {new Date(v.effectiveFrom) > new Date() && <StatusBadge tone="info">آینده</StatusBadge>}
                <span className="ms-auto text-xs text-muted-foreground">
                  <AdminName id={v.createdBy} /> · {v.note ?? ''}
                </span>
              </CollapsibleTrigger>
              <CollapsibleContent className="p-3 pt-0">
                <PriceItemsView items={fromPriceItems(v.items).map((r) => ({ ...r, unit: r.unit! }))} unitLabel="قیمت خالص" tax={tax} />
              </CollapsibleContent>
            </Collapsible>
          ))}
          <CursorPager
            page={pager.page}
            hasPrev={pager.hasPrev}
            nextCursor={versions.data?.nextCursor}
            onPrev={pager.prev}
            onNext={pager.next}
            isFetching={versions.isFetching}
          />
        </CardContent>
      </Card>

      <Dialog open={!!dialog} onOpenChange={(o) => !o && setDialog(null)}>
        <DialogContent className={dialog === 'version' ? 'max-h-[90svh] overflow-y-auto sm:max-w-4xl' : undefined}>
          <DialogHeader>
            <DialogTitle>{dialog === 'version' ? `نسخه جدید «${l.name}»` : 'تغییر نام تعرفه'}</DialogTitle>
            <DialogDescription>{dialog === 'version' ? 'با آخرین نسخه پر شده است؛ پیام‌هایی که قبلاً قیمت خورده‌اند تغییر نمی‌کنند.' : ' '}</DialogDescription>
          </DialogHeader>
          {dialog === 'version' && <VersionForm priceListId={l.id} base={latest} onDone={() => setDialog(null)} />}
          {dialog === 'rename' && <RenameForm id={l.id} name={l.name} onDone={() => setDialog(null)} />}
        </DialogContent>
      </Dialog>
    </RequirePermission>
  );
}
