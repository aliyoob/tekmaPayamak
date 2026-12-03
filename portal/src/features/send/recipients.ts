import { normalizeMobile, toEnglishDigits } from '@tekma/ui/format';

export interface ParsedRecipients {
  /** Canonical 989XXXXXXXXX, first occurrence order, no duplicates. */
  valid: string[];
  /** Tokens that are not an Iranian mobile, as typed. */
  invalid: string[];
  /** Repeated valid numbers (after the first). */
  duplicates: number;
  /** Every token found. */
  total: number;
}

/**
 * Splits pasted recipients on new lines, commas (`,` `،` `;`) and tabs; a
 * chunk that is one mobile written with spaces («0912 345 6789») counts as
 * one, otherwise spaces separate numbers too. Persian and Arabic digits,
 * `+98`, `0098` and `9…` forms are accepted.
 */
export function parseRecipients(text: string): ParsedRecipients {
  const seen = new Set<string>();
  const valid: string[] = [];
  const invalid: string[] = [];
  let duplicates = 0;
  let total = 0;

  const take = (token: string) => {
    total += 1;
    const canonical = normalizeMobile(token);
    if (!canonical) {
      invalid.push(token);
      return;
    }
    if (seen.has(canonical)) {
      duplicates += 1;
      return;
    }
    seen.add(canonical);
    valid.push(canonical);
  };

  for (const raw of text.split(/[\n\r,،;؛\t]+/)) {
    const chunk = raw.trim();
    if (!chunk) continue;
    if (/\s/.test(chunk) && normalizeMobile(chunk)) {
      take(chunk);
      continue;
    }
    for (const token of chunk.split(/\s+/)) if (token) take(token);
  }
  return { valid, invalid, duplicates, total };
}

/** One number per line, in the local `09…` form (for «remove invalid» cleanups). */
export function formatRecipientList(canonical: readonly string[]): string {
  return canonical.map((m) => `0${m.slice(2)}`).join('\n');
}

/**
 * Rows pasted from a spreadsheet for peer-to-peer sends: `mobile<TAB>text`
 * (or `mobile,text`) per line. Lines without a separator are skipped.
 */
export function parseP2pRows(text: string): { recipient: string; body: string }[] {
  const rows: { recipient: string; body: string }[] = [];
  for (const line of text.split(/\r?\n/)) {
    if (!line.trim()) continue;
    const m = /^\s*([^\t,،]+?)\s*[\t,،]\s*(.*)$/.exec(line);
    if (!m) continue;
    rows.push({ recipient: toEnglishDigits(m[1]!.trim()), body: m[2]!.trim() });
  }
  return rows;
}
