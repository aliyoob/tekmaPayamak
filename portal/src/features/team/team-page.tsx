'use client';

import { useQueryClient } from '@tanstack/react-query';
import {
  Avatar,
  Badge,
  Button,
  Card,
  ConfirmDialog,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  EmptyState,
  Field,
  formatRelative,
  FormError,
  Hint,
  IconTile,
  Input,
  MobileText,
  normalizeMobile,
  PageHeader,
  RadioCard,
  RadioGroup,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Skeleton,
  toast,
  toPersianDigits,
} from '@tekma/ui';
import { Clock3, MailPlus, Trash2, UserPlus, Users, X } from 'lucide-react';
import { useState } from 'react';
import { isApiError } from '@/api/fetcher';
import type { InvitableRole, Invitation, Member, MemberList, Permission } from '@/api/generated/model';
import {
  getListInvitationsQueryKey,
  getListMembersQueryKey,
  useCreateInvitation,
  useListInvitations,
  useListMembers,
  useRemoveMember,
  useRevokeInvitation,
  useUpdateMember,
} from '@/api/generated/team/team';
import { useCan } from '@/features/auth/session';
import { errorMessage } from '@/lib/errors';
import { roleLabel } from '@/lib/labels';
import { INVITABLE_ROLES, memberActions, roleDescription } from './rules';

/** /team — members with their roles, invitations, and the owner rules enforced in the UI. */
export function TeamPage() {
  const { me, can } = useCan();
  const manage = can('team.manage');
  const [inviteOpen, setInviteOpen] = useState(false);
  return (
    <>
      <PageHeader
        title="تیم"
        subtitle="چه کسانی به این حساب دسترسی دارند"
        actions={
          manage && (
            <Button onClick={() => setInviteOpen(true)}>
              <UserPlus />
              دعوت عضو
            </Button>
          )
        }
      />
      <MembersCard permissions={me?.permissions ?? []} />
      {manage && <InvitationsCard onInvite={() => setInviteOpen(true)} />}
      {manage && <InviteDialog open={inviteOpen} onOpenChange={setInviteOpen} />}
    </>
  );
}

function MembersCard({ permissions }: { permissions: readonly Permission[] }) {
  const queryClient = useQueryClient();
  const members = useListMembers();
  const key = getListMembersQueryKey();
  const [removing, setRemoving] = useState<Member | null>(null);
  const update = useUpdateMember({
    mutation: {
      meta: { inlineErrors: true },
      onMutate: async ({ userId, data }) => {
        await queryClient.cancelQueries({ queryKey: key });
        const before = queryClient.getQueryData<MemberList>(key);
        if (before)
          queryClient.setQueryData<MemberList>(key, { ...before, items: before.items.map((m) => (m.userId === userId ? { ...m, role: data.role } : m)) });
        return { before };
      },
      onError: (e, _v, ctx) => {
        if (ctx?.before) queryClient.setQueryData(key, ctx.before);
        toast.error(errorMessage(e));
      },
      onSuccess: (m) => toast.success(`نقش ${m.name} «${roleLabel[m.role]}» شد.`),
      onSettled: () => queryClient.invalidateQueries({ queryKey: key }),
    },
  });
  const remove = useRemoveMember({ mutation: { meta: { inlineErrors: true } } });

  return (
    <Card className="p-4 sm:p-6">
      <div className="mb-4 flex items-center gap-2">
        <h2 className="text-[0.9375rem] font-bold">اعضا</h2>
        {members.data && <Badge tone="slate">{toPersianDigits(members.data.items.length)}</Badge>}
      </div>
      {members.isPending ? (
        <ul className="flex flex-col divide-y" aria-busy>
          {[0, 1, 2].map((i) => (
            <li key={i} className="flex items-center gap-3 py-4">
              <Skeleton className="size-10 rounded-full" />
              <div className="flex flex-1 flex-col gap-2">
                <Skeleton className="h-4 w-36" />
                <Skeleton className="h-3 w-24" />
              </div>
              <Skeleton className="h-9 w-32 rounded-lg" />
            </li>
          ))}
        </ul>
      ) : (
        <ul className="flex flex-col divide-y">
          {members.data?.items.map((m) => {
            const a = memberActions(m, permissions);
            return (
              <li key={m.userId} className="flex flex-wrap items-center gap-3 py-4 first:pt-1 last:pb-1 sm:flex-nowrap">
                <Avatar name={m.name} />
                <div className="min-w-0 flex-1">
                  <p className="flex items-center gap-2 text-sm font-bold">
                    <span className="truncate">{m.name}</span>
                    {m.isYou && <Badge tone="indigo">شما</Badge>}
                  </p>
                  <p className="mt-0.5 flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
                    <MobileText value={m.mobile} masked />
                    <span aria-hidden>·</span>
                    <span>عضویت {formatRelative(m.joinedAt)}</span>
                  </p>
                </div>
                <div className="flex w-full items-center gap-2 sm:w-auto">
                  {a.canChangeRole ? (
                    <Select value={m.role} onValueChange={(role) => update.mutate({ userId: m.userId, data: { role: role as InvitableRole } })}>
                      <SelectTrigger size="sm" className="w-full sm:w-40" aria-label={`نقش ${m.name}`}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent align="end">
                        {INVITABLE_ROLES.map((r) => (
                          <SelectItem key={r} value={r}>
                            {roleLabel[r]}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  ) : (
                    <Hint label={a.roleReason}>
                      <span
                        tabIndex={0}
                        className="flex h-9 w-full items-center rounded-lg px-1 outline-none focus-visible:ring-2 focus-visible:ring-ring/40 sm:w-40"
                      >
                        <Badge tone={m.role === 'owner' ? 'solid' : 'slate'}>{roleLabel[m.role]}</Badge>
                      </span>
                    </Hint>
                  )}
                  <Hint label={a.canRemove ? `حذف ${m.name}` : a.removeReason}>
                    <span tabIndex={a.canRemove ? -1 : 0} className="inline-flex rounded-lg outline-none focus-visible:ring-2 focus-visible:ring-ring/40">
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label={`حذف ${m.name}`}
                        disabled={!a.canRemove}
                        onClick={() => setRemoving(m)}
                        className="text-muted-foreground hover:bg-tone-rose-soft hover:text-tone-rose"
                      >
                        <Trash2 />
                      </Button>
                    </span>
                  </Hint>
                </div>
              </li>
            );
          })}
        </ul>
      )}
      <ConfirmDialog
        open={!!removing}
        onOpenChange={(o) => !o && setRemoving(null)}
        tone="danger"
        title={`حذف ${removing?.name ?? ''} از حساب؟`}
        description="دسترسی او به این حساب بلافاصله قطع می‌شود."
        confirmLabel="حذف عضو"
        onConfirm={async () => {
          if (!removing) return;
          try {
            await remove.mutateAsync({ userId: removing.userId });
          } catch (e) {
            toast.error(errorMessage(e));
            throw e;
          }
          toast.success(`${removing.name} از حساب حذف شد.`);
          await queryClient.invalidateQueries({ queryKey: key });
        }}
      />
    </Card>
  );
}

function InvitationsCard({ onInvite }: { onInvite: () => void }) {
  const queryClient = useQueryClient();
  const list = useListInvitations();
  const [revoking, setRevoking] = useState<Invitation | null>(null);
  const revoke = useRevokeInvitation({ mutation: { meta: { inlineErrors: true } } });
  return (
    <Card className="p-4 sm:p-6">
      <div className="mb-4 flex items-center gap-2">
        <h2 className="text-[0.9375rem] font-bold">دعوت‌های در انتظار</h2>
        {list.data && list.data.items.length > 0 && <Badge tone="amber">{toPersianDigits(list.data.items.length)}</Badge>}
      </div>
      {list.isPending ? (
        <Skeleton className="h-16 rounded-2xl" />
      ) : list.data && list.data.items.length > 0 ? (
        <ul className="grid gap-3 md:grid-cols-2">
          {list.data.items.map((i) => (
            <li key={i.id} className="flex items-center gap-3 rounded-2xl border p-3.5">
              <IconTile tone="amber" size="sm">
                <MailPlus />
              </IconTile>
              <div className="min-w-0 flex-1">
                <p className="flex items-center gap-2 text-sm font-bold">
                  <MobileText value={i.mobile} />
                  <Badge tone="slate">{roleLabel[i.role]}</Badge>
                </p>
                <p className="mt-0.5 flex items-center gap-1 text-xs text-muted-foreground">
                  <Clock3 className="size-3.5" aria-hidden />
                  {i.invitedBy} · انقضا {formatRelative(i.expiresAt)}
                </p>
              </div>
              <Hint label="لغو دعوت">
                <Button variant="ghost" size="icon-sm" aria-label={`لغو دعوت ${i.mobile}`} onClick={() => setRevoking(i)}>
                  <X />
                </Button>
              </Hint>
            </li>
          ))}
        </ul>
      ) : (
        <EmptyState
          size="compact"
          icon={<Users />}
          title="دعوت در انتظاری نیست"
          action={
            <Button variant="soft" size="sm" onClick={onInvite}>
              <UserPlus />
              دعوت عضو
            </Button>
          }
        />
      )}
      <ConfirmDialog
        open={!!revoking}
        onOpenChange={(o) => !o && setRevoking(null)}
        tone="danger"
        title="لغو این دعوت؟"
        description="پیوند دعوت دیگر کار نمی‌کند."
        confirmLabel="لغو دعوت"
        onConfirm={async () => {
          if (!revoking) return;
          try {
            await revoke.mutateAsync({ invitationId: revoking.id });
          } catch (e) {
            toast.error(errorMessage(e));
            throw e;
          }
          toast.success('دعوت لغو شد.');
          await queryClient.invalidateQueries({ queryKey: getListInvitationsQueryKey() });
        }}
      />
    </Card>
  );
}

function InviteDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">{open && <InviteForm onDone={() => onOpenChange(false)} />}</DialogContent>
    </Dialog>
  );
}

function InviteForm({ onDone }: { onDone: () => void }) {
  const queryClient = useQueryClient();
  const [mobile, setMobile] = useState('');
  const [role, setRole] = useState<InvitableRole>('sender');
  const [mobileError, setMobileError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const create = useCreateInvitation({ mutation: { meta: { inlineErrors: true } } });
  return (
    <form
      noValidate
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault();
        setFormError(null);
        if (!normalizeMobile(mobile)) return setMobileError('شماره موبایل ایران را درست وارد کنید.');
        setMobileError(null);
        create.mutate(
          { data: { mobile, role } },
          {
            onSuccess: () => {
              toast.success('دعوت فرستاده شد.');
              void queryClient.invalidateQueries({ queryKey: getListInvitationsQueryKey() });
              onDone();
            },
            onError: (err) => {
              if (isApiError(err) && ['invalid_mobile', 'already_member', 'already_invited'].includes(err.code)) setMobileError(errorMessage(err));
              else setFormError(errorMessage(err));
            },
          },
        );
      }}
    >
      <DialogHeader>
        <DialogTitle>دعوت عضو تازه</DialogTitle>
        <DialogDescription>با پیامک دعوت می‌شود؛ پس از ورود با همین موبایل عضو می‌شود.</DialogDescription>
      </DialogHeader>
      <Field label="موبایل" error={mobileError ?? undefined} required>
        <Input
          value={mobile}
          onChange={(e) => setMobile(e.target.value)}
          dir="ltr"
          inputMode="tel"
          autoComplete="off"
          placeholder="۰۹۱۲ ۳۴۵ ۶۷۸۹"
          className="text-end tabular-nums-fa"
          autoFocus
        />
      </Field>
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-2 text-sm font-medium">نقش</legend>
        <RadioGroup value={role} onValueChange={(v) => setRole(v as InvitableRole)} className="gap-2" aria-label="نقش">
          {INVITABLE_ROLES.map((r) => (
            <RadioCard key={r} value={r} className="p-3">
              <span className="flex flex-col gap-0.5">
                <span className="text-sm font-bold">{roleLabel[r]}</span>
                <span className="text-xs text-muted-foreground">{roleDescription[r]}</span>
              </span>
            </RadioCard>
          ))}
        </RadioGroup>
      </fieldset>
      <FormError>{formError}</FormError>
      <DialogFooter>
        <Button type="button" variant="secondary" onClick={onDone}>
          انصراف
        </Button>
        <Button type="submit" loading={create.isPending}>
          <UserPlus />
          ارسال دعوت
        </Button>
      </DialogFooter>
    </form>
  );
}
