'use client';

import { useQueryClient } from '@tanstack/react-query';
import {
  Button,
  Card,
  cn,
  ConfirmDialog,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Field,
  formatNumber,
  Input,
  Skeleton,
  toast,
} from '@tekma/ui';
import { BookUser, MoreHorizontal, Pencil, Plus, Trash2, Users } from 'lucide-react';
import { useState } from 'react';
import { useCreateContactGroup, useDeleteContactGroup, useRenameContactGroup } from '@/api/generated/contacts/contacts';
import type { ContactGroup } from '@/api/generated/model';
import { errorMessage } from '@/lib/errors';
import { ALL, invalidateContacts } from './shared';

/**
 * Groups with their sizes: a sidebar list on large screens, a row of pills
 * on small ones. Create, rename and delete (contacts stay in the book).
 */
export function GroupsPanel({
  groups,
  loading,
  total,
  active,
  onSelect,
  canManage,
}: {
  groups: ContactGroup[] | undefined;
  loading: boolean;
  total: number | undefined;
  active: string;
  onSelect: (id: string) => void;
  canManage: boolean;
}) {
  const [editing, setEditing] = useState<ContactGroup | 'new' | null>(null);
  const [removing, setRemoving] = useState<ContactGroup | null>(null);
  const queryClient = useQueryClient();
  const remove = useDeleteContactGroup({
    mutation: {
      onSuccess: (_d, v) => {
        toast.success('گروه حذف شد.');
        if (active === v.groupId) onSelect(ALL);
        void invalidateContacts(queryClient);
      },
    },
  });

  const items: { id: string; name: string; size: number | undefined; group?: ContactGroup }[] = [
    { id: ALL, name: 'همه مخاطبان', size: total },
    ...(groups ?? []).map((g) => ({ id: g.id, name: g.name, size: g.size, group: g })),
  ];

  return (
    <>
      {/* ≥ lg: sidebar */}
      <Card className="hidden flex-col gap-1 self-start p-3 lg:sticky lg:top-20 lg:flex">
        <div className="flex items-center justify-between px-2 pt-1 pb-2">
          <h2 className="text-sm font-bold">گروه‌ها</h2>
          {canManage && (
            <Button variant="ghost" size="icon-sm" aria-label="گروه جدید" onClick={() => setEditing('new')}>
              <Plus />
            </Button>
          )}
        </div>
        {loading
          ? Array.from({ length: 5 }, (_, i) => <Skeleton key={i} className="mx-1 my-1 h-9 rounded-xl" />)
          : items.map((it) => {
              const on = it.id === active;
              return (
                <div
                  key={it.id}
                  className={cn(
                    'group/item flex items-center rounded-xl transition-colors',
                    on ? 'bg-primary text-primary-foreground shadow-primary' : 'hover:bg-muted',
                  )}
                >
                  <button
                    type="button"
                    aria-current={on ? 'true' : undefined}
                    onClick={() => onSelect(it.id)}
                    className="flex min-w-0 flex-1 items-center gap-2.5 rounded-xl px-3 py-2.5 text-start text-sm outline-none focus-visible:ring-3 focus-visible:ring-ring/40"
                  >
                    {it.id === ALL ? <BookUser className="size-4 shrink-0 opacity-80" /> : <Users className="size-4 shrink-0 opacity-60" />}
                    <span className="min-w-0 flex-1 truncate font-medium">{it.name}</span>
                    <span className={cn('text-xs tabular-nums-fa', on ? 'text-primary-foreground/80' : 'text-muted-foreground')}>{formatNumber(it.size)}</span>
                  </button>
                  {canManage && it.group && (
                    <GroupMenu
                      className={cn(
                        on
                          ? 'text-primary-foreground hover:bg-white/15'
                          : 'opacity-0 group-hover/item:opacity-100 focus-visible:opacity-100 data-[state=open]:opacity-100',
                      )}
                      onRename={() => setEditing(it.group!)}
                      onDelete={() => setRemoving(it.group!)}
                    />
                  )}
                </div>
              );
            })}
      </Card>

      {/* < lg: pills */}
      <div className="flex min-w-0 items-center gap-2 lg:hidden">
        <div className="no-scrollbar -mx-1 flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto px-1 py-0.5">
          {items.map((it) => {
            const on = it.id === active;
            return (
              <button
                key={it.id}
                type="button"
                aria-pressed={on}
                onClick={() => onSelect(it.id)}
                className={cn(
                  'inline-flex h-9 shrink-0 items-center gap-1.5 rounded-full border px-3.5 text-[0.8125rem] font-medium whitespace-nowrap outline-none focus-visible:ring-3 focus-visible:ring-ring/40',
                  on ? 'border-primary bg-primary text-primary-foreground' : 'bg-card text-muted-foreground',
                )}
              >
                {it.name}
                <span className="text-xs opacity-75 tabular-nums-fa">{formatNumber(it.size)}</span>
              </button>
            );
          })}
        </div>
        {canManage &&
          (active === ALL ? (
            <Button variant="outline" size="icon" aria-label="گروه جدید" onClick={() => setEditing('new')} className="size-9 shrink-0">
              <Plus />
            </Button>
          ) : (
            <GroupMenu
              className="size-9 shrink-0 border bg-card"
              onRename={() => setEditing(groups?.find((g) => g.id === active) ?? null)}
              onDelete={() => setRemoving(groups?.find((g) => g.id === active) ?? null)}
              onCreate={() => setEditing('new')}
            />
          ))}
      </div>

      <GroupDialog group={editing} onClose={() => setEditing(null)} onCreated={(g) => onSelect(g.id)} />
      <ConfirmDialog
        open={!!removing}
        onOpenChange={(o) => !o && setRemoving(null)}
        tone="danger"
        title={`حذف گروه «${removing?.name ?? ''}»؟`}
        description="مخاطبان این گروه در دفترچه می‌مانند."
        confirmLabel="حذف گروه"
        onConfirm={() => removing && remove.mutateAsync({ groupId: removing.id })}
      />
    </>
  );
}

function GroupMenu({ onRename, onDelete, onCreate, className }: { onRename: () => void; onDelete: () => void; onCreate?: () => void; className?: string }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon-sm" aria-label="گزینه‌های گروه" className={cn('me-1 shrink-0', className)}>
          <MoreHorizontal />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {onCreate && (
          <DropdownMenuItem onSelect={onCreate}>
            <Plus />
            گروه جدید
          </DropdownMenuItem>
        )}
        <DropdownMenuItem onSelect={onRename}>
          <Pencil />
          تغییر نام
        </DropdownMenuItem>
        <DropdownMenuItem variant="destructive" onSelect={onDelete}>
          <Trash2 />
          حذف گروه
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function GroupDialog({ group, onClose, onCreated }: { group: ContactGroup | 'new' | null; onClose: () => void; onCreated: (g: ContactGroup) => void }) {
  return (
    <Dialog open={!!group} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-sm">
        {group && <GroupForm key={group === 'new' ? 'new' : group.id} group={group} onClose={onClose} onCreated={onCreated} />}
      </DialogContent>
    </Dialog>
  );
}

function GroupForm({ group, onClose, onCreated }: { group: ContactGroup | 'new'; onClose: () => void; onCreated: (g: ContactGroup) => void }) {
  const queryClient = useQueryClient();
  const [name, setName] = useState(group === 'new' ? '' : group.name);
  const [error, setError] = useState<string | null>(null);
  const done = () => {
    void invalidateContacts(queryClient);
    onClose();
  };
  const onError = (e: unknown) => setError(errorMessage(e));
  const create = useCreateContactGroup({
    mutation: {
      meta: { inlineErrors: true },
      onSuccess: (g) => {
        toast.success('گروه ساخته شد.');
        onCreated(g);
        done();
      },
      onError,
    },
  });
  const rename = useRenameContactGroup({ mutation: { meta: { inlineErrors: true }, onSuccess: () => done(), onError } });
  const pending = create.isPending || rename.isPending;
  return (
    <form
      noValidate
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault();
        const v = name.trim();
        if (!v) return setError('نام گروه را بنویسید.');
        if (v.length > 80) return setError('نام گروه حداکثر ۸۰ نویسه است.');
        setError(null);
        if (group === 'new') create.mutate({ data: { name: v } });
        else rename.mutate({ groupId: group.id, data: { name: v } });
      }}
    >
      <DialogHeader>
        <DialogTitle>{group === 'new' ? 'گروه جدید' : 'تغییر نام گروه'}</DialogTitle>
        <DialogDescription className="sr-only">نام گروه مخاطبان</DialogDescription>
      </DialogHeader>
      <Field label="نام گروه" error={error}>
        <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={80} autoFocus placeholder="مثلاً مشتریان وفادار" />
      </Field>
      <DialogFooter>
        <Button type="button" variant="secondary" onClick={onClose}>
          انصراف
        </Button>
        <Button type="submit" loading={pending}>
          {group === 'new' ? 'ساخت گروه' : 'ذخیره'}
        </Button>
      </DialogFooter>
    </form>
  );
}
