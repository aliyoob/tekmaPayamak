/**
 * Template parameters are written `{0}`, `{1}`, … in order (as the Public
 * API's `params` array). Helpers for the create form and the preview chips.
 */

export interface BodySegment {
  text: string;
  /** Set for a `{n}` placeholder. */
  param?: number;
}

/** Splits a template body into text and `{n}` segments for rendering chips. */
export function templateSegments(body: string): BodySegment[] {
  const out: BodySegment[] = [];
  let last = 0;
  for (const m of body.matchAll(/\{(\d{1,2})\}/g)) {
    if (m.index > last) out.push({ text: body.slice(last, m.index) });
    out.push({ text: m[0], param: Number(m[1]) });
    last = m.index + m[0].length;
  }
  if (last < body.length) out.push({ text: body.slice(last) });
  return out;
}

/** Distinct parameter indexes used in a body, ascending. */
export function templateParams(body: string): number[] {
  const set = new Set<number>();
  for (const m of body.matchAll(/\{(\d{1,2})\}/g)) set.add(Number(m[1]));
  return [...set].sort((a, b) => a - b);
}

/** The next free index to insert: one past the highest used. */
export function nextParam(body: string): number {
  const used = templateParams(body);
  return used.length ? used[used.length - 1]! + 1 : 0;
}

/**
 * A Persian message when the parameters are not `{0}`…`{n-1}` without gaps,
 * or more than 10; null when the body is fine.
 */
export function paramsProblem(body: string): string | null {
  const used = templateParams(body);
  if (used.length > 10) return 'حداکثر ۱۰ متغیر مجاز است.';
  const gap = used.findIndex((p, i) => p !== i);
  if (gap !== -1) return `متغیرها باید از {0} و پشت‌سرهم باشند؛ {${gap}} جا افتاده است.`;
  return null;
}

/** Fills `{n}` with params (missing ones stay as written). */
export function fillTemplate(body: string, params: readonly string[]): string {
  return body.replace(/\{(\d{1,2})\}/g, (all, n: string) => {
    const v = params[Number(n)];
    return v ? v : all;
  });
}
