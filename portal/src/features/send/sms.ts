/**
 * SMS encoding and part counting, the same rules as the backend
 * (internal/platform/smsparts): GSM-7 160/153 septets (extension characters
 * cost 2 and are never split), UCS-2 70/67 UTF-16 units (a surrogate pair is
 * never split). Any Persian character forces UCS-2. Used for the live counter;
 * the server's quote stays the authority for the price.
 */

export type SmsEncoding = 'gsm7' | 'ucs2';

/** Product limit on parts per message (smsparts.MaxParts). */
export const MAX_PARTS = 10;

export const LIMITS: Record<SmsEncoding, { single: number; multi: number }> = {
  gsm7: { single: 160, multi: 153 },
  ucs2: { single: 70, multi: 67 },
};

const GSM_BASIC = new Set(
  Array.from('@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !"#¤%&\'()*+,-./0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà'),
);
const GSM_EXT = new Set(Array.from('\f^{}\\[~]|€'));

function septets(ch: string): number {
  if (GSM_BASIC.has(ch)) return 1;
  if (GSM_EXT.has(ch)) return 2;
  return 0;
}

export function detectEncoding(body: string): SmsEncoding {
  for (const ch of body) if (septets(ch) === 0) return 'ucs2';
  return 'gsm7';
}

export interface SmsInfo {
  encoding: SmsEncoding;
  /** Visible characters (code points). */
  characters: number;
  /** Septets (GSM-7) or UTF-16 units (UCS-2). */
  units: number;
  /** 0 for an empty body. */
  parts: number;
  /** Units one part holds at this length (single or concatenated). */
  perPart: number;
  /** Units left before the next part starts. */
  remaining: number;
  /** More than MAX_PARTS parts: the server refuses it. */
  tooLong: boolean;
}

export function smsInfo(body: string): SmsInfo {
  const encoding = detectEncoding(body);
  const { single, multi } = LIMITS[encoding];
  const cost = encoding === 'ucs2' ? (ch: string) => ch.length : septets;
  let units = 0;
  let characters = 0;
  let parts = body ? 1 : 0;
  let used = 0;
  for (const ch of body) {
    const c = cost(ch);
    characters += 1;
    units += c;
    if (used + c > multi) {
      parts += 1;
      used = 0;
    }
    used += c;
  }
  if (units <= single) {
    return { encoding, characters, units, parts: body ? 1 : 0, perPart: single, remaining: single - units, tooLong: false };
  }
  return { encoding, characters, units, parts, perPart: multi, remaining: multi - used, tooLong: parts > MAX_PARTS };
}

// ------------------------------------------------------------- content hints

const LINK_RE = /(https?:\/\/|www\.|\b[a-z0-9-]+\.(ir|com|net|org|shop|app|io|me|co)\b)/i;

export function hasLink(body: string): boolean {
  return LINK_RE.test(body);
}

/** The opt-out text advertising lines must carry («لغو۱۱», any digits). */
export const OPT_OUT_TEXT = 'لغو۱۱';

export function hasOptOut(body: string): boolean {
  return /لغو\s*(۱۱|11|١١)/.test(body);
}

// -------------------------------------------------------------- placeholders

/** `{name}` / `{city}` placeholders in a body, in order of first use. */
export function placeholdersIn(body: string): string[] {
  const out: string[] = [];
  for (const m of body.matchAll(/\{([a-z][a-z0-9_]{0,29})\}/g)) if (!out.includes(m[1]!)) out.push(m[1]!);
  return out;
}

/** Fills `{key}` placeholders; unknown keys stay as written. */
export function fillPlaceholders(body: string, values: Record<string, string | null | undefined>): string {
  return body.replace(/\{([a-z][a-z0-9_]{0,29})\}/g, (all, key: string) => values[key] ?? all);
}
