'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import {
  Button,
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
  Textarea,
  toast,
  toPersianDigits,
} from '@tekma/ui';
import { Braces, FileText, KeyRound } from 'lucide-react';
import { useRef, useState } from 'react';
import { Controller, useForm, useWatch } from 'react-hook-form';
import { z } from 'zod';
import { isApiError } from '@/api/fetcher';
import { getListTemplatesQueryKey, useCreateTemplate } from '@/api/generated/messaging/messaging';
import { smsInfo } from '@/features/send/sms';
import { SmsCounter } from '@/features/send/sms-counter';
import { applyFieldErrors, errorMessage } from '@/lib/errors';
import { fillTemplate, nextParam, paramsProblem, templateParams } from './params';
import { TemplateBody } from './template-body';

const schema = z
  .object({
    kind: z.enum(['otp', 'text']),
    title: z.string().trim().max(100, 'عنوان حداکثر ۱۰۰ نویسه است.'),
    body: z.string().trim().min(3, 'متن الگو را بنویسید.').max(1000, 'متن الگو حداکثر ۱۰۰۰ نویسه است.'),
  })
  .superRefine((v, ctx) => {
    const p = paramsProblem(v.body);
    if (p) ctx.addIssue({ code: 'custom', path: ['body'], message: p });
    else if (v.kind === 'otp' && !templateParams(v.body).length)
      ctx.addIssue({ code: 'custom', path: ['body'], message: 'الگوی کد تأیید دست‌کم یک متغیر {0} برای کد لازم دارد.' });
  });
type Values = z.infer<typeof schema>;

const SAMPLE = ['۵۸۲۱۴', 'سارا', '۱۴۰۵/۰۹/۱۲'];

export function CreateTemplateDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const queryClient = useQueryClient();
  const textarea = useRef<HTMLTextAreaElement | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const form = useForm<Values>({ resolver: zodResolver(schema), defaultValues: { kind: 'otp', title: '', body: '' } });
  const body = useWatch({ control: form.control, name: 'body' });
  const create = useCreateTemplate({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: () => {
        toast.success('الگو برای بررسی ارسال شد.');
        void queryClient.invalidateQueries({ queryKey: getListTemplatesQueryKey() });
        form.reset();
        onOpenChange(false);
      },
      onError: (e) => {
        const rest = applyFieldErrors(e, form.setError, { fields: ['kind', 'title', 'body'] });
        if (!isApiError(e) || !e.fieldErrors.length || rest.length) setFormError(errorMessage(e));
      },
    },
  });

  const insertParam = () => {
    const token = `{${nextParam(body)}}`;
    const el = textarea.current;
    const start = el?.selectionStart ?? body.length;
    const end = el?.selectionEnd ?? body.length;
    form.setValue('body', body.slice(0, start) + token + body.slice(end), { shouldValidate: form.formState.isSubmitted });
    requestAnimationFrame(() => {
      el?.focus();
      el?.setSelectionRange(start + token.length, start + token.length);
    });
  };

  const params = templateParams(body);
  const { ref: bodyRef, ...bodyField } = form.register('body');

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) setFormError(null);
        onOpenChange(o);
      }}
    >
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>الگوی جدید</DialogTitle>
          <DialogDescription>پس از تأیید کارشناس، با API قابل ارسال است.</DialogDescription>
        </DialogHeader>
        <form
          noValidate
          className="flex flex-col gap-5"
          onSubmit={form.handleSubmit((v) => {
            setFormError(null);
            create.mutate({ data: { kind: v.kind, body: v.body, ...(v.title ? { title: v.title } : {}) } });
          })}
        >
          <Controller
            control={form.control}
            name="kind"
            render={({ field }) => (
              <RadioGroup aria-label="نوع الگو" value={field.value} onValueChange={field.onChange} className="grid grid-cols-2 gap-3">
                <RadioCard value="otp" className="p-3">
                  <IconTile tone="violet" size="sm">
                    <KeyRound />
                  </IconTile>
                  <span className="text-sm font-bold">کد تأیید</span>
                </RadioCard>
                <RadioCard value="text" className="p-3">
                  <IconTile tone="sky" size="sm">
                    <FileText />
                  </IconTile>
                  <span className="text-sm font-bold">متن خدماتی</span>
                </RadioCard>
              </RadioGroup>
            )}
          />
          <Field label="عنوان" error={form.formState.errors.title?.message}>
            <Input {...form.register('title')} placeholder="مثلاً کد ورود" maxLength={100} />
          </Field>
          <Field
            label="متن الگو"
            error={form.formState.errors.body?.message}
            labelEnd={
              <Button type="button" variant="soft" size="sm" onClick={insertParam} disabled={params.length >= 10}>
                <Braces />
                متغیر {`{${toPersianDigits(nextParam(body))}}`}
              </Button>
            }
          >
            <Textarea
              {...bodyField}
              ref={(el) => {
                bodyRef(el);
                textarea.current = el;
              }}
              rows={4}
              placeholder="کد تأیید شما: {0}"
            />
            <SmsCounter info={smsInfo(fillTemplate(body, SAMPLE))} />
          </Field>
          {body.trim() && (
            <div className="flex flex-col gap-2 rounded-2xl bg-muted/50 p-4">
              <span className="text-xs text-muted-foreground">پیش‌نمایش{params.length ? ` · ${toPersianDigits(params.length)} متغیر` : ''}</span>
              <TemplateBody body={body} />
            </div>
          )}
          <FormError>{formError}</FormError>
          <DialogFooter>
            <Button type="button" variant="secondary" onClick={() => onOpenChange(false)}>
              انصراف
            </Button>
            <Button type="submit" loading={create.isPending}>
              ارسال برای بررسی
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
