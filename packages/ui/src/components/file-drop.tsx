'use client';

import { FileIcon, UploadCloud, XIcon } from 'lucide-react';
import { useId, useRef, useState, type ReactNode } from 'react';
import { cn } from '../lib/cn';
import { formatBytes } from '../lib/format';

export interface FileDropProps {
  /** `accept` of the file input, e.g. "image/jpeg,image/png,application/pdf" or ".csv,.xlsx". */
  accept?: string;
  /** Bytes; larger files are refused with `onError`. */
  maxSize?: number;
  multiple?: boolean;
  disabled?: boolean;
  /** Valid files chosen or dropped. */
  onFiles: (files: File[]) => void;
  /** A Persian message for a refused file (type or size). */
  onError?: (message: string) => void;
  /** Main line, default «فایل را اینجا رها کنید یا انتخاب کنید». */
  title?: ReactNode;
  /** Short hint, e.g. «JPG، PNG یا PDF تا ۱۰ مگابایت». */
  hint?: ReactNode;
  /** Already chosen files to list with a remove button. */
  files?: File[];
  onRemove?: (index: number) => void;
  className?: string;
}

function accepts(file: File, accept: string | undefined): boolean {
  if (!accept) return true;
  const name = file.name.toLowerCase();
  return accept
    .split(',')
    .map((a) => a.trim().toLowerCase())
    .some((a) => (a.startsWith('.') ? name.endsWith(a) : a.endsWith('/*') ? file.type.startsWith(a.slice(0, -1)) : file.type === a));
}

/** Drag-and-drop zone with a click-to-choose fallback (keyboard: Enter/Space). */
export function FileDrop({ accept, maxSize, multiple = false, disabled = false, onFiles, onError, title, hint, files, onRemove, className }: FileDropProps) {
  const input = useRef<HTMLInputElement>(null);
  const id = useId();
  const [over, setOver] = useState(false);

  const take = (list: FileList | null) => {
    if (!list || disabled) return;
    const chosen = Array.from(list).slice(0, multiple ? undefined : 1);
    const ok: File[] = [];
    for (const f of chosen) {
      if (!accepts(f, accept)) onError?.(`نوع فایل «${f.name}» پذیرفته نیست.`);
      else if (maxSize && f.size > maxSize) onError?.(`حجم «${f.name}» بیش از ${formatBytes(maxSize)} است.`);
      else ok.push(f);
    }
    if (ok.length) onFiles(ok);
  };

  return (
    <div className={cn('flex flex-col gap-3', className)}>
      <label
        htmlFor={id}
        onDragOver={(e) => {
          e.preventDefault();
          if (!disabled) setOver(true);
        }}
        onDragLeave={() => setOver(false)}
        onDrop={(e) => {
          e.preventDefault();
          setOver(false);
          take(e.dataTransfer.files);
        }}
        className={cn(
          'group/drop flex cursor-pointer flex-col items-center justify-center gap-3 rounded-2xl border-2 border-dashed px-6 py-8 text-center transition-colors',
          'has-focus-visible:border-ring has-focus-visible:ring-3 has-focus-visible:ring-ring/25',
          over
            ? 'border-primary bg-primary-soft/60'
            : 'border-input bg-muted/30 hover:border-[color-mix(in_oklch,var(--input),var(--primary)_40%)] hover:bg-primary-soft/30',
          disabled && 'pointer-events-none opacity-60',
        )}
      >
        <span className={cn('grid size-12 place-items-center rounded-2xl bg-card text-primary shadow-card transition-transform', over && 'scale-110')}>
          <UploadCloud className="size-6" />
        </span>
        <span className="text-sm font-medium">
          {title ?? (
            <>
              فایل را اینجا رها کنید یا <span className="text-primary">انتخاب کنید</span>
            </>
          )}
        </span>
        {hint && <span className="text-xs text-muted-foreground">{hint}</span>}
        <input
          ref={input}
          id={id}
          type="file"
          accept={accept}
          multiple={multiple}
          disabled={disabled}
          className="sr-only"
          onChange={(e) => {
            take(e.target.files);
            e.target.value = '';
          }}
        />
      </label>
      {files && files.length > 0 && (
        <ul className="flex flex-col gap-2">
          {files.map((f, i) => (
            <li key={`${f.name}-${i}`} className="flex items-center gap-3 rounded-xl border bg-card px-3 py-2.5 text-sm shadow-card">
              <FileIcon className="size-4 shrink-0 text-muted-foreground" />
              <span className="min-w-0 flex-1 truncate" dir="auto">
                {f.name}
              </span>
              <span className="text-xs text-muted-foreground">{formatBytes(f.size)}</span>
              {onRemove && (
                <button
                  type="button"
                  onClick={() => onRemove(i)}
                  aria-label={`حذف ${f.name}`}
                  className="grid size-7 place-items-center rounded-lg text-muted-foreground outline-none hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40"
                >
                  <XIcon className="size-4" />
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
