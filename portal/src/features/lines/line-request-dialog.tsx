'use client';

import { useQueryClient } from '@tanstack/react-query';
import {
  Button,
  cn,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FormError,
  IconTile,
  Input,
  RadioCard,
  RadioGroup,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Textarea,
  toast,
  toEnglishDigits,
  toPersianDigits,
} from '@tekma/ui';
import { ArrowLeftRight, Lock, RadioTower, ShieldCheck } from 'lucide-react';
import Link from 'next/link';
import { useState } from 'react';
import { getListLineRequestsQueryKey, useCreateLineRequest } from '@/api/generated/lines/lines';
import type { Line, LineRequestCreatePrefix, LineRequestKind } from '@/api/generated/model';
import { useCan } from '@/features/auth/session';
import { lineClassLabel } from '@/lib/labels';
import { errorMessage } from '@/lib/errors';
import { PREFIXES } from './labels';

export function LineRequestDialog({ open, onOpenChange, lines }: { open: boolean; onOpenChange: (o: boolean) => void; lines: Line[] }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">{open && <RequestForm lines={lines} onDone={() => onOpenChange(false)} />}</DialogContent>
    </Dialog>
  );
}

function RequestForm({ lines, onDone }: { lines: Line[]; onDone: () => void }) {
  const { me, can } = useCan();
  const account = me?.account;
  const queryClient = useQueryClient();
  const [kind, setKind] = useState<LineRequestKind>('dedicated');
  const [prefix, setPrefix] = useState<LineRequestCreatePrefix>('2000');
  const [preferred, setPreferred] = useState('');
  const [lineId, setLineId] = useState<string>('');
  const [note, setNote] = useState('');
  const [submitted, setSubmitted] = useState(false);
  const create = useCreateLineRequest({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: () => {
        toast.success('درخواست ثبت شد.');
        void queryClient.invalidateQueries({ queryKey: getListLineRequestsQueryKey() });
        onDone();
      },
    },
  });

  if (!account || account.kycLevel < 2) {
    return (
      <div className="flex flex-col items-center gap-4 py-4 text-center">
        <DialogHeader className="items-center pe-0 text-center">
          <span className="mb-2 grid size-14 place-items-center rounded-2xl bg-tone-amber-soft text-tone-amber">
            <Lock className="size-6" />
          </span>
          <DialogTitle>احراز سطح ۲ لازم است</DialogTitle>
          <DialogDescription>درخواست خط اختصاصی و تبدیل به خدماتی پس از احراز سطح ۲ باز می‌شود.</DialogDescription>
        </DialogHeader>
        <div className="flex w-full flex-col-reverse gap-2 sm:w-auto sm:flex-row">
          <Button variant="secondary" onClick={onDone}>
            بستن
          </Button>
          {can('kyc.manage') && (
            <Button asChild>
              <Link href="/kyc">
                <ShieldCheck />
                ادامه احراز هویت
              </Link>
            </Button>
          )}
        </div>
      </div>
    );
  }

  const company = account.type === 'company';
  const digits = toEnglishDigits(preferred).replace(/\D/g, '');
  const preferredError =
    kind === 'dedicated' && digits
      ? !/^[0-9]{4,14}$/.test(digits)
        ? 'بین ۴ تا ۱۴ رقم.'
        : !digits.startsWith(prefix)
          ? `باید با ${toPersianDigits(prefix)} شروع شود.`
          : null
      : null;
  const convertible = lines.filter((l) => l.class !== 'service' && !l.shared);
  const lineError = submitted && kind === 'service_conversion' && !lineId ? 'یک خط انتخاب کنید.' : null;

  return (
    <form
      noValidate
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault();
        setSubmitted(true);
        if (preferredError || (kind === 'service_conversion' && !lineId)) return;
        create.mutate({
          data:
            kind === 'dedicated'
              ? { kind, prefix, ...(digits ? { preferredNumber: digits } : {}), ...(note.trim() ? { note: note.trim() } : {}) }
              : { kind, lineId, ...(note.trim() ? { note: note.trim() } : {}) },
        });
      }}
    >
      <DialogHeader>
        <DialogTitle>درخواست خط</DialogTitle>
        <DialogDescription>پس از بررسی و تأیید اپراتور فعال می‌شود.</DialogDescription>
      </DialogHeader>
      <RadioGroup aria-label="نوع درخواست" value={kind} onValueChange={(v) => setKind(v as LineRequestKind)} className="grid grid-cols-2 gap-3">
        <RadioCard value="dedicated" className="p-3">
          <IconTile tone="indigo" size="sm">
            <RadioTower />
          </IconTile>
          <span className="text-sm font-bold">خط اختصاصی</span>
        </RadioCard>
        <RadioCard value="service_conversion" className="p-3">
          <IconTile tone="sky" size="sm">
            <ArrowLeftRight />
          </IconTile>
          <span className="text-sm font-bold">تبدیل به خدماتی</span>
        </RadioCard>
      </RadioGroup>

      {kind === 'dedicated' ? (
        <>
          <fieldset className="flex flex-col gap-2">
            <legend className="mb-2 text-sm font-medium">پیش‌شماره</legend>
            <div className="grid grid-cols-5 gap-2" role="radiogroup" aria-label="پیش‌شماره">
              {PREFIXES.map((p) => {
                const locked = 'company' in p && p.company && !company;
                const on = prefix === p.value;
                return (
                  <button
                    key={p.value}
                    type="button"
                    role="radio"
                    aria-checked={on}
                    disabled={locked}
                    onClick={() => setPrefix(p.value)}
                    className={cn(
                      'flex flex-col items-center gap-0.5 rounded-xl border py-2.5 transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-45',
                      on ? 'border-primary bg-primary-soft text-primary ring-1 ring-primary' : 'bg-card hover:bg-muted',
                    )}
                  >
                    <span className="font-mono text-sm font-bold tabular-nums-fa">{toPersianDigits(p.value)}</span>
                    <span className="text-[0.6875rem] text-muted-foreground">{p.hint}</span>
                  </button>
                );
              })}
            </div>
            {!company && <p className="text-xs text-muted-foreground">۱۰۰۰ و ۳۰۰۰ فقط برای حساب‌های حقوقی است.</p>}
          </fieldset>
          <Field label="شماره دلخواه" description="اختیاری؛ در صورت آزاد بودن." error={preferredError}>
            <Input
              dir="ltr"
              inputMode="numeric"
              value={preferred}
              onChange={(e) => setPreferred(e.target.value)}
              placeholder={`${prefix}…`}
              className="font-mono"
            />
          </Field>
        </>
      ) : (
        <Field label="خط" error={lineError}>
          {convertible.length ? (
            <Select value={lineId} onValueChange={setLineId}>
              <SelectTrigger>
                <SelectValue placeholder="انتخاب خط" />
              </SelectTrigger>
              <SelectContent>
                {convertible.map((l) => (
                  <SelectItem key={l.id} value={l.id}>
                    <span dir="ltr" className="font-mono tabular-nums-fa">
                      {toPersianDigits(l.number)}
                    </span>
                    <span className="text-muted-foreground">· {lineClassLabel[l.class]}</span>
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          ) : (
            <p className="rounded-xl border border-dashed p-3 text-sm text-muted-foreground">خط اختصاصی غیرخدماتی ندارید.</p>
          )}
        </Field>
      )}

      <Field label="توضیح">
        <Textarea value={note} onChange={(e) => setNote(e.target.value)} rows={2} maxLength={1000} placeholder="کاربرد خط" className="min-h-20" />
      </Field>
      <FormError>{create.error ? errorMessage(create.error) : null}</FormError>
      <DialogFooter>
        <Button type="button" variant="secondary" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" loading={create.isPending}>
          ثبت درخواست
        </Button>
      </DialogFooter>
    </form>
  );
}
