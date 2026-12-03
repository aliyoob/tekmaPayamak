'use client';

import { useQueryClient } from '@tanstack/react-query';
import {
  Avatar,
  Badge,
  Button,
  Card,
  Checkbox,
  ConfirmDialog,
  createColumnHelper,
  DataTable,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  EmptyState,
  formatNumber,
  Input,
  JalaliDate,
  MobileText,
  PageHeader,
  toast,
  toPersianDigits,
  useCursorPagination,
  useDebouncedValue,
  type ColumnDef,
} from '@tekma/ui';
import { BellOff, BookUser, Download, FolderPlus, MoreHorizontal, Search, SlidersHorizontal, Trash2, Upload, UserPlus, X } from 'lucide-react';
import { useMemo, useState } from 'react';
import {
  exportContacts,
  useDeleteContacts,
  useListContactFields,
  useListContactGroups,
  useListContacts,
  useUpdateContact,
} from '@/api/generated/contacts/contacts';
import type { Contact, ContactGroup } from '@/api/generated/model';
import { useCan } from '@/features/auth/session';
import { datedFilename, useDownload } from '@/features/messages/download';
import { NoAccess } from '@/features/messages/no-access';
import { ContactSheet } from './contact-sheet';
import { FieldsDialog } from './fields-dialog';
import { GroupsPanel } from './groups-panel';
import { ImportDialog } from './import-dialog';
import { ALL, invalidateContacts } from './shared';

const col = createColumnHelper<Contact>();
const PAGE = 25;

/** «دفترچه تلفن»: groups, search, selection with bulk actions, add/edit sheet, fields, import and export. */
export function ContactsPage() {
  const { me, can } = useCan();
  const canManage = can('contacts.manage');
  const queryClient = useQueryClient();
  const [group, setGroup] = useState(ALL);
  const [search, setSearch] = useState('');
  const q = useDebouncedValue(search.trim(), 300);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [editing, setEditing] = useState<Contact | 'new' | null>(null);
  const [dialog, setDialog] = useState<'import' | 'fields' | 'delete' | null>(null);
  const pager = useCursorPagination();
  const dl = useDownload();

  const filterKey = `${group}|${q}`;
  const [seen, setSeen] = useState(filterKey);
  if (seen !== filterKey) {
    setSeen(filterKey);
    setSelected(new Set());
    pager.reset();
  }

  const list = useListContacts(
    { ...(q ? { q } : {}), ...(group !== ALL ? { groupId: group } : {}), limit: PAGE, cursor: pager.cursor },
    { query: { placeholderData: (prev) => prev } },
  );
  const all = useListContacts({ limit: 1 }, { query: { staleTime: 30_000 } });
  const groups = useListContactGroups();
  const fields = useListContactFields();
  const groupList = useMemo(() => groups.data?.items ?? [], [groups.data]);
  const fieldList = useMemo(() => fields.data?.items ?? [], [fields.data]);
  const groupName = useMemo(() => new Map(groupList.map((g) => [g.id, g.name])), [groupList]);
  const rows = list.data?.items;

  const remove = useDeleteContacts({
    mutation: {
      onSuccess: (r) => {
        toast.success(`${toPersianDigits(r.count)} مخاطب حذف شد.`);
        setSelected(new Set());
        void invalidateContacts(queryClient);
      },
    },
  });
  const update = useUpdateContact();
  const addToGroup = async (g: ContactGroup) => {
    const targets = (rows ?? []).filter((c) => selected.has(c.id) && !c.groupIds.includes(g.id));
    await Promise.all(targets.map((c) => update.mutateAsync({ contactId: c.id, data: { groupIds: [...c.groupIds, g.id] } })));
    toast.success(`${toPersianDigits(targets.length)} مخاطب به «${g.name}» اضافه شد.`);
    setSelected(new Set());
    void invalidateContacts(queryClient);
  };

  const columns = useMemo<ColumnDef<Contact, unknown>[]>(() => {
    const pageIds = (rows ?? []).map((c) => c.id);
    const allOn = pageIds.length > 0 && pageIds.every((id) => selected.has(id));
    const someOn = pageIds.some((id) => selected.has(id));
    const cols: ColumnDef<Contact, unknown>[] = [];
    if (canManage) {
      cols.push(
        col.display({
          id: 'select',
          header: () => (
            <Checkbox
              aria-label="انتخاب همه"
              checked={allOn ? true : someOn ? 'indeterminate' : false}
              onCheckedChange={(v) =>
                setSelected(v === true ? new Set([...selected, ...pageIds]) : new Set([...selected].filter((id) => !pageIds.includes(id))))
              }
            />
          ),
          cell: (c) => (
            <span onClick={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
              <Checkbox
                aria-label={`انتخاب ${c.row.original.name ?? c.row.original.mobile}`}
                checked={selected.has(c.row.original.id)}
                onCheckedChange={(v) => {
                  const next = new Set(selected);
                  if (v === true) next.add(c.row.original.id);
                  else next.delete(c.row.original.id);
                  setSelected(next);
                }}
              />
            </span>
          ),
          meta: { className: 'w-12', hideOnMobile: true },
        }) as ColumnDef<Contact, unknown>,
      );
    }
    cols.push(
      col.accessor('name', {
        header: 'نام',
        cell: (c) => (
          <span className="flex items-center gap-2.5 whitespace-nowrap">
            <Avatar name={c.getValue() ?? '؟'} size="sm" />
            <span className={c.getValue() ? 'font-medium' : 'text-muted-foreground'}>{c.getValue() ?? 'بی‌نام'}</span>
            {c.row.original.optedOut && (
              <Badge tone="rose" title="لغو۱۱ داده است">
                <BellOff />
                لغو۱۱
              </Badge>
            )}
          </span>
        ),
        meta: { mobileTitle: true },
      }) as ColumnDef<Contact, unknown>,
      col.accessor('mobile', { header: 'موبایل', cell: (c) => <MobileText value={c.getValue()} /> }) as ColumnDef<Contact, unknown>,
      col.accessor('groupIds', {
        header: 'گروه‌ها',
        cell: (c) => {
          const ids = c.getValue();
          if (!ids.length) return <span className="text-muted-foreground">—</span>;
          return (
            <span className="flex items-center gap-1 whitespace-nowrap">
              {ids.slice(0, 1).map((id) => (
                <Badge key={id} tone="indigo">
                  {groupName.get(id) ?? '—'}
                </Badge>
              ))}
              {ids.length > 1 && (
                <Badge tone="outline" dir="ltr">
                  +{toPersianDigits(ids.length - 1)}
                </Badge>
              )}
            </span>
          );
        },
        meta: { hideOnMobile: true },
      }) as ColumnDef<Contact, unknown>,
      ...fieldList.slice(0, 2).map(
        (f) =>
          col.display({
            id: `field-${f.key}`,
            header: f.label,
            cell: (c) => (
              <span className="whitespace-nowrap text-muted-foreground tabular-nums-fa">{toPersianDigits(c.row.original.fields[f.key] || '—')}</span>
            ),
            meta: { hideOnMobile: true },
          }) as ColumnDef<Contact, unknown>,
      ),
      col.accessor('updatedAt', {
        header: 'به‌روزرسانی',
        cell: (c) => <JalaliDate value={c.getValue()} format="relative" className="text-muted-foreground" />,
        meta: { hideOnMobile: true },
      }) as ColumnDef<Contact, unknown>,
    );
    return cols;
  }, [rows, selected, canManage, groupName, fieldList]);

  if (me && !can('contacts.read')) return <NoAccess />;
  const activeGroup = group === ALL ? null : groupList.find((g) => g.id === group);
  const total = list.data?.total;

  return (
    <>
      <PageHeader
        title="دفترچه تلفن"
        subtitle="مخاطبان، گروه‌ها و فیلدهای سفارشی"
        actions={
          <>
            {canManage && (
              <Button variant="secondary" className="max-sm:hidden" onClick={() => setDialog('import')}>
                <Upload />
                ورود از فایل
              </Button>
            )}
            <Button
              variant="secondary"
              className="max-sm:hidden"
              loading={dl.pending}
              onClick={() => void dl.run(() => exportContacts(group !== ALL ? { groupId: group } : undefined), datedFilename('contacts'))}
            >
              <Download />
              خروجی
            </Button>
            {canManage && (
              <Button onClick={() => setEditing('new')}>
                <UserPlus />
                مخاطب جدید
              </Button>
            )}
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="outline" size="icon" aria-label="گزینه‌های بیشتر" className={canManage ? 'max-sm:flex-none!' : 'max-sm:flex-none! sm:hidden'}>
                  <MoreHorizontal />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                {canManage && (
                  <DropdownMenuItem className="sm:hidden" onSelect={() => setDialog('import')}>
                    <Upload />
                    ورود از فایل
                  </DropdownMenuItem>
                )}
                <DropdownMenuItem
                  className="sm:hidden"
                  onSelect={() => void dl.run(() => exportContacts(group !== ALL ? { groupId: group } : undefined), datedFilename('contacts'))}
                >
                  <Download />
                  خروجی CSV
                </DropdownMenuItem>
                {canManage && (
                  <DropdownMenuItem onSelect={() => setDialog('fields')}>
                    <SlidersHorizontal />
                    فیلدهای سفارشی
                  </DropdownMenuItem>
                )}
              </DropdownMenuContent>
            </DropdownMenu>
          </>
        }
      />

      <div className="grid items-start gap-4 sm:gap-6 lg:grid-cols-[15rem_minmax(0,1fr)] xl:grid-cols-[17rem_minmax(0,1fr)]">
        <GroupsPanel groups={groups.data?.items} loading={groups.isPending} total={all.data?.total} active={group} onSelect={setGroup} canManage={canManage} />

        <Card className="flex min-w-0 flex-col gap-4 p-4 sm:p-6">
          {selected.size > 0 ? (
            <div className="flex h-11 animate-fade-up items-center gap-2 rounded-xl bg-primary-soft px-2 ps-3 text-sm">
              <span className="font-bold text-primary tabular-nums-fa">{toPersianDigits(selected.size)} انتخاب شد</span>
              <span className="ms-auto flex items-center gap-1.5">
                {groupList.length > 0 && (
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button variant="ghost" size="sm" loading={update.isPending}>
                        <FolderPlus />
                        <span className="max-sm:sr-only">افزودن به گروه</span>
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                      <DropdownMenuLabel>افزودن به</DropdownMenuLabel>
                      <DropdownMenuSeparator />
                      {groupList.map((g) => (
                        <DropdownMenuItem key={g.id} onSelect={() => void addToGroup(g)}>
                          {g.name}
                        </DropdownMenuItem>
                      ))}
                    </DropdownMenuContent>
                  </DropdownMenu>
                )}
                <Button variant="destructive-soft" size="sm" onClick={() => setDialog('delete')}>
                  <Trash2 />
                  <span className="max-sm:sr-only">حذف</span>
                </Button>
                <Button variant="ghost" size="icon-sm" aria-label="لغو انتخاب" onClick={() => setSelected(new Set())}>
                  <X />
                </Button>
              </span>
            </div>
          ) : (
            <div className="flex flex-col gap-3 sm:flex-row sm:items-center">
              <Input
                start={<Search />}
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="جست‌وجوی نام یا شماره"
                aria-label="جست‌وجوی مخاطب"
                wrapperClassName="sm:max-w-sm sm:flex-1"
              />
              <span className="text-sm text-muted-foreground sm:ms-auto">
                {activeGroup ? `${activeGroup.name} · ` : ''}
                <span className="font-bold text-foreground tabular-nums-fa">{formatNumber(total)}</span> مخاطب
              </span>
            </div>
          )}

          <DataTable
            columns={columns}
            data={rows}
            loading={list.isPending}
            fetching={list.isFetching && list.isPlaceholderData}
            getRowId={(c) => c.id}
            onRowClick={(c) => setEditing(c)}
            caption="مخاطبان"
            pagination={{ ...pager, nextCursor: list.data?.nextCursor }}
            empty={
              <EmptyState
                size="compact"
                icon={<BookUser />}
                title={q ? 'مخاطبی پیدا نشد' : activeGroup ? 'این گروه خالی است' : 'دفترچه تلفن خالی است'}
                action={
                  canManage && !q ? (
                    <div className="flex flex-wrap justify-center gap-2">
                      <Button size="sm" onClick={() => setEditing('new')}>
                        <UserPlus />
                        مخاطب جدید
                      </Button>
                      <Button size="sm" variant="secondary" onClick={() => setDialog('import')}>
                        <Upload />
                        ورود از فایل
                      </Button>
                    </div>
                  ) : undefined
                }
              />
            }
          />
        </Card>
      </div>

      <ContactSheet
        contact={editing}
        onClose={() => setEditing(null)}
        fields={fieldList}
        groups={groupList}
        defaultGroupId={group !== ALL ? group : undefined}
        canManage={canManage}
      />
      <ImportDialog open={dialog === 'import'} onOpenChange={(o) => setDialog(o ? 'import' : null)} groups={groupList} defaultGroupId={group} />
      <FieldsDialog open={dialog === 'fields'} onOpenChange={(o) => setDialog(o ? 'fields' : null)} fields={fieldList} />
      <ConfirmDialog
        open={dialog === 'delete'}
        onOpenChange={(o) => setDialog(o ? 'delete' : null)}
        tone="danger"
        title={`حذف ${toPersianDigits(selected.size)} مخاطب؟`}
        description="از دفترچه و همه گروه‌ها حذف می‌شوند."
        confirmLabel="حذف"
        onConfirm={() => remove.mutateAsync({ data: { ids: [...selected] } })}
      />
    </>
  );
}
