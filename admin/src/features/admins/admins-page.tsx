'use client';

import { zodResolver } from '@hookform/resolvers/zod';
import { keepPreviousData, useQueryClient } from '@tanstack/react-query';
import type { ColumnDef } from '@tanstack/react-table';
import { KeyRoundIcon, LockOpenIcon, MoreHorizontalIcon, PencilIcon, PlusIcon, SearchIcon, ShieldCheckIcon, ShieldOffIcon } from 'lucide-react';
import { useId, useState } from 'react';
import { Controller, useForm } from 'react-hook-form';
import { toast } from 'sonner';
import { z } from 'zod';
import {
  getListAdminsQueryKey,
  useCreateAdmin,
  useListAdmins,
  useListRoles,
  useResetAdminPassword,
  useResetAdminTotp,
  useUpdateAdmin,
} from '@/api/core/admins/admins';
import type { Admin, RoleName } from '@/api/core/model';
import { ConfirmDialog, OneTimeSecretDialog } from '@/components/common/dialogs';
import { Can, ErrorAlert, RequirePermission } from '@/components/common/feedback';
import { PageHeader } from '@/components/common/page-header';
import { DateTime, Phone, StatusBadge } from '@/components/common/values';
import { CursorPager, DataTable, useCursorPagination } from '@/components/data-table/data-table';
import { FormField } from '@/components/forms/form-field';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { FieldGroup, FieldLegend, FieldSet } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Spinner } from '@/components/ui/spinner';
import { useCan } from '@/features/auth/session';
import { useDebouncedValue } from '@/hooks/use-debounced-value';
import { applyFieldErrors } from '@/lib/errors';
import { formatDateTime, normalizeMobile } from '@/lib/format';
import { adminStatusLabel, adminStatusTone, roleDescription, roleLabel } from '@/lib/labels';
import { buildPatch } from '@/lib/patch';
import { RolesMatrix } from './roles-matrix';

const ROLES = Object.keys(roleLabel) as RoleName[];

const adminSchema = z.object({
  name: z.string().trim().min(2, 'دست‌کم ۲ نویسه.').max(100, 'حداکثر ۱۰۰ نویسه.'),
  email: z.email('ایمیل نامعتبر است.'),
  mobile: z.string().refine((v) => v.trim() === '' || normalizeMobile(v) !== null, 'شماره موبایل معتبر نیست.'),
  roles: z.array(z.enum(['super_admin', 'finance', 'support', 'compliance', 'operations', 'read_only'])).min(1, 'دست‌کم یک نقش انتخاب کنید.'),
  status: z.enum(['active', 'disabled']),
});
type AdminValues = z.infer<typeof adminSchema>;

function adminToForm(a?: Admin): AdminValues {
  return {
    name: a?.name ?? '',
    email: a?.email ?? '',
    mobile: a?.mobile ? `0${a.mobile.slice(2)}` : '',
    roles: a?.roles ?? [],
    status: a?.status === 'disabled' ? 'disabled' : 'active',
  };
}

function AdminForm({ admin, onCreated, onDone }: { admin?: Admin; onCreated: (password: string, expiresAt: string, a: Admin) => void; onDone: () => void }) {
  const { me } = useCan();
  const queryClient = useQueryClient();
  const self = !!admin && admin.id === me?.admin.id;
  const form = useForm<AdminValues>({ resolver: zodResolver(adminSchema), defaultValues: adminToForm(admin) });
  const create = useCreateAdmin({ mutation: { meta: { inlineErrors: true } } });
  const update = useUpdateAdmin({ mutation: { meta: { inlineErrors: true } } });
  const mutation = admin ? update : create;
  const [unmatched, setUnmatched] = useState<ReturnType<typeof applyFieldErrors>>([]);
  const p = useId();
  const e = form.formState.errors;
  // Read during render: react-hook-form only tracks dirtyFields once subscribed (PATCH sends only these).
  const { dirtyFields } = form.formState;
  const onError = (err: unknown) => setUnmatched(applyFieldErrors(err, form.setError, { fields: ['name', 'email', 'mobile', 'roles', 'status'] }));

  const submit = form.handleSubmit((v) => {
    if (admin) {
      const patch = buildPatch(v, dirtyFields, {
        nullable: ['mobile'],
        transform: { mobile: (m: string) => (m.trim() ? normalizeMobile(m) : null), name: (n: string) => n.trim() },
      });
      delete patch.email;
      if (!Object.keys(patch).length) return onDone();
      update.mutate(
        { adminId: admin.id, data: patch },
        {
          onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: getListAdminsQueryKey() });
            toast.success('ادمین به‌روز شد.');
            onDone();
          },
          onError,
        },
      );
    } else {
      create.mutate(
        { data: { name: v.name.trim(), email: v.email, roles: v.roles, ...(v.mobile.trim() ? { mobile: normalizeMobile(v.mobile)! } : {}) } },
        {
          onSuccess: (res) => {
            void queryClient.invalidateQueries({ queryKey: getListAdminsQueryKey() });
            onCreated(res.temporaryPassword, res.temporaryPasswordExpiresAt, res.admin);
            onDone();
          },
          onError,
        },
      );
    }
  });

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <FieldGroup className="grid gap-4 sm:grid-cols-2">
        <FormField label="نام" htmlFor={`${p}-n`} error={e.name} required>
          <Input id={`${p}-n`} aria-invalid={!!e.name} {...form.register('name')} />
        </FormField>
        <FormField label="ایمیل" htmlFor={`${p}-e`} error={e.email} required>
          <Input id={`${p}-e`} type="email" dir="ltr" disabled={!!admin} aria-invalid={!!e.email} {...form.register('email')} />
        </FormField>
        <FormField label="موبایل" htmlFor={`${p}-m`} error={e.mobile}>
          <Input id={`${p}-m`} dir="ltr" inputMode="tel" aria-invalid={!!e.mobile} {...form.register('mobile')} />
        </FormField>
        {admin && (
          <Controller
            control={form.control}
            name="status"
            render={({ field }) => (
              <FormField
                label="وضعیت"
                htmlFor={`${p}-s`}
                description={self ? 'وضعیت خودتان را نمی‌توانید تغییر دهید.' : admin.status === 'locked' ? 'انتخاب «فعال» قفل را باز می‌کند.' : undefined}
              >
                <Select value={field.value} onValueChange={field.onChange} disabled={self}>
                  <SelectTrigger id={`${p}-s`} className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="active">فعال</SelectItem>
                    <SelectItem value="disabled">غیرفعال</SelectItem>
                  </SelectContent>
                </Select>
              </FormField>
            )}
          />
        )}
        <Controller
          control={form.control}
          name="roles"
          render={({ field }) => (
            <FieldSet className="sm:col-span-2" data-invalid={!!e.roles} disabled={self}>
              <FieldLegend variant="label">نقش‌ها{self && ' (نقش‌های خودتان قابل تغییر نیست)'}</FieldLegend>
              <div className="grid gap-2 sm:grid-cols-2">
                {ROLES.map((r) => {
                  const cid = `${p}-r-${r}`;
                  return (
                    <div key={r} className="flex items-start gap-2 rounded-md border p-2">
                      <Checkbox
                        id={cid}
                        checked={field.value.includes(r)}
                        disabled={self}
                        onCheckedChange={(c) => field.onChange(c ? [...field.value, r] : field.value.filter((x) => x !== r))}
                      />
                      <Label htmlFor={cid} className="flex flex-col items-start gap-0.5 font-normal">
                        <span className="font-medium">{roleLabel[r]}</span>
                        <span className="text-xs text-muted-foreground">{roleDescription[r]}</span>
                      </Label>
                    </div>
                  );
                })}
              </div>
              {e.roles && <p className="text-sm text-destructive">{e.roles.message}</p>}
            </FieldSet>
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
          {admin ? 'ذخیره' : 'ایجاد ادمین'}
        </Button>
      </DialogFooter>
    </form>
  );
}

type Confirm = { kind: 'totp' | 'password' | 'unlock'; admin: Admin } | null;

/** Admin.totpEnrolled: two-step verification is optional, so "off" is not a warning. */
function TotpState({ on }: { on: boolean }) {
  return on ? (
    <span className="flex items-center gap-1 text-xs text-success">
      <ShieldCheckIcon className="size-3.5" aria-hidden /> تأیید دومرحله‌ای: روشن
    </span>
  ) : (
    <span className="flex items-center gap-1 text-xs text-muted-foreground">
      <ShieldOffIcon className="size-3.5" aria-hidden /> تأیید دومرحله‌ای: خاموش
    </span>
  );
}

export function AdminsPage() {
  const { me, can } = useCan();
  const queryClient = useQueryClient();
  const [q, setQ] = useState('');
  const debounced = useDebouncedValue(q.trim());
  const pager = useCursorPagination(debounced);
  const list = useListAdmins({ q: debounced || undefined, cursor: pager.cursor, limit: 25 }, { query: { placeholderData: keepPreviousData } });
  const [dialog, setDialog] = useState<{ admin?: Admin } | null>(null);
  const [secret, setSecret] = useState<{ title: string; password: string; expiresAt: string; who: string } | null>(null);
  const [confirm, setConfirm] = useState<Confirm>(null);
  const resetTotp = useResetAdminTotp({ mutation: { meta: { inlineErrors: true } } });
  const resetPassword = useResetAdminPassword({ mutation: { meta: { inlineErrors: true } } });
  const unlock = useUpdateAdmin({ mutation: { meta: { inlineErrors: true } } });
  const manage = can('admins.manage');
  const pendingConfirm = resetTotp.isPending || resetPassword.isPending || unlock.isPending;
  const confirmError = resetTotp.error ?? resetPassword.error ?? unlock.error;

  const columns: ColumnDef<Admin>[] = [
    {
      header: 'ادمین',
      cell: ({ row: { original: a } }) => (
        <div className="flex flex-col">
          <span className="font-medium">
            {a.name}
            {a.id === me?.admin.id && <span className="text-xs text-muted-foreground"> (شما)</span>}
          </span>
          <span dir="ltr" className="text-end text-xs text-muted-foreground sm:text-start">
            {a.email}
          </span>
        </div>
      ),
    },
    { header: 'موبایل', cell: ({ row }) => <Phone value={row.original.mobile} />, meta: { className: 'hidden lg:table-cell' } },
    {
      header: 'نقش‌ها',
      cell: ({ row }) => (
        <div className="flex flex-wrap gap-1">
          {row.original.roles.map((r) => (
            <Badge key={r} variant="secondary" className="font-normal">
              {roleLabel[r]}
            </Badge>
          ))}
        </div>
      ),
    },
    {
      header: 'وضعیت',
      cell: ({ row: { original: a } }) => (
        <div className="flex flex-col gap-1">
          <StatusBadge tone={adminStatusTone[a.status]}>{adminStatusLabel[a.status]}</StatusBadge>
          <TotpState on={a.totpEnrolled} />
          {a.mustChangePassword && <span className="text-xs text-muted-foreground">رمز موقت</span>}
        </div>
      ),
    },
    {
      header: 'آخرین ورود',
      cell: ({ row }) =>
        row.original.lastLoginAt ? (
          <span title={formatDateTime(row.original.lastLoginAt)}>
            <DateTime value={row.original.lastLoginAt} relative />
          </span>
        ) : (
          <span className="text-muted-foreground">هرگز</span>
        ),
      meta: { className: 'hidden md:table-cell' },
    },
    {
      id: 'actions',
      header: () => <span className="sr-only">عملیات</span>,
      cell: ({ row: { original: a } }) => {
        if (!manage) return null;
        const self = a.id === me?.admin.id;
        return (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" size="icon-sm" aria-label={`عملیات ${a.name}`}>
                <MoreHorizontalIcon />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={() => setDialog({ admin: a })}>
                <PencilIcon /> ویرایش
              </DropdownMenuItem>
              {a.status === 'locked' && (
                <DropdownMenuItem onSelect={() => setConfirm({ kind: 'unlock', admin: a })}>
                  <LockOpenIcon /> باز کردن قفل
                </DropdownMenuItem>
              )}
              <DropdownMenuSeparator />
              <DropdownMenuItem disabled={self} onSelect={() => setConfirm({ kind: 'password', admin: a })}>
                <KeyRoundIcon /> صدور رمز موقت
              </DropdownMenuItem>
              <DropdownMenuItem disabled={self || !a.totpEnrolled} variant="destructive" onSelect={() => setConfirm({ kind: 'totp', admin: a })}>
                <ShieldOffIcon /> خاموش کردن تأیید دومرحله‌ای
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        );
      },
      meta: { className: 'w-12' },
    },
  ];

  const confirmCopy = {
    totp: {
      title: 'خاموش کردن تأیید دومرحله‌ای',
      body: 'برای وقتی که ادمین گوشی یا برنامه احراز هویت خود را گم کرده است. تأیید دومرحله‌ای او خاموش و همه نشست‌هایش بسته می‌شود؛ از این پس فقط با رمز عبور وارد می‌شود و می‌تواند در «حساب من» دوباره آن را روشن کند. اگر تأیید دومرحله‌ای در تنظیمات سامانه اجباری باشد، در ورود بعدی باید دوباره راه‌اندازی‌اش کند.',
      label: 'خاموش کردن',
    },
    password: {
      title: 'صدور رمز موقت',
      body: 'رمز فعلی از کار می‌افتد و نشست‌های ادمین بسته می‌شود. طبق قاعده چهارچشم، این ادمین دیگر نمی‌تواند درخواست‌های مالی شما را تأیید کند.',
      label: 'صدور رمز موقت',
    },
    unlock: { title: 'باز کردن قفل', body: 'حساب که پس از تلاش‌های ناموفق قفل شده بود دوباره فعال می‌شود.', label: 'باز کردن قفل' },
  };

  return (
    <RequirePermission permission="admins.read">
      <PageHeader
        title="ادمین‌ها"
        description="کاربران پنل مدیریت؛ ورود با رمز عبور و برای ادمین‌هایی که تأیید دومرحله‌ای را روشن کرده‌اند، کد برنامه احراز هویت."
        actions={
          <Can permission="admins.manage">
            <Button onClick={() => setDialog({})}>
              <PlusIcon /> ادمین جدید
            </Button>
          </Can>
        }
      />
      <div role="search">
        <InputGroup className="sm:max-w-xs">
          <InputGroupInput aria-label="جست‌وجو" placeholder="نام یا ایمیل" value={q} onChange={(e) => setQ(e.target.value)} />
          <InputGroupAddon>
            <SearchIcon />
          </InputGroupAddon>
        </InputGroup>
      </div>
      <DataTable
        caption="ادمین‌ها"
        columns={columns}
        data={list.data?.items}
        isLoading={list.isPending}
        error={list.error}
        onRetry={() => void list.refetch()}
        getRowId={(a) => a.id}
        footer={
          <CursorPager
            page={pager.page}
            hasPrev={pager.hasPrev}
            nextCursor={list.data?.nextCursor}
            onPrev={pager.prev}
            onNext={pager.next}
            isFetching={list.isFetching}
          />
        }
      />
      <Dialog open={!!dialog} onOpenChange={(o) => !o && setDialog(null)}>
        <DialogContent className="max-h-[90svh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{dialog?.admin ? `ویرایش ${dialog.admin.name}` : 'ادمین جدید'}</DialogTitle>
            <DialogDescription>
              {dialog?.admin
                ? 'تغییر نقش‌ها یا غیرفعال کردن، نشست‌های ادمین را می‌بندد.'
                : 'رمز موقت یک بار نمایش داده می‌شود؛ ادمین در نخستین ورود رمز را عوض می‌کند (و اگر تأیید دومرحله‌ای در تنظیمات اجباری باشد، آن را هم راه‌اندازی می‌کند).'}
            </DialogDescription>
          </DialogHeader>
          {dialog && (
            <AdminForm
              admin={dialog.admin}
              onDone={() => setDialog(null)}
              onCreated={(password, expiresAt, a) => setSecret({ title: 'ادمین ایجاد شد', password, expiresAt, who: `${a.name} — ${a.email}` })}
            />
          )}
        </DialogContent>
      </Dialog>
      <OneTimeSecretDialog
        open={!!secret}
        onClose={() => setSecret(null)}
        title={secret?.title ?? ''}
        description={secret?.who}
        secret={secret?.password ?? ''}
        details={
          secret && (
            <p className="text-sm text-muted-foreground">
              اعتبار تا <DateTime value={secret.expiresAt} />. رمز را از راهی امن (نه پیام‌رسان عمومی) به ادمین برسانید.
            </p>
          )
        }
      />
      <ConfirmDialog
        open={!!confirm}
        onOpenChange={(o) => {
          if (!o) {
            setConfirm(null);
            resetTotp.reset();
            resetPassword.reset();
            unlock.reset();
          }
        }}
        title={confirm ? `${confirmCopy[confirm.kind].title} — ${confirm.admin.name}` : ''}
        description={confirm ? confirmCopy[confirm.kind].body : undefined}
        confirmLabel={confirm ? confirmCopy[confirm.kind].label : ''}
        destructive={confirm?.kind !== 'unlock'}
        pending={pendingConfirm}
        error={confirmError}
        onConfirm={() => {
          if (!confirm) return;
          const a = confirm.admin;
          const done = () => {
            void queryClient.invalidateQueries({ queryKey: getListAdminsQueryKey() });
            setConfirm(null);
          };
          if (confirm.kind === 'totp')
            resetTotp.mutate({ adminId: a.id }, { onSuccess: () => (toast.success(`تأیید دومرحله‌ای ${a.name} خاموش شد.`), done()) });
          else if (confirm.kind === 'unlock')
            unlock.mutate({ adminId: a.id, data: { status: 'active' } }, { onSuccess: () => (toast.success('قفل باز شد.'), done()) });
          else
            resetPassword.mutate(
              { adminId: a.id },
              {
                onSuccess: (res) => {
                  done();
                  setSecret({ title: 'رمز موقت صادر شد', password: res.temporaryPassword, expiresAt: res.expiresAt, who: `${a.name} — ${a.email}` });
                },
              },
            );
        }}
      />
    </RequirePermission>
  );
}

export function RolesPage() {
  const roles = useListRoles();
  return (
    <RequirePermission permission="admins.read">
      <PageHeader title="نقش‌ها و مجوزها" description="نقش‌ها ثابت‌اند؛ مجوزهای هر ادمین اجتماع مجوزهای نقش‌های اوست." />
      <RolesMatrix roles={roles.data?.items} isLoading={roles.isPending} error={roles.error} onRetry={() => void roles.refetch()} />
    </RequirePermission>
  );
}
