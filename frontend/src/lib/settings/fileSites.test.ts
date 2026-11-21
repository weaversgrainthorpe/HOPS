import { describe, it, expect } from 'vitest';
import { progressText, answerWords } from './fileSites';
import type { FileSite } from '$lib/utils/api';

const check = (done: number, total: number) => ({ intensity: 'file', cidr: 'from-file', progressDone: done, progressTotal: total });
const scan = (done: number, total: number) => ({ intensity: 'light', cidr: '10.0.0.0/24', progressDone: done, progressTotal: total });

describe('progressText: every count is true (Task 106 fix round 1, I3)', () => {
  it('a file check says what it counts, one thing at a time', () => {
    expect(progressText(check(8, 20), 'Looking up 20 names…', 'names')).toBe('Looking up names to see which are yours: 8 of 20.');
    expect(progressText(check(3, 12), 'Checking 12 addresses from your file…', 'addresses')).toBe('Checked 3 of 12 addresses.');
    expect(progressText(check(1, 1), '', 'addresses')).toBe('Checked 1 of 1 address.');
  });
  it('before it counts anything, the phase or "Starting the check…"', () => {
    expect(progressText(check(0, 0), 'Reading the remembered addresses…')).toBe('Reading the remembered addresses…');
    expect(progressText(check(0, 0))).toBe('Starting the check…');
  });
  it('a network scan: the addresses scanned, then the phase', () => {
    expect(progressText(scan(12, 254), 'Probing')).toBe('Scanned 12 of 254 addresses in 10.0.0.0/24. Probing');
  });
});

describe('answerWords: a name not yet looked up is never shown as checked (Task 113 fix round 1)', () => {
  const site = (over: Partial<FileSite>): FileSite => ({ url: 'https://bank.example.com/x', state: 'pending', addedAt: '', ...over }) as FileSite;
  it('pending is Not checked yet, also while a check runs and whatever an old answer said', () => {
    expect(answerWords(site({}), false)).toBe('Not checked yet');
    expect(answerWords(site({}), true)).toBe('Not checked yet');
    expect(answerWords(site({ lastState: 'answered' }), false)).toBe('Not checked yet');
  });
  it('a kept address still says its answer', () => {
    expect(answerWords(site({ state: 'kept', lastState: 'answered' }), false)).toBe('Answered');
  });
});
