/**
 * Files behind the session cookie are fetched with apiFetch (so mock mode
 * and error handling work) and handed to the browser as an object URL.
 */
export function saveBlob(blob: Blob, fileName: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = fileName;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 60_000);
}

export function openBlob(blob: Blob) {
  const url = URL.createObjectURL(blob);
  const w = window.open(url, '_blank', 'noopener');
  if (!w) saveBlob(blob, 'file');
  setTimeout(() => URL.revokeObjectURL(url), 60_000);
}
