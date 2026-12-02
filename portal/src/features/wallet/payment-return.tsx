'use client';

import { useQueryClient } from '@tanstack/react-query';
import { AppLink, Button, Card, JalaliDate, Money, Skeleton, toPersianDigits } from '@tekma/ui';
import { CheckIcon, Clock3, CreditCard, FileText, RefreshCw, RotateCcw, SearchX, Wallet, XIcon } from 'lucide-react';
import { useEffect, useRef, type ReactNode } from 'react';
import { isApiError } from '@/api/fetcher';
import type { Payment } from '@/api/generated/model';
import { getGetWalletQueryKey, useGetWallet, useVerifyPayment } from '@/api/generated/wallet/wallet';
import { HeroIllustration } from '@/features/kyc/status-hero';
import { errorMessage } from '@/lib/errors';
import { failureMessage } from './labels';

function Row({ label, children, ltr }: { label: string; children: ReactNode; ltr?: boolean }) {
  return (
    <div className="flex items-center justify-between gap-4 py-3 text-sm">
      <dt className="text-muted-foreground">{label}</dt>
      <dd dir={ltr ? 'ltr' : undefined} className="min-w-0 truncate font-medium tabular-nums-fa">
        {children}
      </dd>
    </div>
  );
}

function Frame({ children }: { children: ReactNode }) {
  return (
    <Card className="mx-auto w-full max-w-lg overflow-hidden">
      <div className="flex flex-col items-center gap-5 p-6 text-center sm:p-10">{children}</div>
    </Card>
  );
}

const retryHref = (p: Payment) => `/wallet?topup=1&amount=${Math.round(p.amount / 10)}`;

/**
 * /wallet/payments/[id]/return — the gateway sends the browser back here.
 * Calls verifyPayment once on mount (the server asks the gateway; the URL's
 * status is never trusted) and shows paid / failed / pending.
 */
export function PaymentReturn({ paymentId }: { paymentId: string }) {
  const queryClient = useQueryClient();
  const verify = useVerifyPayment({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (p) => {
        if (p.status === 'paid') {
          void queryClient.invalidateQueries({ queryKey: getGetWalletQueryKey() });
          void queryClient.invalidateQueries({ queryKey: ['/portal/v1/wallet/ledger'] });
          void queryClient.invalidateQueries({ queryKey: ['/portal/v1/payments'] });
          void queryClient.invalidateQueries({ queryKey: ['/portal/v1/invoices'] });
          void queryClient.invalidateQueries({ queryKey: ['/portal/v1/notifications'] });
        }
      },
    },
  });
  const started = useRef(false);
  const { mutate } = verify;
  useEffect(() => {
    // Once per mount (StrictMode runs effects twice in development).
    if (started.current) return;
    started.current = true;
    mutate({ paymentId });
  }, [mutate, paymentId]);

  const p = verify.data;
  const paid = p?.status === 'paid';
  const wallet = useGetWallet({ query: { enabled: paid } });

  if (verify.isError) {
    const notFound = isApiError(verify.error) && verify.error.code === 'not_found';
    return (
      <Frame>
        <HeroIllustration tone="slate" icon={<SearchX />} />
        <div className="flex flex-col gap-2">
          <h1 className="text-xl font-black">{notFound ? 'پرداخت پیدا نشد' : 'وضعیت پرداخت معلوم نشد'}</h1>
          <p className="text-sm leading-7 text-muted-foreground">{notFound ? 'این پرداخت متعلق به حساب فعال شما نیست.' : errorMessage(verify.error)}</p>
        </div>
        <div className="flex w-full flex-col-reverse gap-2 sm:w-auto sm:flex-row">
          <Button variant="secondary" asChild>
            <AppLink href="/wallet?tab=payments">پرداخت‌ها</AppLink>
          </Button>
          {!notFound && (
            <Button onClick={() => verify.mutate({ paymentId })} loading={verify.isPending}>
              <RefreshCw />
              بررسی دوباره
            </Button>
          )}
        </div>
      </Frame>
    );
  }

  if (!p) {
    return (
      <Frame>
        <HeroIllustration tone="indigo" icon={<CreditCard />} pulse />
        <div className="flex flex-col items-center gap-2" role="status">
          <h1 className="text-xl font-black">در حال تأیید پرداخت…</h1>
          <p className="text-sm text-muted-foreground">نتیجه را از بانک می‌پرسیم؛ صفحه را نبندید.</p>
        </div>
        <div className="flex w-full max-w-xs flex-col gap-3" aria-hidden>
          <Skeleton className="h-4" />
          <Skeleton className="h-4 w-2/3" />
        </div>
      </Frame>
    );
  }

  if (paid) {
    return (
      <Frame>
        <HeroIllustration tone="green" icon={<CheckIcon strokeWidth={3} />} />
        <div className="flex flex-col items-center gap-2">
          <h1 className="text-xl font-black">پرداخت موفق بود</h1>
          <Money rial={p.amount} className="text-3xl font-black" />
          <p className="text-sm text-muted-foreground">به کیف پول شما اضافه شد.</p>
        </div>
        <dl className="w-full divide-y rounded-2xl border px-4 text-start">
          {p.refNumber && (
            <Row label="شماره مرجع" ltr>
              {toPersianDigits(p.refNumber)}
            </Row>
          )}
          {p.cardMasked && (
            <Row label="کارت" ltr>
              {toPersianDigits(p.cardMasked)}
            </Row>
          )}
          <Row label="زمان">
            <JalaliDate value={p.paidAt ?? p.createdAt} />
          </Row>
          <Row label="موجودی تازه">{wallet.data ? <Money rial={wallet.data.available} className="font-bold" /> : <Skeleton className="h-4 w-24" />}</Row>
        </dl>
        <div className="flex w-full flex-col-reverse gap-2 sm:flex-row sm:justify-center">
          {p.invoiceId && (
            <Button variant="secondary" asChild>
              <AppLink href={`/wallet/invoices/${p.invoiceId}`}>
                <FileText />
                مشاهده فاکتور
              </AppLink>
            </Button>
          )}
          <Button asChild>
            <AppLink href="/wallet">
              <Wallet />
              بازگشت به کیف پول
            </AppLink>
          </Button>
        </div>
      </Frame>
    );
  }

  if (p.status === 'pending') {
    return (
      <Frame>
        <HeroIllustration tone="amber" icon={<Clock3 />} pulse />
        <div className="flex flex-col items-center gap-2">
          <h1 className="text-xl font-black">در انتظار تأیید بانک</h1>
          <Money rial={p.amount} className="text-2xl font-black" />
          <p className="max-w-sm text-sm leading-7 text-muted-foreground">
            بانک هنوز پرداخت را تأیید نکرده است. اگر مبلغ از کارت کم شده، تا ۳۰ دقیقه خودکار بررسی می‌شود و در غیر این صورت به کارت برمی‌گردد.
          </p>
        </div>
        <div className="flex w-full flex-col-reverse gap-2 sm:flex-row sm:justify-center">
          <Button variant="secondary" asChild>
            <AppLink href="/wallet?tab=payments">پرداخت‌ها</AppLink>
          </Button>
          <Button onClick={() => verify.mutate({ paymentId })} loading={verify.isPending}>
            <RefreshCw />
            بررسی دوباره
          </Button>
        </div>
      </Frame>
    );
  }

  // failed, canceled, expired
  return (
    <Frame>
      <HeroIllustration tone={p.status === 'failed' ? 'rose' : 'slate'} icon={<XIcon strokeWidth={3} />} />
      <div className="flex flex-col items-center gap-2">
        <h1 className="text-xl font-black">
          {p.status === 'canceled' ? 'پرداخت لغو شد' : p.status === 'expired' ? 'مهلت پرداخت تمام شد' : 'پرداخت ناموفق بود'}
        </h1>
        <p className="max-w-sm text-sm leading-7 text-muted-foreground">
          {p.status === 'expired' ? 'این پرداخت انجام نشد.' : failureMessage(p.failureCode)} اگر مبلغی از کارت کم شده، طی ۷۲ ساعت به کارت برمی‌گردد.
        </p>
      </div>
      <div className="flex w-full flex-col-reverse gap-2 sm:flex-row sm:justify-center">
        <Button variant="secondary" asChild>
          <AppLink href="/wallet">بازگشت</AppLink>
        </Button>
        <Button asChild>
          <AppLink href={retryHref(p)}>
            <RotateCcw />
            تلاش دوباره
          </AppLink>
        </Button>
      </div>
    </Frame>
  );
}
