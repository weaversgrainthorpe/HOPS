// Task 41 ruling 2: a copy of a folder stored below its minimum (an old save, kept at its size) is made big
// enough for what's in it when the editor makes it — Duplicate, Paste, Copy, a copied tab — neighbours pushed
// aside by the push-aside rules, and said. The original is untouched. A save refuses a NEW folder below its
// minimum, so without this the copy could never be saved.
import { wireFixture } from '../../test/wireShape';
import { describe, it, expect } from 'vitest';
import { boxOf } from '$lib/layout/geometry';
import { assertGridNoOverlap, copyNodes, duplicateNode, duplicateTab, pasteSnapshot } from './treeOps';
import { grownCopyText, grownCopiesText } from './grownCopies';
import { folderMinCells } from '../layout/geometry';
import type { FolderItem, TreeDashboard, TreeItem, GridBox } from '../types/layout';

const tile = (id: string, pl?: GridBox): TreeItem =>
  { const it = ({ kind: 'link', id, name: id, link: { url: 'http://x', statusCheck: false }, size: 'medium', ...(pl ? { placement: { x: pl.x, y: pl.y } } : {}) }) as unknown as TreeItem; return wireFixture(it, 'item', 'placement' in (it as object)); };
const folder = (id: string, name: string, children: TreeItem[], pl?: GridBox): FolderItem =>
  { const it = ({ kind: 'folder', id, name, folder: { open: true, contentSize: 'medium', items: children, showTitle: true, stopsStatusChecks: false }, size: 'medium', ...(pl ? { placement: pl } : {}) }) as FolderItem; return wireFixture(it, 'item', 'placement' in (it as object)); };

/** t1: "Media" stored at 4 x 4 (below its minimum), a tile beside it, a roomy folder "Big" below. */
function dash(): TreeDashboard {
  return wireFixture({
    id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
    tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [
      folder('small', 'Media', [tile('k1'), tile('k2')], { x: 0, y: 0, w: 4, h: 4 }),
      tile('next', { x: 4, y: 0, w: 4, h: 4 }),
      folder('big', 'Big', [tile('k3')], { x: 0, y: 20, w: 24, h: 16 })
    ] }]
  } as unknown as TreeDashboard) as unknown as TreeDashboard;
}
function findNode(d: TreeDashboard, id: string): TreeItem {
  const walk = (ns: TreeItem[]): TreeItem | undefined => {
    for (const n of ns) {
      if (n.id === id) return n;
      const inner = n.kind === 'folder' ? walk(n.folder?.items ?? []) : undefined;
      if (inner) return inner;
    }
    return undefined;
  };
  for (const t of d.tabs) {
    const n = walk(t.items);
    if (n) return n;
  }
  throw new Error(`no node ${id}`);
}
const ids = (d: TreeDashboard) => new Set(JSON.stringify(d).match(/"id":"[^"]+"/g)!.map((s) => s.slice(6, -1)));
const box = (d: TreeDashboard, id: string) => findNode(d, id).placement as GridBox;

describe('a copy of a folder below its minimum is made big enough when it is made', () => {
  const min = folderMinCells(findNode(dash(), 'small') as FolderItem);

  it('the fixture really is below its minimum', () => {
    expect(min.w > 4 || min.h > 4).toBe(true);
  });

  it('Duplicate: the copy is grown to its minimum, the original untouched, nothing overlaps, and it is said', () => {
    const d = dash();
    const r = duplicateNode(d, 'small', ids(d));
    const c = box(r.dashboard, r.newId);
    expect([c.w, c.h]).toEqual([Math.max(4, min.w), Math.max(4, min.h)]);
    expect(box(r.dashboard, 'small')).toEqual({ x: 0, y: 0, w: 4, h: 4 });
    expect(() => assertGridNoOverlap(r.dashboard.tabs[0].items)).not.toThrow();
    expect(r.grown).toEqual([{ name: 'Media', w: c.w, h: c.h }]);
    expect(grownCopyText(r.grown[0])).toBe(`The copy of "Media" was made big enough for what's in it (now ${c.w}×${c.h}).`);
  });

  it('Paste onto the tab: the same', () => {
    const d = dash();
    const snap = [structuredClone(findNode(d, 'small'))];
    const r = pasteSnapshot(d, snap, { tabId: 't1' }, [{ x: 30, y: 0, w: 4, h: 4 }], ids(d));
    const c = box(r.dashboard, r.newIds[0]);
    expect(c.w >= min.w && c.h >= min.h).toBe(true);
    expect(r.grown).toHaveLength(1);
    expect(() => assertGridNoOverlap(r.dashboard.tabs[0].items)).not.toThrow();
  });

  it('a copied tab: its folder copies are grown, the original tab untouched', () => {
    const d = dash();
    const r = duplicateTab(d, 't1', ids(d));
    const copyTab = r.dashboard.tabs.find((t) => t.id === r.tabId)!;
    const media = copyTab.items.find((n) => n.kind === 'folder' && n.name === 'Media')!;
    expect(boxOf(media as never).w >= min.w && boxOf(media as never).h >= min.h).toBe(true);
    expect(box(r.dashboard, 'small')).toEqual({ x: 0, y: 0, w: 4, h: 4 });
    expect(r.grown.map((g) => g.name)).toEqual(['Media']);
  });

  it('a copy put inside a folder has no box of its own: nothing grown by this rule', () => {
    const d = dash();
    const r = copyNodes(d, ['small'], { tabId: 't1', folderId: 'big' }, 1, ids(d));
    expect(r.grown).toEqual([]);
  });

  it('a copy of a folder that is big enough: unchanged, nothing said', () => {
    const d = dash();
    const r = duplicateNode(d, 'big', ids(d));
    expect([box(r.dashboard, r.newId).w, box(r.dashboard, r.newId).h]).toEqual([24, 16]);
    expect(r.grown).toEqual([]);
  });
});

describe('several grown copies are said in one toast (Task 41 M5)', () => {
  it('one copy: its own sentence; two or three: all named; more: two named and how many more', () => {
    const g = (name: string) => ({ name, w: 8, h: 6 });
    expect(grownCopiesText([g('A')])).toBe(grownCopyText(g('A')));
    expect(grownCopiesText([g('A'), g('B')])).toBe('The copies of "A" and "B" were made big enough for what\'s in them.');
    expect(grownCopiesText([g('A'), g(''), g('C')])).toBe('The copies of "A", "Untitled" and "C" were made big enough for what\'s in them.');
    expect(grownCopiesText([g('A'), g('B'), g('C'), g('D')])).toBe('The copies of "A", "B" and 2 more were made big enough for what\'s in them.');
  });
});
