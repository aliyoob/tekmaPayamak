'use client';

import { useQueryClient } from '@tanstack/react-query';
import {
  AppLink,
  Button,
  cn,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  Field,
  FileDrop,
  formatNumber,
  FormError,
  Input,
  JalaliDateTimePicker,
  Money,
  RadioCard,
  RadioGroup,
  Skeleton,
  Stepper,
  toast,
  tomanToRial,
  toPersianDigits,
  WizardFooter,
} from '@tekma/ui';
import { CheckCircle2, ChevronLeft, ChevronRight, FileCheck2, Landmark, LockKeyhole, ShieldCheck, Trash2 } from 'lucide-react';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { isApiError } from '@/api/fetcher';
import type { StoredFile } from '@/api/generated/model';
import { getUploadTopupReceiptUrl, useCreatePayment, useCreateTopup, useGetPriceList, useGetWallet } from '@/api/generated/wallet/wallet';
import { useCan } from '@/features/auth/session';
import { StatusHero } from '@/features/kyc/status-hero';
import { useUpload } from '@/features/kyc/upload';
import { IS_MOCK } from '@/lib/config';
import { errorMessage } from '@/lib/errors';
import { amountError, estimateLabel, estimateMessages, formatTomanInput, parseTomanInput, presetLabel, presetsWithin } from './amount';
import { methodInfo, walletProblems, type TopupMethod } from './labels';

/** A unique Idempotency-Key per opened wizard (one payment per attempt, even on double clicks). */
export function newIdempotencyKey(): string {
  const c: Crypto = globalThis.crypto;
  // randomUUID needs a secure context (HTTPS or localhost).
  if (typeof c.randomUUID === 'function') return c.randomUUID();
  return Array.from(c.getRandomValues(new Uint8Array(16)), (b: number) => b.toString(16).padStart(2, '0')).join('');
}

/** Leaves for the gateway page. In mock mode a local page is opened client-side so the in-memory mock state survives. */
export function goToGateway(url: string, push: (href: string) => void) {
  if (IS_MOCK && url.startsWith('/')) push(url);
  else window.location.assign(url);
}

const walletError = (e: unknown) => (isApiError(e) && walletProblems[e.code]) || errorMessage(e);

export function TopupDialog({ open, onOpenChange, initialToman }: { open: boolean; onOpenChange: (open: boolean) => void; initialToman?: number }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">{open && <TopupWizard initialToman={initialToman} onClose={() => onOpenChange(false)} />}</DialogContent>
    </Dialog>
  );
}

function TopupWizard({ initialToman, onClose }: { initialToman?: number; onClose: () => void }) {
  const router = useRouter();
  const queryClient = useQueryClient();
  const { me } = useCan();
  const wallet = useGetWallet();
  const prices = useGetPriceList({ query: { staleTime: 10 * 60_000 } });
  const [key] = useState(newIdempotencyKey);
  const [step, setStep] = useState(0);
  const [amountText, setAmountText] = useState(initialToman ? formatNumber(initialToman) : '');
  const [touched, setTouched] = useState(false);
  const [serverAmountError, setServerAmountError] = useState<string | null>(null);
  const [method, setMethod] = useState<TopupMethod>('online');
  const [formError, setFormError] = useState<string | null>(null);
  const [redirecting, setRedirecting] = useState(false);
  // bank transfer
  const receiptUpload = useUpload<StoredFile>();
  const [receipt, setReceipt] = useState<StoredFile | null>(null);
  const [reference, setReference] = useState('');
  const [paidAt, setPaidAt] = useState<Date | null>(null);
  const [bankErrors, setBankErrors] = useState<{ reference?: string; paidAt?: string; receipt?: string }>({});
  const [done, setDone] = useState(false);

  const createPayment = useCreatePayment({ mutation: { meta: { inlineErrors: true } } });
  const createTopup = useCreateTopup({ mutation: { meta: { inlineErrors: true } } });

  const locked = (me?.account?.kycLevel ?? 0) < 1;
  const toman = parseTomanInput(amountText);
  const limits = wallet.data ?? { topupMin: 100_000, topupMax: 500_000_000 };
  const amountMsg = serverAmountError ?? amountError(toman, limits);
  const unit =
    prices.data?.items.find((r) => r.channel === 'sms' && r.encoding === 'ucs2')?.unitTotal ?? prices.data?.items.find((r) => r.channel === 'sms')?.unitTotal;
  const estimate = toman ? estimateLabel(estimateMessages(tomanToRial(toman), unit)) : null;
  const presets = presetsWithin(limits.topupMin, limits.topupMax);

  if (locked) {
    return (
      <>
        <DialogHeader className="sr-only">
          <DialogTitle>افزایش موجودی</DialogTitle>
          <DialogDescription>نیاز به احراز هویت</DialogDescription>
        </DialogHeader>
        <StatusHero
          tone="amber"
          icon={<LockKeyhole />}
          title="ابتدا احراز هویت پایه"
          description="شارژ کیف پول پس از احراز سطح ۱ باز می‌شود؛ فقط چند دقیقه طول می‌کشد."
          className="py-2 sm:py-4"
          actions={
            <Button asChild>
              <AppLink href="/kyc" onClick={onClose}>
                <ShieldCheck />
                احراز هویت
              </AppLink>
            </Button>
          }
        />
      </>
    );
  }

  if (done) {
    return (
      <>
        <DialogHeader className="sr-only">
          <DialogTitle>فیش ثبت شد</DialogTitle>
          <DialogDescription>در انتظار بررسی</DialogDescription>
        </DialogHeader>
        <StatusHero
          tone="green"
          icon={<FileCheck2 />}
          title="فیش واریز ثبت شد"
          description={
            <>
              <Money rial={toman ? tomanToRial(toman) : 0} className="font-bold text-foreground" /> پس از بررسی کارشناس به کیف پول اضافه می‌شود.
            </>
          }
          className="py-2 sm:py-4"
          actions={<Button onClick={onClose}>باشه</Button>}
        />
      </>
    );
  }

  const goNext = () => {
    if (step === 0) {
      setTouched(true);
      if (amountError(toman, limits)) return;
    }
    setFormError(null);
    setStep((s) => Math.min(s + 1, 2));
  };

  const pay = () => {
    if (!toman) return;
    setFormError(null);
    createPayment.mutate(
      { data: { amount: tomanToRial(toman) }, headers: { 'Idempotency-Key': key } },
      {
        onSuccess: (p) => {
          if (!p.redirectUrl) {
            setFormError('درگاه آدرس پرداخت را برنگرداند؛ دوباره تلاش کنید.');
            return;
          }
          setRedirecting(true);
          goToGateway(p.redirectUrl, router.push);
        },
        onError: (e) => {
          if (isApiError(e) && (e.code === 'amount_out_of_range' || e.code === 'daily_topup_limit')) {
            setServerAmountError(walletError(e));
            setStep(0);
          } else setFormError(walletError(e));
        },
      },
    );
  };

  const uploadReceipt = async (file: File) => {
    const form = new FormData();
    form.append('file', file);
    setBankErrors((b) => ({ ...b, receipt: undefined }));
    try {
      setReceipt(await receiptUpload.run(getUploadTopupReceiptUrl(), form));
    } catch (e) {
      if (!(e instanceof DOMException)) setBankErrors((b) => ({ ...b, receipt: walletError(e) }));
    }
  };

  const submitBank = () => {
    const errs: typeof bankErrors = {};
    if (!receipt) errs.receipt = 'تصویر فیش را بارگذاری کنید.';
    if (reference.trim().length < 3) errs.reference = 'شماره پیگیری را وارد کنید.';
    if (!paidAt) errs.paidAt = 'زمان واریز را انتخاب کنید.';
    setBankErrors(errs);
    if (Object.keys(errs).length || !toman || !receipt || !paidAt) return;
    setFormError(null);
    createTopup.mutate(
      {
        data: { amount: tomanToRial(toman), reference: reference.trim(), paidAt: paidAt.toISOString(), receiptFileId: receipt.id },
        headers: { 'Idempotency-Key': key },
      },
      {
        onSuccess: () => {
          setDone(true);
          toast.success('فیش واریز ثبت شد.');
          void queryClient.invalidateQueries({ queryKey: ['/portal/v1/topups'] });
        },
        onError: (e) => {
          if (isApiError(e) && e.code === 'duplicate_reference') setBankErrors({ reference: walletError(e) });
          else if (isApiError(e) && e.fieldErrors.length) {
            const f = e.fieldErrors;
            setBankErrors({
              reference: f.some((x) => x.field === 'reference') ? 'شماره پیگیری معتبر نیست.' : undefined,
              paidAt: f.some((x) => x.field === 'paidAt') ? 'زمان واریز معتبر نیست.' : undefined,
              receipt: f.some((x) => x.field === 'receiptFileId') ? 'فیش را دوباره بارگذاری کنید.' : undefined,
            });
            if (f.some((x) => x.field === 'amount')) {
              setServerAmountError(walletError(e));
              setStep(0);
            }
          } else setFormError(walletError(e));
        },
      },
    );
  };

  const steps = [
    { key: 'amount', label: 'مبلغ' },
    { key: 'method', label: 'روش' },
    { key: 'finish', label: method === 'online' ? 'پرداخت' : 'فیش واریز' },
  ];

  return (
    <div className="flex flex-col gap-5">
      <DialogHeader>
        <DialogTitle>افزایش موجودی</DialogTitle>
        <DialogDescription>
          موجودی فعلی:{' '}
          {wallet.data ? <Money rial={wallet.data.available} className="font-medium text-foreground" /> : <Skeleton className="inline-block h-3 w-16" />}
        </DialogDescription>
      </DialogHeader>
      <Stepper steps={steps} current={step} />

      {step === 0 && (
        <div className="flex animate-fade-up flex-col gap-4">
          <Field label="مبلغ" error={touched || serverAmountError ? (amountMsg ?? undefined) : undefined}>
            <Input
              value={amountText}
              onChange={(e) => {
                setAmountText(formatTomanInput(e.target.value));
                setServerAmountError(null);
              }}
              onBlur={() => setTouched(true)}
              inputMode="numeric"
              dir="ltr"
              autoFocus
              placeholder="۰"
              className="h-14 text-center text-2xl font-black tabular-nums-fa placeholder:font-normal"
              end={<span className="pe-2 text-sm text-muted-foreground">تومان</span>}
              aria-describedby="topup-estimate"
            />
          </Field>
          <div className="flex flex-wrap gap-2" role="group" aria-label="مبلغ‌های پیشنهادی">
            {presets.map((t) => (
              <button
                key={t}
                type="button"
                onClick={() => {
                  setAmountText(formatNumber(t));
                  setServerAmountError(null);
                  setTouched(true);
                }}
                aria-pressed={toman === t}
                className={cn(
                  'h-9 rounded-full border px-3.5 text-[0.8125rem] font-medium transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/40',
                  toman === t ? 'border-primary bg-primary text-primary-foreground shadow-primary' : 'bg-card hover:border-primary/40 hover:bg-primary-soft/40',
                )}
              >
                {presetLabel(t)}
              </button>
            ))}
          </div>
          <p id="topup-estimate" className="min-h-5 text-[0.8125rem] text-muted-foreground" aria-live="polite">
            {estimate ?? (wallet.data ? `از ${formatNumber(limits.topupMin / 10)} تا ${formatNumber(limits.topupMax / 10)} تومان` : '')}
          </p>
        </div>
      )}

      {step === 1 && (
        <RadioGroup value={method} onValueChange={(v) => setMethod(v as TopupMethod)} aria-label="روش پرداخت" className="animate-fade-up">
          {(Object.keys(methodInfo) as TopupMethod[]).map((m) => {
            const info = methodInfo[m];
            const Icon = info.icon;
            return (
              <RadioCard key={m} value={m}>
                <span
                  className={cn(
                    'grid size-11 shrink-0 place-items-center rounded-xl',
                    m === 'online' ? 'bg-tone-indigo-soft text-tone-indigo' : 'bg-tone-green-soft text-tone-green',
                  )}
                >
                  <Icon className="size-5" />
                </span>
                <span className="flex flex-col gap-0.5">
                  <span className="text-sm font-bold">{info.label}</span>
                  <span className="text-xs text-muted-foreground">{info.hint}</span>
                </span>
              </RadioCard>
            );
          })}
        </RadioGroup>
      )}

      {step === 2 && method === 'online' && (
        <div className="flex animate-fade-up flex-col items-center gap-3 rounded-2xl border bg-linear-to-b from-primary-soft/60 to-transparent p-6 text-center">
          <span className="text-[0.8125rem] text-muted-foreground">مبلغ پرداخت</span>
          <Money rial={toman ? tomanToRial(toman) : 0} className="text-3xl font-black" />
          {estimate && <span className="text-xs text-muted-foreground">{estimate}</span>}
          <span className="mt-2 flex items-center gap-1.5 text-xs text-muted-foreground">
            <ShieldCheck className="size-4 text-tone-green" aria-hidden />
            به صفحه امن بانک منتقل می‌شوید
          </span>
        </div>
      )}

      {step === 2 && method === 'bank' && (
        <div className="flex animate-fade-up flex-col gap-4">
          <div className="flex items-center justify-between gap-3 rounded-xl bg-muted/50 px-4 py-3 text-sm">
            <span className="flex items-center gap-2 text-muted-foreground">
              <Landmark className="size-4" aria-hidden />
              مبلغ واریزی
            </span>
            <Money rial={toman ? tomanToRial(toman) : 0} className="font-bold" />
          </div>
          <Field label="تصویر فیش" error={bankErrors.receipt}>
            {receipt ? (
              <div className="flex items-center gap-3 rounded-xl border bg-tone-green-soft/40 px-3.5 py-3 text-sm">
                <CheckCircle2 className="size-5 shrink-0 text-tone-green" aria-hidden />
                <span dir="auto" className="min-w-0 flex-1 truncate">
                  {receipt.fileName}
                </span>
                <button
                  type="button"
                  onClick={() => setReceipt(null)}
                  aria-label="حذف فیش"
                  className="grid size-8 place-items-center rounded-lg text-muted-foreground outline-none hover:bg-card hover:text-destructive focus-visible:ring-2 focus-visible:ring-ring/40"
                >
                  <Trash2 className="size-4" />
                </button>
              </div>
            ) : receiptUpload.uploading ? (
              <div className="flex items-center gap-3 rounded-xl border px-3.5 py-4" role="status" aria-label="در حال بارگذاری فیش">
                <div className="h-2 flex-1 overflow-hidden rounded-full bg-muted">
                  <div className="h-full rounded-full bg-primary transition-[width]" style={{ width: `${Math.round((receiptUpload.progress ?? 0) * 100)}%` }} />
                </div>
                <span className="w-10 text-end text-xs tabular-nums-fa">{toPersianDigits(Math.round((receiptUpload.progress ?? 0) * 100))}٪</span>
              </div>
            ) : (
              <FileDrop
                accept="image/jpeg,image/png,application/pdf"
                maxSize={10 * 1024 * 1024}
                onFiles={(f) => f[0] && void uploadReceipt(f[0])}
                onError={(m) => setBankErrors((b) => ({ ...b, receipt: m }))}
                hint="JPG، PNG یا PDF تا ۱۰ مگابایت"
                className="[&>label]:py-5"
              />
            )}
          </Field>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="شماره پیگیری" error={bankErrors.reference}>
              <Input value={reference} onChange={(e) => setReference(e.target.value)} dir="ltr" className="text-end" autoComplete="off" maxLength={64} />
            </Field>
            <Field label="زمان واریز" error={bankErrors.paidAt}>
              <JalaliDateTimePicker value={paidAt} onChange={setPaidAt} max={new Date()} minuteStep={1} placeholder="روز و ساعت" />
            </Field>
          </div>
        </div>
      )}

      <FormError>{formError}</FormError>

      <WizardFooter sticky={false}>
        {step > 0 ? (
          <Button
            key="back"
            variant="secondary"
            onClick={() => setStep((s) => s - 1)}
            disabled={createPayment.isPending || createTopup.isPending || redirecting}
          >
            <ChevronRight className="ltr:rotate-180" />
            قبلی
          </Button>
        ) : (
          <span />
        )}
        {step < 2 ? (
          <Button key="next" onClick={goNext} disabled={step === 0 && !wallet.data}>
            بعدی
            <ChevronLeft className="ltr:rotate-180" />
          </Button>
        ) : method === 'online' ? (
          <Button key="pay" onClick={pay} loading={createPayment.isPending || redirecting}>
            پرداخت {toman ? `${formatNumber(toman)} تومان` : ''}
          </Button>
        ) : (
          <Button key="bank" onClick={submitBank} loading={createTopup.isPending} disabled={receiptUpload.uploading}>
            ثبت فیش
          </Button>
        )}
      </WizardFooter>
    </div>
  );
}
