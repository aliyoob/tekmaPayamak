'use client';

import { useQueryClient } from '@tanstack/react-query';
import { CheckCheckIcon, PlusIcon, Trash2Icon } from 'lucide-react';
import { useId, useState } from 'react';
import { toast } from 'sonner';
import {
  getGetTemplateQueryKey,
  getListTemplatesQueryKey,
  useDecideTemplate,
  useDeleteTemplateProviderRef,
  useGetTemplate,
  useSetTemplateProviderRef,
} from '@/api/core/templates/templates';
import type { Template } from '@/api/core/model';
import { ConfirmDialog, DecisionDialog } from '@/components/common/dialogs';
import { Can, ErrorAlert, QueryError, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, DetailGrid, DetailItem, Mono, Num, StatusBadge } from '@/components/common/values';
import { FormField } from '@/components/forms/form-field';
import { TenantName } from '@/components/forms/tenant-picker';
import { Button } from '@/components/ui/button';
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Skeleton } from '@/components/ui/skeleton';
import { Spinner } from '@/components/ui/spinner';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { AdminName } from '@/features/admins/admin-name';
import { useCan } from '@/features/auth/session';
import { ProviderAccountNames, useProviderAccountsMap } from '@/features/lines/provider-accounts-select';
import { templateKindLabel, templateStatusLabel, templateStatusTone } from '@/lib/labels';
import { TemplateBody } from './templates-table';

function ProviderRefForm({ template, onDone }: { template: Template; onDone: () => void }) {
  const queryClient = useQueryClient();
  const { accounts } = useProviderAccountsMap();
  const [accountId, setAccountId] = useState('');
  const [externalId, setExternalId] = useState('');
  const set = useSetTemplateProviderRef({ mutation: { meta: { inlineErrors: true } } });
  const p = useId();
  return (
    <form
      noValidate
      className="grid gap-3 rounded-lg border p-3 sm:grid-cols-[1fr_1fr_auto] sm:items-end"
      onSubmit={(e) => {
        e.preventDefault();
        if (!accountId || !externalId.trim()) return;
        set.mutate(
          { templateId: template.id, providerAccountId: accountId, data: { externalId: externalId.trim() } },
          {
            onSuccess: (t) => {
              queryClient.setQueryData(getGetTemplateQueryKey(t.id), t);
              toast.success('شناسه ارائه‌دهنده ثبت شد.');
              onDone();
            },
          },
        );
      }}
    >
      <FormField label="حساب ارائه‌دهنده" htmlFor={`${p}-a`}>
        <Select value={accountId} onValueChange={setAccountId}>
          <SelectTrigger id={`${p}-a`} className="w-full">
            <SelectValue placeholder="انتخاب کنید" />
          </SelectTrigger>
          <SelectContent>
            {accounts.map((a) => (
              <SelectItem key={a.id} value={a.id}>
                {a.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </FormField>
      <FormField label="شناسه الگو نزد ارائه‌دهنده" htmlFor={`${p}-x`} description="مثلاً otpId پیشگام رایان">
        <Input id={`${p}-x`} dir="ltr" maxLength={100} value={externalId} onChange={(e) => setExternalId(e.target.value)} />
      </FormField>
      <div className="flex gap-2 sm:pb-6">
        <Button type="submit" disabled={!accountId || !externalId.trim() || set.isPending}>
          {set.isPending && <Spinner />}
          ثبت
        </Button>
        <Button type="button" variant="ghost" onClick={onDone}>
          انصراف
        </Button>
      </div>
      {set.error ? <ErrorAlert error={set.error} className="sm:col-span-3" /> : null}
    </form>
  );
}

export function TemplateDetail({ templateId }: { templateId: string }) {
  const { can } = useCan();
  const queryClient = useQueryClient();
  const q = useGetTemplate(templateId);
  const [deciding, setDeciding] = useState(false);
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<string | null>(null);
  const decide = useDecideTemplate({ mutation: { meta: { inlineErrors: true } } });
  const remove = useDeleteTemplateProviderRef({ mutation: { meta: { inlineErrors: true } } });

  if (q.isPending) return <Skeleton className="h-96 w-full" />;
  if (q.error) return <QueryError error={q.error} onRetry={() => void q.refetch()} />;
  const t = q.data;

  return (
    <RequirePermission permission="templates.read">
      <PageHeader
        breadcrumbs={[{ label: 'الگوها', href: '/templates' }, { label: t.title ?? 'الگو' }]}
        title={t.title ?? 'الگوی بدون عنوان'}
        meta={
          <>
            <StatusBadge tone={templateStatusTone[t.status]}>{templateStatusLabel[t.status]}</StatusBadge>
            <span className="text-sm text-muted-foreground">{templateKindLabel[t.kind]}</span>
          </>
        }
        actions={
          t.status === 'pending' && (
            <Can permission="templates.review">
              <Button onClick={() => setDeciding(true)}>
                <CheckCheckIcon /> بازبینی
              </Button>
            </Can>
          )
        }
      />
      <div className="grid gap-4 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardHeader>
            <CardTitle className="text-base">متن الگو</CardTitle>
          </CardHeader>
          <CardContent>
            <p className="rounded-lg bg-muted/50 p-4 leading-8">
              <TemplateBody body={t.body} />
            </p>
          </CardContent>
        </Card>
        <Card>
          <CardContent>
            <DetailGrid className="sm:grid-cols-1 lg:grid-cols-1">
              <DetailItem label="مشتری">
                <TenantName id={t.tenantId} />
              </DetailItem>
              <DetailItem label="تعداد پارامتر">
                <Num value={t.paramCount} />
              </DetailItem>
              <DetailItem label="ثبت">
                <DateTime value={t.createdAt} />
              </DetailItem>
              {t.reviewedAt && (
                <DetailItem label="بازبینی">
                  <AdminName id={t.reviewedBy} /> · <DateTime value={t.reviewedAt} />
                </DetailItem>
              )}
              {t.rejectReason && <DetailItem label="دلیل رد">{t.rejectReason}</DetailItem>}
            </DetailGrid>
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">شناسه نزد ارائه‌دهنده‌ها</CardTitle>
          <CardDescription>
            ارسال این الگو از هر حساب، به شناسه الگوی ثبت‌شده نزد همان ارائه‌دهنده نیاز دارد (مثلاً otpId پیشگام). فقط برای الگوی تأییدشده.
          </CardDescription>
          {t.status === 'approved' && can('templates.review') && !adding && (
            <CardAction>
              <Button size="sm" variant="outline" onClick={() => setAdding(true)}>
                <PlusIcon /> افزودن شناسه
              </Button>
            </CardAction>
          )}
        </CardHeader>
        <CardContent className="flex flex-col gap-3">
          {adding && <ProviderRefForm template={t} onDone={() => setAdding(false)} />}
          {t.providerRefs.length === 0 ? (
            <p className="text-sm text-muted-foreground">هنوز شناسه‌ای ثبت نشده است.</p>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>حساب</TableHead>
                  <TableHead>شناسه</TableHead>
                  <TableHead className="hidden sm:table-cell">به‌روزرسانی</TableHead>
                  <TableHead>
                    <span className="sr-only">عملیات</span>
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {t.providerRefs.map((r) => (
                  <TableRow key={r.providerAccountId}>
                    <TableCell>
                      <ProviderAccountNames ids={[r.providerAccountId]} />
                    </TableCell>
                    <TableCell>
                      <Mono>{r.externalId}</Mono>
                    </TableCell>
                    <TableCell className="hidden sm:table-cell">
                      <DateTime value={r.updatedAt} />
                    </TableCell>
                    <TableCell className="text-end">
                      <Can permission="templates.review">
                        <Button variant="ghost" size="icon-sm" aria-label="حذف شناسه" onClick={() => setRemoving(r.providerAccountId)}>
                          <Trash2Icon className="text-destructive" />
                        </Button>
                      </Can>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>

      <DecisionDialog
        open={deciding}
        onOpenChange={(o) => {
          setDeciding(o);
          decide.reset();
        }}
        title="بازبینی الگو"
        summary={<TemplateBody body={t.body} />}
        approveLabel="تأیید الگو"
        rejectLabel="رد الگو"
        pending={decide.isPending}
        error={decide.error}
        onSubmit={(decision, note) =>
          decide.mutate(
            { templateId: t.id, data: { decision, ...(note ? { note } : {}) } },
            {
              onSuccess: (nt) => {
                queryClient.setQueryData(getGetTemplateQueryKey(nt.id), nt);
                void queryClient.invalidateQueries({ queryKey: getListTemplatesQueryKey() });
                toast.success(decision === 'approve' ? 'الگو تأیید شد.' : 'الگو رد شد.');
                setDeciding(false);
              },
            },
          )
        }
      />
      <ConfirmDialog
        open={!!removing}
        onOpenChange={(o) => {
          if (!o) {
            setRemoving(null);
            remove.reset();
          }
        }}
        title="حذف شناسه ارائه‌دهنده"
        description="ارسال این الگو از این حساب تا ثبت شناسه تازه ناموفق می‌شود."
        confirmLabel="حذف"
        destructive
        pending={remove.isPending}
        error={remove.error}
        onConfirm={() =>
          removing &&
          remove.mutate(
            { templateId: t.id, providerAccountId: removing },
            {
              onSuccess: (nt) => {
                queryClient.setQueryData(getGetTemplateQueryKey(nt.id), nt);
                toast.success('شناسه حذف شد.');
                setRemoving(null);
              },
            },
          )
        }
      />
    </RequirePermission>
  );
}
