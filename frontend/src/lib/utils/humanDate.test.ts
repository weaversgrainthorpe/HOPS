import { describe, it, expect } from 'vitest';
import { humanDay, humanDayTime } from './humanDate';

describe('humanDate: one date style', () => {
  it('day, short month and year; the time without seconds', () => {
    const iso = '2026-11-13T06:08:23';
    const d = new Date(iso);
    expect(humanDay(iso)).toBe(d.toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' }));
    const s = humanDayTime(iso);
    expect(s.startsWith(`${humanDay(iso)}, `)).toBe(true);
    expect(s).not.toContain('23'); // no seconds
    expect(s).toContain('08');
    expect(s).not.toContain('/');
  });
  it('something that is not a date is shown as it came', () => {
    expect(humanDay('soon')).toBe('soon');
    expect(humanDayTime('soon')).toBe('soon');
  });
});
