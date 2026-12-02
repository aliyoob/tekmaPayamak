'use client';

import { keepPreviousData, useMutation, useQueryClient } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { CheckCheckIcon, FileImageIcon, PlusIcon, ShieldAlertIcon } from 'lucide-react';
import { useState } from 'react';
import { toast } from 'sonner';
import {
  downloadTopupReceipt,
  getListAdjustmentsQueryKey,
  getListTopupsQueryKey,
  useDecideAdjustment,
  useDecideTopup,
  useListAdjustments,
  useListTopups,
} from '@/api/core/wallet/wallet';
import type { Adjustment, ApprovalStatus, Topup } from '@/api/core/model';
import { DecisionDialog } from '@/components/common/dialogs';
import { Can, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, Mono, Money, StatusBadge } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { TenantName, TenantPicker } from '@/components/forms/tenant-picker';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Spinner } from '@/components/ui/spinner';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { AdminName } from '@/features/admins/admin-name';
import { useCan } from '@/features/auth/session';
import { useUrlFilters } from '@/hooks/use-url-filters';
import { openBlob } from '@/lib/download';
import { errorMessage } from '@/lib/errors';
import { approvalStatusLabel, approvalStatusTone, optionsOf, topupMethodLabel } from '@/lib/labels';
import { CreateAdjustmentDialog, CreateTopupDialog, invalidateWallet } from './wallet-forms';

function StatusFilter({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  return (
    <Select value={value || 'all'} onValueChange={(v) => onChange(v === 'all' ? '' : v)}>
      <SelectTrigger className="w-full sm:w-44" aria-label="وضعیت">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="all">همه وضعیت‌ها</SelectItem>
        {optionsOf(approvalStatusLabel).map((o) => (
          <SelectItem key={o.value} value={o.value}>
            {o.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

function DecideButton({
  createdBy,
  onClick,
  permission,
}: {
  createdBy: string;
  onClick: () => void;
  permission: 'wallet.topup.approve' | 'wallet.adjust.approve';
}) {
  const { me, can } = useCan();
  if (!can(permission)) return null;
  const own = me?.admin.id === createdBy;
  const button = (
    <Button size="sm" variant="outline" onClick={onClick} disabled={own} aria-describedby={own ? undefined : undefined}>
      <CheckCheckIcon /> بررسی
    </Button>
  );
  if (!own) return button;
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span tabIndex={0}>{button}</span>
      </TooltipTrigger>
      <TooltipContent>درخواست خودتان را نمی‌توانید تأیید یا رد کنید (چهارچشم).</TooltipContent>
    </Tooltip>
  );
}

const FOUR_EYES_NOTE = (
  <Alert>
    <ShieldAlertIcon />
    <AlertDescription>قاعده چهارچشم: ثبت‌کننده، و ادمینی که ثبت‌کننده حسابش را ساخته یا رمزش را بازنشانی کرده، نمی‌تواند تصمیم بگیرد.</AlertDescription>
  </Alert>
);

export function TopupsTable({ tenantId, status, onStatusChange }: { tenantId?: string; status: ApprovalStatus | ''; onStatusChange?: (s: string) => void }) {
  const queryClient = useQueryClient();
  const pager = useCursorPagination(`${tenantId}|${status}`);
  const [deciding, setDeciding] = useState<Topup | null>(null);
  const query = useListTopups({ tenantId, status: status || undefined, cursor: pager.cursor, limit: 25 }, { query: { placeholderData: keepPreviousData } });
  const decide = useDecideTopup({ mutation: { meta: { inlineErrors: true } } });
  const receipt = useMutation({
    mutationFn: (id: string) => downloadTopupReceipt(id) as Promise<Blob>,
    onSuccess: openBlob,
    onError: (e) => toast.error(errorMessage(e)),
    meta: { inlineErrors: true },
  });

  const columns: ColumnDef<Topup>[] = [
    ...(tenantId ? [] : [{ header: 'مشتری', cell: ({ row }) => <TenantName id={row.original.tenantId} /> } as ColumnDef<Topup>]),
    { header: 'مبلغ', cell: ({ row }) => <Money rial={row.original.amount} className="font-medium" /> },
    {
      header: 'روش',
      cell: ({ row: { original: t } }) => (
        <div className="flex flex-col">
          <span>{topupMethodLabel[t.method]}</span>
          {t.reference && <Mono className="text-xs text-muted-foreground">{t.reference}</Mono>}
        </div>
      ),
    },
    {
      header: 'رسید',
      cell: ({ row: { original: t } }) =>
        t.hasReceipt ? (
          <Button variant="ghost" size="icon-sm" aria-label="مشاهده رسید" onClick={() => receipt.mutate(t.id)} disabled={receipt.isPending}>
            {receipt.isPending && receipt.variables === t.id ? <Spinner /> : <FileImageIcon />}
          </Button>
        ) : (
          <span className="text-muted-foreground">—</span>
        ),
      meta: { className: 'hidden sm:table-cell' },
    },
    {
      header: 'ثبت',
      cell: ({ row: { original: t } }) => (
        <div className="flex flex-col text-sm">
          <AdminName id={t.createdBy} />
          <DateTime value={t.createdAt} className="text-xs text-muted-foreground" />
        </div>
      ),
      meta: { className: 'hidden md:table-cell' },
    },
    {
      header: 'وضعیت',
      cell: ({ row: { original: t } }) => (
        <div className="flex flex-col gap-1">
          <StatusBadge tone={approvalStatusTone[t.status]}>{approvalStatusLabel[t.status]}</StatusBadge>
          {t.decidedBy && (
            <span className="text-xs text-muted-foreground">
              <AdminName id={t.decidedBy} /> · <DateTime value={t.decidedAt} relative />
            </span>
          )}
          {t.decisionNote && (
            <span className="max-w-48 truncate text-xs text-muted-foreground" title={t.decisionNote}>
              {t.decisionNote}
            </span>
          )}
        </div>
      ),
    },
    {
      id: 'actions',
      header: () => <span className="sr-only">عملیات</span>,
      cell: ({ row: { original: t } }) =>
        t.status === 'pending' ? <DecideButton createdBy={t.createdBy} permission="wallet.topup.approve" onClick={() => setDeciding(t)} /> : null,
    },
  ];

  return (
    <>
      {onStatusChange && (
        <div className="flex flex-col gap-3 sm:flex-row" role="search">
          <StatusFilter value={status} onChange={onStatusChange} />
        </div>
      )}
      <DataTable
        caption="شارژهای دستی"
        columns={columns}
        data={query.data?.items}
        isLoading={query.isPending}
        error={query.error}
        onRetry={() => void query.refetch()}
        getRowId={(t) => t.id}
        emptyTitle={status === 'pending' ? 'شارژی در انتظار تأیید نیست' : 'شارژی پیدا نشد'}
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
      <DecisionDialog
        open={!!deciding}
        onOpenChange={(o) => {
          if (!o) setDeciding(null);
          decide.reset();
        }}
        title="بررسی شارژ دستی"
        summary={
          deciding && (
            <span>
              <TenantName id={deciding.tenantId} link={false} /> — <Money rial={deciding.amount} /> ({topupMethodLabel[deciding.method]})
            </span>
          )
        }
        warning={FOUR_EYES_NOTE}
        approveLabel="تأیید و واریز"
        pending={decide.isPending}
        error={decide.error}
        onSubmit={(decision, note) =>
          deciding &&
          decide.mutate(
            { topupId: deciding.id, data: { decision, ...(note ? { note } : {}) } },
            {
              onSuccess: (t) => {
                toast.success(decision === 'approve' ? 'شارژ تأیید و به کیف پول اضافه شد.' : 'شارژ رد شد.');
                setDeciding(null);
                void queryClient.invalidateQueries({ queryKey: getListTopupsQueryKey() });
                invalidateWallet(queryClient, t.tenantId);
              },
            },
          )
        }
      />
    </>
  );
}

export function AdjustmentsTable({
  tenantId,
  status,
  onStatusChange,
}: {
  tenantId?: string;
  status: ApprovalStatus | '';
  onStatusChange?: (s: string) => void;
}) {
  const queryClient = useQueryClient();
  const pager = useCursorPagination(`${tenantId}|${status}`);
  const [deciding, setDeciding] = useState<Adjustment | null>(null);
  const query = useListAdjustments(
    { tenantId, status: status || undefined, cursor: pager.cursor, limit: 25 },
    { query: { placeholderData: keepPreviousData } },
  );
  const decide = useDecideAdjustment({ mutation: { meta: { inlineErrors: true } } });

  const columns: ColumnDef<Adjustment>[] = [
    ...(tenantId ? [] : [{ header: 'مشتری', cell: ({ row }) => <TenantName id={row.original.tenantId} /> } as ColumnDef<Adjustment>]),
    { header: 'مبلغ', cell: ({ row }) => <Money rial={row.original.amount} signed className="font-medium" /> },
    { header: 'دلیل', cell: ({ row }) => <span className="line-clamp-2 max-w-72 text-sm">{row.original.reason}</span> },
    {
      header: 'ثبت',
      cell: ({ row: { original: a } }) => (
        <div className="flex flex-col text-sm">
          <AdminName id={a.createdBy} />
          <DateTime value={a.createdAt} className="text-xs text-muted-foreground" />
        </div>
      ),
      meta: { className: 'hidden md:table-cell' },
    },
    {
      header: 'وضعیت',
      cell: ({ row: { original: a } }) => (
        <div className="flex flex-col gap-1">
          <StatusBadge tone={approvalStatusTone[a.status]}>{approvalStatusLabel[a.status]}</StatusBadge>
          {a.decidedBy && (
            <span className="text-xs text-muted-foreground">
              <AdminName id={a.decidedBy} /> · <DateTime value={a.decidedAt} relative />
            </span>
          )}
        </div>
      ),
    },
    {
      id: 'actions',
      header: () => <span className="sr-only">عملیات</span>,
      cell: ({ row: { original: a } }) =>
        a.status === 'pending' ? <DecideButton createdBy={a.createdBy} permission="wallet.adjust.approve" onClick={() => setDeciding(a)} /> : null,
    },
  ];

  return (
    <>
      {onStatusChange && (
        <div className="flex flex-col gap-3 sm:flex-row" role="search">
          <StatusFilter value={status} onChange={onStatusChange} />
        </div>
      )}
      <DataTable
        caption="اصلاحیه‌ها"
        columns={columns}
        data={query.data?.items}
        isLoading={query.isPending}
        error={query.error}
        onRetry={() => void query.refetch()}
        getRowId={(a) => a.id}
        emptyTitle={status === 'pending' ? 'اصلاحیه‌ای در انتظار تأیید نیست' : 'اصلاحیه‌ای پیدا نشد'}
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
      <DecisionDialog
        open={!!deciding}
        onOpenChange={(o) => {
          if (!o) setDeciding(null);
          decide.reset();
        }}
        title="بررسی اصلاحیه"
        summary={
          deciding && (
            <span>
              <TenantName id={deciding.tenantId} link={false} /> — <Money rial={deciding.amount} signed /> — {deciding.reason}
            </span>
          )
        }
        warning={FOUR_EYES_NOTE}
        approveLabel="تأیید و اعمال"
        pending={decide.isPending}
        error={decide.error}
        onSubmit={(decision, note) =>
          deciding &&
          decide.mutate(
            { adjustmentId: deciding.id, data: { decision, ...(note ? { note } : {}) } },
            {
              onSuccess: (a) => {
                toast.success(decision === 'approve' ? 'اصلاحیه تأیید و اعمال شد.' : 'اصلاحیه رد شد.');
                setDeciding(null);
                void queryClient.invalidateQueries({ queryKey: getListAdjustmentsQueryKey() });
                invalidateWallet(queryClient, a.tenantId);
              },
            },
          )
        }
      />
    </>
  );
}

function TenantFilter({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  return (
    <div className="sm:w-72">
      <TenantPicker value={value || null} onChange={(id) => onChange(id ?? '')} placeholder="همه مشتریان" />
    </div>
  );
}

export function TopupsPage() {
  const filters = useUrlFilters(['status', 'tenantId'] as const, { status: 'pending' });
  const [createOpen, setCreateOpen] = useState(false);
  return (
    <RequirePermission permission="wallet.read">
      <PageHeader
        title="شارژهای دستی"
        description="واریزهای بانکی، کارت‌خوان و نقدی که پس از تأیید ادمین دوم به کیف پول اضافه می‌شوند."
        actions={
          <Can permission="wallet.topup.create">
            <Button onClick={() => setCreateOpen(true)}>
              <PlusIcon /> ثبت شارژ
            </Button>
          </Can>
        }
      />
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center" role="search">
        <StatusFilter value={filters.get('status')} onChange={(v) => filters.set({ status: v })} />
        <TenantFilter value={filters.get('tenantId')} onChange={(v) => filters.set({ tenantId: v })} />
      </div>
      <TopupsTable tenantId={filters.get('tenantId') || undefined} status={filters.get('status') as ApprovalStatus | ''} />
      <CreateTopupDialog open={createOpen} onOpenChange={setCreateOpen} />
    </RequirePermission>
  );
}

export function AdjustmentsPage() {
  const filters = useUrlFilters(['status', 'tenantId'] as const, { status: 'pending' });
  const [createOpen, setCreateOpen] = useState(false);
  return (
    <RequirePermission permission="wallet.read">
      <PageHeader
        title="اصلاحیه‌های موجودی"
        description="افزایش یا کسر دستی موجودی که پس از تأیید ادمین دوم در دفتر کل ثبت می‌شود."
        actions={
          <Can permission="wallet.adjust.create">
            <Button onClick={() => setCreateOpen(true)}>
              <PlusIcon /> ثبت اصلاحیه
            </Button>
          </Can>
        }
      />
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center" role="search">
        <StatusFilter value={filters.get('status')} onChange={(v) => filters.set({ status: v })} />
        <TenantFilter value={filters.get('tenantId')} onChange={(v) => filters.set({ tenantId: v })} />
      </div>
      <AdjustmentsTable tenantId={filters.get('tenantId') || undefined} status={filters.get('status') as ApprovalStatus | ''} />
      <CreateAdjustmentDialog open={createOpen} onOpenChange={setCreateOpen} />
    </RequirePermission>
  );
}
