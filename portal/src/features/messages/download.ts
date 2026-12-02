'use client';

import { formatJalaliYmd, toast, toJalali } from '@tekma/ui';
import { useState } from 'react';
import { errorMessage } from '@/lib/errors';

/** Saves a Blob as a file (CSV exports, ticket attachments). */
export function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.rel = 'noopener';
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}

/**
 * A download through the fetch layer (session cookie, CSRF, problem errors):
 * `const dl = useDownload(); dl.run(() => exportMessages(params), 'messages.csv')`.
 */
export function useDownload() {
  const [pending, setPending] = useState(false);
  const run = async (fetchBlob: () => Promise<Blob>, filename: string) => {
    setPending(true);
    try {
      saveBlob(await fetchBlob(), filename);
      return true;
    } catch (e) {
      toast.error(errorMessage(e));
      return false;
    } finally {
      setPending(false);
    }
  };
  return { pending, run };
}

/** «messages-1405-09-12.csv» */
export function datedFilename(base: string, ext = 'csv') {
  return `${base}-${formatJalaliYmd(toJalali(new Date())).replaceAll('/', '-')}.${ext}`;
}
