/**
 * The heading over a Discovery scan's warnings, by the scan's state: warnings arrive while it runs, so the
 * heading never says "finished" before it has (Task 72 fix round 1, I-1). `noun`: a "From your file"
 * job is a check (consistency audit 3 CA3-01).
 */
export function warningsHeading(state: string, noun: 'scan' | 'check' = 'scan'): string {
  if (state === 'complete' || state === 'promoted') return `The ${noun} finished, but some things may be missing:`;
  if (state === 'failed' || state === 'cancelled') return 'Before it stopped, some things were already missing:';
  return 'So far, some things may be missing:';
}
