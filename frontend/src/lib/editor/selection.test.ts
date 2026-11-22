import { describe, it, expect } from 'vitest';
import { inReadingOrder, topLevel, selectionTargets, tickedWords, tabsTickedWords, counted } from './selection';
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

// Task 130 part B (owner 2026-11-22): the ticked row names what is ticked, by kind, in plain words; what is inside a
// ticked folder is never counted on its own. One wording source with Delete's label (counted).
describe('tickedWords: what the ticked row says', () => {
  // Tab 3: a tile T, folder E (empty), folder P (two tiles), folder Q (a tile and a folder).
  const d3: LayoutDashboard = {
    ...d,
    tabs: [...d.tabs, { id: 't3', name: 'Three', root: { columns: 48, children: [
      tile('T', 0, 0), folder('E', [], 8, 0), folder('P', [tile('p1'), tile('p2')], 16, 0), folder('Q', [tile('q1'), folder('Q2', [])], 24, 0)
    ] } }]
  };
  it('each mix, in plain words', () => {
    expect(tickedWords(d3, ['E'])).toBe('1 folder ticked');
    expect(tickedWords(d3, ['a', 'b', 'T'])).toBe('3 tiles ticked');
    expect(tickedWords(d3, ['a'])).toBe('1 tile ticked');
    expect(tickedWords(d3, ['a', 'T', 'E'])).toBe('2 tiles and 1 folder ticked');
    expect(tickedWords(d3, ['E', 'Q2'])).toBe('2 folders ticked');
    expect(tabsTickedWords(1)).toBe('1 tab ticked');
    expect(tabsTickedWords(2)).toBe('2 tabs ticked');
  });
  it('a ticked folder that holds things says so: its tiles, or "what\'s in it" when it holds folders', () => {
    expect(tickedWords(d3, ['P'])).toBe('1 folder ticked (with the 2 tiles in it)');
    expect(tickedWords(d3, ['a', 'b', 'P'])).toBe('2 tiles and 1 folder ticked (with the 2 tiles in it)');
    expect(tickedWords(d3, ['Q'])).toBe("1 folder ticked (with what's in it)");
    expect(tickedWords(d3, ['P', 'E'])).toBe('2 folders ticked (with the 2 tiles in them)');
    expect(tickedWords(d3, ['P', 'Q'])).toBe("2 folders ticked (with what's in them)");
    expect(tickedWords(d, ['F'])).toBe("1 folder ticked (with what's in it)");
  });
  it('things inside a ticked folder are never counted on their own', () => {
    expect(tickedWords(d3, ['P', 'p1'])).toBe('1 folder ticked (with the 2 tiles in it)');
    expect(tickedWords(d, ['F', 'g1', 'G', 'a'])).toBe("1 tile and 1 folder ticked (with what's in it)");
  });
  it('the same nouns as Delete\'s label (counted)', () => {
    expect(tickedWords(d3, ['a', 'T', 'E'])).toBe(`${counted(2, 1)} ticked`);
    expect(tickedWords(d3, [])).toBe('0 ticked');
  });
});
