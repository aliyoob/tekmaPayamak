'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import { ArrowLeftRightIcon, SaveIcon, Undo2Icon } from 'lucide-react';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import { useEffect, useId, useState } from 'react';
import { useForm } from 'react-hook-form';
import { toast } from 'sonner';
import { getGetTenantQueryKey, getListTenantsQueryKey, useGetTenant, useSetTenantStatus, useUpdateTenant } from '@/api/core/tenants/tenants';
import type { Tenant, TenantStatus } from '@/api/core/model';
import { isApiError } from '@/api/fetcher';
import { ErrorAlert, QueryError, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, KycLevelBadge, StatusBadge } from '@/components/common/values';
import { FormField } from '@/components/forms/form-field';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Skeleton } from '@/components/ui/skeleton';
import { Spinner } from '@/components/ui/spinner';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Textarea } from '@/components/ui/textarea';
import { AuditTable } from '@/features/audit/audit-table';
import { useCan } from '@/features/auth/session';
import { LinesTable } from '@/features/lines/lines-table';
import { MessagesTable } from '@/features/messages/messages-list';
import { TemplatesTable } from '@/features/templates/templates-table';
import { WebhookEndpointsPanel } from '@/features/webhooks/webhooks-page';
import { applyFieldErrors } from '@/lib/errors';
import { kycStatusLabel, kycStatusTone, tenantStatusLabel, tenantStatusTone, tenantTypeLabel } from '@/lib/labels';
import { buildPatch } from '@/lib/patch';
import { ApiKeysTab } from './api-keys-tab';
import { KycTab } from './kyc-tab';
import { tenantPatchOptions, TenantFormFields, tenantSchema, tenantToForm, type TenantFormInput, type TenantFormValues } from './tenant-form';
import { WalletTab } from './wallet-tab';

function StatusDialog({ tenant, open, onOpenChange }: { tenant: Tenant; open: boolean; onOpenChange: (o: boolean) => void }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>تغییر وضعیت «{tenant.name}»</DialogTitle>
          <DialogDescription>تعلیق یا بستن، بلافاصله روی درخواست‌های تازه اثر می‌گذارد. دلیل در لاگ ممیزی ثبت می‌شود.</DialogDescription>
        </DialogHeader>
        <StatusForm tenant={tenant} onDone={() => onOpenChange(false)} />
      </DialogContent>
    </Dialog>
  );
}

function StatusForm({ tenant, onDone }: { tenant: Tenant; onDone: () => void }) {
  const queryClient = useQueryClient();
  const [status, setStatus] = useState<TenantStatus | ''>('');
  const [reason, setReason] = useState('');
  const [touched, setTouched] = useState(false);
  const reasonId = useId();
  const statusId = useId();
  const mutation = useSetTenantStatus({ mutation: { meta: { inlineErrors: true } } });
  const reasonError = reason.trim().length < 3 ? 'دلیل تغییر وضعیت را (حداقل ۳ حرف) بنویسید.' : null;
  const options = (Object.keys(tenantStatusLabel) as TenantStatus[]).filter((s) => s !== tenant.status);

  return (
    <form
      noValidate
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        setTouched(true);
        if (!status || reasonError) return;
        mutation.mutate(
          { tenantId: tenant.id, data: { status, reason: reason.trim() } },
          {
            onSuccess: (t) => {
              queryClient.setQueryData(getGetTenantQueryKey(t.id), t);
              void queryClient.invalidateQueries({ queryKey: getListTenantsQueryKey() });
              toast.success(`وضعیت به «${tenantStatusLabel[t.status]}» تغییر کرد.`);
              onDone();
            },
          },
        );
      }}
    >
      <FormField label="وضعیت جدید" htmlFor={statusId} error={touched && !status ? 'وضعیت را انتخاب کنید.' : undefined} required>
        <Select value={status} onValueChange={(v) => setStatus(v as TenantStatus)}>
          <SelectTrigger id={statusId} className="w-full" aria-invalid={touched && !status}>
            <SelectValue placeholder="انتخاب کنید" />
          </SelectTrigger>
          <SelectContent>
            {options.map((s) => (
              <SelectItem key={s} value={s} disabled={s === 'active' && tenant.kycStatus !== 'verified'}>
                {tenantStatusLabel[s]}
                {s === 'active' && tenant.kycStatus !== 'verified' ? ' — نیازمند تأیید KYC' : ''}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </FormField>
      <FormField label="دلیل" htmlFor={reasonId} error={touched ? (reasonError ?? undefined) : undefined} required>
        <Textarea id={reasonId} rows={3} maxLength={1000} value={reason} onChange={(e) => setReason(e.target.value)} aria-invalid={touched && !!reasonError} />
      </FormField>
      {mutation.error ? <ErrorAlert error={mutation.error} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" variant={status === 'suspended' || status === 'closed' ? 'destructive' : 'default'} disabled={mutation.isPending}>
          {mutation.isPending && <Spinner />}
          ثبت تغییر وضعیت
        </Button>
      </DialogFooter>
    </form>
  );
}

function ProfileTab({ tenant }: { tenant: Tenant }) {
  const { can } = useCan();
  const queryClient = useQueryClient();
  const form = useForm<TenantFormInput, unknown, TenantFormValues>({ resolver: zodResolver(tenantSchema), defaultValues: tenantToForm(tenant) });
  // Read during render: react-hook-form only tracks dirtyFields once subscribed (PATCH sends only these).
  const { dirtyFields } = form.formState;
  const update = useUpdateTenant({ mutation: { meta: { inlineErrors: true } } });
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const editable = can('tenants.write');

  useEffect(() => {
    if (!form.formState.isDirty) form.reset(tenantToForm(tenant));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tenant]);

  const submit = form.handleSubmit((values) => {
    const patch = buildPatch(values, dirtyFields, tenantPatchOptions);
    if (Object.keys(patch).length === 0) return;
    update.mutate(
      { tenantId: tenant.id, data: patch },
      {
        onSuccess: (t) => {
          queryClient.setQueryData(getGetTenantQueryKey(t.id), t);
          void queryClient.invalidateQueries({ queryKey: getListTenantsQueryKey() });
          form.reset(tenantToForm(t));
          setUnmatched([]);
          toast.success('تغییرات ذخیره شد.');
        },
        onError: (e) => setUnmatched(applyFieldErrors(e, form.setError, { fields: Object.keys(tenantToForm(tenant)) })),
      },
    );
  });

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">مشخصات و سقف‌ها</CardTitle>
      </CardHeader>
      <CardContent>
        <form onSubmit={submit} noValidate className="flex flex-col gap-4">
          <fieldset disabled={!editable} className="contents">
            <TenantFormFields form={form} mode="edit" />
          </fieldset>
          {update.error ? <ErrorAlert error={update.error} extraErrors={unmatched} /> : null}
          {editable && (
            <div className="flex flex-wrap gap-2">
              <Button type="submit" disabled={!form.formState.isDirty || update.isPending}>
                {update.isPending ? <Spinner /> : <SaveIcon />}
                ذخیره تغییرات
              </Button>
              <Button type="button" variant="outline" disabled={!form.formState.isDirty} onClick={() => form.reset(tenantToForm(tenant))}>
                <Undo2Icon /> بازنشانی
              </Button>
            </div>
          )}
        </form>
      </CardContent>
    </Card>
  );
}

const TABS = ['profile', 'kyc', 'api-keys', 'wallet', 'lines', 'templates', 'messages', 'webhooks', 'history'] as const;
type TabKey = (typeof TABS)[number];

export function TenantDetail({ tenantId }: { tenantId: string }) {
  const { can } = useCan();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const tenant = useGetTenant(tenantId);
  const [statusOpen, setStatusOpen] = useState(false);
  const requested = params.get('tab') as TabKey | null;
  const tab: TabKey = requested && TABS.includes(requested) ? requested : 'profile';

  const visible: { key: TabKey; label: string; show: boolean }[] = [
    { key: 'profile', label: 'پروفایل', show: true },
    { key: 'kyc', label: 'احراز هویت', show: true },
    { key: 'api-keys', label: 'کلیدهای API', show: true },
    { key: 'wallet', label: 'کیف پول', show: can('wallet.read') },
    { key: 'lines', label: 'خطوط', show: can('lines.read') },
    { key: 'templates', label: 'الگوها', show: can('templates.read') },
    { key: 'messages', label: 'پیام‌ها', show: can('messages.read') },
    { key: 'webhooks', label: 'وب‌هوک‌ها', show: true },
    { key: 'history', label: 'تاریخچه', show: can('audit.read') },
  ];

  if (tenant.isPending) {
    return (
      <div className="flex flex-col gap-4">
        <Skeleton className="h-10 w-72" />
        <Skeleton className="h-96 w-full" />
      </div>
    );
  }
  if (tenant.error) {
    return isApiError(tenant.error) && tenant.error.status === 404 ? (
      <QueryError error={tenant.error} />
    ) : (
      <QueryError error={tenant.error} onRetry={() => void tenant.refetch()} />
    );
  }
  const t = tenant.data;

  return (
    <RequirePermission permission="tenants.read">
      <PageHeader
        breadcrumbs={[{ label: 'مشتریان', href: '/tenants' }, { label: t.name }]}
        title={t.name}
        description={tenantTypeLabel[t.type]}
        meta={
          <>
            <StatusBadge tone={tenantStatusTone[t.status]}>{tenantStatusLabel[t.status]}</StatusBadge>
            <StatusBadge tone={kycStatusTone[t.kycStatus]}>احراز هویت: {kycStatusLabel[t.kycStatus]}</StatusBadge>
            <KycLevelBadge level={t.kycLevel} />
            <span className="text-xs text-muted-foreground">
              ایجاد: <DateTime value={t.createdAt} dateOnly /> · آخرین تغییر: <DateTime value={t.updatedAt} relative />
            </span>
          </>
        }
        actions={
          can('tenants.write') && (
            <Button variant="outline" onClick={() => setStatusOpen(true)}>
              <ArrowLeftRightIcon /> تغییر وضعیت
            </Button>
          )
        }
      />
      <Tabs
        value={tab}
        onValueChange={(v) => {
          const next = new URLSearchParams(params.toString());
          next.set('tab', v);
          router.replace(`${pathname}?${next.toString()}`, { scroll: false });
        }}
        className="gap-4"
      >
        <div className="-mx-1 overflow-x-auto px-1 pb-1">
          <TabsList>
            {visible
              .filter((v) => v.show)
              .map((v) => (
                <TabsTrigger key={v.key} value={v.key}>
                  {v.label}
                </TabsTrigger>
              ))}
          </TabsList>
        </div>
        <TabsContent value="profile">
          <ProfileTab tenant={t} />
        </TabsContent>
        <TabsContent value="kyc">
          <KycTab tenant={t} />
        </TabsContent>
        <TabsContent value="api-keys">
          <ApiKeysTab tenant={t} />
        </TabsContent>
        {can('wallet.read') && (
          <TabsContent value="wallet">
            <WalletTab tenant={t} />
          </TabsContent>
        )}
        {can('lines.read') && (
          <TabsContent value="lines">
            <LinesTable fixedFilters={{ tenantId: t.id }} />
          </TabsContent>
        )}
        {can('templates.read') && (
          <TabsContent value="templates">
            <TemplatesTable tenantId={t.id} />
          </TabsContent>
        )}
        {can('messages.read') && (
          <TabsContent value="messages">
            {tab === 'messages' && <MessagesTable params={{ tenantId: t.id }} showTenant={false} caption={`پیام‌های ${t.name}`} />}
          </TabsContent>
        )}
        <TabsContent value="webhooks">{tab === 'webhooks' && <WebhookEndpointsPanel tenantId={t.id} />}</TabsContent>
        {can('audit.read') && (
          <TabsContent value="history">
            <AuditTable fixed={{ entityType: 'tenant', entityId: t.id }} />
          </TabsContent>
        )}
      </Tabs>
      <StatusDialog tenant={t} open={statusOpen} onOpenChange={setStatusOpen} />
    </RequirePermission>
  );
}
