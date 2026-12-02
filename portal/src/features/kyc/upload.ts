/**
 * Multipart uploads with progress (fetch has no upload progress): the same
 * contract as src/api/fetcher.ts — CSRF header, same-origin cookie, problem
 * answers as ApiError — over XMLHttpRequest. Used for KYC documents,
 * liveness recordings and top-up receipts.
 */
'use client';

import { useCallback, useRef, useState } from 'react';
import { ApiError, getCsrfToken } from '@/api/fetcher';
import type { Problem } from '@/api/generated/model';

export interface UploadOptions {
  onProgress?: (ratio: number) => void;
  signal?: AbortSignal;
}

export function uploadWithProgress<T>(url: string, form: FormData, { onProgress, signal }: UploadOptions = {}): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open('POST', url);
    xhr.withCredentials = true;
    xhr.setRequestHeader('Accept', 'application/json, application/problem+json');
    const csrf = getCsrfToken();
    if (csrf) xhr.setRequestHeader('X-CSRF-Token', csrf);
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) onProgress?.(Math.min(1, e.loaded / e.total));
    };
    xhr.onload = () => {
      let body: unknown = null;
      try {
        body = xhr.responseText ? JSON.parse(xhr.responseText) : null;
      } catch {
        body = null;
      }
      if (xhr.status >= 200 && xhr.status < 300) {
        onProgress?.(1);
        resolve(body as T);
        return;
      }
      const problem = body && typeof body === 'object' && 'code' in body ? (body as Problem) : null;
      const retry = Number(xhr.getResponseHeader('Retry-After'));
      reject(new ApiError(xhr.status, problem, Number.isFinite(retry) && retry > 0 ? retry : null));
    };
    xhr.onerror = () => reject(new ApiError(0, null));
    xhr.onabort = () => reject(new DOMException('aborted', 'AbortError'));
    signal?.addEventListener('abort', () => xhr.abort(), { once: true });
    xhr.send(form);
  });
}

/** State of one upload: `progress` 0–1 while running, null otherwise. */
export function useUpload<T>() {
  const [progress, setProgress] = useState<number | null>(null);
  const [error, setError] = useState<unknown>(null);
  const abort = useRef<AbortController | null>(null);
  const run = useCallback(async (url: string, form: FormData): Promise<T> => {
    abort.current?.abort();
    const ctl = new AbortController();
    abort.current = ctl;
    setError(null);
    setProgress(0);
    try {
      return await uploadWithProgress<T>(url, form, { onProgress: setProgress, signal: ctl.signal });
    } catch (e) {
      setError(e);
      throw e;
    } finally {
      setProgress(null);
    }
  }, []);
  const cancel = useCallback(() => abort.current?.abort(), []);
  return { run, cancel, progress, uploading: progress !== null, error };
}
