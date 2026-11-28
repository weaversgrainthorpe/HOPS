import { describe, it, expect } from 'vitest';
import cases from '../../../../backend/internal/discovery/testdata/target_count_cases.json';
import { effectiveHostCount, targetSets } from './discoveryTargets';

// THE scan-targets count's shared cases, run by the server's tests too (decision 16):
// backend/internal/discovery/testdata/target_count_cases.json. The page keeps each target as a chip;
// the server is sent them joined with commas.
describe('the New scan count: the shared cases (target_count_cases.json)', () => {
  it("counts every case as the server's expandTargets does", () => {
    expect(cases.cases.length).toBeGreaterThan(0);
    for (const c of cases.cases) {
      const chips = c.targets.split(',').map((t) => t.trim()).filter(Boolean);
      expect(effectiveHostCount(targetSets(chips)), c.targets).toBe(c.count);
    }
  });
});
