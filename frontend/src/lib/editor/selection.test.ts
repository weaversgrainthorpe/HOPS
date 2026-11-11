import { describe, it, expect } from 'vitest';
import { inReadingOrder, topLevel, selectionTargets } from './selection';
import type { LayoutDashboard, LayoutNode } from '$lib/types/layout';

const tile = (id: string, x?: number, y?: number): LayoutNode =>
  ({ kind: 'tile', id, name: id, url: 'http://x', ...(x !== undefined ? { placement: { x, y, w: 4, h: 4 } } : {}) }) as unknown as LayoutNode;
const folder = (id: string, children: LayoutNode[], x?: number, y?: number): LayoutNode =>
  ({
    kind: 'folder', id, name: id, display: 'expanded', content: { children },
    ...(x !== undefined ? { placement: { x, y, w: 8, h: 8 } } : {})
  }) as unknown as LayoutNode;

// Tab 1, in the array out of reading order: row 0 has b (x 8) and a (x 0); row 8 has folder F (x 0)
// holding f1, sub-folder G (holding g1) and f2, in that order. Tab 2 holds z.
const d: LayoutDashboard = {
  id: 'd', name: 'D', path: '/d', revision: 1,
  tabs: [
    {
      id: 't1', name: 'One',
      root: { columns: 48, children: [folder('F', [tile('f1'), folder('G', [tile('g1')]), tile('f2')], 0, 8), tile('b', 8, 0), tile('a', 0, 0)] }
    },
    { id: 't2', name: 'Two', root: { columns: 48, children: [tile('z', 0, 0)] } }
  ]
};

describe('selection helpers', () => {
  it('inReadingOrder sorts tab root by rows then columns, then folder contents by index', () => {
    expect(inReadingOrder(d, ['z', 'f2', 'g1', 'F', 'b', 'a', 'f1', 'G'])).toEqual(['a', 'b', 'F', 'f1', 'G', 'g1', 'f2', 'z']);
    // ids not in the dashboard, and repeats, are dropped
    expect(inReadingOrder(d, ['gone', 'b', 'b', 'a'])).toEqual(['a', 'b']);
  });

  it('topLevel drops a child of a selected folder', () => {
    expect(topLevel(d, ['f1', 'F', 'b'])).toEqual(['F', 'b']);
    // a grandchild goes with its folder's folder too
    expect(topLevel(d, ['g1', 'F'])).toEqual(['F']);
    // a sub-folder ticked with its own child keeps the sub-folder only
    expect(topLevel(d, ['g1', 'G', 'f2'])).toEqual(['G', 'f2']);
    expect(topLevel(d, ['gone', 'a'])).toEqual(['a']);
  });

  it('selectionTargets on mixed containers', () => {
    // tiles on two tabs, a folder with one of its own tiles, and a tile in a folder that is not ticked
    expect(selectionTargets(d, ['z', 'f1', 'b', 'g1', 'F', 'a'])).toEqual(['a', 'b', 'F', 'z']);
    expect(selectionTargets(d, ['z', 'g1', 'b', 'f2'])).toEqual(['b', 'g1', 'f2', 'z']);
    expect(selectionTargets(d, [])).toEqual([]);
  });
});
