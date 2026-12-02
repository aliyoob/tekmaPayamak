'use client';

import { useQueryClient } from '@tanstack/react-query';
import {
  Button,
  Checkbox,
  cn,
  EmptyState,
  Field,
  FileDrop,
  formatJalaliDay,
  formatNumber,
  formatTime,
  IconTile,
  Input,
  SegmentedControl,
  Skeleton,
  Spinner,
  Textarea,
  toast,
  toJalali,
  toPersianDigits,
  type SegmentOption,
} from '@tekma/ui';
import { normalizeMobile } from '@tekma/ui/format';
import { ArrowLeftRight, CircleAlert, CircleCheck, Copy, Eraser, FileSpreadsheet, Hash, Plus, RefreshCw, Trash2, Users } from 'lucide-react';
import Link from 'next/link';
import { useState, type ClipboardEvent } from 'react';
import { isApiError } from '@/api/fetcher';
import { createContactGroup, deleteContactGroup, getListContactGroupsQueryKey, importContacts } from '@/api/generated/contacts/contacts';
import type { ContactGroup, ContactImportResult } from '@/api/generated/model';
import { errorMessage } from '@/lib/errors';
import { filledRows, newRow, type AudienceMode, type FileGroup, type P2pRow, type SendDraft } from './draft';
import { formatRecipientList, parseP2pRows, type ParsedRecipients } from './recipients';
import { smsInfo } from './sms';

type Update = (patch: Partial<SendDraft>) => void;

export function AudienceStep({
  draft,
  update,
  parsed,
  groups,
  groupsLoading,
  canImport,
}: {
  draft: SendDraft;
  update: Update;
  parsed: ParsedRecipients | null;
  groups: ContactGroup[] | undefined;
  groupsLoading: boolean;
  canImport: boolean;
}) {
  const modes: SegmentOption<AudienceMode>[] = [
    { value: 'numbers', label: 'شماره‌ها', icon: <Hash /> },
    { value: 'groups', label: 'گروه‌ها', icon: <Users /> },
    ...(canImport ? [{ value: 'file' as const, label: 'فایل', icon: <FileSpreadsheet /> }] : []),
    { value: 'p2p', label: 'نظیربه‌نظیر', icon: <ArrowLeftRight /> },
  ];
  return (
    <div className="flex flex-col gap-5">
      <SegmentedControl
        aria-label="نوع گیرندگان"
        value={draft.mode}
        onValueChange={(mode) => update({ mode })}
        options={modes}
        fullWidth
        className="sm:w-fit"
      />
      {draft.mode === 'numbers' && <NumbersEditor text={draft.numbersText} parsed={parsed} onChange={(numbersText) => update({ numbersText })} />}
      {draft.mode === 'groups' && (
        <GroupsPicker groups={groups} loading={groupsLoading} selected={draft.groupIds} onChange={(groupIds) => update({ groupIds })} />
      )}
      {draft.mode === 'file' && <FileAudience fileGroup={draft.fileGroup} onChange={(fileGroup) => update({ fileGroup })} />}
      {draft.mode === 'p2p' && <P2pEditor rows={draft.p2p} onChange={(p2p) => update({ p2p })} />}
    </div>
  );
}

// ------------------------------------------------------------------ numbers

function NumbersEditor({ text, parsed, onChange }: { text: string; parsed: ParsedRecipients | null; onChange: (t: string) => void }) {
  const p = parsed ?? { valid: [], invalid: [], duplicates: 0, total: 0 };
  const messy = p.invalid.length > 0 || p.duplicates > 0;
  return (
    <div className="flex flex-col gap-3">
      <Field label="شماره موبایل گیرندگان" description="هر خط یک شماره؛ کاما و فاصله هم پذیرفته است.">
        <Textarea
          dir="ltr"
          rows={7}
          value={text}
          onChange={(e) => onChange(e.target.value)}
          placeholder={'09121234567\n09351234567'}
          spellCheck={false}
          className="min-h-44 font-mono text-[0.8125rem] tracking-wide"
        />
      </Field>
      <div className="flex flex-wrap items-center gap-2" aria-live="polite">
        <CountChip tone="green" icon={<CircleCheck />} value={p.valid.length} label="معتبر" />
        {p.invalid.length > 0 && <CountChip tone="rose" icon={<CircleAlert />} value={p.invalid.length} label="نامعتبر" />}
        {p.duplicates > 0 && <CountChip tone="amber" icon={<Copy />} value={p.duplicates} label="تکراری" />}
        {messy && (
          <Button type="button" variant="ghost" size="sm" className="ms-auto" onClick={() => onChange(formatRecipientList(p.valid))}>
            <Eraser />
            پاک‌سازی فهرست
          </Button>
        )}
      </div>
      {p.invalid.length > 0 && (
        <ul className="flex flex-wrap gap-1.5" aria-label="شماره‌های نامعتبر">
          {p.invalid.slice(0, 8).map((t, i) => (
            <li key={`${t}-${i}`} dir="ltr" className="rounded-lg bg-tone-rose-soft px-2 py-0.5 font-mono text-xs text-tone-rose line-through decoration-1">
              {t.length > 18 ? `${t.slice(0, 18)}…` : t}
            </li>
          ))}
          {p.invalid.length > 8 && <li className="px-1 text-xs text-muted-foreground">و {toPersianDigits(p.invalid.length - 8)} مورد دیگر</li>}
        </ul>
      )}
    </div>
  );
}

function CountChip({ tone, icon, value, label }: { tone: 'green' | 'rose' | 'amber'; icon: React.ReactNode; value: number; label: string }) {
  const cls = { green: 'bg-tone-green-soft text-tone-green', rose: 'bg-tone-rose-soft text-tone-rose', amber: 'bg-tone-amber-soft text-tone-amber' }[tone];
  return (
    <span className={cn('inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-xs font-medium [&_svg]:size-3.5', cls)}>
      {icon}
      <span className="font-bold tabular-nums-fa">{formatNumber(value)}</span>
      {label}
    </span>
  );
}

// ------------------------------------------------------------------- groups

function GroupsPicker({
  groups,
  loading,
  selected,
  onChange,
}: {
  groups: ContactGroup[] | undefined;
  loading: boolean;
  selected: string[];
  onChange: (ids: string[]) => void;
}) {
  if (loading) {
    return (
      <div className="grid gap-3 sm:grid-cols-2">
        {Array.from({ length: 4 }, (_, i) => (
          <Skeleton key={i} className="h-[4.25rem] rounded-2xl" />
        ))}
      </div>
    );
  }
  if (!groups?.length) {
    return (
      <EmptyState
        size="compact"
        icon={<Users />}
        title="هنوز گروهی نساخته‌اید"
        action={
          <Button asChild variant="secondary" size="sm">
            <Link href="/contacts">دفترچه تلفن</Link>
          </Button>
        }
      />
    );
  }
  const toggle = (id: string, on: boolean) => onChange(on ? [...selected, id] : selected.filter((x) => x !== id));
  return (
    <fieldset className="flex flex-col gap-3">
      <legend className="sr-only">گروه‌های مخاطبان</legend>
      <div className="grid gap-3 sm:grid-cols-2">
        {groups.map((g) => {
          const on = selected.includes(g.id);
          return (
            <label
              key={g.id}
              className={cn(
                'flex cursor-pointer items-center gap-3 rounded-2xl border bg-card p-3.5 shadow-card transition-[border-color,background-color,box-shadow]',
                'hover:border-[color-mix(in_oklch,var(--border),var(--primary)_35%)] has-focus-visible:ring-3 has-focus-visible:ring-ring/30',
                on && 'border-primary bg-primary-soft/40 ring-1 ring-primary',
              )}
            >
              <IconTile tone={on ? 'indigo' : 'slate'} size="sm">
                <Users />
              </IconTile>
              <span className="min-w-0 flex-1">
                <span className="block truncate text-sm font-medium">{g.name}</span>
                <span className="text-xs text-muted-foreground tabular-nums-fa">{formatNumber(g.size)} مخاطب</span>
              </span>
              <Checkbox checked={on} onCheckedChange={(v) => toggle(g.id, v === true)} aria-label={g.name} />
            </label>
          );
        })}
      </div>
      {selected.length > 1 && <p className="text-xs text-muted-foreground">مخاطبِ مشترک بین گروه‌ها یک بار پیام می‌گیرد.</p>}
    </fieldset>
  );
}

// --------------------------------------------------------------------- file

function FileAudience({ fileGroup, onChange }: { fileGroup: FileGroup | null; onChange: (g: FileGroup | null) => void }) {
  const queryClient = useQueryClient();
  const [pending, setPending] = useState(false);
  const [report, setReport] = useState<ContactImportResult | null>(null);
  const [error, setError] = useState<string | null>(null);

  const upload = async (file: File) => {
    setPending(true);
    setError(null);
    const base = file.name.replace(/\.[^.]+$/, '').slice(0, 50);
    const stamp = `${formatJalaliDay(toJalali(new Date()), { year: false })} ${formatTime(new Date())}`;
    let group: ContactGroup | null = null;
    try {
      try {
        group = await createContactGroup({ name: `${base} · ${stamp}` });
      } catch (e) {
        if (!isApiError(e) || e.code !== 'group_exists') throw e;
        group = await createContactGroup({ name: `${base} · ${stamp} · ${Math.floor(Math.random() * 900 + 100)}` });
      }
      const result = await importContacts({ file, groupId: group.id });
      const size = result.created + result.updated;
      if (size === 0) {
        await deleteContactGroup(group.id).catch(() => undefined);
        setError('شماره معتبری در فایل پیدا نشد.');
        setReport(result);
        return;
      }
      setReport(result);
      onChange({ id: group.id, name: group.name, size, fileName: file.name });
      void queryClient.invalidateQueries({ queryKey: getListContactGroupsQueryKey() });
    } catch (e) {
      if (group) await deleteContactGroup(group.id).catch(() => undefined);
      setError(errorMessage(e));
    } finally {
      setPending(false);
    }
  };

  if (fileGroup) {
    return (
      <div className="flex flex-col gap-3">
        <div className="flex items-center gap-3 rounded-2xl border bg-tone-green-soft/50 p-4">
          <IconTile tone="green">
            <FileSpreadsheet />
          </IconTile>
          <div className="min-w-0 flex-1">
            <p dir="auto" className="truncate text-sm font-bold">
              {fileGroup.fileName}
            </p>
            <p className="text-xs text-muted-foreground tabular-nums-fa">
              {formatNumber(fileGroup.size)} مخاطب در گروه «{fileGroup.name}»
            </p>
          </div>
          <Button
            variant="ghost"
            size="sm"
            onClick={() => {
              onChange(null);
              setReport(null);
            }}
          >
            <RefreshCw />
            فایل دیگر
          </Button>
        </div>
        {report && <ImportReport report={report} />}
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-3">
      {pending ? (
        <div
          className="flex flex-col items-center justify-center gap-3 rounded-2xl border-2 border-dashed border-primary/40 bg-primary-soft/30 px-6 py-10 text-sm"
          aria-live="polite"
        >
          <Spinner className="size-6 text-primary" />
          در حال خواندن فایل…
        </div>
      ) : (
        <FileDrop
          accept=".csv,.xlsx,.txt"
          maxSize={10 * 1024 * 1024}
          onFiles={(files) => files[0] && void upload(files[0])}
          onError={(m) => toast.error(m)}
          hint="CSV یا Excel تا ۱۰ مگابایت · ستون «موبایل» لازم است"
        />
      )}
      {error && <p className="text-[0.8125rem] text-destructive">{error}</p>}
      {report && !fileGroup && <ImportReport report={report} />}
      <p className="text-xs text-muted-foreground">مخاطبان فایل در دفترچه تلفن و یک گروه تازه ذخیره می‌شوند؛ ستون «نام» و فیلدهای سفارشی اختیاری‌اند.</p>
    </div>
  );
}

const IMPORT_REASON: Record<string, string> = { invalid_mobile: 'نامعتبر', landline: 'تلفن ثابت', foreign: 'خارجی', empty: 'خالی' };

export function ImportReport({ report }: { report: ContactImportResult }) {
  const stats = [
    { label: 'ردیف', value: report.rows, cls: 'text-foreground' },
    { label: 'جدید', value: report.created, cls: 'text-tone-green' },
    { label: 'به‌روز', value: report.updated, cls: 'text-tone-sky' },
    { label: 'تکراری', value: report.duplicates, cls: 'text-tone-amber' },
    { label: 'نامعتبر', value: report.invalid, cls: 'text-tone-rose' },
  ];
  return (
    <div className="flex flex-col gap-3 rounded-2xl border p-4">
      <dl className="grid grid-cols-5 gap-2 text-center">
        {stats.map((s) => (
          <div key={s.label} className="flex flex-col gap-0.5">
            <dd className={cn('text-lg font-black tabular-nums-fa', s.cls)}>{formatNumber(s.value)}</dd>
            <dt className="text-[0.6875rem] text-muted-foreground">{s.label}</dt>
          </div>
        ))}
      </dl>
      {report.issues.length > 0 && (
        <ul className="flex flex-col divide-y rounded-xl border text-xs">
          {report.issues.slice(0, 5).map((i) => (
            <li key={i.row} className="flex items-center justify-between gap-3 px-3 py-2">
              <span className="text-muted-foreground">ردیف {toPersianDigits(i.row)}</span>
              <span dir="ltr" className="min-w-0 flex-1 truncate font-mono">
                {i.value || '—'}
              </span>
              <span className="text-tone-rose">{IMPORT_REASON[i.reason] ?? i.reason}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

// ---------------------------------------------------------------------- p2p

function P2pEditor({ rows, onChange }: { rows: P2pRow[]; onChange: (rows: P2pRow[]) => void }) {
  const set = (id: string, patch: Partial<P2pRow>) => onChange(rows.map((r) => (r.id === id ? { ...r, ...patch } : r)));
  const onPaste = (e: ClipboardEvent<HTMLElement>, index: number) => {
    const text = e.clipboardData.getData('text');
    if (!/[\t\n]/.test(text)) return;
    const pasted = parseP2pRows(text);
    if (!pasted.length) return;
    e.preventDefault();
    const fresh = pasted.map((p) => newRow(p.recipient, p.body));
    const before = rows.slice(0, index).filter((r) => r.recipient || r.body);
    const after = rows.slice(index + 1).filter((r) => r.recipient || r.body);
    onChange([...before, ...fresh, ...after]);
    toast.success(`${toPersianDigits(fresh.length)} ردیف اضافه شد.`);
  };
  const filled = filledRows(rows).length;
  return (
    <div className="flex flex-col gap-3">
      <p className="text-xs text-muted-foreground">دو ستون «موبایل» و «متن» را از Excel کپی و در یکی از خانه‌ها جای‌گذاری کنید.</p>
      <ol className="flex flex-col gap-2.5">
        {rows.map((r, i) => {
          const bad = !!r.recipient.trim() && !normalizeMobile(r.recipient);
          const info = smsInfo(r.body);
          return (
            <li key={r.id} className="grid grid-cols-[auto_1fr_auto] items-start gap-2 rounded-2xl border bg-muted/30 p-2.5 sm:grid-cols-[auto_11rem_1fr_auto]">
              <span className="mt-2.5 w-6 text-center text-xs text-muted-foreground tabular-nums-fa">{toPersianDigits(i + 1)}</span>
              <Input
                dir="ltr"
                inputMode="tel"
                aria-label={`موبایل ردیف ${i + 1}`}
                aria-invalid={bad || undefined}
                placeholder="0912…"
                value={r.recipient}
                onChange={(e) => set(r.id, { recipient: e.target.value })}
                onPaste={(e) => onPaste(e, i)}
                className="h-10 font-mono text-[0.8125rem]"
              />
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label={`حذف ردیف ${i + 1}`}
                className="mt-1 sm:order-last"
                disabled={rows.length === 1}
                onClick={() => onChange(rows.filter((x) => x.id !== r.id))}
              >
                <Trash2 />
              </Button>
              <div className="col-span-3 flex flex-col gap-1 sm:col-span-1">
                <Textarea
                  rows={1}
                  aria-label={`متن ردیف ${i + 1}`}
                  placeholder="متن پیام این گیرنده"
                  value={r.body}
                  onChange={(e) => set(r.id, { body: e.target.value })}
                  onPaste={(e) => onPaste(e, i)}
                  className="min-h-10 py-2 leading-6"
                />
                {r.body && (
                  <span className={cn('text-[0.6875rem] tabular-nums-fa', info.tooLong ? 'text-destructive' : 'text-muted-foreground')}>
                    {toPersianDigits(info.characters)} کاراکتر · {toPersianDigits(info.parts)} بخش
                  </span>
                )}
              </div>
            </li>
          );
        })}
      </ol>
      <div className="flex items-center justify-between gap-3">
        <Button type="button" variant="soft" size="sm" onClick={() => onChange([...rows, newRow()])} disabled={rows.length >= 5000}>
          <Plus />
          افزودن ردیف
        </Button>
        <span className="text-xs text-muted-foreground tabular-nums-fa">{formatNumber(filled)} گیرنده</span>
      </div>
    </div>
  );
}
