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
  FileDrop,
  FormError,
  Input,
  Textarea,
  toast,
} from '@tekma/ui';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { useCreateTicket } from '@/api/generated/support/support';
import type { TicketCategory } from '@/api/generated/model';
import { errorMessage } from '@/lib/errors';
import { ticketCategoryLabel } from '@/lib/labels';
import { ATTACH_ACCEPT, ATTACH_MAX, PendingChips, useAttachments } from './attachments';
import { CATEGORY_ICON } from './labels';

const CATEGORIES = Object.keys(ticketCategoryLabel) as TicketCategory[];

export function NewTicketDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">{open && <NewTicketForm onDone={() => onOpenChange(false)} />}</DialogContent>
    </Dialog>
  );
}

function NewTicketForm({ onDone }: { onDone: () => void }) {
  const router = useRouter();
  const queryClient = useQueryClient();
  const [subject, setSubject] = useState('');
  const [category, setCategory] = useState<TicketCategory | null>(null);
  const [body, setBody] = useState('');
  const [submitted, setSubmitted] = useState(false);
  const files = useAttachments();
  const create = useCreateTicket({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (t) => {
        toast.success('تیکت ثبت شد.');
        void queryClient.invalidateQueries({ predicate: (q) => typeof q.queryKey[0] === 'string' && q.queryKey[0].startsWith('/portal/v1/tickets') });
        onDone();
        router.push(`/support/${t.id}`);
      },
    },
  });
  const errors = {
    subject: submitted && subject.trim().length < 3 ? 'موضوع را کوتاه و روشن بنویسید.' : null,
    category: submitted && !category ? 'دسته را انتخاب کنید.' : null,
    body: submitted && body.trim().length < 3 ? 'شرح درخواست را بنویسید.' : null,
  };

  return (
    <form
      noValidate
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault();
        setSubmitted(true);
        if (subject.trim().length < 3 || !category || body.trim().length < 3 || files.uploading) return;
        create.mutate({ data: { subject: subject.trim(), category, body: body.trim(), ...(files.ids.length ? { attachmentIds: files.ids } : {}) } });
      }}
    >
      <DialogHeader>
        <DialogTitle>تیکت جدید</DialogTitle>
        <DialogDescription>معمولاً در کمتر از یک ساعت کاری پاسخ می‌دهیم.</DialogDescription>
      </DialogHeader>
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-2 text-sm font-medium">دسته</legend>
        <div className="flex flex-wrap gap-2" role="radiogroup" aria-label="دسته">
          {CATEGORIES.map((c) => {
            const Icon = CATEGORY_ICON[c];
            const on = category === c;
            return (
              <button
                key={c}
                type="button"
                role="radio"
                aria-checked={on}
                onClick={() => setCategory(c)}
                className={cn(
                  'inline-flex h-9 items-center gap-1.5 rounded-full border px-3.5 text-[0.8125rem] font-medium transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/40 [&_svg]:size-4',
                  on
                    ? 'border-primary bg-primary text-primary-foreground shadow-primary'
                    : 'bg-card text-muted-foreground hover:bg-muted hover:text-foreground',
                )}
              >
                <Icon />
                {ticketCategoryLabel[c]}
              </button>
            );
          })}
        </div>
        {errors.category && <p className="text-[0.8125rem] text-destructive">{errors.category}</p>}
      </fieldset>
      <Field label="موضوع" error={errors.subject}>
        <Input value={subject} onChange={(e) => setSubject(e.target.value)} maxLength={150} placeholder="مثلاً تأخیر در گزارش تحویل" />
      </Field>
      <Field label="شرح" error={errors.body}>
        <Textarea
          value={body}
          onChange={(e) => setBody(e.target.value)}
          rows={5}
          maxLength={5000}
          placeholder="چه اتفاقی افتاد؟ شناسه درخواست یا شماره را هم بنویسید."
        />
      </Field>
      <div className="flex flex-col gap-3">
        <FileDrop
          accept={ATTACH_ACCEPT}
          maxSize={ATTACH_MAX}
          multiple
          onFiles={files.add}
          onError={(m) => toast.error(m)}
          title={
            <>
              پیوست را رها کنید یا <span className="text-primary">انتخاب کنید</span>
            </>
          }
          hint="JPG، PNG یا PDF تا ۱۰ مگابایت · حداکثر ۵ فایل"
          className="[&_label]:py-5"
        />
        <PendingChips items={files.items} onRemove={files.remove} />
      </div>
      <FormError>{create.error ? errorMessage(create.error) : null}</FormError>
      <DialogFooter>
        <Button type="button" variant="secondary" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" loading={create.isPending} disabled={files.uploading}>
          ثبت تیکت
        </Button>
      </DialogFooter>
    </form>
  );
}
