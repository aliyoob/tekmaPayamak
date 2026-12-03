/**
 * Top-up amounts: the user types and picks toman, the API takes rial.
 * Pure helpers (tested): presets inside the wallet's limits, parsing Persian
 * input, live formatting, validation messages, message estimates.
 */
import { formatNumber, parseLocalizedNumber, tomanToRial } from '@tekma/ui/format';

/** Quick picks in toman. */
export const TOMAN_PRESETS = [50_000, 100_000, 200_000, 500_000, 1_000_000, 2_000_000] as const;

/** The presets the wallet's limits (rial) allow. */
export function presetsWithin(minRial: number, maxRial: number): number[] {
  return TOMAN_PRESETS.filter((t) => tomanToRial(t) >= minRial && tomanToRial(t) <= maxRial);
}

/** «۵۰ هزار»، «۱ میلیون»، «۲٫۵ میلیون» for chips. */
export function presetLabel(toman: number): string {
  if (toman >= 1_000_000) return `${formatNumber(toman / 1_000_000, { maximumFractionDigits: 1 })} میلیون`;
  if (toman >= 1_000) return `${formatNumber(toman / 1_000, { maximumFractionDigits: 1 })} هزار`;
  return formatNumber(toman);
}

/** What the user typed (Persian/Latin digits, separators) → whole toman, or null. */
export function parseTomanInput(input: string): number | null {
  const n = parseLocalizedNumber(input);
  if (n === null || n < 0) return null;
  return Math.floor(n);
}

/** Live formatting of the amount field: «۱۲۵۰۰۰» → «۱۲۵٬۰۰۰». */
export function formatTomanInput(input: string): string {
  const n = parseTomanInput(input);
  return n === null ? '' : formatNumber(n);
}

/** A Persian message when the amount is outside the wallet's limits (rial), else null. */
export function amountError(toman: number | null, limits: { topupMin: number; topupMax: number }): string | null {
  if (toman === null || toman === 0) return 'مبلغ را وارد کنید.';
  const rial = tomanToRial(toman);
  if (rial < limits.topupMin) return `حداقل ${formatNumber(limits.topupMin / 10)} تومان`;
  if (rial > limits.topupMax) return `حداکثر ${formatNumber(limits.topupMax / 10)} تومان`;
  return null;
}

/** About how many messages an amount buys at a unit price (both rial). */
export function estimateMessages(rial: number, unitTotalRial: number | null | undefined): number | null {
  if (!unitTotalRial || unitTotalRial <= 0 || rial <= 0) return null;
  return Math.floor(rial / unitTotalRial);
}

/** «حدود ۴۲۲ پیامک فارسی». */
export function estimateLabel(count: number | null): string | null {
  return count === null ? null : `حدود ${formatNumber(count)} پیامک فارسی`;
}
