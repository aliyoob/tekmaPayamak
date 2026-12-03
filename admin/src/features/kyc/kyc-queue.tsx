'use client';

import { keepPreviousData } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { ArrowLeftIcon, UsersRoundIcon } from 'lucide-react';
import Link from 'next/link';
import { useListKycCases } from '@/api/kyc/kyc/kyc';
import type { AccountType, KycCaseSummary, KycQueueFilter, KycRiskFlag } from '@/api/kyc/model';
import { RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { KycLevelBadge, StatusBadge } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { Badge } from '@/components/ui/badge';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { WaitingTime } from '@/features/support/common';
import { useNow } from '@/hooks/use-now';
import { useUrlFilters } from '@/hooks/use-url-filters';
import { kycLevelLabel, kycStatusLabel, kycStatusTone, optionsOf } from '@/lib/labels';
import { accountTypeLabel, kycQueueFilterLabel, kycRiskFlagLabel } from '@/lib/labels-kyc';
import { ReasonText, RiskFlagChips } from './common';

/** The level the case is about: the requested one, or level 1 for an unverified account. */
export function requestedLevel(s: Pick<KycCaseSummary, 'reviewLevel' | 'kycStatus' | 'kycLevel'>): number | null {
  if (s.reviewLevel) return s.reviewLevel;
  if (s.kycStatus !== 'verified') return Math.max(1, s.kycLevel);
  return null;
}

function columns(now: number): ColumnDef<KycCaseSummary>[] {
  return [
    {
      header: 'مشتری',
      cell: ({ row: { original: s } }) => (
        <div className="flex flex-col">
          <Link href={`/kyc/${s.tenantId}`} className="font-medium text-primary hover:underline">
            {s.tenantName}
          </Link>
          <span className="text-xs text-muted-foreground">{accountTypeLabel[s.accountType]}</span>
        </div>
      ),
    },
    {
      header: 'سطح درخواستی',
      cell: ({ row: { original: s } }) => {
        const want = requestedLevel(s);
        return (
          <div className="flex flex-col items-start gap-1 text-sm">
            {want ? <span className="font-medium">{kycLevelLabel(want)}</span> : <span className="text-muted-foreground">—</span>}
            <span className="text-xs text-muted-foreground">فعلی: {kycLevelLabel(s.kycLevel)}</span>
          </div>
        );
      },
    },
    {
      header: 'وضعیت',
      cell: ({ row: { original: s } }) => (
        <div className="flex flex-col items-start gap-1">
          <span className="flex flex-wrap items-center gap-1">
            <StatusBadge tone={kycStatusTone[s.kycStatus]}>{kycStatusLabel[s.kycStatus]}</StatusBadge>
            <KycLevelBadge level={s.kycLevel} />
          </span>
          {s.reviewRequested && <span className="text-xs text-muted-foreground">درخواست بررسی مشتری</span>}
          {s.firstApprovalBy && (
            <Badge variant="outline" className="border-info/40 font-normal text-info">
              در انتظار تأیید دوم
            </Badge>
          )}
        </div>
      ),
    },
    { header: 'پرچم‌های ریسک', cell: ({ row: { original: s } }) => <RiskFlagChips flags={s.riskFlags} />, meta: { className: 'hidden lg:table-cell' } },
    { header: 'آخرین دلیل', cell: ({ row: { original: s } }) => <ReasonText reason={s.reason} />, meta: { className: 'hidden md:table-cell' } },
    {
      header: 'زمان انتظار',
      cell: ({ row: { original: s } }) => <WaitingTime since={s.waitingSince} now={now} label="در انتظار از" />,
    },
    {
      id: 'open',
      header: () => <span className="sr-only">پرونده</span>,
      cell: ({ row: { original: s } }) => (
        <Link href={`/kyc/${s.tenantId}`} className="inline-flex items-center gap-1 text-sm text-primary hover:underline" aria-label={`پرونده ${s.tenantName}`}>
          پرونده <ArrowLeftIcon className="size-3.5 ltr:rotate-180" />
        </Link>
      ),
      meta: { className: 'w-20' },
    },
  ];
}

export function KycQueuePage() {
  const filters = useUrlFilters(['status', 'level', 'accountType', 'flag'] as const, { status: 'queue' });
  // An explicitly cleared status is the API's `all` (the default is `queue`).
  const status = (filters.get('status') || 'all') as KycQueueFilter;
  const level = filters.get('level');
  const accountType = filters.get('accountType') as AccountType | '';
  const flag = filters.get('flag') as KycRiskFlag | '';
  const pager = useCursorPagination(`${status}|${level}|${accountType}|${flag}`);
  const now = useNow();
  // The queue never loads case files: every case view is audited.
  const q = useListKycCases(
    {
      status,
      ...(level ? { level: Number(level) } : {}),
      ...(accountType ? { accountType } : {}),
      ...(flag ? { flag } : {}),
      cursor: pager.cursor,
      limit: 50,
    },
    { query: { placeholderData: keepPreviousData, refetchInterval: 60_000 } },
  );

  return (
    <RequirePermission permission="tenants.kyc">
      <PageHeader
        title="صف احراز هویت"
        description="پرونده‌هایی که تصمیم کارشناس می‌خواهند، قدیمی‌ترین اول. باز کردن هر پرونده (کد ملی و تاریخ تولد) در لاگ ممیزی ثبت می‌شود."
      />
      <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center" role="search" aria-label="فیلتر صف احراز هویت">
        <Select value={status} onValueChange={(v) => filters.set({ status: v === 'all' ? '' : v })}>
          <SelectTrigger className="w-full sm:w-64" aria-label="وضعیت پرونده">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {optionsOf(kycQueueFilterLabel).map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={level || 'any'} onValueChange={(v) => filters.set({ level: v === 'any' ? '' : v })}>
          <SelectTrigger className="w-full sm:w-36" aria-label="سطح فعلی">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="any">همه سطح‌ها</SelectItem>
            {[0, 1, 2].map((l) => (
              <SelectItem key={l} value={String(l)}>
                {kycLevelLabel(l)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={accountType || 'any'} onValueChange={(v) => filters.set({ accountType: v === 'any' ? '' : v })}>
          <SelectTrigger className="w-full sm:w-36" aria-label="نوع حساب">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="any">حقیقی و حقوقی</SelectItem>
            {optionsOf(accountTypeLabel).map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={flag || 'any'} onValueChange={(v) => filters.set({ flag: v === 'any' ? '' : v })}>
          <SelectTrigger className="w-full sm:w-56" aria-label="پرچم ریسک">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="any">همه (با یا بدون پرچم)</SelectItem>
            {optionsOf(kycRiskFlagLabel).map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <DataTable
        caption="صف پرونده‌های احراز هویت"
        columns={columns(now)}
        data={q.data?.items}
        isLoading={q.isPending}
        error={q.error}
        onRetry={() => void q.refetch()}
        getRowId={(s) => s.tenantId}
        emptyTitle={status === 'queue' ? 'پرونده‌ای در انتظار بررسی نیست' : 'پرونده‌ای پیدا نشد'}
        emptyDescription={
          status === 'queue' && !level && !accountType && !flag
            ? 'استعلام‌های خودکار بقیه حساب‌ها را بدون دخالت کارشناس تأیید کرده‌اند.'
            : 'فیلترها را تغییر دهید.'
        }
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
      <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
        <UsersRoundIcon className="size-3.5" aria-hidden />
        مدارکی که ادمین در صفحه مشتری بارگذاری می‌کند همچنان از زبانه «احراز هویت» همان مشتری بررسی می‌شوند.
      </p>
    </RequirePermission>
  );
}
