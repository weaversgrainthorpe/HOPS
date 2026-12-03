import { describe, it, expect } from 'vitest';
import file from '../../../../backend/internal/store/testdata/tab_span_cases.json';
import { tabSpan } from './geometry';

// THE cells an item takes when it lands on a tab (wire form), shared with the Go twin (store.TabSpan).
describe('tabSpan (shared Go/TS cases)', () => {
  it('has cases', () => {
    expect(file.cases.length).toBeGreaterThan(0);
  });
  for (const c of file.cases) {
    it(c.name, () => {
      expect(tabSpan(c.item as Parameters<typeof tabSpan>[0])).toEqual(c.want);
    });
  }
});
