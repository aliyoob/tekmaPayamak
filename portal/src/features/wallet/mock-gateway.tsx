'use client';

import { Badge, Button, Card, formatToman, LogoMark, Skeleton } from '@tekma/ui';
import { CheckIcon, Clock3, FlaskConical, LockKeyhole, TriangleAlert, XIcon } from 'lucide-react';
import { useRouter } from 'next/navigation';
import { useEffect, useState } from 'react';
import type { GatewayOutcome } from '@/mocks/seed-wallet';

interface GatewayView {
  token: string;
  paymentId: string;
  amount: number;
  outcome: GatewayOutcome | null;
  status: string;
  returnUrl: string;
}

const API = '/portal/v1/_mock/gateway';

/**
 * The dev-only "bank page" of mock mode (src/mocks/seed-wallet.ts): shows
 * the amount and lets the developer choose what the bank answers, then
 * returns to the portal's return page like a real gateway would.
 */
export function MockGateway({ token }: { token: string }) {
  const router = useRouter();
  const [view, setView] = useState<GatewayView | null | 'missing'>(null);
  const [busy, setBusy] = useState<GatewayOutcome | null>(null);

  useEffect(() => {
    let off = false;
    const load = async (): Promise<GatewayView | 'missing'> => {
      const r = await fetch(`${API}/${token}`);
      return r.ok ? ((await r.json()) as GatewayView) : 'missing';
    };
    load()
      .then((v) => !off && setView(v))
      .catch(() => !off && setView('missing'));
    return () => {
      off = true;
    };
  }, [token]);

  const answer = async (outcome: GatewayOutcome) => {
    setBusy(outcome);
    const r = await fetch(`${API}/${token}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ outcome }) });
    const body = (await r.json().catch(() => null)) as { returnUrl?: string } | null;
    // Client-side navigation keeps the in-memory mock state (a real gateway does a full redirect).
    router.push(body?.returnUrl ?? '/wallet');
  };

  return (
    <main className="grid min-h-svh place-items-center bg-[radial-gradient(60rem_30rem_at_50%_-10%,var(--tone-sky-soft),transparent)] p-4">
      <div className="flex w-full max-w-md flex-col gap-4">
        <div className="flex items-center justify-center gap-2 text-xs text-muted-foreground">
          <FlaskConical className="size-4 text-tone-violet" aria-hidden />
          شبیه‌ساز درگاه — فقط در حالت آزمایشی
        </div>
        <Card className="overflow-hidden">
          <div className="flex items-center justify-between gap-3 bg-[oklch(0.32_0.09_250)] px-5 py-4 text-white">
            <span className="flex items-center gap-2 text-sm font-bold">
              <LockKeyhole className="size-4" aria-hidden />
              درگاه پرداخت آزمایشی
            </span>
            <Badge className="bg-white/15 text-white">sandbox</Badge>
          </div>
          {view === null ? (
            <div className="flex flex-col gap-4 p-6" aria-busy>
              <Skeleton className="h-5 w-32" />
              <Skeleton className="h-10 w-48" />
              <Skeleton className="h-11" />
            </div>
          ) : view === 'missing' ? (
            <div className="flex flex-col items-center gap-3 p-8 text-center">
              <TriangleAlert className="size-8 text-tone-orange" aria-hidden />
              <p className="font-bold">این جلسه پرداخت پیدا نشد.</p>
              <Button variant="secondary" onClick={() => router.push('/wallet')}>
                بازگشت به کیف پول
              </Button>
            </div>
          ) : (
            <div className="flex flex-col gap-5 p-6">
              <div className="flex items-center gap-3">
                <LogoMark className="size-10" />
                <div className="flex flex-col">
                  <span className="text-xs text-muted-foreground">پذیرنده</span>
                  <span className="text-sm font-bold">تکما پیامک</span>
                </div>
              </div>
              <div className="flex flex-col gap-1 rounded-2xl bg-muted/50 p-4">
                <span className="text-xs text-muted-foreground">مبلغ قابل پرداخت</span>
                <span className="text-3xl font-black tabular-nums-fa">{formatToman(view.amount)}</span>
              </div>
              {view.outcome ? (
                <p className="text-center text-sm text-muted-foreground">این پرداخت قبلاً پاسخ گرفته است.</p>
              ) : (
                <div className="grid gap-2">
                  <Button
                    className="bg-tone-green text-white hover:bg-tone-green/90 dark:text-background"
                    onClick={() => void answer('ok')}
                    loading={busy === 'ok'}
                    disabled={!!busy}
                  >
                    <CheckIcon />
                    پرداخت موفق
                  </Button>
                  <div className="grid grid-cols-3 gap-2">
                    <Button variant="secondary" onClick={() => void answer('canceled')} loading={busy === 'canceled'} disabled={!!busy}>
                      <XIcon />
                      انصراف
                    </Button>
                    <Button variant="destructive-soft" onClick={() => void answer('failed')} loading={busy === 'failed'} disabled={!!busy}>
                      <TriangleAlert />
                      خطا
                    </Button>
                    <Button variant="outline" onClick={() => void answer('delayed')} loading={busy === 'delayed'} disabled={!!busy}>
                      <Clock3 />
                      با تأخیر
                    </Button>
                  </div>
                </div>
              )}
              {view.outcome && (
                <Button variant="secondary" onClick={() => router.push(view.returnUrl)}>
                  بازگشت به پنل
                </Button>
              )}
            </div>
          )}
        </Card>
      </div>
    </main>
  );
}
