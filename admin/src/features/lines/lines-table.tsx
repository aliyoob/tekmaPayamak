'use client';

import { keepPreviousData } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { InboxIcon, MoreHorizontalIcon, PencilIcon, PlusIcon, RefreshCwIcon, SearchIcon, UserRoundCogIcon } from 'lucide-react';
import { useState } from 'react';
import { useListLines } from '@/api/core/lines/lines';
import type { Line, LineClass, LineStatus, LineType, ListLinesParams } from '@/api/core/model';
import { Can, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, Mono, StatusBadge } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { TenantName } from '@/components/forms/tenant-picker';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useCan } from '@/features/auth/session';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useUrlFilters } from '@/hooks/use-url-filters';
import { toEnglishDigits } from '@/lib/format';
import { lineClassLabel, lineStatusLabel, lineStatusTone, lineTypeLabel, optionsOf } from '@/lib/labels';
import { AssignForm, LineForm, SyncLinesForm } from './line-dialogs';
import { ProviderAccountNames, useProviderAccountsMap } from './provider-accounts-select';

type Dialogs = { kind: 'edit'; line: Line } | { kind: 'assign'; line: Line } | null;

function Assignment({ line }: { line: Line }) {
  if (line.tenantId) return <TenantName id={line.tenantId} />;
  if (line.shared) return <Badge variant="secondary">اشتراکی</Badge>;
  return <span className="text-muted-foreground">تخصیص‌نیافته</span>;
}

/** Lines list; `fixedFilters` pins filters (e.g. a tenant's lines on its page). */
export function LinesTable({ fixedFilters = {}, filters = {} }: { fixedFilters?: Partial<ListLinesParams>; filters?: Partial<ListLinesParams> }) {
  const { can } = useCan();
  const params = { ...filters, ...fixedFilters };
  const pager = useCursorPagination(JSON.stringify(params));
  const query = useListLines({ ...params, cursor: pager.cursor, limit: 25 }, { query: { placeholderData: keepPreviousData } });
  const [dialog, setDialog] = useState<Dialogs>(null);

  const columns: ColumnDef<Line>[] = [
    {
      header: 'شماره',
      cell: ({ row: { original: l } }) => (
        <div className="flex flex-col">
          <Mono className="text-sm font-medium">{l.number}</Mono>
          <span className="text-xs text-muted-foreground">
            {lineTypeLabel[l.type]} · {lineClassLabel[l.class]}
          </span>
        </div>
      ),
    },
    { header: 'وضعیت', cell: ({ row }) => <StatusBadge tone={lineStatusTone[row.original.status]}>{lineStatusLabel[row.original.status]}</StatusBadge> },
    ...(fixedFilters.tenantId ? [] : [{ header: 'تخصیص', cell: ({ row }) => <Assignment line={row.original} /> } as ColumnDef<Line>]),
    {
      header: 'دریافت',
      cell: ({ row }) =>
        row.original.inbound ? (
          <Tooltip>
            <TooltipTrigger asChild>
              <InboxIcon className="size-4 text-success" aria-label="دریافت پیام فعال" />
            </TooltipTrigger>
            <TooltipContent>پیام‌های دریافتی (و لغو۱۱) جمع‌آوری می‌شوند</TooltipContent>
          </Tooltip>
        ) : (
          <span className="text-muted-foreground" aria-label="دریافت پیام غیرفعال">
            —
          </span>
        ),
      meta: { className: 'hidden sm:table-cell' },
    },
    {
      header: 'ارائه‌دهنده‌ها',
      cell: ({ row }) => <ProviderAccountNames ids={row.original.providerAccountIds} />,
      meta: { className: 'hidden lg:table-cell' },
    },
    { header: 'انقضا', cell: ({ row }) => <DateTime value={row.original.expiresAt} dateOnly />, meta: { className: 'hidden md:table-cell' } },
    {
      id: 'actions',
      header: () => <span className="sr-only">عملیات</span>,
      cell: ({ row: { original: l } }) =>
        can('lines.write') ? (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" size="icon-sm" aria-label={`عملیات خط ${l.number}`}>
                <MoreHorizontalIcon />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={() => setDialog({ kind: 'edit', line: l })}>
                <PencilIcon /> ویرایش
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => setDialog({ kind: 'assign', line: l })}>
                <UserRoundCogIcon /> تخصیص
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        ) : null,
      meta: { className: 'w-12' },
    },
  ];

  return (
    <>
      <DataTable
        caption="خطوط"
        columns={columns}
        data={query.data?.items}
        isLoading={query.isPending}
        error={query.error}
        onRetry={() => void query.refetch()}
        getRowId={(l) => l.id}
        emptyTitle={fixedFilters.tenantId ? 'خطی به این مشتری اختصاص ندارد' : 'خطی پیدا نشد'}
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
      <Dialog open={!!dialog} onOpenChange={(o) => !o && setDialog(null)}>
        <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>
              {dialog?.kind === 'assign' ? 'تخصیص خط ' : 'ویرایش خط '}
              {dialog && <Mono>{dialog.line.number}</Mono>}
            </DialogTitle>
            <DialogDescription>
              {dialog?.kind === 'assign' ? 'خط می‌تواند اختصاصی یک مشتری، در مخزن اشتراکی یا بدون تخصیص باشد.' : 'فقط فیلدهای تغییرکرده ذخیره می‌شوند.'}
            </DialogDescription>
          </DialogHeader>
          {dialog?.kind === 'edit' && <LineForm line={dialog.line} onDone={() => setDialog(null)} />}
          {dialog?.kind === 'assign' && <AssignForm line={dialog.line} onDone={() => setDialog(null)} />}
        </DialogContent>
      </Dialog>
    </>
  );
}

function FilterSelect<T extends string>({
  label,
  value,
  onChange,
  labels,
}: {
  label: string;
  value: string;
  onChange: (v: string) => void;
  labels: Record<T, string>;
}) {
  return (
    <Select value={value || 'all'} onValueChange={(v) => onChange(v === 'all' ? '' : v)}>
      <SelectTrigger className="w-full sm:w-40" aria-label={label}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="all">{label}: همه</SelectItem>
        {optionsOf(labels).map((o) => (
          <SelectItem key={o.value} value={o.value}>
            {o.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

export function LinesPage() {
  const filters = useUrlFilters(['q', 'class', 'type', 'status', 'providerAccountId'] as const);
  const [q, setQ] = useState(filters.get('q'));
  const debouncedQ = useDebouncedValue(toEnglishDigits(q.trim()));
  const [dialog, setDialog] = useState<'create' | 'sync' | null>(null);
  const { accounts, allowed } = useProviderAccountsMap();

  return (
    <RequirePermission permission="lines.read">
      <PageHeader
        title="خطوط"
        description="موجودی شماره‌های فرستنده، کلاس، ارائه‌دهنده و تخصیص به مشتری."
        actions={
          <Can permission="lines.write">
            <Button variant="outline" onClick={() => setDialog('sync')}>
              <RefreshCwIcon /> همگام‌سازی از ارائه‌دهنده
            </Button>
            <Button onClick={() => setDialog('create')}>
              <PlusIcon /> افزودن خط
            </Button>
          </Can>
        }
      />
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center" role="search" aria-label="فیلتر خطوط">
        <InputGroup className="sm:max-w-56">
          <InputGroupInput
            aria-label="جست‌وجوی شماره"
            placeholder="بخشی از شماره"
            dir="ltr"
            inputMode="numeric"
            value={q}
            onChange={(e) => {
              setQ(e.target.value);
              filters.set({ q: toEnglishDigits(e.target.value.trim()) });
            }}
          />
          <InputGroupAddon>
            <SearchIcon />
          </InputGroupAddon>
        </InputGroup>
        <FilterSelect label="کلاس" value={filters.get('class')} onChange={(v) => filters.set({ class: v })} labels={lineClassLabel} />
        <FilterSelect label="نوع" value={filters.get('type')} onChange={(v) => filters.set({ type: v })} labels={lineTypeLabel} />
        <FilterSelect label="وضعیت" value={filters.get('status')} onChange={(v) => filters.set({ status: v })} labels={lineStatusLabel} />
        {allowed && (
          <Select value={filters.get('providerAccountId') || 'all'} onValueChange={(v) => filters.set({ providerAccountId: v === 'all' ? '' : v })}>
            <SelectTrigger className="w-full sm:w-48" aria-label="ارائه‌دهنده">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">ارائه‌دهنده: همه</SelectItem>
              {accounts.map((a) => (
                <SelectItem key={a.id} value={a.id}>
                  {a.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
      </div>
      <LinesTable
        filters={{
          q: debouncedQ || undefined,
          class: (filters.get('class') as LineClass) || undefined,
          type: (filters.get('type') as LineType) || undefined,
          status: (filters.get('status') as LineStatus) || undefined,
          providerAccountId: filters.get('providerAccountId') || undefined,
        }}
      />
      <Dialog open={!!dialog} onOpenChange={(o) => !o && setDialog(null)}>
        <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{dialog === 'sync' ? 'همگام‌سازی خطوط از ارائه‌دهنده' : 'افزودن خط'}</DialogTitle>
            <DialogDescription>
              {dialog === 'sync'
                ? 'فهرست خطوط حساب از ارائه‌دهنده خوانده می‌شود؛ ابتدا پیش‌نمایش را ببینید.'
                : 'خطی که ارائه‌دهنده در اختیار ما گذاشته را به موجودی اضافه کنید.'}
            </DialogDescription>
          </DialogHeader>
          {dialog === 'create' && <LineForm onDone={() => setDialog(null)} />}
          {dialog === 'sync' && <SyncLinesForm onDone={() => setDialog(null)} />}
        </DialogContent>
      </Dialog>
    </RequirePermission>
  );
}
