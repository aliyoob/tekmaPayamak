'use client';

import { keepPreviousData } from '@tanstack/react-query';
import { ChevronDownIcon, SearchIcon } from 'lucide-react';
import { Fragment, useState } from 'react';
import { useListAdmins } from '@/api/core/admins/admins';
import { useListAuditLogs } from '@/api/core/audit/audit';
import type { AuditLog, ListAuditLogsParams } from '@/api/core/model';
import { RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, Mono } from '@/components/common/values';
import { CursorPager, useCursorPagination } from '@/components/data-table/data-table';
import { DateRangeFilter, dayRangeToParams } from '@/components/forms/inputs';
import { EmptyState, QueryError } from '@/components/common/feedback';
import { Button } from '@/components/ui/button';
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Skeleton } from '@/components/ui/skeleton';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { useCan } from '@/features/auth/session';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { useUrlFilters } from '@/hooks/use-url-filters';
import { auditActorTypeLabel } from '@/lib/labels';
import { cn } from '@/lib/utils';

/** Persian names for the entity types core writes (unknown ones are shown as is). */
export const entityTypeLabel: Record<string, string> = {
  tenant: 'مشتری',
  api_key: 'کلید API',
  line: 'خط',
  provider_account: 'حساب ارائه‌دهنده',
  topup: 'شارژ',
  adjustment: 'اصلاحیه',
  price_list: 'تعرفه',
  tax_rate: 'نرخ مالیات',
  template: 'الگو',
  admin: 'ادمین',
  settings: 'تنظیمات',
};

function JsonBlock({ title, value }: { title: string; value: Record<string, unknown> | null | undefined }) {
  return (
    <div className="flex min-w-0 flex-1 flex-col gap-1">
      <span className="text-xs text-muted-foreground">{title}</span>
      <pre dir="ltr" className="max-h-64 overflow-auto rounded-md bg-muted p-2 text-start text-xs">
        {value ? JSON.stringify(value, null, 2) : '—'}
      </pre>
    </div>
  );
}

function changedKeys(before: Record<string, unknown> | null | undefined, after: Record<string, unknown> | null | undefined) {
  if (!before || !after) return [];
  const keys = new Set([...Object.keys(before), ...Object.keys(after)]);
  return [...keys].filter((k) => JSON.stringify(before[k]) !== JSON.stringify(after[k]));
}

/** Audit entries; `fixed` pins filters (e.g. one tenant's history). */
export function AuditTable({ fixed = {}, filters = {} }: { fixed?: Partial<ListAuditLogsParams>; filters?: Partial<ListAuditLogsParams> }) {
  const params = { ...filters, ...fixed };
  const pager = useCursorPagination(JSON.stringify(params));
  const q = useListAuditLogs({ ...params, cursor: pager.cursor, limit: 50 }, { query: { placeholderData: keepPreviousData } });
  const [open, setOpen] = useState<string | null>(null);

  if (q.error) return <QueryError error={q.error} onRetry={() => void q.refetch()} />;

  return (
    <div className="flex flex-col gap-3">
      <div className="overflow-hidden rounded-xl border bg-card">
        <Table>
          <caption className="sr-only">لاگ ممیزی</caption>
          <TableHeader>
            <TableRow className="bg-muted/40 hover:bg-muted/40">
              <TableHead>زمان</TableHead>
              <TableHead>انجام‌دهنده</TableHead>
              <TableHead>عملیات</TableHead>
              <TableHead className="hidden md:table-cell">موجودیت</TableHead>
              <TableHead className="hidden lg:table-cell">IP</TableHead>
              <TableHead>
                <span className="sr-only">جزئیات</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {q.isPending
              ? Array.from({ length: 8 }, (_, i) => (
                  <TableRow key={i} aria-hidden>
                    {Array.from({ length: 6 }, (__, j) => (
                      <TableCell key={j}>
                        <Skeleton className="h-4 w-24" />
                      </TableCell>
                    ))}
                  </TableRow>
                ))
              : q.data?.items.map((e: AuditLog) => {
                  const expanded = open === e.id;
                  const detailsId = `audit-${e.id}`;
                  const changed = changedKeys(e.before, e.after);
                  return (
                    <Fragment key={e.id}>
                      <TableRow>
                        <TableCell>
                          <DateTime value={e.createdAt} />
                        </TableCell>
                        <TableCell>
                          <div className="flex flex-col">
                            <span>{e.actorName ?? auditActorTypeLabel[e.actorType]}</span>
                            {e.actorName && <span className="text-xs text-muted-foreground">{auditActorTypeLabel[e.actorType]}</span>}
                          </div>
                        </TableCell>
                        <TableCell>
                          <Mono className="text-xs">{e.action}</Mono>
                        </TableCell>
                        <TableCell className="hidden md:table-cell">
                          <div className="flex flex-col">
                            <span>{entityTypeLabel[e.entityType] ?? e.entityType}</span>
                            {e.entityId && <Mono className="text-xs text-muted-foreground">{e.entityId.slice(0, 8)}</Mono>}
                          </div>
                        </TableCell>
                        <TableCell className="hidden lg:table-cell">{e.ip ? <Mono className="text-xs">{e.ip}</Mono> : '—'}</TableCell>
                        <TableCell className="text-end">
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            aria-expanded={expanded}
                            aria-controls={detailsId}
                            aria-label="نمایش جزئیات"
                            onClick={() => setOpen(expanded ? null : e.id)}
                          >
                            <ChevronDownIcon className={cn('transition-transform', expanded && 'rotate-180')} />
                          </Button>
                        </TableCell>
                      </TableRow>
                      {expanded && (
                        <TableRow id={detailsId} className="bg-muted/20 hover:bg-muted/20">
                          <TableCell colSpan={6} className="whitespace-normal">
                            <div className="flex flex-col gap-3 py-2">
                              {changed.length > 0 && (
                                <p className="text-xs">
                                  فیلدهای تغییرکرده: <Mono>{changed.join(', ')}</Mono>
                                </p>
                              )}
                              <div className="flex flex-col gap-3 md:flex-row">
                                <JsonBlock title="پیش از تغییر" value={e.before} />
                                <JsonBlock title="پس از تغییر" value={e.after} />
                              </div>
                              <p className="text-xs text-muted-foreground">
                                شناسه موجودیت: <Mono>{e.entityId ?? '—'}</Mono> · شناسه درخواست: <Mono>{e.requestId ?? '—'}</Mono>
                              </p>
                            </div>
                          </TableCell>
                        </TableRow>
                      )}
                    </Fragment>
                  );
                })}
          </TableBody>
        </Table>
      </div>
      {!q.isPending && q.data?.items.length === 0 && <EmptyState title="رویدادی پیدا نشد" />}
      <CursorPager
        page={pager.page}
        hasPrev={pager.hasPrev}
        nextCursor={q.data?.nextCursor}
        onPrev={pager.prev}
        onNext={pager.next}
        isFetching={q.isFetching}
      />
    </div>
  );
}

export function AuditPage() {
  const { can } = useCan();
  const filters = useUrlFilters(['action', 'entityType', 'entityId', 'actorId', 'from', 'to'] as const);
  const [action, setAction] = useState(filters.get('action'));
  const [entityId, setEntityId] = useState(filters.get('entityId'));
  const debAction = useDebouncedValue(action.trim());
  const debEntityId = useDebouncedValue(entityId.trim());
  const admins = useListAdmins({ limit: 200 }, { query: { enabled: can('admins.read'), staleTime: 5 * 60_000 } });
  const range = { from: filters.get('from') || null, to: filters.get('to') || null };

  return (
    <RequirePermission permission="audit.read">
      <PageHeader title="لاگ ممیزی" description="همه تغییرات ادمین‌ها و سامانه، با مقدار پیش و پس از تغییر (رمزها حذف شده‌اند)." />
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center" role="search" aria-label="فیلتر لاگ ممیزی">
        <InputGroup className="sm:max-w-56">
          <InputGroupInput
            aria-label="عملیات"
            placeholder="عملیات، مثلاً tenant.update"
            dir="ltr"
            value={action}
            onChange={(e) => {
              setAction(e.target.value);
              filters.set({ action: e.target.value.trim() });
            }}
          />
          <InputGroupAddon>
            <SearchIcon />
          </InputGroupAddon>
        </InputGroup>
        <Select value={filters.get('entityType') || 'all'} onValueChange={(v) => filters.set({ entityType: v === 'all' ? '' : v })}>
          <SelectTrigger className="w-full sm:w-44" aria-label="نوع موجودیت">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">همه موجودیت‌ها</SelectItem>
            {Object.entries(entityTypeLabel).map(([k, v]) => (
              <SelectItem key={k} value={k}>
                {v}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <InputGroup className="sm:max-w-64">
          <InputGroupInput
            aria-label="شناسه موجودیت"
            placeholder="شناسه موجودیت (UUID)"
            dir="ltr"
            value={entityId}
            onChange={(e) => {
              setEntityId(e.target.value);
              filters.set({ entityId: e.target.value.trim() });
            }}
          />
        </InputGroup>
        {can('admins.read') && (
          <Select value={filters.get('actorId') || 'all'} onValueChange={(v) => filters.set({ actorId: v === 'all' ? '' : v })}>
            <SelectTrigger className="w-full sm:w-48" aria-label="انجام‌دهنده">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">همه ادمین‌ها</SelectItem>
              {admins.data?.items.map((a) => (
                <SelectItem key={a.id} value={a.id}>
                  {a.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
        <DateRangeFilter value={range} onChange={(r) => filters.set({ from: r.from ?? '', to: r.to ?? '' })} />
      </div>
      <AuditTable
        filters={{
          action: debAction || undefined,
          entityType: filters.get('entityType') || undefined,
          entityId: debEntityId || undefined,
          actorId: filters.get('actorId') || undefined,
          ...dayRangeToParams(range),
        }}
      />
    </RequirePermission>
  );
}
