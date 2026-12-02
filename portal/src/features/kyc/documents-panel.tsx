'use client';

import { useQueryClient } from '@tanstack/react-query';
import { Button, cn, FileDrop, formatBytes, IconTile, StatusBadge, toast, toPersianDigits, WizardFooter } from '@tekma/ui';
import { ChevronDown, ChevronLeft, FileImage, FileStack, FileText, Info, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { getGetKycQueryKey, getUploadKycDocumentUrl, useDeleteKycDocument } from '@/api/generated/kyc/kyc';
import type { KycDocument, KycDocumentType, KycReasonCode, KycState } from '@/api/generated/model';
import { documentLabel, documentStatusLabel, kycErrorMessage, reasonText } from './labels';
import { PanelHeader } from './panel-header';
import { OPTIONAL_DOC_TYPES, requiredDocTypes } from './steps';
import { useUpload } from './upload';

const ACCEPT = 'image/jpeg,image/png,application/pdf';
const MAX = 10 * 1024 * 1024;

/** The documents of a manual case: one card per required type, optional ones folded. */
export function DocumentsPanel({
  state,
  level,
  reason,
  readOnly,
  onUploaded,
  onContinue,
}: {
  state: KycState;
  level: number;
  reason: KycReasonCode | null;
  readOnly?: boolean;
  onUploaded?: () => void;
  onContinue: () => void;
}) {
  const required = requiredDocTypes(state, level);
  const [showOptional, setShowOptional] = useState(() => state.documents.some((d) => OPTIONAL_DOC_TYPES.includes(d.type)));
  const ready = required.every((t) => state.documents.some((d) => d.type === t && d.status !== 'rejected'));
  const missing = required.filter((t) => !state.documents.some((d) => d.type === t && d.status !== 'rejected')).length;

  return (
    <div className="flex flex-col gap-6">
      <PanelHeader icon={<FileStack />} tone="sky" title="مدارک" subtitle="تصویر واضح و کامل؛ JPG، PNG یا PDF تا ۱۰ مگابایت." />
      {reason && (
        <div className="flex gap-3 rounded-2xl border border-tone-orange/25 bg-tone-amber-soft/60 p-4 text-sm">
          <Info className="mt-0.5 size-4 shrink-0 text-tone-orange" aria-hidden />
          <p className="leading-6">
            <span className="font-bold">{reasonText[reason].text}</span> <span className="text-muted-foreground">{reasonText[reason].fix}</span>
          </p>
        </div>
      )}
      <div className="grid gap-4 md:grid-cols-2">
        {required.map((t) => (
          <DocCard key={t} type={t} docs={state.documents.filter((d) => d.type === t)} required readOnly={readOnly} onUploaded={onUploaded} />
        ))}
      </div>

      <div className="flex flex-col gap-4">
        <button
          type="button"
          onClick={() => setShowOptional((v) => !v)}
          aria-expanded={showOptional}
          className="flex items-center gap-2 self-start rounded-lg text-sm font-medium text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40"
        >
          <ChevronDown className={cn('size-4 transition-transform', showOptional && 'rotate-180')} />
          مدارک دیگر (اختیاری)
        </button>
        {showOptional && (
          <div className="grid animate-fade-up gap-4 md:grid-cols-3">
            {OPTIONAL_DOC_TYPES.map((t) => (
              <DocCard key={t} type={t} docs={state.documents.filter((d) => d.type === t)} compact readOnly={readOnly} onUploaded={onUploaded} />
            ))}
          </div>
        )}
      </div>

      {!readOnly && (
        <WizardFooter>
          <p className="text-[0.8125rem] text-muted-foreground" aria-live="polite">
            {ready ? 'مدارک لازم کامل است.' : `${toPersianDigits(missing)} مدرک لازم مانده است.`}
          </p>
          <Button onClick={onContinue} disabled={!ready}>
            ادامه
            <ChevronLeft className="ltr:rotate-180" />
          </Button>
        </WizardFooter>
      )}
    </div>
  );
}

function DocCard({
  type,
  docs,
  required = false,
  compact = false,
  readOnly = false,
  onUploaded,
}: {
  type: KycDocumentType;
  docs: KycDocument[];
  required?: boolean;
  compact?: boolean;
  readOnly?: boolean;
  onUploaded?: () => void;
}) {
  const queryClient = useQueryClient();
  const upload = useUpload<KycDocument>();
  const remove = useDeleteKycDocument({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: () => queryClient.invalidateQueries({ queryKey: getGetKycQueryKey() }),
      onError: (e) => toast.error(kycErrorMessage(e)),
    },
  });
  const info = documentLabel[type];
  const live = docs.filter((d) => d.status !== 'rejected');
  const accepted = docs.some((d) => d.status === 'accepted');
  const latest = docs[0];
  const status = latest ? documentStatusLabel[latest.status] : null;

  const send = async (file: File) => {
    const form = new FormData();
    form.append('type', type);
    form.append('file', file);
    try {
      await upload.run(getUploadKycDocumentUrl(), form);
      toast.success(`${info.label} بارگذاری شد.`);
      onUploaded?.();
      await queryClient.invalidateQueries({ queryKey: getGetKycQueryKey() });
    } catch (e) {
      if (!(e instanceof DOMException)) toast.error(kycErrorMessage(e));
    }
  };

  return (
    <section
      className={cn(
        'flex flex-col gap-3 rounded-2xl border bg-card p-4 shadow-card transition-colors',
        latest?.status === 'rejected' && live.length === 0 && 'border-destructive/40',
        accepted && 'border-tone-green/40',
      )}
      aria-label={info.label}
    >
      <div className="flex items-start gap-3">
        <IconTile tone={accepted ? 'green' : latest?.status === 'rejected' && live.length === 0 ? 'rose' : 'sky'} size="sm">
          {type === 'selfie' || type === 'national_card' ? <FileImage /> : <FileText />}
        </IconTile>
        <div className="min-w-0 flex-1">
          <h3 className="text-sm font-bold">{info.label}</h3>
          <p className="text-xs text-muted-foreground">{info.hint}</p>
        </div>
        {status ? <StatusBadge tone={status.tone}>{status.label}</StatusBadge> : required ? <StatusBadge tone="neutral">لازم</StatusBadge> : null}
      </div>
      {latest?.status === 'rejected' && latest.reason && (
        <p className="rounded-xl bg-tone-rose-soft px-3 py-2 text-xs leading-5 text-tone-rose">
          {reasonText[latest.reason].text} {reasonText[latest.reason].fix}
        </p>
      )}
      {docs.length > 0 && (
        <ul className="flex flex-col gap-2">
          {docs.map((d) => (
            <li key={d.id} className="flex items-center gap-2 rounded-xl bg-muted/40 px-3 py-2 text-xs">
              <span dir="auto" className="min-w-0 flex-1 truncate">
                {d.fileName}
              </span>
              <span className="shrink-0 text-muted-foreground">{formatBytes(d.size)}</span>
              {!readOnly && d.status !== 'accepted' && (
                <button
                  type="button"
                  onClick={() => remove.mutate({ documentId: d.id })}
                  disabled={remove.isPending}
                  aria-label={`حذف ${d.fileName}`}
                  className="grid size-7 shrink-0 place-items-center rounded-lg text-muted-foreground outline-none hover:bg-card hover:text-destructive focus-visible:ring-2 focus-visible:ring-ring/40 disabled:opacity-50"
                >
                  <Trash2 className="size-3.5" />
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
      {upload.uploading && (
        <div className="flex items-center gap-3" role="status" aria-label="در حال بارگذاری">
          <div className="h-2 flex-1 overflow-hidden rounded-full bg-muted">
            <div className="h-full rounded-full bg-primary transition-[width] duration-200" style={{ width: `${Math.round((upload.progress ?? 0) * 100)}%` }} />
          </div>
          <span className="w-10 text-end text-xs tabular-nums-fa text-muted-foreground">{toPersianDigits(Math.round((upload.progress ?? 0) * 100))}٪</span>
        </div>
      )}
      {!readOnly && !accepted && !upload.uploading && (
        <FileDrop
          accept={ACCEPT}
          maxSize={MAX}
          onFiles={(files) => files[0] && void send(files[0])}
          onError={(m) => toast.error(m)}
          title={live.length > 0 ? 'جایگزینی یا افزودن فایل' : compact ? 'انتخاب فایل' : undefined}
          hint={compact ? undefined : 'JPG، PNG یا PDF'}
          className={cn(live.length > 0 || compact ? '[&>label]:py-4 [&>label>span:first-child]:hidden' : '')}
        />
      )}
    </section>
  );
}
