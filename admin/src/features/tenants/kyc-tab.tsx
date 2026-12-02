'use client';

import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { CheckIcon, DownloadIcon, FileUpIcon, IdCardIcon, Trash2Icon, XIcon } from 'lucide-react';
import Link from 'next/link';
import { useId, useRef, useState } from 'react';
import { toast } from 'sonner';
import {
  downloadKycDocument,
  getListKycDocumentsQueryKey,
  useDeleteKycDocument,
  useListKycDocuments,
  useReviewTenantKyc,
  useUploadKycDocument,
} from '@/api/core/kyc/kyc';
import { getGetTenantQueryKey, getListTenantsQueryKey } from '@/api/core/tenants/tenants';
import type { Decision, KycDocument, KycDocumentType, Tenant } from '@/api/core/model';
import { ConfirmDialog, DecisionDialog } from '@/components/common/dialogs';
import { Can, ErrorAlert } from '@/components/common/feedback';
import { DateTime, DetailGrid, DetailItem, KycLevelBadge, StatusBadge } from '@/components/common/values';
import { DataTable } from '@/components/data-table/data-table';
import { FileInput, type FileInputHandle } from '@/components/forms/file-input';
import { FormField } from '@/components/forms/form-field';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Spinner } from '@/components/ui/spinner';
import { AdminName } from '@/features/admins/admin-name';
import { useCan } from '@/features/auth/session';
import { saveBlob } from '@/lib/download';
import { errorMessage } from '@/lib/errors';
import { formatBytes } from '@/lib/format';
import { kycDocumentTypeLabel, kycStatusLabel, kycStatusTone, optionsOf } from '@/lib/labels';

const MAX_BYTES = 10 * 1024 * 1024;
const ACCEPT = ['image/jpeg', 'image/png', 'application/pdf'];

function UploadForm({ tenant }: { tenant: Tenant }) {
  const queryClient = useQueryClient();
  const fileRef = useRef<FileInputHandle>(null);
  const [file, setFile] = useState<File | null>(null);
  const [type, setType] = useState<KycDocumentType | ''>('');
  const [note, setNote] = useState('');
  const [clientError, setClientError] = useState<string | null>(null);
  const ids = { file: useId(), type: useId(), note: useId() };
  const upload = useUploadKycDocument({ mutation: { meta: { inlineErrors: true } } });

  return (
    <form
      className="grid gap-4 sm:grid-cols-[2fr_1fr]"
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        if (!file || !type) {
          setClientError('فایل و نوع مدرک را انتخاب کنید.');
          return;
        }
        if (!ACCEPT.includes(file.type)) {
          setClientError('فقط فایل JPEG، PNG یا PDF پذیرفته می‌شود.');
          return;
        }
        if (file.size > MAX_BYTES) {
          setClientError('حجم فایل بیش از ۱۰ مگابایت است.');
          return;
        }
        setClientError(null);
        upload.mutate(
          { tenantId: tenant.id, data: { file, type, ...(note.trim() ? { note: note.trim() } : {}) } },
          {
            onSuccess: () => {
              toast.success('مدرک بارگذاری شد.');
              setFile(null);
              setType('');
              setNote('');
              fileRef.current?.clear();
              void queryClient.invalidateQueries({ queryKey: getListKycDocumentsQueryKey(tenant.id) });
              void queryClient.invalidateQueries({ queryKey: getGetTenantQueryKey(tenant.id) });
            },
          },
        );
      }}
    >
      <FormField label="فایل مدرک" htmlFor={ids.file} description="JPEG، PNG یا PDF تا ۱۰ مگابایت" required>
        <FileInput ref={fileRef} id={ids.file} accept={ACCEPT.join(',')} onChange={setFile} />
      </FormField>
      <FormField label="نوع مدرک" htmlFor={ids.type} required>
        <Select value={type} onValueChange={(v) => setType(v as KycDocumentType)}>
          <SelectTrigger id={ids.type} className="w-full">
            <SelectValue placeholder="انتخاب کنید" />
          </SelectTrigger>
          <SelectContent>
            {optionsOf(kycDocumentTypeLabel).map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </FormField>
      <FormField label="توضیح (اختیاری)" htmlFor={ids.note} className="sm:col-span-2">
        <Input id={ids.note} maxLength={1000} value={note} onChange={(e) => setNote(e.target.value)} />
      </FormField>
      {upload.error && !clientError ? <ErrorAlert error={upload.error} className="sm:col-span-2" /> : null}
      {clientError && (
        <p role="alert" className="text-sm text-destructive sm:col-span-2">
          {clientError}
        </p>
      )}
      <div className="sm:col-span-2">
        <Button type="submit" disabled={upload.isPending}>
          {upload.isPending ? <Spinner /> : <FileUpIcon />}
          بارگذاری مدرک
        </Button>
      </div>
    </form>
  );
}

export function KycTab({ tenant }: { tenant: Tenant }) {
  const { can } = useCan();
  const queryClient = useQueryClient();
  const docs = useListKycDocuments(tenant.id);
  const [deleting, setDeleting] = useState<KycDocument | null>(null);
  const [decision, setDecision] = useState<Decision | null>(null);
  const remove = useDeleteKycDocument({ mutation: { meta: { inlineErrors: true } } });
  const review = useReviewTenantKyc({ mutation: { meta: { inlineErrors: true } } });
  const download = useMutation({
    mutationFn: (d: KycDocument) => downloadKycDocument(tenant.id, d.id) as Promise<Blob>,
    onSuccess: (blob, d) => saveBlob(blob, d.fileName),
    onError: (e) => toast.error(errorMessage(e)),
    meta: { inlineErrors: true },
  });

  const verified = tenant.kycStatus === 'verified';
  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: getListKycDocumentsQueryKey(tenant.id) });
    void queryClient.invalidateQueries({ queryKey: getGetTenantQueryKey(tenant.id) });
    void queryClient.invalidateQueries({ queryKey: getListTenantsQueryKey() });
  };

  const columns: ColumnDef<KycDocument>[] = [
    { header: 'نوع', cell: ({ row }) => kycDocumentTypeLabel[row.original.type] },
    {
      header: 'فایل',
      cell: ({ row }) => (
        <div className="flex flex-col">
          <span dir="ltr" className="max-w-56 truncate text-start text-sm">
            {row.original.fileName}
          </span>
          <span className="text-xs text-muted-foreground">{formatBytes(row.original.size)}</span>
        </div>
      ),
    },
    { header: 'توضیح', cell: ({ row }) => row.original.note ?? '—', meta: { className: 'hidden md:table-cell' } },
    { header: 'بارگذاری', cell: ({ row }) => <DateTime value={row.original.createdAt} />, meta: { className: 'hidden sm:table-cell' } },
    {
      id: 'actions',
      header: () => <span className="sr-only">عملیات</span>,
      cell: ({ row }) => (
        <div className="flex justify-end gap-1">
          {can('tenants.kyc') && (
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={`دریافت ${row.original.fileName}`}
              disabled={download.isPending && download.variables?.id === row.original.id}
              onClick={() => download.mutate(row.original)}
            >
              {download.isPending && download.variables?.id === row.original.id ? <Spinner /> : <DownloadIcon />}
            </Button>
          )}
          {can('tenants.write') && !verified && (
            <Button variant="ghost" size="icon-sm" aria-label={`حذف ${row.original.fileName}`} onClick={() => setDeleting(row.original)}>
              <Trash2Icon className="text-destructive" />
            </Button>
          )}
        </div>
      ),
      meta: { className: 'w-24' },
    },
  ];

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            وضعیت احراز هویت <StatusBadge tone={kycStatusTone[tenant.kycStatus]}>{kycStatusLabel[tenant.kycStatus]}</StatusBadge>
            <KycLevelBadge level={tenant.kycLevel} />
          </CardTitle>
          <CardDescription>تأیید KYC مشتری «در انتظار احراز هویت» را فعال می‌کند؛ لغو تأیید یک مشتری فعال، او را تعلیق می‌کند.</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          <DetailGrid>
            <DetailItem label="آخرین بررسی">
              <DateTime value={tenant.kycReviewedAt} />
            </DetailItem>
            <DetailItem label="بررسی‌کننده">
              <AdminName id={tenant.kycReviewedBy} />
            </DetailItem>
            <DetailItem label="یادداشت بررسی" className="sm:col-span-2 lg:col-span-1">
              {tenant.kycNote}
            </DetailItem>
          </DetailGrid>
          <Can permission="tenants.kyc">
            <div className="flex flex-wrap gap-2">
              <Button disabled={tenant.kycStatus !== 'pending'} onClick={() => setDecision('approve')}>
                <CheckIcon /> تأیید احراز هویت
              </Button>
              <Button variant="destructive" disabled={tenant.kycStatus !== 'pending' && tenant.kycStatus !== 'verified'} onClick={() => setDecision('reject')}>
                <XIcon /> {verified ? 'لغو تأیید' : 'رد مدارک'}
              </Button>
              <Button variant="outline" asChild>
                <Link href={`/kyc/${tenant.id}`}>
                  <IdCardIcon /> پرونده احراز هویت پنل مشتری
                </Link>
              </Button>
            </div>
          </Can>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">مدارک</CardTitle>
          <CardDescription>{can('tenants.kyc') ? 'دریافت هر مدرک در لاگ ممیزی ثبت می‌شود.' : 'برای دریافت مدارک مجوز بررسی KYC لازم است.'}</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-6">
          <DataTable
            caption="مدارک احراز هویت"
            columns={columns}
            data={docs.data?.items}
            isLoading={docs.isPending}
            error={docs.error}
            onRetry={() => void docs.refetch()}
            getRowId={(d) => d.id}
            emptyTitle="مدرکی بارگذاری نشده است"
          />
          <Can permission="tenants.write">
            {verified ? (
              <Alert>
                <AlertTitle>مدارک قفل است</AlertTitle>
                <AlertDescription>احراز هویت تأیید شده و افزودن یا حذف مدرک ممکن نیست.</AlertDescription>
              </Alert>
            ) : (
              <UploadForm tenant={tenant} />
            )}
          </Can>
        </CardContent>
      </Card>

      <ConfirmDialog
        open={!!deleting}
        onOpenChange={(o) => !o && setDeleting(null)}
        title="حذف مدرک"
        description={deleting ? `«${deleting.fileName}» حذف شود؟ این کار برگشت‌پذیر نیست.` : undefined}
        confirmLabel="حذف"
        destructive
        pending={remove.isPending}
        error={remove.error}
        onConfirm={() =>
          deleting &&
          remove.mutate(
            { tenantId: tenant.id, documentId: deleting.id },
            {
              onSuccess: () => {
                toast.success('مدرک حذف شد.');
                setDeleting(null);
                invalidate();
              },
            },
          )
        }
      />
      <DecisionDialog
        open={!!decision}
        onOpenChange={(o) => {
          if (!o) setDecision(null);
          review.reset();
        }}
        initialDecision={decision ?? 'approve'}
        title={verified ? 'لغو تأیید احراز هویت' : 'بررسی احراز هویت'}
        approveLabel="تأیید مدارک"
        rejectLabel={verified ? 'لغو تأیید' : 'رد مدارک'}
        summary={verified ? 'لغو تأیید، مشتری فعال را تعلیق می‌کند.' : `مشتری: ${tenant.name}`}
        pending={review.isPending}
        error={review.error}
        onSubmit={(d, note) =>
          review.mutate(
            { tenantId: tenant.id, data: { decision: d, ...(note ? { note } : {}) } },
            {
              onSuccess: (t) => {
                queryClient.setQueryData(getGetTenantQueryKey(t.id), t);
                void queryClient.invalidateQueries({ queryKey: getListTenantsQueryKey() });
                toast.success(d === 'approve' ? 'احراز هویت تأیید شد.' : 'احراز هویت رد شد.');
                setDecision(null);
              },
            },
          )
        }
      />
    </div>
  );
}
