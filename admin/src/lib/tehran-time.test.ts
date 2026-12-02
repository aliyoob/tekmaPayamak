import { describe, expect, it } from 'vitest';
import { isoToPickedDay, minutesToTime, pickedDayEndExclusiveIso, pickedDayToIso, tehranParts, tehranTimeOf, timeToMinutes } from './tehran-time';

describe('Tehran wall clock (fixed +03:30)', () => {
  it('maps a picked day to Tehran midnight in UTC', () => {
    const picked = new Date(2026, 11, 2); // local midnight, any host zone
    expect(pickedDayToIso(picked)).toBe('2026-12-01T20:30:00.000Z');
    expect(pickedDayToIso(picked, 14, 5)).toBe('2026-12-02T10:35:00.000Z');
    expect(pickedDayEndExclusiveIso(picked)).toBe('2026-12-02T20:30:00.000Z');
  });

  it('round-trips an instant to the picked day and time', () => {
    const iso = '2026-12-02T10:35:00.000Z';
    const day = isoToPickedDay(iso);
    expect([day.getFullYear(), day.getMonth(), day.getDate()]).toEqual([2026, 11, 2]);
    expect(tehranTimeOf(iso)).toBe('14:05');
    expect(tehranParts('2026-12-01T21:00:00Z')).toMatchObject({ day: 2, hour: 0, minute: 30 });
  });

  it('converts minutes of day', () => {
    expect(minutesToTime(1320)).toBe('22:00');
    expect(timeToMinutes('08:30')).toBe(510);
    expect(timeToMinutes('24:00')).toBe(1440);
    expect(timeToMinutes('25:00')).toBeNull();
  });
});
