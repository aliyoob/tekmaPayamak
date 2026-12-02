'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import { PaperclipIcon, XIcon } from 'lucide-react';
import { useId, useRef, useState } from 'react';
import { Controller, useForm } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';
import {
  getGetWalletQueryKey,
  getListAdjustmentsQueryKey,
  getListTopupsQueryKey,
  useCreateAdjustment,
  useCreateTopup,
  useUploadTopupReceipt,
} from '@/api/core/wallet/wallet';
import type { StoredFile, TopupMethod } from '@/api/core/model';
import { ErrorAlert } from '@/components/common/feedback';
import { Money } from '@/components/common/values';
import { FormField } from '@/components/forms/form-field';
import { TomanInput } from '@/components/forms/inputs';
import { TenantPicker } from '@/components/forms/tenant-picker';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { FieldGroup } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Spinner } from '@/components/ui/spinner';
import { Textarea } from '@/components/ui/textarea';
import { applyFieldErrors } from '@/lib/errors';
import { formatBytes, toEnglishDigits } from '@/lib/format';
import { optionsOf, topupMethodLabel } from '@/lib/labels';

const MAX_RIAL = 1_000_000_000_000;

/** A fresh key per opened form: retries of the same submission are deduplicated by the server. */
function useIdempotencyKey() {
  const [key] = useState(() => crypto.randomUUID());
  return key;
}

const topupSchema = z
  .object({
    tenantId: z.string().min(1, 'مشتری را انتخاب کنید.'),
    amount: z.number({ error: 'مبلغ را وارد کنید.' }).int().min(10, 'حداقل ۱ تومان.').max(MAX_RIAL, 'مبلغ بیش از حد مجاز است.').nullable(),
    method: z.enum(['bank_transfer', 'pos', 'cash', 'other']),
    reference: z.string().max(64, 'حداکثر ۶۴ نویسه.'),
    note: z.string().max(1000),
  })
  .superRefine((v, ctx) => {
    if (v.amount === null) ctx.addIssue({ code: 'custom', path: ['amount'], message: 'مبلغ را وارد کنید.' });
    if ((v.method === 'bank_transfer' || v.method === 'pos') && !v.reference.trim()) {
      ctx.addIssue({ code: 'custom', path: ['reference'], message: 'برای واریز بانکی و کارت‌خوان، شماره پیگیری الزامی است.' });
    }
  });
type TopupValues = z.infer<typeof topupSchema>;

function TopupForm({ tenantId, onDone }: { tenantId?: string; onDone: () => void }) {
  const queryClient = useQueryClient();
  const idempotencyKey = useIdempotencyKey();
  const form = useForm<TopupValues>({
    resolver: zodResolver(topupSchema),
    defaultValues: { tenantId: tenantId ?? '', amount: null, method: 'bank_transfer', reference: '', note: '' },
  });
  const create = useCreateTopup({ mutation: { meta: { inlineErrors: true } } });
  const upload = useUploadTopupReceipt({ mutation: { meta: { inlineErrors: true } } });
  const [receipt, setReceipt] = useState<StoredFile | null>(null);
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const fileRef = useRef<HTMLInputElement>(null);
  const ids = { tenant: useId(), amount: useId(), method: useId(), ref: useId(), note: useId(), file: useId() };
  const e = form.formState.errors;

  const submit = form.handleSubmit((v) =>
    create.mutate(
      {
        data: {
          tenantId: v.tenantId,
          amount: v.amount!,
          method: v.method,
          ...(v.reference.trim() ? { reference: toEnglishDigits(v.reference.trim()) } : {}),
          ...(v.note.trim() ? { note: v.note.trim() } : {}),
          ...(receipt ? { receiptFileId: receipt.id } : {}),
        },
        headers: { 'Idempotency-Key': idempotencyKey },
      },
      {
        onSuccess: (t) => {
          void queryClient.invalidateQueries({ queryKey: getListTopupsQueryKey() });
          toast.success('شارژ ثبت شد و در انتظار تأیید ادمین دیگری است.', { description: <Money rial={t.amount} /> });
          onDone();
        },
        onError: (err) => setUnmatched(applyFieldErrors(err, form.setError, { fields: ['tenantId', 'amount', 'method', 'reference', 'note'] })),
      },
    ),
  );

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <FieldGroup className="grid gap-4 sm:grid-cols-2">
        {!tenantId && (
          <Controller
            control={form.control}
            name="tenantId"
            render={({ field }) => (
              <FormField label="مشتری" htmlFor={ids.tenant} error={e.tenantId} required className="sm:col-span-2">
                <TenantPicker id={ids.tenant} value={field.value} onChange={(v) => field.onChange(v ?? '')} invalid={!!e.tenantId} />
              </FormField>
            )}
          />
        )}
        <Controller
          control={form.control}
          name="amount"
          render={({ field }) => (
            <FormField label="مبلغ" htmlFor={ids.amount} error={e.amount} required>
              <TomanInput id={ids.amount} value={field.value} onChange={field.onChange} onBlur={field.onBlur} invalid={!!e.amount} />
            </FormField>
          )}
        />
        <Controller
          control={form.control}
          name="method"
          render={({ field }) => (
            <FormField label="روش پرداخت" htmlFor={ids.method} required>
              <Select value={field.value} onValueChange={(v) => field.onChange(v as TopupMethod)}>
                <SelectTrigger id={ids.method} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {optionsOf(topupMethodLabel).map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </FormField>
          )}
        />
        <FormField
          label="شماره پیگیری بانکی"
          htmlFor={ids.ref}
          error={e.reference}
          description="برای هر روش، تکراری پذیرفته نمی‌شود."
          className="sm:col-span-2"
        >
          <Input id={ids.ref} dir="ltr" maxLength={64} aria-invalid={!!e.reference} {...form.register('reference')} />
        </FormField>
        <FormField label="رسید (اختیاری)" htmlFor={ids.file} description="JPEG، PNG یا PDF تا ۱۰ مگابایت" className="sm:col-span-2">
          {receipt ? (
            <div className="flex items-center gap-2 rounded-md border p-2 text-sm">
              <PaperclipIcon className="size-4" />
              <span dir="ltr" className="flex-1 truncate text-start">
                {receipt.fileName}
              </span>
              <span className="text-xs text-muted-foreground">{formatBytes(receipt.size)}</span>
              <Button type="button" variant="ghost" size="icon-sm" aria-label="حذف رسید" onClick={() => setReceipt(null)}>
                <XIcon />
              </Button>
            </div>
          ) : (
            <div className="flex items-center gap-2">
              <Input
                ref={fileRef}
                id={ids.file}
                type="file"
                accept="image/jpeg,image/png,application/pdf"
                disabled={upload.isPending}
                onChange={(ev) => {
                  const f = ev.target.files?.[0];
                  if (!f) return;
                  upload.mutate({ data: { file: f } }, { onSuccess: setReceipt });
                }}
              />
              {upload.isPending && <Spinner />}
            </div>
          )}
          {upload.error ? <ErrorAlert error={upload.error} title="بارگذاری رسید انجام نشد" /> : null}
        </FormField>
        <FormField label="یادداشت" htmlFor={ids.note} className="sm:col-span-2">
          <Textarea id={ids.note} rows={2} maxLength={1000} {...form.register('note')} />
        </FormField>
      </FieldGroup>
      {create.error ? <ErrorAlert error={create.error} extraErrors={unmatched} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" disabled={create.isPending || upload.isPending}>
          {create.isPending && <Spinner />}
          ثبت شارژ
        </Button>
      </DialogFooter>
    </form>
  );
}

export function CreateTopupDialog({ open, onOpenChange, tenantId }: { open: boolean; onOpenChange: (o: boolean) => void; tenantId?: string }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>ثبت شارژ دستی</DialogTitle>
          <DialogDescription>مرحله ۱ از ۲: تا ادمین دیگری تأیید نکند، مبلغی به کیف پول اضافه نمی‌شود.</DialogDescription>
        </DialogHeader>
        <TopupForm tenantId={tenantId} onDone={() => onOpenChange(false)} />
      </DialogContent>
    </Dialog>
  );
}

const adjustmentSchema = z.object({
  tenantId: z.string().min(1, 'مشتری را انتخاب کنید.'),
  direction: z.enum(['credit', 'debit']),
  amount: z
    .number()
    .int()
    .min(1, 'مبلغ باید بیشتر از صفر باشد.')
    .max(MAX_RIAL, 'مبلغ بیش از حد مجاز است.')
    .nullable()
    .refine((v) => v !== null, 'مبلغ را وارد کنید.'),
  reason: z.string().trim().min(5, 'دلیل را دست‌کم در ۵ نویسه بنویسید.').max(1000),
});
type AdjustmentInput = z.input<typeof adjustmentSchema>;
type AdjustmentValues = z.output<typeof adjustmentSchema>;

function AdjustmentForm({ tenantId, onDone }: { tenantId?: string; onDone: () => void }) {
  const queryClient = useQueryClient();
  const idempotencyKey = useIdempotencyKey();
  const form = useForm<AdjustmentInput, unknown, AdjustmentValues>({
    resolver: zodResolver(adjustmentSchema),
    defaultValues: { tenantId: tenantId ?? '', direction: 'credit', amount: null, reason: '' },
  });
  const create = useCreateAdjustment({ mutation: { meta: { inlineErrors: true } } });
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const ids = { tenant: useId(), dir: useId(), amount: useId(), reason: useId() };
  const e = form.formState.errors;

  const submit = form.handleSubmit((v) =>
    create.mutate(
      {
        data: { tenantId: v.tenantId, amount: v.direction === 'debit' ? -v.amount : v.amount, reason: v.reason },
        headers: { 'Idempotency-Key': idempotencyKey },
      },
      {
        onSuccess: () => {
          void queryClient.invalidateQueries({ queryKey: getListAdjustmentsQueryKey() });
          toast.success('اصلاحیه ثبت شد و در انتظار تأیید ادمین دیگری است.');
          onDone();
        },
        onError: (err) => setUnmatched(applyFieldErrors(err, form.setError, { fields: ['tenantId', 'amount', 'reason'] })),
      },
    ),
  );

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <FieldGroup className="grid gap-4 sm:grid-cols-2">
        {!tenantId && (
          <Controller
            control={form.control}
            name="tenantId"
            render={({ field }) => (
              <FormField label="مشتری" htmlFor={ids.tenant} error={e.tenantId} required className="sm:col-span-2">
                <TenantPicker id={ids.tenant} value={field.value} onChange={(v) => field.onChange(v ?? '')} invalid={!!e.tenantId} />
              </FormField>
            )}
          />
        )}
        <Controller
          control={form.control}
          name="direction"
          render={({ field }) => (
            <FormField label="نوع" htmlFor={ids.dir}>
              <Select value={field.value} onValueChange={field.onChange}>
                <SelectTrigger id={ids.dir} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="credit">افزایش موجودی (بستانکار)</SelectItem>
                  <SelectItem value="debit">کسر از موجودی (بدهکار)</SelectItem>
                </SelectContent>
              </Select>
            </FormField>
          )}
        />
        <Controller
          control={form.control}
          name="amount"
          render={({ field }) => (
            <FormField label="مبلغ" htmlFor={ids.amount} error={e.amount} required>
              <TomanInput id={ids.amount} value={field.value} onChange={field.onChange} onBlur={field.onBlur} invalid={!!e.amount} />
            </FormField>
          )}
        />
        <FormField label="دلیل" htmlFor={ids.reason} error={e.reason} required className="sm:col-span-2" description="در دفتر کل و لاگ ممیزی ثبت می‌شود.">
          <Textarea id={ids.reason} rows={3} maxLength={1000} aria-invalid={!!e.reason} {...form.register('reason')} />
        </FormField>
      </FieldGroup>
      {create.error ? <ErrorAlert error={create.error} extraErrors={unmatched} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" disabled={create.isPending}>
          {create.isPending && <Spinner />}
          ثبت اصلاحیه
        </Button>
      </DialogFooter>
    </form>
  );
}

export function CreateAdjustmentDialog({ open, onOpenChange, tenantId }: { open: boolean; onOpenChange: (o: boolean) => void; tenantId?: string }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>ثبت اصلاحیه موجودی</DialogTitle>
          <DialogDescription>مرحله ۱ از ۲: موجودی فقط پس از تأیید ادمین دیگری تغییر می‌کند.</DialogDescription>
        </DialogHeader>
        <AdjustmentForm tenantId={tenantId} onDone={() => onOpenChange(false)} />
      </DialogContent>
    </Dialog>
  );
}

export function invalidateWallet(queryClient: ReturnType<typeof useQueryClient>, tenantId: string) {
  void queryClient.invalidateQueries({ queryKey: getGetWalletQueryKey(tenantId) });
  void queryClient.invalidateQueries({ queryKey: [`/admin/v1/tenants/${tenantId}/ledger-entries`] });
}
