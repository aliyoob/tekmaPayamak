'use client';

import {
  ActivityIcon,
  ArrowLeftIcon,
  CircleHelpIcon,
  ClipboardListIcon,
  FileCheck2Icon,
  LifeBuoyIcon,
  ReceiptIcon,
  ServerCogIcon,
  UserCheckIcon,
  WalletIcon,
  type LucideIcon,
} from 'lucide-react';
import Link from 'next/link';
import { useListProviderAccounts } from '@/api/core/provider-accounts/provider-accounts';
import { useListTemplates } from '@/api/core/templates/templates';
import { useListAdjustments, useListTopups } from '@/api/core/wallet/wallet';
import { useListKycCases } from '@/api/kyc/kyc/kyc';
import { useListAmbiguousMessages } from '@/api/messaging/messages/messages';
import { useListLineRequests } from '@/api/support/line-requests/line-requests';
import { useListSupportTickets } from '@/api/support/tickets/tickets';
import { EmptyState } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, Money, StatusBadge } from '@/components/common/values';
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Skeleton } from '@/components/ui/skeleton';
import { useCan } from '@/features/auth/session';
import { formatLongDate, toPersianDigits } from '@/lib/format';
import { circuitStateLabel, circuitStateTone, providerKindLabel } from '@/lib/labels';

/** Count of a queue; bounded by the page size (200 = API maximum). */
function QueueCard({
  title,
  href,
  icon: Icon,
  count,
  more,
  loading,
  hint,
}: {
  title: string;
  href: string;
  icon: LucideIcon;
  count: number | undefined;
  more?: boolean;
  loading: boolean;
  hint: string;
}) {
  return (
    <Card className="gap-3">
      <CardHeader>
        <CardDescription className="flex items-center gap-2">
          <Icon className="size-4" aria-hidden /> {title}
        </CardDescription>
        <CardTitle className="text-3xl tabular-nums">
          {loading ? <Skeleton className="h-8 w-12" /> : `${toPersianDigits(count ?? 0)}${more ? '+' : ''}`}
        </CardTitle>
        <CardAction>
          <Link href={href} className="inline-flex items-center gap-1 text-sm text-primary hover:underline">
            بررسی <ArrowLeftIcon className="size-3.5 ltr:rotate-180" />
          </Link>
        </CardAction>
      </CardHeader>
      <CardContent className="text-xs text-muted-foreground">{hint}</CardContent>
    </Card>
  );
}

export function Dashboard() {
  const { me, can } = useCan();
  const kyc = useListKycCases({ status: 'queue', limit: 200 }, { query: { enabled: can('tenants.kyc') } });
  const topups = useListTopups({ status: 'pending', limit: 200 }, { query: { enabled: can('wallet.read') } });
  const adjustments = useListAdjustments({ status: 'pending', limit: 200 }, { query: { enabled: can('wallet.read') } });
  const templates = useListTemplates({ status: 'pending', limit: 200 }, { query: { enabled: can('templates.read') } });
  const providers = useListProviderAccounts(undefined, { query: { enabled: can('providers.read') } });
  const ambiguous = useListAmbiguousMessages({ limit: 200 }, { query: { enabled: can('messages.read') } });
  const tickets = useListSupportTickets({ status: 'open', limit: 200 }, { query: { enabled: can('support.manage') } });
  const lineRequests = useListLineRequests({ open: true, limit: 200 }, { query: { enabled: can('support.manage') } });

  const queues = [
    can('tenants.kyc') && {
      key: 'kyc',
      title: 'پرونده‌های احراز هویت در صف',
      href: '/kyc',
      icon: UserCheckIcon,
      q: kyc,
      hint: 'بررسی دستی، درخواست سطح ۲ و تأیید دوم حساب‌های حقوقی.',
    },
    can('wallet.read') && {
      key: 'topups',
      title: 'شارژهای در انتظار تأیید',
      href: '/topups',
      icon: WalletIcon,
      q: topups,
      hint: 'تأیید با ادمینی غیر از ثبت‌کننده (چهارچشم).',
    },
    can('wallet.read') && {
      key: 'adj',
      title: 'اصلاحیه‌های در انتظار تأیید',
      href: '/adjustments',
      icon: ReceiptIcon,
      q: adjustments,
      hint: 'افزایش یا کسر دستی موجودی.',
    },
    can('messages.read') && {
      key: 'ambiguous',
      title: 'پیام‌های نامشخص',
      href: '/ambiguous',
      icon: CircleHelpIcon,
      q: ambiguous,
      hint: 'ارسال‌هایی که معلوم نیست رسیده‌اند؛ مبلغشان تا تصمیم رزرو است.',
    },
    can('support.manage') && {
      key: 'tickets',
      title: 'تیکت‌های در انتظار پاسخ',
      href: '/tickets',
      icon: LifeBuoyIcon,
      q: tickets,
      hint: 'پرسش‌های مشتریان که هنوز پاسخ نگرفته‌اند.',
    },
    can('support.manage') && {
      key: 'line-requests',
      title: 'درخواست‌های خط باز',
      href: '/line-requests',
      icon: ClipboardListIcon,
      q: lineRequests,
      hint: 'خط اختصاصی و تبدیل به خدماتی در دست پیگیری.',
    },
    can('templates.read') && {
      key: 'tpl',
      title: 'الگوهای در انتظار بازبینی',
      href: '/templates',
      icon: FileCheck2Icon,
      q: templates,
      hint: 'الگوهای OTP و متنی مشتریان.',
    },
  ].filter(Boolean) as {
    key: string;
    title: string;
    href: string;
    icon: LucideIcon;
    q: { isPending: boolean; data?: { items: unknown[]; nextCursor?: string | null } };
    hint: string;
  }[];

  return (
    <>
      <PageHeader title={`سلام، ${me?.admin.name ?? ''}`} description={formatLongDate(new Date())} />

      {queues.length > 0 && (
        <section aria-labelledby="queues-title" className="flex flex-col gap-3">
          <h2 id="queues-title" className="text-base font-semibold">
            کارهای در انتظار
          </h2>
          <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {queues.map(({ key, q, ...rest }) => (
              <QueueCard key={key} {...rest} loading={q.isPending} count={q.data?.items.length} more={!!q.data?.nextCursor} />
            ))}
          </div>
        </section>
      )}

      {can('providers.read') && (
        <section aria-labelledby="providers-title" className="flex flex-col gap-3">
          <h2 id="providers-title" className="flex items-center gap-2 text-base font-semibold">
            <ServerCogIcon className="size-4" aria-hidden /> وضعیت ارائه‌دهنده‌ها
          </h2>
          <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
            {providers.isPending
              ? Array.from({ length: 4 }, (_, i) => <Skeleton key={i} className="h-36 rounded-xl" />)
              : providers.data?.items.map((p) => (
                  <Card key={p.id} className="gap-3">
                    <CardHeader>
                      <CardTitle className="text-base">
                        <Link href={`/providers/${p.id}`} className="hover:underline">
                          {p.name}
                        </Link>
                      </CardTitle>
                      <CardDescription>{providerKindLabel[p.kind]}</CardDescription>
                    </CardHeader>
                    <CardContent className="flex flex-col gap-2 text-sm">
                      <div className="flex flex-wrap gap-1.5">
                        {p.status === 'disabled' ? (
                          <StatusBadge tone="neutral">غیرفعال</StatusBadge>
                        ) : (
                          <StatusBadge tone={circuitStateTone[p.circuit ?? 'closed']}>{circuitStateLabel[p.circuit ?? 'closed']}</StatusBadge>
                        )}
                        {p.lastCheck && (
                          <StatusBadge tone={p.lastCheck.ok ? 'success' : 'danger'}>{p.lastCheck.ok ? 'آزمون موفق' : 'آزمون ناموفق'}</StatusBadge>
                        )}
                      </div>
                      <div className="flex justify-between text-muted-foreground">
                        <span>اعتبار</span>
                        <Money rial={p.lastBalance} className="text-foreground" />
                      </div>
                      <div className="flex justify-between text-muted-foreground">
                        <span>آخرین بررسی</span>
                        <DateTime value={p.lastCheck?.checkedAt} relative />
                      </div>
                    </CardContent>
                  </Card>
                ))}
          </div>
        </section>
      )}

      <section aria-labelledby="traffic-title" className="flex flex-col gap-3">
        <h2 id="traffic-title" className="flex items-center gap-2 text-base font-semibold">
          <ActivityIcon className="size-4" aria-hidden /> ترافیک و درآمد امروز
        </h2>
        <EmptyState
          icon={ActivityIcon}
          title="به‌زودی"
          description="ارسال امروز، نرخ تحویل به تفکیک ارائه‌دهنده و اپراتور، عمق صف‌ها و درآمد و هزینه پس از اضافه شدن endpoint آمار (گزارش‌ها) به Admin API نمایش داده می‌شوند. تا آن زمان، پیشرفت هر ارسال در «درخواست‌های ارسال» دیده می‌شود."
        />
      </section>
    </>
  );
}
