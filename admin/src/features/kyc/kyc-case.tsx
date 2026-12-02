'use client';

import { useMutation } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { Building2Icon, EyeIcon, EyeOffIcon, FileDownIcon, FingerprintIcon, ShieldCheckIcon, UserIcon, UsersIcon } from 'lucide-react';
import Link from 'next/link';
import { useState } from 'react';
import { toast } from 'sonner';
import { isApiError } from '@/api/fetcher';
import { exportKycCase, useGetKycCase } from '@/api/kyc/kyc/kyc';
import type { KycCase, KycCheck, KycCompany, KycConsent, KycPerson } from '@/api/kyc/model';
import { ConfirmDialog } from '@/components/common/dialogs';
import { Can, QueryError, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, DetailGrid, DetailItem, KycLevelBadge, Money, Mono, Muted, Phone, StatusBadge } from '@/components/common/values';
import { DataTable } from '@/components/data-table/data-table';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Skeleton } from '@/components/ui/skeleton';
import { saveBlob } from '@/lib/download';
import { errorMessage } from '@/lib/errors';
import { formatMobile, toPersianDigits } from '@/lib/format';
import { kycStatusLabel, kycStatusTone, kycLevelLabel } from '@/lib/labels';
import {
  accountTypeLabel,
  kycActorTypeLabel,
  kycCheckKindLabel,
  kycCheckOutcomeLabel,
  kycCheckOutcomeTone,
  kycCompanyStatusLabel,
  kycCompanyStatusTone,
  kycConsentKindLabel,
  kycHistoryActionLabel,
  kycPersonRoleLabel,
  kycReviewDecisionLabel,
  kycReviewDecisionTone,
  kycSubjectStatusLabel,
  kycSubjectStatusTone,
  maskNationalCode,
} from '@/lib/labels-kyc';
import { cn } from '@/lib/utils';
import { useCan } from '@/features/auth/session';
import { ReasonText, RiskFlagChips } from './common';
import { DecisionPanel, firstApproverName } from './decision-panel';
import { DocumentsCard, LivenessCard } from './kyc-documents';
import { requestedLevel } from './kyc-queue';

/** A national code or company id, masked until the reviewer asks to see it. */
function SensitiveValue({ value, label }: { value: string; label: string }) {
  const [shown, setShown] = useState(false);
  return (
    <span className="flex items-center gap-1">
      <Mono className="text-sm tracking-wider">{toPersianDigits(shown ? value : maskNationalCode(value))}</Mono>
      <Button
        type="button"
        variant="ghost"
        size="icon-xs"
        aria-label={shown ? `پنهان کردن ${label}` : `نمایش ${label}`}
        aria-pressed={shown}
        onClick={() => setShown((v) => !v)}
      >
        {shown ? <EyeOffIcon /> : <EyeIcon />}
      </Button>
    </span>
  );
}

function PersonCard({ person: p, kycCase: c }: { person: KycPerson; kycCase: KycCase }) {
  const mobileDiffers = p.mobile !== c.contactMobile;
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2 text-base">
          <UserIcon className="size-4" /> شخص ({kycPersonRoleLabel[p.role]})
          <StatusBadge tone={kycSubjectStatusTone[p.status]}>{kycSubjectStatusLabel[p.status]}</StatusBadge>
        </CardTitle>
        {p.reason && (
          <CardDescription>
            دلیل: <ReasonText reason={p.reason} className="text-destructive" />
          </CardDescription>
        )}
      </CardHeader>
      <CardContent>
        <DetailGrid className="lg:grid-cols-2">
          <DetailItem label="کد ملی">
            <SensitiveValue value={p.nationalCode} label="کد ملی" />
          </DetailItem>
          <DetailItem label="نام (از ثبت احوال)">{p.fullName ?? <Muted>ثبت احوال نامی برنگرداند</Muted>}</DetailItem>
          <DetailItem label="تاریخ تولد">
            <span className="tabular-nums">{toPersianDigits(p.birthDate)}</span>
          </DetailItem>
          <DetailItem label="موبایل (تطبیق شاهکار)">
            <span className="flex flex-col gap-0.5">
              <Phone value={p.mobile} />
              {mobileDiffers && <span className="text-xs text-warning">موبایل حساب: {formatMobile(c.contactMobile)}</span>}
            </span>
          </DetailItem>
          <DetailItem label="نشانی (از کد پستی)" className="sm:col-span-2">
            {p.address ? (
              <span className="flex flex-col gap-0.5">
                <span>
                  {p.address.province}، {p.address.city}، {p.address.line}
                </span>
                <span className="text-xs text-muted-foreground">
                  کد پستی <Mono>{toPersianDigits(p.address.postalCode)}</Mono>
                </span>
              </span>
            ) : null}
          </DetailItem>
          <DetailItem label="ثبت">
            <DateTime value={p.createdAt} />
          </DetailItem>
          <DetailItem label="تأیید">
            <DateTime value={p.verifiedAt} />
          </DetailItem>
        </DetailGrid>
      </CardContent>
    </Card>
  );
}

function CompanyCard({ company: co }: { company: KycCompany }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2 text-base">
          <Building2Icon className="size-4" /> شرکت
          <StatusBadge tone={kycSubjectStatusTone[co.status]}>{kycSubjectStatusLabel[co.status]}</StatusBadge>
          {co.companyStatus && <StatusBadge tone={kycCompanyStatusTone[co.companyStatus]}>ثبت: {kycCompanyStatusLabel[co.companyStatus]}</StatusBadge>}
        </CardTitle>
        {co.reason && (
          <CardDescription>
            دلیل: <ReasonText reason={co.reason} className="text-destructive" />
          </CardDescription>
        )}
      </CardHeader>
      <CardContent>
        <DetailGrid className="lg:grid-cols-2">
          <DetailItem label="شناسه ملی">
            <Mono className="text-sm">{toPersianDigits(co.nationalId)}</Mono>
          </DetailItem>
          <DetailItem label="نام ثبتی">{co.name}</DetailItem>
          <DetailItem label="شماره ثبت">{co.registrationNumber ? <Mono>{toPersianDigits(co.registrationNumber)}</Mono> : null}</DetailItem>
          <DetailItem label="کد اقتصادی">{co.economicCode ? <Mono>{toPersianDigits(co.economicCode)}</Mono> : null}</DetailItem>
          <DetailItem label="نماینده صاحب امضاست؟">
            {co.signatoryMatch === null ? (
              <Muted>نامعلوم</Muted>
            ) : co.signatoryMatch ? (
              <StatusBadge tone="success">بله (تطبیق خودکار)</StatusBadge>
            ) : (
              <StatusBadge tone="warning">خیر؛ روزنامه رسمی و معرفی‌نامه لازم است</StatusBadge>
            )}
          </DetailItem>
          <DetailItem label="کد پستی">{co.postalCode ? <Mono>{toPersianDigits(co.postalCode)}</Mono> : null}</DetailItem>
          <DetailItem label="نشانی ثبتی" className="sm:col-span-2">
            {co.address}
          </DetailItem>
        </DetailGrid>
      </CardContent>
    </Card>
  );
}

const checkColumns: ColumnDef<KycCheck>[] = [
  {
    header: 'استعلام',
    cell: ({ row: { original: k } }) => (
      <div className="flex flex-col">
        <span className="font-medium">{kycCheckKindLabel[k.kind]}</span>
        <Mono className="text-xs text-muted-foreground">{k.provider}</Mono>
      </div>
    ),
  },
  {
    header: 'نتیجه',
    cell: ({ row: { original: k } }) => (
      <div className="flex flex-col items-start gap-1">
        <span className="flex items-center gap-1">
          <StatusBadge tone={kycCheckOutcomeTone[k.outcome]}>{kycCheckOutcomeLabel[k.outcome]}</StatusBadge>
          {k.cached && (
            <Badge variant="outline" className="font-normal" title="پاسخ از حافظه ۲۴ ساعته؛ هزینه ندارد">
              از حافظه
            </Badge>
          )}
        </span>
        {k.reason && <ReasonText reason={k.reason} className="text-xs" />}
        {k.errorCode && <Mono className="text-xs text-muted-foreground">{k.errorCode}</Mono>}
      </div>
    ),
  },
  { header: 'هزینه', cell: ({ row: { original: k } }) => <Money rial={k.cost} />, meta: { className: 'hidden sm:table-cell' } },
  { header: 'زمان', cell: ({ row: { original: k } }) => <DateTime value={k.createdAt} /> },
];

const consentColumns: ColumnDef<KycConsent>[] = [
  { header: 'متن', cell: ({ row: { original: x } }) => kycConsentKindLabel[x.kind] },
  { header: 'نسخه', cell: ({ row: { original: x } }) => <Mono>{x.version}</Mono> },
  {
    header: 'IP و مرورگر',
    cell: ({ row: { original: x } }) => (
      <div className="flex max-w-56 flex-col">
        <Mono className="text-xs">{x.ip ?? '—'}</Mono>
        <span dir="ltr" className="truncate text-start text-xs text-muted-foreground" title={x.userAgent ?? undefined}>
          {x.userAgent ?? '—'}
        </span>
      </div>
    ),
    meta: { className: 'hidden md:table-cell' },
  },
  { header: 'پذیرش', cell: ({ row: { original: x } }) => <DateTime value={x.createdAt} /> },
];

function ReviewsAndHistory({ kycCase: c }: { kycCase: KycCase }) {
  return (
    <>
      <Card>
        <CardHeader>
          <CardTitle className="text-base">تصمیم‌های ادمین</CardTitle>
        </CardHeader>
        <CardContent>
          {c.reviews.length === 0 ? (
            <p className="text-sm text-muted-foreground">هنوز تصمیمی ثبت نشده است.</p>
          ) : (
            <ul className="flex flex-col gap-3" aria-label="تصمیم‌ها">
              {c.reviews.map((r) => (
                <li key={r.id} className="flex flex-col gap-1 rounded-lg border p-3 text-sm">
                  <span className="flex flex-wrap items-center gap-2">
                    <StatusBadge tone={kycReviewDecisionTone[r.decision]}>{kycReviewDecisionLabel[r.decision]}</StatusBadge>
                    {r.level ? <span>{kycLevelLabel(r.level)}</span> : null}
                    <span className="font-medium">{r.adminName ?? '—'}</span>
                  </span>
                  {r.reason && <ReasonText reason={r.reason} />}
                  {r.note && (
                    <p dir="auto" className="text-muted-foreground whitespace-pre-wrap">
                      {r.note}
                    </p>
                  )}
                  <DateTime value={r.createdAt} className="text-xs text-muted-foreground" />
                </li>
              ))}
            </ul>
          )}
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle className="text-base">تاریخچه</CardTitle>
          <CardDescription>رویدادهای احراز هویت این حساب، جدیدترین اول.</CardDescription>
        </CardHeader>
        <CardContent>
          {c.history.length === 0 ? (
            <p className="text-sm text-muted-foreground">رویدادی ثبت نشده است.</p>
          ) : (
            <ol className="relative flex flex-col gap-4 border-s ps-5" aria-label="تاریخچه پرونده">
              {c.history.map((h, i) => (
                <li key={`${h.createdAt}-${i}`} className="relative flex flex-col gap-0.5 text-sm">
                  <span aria-hidden className="absolute -start-[1.65rem] top-1.5 size-2.5 rounded-full bg-primary/60 ring-4 ring-background" />
                  <span className="font-medium">{kycHistoryActionLabel[h.action] ?? <Mono>{h.action}</Mono>}</span>
                  <span className="text-xs text-muted-foreground">
                    {kycActorTypeLabel[h.actorType]}
                    {h.actorName ? `: ${h.actorName}` : ''} · <DateTime value={h.createdAt} />
                  </span>
                  {h.after && Object.keys(h.after).length > 0 && (
                    <details className="text-xs">
                      <summary className="cursor-pointer text-muted-foreground">جزئیات</summary>
                      <pre dir="ltr" className="mt-1 overflow-x-auto rounded bg-muted/50 p-2 text-start">
                        {JSON.stringify(h.after, null, 2)}
                      </pre>
                    </details>
                  )}
                </li>
              ))}
            </ol>
          )}
        </CardContent>
      </Card>
    </>
  );
}

function ExportButton({ kycCase: c }: { kycCase: KycCase }) {
  const [open, setOpen] = useState(false);
  const exp = useMutation({
    mutationFn: () => exportKycCase(c.summary.tenantId),
    onSuccess: (data) => {
      const day = new Date().toISOString().slice(0, 10);
      saveBlob(new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' }), `kyc-export-${c.summary.tenantId.slice(0, 8)}-${day}.json`);
      toast.success('پرونده هویتی دریافت شد و در لاگ ممیزی ثبت شد.');
      setOpen(false);
    },
    onError: (e) => toast.error(errorMessage(e)),
    meta: { inlineErrors: true },
  });
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>
        <FileDownIcon /> خروجی برای مراجع
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={(o) => {
          setOpen(o);
          if (!o) exp.reset();
        }}
        title="خروجی پرونده هویتی"
        description={
          <div className="flex flex-col gap-2">
            <p>
              فایل شامل کد ملی، تاریخ تولد، مدارک ثبت‌شده، نتیجه استعلام‌ها و خلاصه سابقه ارسال «{c.summary.tenantName}» است و فقط برای درخواست رسمی مراجع (پلیس
              فتا یا اپراتور) استفاده می‌شود.
            </p>
            <p className="font-medium">دریافت آن با نام شما در لاگ ممیزی ثبت می‌شود.</p>
          </div>
        }
        confirmLabel="دریافت خروجی"
        pending={exp.isPending}
        error={exp.error}
        onConfirm={() => exp.mutate()}
      />
    </>
  );
}

function CaseBody({ kycCase: c }: { kycCase: KycCase }) {
  const s = c.summary;
  const want = requestedLevel(s);
  const firstName = firstApproverName(c);
  return (
    <>
      <PageHeader
        breadcrumbs={[{ label: 'صف احراز هویت', href: '/kyc' }, { label: s.tenantName }]}
        title={s.tenantName}
        description={
          <span>
            {accountTypeLabel[s.accountType]}
            {c.legalName && c.legalName !== s.tenantName ? ` · نام رسمی: ${c.legalName}` : ''} · موبایل حساب <Phone value={c.contactMobile} />
          </span>
        }
        meta={
          <>
            <StatusBadge tone={kycStatusTone[s.kycStatus]}>{kycStatusLabel[s.kycStatus]}</StatusBadge>
            <KycLevelBadge level={s.kycLevel} />
            {want && <Badge variant="secondary">درخواست: {kycLevelLabel(want)}</Badge>}
            <RiskFlagChips flags={s.riskFlags} />
          </>
        }
        actions={
          <>
            <Can permission="kyc.export">
              <ExportButton kycCase={c} />
            </Can>
            <Button variant="ghost" asChild>
              <Link href={`/tenants/${s.tenantId}?tab=kyc`}>صفحه مشتری</Link>
            </Button>
          </>
        }
      />

      <Alert>
        <ShieldCheckIcon />
        <AlertDescription>
          این صفحه کد ملی و تاریخ تولد را رمزگشایی‌شده نشان می‌دهد؛ این مشاهده و هر مشاهده مدرک با نام شما در لاگ ممیزی ثبت می‌شود.
        </AlertDescription>
      </Alert>

      {s.firstApprovalBy && (
        <Alert className="border-info/50">
          <UsersIcon className="text-info" />
          <AlertTitle>در انتظار تأیید دوم</AlertTitle>
          <AlertDescription>
            تأیید اول توسط {firstName ?? 'ادمین دیگری'} ثبت شده است. سطح ۲ حساب حقوقی با تأیید یک ادمین مستقل دیگر داده می‌شود.
          </AlertDescription>
        </Alert>
      )}

      <div className="grid items-start gap-4 lg:grid-cols-3">
        <div className="flex flex-col gap-4 lg:col-span-2">
          {c.person ? (
            <PersonCard person={c.person} kycCase={c} />
          ) : (
            <Card>
              <CardHeader>
                <CardTitle className="flex items-center gap-2 text-base">
                  <FingerprintIcon className="size-4" /> شخص
                </CardTitle>
                <CardDescription>مشتری هنوز اطلاعات هویتی را در پنل ارسال نکرده است.</CardDescription>
              </CardHeader>
            </Card>
          )}
          {c.company && <CompanyCard company={c.company} />}
          <Card>
            <CardHeader>
              <CardTitle className="text-base">استعلام‌ها</CardTitle>
              <CardDescription>هر استعلام با نتیجه، دلیل و هزینه؛ جدیدترین اول.</CardDescription>
            </CardHeader>
            <CardContent>
              <DataTable caption="استعلام‌های پرونده" columns={checkColumns} data={c.checks} getRowId={(k) => k.id} emptyTitle="استعلامی انجام نشده است" />
            </CardContent>
          </Card>
          <DocumentsCard kycCase={c} />
          <LivenessCard kycCase={c} />
          <Card>
            <CardHeader>
              <CardTitle className="text-base">رضایت‌نامه‌ها</CardTitle>
            </CardHeader>
            <CardContent>
              <DataTable
                caption="رضایت‌نامه‌های پذیرفته‌شده"
                columns={consentColumns}
                data={c.consents}
                getRowId={(x) => x.id}
                emptyTitle="رضایت‌نامه‌ای ثبت نشده است"
              />
            </CardContent>
          </Card>
        </div>
        <div className={cn('flex flex-col gap-4 lg:sticky lg:top-20')}>
          <DecisionPanel key={`${s.kycStatus}-${s.kycLevel}-${s.firstApprovalBy ?? ''}-${s.reviewRequested}`} kycCase={c} />
          <ReviewsAndHistory kycCase={c} />
        </div>
      </div>
    </>
  );
}

export function KycCasePage({ tenantId }: { tenantId: string }) {
  // Loaded only when the case is opened, never refreshed in the background: every load is an audited view.
  const { can } = useCan();
  const q = useGetKycCase(tenantId, {
    query: { enabled: can('tenants.kyc'), staleTime: Infinity, gcTime: 0, refetchOnWindowFocus: false, refetchOnReconnect: false },
  });
  return (
    <RequirePermission permission="tenants.kyc">
      {q.isPending ? (
        <div className="flex flex-col gap-4">
          <Skeleton className="h-10 w-72" />
          <div className="grid gap-4 lg:grid-cols-3">
            <Skeleton className="h-96 w-full lg:col-span-2" />
            <Skeleton className="h-96 w-full" />
          </div>
        </div>
      ) : q.error ? (
        <QueryError error={q.error} onRetry={isApiError(q.error) && q.error.status === 404 ? undefined : () => void q.refetch()} />
      ) : (
        <CaseBody kycCase={q.data} />
      )}
    </RequirePermission>
  );
}
