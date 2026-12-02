'use client';

import { useQueryClient } from '@tanstack/react-query';
import { CheckIcon, LockIcon, SaveIcon, XIcon } from 'lucide-react';
import Link from 'next/link';
import { useId, useState } from 'react';
import { toast } from 'sonner';
import { useGetLine } from '@/api/core/lines/lines';
import { getGetLineRequestQueryKey, getListLineRequestsQueryKey, useGetLineRequest, useUpdateLineRequest } from '@/api/support/line-requests/line-requests';
import type { LineRequest, LineRequestUpdate, LineRequestUpdateStatus } from '@/api/support/model';
import { isApiError } from '@/api/fetcher';
import { ConfirmDialog } from '@/components/common/dialogs';
import { ErrorAlert, QueryError, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { CopyButton, DateTime, DetailGrid, DetailItem, Mono, Muted } from '@/components/common/values';
import { TenantName } from '@/components/forms/tenant-picker';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Field, FieldDescription, FieldError, FieldLabel } from '@/components/ui/field';
import { Label } from '@/components/ui/label';
import { Skeleton } from '@/components/ui/skeleton';
import { Spinner } from '@/components/ui/spinner';
import { Textarea } from '@/components/ui/textarea';
import { useCan } from '@/features/auth/session';
import { errorMessage } from '@/lib/errors';
import { toPersianDigits } from '@/lib/format';
import { lineClassLabel } from '@/lib/labels';
import {
  checklistKeyHint,
  checklistKeyLabel,
  isLineRequestOpen,
  lineRequestActionLabel,
  lineRequestKindLabel,
  lineRequestStatusLabel,
  lineRequestTargets,
} from '@/lib/labels-support';
import { ChecklistMeter, LineRequestStatusBadge } from './common';

const NOTE_MAX = 1000;

function useUpdate(r: LineRequest) {
  const queryClient = useQueryClient();
  return useUpdateLineRequest({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (next) => {
        queryClient.setQueryData(getGetLineRequestQueryKey(next.id), next);
        void queryClient.invalidateQueries({ queryKey: getListLineRequestsQueryKey() });
      },
      onError: (e) => {
        // Another admin (or the customer) closed it meanwhile: show the current state.
        if (isApiError(e) && e.code === 'request_closed') void queryClient.invalidateQueries({ queryKey: getGetLineRequestQueryKey(r.id) });
      },
    },
  });
}

/** The line a service conversion is about (number and class, when the admin may read lines). */
function ConversionLine({ lineId }: { lineId: string }) {
  const { can } = useCan();
  const line = useGetLine(lineId, { query: { enabled: can('lines.read'), staleTime: 5 * 60_000 } });
  if (!can('lines.read') || line.isError) return <Mono className="text-xs">{lineId}</Mono>;
  if (line.isPending) return <Skeleton className="inline-block h-4 w-28 align-middle" />;
  return (
    <span className="flex flex-wrap items-center gap-2">
      <Link href={`/lines?q=${encodeURIComponent(line.data.number)}`} className="text-primary hover:underline">
        <Mono>{toPersianDigits(line.data.number)}</Mono>
      </Link>
      <Muted className="text-xs">کلاس فعلی: {lineClassLabel[line.data.class]}</Muted>
    </span>
  );
}

function Checklist({ r }: { r: LineRequest }) {
  const open = isLineRequestOpen(r.status);
  const update = useUpdate(r);
  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">چک‌لیست مدارک</CardTitle>
        <CardDescription>آنچه اپراتور برای این درخواست می‌خواهد. هر تیک بلافاصله ذخیره می‌شود و مشتری پیشرفت را می‌بیند.</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        <ChecklistMeter request={r} className="max-w-xs" />
        <ul className="flex flex-col gap-3">
          {r.checklist.map((item) => {
            const id = `check-${item.key}`;
            const saving = update.isPending && update.variables?.data.checklist?.some((i) => i.key === item.key && i.done !== item.done);
            return (
              <li key={item.key} className="flex items-start gap-3 rounded-lg border p-3 has-[button[data-state=checked]]:bg-success/5">
                <Checkbox
                  id={id}
                  className="mt-0.5"
                  checked={item.done}
                  disabled={!open || update.isPending}
                  onCheckedChange={(v) =>
                    update.mutate(
                      { lineRequestId: r.id, data: { checklist: r.checklist.map((i) => (i.key === item.key ? { ...i, done: v === true } : i)) } },
                      {
                        onSuccess: () =>
                          toast.success(v === true ? `«${checklistKeyLabel[item.key]}» انجام شد.` : `تیک «${checklistKeyLabel[item.key]}» برداشته شد.`),
                      },
                    )
                  }
                />
                <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <Label htmlFor={id} className="font-medium">
                    {checklistKeyLabel[item.key]}
                  </Label>
                  <span className="text-xs text-muted-foreground">{checklistKeyHint[item.key]}</span>
                </div>
                {saving && <Spinner className="size-4" />}
              </li>
            );
          })}
        </ul>
        {update.error && !update.isPending ? <ErrorAlert error={update.error} /> : null}
      </CardContent>
    </Card>
  );
}

function AdminNoteCard({ r }: { r: LineRequest }) {
  const open = isLineRequestOpen(r.status);
  const noteId = useId();
  const [note, setNote] = useState(r.adminNote ?? '');
  const update = useUpdate(r);
  const dirty = note.trim() !== (r.adminNote ?? '');
  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">یادداشت برای مشتری</CardTitle>
        <CardDescription>در پنل مشتری کنار وضعیت درخواست نمایش داده می‌شود (مثلاً مدرک کم یا مرحله بعد).</CardDescription>
      </CardHeader>
      <CardContent>
        <form
          noValidate
          className="flex flex-col gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            if (!dirty) return;
            update.mutate(
              { lineRequestId: r.id, data: { adminNote: note.trim() ? note.trim() : null } },
              {
                onSuccess: (next) => {
                  setNote(next.adminNote ?? '');
                  toast.success(next.adminNote ? 'یادداشت ذخیره شد.' : 'یادداشت پاک شد.');
                },
              },
            );
          }}
        >
          <Field>
            <FieldLabel htmlFor={noteId} className="sr-only">
              یادداشت برای مشتری
            </FieldLabel>
            <Textarea id={noteId} rows={3} maxLength={NOTE_MAX} value={note} disabled={!open} onChange={(e) => setNote(e.target.value)} />
            <FieldDescription>
              {toPersianDigits(note.length)} از {toPersianDigits(NOTE_MAX)} نویسه؛ خالی گذاشتن، یادداشت را پاک می‌کند.
            </FieldDescription>
          </Field>
          {update.error ? <ErrorAlert error={update.error} /> : null}
          {open && (
            <div>
              <Button type="submit" variant="outline" disabled={!dirty || update.isPending}>
                {update.isPending ? <Spinner /> : <SaveIcon />}
                ذخیره یادداشت
              </Button>
            </div>
          )}
        </form>
      </CardContent>
    </Card>
  );
}

/** Rejection: the reason is the admin note the customer sees (3+ characters, like the server's note_required). */
function RejectDialog({ r, open, onOpenChange }: { r: LineRequest; open: boolean; onOpenChange: (o: boolean) => void }) {
  const noteId = useId();
  const [note, setNote] = useState(r.adminNote ?? '');
  const [touched, setTouched] = useState(false);
  const update = useUpdate(r);
  const noteError = note.trim().length < 3 ? 'دلیل رد را (حداقل ۳ حرف) بنویسید؛ مشتری آن را می‌بیند.' : null;
  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        onOpenChange(o);
        if (!o) update.reset();
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>رد درخواست {lineRequestKindLabel[r.kind]}</DialogTitle>
          <DialogDescription>رد نهایی است و به مشتری اطلاع داده می‌شود؛ مشتری می‌تواند درخواست تازه‌ای ثبت کند.</DialogDescription>
        </DialogHeader>
        <form
          noValidate
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            setTouched(true);
            if (noteError) return;
            update.mutate(
              { lineRequestId: r.id, data: { status: 'rejected', adminNote: note.trim() } },
              {
                onSuccess: () => {
                  toast.success('درخواست رد شد و به مشتری اطلاع داده شد.');
                  onOpenChange(false);
                },
              },
            );
          }}
        >
          <Field data-invalid={touched && !!noteError}>
            <FieldLabel htmlFor={noteId}>دلیل رد (برای مشتری)</FieldLabel>
            <Textarea id={noteId} rows={3} maxLength={NOTE_MAX} value={note} aria-invalid={touched && !!noteError} onChange={(e) => setNote(e.target.value)} />
            {touched && noteError ? <FieldError>{noteError}</FieldError> : <FieldDescription>جای «یادداشت برای مشتری» را می‌گیرد.</FieldDescription>}
          </Field>
          {update.error ? <ErrorAlert error={update.error} /> : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={update.isPending}>
              انصراف
            </Button>
            <Button type="submit" variant="destructive" disabled={update.isPending}>
              {update.isPending && <Spinner />}
              رد درخواست
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function StatusCard({ r }: { r: LineRequest }) {
  const { can } = useCan();
  const open = isLineRequestOpen(r.status);
  const update = useUpdate(r);
  const [confirm, setConfirm] = useState<LineRequestUpdateStatus | null>(null);
  const [rejecting, setRejecting] = useState(false);
  const targets = lineRequestTargets(r.status);
  const move = (status: LineRequestUpdateStatus, after?: () => void) =>
    update.mutate(
      { lineRequestId: r.id, data: { status } satisfies LineRequestUpdate },
      {
        onSuccess: (next) => {
          toast.success(`وضعیت «${lineRequestStatusLabel[next.status]}» شد و به مشتری اطلاع داده شد.`);
          after?.();
        },
        onError: (e) => !confirm && toast.error(errorMessage(e)),
      },
    );

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          وضعیت <LineRequestStatusBadge status={r.status} />
        </CardTitle>
        <CardDescription>
          {open ? 'هر تغییر وضعیت با اعلان به مشتری همراه است. تأیید و رد نهایی‌اند.' : 'این درخواست بسته است و دیگر تغییر نمی‌کند.'}
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {open ? (
          <div className="flex flex-col gap-2">
            {targets
              .filter((s) => s !== 'approved' && s !== 'rejected')
              .map((s) => (
                <Button key={s} variant="outline" className="justify-start" disabled={update.isPending} onClick={() => move(s)}>
                  {update.isPending && update.variables?.data.status === s && <Spinner />}
                  {lineRequestActionLabel[s]}
                </Button>
              ))}
            <div className="grid grid-cols-2 gap-2 pt-1">
              <Button disabled={update.isPending} onClick={() => setConfirm('approved')}>
                <CheckIcon /> {lineRequestActionLabel.approved}
              </Button>
              <Button variant="destructive" disabled={update.isPending} onClick={() => setRejecting(true)}>
                <XIcon /> {lineRequestActionLabel.rejected}
              </Button>
            </div>
          </div>
        ) : (
          <Alert>
            <LockIcon />
            <AlertTitle>{r.status === 'canceled' ? 'مشتری این درخواست را لغو کرده است' : `درخواست ${lineRequestStatusLabel[r.status]}`}</AlertTitle>
            <AlertDescription>
              {r.status === 'approved' ? (
                <span>
                  تأیید درخواست خطی نمی‌سازد.{' '}
                  {can('lines.write') ? (
                    <>
                      خط را در{' '}
                      <Link href="/lines" className="text-primary hover:underline">
                        خطوط
                      </Link>{' '}
                      بسازید یا به مشتری اختصاص دهید.
                    </>
                  ) : (
                    'ساخت یا اختصاص خط با کسی است که مجوز «مدیریت خطوط» دارد.'
                  )}
                </span>
              ) : (
                'چک‌لیست، یادداشت و وضعیت قفل است.'
              )}
            </AlertDescription>
          </Alert>
        )}
      </CardContent>
      <ConfirmDialog
        open={confirm === 'approved'}
        onOpenChange={(o) => {
          if (!o) {
            setConfirm(null);
            update.reset();
          }
        }}
        title="تأیید درخواست"
        description={
          <div className="flex flex-col gap-2">
            <p>تأیید نهایی است و به مشتری اطلاع داده می‌شود.</p>
            <p>تأیید، خطی نمی‌سازد و اختصاص نمی‌دهد: پس از آن خط را در بخش «خطوط» بسازید یا به مشتری اختصاص دهید.</p>
          </div>
        }
        confirmLabel="تأیید درخواست"
        pending={update.isPending}
        error={update.error}
        onConfirm={() => move('approved', () => setConfirm(null))}
      />
      {rejecting && <RejectDialog r={r} open={rejecting} onOpenChange={setRejecting} />}
    </Card>
  );
}

function LineRequestBody({ r }: { r: LineRequest }) {
  return (
    <>
      <PageHeader
        breadcrumbs={[{ label: 'درخواست‌های خط', href: '/line-requests' }, { label: lineRequestKindLabel[r.kind] }]}
        title={
          <span className="flex flex-wrap items-baseline gap-2">
            {lineRequestKindLabel[r.kind]}
            {r.prefix && (
              <span className="text-base font-normal text-muted-foreground">
                پیش‌شماره <Mono>{toPersianDigits(r.prefix)}</Mono>
              </span>
            )}
          </span>
        }
        description={
          <span>
            مشتری: <TenantName id={r.tenantId} />
          </span>
        }
        meta={
          <>
            <LineRequestStatusBadge status={r.status} />
            <span className="text-xs text-muted-foreground">
              ثبت: <DateTime value={r.createdAt} /> · آخرین تغییر: <DateTime value={r.updatedAt} relative />
            </span>
          </>
        }
      />
      <div className="grid items-start gap-4 lg:grid-cols-3">
        <div className="flex flex-col gap-4 lg:col-span-2">
          <Card>
            <CardHeader>
              <CardTitle className="text-base">مشخصات درخواست</CardTitle>
            </CardHeader>
            <CardContent>
              <DetailGrid className="lg:grid-cols-2">
                <DetailItem label="مشتری">
                  <TenantName id={r.tenantId} />
                </DetailItem>
                <DetailItem label="نوع">{lineRequestKindLabel[r.kind]}</DetailItem>
                {r.kind === 'dedicated' ? (
                  <>
                    <DetailItem label="پیش‌شماره">{r.prefix ? <Mono>{toPersianDigits(r.prefix)}</Mono> : null}</DetailItem>
                    <DetailItem label="شماره دلخواه">{r.preferredNumber ? <Mono>{toPersianDigits(r.preferredNumber)}</Mono> : null}</DetailItem>
                  </>
                ) : (
                  <DetailItem label="خط مورد تبدیل">{r.lineId ? <ConversionLine lineId={r.lineId} /> : null}</DetailItem>
                )}
                <DetailItem label="توضیح مشتری" className="sm:col-span-2">
                  {r.note ? (
                    <span dir="auto" className="whitespace-pre-wrap">
                      {r.note}
                    </span>
                  ) : null}
                </DetailItem>
                <DetailItem label="شناسه درخواست">
                  <span className="flex items-center gap-1">
                    <Mono className="text-xs">{r.id}</Mono>
                    <CopyButton value={r.id} label="کپی شناسه" />
                  </span>
                </DetailItem>
              </DetailGrid>
            </CardContent>
          </Card>
          <Checklist r={r} />
        </div>
        <div className="flex flex-col gap-4">
          <StatusCard r={r} />
          <AdminNoteCard key={`${r.id}-${r.adminNote ?? ''}`} r={r} />
        </div>
      </div>
    </>
  );
}

export function LineRequestDetailPage({ lineRequestId }: { lineRequestId: string }) {
  const q = useGetLineRequest(lineRequestId);
  return (
    <RequirePermission permission="support.manage">
      {q.isPending ? (
        <div className="flex flex-col gap-4">
          <Skeleton className="h-10 w-72" />
          <div className="grid gap-4 lg:grid-cols-3">
            <Skeleton className="h-96 w-full lg:col-span-2" />
            <Skeleton className="h-64 w-full" />
          </div>
        </div>
      ) : q.error ? (
        <QueryError error={q.error} onRetry={isApiError(q.error) && q.error.status === 404 ? undefined : () => void q.refetch()} />
      ) : (
        <LineRequestBody r={q.data} />
      )}
    </RequirePermission>
  );
}
