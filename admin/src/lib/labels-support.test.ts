import { describe, expect, it } from 'vitest';
import { LineRequestStatus, TicketCategory, TicketStatus, ChecklistKey } from '@/api/support/model';
import { formatDuration } from './format';
import {
  checklistKeyLabel,
  checklistProgress,
  isLineRequestOpen,
  lineRequestStatusLabel,
  lineRequestTargets,
  ticketCategoryLabel,
  ticketStatusLabel,
  waitingTone,
} from './labels-support';

const HOUR = 3_600_000;

describe('support labels', () => {
  it('labels every enum value of support.yaml in Persian', () => {
    for (const [values, labels] of [
      [Object.values(TicketStatus), ticketStatusLabel],
      [Object.values(TicketCategory), ticketCategoryLabel],
      [Object.values(LineRequestStatus), lineRequestStatusLabel],
      [Object.values(ChecklistKey), checklistKeyLabel],
    ] as [string[], Record<string, string>][]) {
      for (const v of values) expect(labels[v], v).toMatch(/[؀-ۿ]/);
    }
  });

  it('offers staff transitions only for open requests, never canceled or the current status', () => {
    expect(lineRequestTargets('submitted')).toEqual(['in_review', 'waiting_operator', 'approved', 'rejected']);
    expect(lineRequestTargets('waiting_operator')).toEqual(['submitted', 'in_review', 'approved', 'rejected']);
    for (const closed of ['approved', 'rejected', 'canceled'] as const) {
      expect(isLineRequestOpen(closed)).toBe(false);
      expect(lineRequestTargets(closed)).toEqual([]);
    }
  });

  it('counts the checklist', () => {
    expect(
      checklistProgress({
        checklist: [
          { key: 'kyc_level2', done: true },
          { key: 'commitment_letter', done: false },
          { key: 'operator_approval', done: true },
        ],
      }),
    ).toEqual({ done: 2, total: 3 });
  });

  it('colors waiting times by urgency', () => {
    expect(waitingTone(30 * 60_000)).toBe('neutral');
    expect(waitingTone(4 * HOUR)).toBe('warning');
    expect(waitingTone(23 * HOUR)).toBe('warning');
    expect(waitingTone(24 * HOUR)).toBe('danger');
  });
});

describe('formatDuration', () => {
  it('uses at most two units with Persian digits', () => {
    expect(formatDuration(20_000)).toBe('کمتر از یک دقیقه');
    expect(formatDuration(45 * 60_000)).toBe('۴۵ دقیقه');
    expect(formatDuration(3 * HOUR)).toBe('۳ ساعت');
    expect(formatDuration(3 * HOUR + 20 * 60_000)).toBe('۳ ساعت و ۲۰ دقیقه');
    expect(formatDuration(50 * HOUR + 59 * 60_000)).toBe('۲ روز و ۲ ساعت');
    expect(formatDuration(-5)).toBe('کمتر از یک دقیقه');
  });
});
