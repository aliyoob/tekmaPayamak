'use client';

import { AlertTriangle, HelpCircle } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import { cn } from '../lib/cn';
import { Button } from './button';
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from './dialog';

export interface ConfirmDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: ReactNode;
  /** One or two short sentences: what happens and whether it can be undone. */
  description?: ReactNode;
  /** Default «تأیید»; name the action («حذف کلید», «پرداخت ۵۰۰ هزار تومان»). */
  confirmLabel?: ReactNode;
  cancelLabel?: ReactNode;
  /** `danger` for destructive actions (red button, warning icon). */
  tone?: 'default' | 'danger';
  /** May return a promise: the button shows a spinner and the dialog closes when it resolves (stays open if it throws). */
  onConfirm: () => unknown | Promise<unknown>;
  /** Extra content (e.g. a summary of the money action). */
  children?: ReactNode;
}

/** Confirmation for destructive or money actions only (not for routine saves). */
export function ConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel = 'تأیید',
  cancelLabel = 'انصراف',
  tone = 'default',
  onConfirm,
  children,
}: ConfirmDialogProps) {
  const [pending, setPending] = useState(false);
  const danger = tone === 'danger';
  return (
    <Dialog open={open} onOpenChange={(o) => !pending && onOpenChange(o)}>
      <DialogContent showCloseButton={false} className="sm:max-w-sm">
        <DialogHeader className="items-center pe-0 text-center sm:items-start sm:text-start">
          <span
            className={cn(
              'mb-2 grid size-12 place-items-center rounded-2xl',
              danger ? 'bg-tone-rose-soft text-tone-rose' : 'bg-tone-indigo-soft text-tone-indigo',
            )}
            aria-hidden
          >
            {danger ? <AlertTriangle className="size-6" /> : <HelpCircle className="size-6" />}
          </span>
          <DialogTitle>{title}</DialogTitle>
          {description ? <DialogDescription>{description}</DialogDescription> : <DialogDescription className="sr-only">تأیید عملیات</DialogDescription>}
        </DialogHeader>
        {children}
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="secondary" disabled={pending}>
              {cancelLabel}
            </Button>
          </DialogClose>
          <Button
            variant={danger ? 'destructive' : 'default'}
            loading={pending}
            onClick={async () => {
              setPending(true);
              try {
                await onConfirm();
                onOpenChange(false);
              } catch {
                // The caller shows the error (toast / inline); keep the dialog open.
              } finally {
                setPending(false);
              }
            }}
          >
            {confirmLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
