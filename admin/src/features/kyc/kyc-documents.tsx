'use client';

import { useQueryClient } from '@tanstack/react-query';
import { CheckIcon, EyeIcon, XIcon } from 'lucide-react';
import { useId, useState } from 'react';
import { toast } from 'sonner';
import { getGetKycCaseQueryKey, getKycDocumentContent, getKycLivenessMedia, useReviewKycDocument } from '@/api/kyc/kyc/kyc';
import type { KycCase, KycDocument, KycLivenessSession, KycReasonCode } from '@/api/kyc/model';
import { ErrorAlert } from '@/components/common/feedback';
import { FileTypeIcon, FileViewerDialog, type ViewableFile } from '@/components/common/file-viewer';
import { DateTime, StatusBadge } from '@/components/common/values';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Spinner } from '@/components/ui/spinner';
import { useCan } from '@/features/auth/session';
import { errorMessage } from '@/lib/errors';
import { formatBytes } from '@/lib/format';
import {
  DOCUMENT_REJECT_REASONS,
  kycCaseDocumentTypeLabel,
  kycDocumentStatusLabel,
  kycDocumentStatusTone,
  kycLivenessStatusLabel,
  kycLivenessStatusTone,
  kycReasonCustomerText,
  kycReasonLabel,
} from '@/lib/labels-kyc';
import { ReasonText } from './common';

function useDocumentReview(tenantId: string) {
  const queryClient = useQueryClient();
  return useReviewKycDocument({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (doc) => {
        // Patch the cached case instead of refetching it (each case load is an audited view).
        queryClient.setQueryData<KycCase>(getGetKycCaseQueryKey(tenantId), (c) =>
          c ? { ...c, documents: c.documents.map((d) => (d.id === doc.id ? doc : d)) } : c,
        );
        toast.success(doc.status === 'accepted' ? 'مدرک پذیرفته شد.' : 'مدرک رد شد و به مشتری اطلاع داده شد.');
      },
    },
  });
}

function RejectDocumentDialog({ tenantId, doc, onClose }: { tenantId: string; doc: KycDocument; onClose: () => void }) {
  const reasonId = useId();
  const [reason, setReason] = useState<KycReasonCode | ''>('');
  const [touched, setTouched] = useState(false);
  const review = useDocumentReview(tenantId);
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>رد مدرک «{kycCaseDocumentTypeLabel[doc.type]}»</DialogTitle>
          <DialogDescription>مشتری متن ثابت دلیل را می‌بیند و مدرک تازه بارگذاری می‌کند.</DialogDescription>
        </DialogHeader>
        <form
          noValidate
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            setTouched(true);
            if (!reason) return;
            review.mutate({ tenantId, documentId: doc.id, data: { decision: 'reject', reason } }, { onSuccess: onClose });
          }}
        >
          <Field data-invalid={touched && !reason}>
            <FieldLabel htmlFor={reasonId}>دلیل رد</FieldLabel>
            <Select value={reason} onValueChange={(v) => setReason(v as KycReasonCode)}>
              <SelectTrigger id={reasonId} className="w-full" aria-invalid={touched && !reason}>
                <SelectValue placeholder="انتخاب کنید" />
              </SelectTrigger>
              <SelectContent>
                {DOCUMENT_REJECT_REASONS.map((r) => (
                  <SelectItem key={r} value={r}>
                    {kycReasonLabel[r]}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <FieldDescription>
              {reason ? `مشتری می‌بیند: «${kycReasonCustomerText[reason]}»` : touched ? 'دلیل را انتخاب کنید.' : 'از فهرست کدهای دلیل انتخاب کنید.'}
            </FieldDescription>
          </Field>
          {review.error ? <ErrorAlert error={review.error} /> : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose} disabled={review.isPending}>
              انصراف
            </Button>
            <Button type="submit" variant="destructive" disabled={review.isPending}>
              {review.isPending && <Spinner />}
              رد مدرک
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function ReviewButtons({ tenantId, doc, onReject, size = 'sm' }: { tenantId: string; doc: KycDocument; onReject: () => void; size?: 'sm' | 'default' }) {
  const { can } = useCan();
  const review = useDocumentReview(tenantId);
  if (!can('kyc.review') || doc.status !== 'pending') return null;
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        type="button"
        size={size}
        variant="outline"
        className="text-success"
        disabled={review.isPending}
        onClick={() => review.mutate({ tenantId, documentId: doc.id, data: { decision: 'accept' } }, { onError: (e) => toast.error(errorMessage(e)) })}
      >
        {review.isPending ? <Spinner /> : <CheckIcon />}
        پذیرش مدرک
      </Button>
      <Button type="button" size={size} variant="outline" className="text-destructive" onClick={onReject}>
        <XIcon /> رد مدرک
      </Button>
    </div>
  );
}

const docFile = (d: KycDocument): ViewableFile => ({ id: d.id, fileName: d.fileName, contentType: d.contentType, size: d.size });

/** The case's documents: opened in the in-page viewer (never downloaded), accepted or rejected with a reason code. */
export function DocumentsCard({ kycCase }: { kycCase: KycCase }) {
  const tenantId = kycCase.summary.tenantId;
  const [viewing, setViewing] = useState<KycDocument | null>(null);
  const [rejecting, setRejecting] = useState<KycDocument | null>(null);
  // The viewer follows the cached document, so a decision taken inside it shows at once.
  const current = viewing ? (kycCase.documents.find((d) => d.id === viewing.id) ?? viewing) : null;
  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">مدارک</CardTitle>
        <CardDescription>هر مدرک در همین صفحه نمایش داده می‌شود و هر مشاهده در لاگ ممیزی ثبت می‌شود.</CardDescription>
      </CardHeader>
      <CardContent>
        {kycCase.documents.length === 0 ? (
          <p className="text-sm text-muted-foreground">مدرکی بارگذاری نشده است.</p>
        ) : (
          <ul className="grid gap-3 sm:grid-cols-2" aria-label="مدارک پرونده">
            {kycCase.documents.map((d) => (
              <li key={d.id} className="flex flex-col gap-3 rounded-lg border p-3">
                <div className="flex items-start justify-between gap-2">
                  <div className="flex min-w-0 items-start gap-2">
                    <FileTypeIcon contentType={d.contentType} className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
                    <div className="flex min-w-0 flex-col">
                      <span className="font-medium">{kycCaseDocumentTypeLabel[d.type]}</span>
                      <span className="truncate text-xs text-muted-foreground" dir="auto">
                        {d.fileName} · {formatBytes(d.size)}
                      </span>
                      <DateTime value={d.createdAt} className="text-xs text-muted-foreground" />
                    </div>
                  </div>
                  <StatusBadge tone={kycDocumentStatusTone[d.status]}>{kycDocumentStatusLabel[d.status]}</StatusBadge>
                </div>
                {d.reason && <ReasonText reason={d.reason} className="text-destructive" />}
                <div className="flex flex-wrap items-center gap-2">
                  <Button type="button" size="sm" variant="secondary" onClick={() => setViewing(d)} aria-label={`مشاهده ${kycCaseDocumentTypeLabel[d.type]}`}>
                    <EyeIcon /> مشاهده
                  </Button>
                  <ReviewButtons tenantId={tenantId} doc={d} onReject={() => setRejecting(d)} />
                </div>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
      <FileViewerDialog
        file={current ? docFile(current) : null}
        open={!!current}
        onOpenChange={(o) => !o && setViewing(null)}
        load={(f, signal) => getKycDocumentContent(tenantId, f.id, { signal })}
        queryKey={`kyc-document-${tenantId}`}
        description={
          current && (
            <>
              <span>{kycCaseDocumentTypeLabel[current.type]}</span>
              <StatusBadge tone={kycDocumentStatusTone[current.status]}>{kycDocumentStatusLabel[current.status]}</StatusBadge>
            </>
          )
        }
        footer={current && <ReviewButtons tenantId={tenantId} doc={current} size="default" onReject={() => setRejecting(current)} />}
      />
      {rejecting && <RejectDocumentDialog tenantId={tenantId} doc={rejecting} onClose={() => setRejecting(null)} />}
    </Card>
  );
}

const sessionFile = (s: KycLivenessSession): ViewableFile => ({
  id: s.id,
  fileName: `زنده‌سنجی ${s.id.slice(0, 8)}`,
  contentType: s.contentType ?? 'application/octet-stream',
  size: s.size,
});

export function LivenessCard({ kycCase }: { kycCase: KycCase }) {
  const tenantId = kycCase.summary.tenantId;
  const [viewing, setViewing] = useState<KycLivenessSession | null>(null);
  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">زنده‌سنجی و تعهدنامه</CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        <dl className="grid gap-x-6 gap-y-3 text-sm sm:grid-cols-2">
          <div className="flex flex-col gap-1">
            <dt className="text-xs text-muted-foreground">تعهدنامه</dt>
            <dd>
              {kycCase.commitmentSignedAt ? (
                <span>
                  امضا شده (نسخه <span dir="ltr">{kycCase.commitmentVersion}</span>) · <DateTime value={kycCase.commitmentSignedAt} />
                </span>
              ) : (
                <span className="text-muted-foreground">امضا نشده</span>
              )}
            </dd>
          </div>
          <div className="flex flex-col gap-1">
            <dt className="text-xs text-muted-foreground">زنده‌سنجی موفق</dt>
            <dd>{kycCase.livenessPassedAt ? <DateTime value={kycCase.livenessPassedAt} /> : <span className="text-muted-foreground">ندارد</span>}</dd>
          </div>
        </dl>
        {kycCase.liveness.length > 0 && (
          <ul className="flex flex-col gap-2" aria-label="جلسه‌های زنده‌سنجی">
            {kycCase.liveness.map((s) => (
              <li key={s.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg border p-3 text-sm">
                <StatusBadge tone={kycLivenessStatusTone[s.status]}>{kycLivenessStatusLabel[s.status]}</StatusBadge>
                {s.reason && <ReasonText reason={s.reason} />}
                <span className="text-xs text-muted-foreground">
                  شروع <DateTime value={s.createdAt} />
                  {s.completedAt && (
                    <>
                      {' '}
                      · پایان <DateTime value={s.completedAt} />
                    </>
                  )}
                </span>
                <span className="flex-1" />
                {s.contentType ? (
                  <Button type="button" size="sm" variant="secondary" onClick={() => setViewing(s)}>
                    <EyeIcon /> مشاهده ضبط
                  </Button>
                ) : (
                  <span className="text-xs text-muted-foreground">بدون فایل</span>
                )}
              </li>
            ))}
          </ul>
        )}
      </CardContent>
      <FileViewerDialog
        file={viewing ? sessionFile(viewing) : null}
        open={!!viewing}
        onOpenChange={(o) => !o && setViewing(null)}
        load={(f, signal) => getKycLivenessMedia(tenantId, f.id, { signal })}
        queryKey={`kyc-liveness-${tenantId}`}
        description={viewing && <StatusBadge tone={kycLivenessStatusTone[viewing.status]}>{kycLivenessStatusLabel[viewing.status]}</StatusBadge>}
      />
    </Card>
  );
}
