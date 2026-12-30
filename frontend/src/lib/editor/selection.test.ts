import { wireFixture } from '../../test/wireShape';
import { describe, it, expect } from 'vitest';
import { inReadingOrder, topLevel, selectionTargets, tickedParts, tabsTickedParts, counted } from './selection';
import type { TreeDashboard, TreeItem } from '#lib/types/layout.ts';

// The ticked row's whole count as one line, as the row shows its two parts.
const tickedWords = (dd: TreeDashboard, ids: string[]) => {
  const { total, what } = tickedParts(dd, ids);
  return what ? `${total}: ${what}` : total;
};
const tabsTickedWords = (n: number) => {
  const { total, what } = tabsTickedParts(n);
  return `${total}: ${what}`;
};

const tile = (id: string, x?: number, y?: number): TreeItem =>
  { const it = ({ kind: 'link', id, name: id, link: { url: 'http://x', statusCheck: false }, ...(x !== undefined ? { placement: { x, y } } : {}) }) as unknown as TreeItem; return wireFixture(it, 'item', 'placement' in (it as object)); };
const folder = (id: string, children: TreeItem[], x?: number, y?: number): TreeItem =>
  { const it = ({
    kind: 'folder', id, name: id, folder: { open: true, items: children, showTitle: true, stopsStatusChecks: false },
    ...(x !== undefined ? { placement: { x, y, w: 8, h: 8 } } : {})
  }) as unknown as TreeItem; return wireFixture(it, 'item', 'placement' in (it as object)); };

// Tab 1, in the array out of reading order: row 0 has b (x 8) and a (x 0); row 8 has folder F (x 0)
// holding f1, sub-folder G (holding g1) and f2, in that order. Tab 2 holds z.
const d: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
  id: 'd', name: 'D', path: '/d', position: 0, revision: 1,
  tabs: [
    { stopsStatusChecks: false,
      id: 't1', name: 'One',
      items: [folder('F', [tile('f1'), folder('G', [tile('g1')]), tile('f2')], 0, 8), tile('b', 8, 0), tile('a', 0, 0)]
    },
    { id: 't2', name: 'Two', stopsStatusChecks: false, items: [tile('z', 0, 0)] }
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

// Task 130 part B (format ruled 2026-11-22): the TOTAL first, equal to the ticks you can see, then what they are; one
// ticked folder is named with what it holds; what is inside a ticked folder is never counted on its own.
describe('counts over 999 (formatCount, the one number style)', () => {
  it('counted, the ticked tabs and the ticked total group their digits', () => {
    expect(counted(1234, 1001)).toBe('1,234 tiles and 1,001 folders');
    expect(tabsTickedWords(1000)).toBe('1,000 ticked: 1,000 tabs');
  });
});

describe('tickedWords: what the ticked row says', () => {
  // Tab 3: a tile T, folder E (empty), folder P (two tiles), folder Q (a tile and a folder).
  const d3: TreeDashboard = {
    ...d,
    tabs: [...d.tabs, { id: 't3', name: 'Three', stopsStatusChecks: false, items: [
      tile('T', 0, 0), folder('E', [], 8, 0), folder('P', [tile('p1'), tile('p2')], 16, 0), folder('Q', [tile('q1'), folder('Q2', [])], 24, 0)
    ] }]
  };
  const total = (s: string) => Number(s.match(/^(\d+) ticked/)![1]);
  it('the total first, then what: each mix', () => {
    expect(tickedWords(d3, ['a'])).toBe('1 ticked: 1 tile');
    expect(tickedWords(d3, ['a', 'b', 'T'])).toBe('3 ticked: 3 tiles');
    expect(tickedWords(d3, ['E'])).toBe('1 ticked: E');
    expect(tickedWords(d3, ['a', 'T', 'E'])).toBe('3 ticked: 2 tiles and E');
    expect(tickedWords(d3, ['E', 'Q2'])).toBe('2 ticked: 2 folders');
    expect(tabsTickedWords(1)).toBe('1 ticked: 1 tab');
    expect(tabsTickedWords(2)).toBe('2 ticked: 2 tabs');
  });
  it('one ticked folder is named with what it holds; several say "what\'s in them"', () => {
    expect(tickedWords(d3, ['P'])).toBe('1 ticked: P (and the 2 tiles in it)');
    expect(tickedWords(d3, ['a', 'b', 'P'])).toBe('3 ticked: 2 tiles and P (and the 2 tiles in it)');
    expect(tickedWords(d3, ['Q'])).toBe("1 ticked: Q (and what's in it)");
    expect(tickedWords(d3, ['a', 'P', 'Q'])).toBe("3 ticked: 1 tile and 2 folders (and what's in them)");
    expect(tickedWords(d3, ['P', 'E'])).toBe("2 ticked: 2 folders (and what's in them)");
    expect(tickedParts(d3, ['a', 'P'])).toEqual({ total: '2 ticked', what: '1 tile and P (and the 2 tiles in it)' });
  });
  it('things inside a ticked folder are never counted: the total is exactly the ticks shown', () => {
    expect(tickedWords(d3, ['P', 'p1'])).toBe('1 ticked: P (and the 2 tiles in it)');
    expect(tickedWords(d, ['F', 'g1', 'G', 'a'])).toBe("2 ticked: 1 tile and F (and what's in it)");
    for (const ids of [['P', 'p1'], ['a', 'b', 'P', 'p2'], ['F', 'g1', 'G', 'a', 'b']]) {
      expect(total(tickedWords(d3, ids))).toBe(topLevel(d3, ids).length);
    }
  });
  it('the same nouns as Delete\'s label (counted); nothing ticked says just the total', () => {
    expect(tickedWords(d3, ['a', 'b', 'T'])).toBe(`3 ticked: ${counted(3, 0)}`);
    expect(tickedWords(d3, [])).toBe('0 ticked');
  });
});
