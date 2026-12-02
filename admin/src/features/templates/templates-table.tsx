'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { keepPreviousData, useQueryClient } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { PlusIcon } from 'lucide-react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { Fragment, useId, useState } from 'react';
import { Controller, useForm, useWatch } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';
import { getListTemplatesQueryKey, useCreateTemplate, useListTemplates } from '@/api/core/templates/templates';
import type { Template, TemplateStatus } from '@/api/core/model';
import { Can, ErrorAlert, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, Num, StatusBadge } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { FormField } from '@/components/forms/form-field';
import { TenantName, TenantPicker } from '@/components/forms/tenant-picker';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { FieldGroup } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Spinner } from '@/components/ui/spinner';
import { Textarea } from '@/components/ui/textarea';
import { useUrlFilters } from '@/hooks/use-url-filters';
import { applyFieldErrors } from '@/lib/errors';
import { toPersianDigits } from '@/lib/format';
import { optionsOf, templateKindLabel, templateStatusLabel, templateStatusTone } from '@/lib/labels';

/** Highlights positional placeholders {0}, {1}, … in a template body. */
export function TemplateBody({ body, className }: { body: string; className?: string }) {
  const parts = body.split(/(\{\d+\})/g);
  return (
    <span className={className} style={{ whiteSpace: 'pre-wrap' }}>
      {parts.map((p, i) =>
        /^\{\d+\}$/.test(p) ? (
          <mark key={i} dir="ltr" className="rounded bg-primary/10 px-1 font-mono text-primary">
            {p}
          </mark>
        ) : (
          <Fragment key={i}>{p}</Fragment>
        ),
      )}
    </span>
  );
}

/** Same rule as the server: placeholders must be {0}…{n-1} without gaps. */
export function placeholderCheck(body: string) {
  const nums = [...new Set([...body.matchAll(/\{(\d+)\}/g)].map((m) => Number(m[1])))].sort((a, b) => a - b);
  return { count: nums.length, contiguous: nums.every((n, i) => n === i) };
}

export function TemplatesTable({ tenantId, status = '' }: { tenantId?: string; status?: TemplateStatus | '' }) {
  const pager = useCursorPagination(`${tenantId}|${status}`);
  const query = useListTemplates({ tenantId, status: status || undefined, cursor: pager.cursor, limit: 25 }, { query: { placeholderData: keepPreviousData } });

  const columns: ColumnDef<Template>[] = [
    {
      header: 'الگو',
      cell: ({ row: { original: t } }) => (
        <div className="flex max-w-md flex-col gap-1">
          <Link href={`/templates/${t.id}`} className="font-medium text-primary hover:underline">
            {t.title ?? 'بدون عنوان'}
          </Link>
          <TemplateBody body={t.body} className="line-clamp-2 text-xs text-muted-foreground" />
        </div>
      ),
    },
    { header: 'نوع', cell: ({ row }) => templateKindLabel[row.original.kind], meta: { className: 'hidden sm:table-cell' } },
    ...(tenantId
      ? []
      : [
          { header: 'مشتری', cell: ({ row }) => <TenantName id={row.original.tenantId} />, meta: { className: 'hidden md:table-cell' } } as ColumnDef<Template>,
        ]),
    { header: 'پارامترها', cell: ({ row }) => <Num value={row.original.paramCount} />, meta: { className: 'hidden lg:table-cell' } },
    {
      header: 'وضعیت',
      cell: ({ row }) => <StatusBadge tone={templateStatusTone[row.original.status]}>{templateStatusLabel[row.original.status]}</StatusBadge>,
    },
    { header: 'ثبت', cell: ({ row }) => <DateTime value={row.original.createdAt} relative />, meta: { className: 'hidden md:table-cell' } },
  ];

  return (
    <DataTable
      caption="الگوها"
      columns={columns}
      data={query.data?.items}
      isLoading={query.isPending}
      error={query.error}
      onRetry={() => void query.refetch()}
      getRowId={(t) => t.id}
      emptyTitle={status === 'pending' ? 'الگویی در انتظار بازبینی نیست' : 'الگویی پیدا نشد'}
      footer={
        <CursorPager
          page={pager.page}
          hasPrev={pager.hasPrev}
          nextCursor={query.data?.nextCursor}
          onPrev={pager.prev}
          onNext={pager.next}
          isFetching={query.isFetching}
        />
      }
    />
  );
}

const templateSchema = z
  .object({
    tenantId: z.string().min(1, 'مشتری را انتخاب کنید.'),
    kind: z.enum(['otp', 'text']),
    title: z.string().max(200),
    body: z.string().min(1, 'متن الگو را بنویسید.').max(1000, 'حداکثر ۱۰۰۰ نویسه.'),
  })
  .refine((v) => placeholderCheck(v.body).contiguous, { path: ['body'], message: 'جای‌نگهدارها باید پشت سر هم از {0} شروع شوند.' });
type TemplateValues = z.infer<typeof templateSchema>;

function CreateTemplateForm({ onDone }: { onDone: () => void }) {
  const router = useRouter();
  const queryClient = useQueryClient();
  const form = useForm<TemplateValues>({ resolver: zodResolver(templateSchema), defaultValues: { tenantId: '', kind: 'otp', title: '', body: '' } });
  const create = useCreateTemplate({ mutation: { meta: { inlineErrors: true } } });
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const p = useId();
  const e = form.formState.errors;
  const body = useWatch({ control: form.control, name: 'body' });
  const check = placeholderCheck(body);

  return (
    <form
      noValidate
      className="flex flex-col gap-4"
      onSubmit={form.handleSubmit((v) =>
        create.mutate(
          { data: { tenantId: v.tenantId, kind: v.kind, body: v.body, ...(v.title.trim() ? { title: v.title.trim() } : {}) } },
          {
            onSuccess: (t) => {
              void queryClient.invalidateQueries({ queryKey: getListTemplatesQueryKey() });
              toast.success('الگو ثبت شد و در صف بازبینی است.');
              onDone();
              router.push(`/templates/${t.id}`);
            },
            onError: (err) => setUnmatched(applyFieldErrors(err, form.setError, { fields: ['tenantId', 'kind', 'title', 'body'] })),
          },
        ),
      )}
    >
      <FieldGroup className="grid gap-4 sm:grid-cols-2">
        <Controller
          control={form.control}
          name="tenantId"
          render={({ field }) => (
            <FormField label="مشتری" htmlFor={`${p}-t`} error={e.tenantId} required className="sm:col-span-2">
              <TenantPicker id={`${p}-t`} value={field.value} onChange={(v) => field.onChange(v ?? '')} invalid={!!e.tenantId} />
            </FormField>
          )}
        />
        <Controller
          control={form.control}
          name="kind"
          render={({ field }) => (
            <FormField label="نوع" htmlFor={`${p}-k`}>
              <Select value={field.value} onValueChange={field.onChange}>
                <SelectTrigger id={`${p}-k`} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {optionsOf(templateKindLabel).map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </FormField>
          )}
        />
        <FormField label="عنوان" htmlFor={`${p}-title`}>
          <Input id={`${p}-title`} maxLength={200} {...form.register('title')} />
        </FormField>
        <FormField
          label="متن الگو"
          htmlFor={`${p}-body`}
          error={e.body}
          required
          className="sm:col-span-2"
          description={`جای‌نگهدارها: {0}، {1}، … — ${toPersianDigits(check.count)} پارامتر`}
        >
          <Textarea id={`${p}-body`} rows={4} maxLength={1000} aria-invalid={!!e.body} {...form.register('body')} />
        </FormField>
      </FieldGroup>
      {create.error ? <ErrorAlert error={create.error} extraErrors={unmatched} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" disabled={create.isPending}>
          {create.isPending && <Spinner />}
          ثبت الگو
        </Button>
      </DialogFooter>
    </form>
  );
}

export function TemplatesPage() {
  const filters = useUrlFilters(['status', 'tenantId'] as const, { status: 'pending' });
  const [createOpen, setCreateOpen] = useState(false);
  const status = filters.get('status') as TemplateStatus | '';
  return (
    <RequirePermission permission="templates.read">
      <PageHeader
        title="الگوها"
        description="صف بازبینی الگوهای OTP و متنی مشتریان و شناسه الگو نزد ارائه‌دهنده."
        actions={
          <Can permission="tenants.write">
            <Button onClick={() => setCreateOpen(true)}>
              <PlusIcon /> الگوی جدید
            </Button>
          </Can>
        }
      />
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center" role="search">
        <Select value={status || 'all'} onValueChange={(v) => filters.set({ status: v === 'all' ? '' : v })}>
          <SelectTrigger className="w-full sm:w-48" aria-label="وضعیت">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">همه وضعیت‌ها</SelectItem>
            {optionsOf(templateStatusLabel).map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <div className="sm:w-72">
          <TenantPicker value={filters.get('tenantId') || null} onChange={(id) => filters.set({ tenantId: id ?? '' })} placeholder="همه مشتریان" />
        </div>
      </div>
      <TemplatesTable tenantId={filters.get('tenantId') || undefined} status={status} />
      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>الگوی جدید</DialogTitle>
            <DialogDescription>از طرف مشتری ثبت می‌شود و پس از بازبینی قابل استفاده است.</DialogDescription>
          </DialogHeader>
          {createOpen && <CreateTemplateForm onDone={() => setCreateOpen(false)} />}
        </DialogContent>
      </Dialog>
    </RequirePermission>
  );
}
