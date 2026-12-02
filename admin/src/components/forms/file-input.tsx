'use client';

import { PaperclipIcon } from 'lucide-react';
import { forwardRef, useImperativeHandle, useRef, useState } from 'react';
import { Button } from '@/components/ui/button';
import { formatBytes } from '@/lib/format';

export interface FileInputHandle {
  clear: () => void;
}

/**
 * Localized file picker: the native control's label ("Choose File / No file
 * chosen") follows the browser language, so it is hidden behind a Persian
 * button. The real <input type=file> stays focusable for keyboard users.
 */
export const FileInput = forwardRef<
  FileInputHandle,
  { id?: string; accept?: string; disabled?: boolean; onChange: (file: File | null) => void; 'aria-invalid'?: boolean }
>(function FileInput({ id, accept, disabled, onChange, 'aria-invalid': invalid }, ref) {
  const inputRef = useRef<HTMLInputElement>(null);
  const [file, setFile] = useState<File | null>(null);
  useImperativeHandle(ref, () => ({
    clear: () => {
      setFile(null);
      if (inputRef.current) inputRef.current.value = '';
    },
  }));
  return (
    <div className="flex min-h-9 items-center gap-2 rounded-lg border border-input px-2 py-1 has-[input:focus-visible]:ring-3 has-[input:focus-visible]:ring-ring/50">
      <input
        ref={inputRef}
        id={id}
        type="file"
        accept={accept}
        disabled={disabled}
        aria-invalid={invalid}
        className="sr-only"
        onChange={(e) => {
          const f = e.target.files?.[0] ?? null;
          setFile(f);
          onChange(f);
        }}
      />
      <Button type="button" variant="secondary" size="sm" disabled={disabled} onClick={() => inputRef.current?.click()} tabIndex={-1} aria-hidden>
        <PaperclipIcon /> انتخاب فایل
      </Button>
      <span className="min-w-0 flex-1 truncate text-sm text-muted-foreground" aria-live="polite">
        {file ? (
          <>
            <span dir="ltr">{file.name}</span> ({formatBytes(file.size)})
          </>
        ) : (
          'فایلی انتخاب نشده است'
        )}
      </span>
    </div>
  );
});
