import { describe, it, expect } from 'vitest';
import cases from '../../../backend/internal/store/testdata/drop_hidden_cases.json';
import { droppedPaths } from './dropHidden';

// The test twin of the server's decision-4 drops agrees with the server on every shared case (store's
// TestDropHiddenCases runs the same file through DropHidden).
describe('droppedPaths: the twin of the server\'s DropHidden', () => {
  it('has the shared cases', () => {
    expect(cases.cases.length).toBeGreaterThanOrEqual(5);
  });
  it.each(cases.cases.map((c) => [c.name, c] as const))('%s', (_name, c) => {
    expect([...droppedPaths(c.dashboard)].sort()).toEqual([...c.dropped].sort());
  });
});
