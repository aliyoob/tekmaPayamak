'use client';

import { AppLink, Button, Card, EmptyState, formatLongDate, formatNumber, formatRial, formatToman, Logo, Skeleton, toPersianDigits } from '@tekma/ui';
import { ChevronRight, FileX2, Printer } from 'lucide-react';
import { isApiError } from '@/api/fetcher';
import type { Party } from '@/api/generated/model';
import { useGetInvoice } from '@/api/generated/wallet/wallet';
import { errorMessage } from '@/lib/errors';

/** On paper: only the invoice, light colors, A4 margins (the shell and dark theme stay on screen). */
const PRINT_CSS = `
@media print {
  @page { size: A4; margin: 14mm; }
  :root, .dark { --background: #fff; --card: #fff; --foreground: #111; --card-foreground: #111; --muted: #f3f4f6; --muted-foreground: #555; --border: #d4d4d8; --primary: #3730a3; }
  body * { visibility: hidden !important; }
  #invoice-print, #invoice-print * { visibility: visible !important; }
  #invoice-print { position: absolute; inset: 0 0 auto 0; margin: 0; box-shadow: none !important; border: 0 !important; }
}`;

function PartyBlock({ title, party }: { title: string; party: Party }) {
  const rows: [string, string | null][] = [
    ['شناسه ملی', party.nationalId],
    ['کد اقتصادی', party.economicCode],
    ['کد پستی', party.postalCode],
  ];
  return (
    <section className="flex flex-col gap-3 rounded-2xl border p-4 print:rounded-none">
      <h2 className="text-xs font-bold text-muted-foreground">{title}</h2>
      <p className="text-[0.9375rem] font-bold">{party.name}</p>
      <dl className="grid grid-cols-2 gap-2 text-[0.8125rem]">
        {rows.map(([k, v]) => (
          <div key={k} className="flex flex-col gap-0.5">
            <dt className="text-muted-foreground">{k}</dt>
            <dd className="tabular-nums-fa">{v ? toPersianDigits(v) : '—'}</dd>
          </div>
        ))}
        <div className="col-span-2 flex flex-col gap-0.5">
          <dt className="text-muted-foreground">نشانی</dt>
          <dd className="leading-6">{party.address ?? '—'}</dd>
        </div>
      </dl>
    </section>
  );
}

/** /wallet/invoices/[id] — a printable invoice (rial, as on official invoices, with the toman total). */
export function InvoiceView({ invoiceId }: { invoiceId: string }) {
  const q = useGetInvoice(invoiceId);
  const inv = q.data;

  if (q.isError) {
    const notFound = isApiError(q.error) && q.error.code === 'not_found';
    return (
      <Card>
        <EmptyState
          icon={<FileX2 />}
          tone="slate"
          title={notFound ? 'فاکتور پیدا نشد' : 'فاکتور بارگذاری نشد'}
          description={notFound ? undefined : errorMessage(q.error)}
          action={
            <Button variant="secondary" asChild>
              <AppLink href="/wallet?tab=invoices">فاکتورها</AppLink>
            </Button>
          }
        />
      </Card>
    );
  }

  return (
    <>
      <style>{PRINT_CSS}</style>
      <div className="mx-auto flex w-full max-w-3xl items-center justify-between gap-3 print:hidden">
        <Button variant="ghost" asChild>
          <AppLink href="/wallet?tab=invoices">
            <ChevronRight className="ltr:rotate-180" />
            فاکتورها
          </AppLink>
        </Button>
        <Button onClick={() => window.print()} disabled={!inv}>
          <Printer />
          چاپ یا PDF
        </Button>
      </div>
      <article id="invoice-print" aria-busy={!inv} className="mx-auto w-full max-w-3xl rounded-card border bg-card p-5 shadow-card sm:p-10">
        <header className="flex flex-col gap-4 border-b pb-6 sm:flex-row sm:items-start sm:justify-between">
          <div className="flex flex-col gap-2">
            <Logo />
            <p className="text-xs text-muted-foreground">صورتحساب الکترونیکی فروش خدمات</p>
          </div>
          <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 text-[0.8125rem]">
            <dt className="text-muted-foreground">شماره</dt>
            <dd dir="ltr" className="text-right font-bold tabular-nums-fa">
              {inv ? toPersianDigits(inv.number) : <Skeleton className="h-4 w-24" />}
            </dd>
            <dt className="text-muted-foreground">تاریخ</dt>
            <dd className="font-medium">{inv ? formatLongDate(inv.issuedAt) : <Skeleton className="h-4 w-32" />}</dd>
            <dt className="text-muted-foreground">نوع</dt>
            <dd className="font-medium">پیش‌پرداخت</dd>
          </dl>
        </header>

        {inv ? (
          <>
            <div className="grid gap-4 py-6 sm:grid-cols-2">
              <PartyBlock title="فروشنده" party={inv.seller} />
              <PartyBlock title="خریدار" party={inv.buyer} />
            </div>
            <table className="w-full border-separate border-spacing-0 text-sm">
              <thead>
                <tr className="text-xs text-muted-foreground">
                  <th className="w-12 rounded-s-xl border-b bg-muted/60 px-3 py-2.5 text-start font-medium">ردیف</th>
                  <th className="border-b bg-muted/60 px-3 py-2.5 text-start font-medium">شرح</th>
                  <th className="rounded-e-xl border-b bg-muted/60 px-3 py-2.5 text-end font-medium">مبلغ (ریال)</th>
                </tr>
              </thead>
              <tbody>
                <tr>
                  <td className="border-b px-3 py-4 tabular-nums-fa">۱</td>
                  <td className="border-b px-3 py-4">{inv.description}</td>
                  <td className="border-b px-3 py-4 text-end tabular-nums-fa">{formatNumber(inv.amount)}</td>
                </tr>
              </tbody>
              <tfoot>
                <tr>
                  <td />
                  <td className="px-3 pt-4 text-end text-muted-foreground">جمع کل</td>
                  <td className="px-3 pt-4 text-end text-base font-black tabular-nums-fa">{formatRial(inv.amount)}</td>
                </tr>
                <tr>
                  <td />
                  <td />
                  <td className="px-3 pt-1 text-end text-xs text-muted-foreground">معادل {formatToman(inv.amount)}</td>
                </tr>
              </tfoot>
            </table>
            <footer className="mt-8 flex flex-col gap-2 border-t pt-5 text-xs leading-6 text-muted-foreground">
              {inv.refNumber && (
                <p>
                  شماره مرجع پرداخت:{' '}
                  <span dir="ltr" className="font-medium text-foreground tabular-nums-fa">
                    {toPersianDigits(inv.refNumber)}
                  </span>
                </p>
              )}
              <p>این مبلغ پیش‌پرداخت شارژ کیف پول است؛ مالیات بر ارزش افزوده و عوارض هنگام مصرف (ارسال پیامک) محاسبه و در صورتحساب مصرف درج می‌شود.</p>
            </footer>
          </>
        ) : (
          <div className="flex flex-col gap-4 py-6" aria-hidden>
            <div className="grid gap-4 sm:grid-cols-2">
              <Skeleton className="h-36 rounded-2xl" />
              <Skeleton className="h-36 rounded-2xl" />
            </div>
            <Skeleton className="h-24 rounded-xl" />
          </div>
        )}
      </article>
    </>
  );
}
