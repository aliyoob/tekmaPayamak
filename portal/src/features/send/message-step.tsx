'use client';

import { Badge, Button, cn, Field, Select, SelectContent, SelectItem, SelectTrigger, SelectValue, Skeleton, Textarea, toPersianDigits } from '@tekma/ui';
import { Braces, Link2, Megaphone, Plus, Star } from 'lucide-react';
import Link from 'next/link';
import { useRef } from 'react';
import type { ContactField, Line } from '@/api/generated/model';
import { lineClassLabel } from '@/lib/labels';
import { filledRows, type SendDraft } from './draft';
import { SmsBubble } from './phone-preview';
import { hasLink, hasOptOut, OPT_OUT_TEXT, smsInfo } from './sms';
import { SmsCounter } from './sms-counter';

const CLASS_TONE = { advertising: 'orange', service: 'sky', otp: 'violet' } as const;

export function LineOption({ line }: { line: Line }) {
  return (
    <span className="flex items-center gap-2">
      <span dir="ltr" className="font-mono font-bold tabular-nums-fa">
        {toPersianDigits(line.number)}
      </span>
      <Badge tone={CLASS_TONE[line.class]}>{lineClassLabel[line.class]}</Badge>
      {line.isDefault && (
        <Badge tone="outline">
          <Star />
          پیش‌فرض
        </Badge>
      )}
    </span>
  );
}

export function MessageStep({
  draft,
  update,
  lines,
  linesLoading,
  fields,
  previewBody,
}: {
  draft: SendDraft;
  update: (patch: Partial<SendDraft>) => void;
  lines: Line[] | undefined;
  linesLoading: boolean;
  fields: ContactField[] | undefined;
  previewBody: string;
}) {
  const textarea = useRef<HTMLTextAreaElement>(null);
  const line = lines?.find((l) => l.number === draft.sender);
  const personal = draft.mode === 'groups' || draft.mode === 'file';
  const info = smsInfo(draft.body);
  const advertising = line?.class === 'advertising';
  const missingOptOut = advertising && draft.mode !== 'p2p' && draft.body.trim() !== '' && !hasOptOut(draft.body);

  const insert = (token: string) => {
    const el = textarea.current;
    const start = el?.selectionStart ?? draft.body.length;
    const end = el?.selectionEnd ?? draft.body.length;
    const next = draft.body.slice(0, start) + token + draft.body.slice(end);
    update({ body: next });
    requestAnimationFrame(() => {
      el?.focus();
      el?.setSelectionRange(start + token.length, start + token.length);
    });
  };

  const p2pRows = filledRows(draft.p2p);
  const longest = p2pRows.reduce((best, r) => (smsInfo(r.body).parts > smsInfo(best).parts ? r.body : best), p2pRows[0]?.body ?? '');

  return (
    <div className="flex flex-col gap-5">
      <Field label="خط ارسال">
        {linesLoading ? (
          <Skeleton className="h-11 rounded-xl" />
        ) : lines?.length ? (
          <Select value={draft.sender ?? undefined} onValueChange={(sender) => update({ sender })}>
            <SelectTrigger>
              <SelectValue placeholder="انتخاب خط" />
            </SelectTrigger>
            <SelectContent>
              {lines.map((l) => (
                <SelectItem key={l.id} value={l.number}>
                  <LineOption line={l} />
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : (
          <div className="flex items-center justify-between gap-3 rounded-xl border border-dashed p-3 text-sm text-muted-foreground">
            خط فعالی برای ارسال ندارید.
            <Button asChild variant="link" size="sm">
              <Link href="/lines">خطوط</Link>
            </Button>
          </div>
        )}
      </Field>

      {draft.mode === 'p2p' ? (
        <div className="flex flex-col gap-3 rounded-2xl border bg-muted/30 p-4">
          <p className="text-sm">متن هر گیرنده در مرحله قبل وارد شده است؛ طولانی‌ترین متن:</p>
          <SmsCounter info={smsInfo(longest)} />
        </div>
      ) : (
        <Field label="متن پیام">
          <Textarea
            ref={textarea}
            rows={6}
            value={draft.body}
            onChange={(e) => update({ body: e.target.value })}
            placeholder="متن پیام را بنویسید…"
            aria-invalid={info.tooLong || undefined}
            className="min-h-40 text-[0.9375rem]"
          />
          <SmsCounter info={info} />
        </Field>
      )}

      {draft.mode !== 'p2p' && (personal || advertising) && (
        <div className="flex flex-wrap items-center gap-2">
          {personal && (
            <>
              <span className="flex items-center gap-1 text-xs text-muted-foreground">
                <Braces className="size-3.5" />
                متغیر:
              </span>
              <TokenChip onClick={() => insert('{name}')}>نام</TokenChip>
              {fields?.map((f) => (
                <TokenChip key={f.key} onClick={() => insert(`{${f.key}}`)}>
                  {f.label}
                </TokenChip>
              ))}
            </>
          )}
          {missingOptOut && (
            <TokenChip tone="orange" onClick={() => update({ body: `${draft.body.trimEnd()}\n${OPT_OUT_TEXT}` })}>
              <Plus className="size-3" />
              {OPT_OUT_TEXT}
            </TokenChip>
          )}
        </div>
      )}

      <div className="flex flex-col gap-2">
        {missingOptOut && (
          <Hint tone="orange" icon={<Megaphone />}>
            پیام تبلیغاتی باید «{OPT_OUT_TEXT}» داشته باشد.
          </Hint>
        )}
        {draft.mode !== 'p2p' && hasLink(draft.body) && (
          <Hint tone="sky" icon={<Link2 />}>
            متن پیوند دارد؛ برخی اپراتورها آن را کندتر تحویل می‌دهند.
          </Hint>
        )}
      </div>

      <div className="rounded-2xl bg-muted/40 p-4 lg:hidden">
        <p className="mb-3 text-xs text-muted-foreground">پیش‌نمایش</p>
        <SmsBubble body={previewBody} />
      </div>
    </div>
  );
}

function TokenChip({ children, onClick, tone = 'indigo' }: { children: React.ReactNode; onClick: () => void; tone?: 'indigo' | 'orange' }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={cn(
        'inline-flex h-7 items-center gap-1 rounded-lg border border-dashed px-2.5 text-xs font-medium transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/40',
        tone === 'indigo'
          ? 'border-primary/40 bg-primary-soft text-primary hover:bg-primary-soft/70'
          : 'border-tone-orange/40 bg-tone-orange-soft text-tone-orange hover:opacity-80',
      )}
    >
      {children}
    </button>
  );
}

export function Hint({ children, icon, tone }: { children: React.ReactNode; icon: React.ReactNode; tone: 'orange' | 'sky' | 'rose' | 'green' | 'amber' }) {
  const cls = {
    orange: 'bg-tone-orange-soft text-tone-orange',
    sky: 'bg-tone-sky-soft text-tone-sky',
    rose: 'bg-tone-rose-soft text-tone-rose',
    green: 'bg-tone-green-soft text-tone-green',
    amber: 'bg-tone-amber-soft text-tone-amber',
  }[tone];
  return (
    <p className={cn('flex items-start gap-2 rounded-xl px-3 py-2.5 text-[0.8125rem] leading-6 [&_svg]:mt-1 [&_svg]:size-4 [&_svg]:shrink-0', cls)}>
      {icon}
      <span className="text-foreground/85">{children}</span>
    </p>
  );
}
