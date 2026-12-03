'use client';

import { useQuery } from '@tanstack/react-query';
import { DownloadIcon, FileIcon, FileTextIcon, ImageIcon, VideoIcon, ZoomInIcon, ZoomOutIcon } from 'lucide-react';
import { useCallback, useState, type ReactNode } from 'react';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Skeleton } from '@/components/ui/skeleton';
import { saveBlob } from '@/lib/download';
import { formatBytes } from '@/lib/format';
import { cn } from '@/lib/utils';
import { QueryError } from './feedback';

/** A stored file the panel can show (support attachment, KYC document, liveness recording). */
export interface ViewableFile {
  id: string;
  fileName: string;
  contentType: string;
  size?: number | null;
}

/** Types rendered inline; anything else is never handed to the browser to interpret. */
const PREVIEWABLE = ['image/jpeg', 'image/png', 'application/pdf', 'video/webm', 'video/mp4'] as const;
type Previewable = (typeof PREVIEWABLE)[number];

export function previewKind(contentType: string): 'image' | 'pdf' | 'video' | null {
  if (!PREVIEWABLE.includes(contentType as Previewable)) return null;
  if (contentType.startsWith('image/')) return 'image';
  if (contentType.startsWith('video/')) return 'video';
  return 'pdf';
}

export function FileTypeIcon({ contentType, className }: { contentType: string; className?: string }) {
  const kind = previewKind(contentType);
  const Icon = kind === 'image' ? ImageIcon : kind === 'pdf' ? FileTextIcon : kind === 'video' ? VideoIcon : FileIcon;
  return <Icon className={className} aria-hidden />;
}

/**
 * Ref callback that points the element at an object URL of the blob, typed
 * with the stored content type (the server may answer
 * application/octet-stream), and revokes it when the element goes away.
 */
function useBlobSrc(blob: Blob, contentType: string) {
  return useCallback(
    (el: HTMLImageElement | HTMLIFrameElement | HTMLVideoElement | null) => {
      if (!el) return;
      const url = URL.createObjectURL(blob.type === contentType ? blob : new Blob([blob], { type: contentType }));
      el.src = url;
      return () => URL.revokeObjectURL(url);
    },
    [blob, contentType],
  );
}

function Preview({ file, blob }: { file: ViewableFile; blob: Blob }) {
  const src = useBlobSrc(blob, file.contentType);
  const [actualSize, setActualSize] = useState(false);
  const kind = previewKind(file.contentType);
  if (!kind) {
    return <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">پیش‌نمایش این نوع فایل ممکن نیست.</p>;
  }
  if (kind === 'image') {
    return (
      <div className="flex flex-col gap-2">
        <div className={cn('max-h-[70svh] rounded-lg border bg-muted/40', actualSize ? 'overflow-auto' : 'overflow-hidden')}>
          {/* eslint-disable-next-line @next/next/no-img-element -- object URL of a private file, not an optimizable asset */}
          <img ref={src} alt={file.fileName} className={cn('mx-auto', actualSize ? 'max-w-none' : 'max-h-[68svh] w-auto object-contain')} />
        </div>
        <div className="flex justify-end">
          <Button type="button" variant="ghost" size="sm" onClick={() => setActualSize((v) => !v)}>
            {actualSize ? <ZoomOutIcon /> : <ZoomInIcon />}
            {actualSize ? 'نمایش کامل در کادر' : 'اندازه واقعی'}
          </Button>
        </div>
      </div>
    );
  }
  if (kind === 'video') {
    return <video ref={src} controls className="max-h-[70svh] w-full rounded-lg border bg-black" aria-label={file.fileName} />;
  }
  return <iframe ref={src} title={file.fileName} className="h-[70svh] w-full rounded-lg border bg-muted/40" />;
}

/**
 * Shows a file inside the panel (images, PDF, video) instead of downloading
 * it. The content is fetched only when the dialog opens and is cached for
 * the session, so reopening does not fetch (or audit) it again.
 */
export function FileViewerDialog({
  file,
  open,
  onOpenChange,
  load,
  queryKey,
  downloadable,
  description,
  footer,
}: {
  file: ViewableFile | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  load: (file: ViewableFile, signal?: AbortSignal) => Promise<Blob>;
  /** Cache key prefix of this kind of file. */
  queryKey: string;
  /** Offer «دریافت فایل» (saves the already loaded content). */
  downloadable?: boolean;
  description?: ReactNode;
  footer?: ReactNode;
}) {
  const content = useQuery({
    queryKey: ['file-view', queryKey, file?.id],
    queryFn: ({ signal }) => load(file!, signal),
    enabled: open && !!file,
    staleTime: Infinity,
    gcTime: 5 * 60_000,
    retry: false,
  });
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[95svh] overflow-y-auto sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle className="flex min-w-0 items-center gap-2">
            {file && <FileTypeIcon contentType={file.contentType} className="size-4 shrink-0" />}
            <span dir="auto" className="truncate">
              {file?.fileName}
            </span>
          </DialogTitle>
          <DialogDescription asChild>
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              {file?.size ? <span>{formatBytes(file.size)}</span> : null}
              {description}
            </div>
          </DialogDescription>
        </DialogHeader>
        {!file ? null : content.isPending ? (
          <div role="status" aria-label="در حال بارگذاری فایل">
            <Skeleton className="h-[60svh] w-full" />
          </div>
        ) : content.error ? (
          <QueryError error={content.error} onRetry={() => void content.refetch()} />
        ) : (
          <Preview key={file.id} file={file} blob={content.data} />
        )}
        {(footer || downloadable) && (
          <DialogFooter className="gap-2 sm:justify-between">
            <div className="flex flex-wrap gap-2">{footer}</div>
            {downloadable && file && (
              <Button type="button" variant="outline" disabled={!content.data} onClick={() => content.data && saveBlob(content.data, file.fileName)}>
                <DownloadIcon /> دریافت فایل
              </Button>
            )}
          </DialogFooter>
        )}
      </DialogContent>
    </Dialog>
  );
}
