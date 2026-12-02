'use client';

import { CheckIcon, KeyRoundIcon, TriangleAlertIcon, XIcon } from 'lucide-react';
import { useId, useState, type ReactNode } from 'react';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Field, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field';
import { Label } from '@/components/ui/label';
import { Spinner } from '@/components/ui/spinner';
import { Textarea } from '@/components/ui/textarea';
import type { Decision } from '@/api/core/model';
import { ErrorAlert } from './feedback';
import { CopyButton, Mono } from './values';

/** Confirmation for irreversible or sensitive actions. */
export function ConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel = 'تأیید',
  destructive,
  pending,
  error,
  onConfirm,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description?: ReactNode;
  confirmLabel?: string;
  destructive?: boolean;
  pending?: boolean;
  error?: unknown;
  onConfirm: () => void;
}) {
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          {description && (
            <AlertDialogDescription asChild>
              <div>{description}</div>
            </AlertDialogDescription>
          )}
        </AlertDialogHeader>
        {error ? <ErrorAlert error={error} /> : null}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={pending}>انصراف</AlertDialogCancel>
          <AlertDialogAction
            variant={destructive ? 'destructive' : 'default'}
            disabled={pending}
            onClick={(e) => {
              e.preventDefault();
              onConfirm();
            }}
          >
            {pending && <Spinner />}
            {confirmLabel}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

/**
 * Approve/reject with a note (DecisionRequest). The note is required (3+
 * characters) when rejecting, like the server's `note_required`.
 */
export function DecisionDialog({
  open,
  onOpenChange,
  title,
  summary,
  ...body
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  summary?: ReactNode;
} & Omit<DecisionBodyProps, 'onCancel'>) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          {summary && (
            <DialogDescription asChild>
              <div>{summary}</div>
            </DialogDescription>
          )}
        </DialogHeader>
        {/* Mounted only while open, so every opening starts from initialDecision. */}
        <DecisionBody {...body} onCancel={() => onOpenChange(false)} />
      </DialogContent>
    </Dialog>
  );
}

interface DecisionBodyProps {
  initialDecision?: Decision;
  pending?: boolean;
  error?: unknown;
  onSubmit: (decision: Decision, note: string | undefined) => void;
  onCancel: () => void;
  approveLabel?: string;
  rejectLabel?: string;
  warning?: ReactNode;
}

function DecisionBody({
  initialDecision = 'approve',
  pending,
  error,
  onSubmit,
  onCancel,
  approveLabel = 'تأیید',
  rejectLabel = 'رد',
  warning,
}: DecisionBodyProps) {
  const [decision, setDecision] = useState<Decision>(initialDecision);
  const [note, setNote] = useState('');
  const [touched, setTouched] = useState(false);
  const noteId = useId();
  const noteError = decision === 'reject' && note.trim().length < 3 ? 'برای رد، دلیل را (حداقل ۳ حرف) بنویسید.' : null;

  return (
    <form
      className="flex flex-col gap-4"
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        setTouched(true);
        if (noteError) return;
        onSubmit(decision, note.trim() || undefined);
      }}
    >
      {warning}
      <div role="radiogroup" aria-label="تصمیم" className="grid grid-cols-2 gap-2">
        {(['approve', 'reject'] as const).map((d) => (
          <Label key={d} className="flex cursor-pointer items-center gap-2 rounded-lg border p-3 has-[:checked]:border-primary has-[:checked]:bg-primary/5">
            <input type="radio" name="decision" value={d} checked={decision === d} onChange={() => setDecision(d)} className="accent-[var(--primary)]" />
            {d === 'approve' ? <CheckIcon className="size-4 text-success" /> : <XIcon className="size-4 text-destructive" />}
            {d === 'approve' ? approveLabel : rejectLabel}
          </Label>
        ))}
      </div>
      <Field data-invalid={touched && !!noteError}>
        <FieldLabel htmlFor={noteId}>{decision === 'reject' ? 'دلیل رد (الزامی)' : 'یادداشت (اختیاری)'}</FieldLabel>
        <Textarea id={noteId} value={note} maxLength={1000} rows={3} aria-invalid={touched && !!noteError} onChange={(e) => setNote(e.target.value)} />
        {touched && noteError ? <FieldError>{noteError}</FieldError> : <FieldDescription>در لاگ ممیزی ثبت می‌شود.</FieldDescription>}
      </Field>
      {error ? <ErrorAlert error={error} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel} disabled={pending}>
          انصراف
        </Button>
        <Button type="submit" variant={decision === 'reject' ? 'destructive' : 'default'} disabled={pending}>
          {pending && <Spinner />}
          ثبت تصمیم
        </Button>
      </DialogFooter>
    </form>
  );
}

/**
 * Shows a secret the server returns exactly once (API key, temporary
 * password). Closing requires confirming it was stored.
 */
export function OneTimeSecretDialog({
  open,
  onClose,
  title,
  secret,
  description,
  details,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  secret: string;
  description?: ReactNode;
  details?: ReactNode;
}) {
  const [saved, setSaved] = useState(false);
  const checkId = useId();
  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o && saved) {
          setSaved(false);
          onClose();
        }
      }}
    >
      <DialogContent showCloseButton={false} onEscapeKeyDown={(e) => !saved && e.preventDefault()} onPointerDownOutside={(e) => e.preventDefault()}>
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <KeyRoundIcon className="size-5 text-primary" />
            {title}
          </DialogTitle>
          {description && <DialogDescription>{description}</DialogDescription>}
        </DialogHeader>
        <Alert>
          <TriangleAlertIcon />
          <AlertTitle>فقط همین یک بار نمایش داده می‌شود</AlertTitle>
          <AlertDescription>پس از بستن این پنجره، دیگر راهی برای دیدن این مقدار نیست. آن را در جای امن ذخیره کنید.</AlertDescription>
        </Alert>
        <div className="flex items-center gap-2 rounded-lg border bg-muted/50 p-3">
          <Mono className="flex-1 text-sm select-all" data-testid="one-time-secret">
            {secret}
          </Mono>
          <CopyButton value={secret} />
        </div>
        {details}
        <div className="flex items-center gap-2">
          <Checkbox id={checkId} checked={saved} onCheckedChange={(v) => setSaved(v === true)} />
          <Label htmlFor={checkId}>مقدار را ذخیره کردم</Label>
        </div>
        <DialogFooter>
          <Button
            type="button"
            disabled={!saved}
            onClick={() => {
              setSaved(false);
              onClose();
            }}
          >
            بستن
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
