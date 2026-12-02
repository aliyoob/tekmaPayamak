'use client';

import { cn, formatBytes, Spinner, toast } from '@tekma/ui';
import { CircleAlert, FileImage, FileText, X } from 'lucide-react';
import { useState } from 'react';
import { downloadTicketAttachment, uploadTicketAttachment } from '@/api/generated/support/support';
import type { StoredFile } from '@/api/generated/model';
import { saveBlob } from '@/features/messages/download';
import { errorMessage } from '@/lib/errors';

export const ATTACH_ACCEPT = 'image/jpeg,image/png,application/pdf,.jpg,.jpeg,.png,.pdf';
export const ATTACH_MAX = 10 * 1024 * 1024;
export const ATTACH_LIMIT = 5;

interface Pending {
  key: number;
  file: File;
  stored?: StoredFile;
  error?: string;
}

let seq = 0;

/** Uploads files as soon as they are chosen (attach within 24h) and tracks their ids. */
export function useAttachments() {
  const [items, setItems] = useState<Pending[]>([]);
  const add = (files: File[]) => {
    const room = ATTACH_LIMIT - items.length;
    if (room <= 0) return toast.error('حداکثر ۵ پیوست.');
    for (const file of files.slice(0, room)) {
      const key = ++seq;
      setItems((xs) => [...xs, { key, file }]);
      uploadTicketAttachment({ file }).then(
        (stored) => setItems((xs) => xs.map((x) => (x.key === key ? { ...x, stored } : x))),
        (e) => setItems((xs) => xs.map((x) => (x.key === key ? { ...x, error: errorMessage(e) } : x))),
      );
    }
  };
  return {
    items,
    add,
    remove: (key: number) => setItems((xs) => xs.filter((x) => x.key !== key)),
    reset: () => setItems([]),
    ids: items.flatMap((x) => (x.stored ? [x.stored.id] : [])),
    uploading: items.some((x) => !x.stored && !x.error),
  };
}

const iconOf = (type: string) => (type.startsWith('image/') ? <FileImage /> : <FileText />);

/** Chips of files being attached (spinner while uploading, error state, remove). */
export function PendingChips({ items, onRemove }: { items: Pending[]; onRemove: (key: number) => void }) {
  if (!items.length) return null;
  return (
    <ul className="flex flex-wrap gap-2">
      {items.map((x) => (
        <li
          key={x.key}
          title={x.error}
          className={cn(
            'inline-flex h-9 max-w-60 items-center gap-2 rounded-xl border bg-card ps-2.5 pe-1 text-xs shadow-card [&_svg]:size-4',
            x.error && 'border-destructive/40 bg-tone-rose-soft text-tone-rose',
          )}
        >
          {x.error ? <CircleAlert /> : x.stored ? <span className="text-primary">{iconOf(x.file.type)}</span> : <Spinner className="size-4" />}
          <span dir="auto" className="min-w-0 truncate">
            {x.file.name}
          </span>
          <span className="shrink-0 text-muted-foreground">{formatBytes(x.file.size)}</span>
          <button
            type="button"
            aria-label={`حذف ${x.file.name}`}
            onClick={() => onRemove(x.key)}
            className="grid size-7 shrink-0 place-items-center rounded-lg text-muted-foreground outline-none hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40"
          >
            <X />
          </button>
        </li>
      ))}
    </ul>
  );
}

/** A stored attachment in the conversation; click downloads it through the fetch layer. */
export function AttachmentChip({ file, inverted }: { file: StoredFile; inverted?: boolean }) {
  const [pending, setPending] = useState(false);
  return (
    <button
      type="button"
      disabled={pending}
      onClick={async () => {
        setPending(true);
        try {
          saveBlob(await downloadTicketAttachment(file.id), file.fileName);
        } catch (e) {
          toast.error(errorMessage(e));
        } finally {
          setPending(false);
        }
      }}
      className={cn(
        'inline-flex h-9 max-w-64 items-center gap-2 rounded-xl px-2.5 text-xs transition-colors outline-none focus-visible:ring-2 [&_svg]:size-4',
        inverted ? 'bg-white/15 text-primary-foreground hover:bg-white/25 focus-visible:ring-white/50' : 'bg-muted hover:bg-accent focus-visible:ring-ring/40',
      )}
    >
      {pending ? <Spinner className="size-4" /> : iconOf(file.contentType)}
      <span dir="auto" className="min-w-0 truncate font-medium">
        {file.fileName}
      </span>
      <span className="shrink-0 opacity-70">{formatBytes(file.size)}</span>
    </button>
  );
}
