'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { PencilIcon, PlusIcon, Trash2Icon } from 'lucide-react';
import { useId, useState } from 'react';
import { Controller, useForm, useWatch } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';
import { isApiError } from '@/api/fetcher';
import {
  getListContentRulesQueryKey,
  useCreateContentRule,
  useDeleteContentRule,
  useListContentRules,
  useUpdateContentRule,
} from '@/api/messaging/compliance/compliance';
import type { ContentRule, ContentRuleUpdate } from '@/api/messaging/model';
import { ConfirmDialog } from '@/components/common/dialogs';
import { Can, ErrorAlert, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, Mono, StatusBadge } from '@/components/common/values';
import { DataTable } from '@/components/data-table/data-table';
import { FormField } from '@/components/forms/form-field';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { FieldGroup } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Spinner } from '@/components/ui/spinner';
import { Switch } from '@/components/ui/switch';
import { useCan } from '@/features/auth/session';
import { applyFieldErrors, fieldErrorMessage } from '@/lib/errors';
import { optionsOf } from '@/lib/labels';
import { contentRuleActionLabel, contentRuleActionTone, contentRuleMatchLabel, contentRuleScopeLabel } from '@/lib/labels-messaging';
import { buildPatch } from '@/lib/patch';

const ruleSchema = z.object({
  name: z.string().trim().min(1, 'نام قاعده را وارد کنید.').max(200, 'حداکثر ۲۰۰ حرف.'),
  pattern: z.string().min(1, 'الگو را وارد کنید.').max(500, 'حداکثر ۵۰۰ حرف.'),
  match: z.enum(['keyword', 'regex']),
  action: z.enum(['block', 'review']),
  scope: z.enum(['all', 'advertising']),
  enabled: z.boolean(),
});
type RuleInput = z.input<typeof ruleSchema>;
type RuleValues = z.output<typeof ruleSchema>;
const FIELDS = ['name', 'pattern', 'match', 'action', 'scope', 'enabled'];

function ruleToForm(r?: ContentRule): RuleInput {
  return {
    name: r?.name ?? '',
    pattern: r?.pattern ?? '',
    match: r?.match ?? 'keyword',
    action: r?.action ?? 'block',
    scope: r?.scope ?? 'all',
    enabled: r?.enabled ?? true,
  };
}

/** Create (no `rule`) or edit a content rule; edits send only changed fields. */
export function ContentRuleForm({ rule, onDone }: { rule?: ContentRule; onDone: () => void }) {
  const queryClient = useQueryClient();
  const form = useForm<RuleInput, unknown, RuleValues>({ resolver: zodResolver(ruleSchema), defaultValues: ruleToForm(rule) });
  const create = useCreateContentRule({ mutation: { meta: { inlineErrors: true } } });
  const update = useUpdateContentRule({ mutation: { meta: { inlineErrors: true } } });
  const mutation = rule ? update : create;
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const p = useId();
  const e = form.formState.errors;
  const { dirtyFields } = form.formState;
  const match = useWatch({ control: form.control, name: 'match' });

  const onSuccess = () => {
    void queryClient.invalidateQueries({ queryKey: getListContentRulesQueryKey() });
    toast.success(rule ? 'قاعده به‌روز شد.' : 'قاعده اضافه شد.');
    onDone();
  };
  const onError = (err: unknown) => {
    const rest = applyFieldErrors(err, form.setError, { fields: FIELDS });
    // The service may answer an invalid regex with validation_failed and no errors[]: it can only be the pattern.
    if (isApiError(err) && err.code === 'validation_failed' && err.fieldErrors.length === 0 && form.getValues('match') === 'regex') {
      form.setError('pattern', { type: 'server', message: fieldErrorMessage({ field: 'pattern', code: 'invalid_regex', message: '' }) });
    }
    setUnmatched(rest);
  };

  const submit = form.handleSubmit((v) => {
    if (rule) {
      const patch = buildPatch(v, dirtyFields) as ContentRuleUpdate;
      if (!Object.keys(patch).length) return onDone();
      update.mutate({ ruleId: rule.id, data: patch }, { onSuccess, onError });
    } else {
      create.mutate({ data: v }, { onSuccess, onError });
    }
  });

  const select = <K extends 'match' | 'action' | 'scope'>(name: K, label: string, labels: Record<string, string>, description?: string) => (
    <Controller
      control={form.control}
      name={name}
      render={({ field }) => (
        <FormField label={label} htmlFor={`${p}-${name}`} description={description}>
          <Select value={field.value} onValueChange={field.onChange}>
            <SelectTrigger id={`${p}-${name}`} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {optionsOf(labels).map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  {o.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </FormField>
      )}
    />
  );

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <FieldGroup className="grid gap-4 sm:grid-cols-2">
        <FormField label="نام" htmlFor={`${p}-name`} error={e.name} required className="sm:col-span-2">
          <Input id={`${p}-name`} aria-invalid={!!e.name} {...form.register('name')} />
        </FormField>
        {select('match', 'نوع تطبیق', contentRuleMatchLabel)}
        {select('scope', 'دامنه', contentRuleScopeLabel)}
        <FormField
          label="الگو"
          htmlFor={`${p}-pattern`}
          error={e.pattern}
          required
          className="sm:col-span-2"
          description={
            match === 'regex'
              ? 'نحو RE2 زبان Go؛ مثلاً (?i)bit\\.ly برای حساس‌نبودن به بزرگی حروف.'
              : 'بدون حساسیت به بزرگی حروف، پس از یکسان‌سازی حروف و ارقام فارسی و عربی.'
          }
        >
          <Input
            id={`${p}-pattern`}
            dir={match === 'regex' ? 'ltr' : 'auto'}
            className={match === 'regex' ? 'font-mono' : undefined}
            aria-invalid={!!e.pattern}
            {...form.register('pattern')}
          />
        </FormField>
        {select(
          'action',
          'اقدام',
          contentRuleActionLabel,
          'رد: درخواست API با خطای content_rejected برمی‌گردد. بازبینی: ارسال انجام و درخواست علامت‌گذاری می‌شود.',
        )}
        <Controller
          control={form.control}
          name="enabled"
          render={({ field }) => (
            <FormField label="فعال" htmlFor={`${p}-enabled`} orientation="horizontal" className="self-end rounded-lg border p-3">
              <Switch id={`${p}-enabled`} checked={field.value} onCheckedChange={field.onChange} />
            </FormField>
          )}
        />
      </FieldGroup>
      {mutation.error ? <ErrorAlert error={mutation.error} extraErrors={unmatched} /> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" disabled={mutation.isPending}>
          {mutation.isPending && <Spinner />}
          {rule ? 'ذخیره تغییرات' : 'افزودن قاعده'}
        </Button>
      </DialogFooter>
    </form>
  );
}

export function ContentRulesPage() {
  const { can } = useCan();
  const queryClient = useQueryClient();
  const q = useListContentRules();
  const toggle = useUpdateContentRule();
  const remove = useDeleteContentRule({ mutation: { meta: { inlineErrors: true } } });
  const [editing, setEditing] = useState<ContentRule | 'new' | null>(null);
  const [removing, setRemoving] = useState<ContentRule | null>(null);
  const manage = can('moderation.review');

  const columns: ColumnDef<ContentRule>[] = [
    {
      header: 'قاعده',
      cell: ({ row: { original: r } }) => (
        <div className="flex flex-col gap-0.5">
          <span className="font-medium">{r.name}</span>
          <span className="text-xs text-muted-foreground">{contentRuleScopeLabel[r.scope]}</span>
        </div>
      ),
    },
    {
      header: 'الگو',
      cell: ({ row: { original: r } }) => (
        <div className="flex flex-col gap-0.5">
          {r.match === 'regex' ? <Mono className="text-xs">{r.pattern}</Mono> : <span dir="auto">«{r.pattern}»</span>}
          <span className="text-xs text-muted-foreground">{contentRuleMatchLabel[r.match]}</span>
        </div>
      ),
    },
    {
      header: 'اقدام',
      cell: ({ row: { original: r } }) => <StatusBadge tone={contentRuleActionTone[r.action]}>{contentRuleActionLabel[r.action]}</StatusBadge>,
    },
    {
      header: 'فعال',
      cell: ({ row: { original: r } }) =>
        manage ? (
          <Switch
            checked={r.enabled}
            aria-label={`${r.enabled ? 'غیرفعال' : 'فعال'} کردن قاعده ${r.name}`}
            disabled={toggle.isPending}
            onCheckedChange={(enabled) =>
              toggle.mutate(
                { ruleId: r.id, data: { enabled } },
                {
                  onSuccess: () => {
                    void queryClient.invalidateQueries({ queryKey: getListContentRulesQueryKey() });
                    toast.success(enabled ? 'قاعده فعال شد.' : 'قاعده غیرفعال شد.');
                  },
                },
              )
            }
          />
        ) : (
          <StatusBadge tone={r.enabled ? 'success' : 'neutral'}>{r.enabled ? 'فعال' : 'غیرفعال'}</StatusBadge>
        ),
    },
    { header: 'آخرین تغییر', cell: ({ row: { original: r } }) => <DateTime value={r.updatedAt} relative />, meta: { className: 'hidden md:table-cell' } },
    ...(manage
      ? [
          {
            id: 'actions',
            header: () => <span className="sr-only">عملیات</span>,
            cell: ({ row: { original: r } }) => (
              <div className="flex justify-end gap-1">
                <Button variant="ghost" size="icon-sm" aria-label={`ویرایش ${r.name}`} onClick={() => setEditing(r)}>
                  <PencilIcon />
                </Button>
                <Button variant="ghost" size="icon-sm" aria-label={`حذف ${r.name}`} onClick={() => setRemoving(r)}>
                  <Trash2Icon />
                </Button>
              </div>
            ),
          } satisfies ColumnDef<ContentRule>,
        ]
      : []),
  ];

  return (
    <RequirePermission permission="messages.read">
      <PageHeader
        title="قواعد محتوا"
        description="متن هر درخواست پیش از قیمت‌گذاری با قواعد فعال سنجیده می‌شود: «رد» ارسال را متوقف می‌کند و «بازبینی» آن را برای بررسی علامت می‌زند."
        actions={
          <Can permission="moderation.review">
            <Button onClick={() => setEditing('new')}>
              <PlusIcon /> قاعده جدید
            </Button>
          </Can>
        }
      />
      <DataTable
        caption="قواعد محتوا"
        columns={columns}
        data={q.data?.items}
        isLoading={q.isPending}
        error={q.error}
        onRetry={() => void q.refetch()}
        getRowId={(r) => r.id}
        emptyTitle="قاعده‌ای تعریف نشده است"
        rowClassName={(r) => (r.enabled ? undefined : 'opacity-60')}
      />
      <Dialog open={!!editing} onOpenChange={(o) => !o && setEditing(null)}>
        <DialogContent className="sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{editing === 'new' ? 'قاعده محتوای جدید' : 'ویرایش قاعده محتوا'}</DialogTitle>
            <DialogDescription>تغییر قواعد روی درخواست‌های بعدی اثر دارد، نه پیام‌های در صف.</DialogDescription>
          </DialogHeader>
          {editing && <ContentRuleForm rule={editing === 'new' ? undefined : editing} onDone={() => setEditing(null)} />}
        </DialogContent>
      </Dialog>
      <ConfirmDialog
        open={!!removing}
        onOpenChange={(o) => {
          if (!o) {
            setRemoving(null);
            remove.reset();
          }
        }}
        title="حذف قاعده محتوا"
        description={removing ? `قاعده «${removing.name}» حذف می‌شود. برای توقف موقت، آن را غیرفعال کنید.` : undefined}
        confirmLabel="حذف"
        destructive
        pending={remove.isPending}
        error={remove.error}
        onConfirm={() =>
          removing &&
          remove.mutate(
            { ruleId: removing.id },
            {
              onSuccess: () => {
                void queryClient.invalidateQueries({ queryKey: getListContentRulesQueryKey() });
                toast.success('قاعده حذف شد.');
                setRemoving(null);
              },
            },
          )
        }
      />
    </RequirePermission>
  );
}
