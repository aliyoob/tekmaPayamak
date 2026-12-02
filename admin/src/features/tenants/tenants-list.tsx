'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { keepPreviousData, useQueryClient } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { PlusIcon, SearchIcon } from 'lucide-react';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { useForm } from 'react-hook-form';
import { toast } from 'sonner';
import { getListTenantsQueryKey, useCreateTenant, useListTenants } from '@/api/core/tenants/tenants';
import type { KycStatus, Tenant, TenantStatus } from '@/api/core/model';
import { Can, ErrorAlert, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, KycLevelBadge, Phone, StatusBadge } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Spinner } from '@/components/ui/spinner';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useUrlFilters } from '@/hooks/use-url-filters';
import { applyFieldErrors } from '@/lib/errors';
import { toEnglishDigits, toPersianDigits } from '@/lib/format';
import { kycStatusLabel, kycStatusTone, optionsOf, tenantStatusLabel, tenantStatusTone, tenantTypeLabel } from '@/lib/labels';
import { emptyTenantForm, formToCreate, TenantFormFields, tenantSchema, type TenantFormInput, type TenantFormValues } from './tenant-form';

const columns: ColumnDef<Tenant>[] = [
  {
    header: 'مشتری',
    cell: ({ row }) => (
      <div className="flex flex-col">
        <Link href={`/tenants/${row.original.id}`} className="font-medium text-primary hover:underline">
          {row.original.name}
        </Link>
        <span className="text-xs text-muted-foreground">{tenantTypeLabel[row.original.type]}</span>
      </div>
    ),
  },
  {
    header: 'شناسه / کد ملی',
    cell: ({ row }) =>
      row.original.nationalId ? (
        <span dir="ltr" className="tabular-nums">
          {toPersianDigits(row.original.nationalId)}
        </span>
      ) : (
        '—'
      ),
    meta: { className: 'hidden xl:table-cell' },
  },
  { header: 'موبایل رابط', cell: ({ row }) => <Phone value={row.original.contactMobile} />, meta: { className: 'hidden sm:table-cell' } },
  { header: 'وضعیت', cell: ({ row }) => <StatusBadge tone={tenantStatusTone[row.original.status]}>{tenantStatusLabel[row.original.status]}</StatusBadge> },
  {
    header: 'احراز هویت',
    cell: ({ row }) => (
      <span className="flex flex-wrap items-center gap-1">
        <StatusBadge tone={kycStatusTone[row.original.kycStatus]}>{kycStatusLabel[row.original.kycStatus]}</StatusBadge>
        <KycLevelBadge level={row.original.kycLevel} />
      </span>
    ),
  },
  { header: 'تاریخ ایجاد', cell: ({ row }) => <DateTime value={row.original.createdAt} dateOnly />, meta: { className: 'hidden lg:table-cell' } },
];

export function CreateTenantDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const router = useRouter();
  const queryClient = useQueryClient();
  const form = useForm<TenantFormInput, unknown, TenantFormValues>({ resolver: zodResolver(tenantSchema), defaultValues: emptyTenantForm });
  const create = useCreateTenant({ mutation: { meta: { inlineErrors: true } } });
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);

  const submit = form.handleSubmit((v) =>
    create.mutate(
      { data: formToCreate(v) },
      {
        onSuccess: (t) => {
          void queryClient.invalidateQueries({ queryKey: getListTenantsQueryKey() });
          toast.success(`مشتری «${t.name}» ایجاد شد.`);
          onOpenChange(false);
          form.reset(emptyTenantForm);
          router.push(`/tenants/${t.id}`);
        },
        onError: (e) => setUnmatched(applyFieldErrors(e, form.setError, { fields: Object.keys(emptyTenantForm) })),
      },
    ),
  );

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>مشتری جدید</DialogTitle>
          <DialogDescription>مشتری در وضعیت «در انتظار احراز هویت» ساخته می‌شود و تا تأیید KYC نمی‌تواند ارسال کند.</DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} noValidate className="flex flex-col gap-4">
          <TenantFormFields form={form} mode="create" />
          {create.error ? <ErrorAlert error={create.error} extraErrors={unmatched} /> : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              انصراف
            </Button>
            <Button type="submit" disabled={create.isPending}>
              {create.isPending && <Spinner />}
              ایجاد مشتری
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export function TenantsList() {
  const filters = useUrlFilters(['q', 'status', 'kycStatus'] as const);
  const [q, setQ] = useState(filters.get('q'));
  const debouncedQ = useDebouncedValue(toEnglishDigits(q.trim()));
  const status = filters.get('status') as TenantStatus | '';
  const kycStatus = filters.get('kycStatus') as KycStatus | '';
  const pager = useCursorPagination(`${debouncedQ}|${status}|${kycStatus}`);
  const [createOpen, setCreateOpen] = useState(false);

  const query = useListTenants(
    { q: debouncedQ || undefined, status: status || undefined, kycStatus: kycStatus || undefined, cursor: pager.cursor, limit: 25 },
    { query: { placeholderData: keepPreviousData } },
  );

  return (
    <RequirePermission permission="tenants.read">
      <PageHeader
        title="مشتریان"
        description="سازمان‌ها و اشخاصی که از پنل یا API پیامک می‌فرستند."
        actions={
          <Can permission="tenants.write">
            <Button onClick={() => setCreateOpen(true)}>
              <PlusIcon /> مشتری جدید
            </Button>
          </Can>
        }
      />
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center" role="search" aria-label="جست‌وجوی مشتریان">
        <InputGroup className="sm:max-w-xs">
          <InputGroupInput
            aria-label="جست‌وجو"
            placeholder="نام، شناسه ملی یا موبایل"
            value={q}
            onChange={(e) => {
              setQ(e.target.value);
              filters.set({ q: e.target.value.trim() });
            }}
          />
          <InputGroupAddon>
            <SearchIcon />
          </InputGroupAddon>
        </InputGroup>
        <Select value={status || 'all'} onValueChange={(v) => filters.set({ status: v === 'all' ? '' : v })}>
          <SelectTrigger className="w-full sm:w-48" aria-label="وضعیت">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">همه وضعیت‌ها</SelectItem>
            {optionsOf(tenantStatusLabel).map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={kycStatus || 'all'} onValueChange={(v) => filters.set({ kycStatus: v === 'all' ? '' : v })}>
          <SelectTrigger className="w-full sm:w-48" aria-label="وضعیت احراز هویت">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">همه وضعیت‌های KYC</SelectItem>
            {optionsOf(kycStatusLabel).map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <DataTable
        caption="فهرست مشتریان"
        columns={columns}
        data={query.data?.items}
        isLoading={query.isPending}
        error={query.error}
        onRetry={() => void query.refetch()}
        getRowId={(t) => t.id}
        emptyTitle="مشتری‌ای پیدا نشد"
        emptyDescription={debouncedQ || status || kycStatus ? 'فیلترها را تغییر دهید.' : 'هنوز مشتری‌ای ثبت نشده است.'}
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
      <CreateTenantDialog open={createOpen} onOpenChange={setCreateOpen} />
    </RequirePermission>
  );
}
