'use client';

import { useMutation } from '@tanstack/react-query';
import { DownloadIcon, PaperclipIcon, XIcon } from 'lucide-react';
import { useRef, useState } from 'react';
import { toast } from 'sonner';
import { downloadSupportAttachment, uploadSupportAttachment } from '@/api/support/tickets/tickets';
import type { StoredFile } from '@/api/support/model';
import { FileTypeIcon, FileViewerDialog } from '@/components/common/file-viewer';
import { Button } from '@/components/ui/button';
import { Spinner } from '@/components/ui/spinner';
import { saveBlob } from '@/lib/download';
import { errorMessage } from '@/lib/errors';
import { formatBytes, toPersianDigits } from '@/lib/format';
import { cn } from '@/lib/utils';

export const ATTACHMENT_TYPES = ['image/jpeg', 'image/png', 'application/pdf'];
export const MAX_ATTACHMENT_BYTES = 10 * 1024 * 1024;
export const MAX_ATTACHMENTS = 5;

const loadAttachment = (f: { id: string }, signal?: AbortSignal) => downloadSupportAttachment(f.id, { signal });

/** A ticket message's files: open in the inline viewer, or download. */
export function AttachmentList({ files, className }: { files: StoredFile[]; className?: string }) {
  const [viewing, setViewing] = useState<StoredFile | null>(null);
  const download = useMutation({
    mutationFn: (f: StoredFile) => downloadSupportAttachment(f.id),
    onSuccess: (blob, f) => saveBlob(blob, f.fileName),
    onError: (e) => toast.error(errorMessage(e)),
    meta: { inlineErrors: true },
  });
  if (files.length === 0) return null;
  return (
    <>
      <ul className={cn('flex flex-wrap gap-2', className)} aria-label="پیوست‌ها">
        {files.map((f) => (
          <li key={f.id} className="flex items-center rounded-lg border bg-background/70">
            <Button type="button" variant="ghost" size="sm" className="max-w-60 gap-1.5" onClick={() => setViewing(f)} aria-label={`مشاهده ${f.fileName}`}>
              <FileTypeIcon contentType={f.contentType} />
              <span dir="auto" className="truncate">
                {f.fileName}
              </span>
              <span className="text-xs text-muted-foreground">{formatBytes(f.size)}</span>
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label={`دریافت ${f.fileName}`}
              disabled={download.isPending && download.variables?.id === f.id}
              onClick={() => download.mutate(f)}
            >
              {download.isPending && download.variables?.id === f.id ? <Spinner /> : <DownloadIcon />}
            </Button>
          </li>
        ))}
      </ul>
      <FileViewerDialog
        file={viewing}
        open={!!viewing}
        onOpenChange={(o) => !o && setViewing(null)}
        load={loadAttachment}
        queryKey="support-attachment"
        downloadable
      />
    </>
  );
}

export interface PendingAttachment {
  key: string;
  file: File;
  status: 'uploading' | 'done' | 'error';
  stored?: StoredFile;
  error?: string;
}

/** Client-side check before uploading (the server checks again by content). */
export function attachmentProblem(file: File): string | null {
  if (!ATTACHMENT_TYPES.includes(file.type)) return 'فقط فایل JPEG، PNG یا PDF پذیرفته می‌شود.';
  if (file.size > MAX_ATTACHMENT_BYTES) return 'حجم فایل بیش از ۱۰ مگابایت است.';
  return null;
}

/**
 * Uploads each chosen file at once (uploadSupportAttachment) and keeps the
 * stored ids for the reply. Removing a chip only drops it from the reply;
 * the server deletes unattached uploads after 24 hours.
 */
export function useAttachmentUploads() {
  const [items, setItems] = useState<PendingAttachment[]>([]);
  const seq = useRef(0);

  const add = (files: File[]) => {
    const room = MAX_ATTACHMENTS - items.length;
    if (files.length > room) toast.error(`حداکثر ${toPersianDigits(MAX_ATTACHMENTS)} پیوست برای هر پاسخ مجاز است.`);
    for (const file of files.slice(0, Math.max(room, 0))) {
      const key = `a${seq.current++}`;
      const problem = attachmentProblem(file);
      if (problem) {
        setItems((prev) => [...prev, { key, file, status: 'error', error: problem }]);
        continue;
      }
      setItems((prev) => [...prev, { key, file, status: 'uploading' }]);
      uploadSupportAttachment({ file }).then(
        (stored) => setItems((prev) => prev.map((i) => (i.key === key ? { ...i, status: 'done', stored } : i))),
        (e: unknown) => setItems((prev) => prev.map((i) => (i.key === key ? { ...i, status: 'error', error: errorMessage(e) } : i))),
      );
    }
  };

  return {
    items,
    add,
    remove: (key: string) => setItems((prev) => prev.filter((i) => i.key !== key)),
    clear: () => setItems([]),
    uploading: items.some((i) => i.status === 'uploading'),
    ids: items.flatMap((i) => (i.status === 'done' && i.stored ? [i.stored.id] : [])),
  };
}

export function AttachmentPicker({ uploads, disabled }: { uploads: ReturnType<typeof useAttachmentUploads>; disabled?: boolean }) {
  const inputRef = useRef<HTMLInputElement>(null);
  const full = uploads.items.length >= MAX_ATTACHMENTS;
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <input
          ref={inputRef}
          type="file"
          multiple
          accept={ATTACHMENT_TYPES.join(',')}
          className="sr-only"
          aria-label="افزودن پیوست"
          disabled={disabled || full}
          onChange={(e) => {
            uploads.add(Array.from(e.target.files ?? []));
            e.target.value = '';
          }}
        />
        <Button type="button" variant="outline" size="sm" disabled={disabled || full} onClick={() => inputRef.current?.click()} tabIndex={-1} aria-hidden>
          <PaperclipIcon /> افزودن پیوست
        </Button>
        <span className="text-xs text-muted-foreground">JPEG، PNG یا PDF تا ۱۰ مگابایت؛ حداکثر {toPersianDigits(MAX_ATTACHMENTS)} فایل</span>
      </div>
      {uploads.items.length > 0 && (
        <ul className="flex flex-wrap gap-2" aria-label="پیوست‌های پاسخ" aria-live="polite">
          {uploads.items.map((i) => (
            <li
              key={i.key}
              className={cn(
                'flex max-w-full items-center gap-1.5 rounded-lg border px-2 py-1 text-sm',
                i.status === 'error' && 'border-destructive/50 bg-destructive/5 text-destructive',
              )}
            >
              {i.status === 'uploading' ? <Spinner className="size-3.5" /> : <FileTypeIcon contentType={i.file.type} className="size-3.5" />}
              <span dir="auto" className="max-w-48 truncate">
                {i.file.name}
              </span>
              {i.status === 'error' ? (
                <span className="text-xs">{i.error}</span>
              ) : (
                <span className="text-xs text-muted-foreground">{i.status === 'uploading' ? 'در حال بارگذاری…' : formatBytes(i.file.size)}</span>
              )}
              <Button type="button" variant="ghost" size="icon-xs" aria-label={`حذف ${i.file.name}`} onClick={() => uploads.remove(i.key)} disabled={disabled}>
                <XIcon />
              </Button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
