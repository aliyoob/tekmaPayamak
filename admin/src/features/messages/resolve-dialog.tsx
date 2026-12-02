'use client';

import { useQueryClient } from '@tanstack/react-query';
import { TriangleAlertIcon } from 'lucide-react';
import { useId, useState } from 'react';
import { toast } from 'sonner';
import {
  getGetMessageQueryKey,
  getListAmbiguousMessagesQueryKey,
  getListMessageRequestsQueryKey,
  getListMessagesQueryKey,
  useResolveAmbiguousMessage,
} from '@/api/messaging/messages/messages';
import type { AdminMessage, AmbiguousDecision } from '@/api/messaging/model';
import { ErrorAlert } from '@/components/common/feedback';
import { Money, Phone } from '@/components/common/values';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Field, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field';
import { Label } from '@/components/ui/label';
import { Spinner } from '@/components/ui/spinner';
import { Textarea } from '@/components/ui/textarea';
import { isApiError } from '@/api/fetcher';
import { messageStatusLabel } from '@/lib/labels';
import { ambiguousDecisionHelp, ambiguousDecisionLabel } from '@/lib/labels-messaging';
import { cn } from '@/lib/utils';
import { ProviderAccountName } from './common';

const DECISIONS: AmbiguousDecision[] = ['failed', 'resend', 'sent'];

/** Operator decision on an AMBIGUOUS message (resolveAmbiguousMessage). */
export function ResolveAmbiguousDialog({
  message,
  open,
  onOpenChange,
}: {
  message: AdminMessage | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>تعیین تکلیف پیام نامشخص</DialogTitle>
          <DialogDescription>
            معلوم نیست این پیام به ارائه‌دهنده رسیده یا نه (مثلاً پاسخ ارسال پس از فرستادن درخواست قطع شد). تا تصمیم شما، مبلغ آن رزرو می‌ماند.
          </DialogDescription>
        </DialogHeader>
        {/* Mounted only while open, so every opening starts without a decision. */}
        {open && message && <ResolveForm message={message} onDone={() => onOpenChange(false)} />}
      </DialogContent>
    </Dialog>
  );
}

function ResolveForm({ message, onDone }: { message: AdminMessage; onDone: () => void }) {
  const queryClient = useQueryClient();
  const [decision, setDecision] = useState<AmbiguousDecision | null>(null);
  const [note, setNote] = useState('');
  const [touched, setTouched] = useState(false);
  const resolve = useResolveAmbiguousMessage({ mutation: { meta: { inlineErrors: true } } });
  const id = useId();
  const noteTooLong = note.length > 1000;

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: getGetMessageQueryKey(message.id) });
    void queryClient.invalidateQueries({ queryKey: getListAmbiguousMessagesQueryKey() });
    void queryClient.invalidateQueries({ queryKey: getListMessagesQueryKey() });
    void queryClient.invalidateQueries({ queryKey: getListMessageRequestsQueryKey() });
  };

  return (
    <form
      noValidate
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        setTouched(true);
        if (!decision || noteTooLong) return;
        resolve.mutate(
          { messageId: message.id, data: { decision, ...(note.trim() ? { note: note.trim() } : {}) } },
          {
            onSuccess: (m) => {
              refresh();
              toast.success(`تصمیم ثبت شد؛ وضعیت جدید: ${messageStatusLabel[m.status]}.`);
              onDone();
            },
            onError: (err) => {
              // Someone (or a delivery report) resolved it meanwhile: show the fresh state.
              if (isApiError(err) && err.code === 'not_ambiguous') refresh();
            },
          },
        );
      }}
    >
      <dl className="grid grid-cols-2 gap-3 rounded-lg border bg-muted/30 p-3 text-sm sm:grid-cols-3">
        <div>
          <dt className="text-xs text-muted-foreground">گیرنده</dt>
          <dd>
            <Phone value={message.recipient} />
          </dd>
        </div>
        <div>
          <dt className="text-xs text-muted-foreground">ارائه‌دهنده</dt>
          <dd>
            <ProviderAccountName id={message.accountId} link={false} />
          </dd>
        </div>
        <div>
          <dt className="text-xs text-muted-foreground">مبلغ رزروشده</dt>
          <dd>
            <Money rial={message.priceGross} />
          </dd>
        </div>
      </dl>
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-2 text-sm font-medium">تصمیم</legend>
        {DECISIONS.map((d) => (
          <Label
            key={d}
            className={cn(
              'flex cursor-pointer items-start gap-3 rounded-lg border p-3 font-normal has-[:checked]:border-primary has-[:checked]:bg-primary/5',
              touched && !decision && 'border-destructive',
            )}
          >
            <input
              type="radio"
              name={`${id}-decision`}
              value={d}
              checked={decision === d}
              onChange={() => setDecision(d)}
              className="mt-1 accent-[var(--primary)]"
              aria-describedby={`${id}-${d}-help`}
            />
            <span className="flex flex-col gap-0.5">
              <span className="font-medium">{ambiguousDecisionLabel[d]}</span>
              <span id={`${id}-${d}-help`} className="text-xs text-muted-foreground">
                {ambiguousDecisionHelp[d]}
              </span>
            </span>
          </Label>
        ))}
        {touched && !decision && (
          <p role="alert" className="text-sm text-destructive">
            یکی از گزینه‌ها را انتخاب کنید.
          </p>
        )}
      </fieldset>
      {decision === 'resend' && (
        <Alert>
          <TriangleAlertIcon />
          <AlertDescription>
            اگر ارائه‌دهنده پیام را واقعاً فرستاده باشد، گیرنده آن را دو بار دریافت می‌کند. پیش از ارسال دوباره، گزارش ارائه‌دهنده را بررسی کنید.
          </AlertDescription>
        </Alert>
      )}
      <Field data-invalid={noteTooLong}>
        <FieldLabel htmlFor={`${id}-note`}>یادداشت (اختیاری)</FieldLabel>
        <Textarea id={`${id}-note`} rows={3} value={note} aria-invalid={noteTooLong} onChange={(e) => setNote(e.target.value)} />
        {noteTooLong ? <FieldError>یادداشت حداکثر ۱۰۰۰ حرف است.</FieldError> : <FieldDescription>در تاریخچه پیام و لاگ ممیزی ثبت می‌شود.</FieldDescription>}
      </Field>
      {resolve.error ? <ErrorAlert error={resolve.error} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone} disabled={resolve.isPending}>
          انصراف
        </Button>
        <Button type="submit" variant={decision === 'failed' ? 'destructive' : 'default'} disabled={resolve.isPending}>
          {resolve.isPending && <Spinner />}
          ثبت تصمیم
        </Button>
      </DialogFooter>
    </form>
  );
}
