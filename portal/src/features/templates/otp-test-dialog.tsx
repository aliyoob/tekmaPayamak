'use client';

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
  Input,
  MobileText,
  Switch,
  toast,
  toPersianDigits,
} from '@tekma/ui';
import { FlaskConical, Send } from 'lucide-react';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { useSendOtpTest } from '@/api/generated/messaging/messaging';
import type { Template } from '@/api/generated/model';
import { useCan } from '@/features/auth/session';
import { SmsBubble } from '@/features/send/phone-preview';
import { errorMessage } from '@/lib/errors';
import { fillTemplate } from './params';

/** Sends an approved template to the member's own mobile (live or simulated). */
export function OtpTestDialog({ template, onOpenChange }: { template: Template | null; onOpenChange: (o: boolean) => void }) {
  return (
    <Dialog open={!!template} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        {template && <OtpTestForm key={template.id} template={template} onDone={() => onOpenChange(false)} />}
      </DialogContent>
    </Dialog>
  );
}

function OtpTestForm({ template, onDone }: { template: Template; onDone: () => void }) {
  const { me } = useCan();
  const queryClient = useQueryClient();
  const router = useRouter();
  const account = me?.account;
  const canLive = !!account && account.canSend && account.kycLevel >= 1 && account.status === 'active';
  const [params, setParams] = useState<string[]>(() =>
    Array.from({ length: template.paramCount }, (_, i) => (i === 0 && template.kind === 'otp' ? String(Math.floor(10_000 + Math.random() * 89_999)) : '')),
  );
  const [sandbox, setSandbox] = useState(!canLive);
  const send = useSendOtpTest({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (r) => {
        void queryClient.invalidateQueries({
          predicate: (q) => typeof q.queryKey[0] === 'string' && /\/portal\/v1\/(message|dashboard|wallet)/.test(q.queryKey[0]),
        });
        toast.success(r.sandbox ? 'ارسال آزمایشی ثبت شد.' : 'پیام به موبایل شما ارسال شد.', {
          action: { label: 'گزارش', onClick: () => router.push(`/messages?requestId=${r.requestIds[0]}`) },
        });
        onDone();
      },
    },
  });
  const missing = params.some((p) => !p.trim());

  return (
    <form
      noValidate
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault();
        if (!missing) send.mutate({ data: { templateId: template.id, params, sandbox: !canLive || sandbox } });
      }}
    >
      <DialogHeader>
        <DialogTitle>ارسال آزمایشی الگو</DialogTitle>
        <DialogDescription className="flex flex-wrap items-center gap-1">
          به موبایل شما <MobileText value={me?.user.mobile} className="font-medium text-foreground" />
        </DialogDescription>
      </DialogHeader>
      {params.length > 0 && (
        <div className="grid gap-3 sm:grid-cols-2">
          {params.map((p, i) => (
            <Field key={i} label={`متغیر ${toPersianDigits(i + 1)}`} description={i === 0 && template.kind === 'otp' ? 'کد تأیید' : undefined}>
              <Input
                value={p}
                dir="auto"
                maxLength={100}
                onChange={(e) => setParams((ps) => ps.map((x, j) => (j === i ? e.target.value : x)))}
                placeholder={`{${i}}`}
              />
            </Field>
          ))}
        </div>
      )}
      <div className="rounded-2xl bg-muted/40 p-4">
        <SmsBubble body={fillTemplate(template.body, params)} />
      </div>
      <label className="flex items-center gap-3 rounded-2xl border p-3.5">
        <FlaskConical className="size-4 text-tone-violet" />
        <span className="flex flex-1 flex-col">
          <span className="text-sm font-medium">ارسال آزمایشی</span>
          <span className="text-xs text-muted-foreground">{canLive ? 'بدون هزینه؛ پیامکی ارسال نمی‌شود.' : 'تا تکمیل احراز هویت فقط آزمایشی.'}</span>
        </span>
        <Switch checked={!canLive || sandbox} disabled={!canLive} onCheckedChange={setSandbox} aria-label="ارسال آزمایشی" />
      </label>
      <FormError>{send.error ? errorMessage(send.error) : null}</FormError>
      <DialogFooter>
        <Button type="button" variant="secondary" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" loading={send.isPending} disabled={missing}>
          <Send className="rtl:-scale-x-100" />
          ارسال
        </Button>
      </DialogFooter>
    </form>
  );
}
