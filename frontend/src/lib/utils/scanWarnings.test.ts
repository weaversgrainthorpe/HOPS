import { describe, it, expect } from 'vitest';
import { warningsHeading } from './scanWarnings';

describe('warningsHeading (Task 72 fix round 1, I-1)', () => {
  it('never says the scan finished while it is still running', () => {
    expect(warningsHeading('running')).toBe('So far, some things may be missing');
    expect(warningsHeading('pending')).toBe('So far, some things may be missing');
  });
  it('a stopped scan and a finished one say so', () => {
    expect(warningsHeading('failed')).toBe('Before it stopped, some things were already missing');
    expect(warningsHeading('cancelled')).toBe('Before it stopped, some things were already missing');
    expect(warningsHeading('complete')).toBe('The scan finished, but some things may be missing');
  });

  // Review 3.6c list r9, R9-6 (tenet 12): THE group heading (app.css .line-group-heading) never ends with a colon,
  // as "Check these", "You may want to look at" and "Nothing to do" don't.
  it('no heading ends with a colon', () => {
    for (const state of ['running', 'pending', 'failed', 'cancelled', 'complete', 'promoted']) {
      for (const noun of ['scan', 'check'] as const) expect(warningsHeading(state, noun)).not.toMatch(/:\s*$/);
    }
  });

  it('a "From your file" job is a check (CA3-01)', () => {
    expect(warningsHeading('complete', 'check')).toBe('The check finished, but some things may be missing');
  });
});
