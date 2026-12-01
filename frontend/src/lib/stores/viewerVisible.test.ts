import { describe, it, expect } from 'vitest';
import { viewerVisible } from './viewerVisible';

describe('viewerVisible (Task 93): the one rule for Admin only dashboards on this page', () => {
  const list = [{ id: 'a', adminOnly: false }, { id: 'lab', adminOnly: true }, { id: 'b', adminOnly: false }];
  it('signed in on a wider screen: every dashboard', () => {
    expect(viewerVisible(list, true, false).map((d) => d.id)).toEqual(['a', 'lab', 'b']);
  });
  it('not signed in, or on a narrow screen: no Admin only one', () => {
    expect(viewerVisible(list, false, false).map((d) => d.id)).toEqual(['a', 'b']);
    expect(viewerVisible(list, true, true).map((d) => d.id)).toEqual(['a', 'b']);
  });
});
