// Ordered folder operations: folder contents are an ordered list with no placements; only the
// tab level is placed (48 columns, tiles at their Size's span). Tab placements are written in 3.1's
// 24-column cells and doubled by `p`, as 3.2 converts every 3.1 layout.
import { describe, it, expect } from 'vitest';
import {
  TreeOpError, insertIntoFolder, groupIntoNewFolder, assertGridNoOverlap, reorderInFolder, moveBetween, moveNodes, copyNodes, mergeIntoNewFolder,
  duplicateNode, pasteSnapshot, insertNode, extractFolder, resolveContainer, resizedPlacement, firstFreeCell, fitFolderMinimum
} from './treeOps';
import * as treeOps from './treeOps';
import { blankFolder } from './editorActions';
import { folderMinCells } from '../layout/geometry';
import type { FolderNode, LayoutDashboard, LayoutNode, Placement } from '../types/layout';

/** A placement in 3.1 cells (Medium 2 x 2 by default), doubled onto the 48-column grid. */
const p = (x: number, y: number, w = 2, h = 2): Placement => ({ x: 2 * x, y: 2 * y, w: 2 * w, h: 2 * h });
/** A tile; `pl` only at the tab level (folder children have none). */
const tile = (id: string, pl?: Placement, size: 'small' | 'medium' | 'large' = 'medium'): LayoutNode =>
  ({ kind: 'tile', id, name: id, url: 'http://x', size, ...(pl ? { placement: pl } : {}) }) as unknown as LayoutNode;
const folder = (id: string, children: LayoutNode[], pl?: Placement, over: Partial<FolderNode> = {}): FolderNode =>
  ({
    kind: 'folder', id, name: id, display: 'expanded', size: 'medium', contentSize: 'medium',
    ...(pl ? { placement: pl } : {}), content: { children }, ...over
  }) as FolderNode;

function deepFreeze<T>(o: T): T {
  if (o && typeof o === 'object' && !Object.isFrozen(o)) {
    Object.freeze(o);
    Object.values(o as object).forEach(deepFreeze);
  }
  return o;
}

/** t1: a (Medium), L (Large), f1 [x, y, f2 [z]]; t2: b. */
function dash(): LayoutDashboard {
  return deepFreeze({
    id: 'd', name: 'D', path: '/d', revision: 1,
    tabs: [
      { id: 't1', name: 'One', root: { columns: 48, children: [
        tile('a', p(0, 0)), tile('L', p(6, 0, 4, 4), 'large'),
        folder('f1', [tile('x'), tile('y'), folder('f2', [tile('z')])], p(0, 6, 8, 6))
      ] } },
      { id: 't2', name: 'Two', root: { columns: 48, children: [tile('b', p(0, 0))] } }
    ]
  } as LayoutDashboard);
}
const ALL = new Set(['d', 't1', 't2', 'a', 'L', 'f1', 'x', 'y', 'f2', 'z', 'b']);
const root = (d: LayoutDashboard, t = 't1') => d.tabs.find((x) => x.id === t)!.root.children;
function folderIn(d: LayoutDashboard, id: string): FolderNode {
  const walk = (c: LayoutNode[]): FolderNode | undefined => {
    for (const n of c) {
      if (n.kind !== 'folder') continue;
      if (n.id === id) return n;
      const r = walk(n.content.children);
      if (r) return r;
    }
    return undefined;
  };
  for (const t of d.tabs) {
    const f = walk(t.root.children);
    if (f) return f;
  }
  throw new Error('no folder ' + id);
}
const order = (d: LayoutDashboard, id: string) => folderIn(d, id).content.children.map((n) => n.id);
const node = (list: LayoutNode[], id: string) => list.find((n) => n.id === id)!;

describe('the removed free-mode code', () => {
  it('has no conversion path any more', () => {
    for (const gone of ['convertNode', 'adaptNode', 'originOf', 'freeSide', 'setTabLayout', 'setFolderLayout']) {
      expect((treeOps as Record<string, unknown>)[gone]).toBeUndefined();
    }
  });
});

describe('insertIntoFolder', () => {
  it('inserts a new node at an index, with no placement', () => {
    const d = insertIntoFolder(dash(), 'f1', tile('n', p(3, 3)), 1);
    expect(order(d, 'f1')).toEqual(['x', 'n', 'y', 'f2']);
    expect('placement' in node(folderIn(d, 'f1').content.children, 'n')).toBe(false);
  });
  it('an index past the end appends; a negative one inserts first', () => {
    expect(order(insertIntoFolder(dash(), 'f1', tile('n'), 99), 'f1')).toEqual(['x', 'y', 'f2', 'n']);
    expect(order(insertIntoFolder(dash(), 'f1', tile('n'), -1), 'f1')).toEqual(['n', 'x', 'y', 'f2']);
  });
  it('works at depth', () => {
    expect(order(insertIntoFolder(dash(), 'f2', tile('n'), 0), 'f2')).toEqual(['n', 'z']);
  });
  it('refuses a bad index, a used id, a tile as the folder and an unknown folder', () => {
    expect(() => insertIntoFolder(dash(), 'f1', tile('n'), NaN)).toThrow(TreeOpError);
    expect(() => insertIntoFolder(dash(), 'f1', tile('n'), 1.5)).toThrow(TreeOpError);
    expect(() => insertIntoFolder(dash(), 'f1', tile('a'), 0)).toThrow(/already on this dashboard/);
    expect(() => insertIntoFolder(dash(), 'a', tile('n'), 0)).toThrow(TreeOpError);
    expect(() => insertIntoFolder(dash(), 'nope', tile('n'), 0)).toThrow(/no longer exists/);
  });
});

describe('reorderInFolder', () => {
  it('moves a child to a new index in the same folder', () => {
    expect(order(reorderInFolder(dash(), 'f1', 'x', 2), 'f1')).toEqual(['y', 'f2', 'x']);
    expect(order(reorderInFolder(dash(), 'f1', 'f2', 0), 'f1')).toEqual(['f2', 'x', 'y']);
  });
  it('the same index changes nothing (the same dashboard: no undo step)', () => {
    const d = dash();
    expect(reorderInFolder(d, 'f1', 'y', 1)).toBe(d);
  });
  it('refuses a node that is not a direct child', () => {
    expect(() => reorderInFolder(dash(), 'f1', 'z', 0)).toThrow(TreeOpError);
    expect(() => reorderInFolder(dash(), 'f1', 'a', 0)).toThrow(TreeOpError);
  });
});

describe('moveBetween', () => {
  it('tab → folder at an index: the placement is removed, the own size kept', () => {
    const d = moveBetween(dash(), ['L'], { tabId: 't1', folderId: 'f1' }, 1);
    expect(order(d, 'f1')).toEqual(['x', 'L', 'y', 'f2']);
    const L = node(folderIn(d, 'f1').content.children, 'L');
    expect('placement' in L).toBe(false);
    expect((L as { size?: string }).size).toBe('large');
    expect(root(d).map((n) => n.id)).toEqual(['a', 'f1']);
  });
  it('folder → tab: placed where asked; a tile takes its Size\'s span', () => {
    const d = moveBetween(dash(), ['x'], { tabId: 't1' }, [p(12, 0, 2, 2)]);
    expect(node(root(d), 'x').placement).toEqual(p(12, 0, 2, 2));
    expect(order(d, 'f1')).toEqual(['y', 'f2']);
    // A Large tile asked into a 4 x 4 goes in at 4 x 4.
    const inF = moveBetween(dash(), ['L'], { tabId: 't1', folderId: 'f1' }, 0);
    const d2 = moveBetween(inF, ['L'], { tabId: 't2' }, [p(10, 10, 4, 4)]);
    expect(node(root(d2, 't2'), 'L').placement).toEqual(p(10, 10, 4, 4));
  });
  it('a tile asked onto a tab at a footprint other than its Size\'s span is REFUSED (never silently resized)', () => {
    const inF = moveBetween(dash(), ['L'], { tabId: 't1', folderId: 'f1' }, 0);
    expect(() => moveBetween(inF, ['L'], { tabId: 't2' }, [p(10, 10, 2, 2)])).toThrow(TreeOpError);
    expect(() => moveBetween(inF, ['L'], { tabId: 't2' }, [p(10, 10, 2, 2)])).toThrow(/Large.*4 x 4|4 x 4/);
  });
  it('a folder leaving a folder for the tab arrives minimised, at the box it is given', () => {
    const d = moveBetween(dash(), ['f2'], { tabId: 't1' }, [p(12, 0, 6, 6)]);
    const f2 = node(root(d), 'f2') as FolderNode;
    expect(f2.display).toBe('collapsed');
    expect(f2.placement).toEqual(p(12, 0, 6, 6));
    expect(f2.content.children.map((n) => n.id)).toEqual(['z']);
  });
  it('folder → folder at an index', () => {
    const d = moveBetween(dash(), ['y'], { tabId: 't1', folderId: 'f2' }, 0);
    expect(order(d, 'f2')).toEqual(['y', 'z']);
    expect(order(d, 'f1')).toEqual(['x', 'f2']);
  });
  it('several items keep their selection order at the index', () => {
    const d = moveBetween(dash(), ['a', 'L'], { tabId: 't1', folderId: 'f2' }, 1);
    expect(order(d, 'f2')).toEqual(['z', 'a', 'L']);
  });
  it('within one folder: the index is among the items that stay', () => {
    expect(order(moveBetween(dash(), ['x'], { tabId: 't1', folderId: 'f1' }, 2), 'f1')).toEqual(['y', 'f2', 'x']);
  });
  it('refuses a folder into itself or a descendant, and an item with its own folder', () => {
    expect(() => moveBetween(dash(), ['f1'], { tabId: 't1', folderId: 'f1' }, 0)).toThrow(/into itself/);
    expect(() => moveBetween(dash(), ['f1'], { tabId: 't1', folderId: 'f2' }, 0)).toThrow(/into itself/);
    expect(() => moveBetween(dash(), ['f1', 'x'], { tabId: 't2' }, [p(0, 4), p(2, 4)])).toThrow(/folder that holds it/);
  });
  it('refuses a tab overlap without a push', () => {
    expect(() => moveBetween(dash(), ['x'], { tabId: 't1' }, [p(0, 0)])).toThrow(/space is taken/);
  });
  it('a tab target needs a placement per item, never an index', () => {
    expect(() => moveBetween(dash(), ['x'], { tabId: 't1' }, [])).toThrow(TreeOpError);
    expect(() => moveBetween(dash(), ['x'], { tabId: 't1' }, 0)).toThrow(TreeOpError);
  });
  it('moveNodes into a folder appends in order (the folder is ordered)', () => {
    expect(order(moveNodes(dash(), ['a'], { tabId: 't1', folderId: 'f1' }, []), 'f1')).toEqual(['x', 'y', 'f2', 'a']);
  });
});

describe('copy, paste and duplicate inside folders', () => {
  it('copyNodes into a folder at an index: fresh ids, no placement', () => {
    const r = copyNodes(dash(), ['a'], { tabId: 't1', folderId: 'f1' }, 0, ALL);
    const kids = folderIn(r.dashboard, 'f1').content.children;
    expect(kids[0].id).toBe(r.newIds[0]);
    expect(r.newIds[0]).not.toBe('a');
    expect('placement' in kids[0]).toBe(false);
    expect(root(r.dashboard).map((n) => n.id)).toContain('a');
  });
  it('duplicate inside a folder goes right after the source', () => {
    const r = duplicateNode(dash(), 'x', ALL);
    expect(order(r.dashboard, 'f1')).toEqual(['x', r.newId, 'y', 'f2']);
  });
  it('duplicate on the tab takes the first free cell at the span of its size', () => {
    const r = duplicateNode(dash(), 'L', ALL);
    const copy = node(root(r.dashboard), r.newId);
    expect({ w: copy.placement!.w, h: copy.placement!.h }).toEqual({ w: 8, h: 8 });
  });
  it('pasteSnapshot into a folder at an index', () => {
    const snap = [structuredClone(node(root(dash()), 'L'))];
    const r = pasteSnapshot(dash(), snap, { tabId: 't1', folderId: 'f1' }, 1, ALL);
    expect(order(r.dashboard, 'f1')).toEqual(['x', r.newIds[0], 'y', 'f2']);
    expect('placement' in node(folderIn(r.dashboard, 'f1').content.children, r.newIds[0])).toBe(false);
  });
  it('insertNode into a folder at an index', () => {
    expect(order(insertNode(dash(), tile('n'), { tabId: 't1', folderId: 'f1' }, 0), 'f1')).toEqual(['n', 'x', 'y', 'f2']);
  });
});

describe('mergeIntoNewFolder', () => {
  it('on the tab: a Medium folder with Medium contents [target, dragged] at the target\'s position', () => {
    const r = mergeIntoNewFolder(dash(), ['L'], 'a', ALL);
    const f = node(root(r.dashboard), r.folderId) as FolderNode;
    expect(f).toMatchObject({ kind: 'folder', size: 'medium', contentSize: 'medium', display: 'collapsed', shape: 'folder-flat' });
    expect(f.content).toEqual({ children: [expect.objectContaining({ id: 'a' }), expect.objectContaining({ id: 'L' })] });
    expect(f.content.children.every((c) => !('placement' in c))).toBe(true);
    expect('layout' in f).toBe(false);
    // The open box: size cells x 3 wide by x 2 high, raised to its minimum (it holds L, a Large tile:
    // 10 x 12), at the target's top-left.
    expect(f.placement).toEqual(p(0, 0, 6, 6));
  });
  it('inside a folder: the new folder takes the target\'s place in the order', () => {
    const r = mergeIntoNewFolder(dash(), ['y'], 'x', ALL);
    const kids = folderIn(r.dashboard, 'f1').content.children;
    expect(kids.map((n) => n.id)).toEqual([r.folderId, 'f2']);
    const f = kids[0] as FolderNode;
    expect('placement' in f).toBe(false);
    expect(f.content.children.map((n) => n.id)).toEqual(['x', 'y']);
  });
  it('refuses merging a folder into its own descendant', () => {
    expect(() => mergeIntoNewFolder(dash(), ['f1'], 'z', ALL)).toThrow(/into itself/);
  });
  // Merge works the same inside folders; the new sub-folder is an item of
  // its parent, so it is drawn at — and its own size and contents size are — the parent's contents size.
  for (const cs of ['small', 'medium', 'large'] as const)
    it(`inside a ${cs}-contents folder: the new sub-folder's size and contents size are ${cs} (the parent's)`, () => {
      const d = deepFreeze({
        id: 'd', name: 'D', path: '/d', revision: 1,
        tabs: [{ id: 't1', name: 'One', root: { columns: 48, children: [
          tile('B', p(0, 0, 4, 4), 'large'),
          folder('P', [tile('i1'), tile('i2', undefined, 'large')], p(6, 0, 12, 12), { contentSize: cs })
        ] } }]
      } as LayoutDashboard);
      const r = mergeIntoNewFolder(d, ['B'], 'i2', new Set(['d', 't1', 'B', 'P', 'i1', 'i2']));
      const kids = folderIn(r.dashboard, 'P').content.children;
      expect(kids.map((n) => n.id)).toEqual(['i1', r.folderId]);
      const f = kids[1] as FolderNode;
      expect(f).toMatchObject({ kind: 'folder', size: cs, contentSize: cs, display: 'collapsed' });
      expect(f.content.children.map((n) => n.id)).toEqual(['i2', 'B']);
      expect('placement' in f).toBe(false);
      // Each member keeps its own size; the dragged tile leaves the tab.
      expect(f.content.children.map((n) => (n as { size?: string }).size)).toEqual(['large', 'large']);
      expect(root(r.dashboard).map((n) => n.id)).toEqual(['P']);
    });
  it('on the tab the new folder is still Medium with Medium contents (unchanged)', () => {
    const r = mergeIntoNewFolder(dash(), ['a'], 'L', ALL);
    expect(node(root(r.dashboard), r.folderId)).toMatchObject({ size: 'medium', contentSize: 'medium' });
  });
});

describe('groupIntoNewFolder (Make a folder)', () => {
  it('groupIntoNewFolder on a tab sits at the first item in reading order', () => {
    const r = groupIntoNewFolder(dash(), ['a', 'L'], ALL);
    const f = node(root(r.dashboard), r.folderId) as FolderNode;
    expect(f).toMatchObject({
      kind: 'folder', name: 'New folder', display: 'collapsed', size: 'medium', contentSize: 'medium', itemSizing: 'own'
    });
    // The default open box raised to its minimum (it holds L, a Large tile: 10 x 12), at a's top-left.
    expect(f.placement).toEqual({ x: 0, y: 0, w: 12, h: 12 });
    expect(root(r.dashboard).map((n) => n.id)).toEqual([r.folderId, 'f1']);
    expect(ALL.has(r.folderId)).toBe(false);
  });
  it('the folder is at the dashboard\'s New item size', () => {
    const d = deepFreeze({ ...dash(), newItemSize: 'large' } as LayoutDashboard);
    const r = groupIntoNewFolder(d, ['a'], ALL);
    expect(node(root(r.dashboard), r.folderId)).toMatchObject({ size: 'large', contentSize: 'medium' });
  });
  it('holds items in reading order', () => {
    const r = groupIntoNewFolder(dash(), ['a', 'L', 'b'], ALL);
    const f = node(root(r.dashboard), r.folderId) as FolderNode;
    expect(f.content.children.map((n) => n.id)).toEqual(['a', 'L', 'b']);
    expect(f.content.children.every((c) => !('placement' in c))).toBe(true);
    expect(root(r.dashboard, 't2')).toEqual([]);
  });
  it('first item a folder works', () => {
    const r = groupIntoNewFolder(dash(), ['f1', 'b'], ALL);
    const f = node(root(r.dashboard), r.folderId) as FolderNode;
    expect(f.content.children.map((n) => n.id)).toEqual(['f1', 'b']);
    expect(f.placement).toMatchObject({ x: 0, y: 12 });
    // f1 keeps its own contents.
    expect(order(r.dashboard, 'f1')).toEqual(['x', 'y', 'f2']);
    expect(root(r.dashboard).map((n) => n.id)).toEqual(['a', 'L', r.folderId]);
  });
  it('items from a tab and a folder together', () => {
    const r = groupIntoNewFolder(dash(), ['a', 'x'], ALL);
    const f = node(root(r.dashboard), r.folderId) as FolderNode;
    expect(f.content.children.map((n) => n.id)).toEqual(['a', 'x']);
    expect(f.placement).toMatchObject({ x: 0, y: 0 });
    expect(order(r.dashboard, 'f1')).toEqual(['y', 'f2']);
  });
  it('inside a folder takes the first item\'s index', () => {
    const r = groupIntoNewFolder(dash(), ['y', 'z'], ALL);
    expect(order(r.dashboard, 'f1')).toEqual(['x', r.folderId, 'f2']);
    const f = folderIn(r.dashboard, r.folderId);
    expect('placement' in f).toBe(false);
    expect(f).toMatchObject({ name: 'New folder', display: 'collapsed', itemSizing: 'own' });
    expect(f.content.children.map((n) => n.id)).toEqual(['y', 'z']);
    expect(order(r.dashboard, 'f2')).toEqual([]);
  });
  it('refuses a too-deep landing with the reason', () => {
    // A tile 12 levels down (11 folders, then the tile): a new folder in its place would put it 13 down.
    let inner: LayoutNode = tile('deep');
    for (let i = 11; i >= 2; i--) inner = folder(`n${i}`, [inner]);
    const d = deepFreeze({
      id: 'd', name: 'D', path: '/d', revision: 1,
      tabs: [{ id: 't1', name: 'One', root: { columns: 48, children: [folder('n1', [inner], p(0, 0, 12, 12))] } }]
    } as LayoutDashboard);
    expect(() => groupIntoNewFolder(d, ['deep'], new Set(['d', 't1', 'deep']))).toThrow(TreeOpError);
    expect(() => groupIntoNewFolder(d, ['deep'], new Set(['d', 't1', 'deep']))).toThrow(/Too deep: .*13 levels down/);
  });
  it('refuses nothing selected and a folder going inside itself', () => {
    expect(() => groupIntoNewFolder(dash(), [], ALL)).toThrow(/Nothing is selected/);
    // A folder inside itself (its contents ticked first): the folder with its contents.
    expect(() => groupIntoNewFolder(dash(), ['x', 'f1'], ALL)).toThrow(/together with the folder that holds it/);
    expect(() => groupIntoNewFolder(dash(), ['a', 'f1', 'x'], ALL)).toThrow(/together with the folder that holds it/);
  });
  it('no overlaps after push', () => {
    const d = deepFreeze({
      id: 'd', name: 'D', path: '/d', revision: 1,
      tabs: [{ id: 't1', name: 'One', root: { columns: 48, children: [
        tile('a', p(0, 0)), tile('c', p(2, 0)), tile('e', p(4, 2)), tile('g', p(0, 3)), tile('h', p(10, 0))
      ] } }]
    } as LayoutDashboard);
    const r = groupIntoNewFolder(d, ['a', 'h'], new Set(['d', 't1', 'a', 'c', 'e', 'g', 'h']));
    const kids = root(r.dashboard);
    expect(() => assertGridNoOverlap({ columns: 48, children: kids })).not.toThrow();
    const f = node(kids, r.folderId) as FolderNode;
    expect(f.placement).toEqual({ x: 0, y: 0, w: 12, h: 8 });
    // The neighbours it now covers went below it, keeping their columns.
    // Each of them was covered before (g at rows 6-9 is under the folder's bottom rows 6-7).
    for (const id of ['c', 'e', 'g']) {
      const was = node(root(d), id).placement!;
      expect(was.y).toBeLessThan(8);
      expect(node(kids, id).placement!.y).toBeGreaterThanOrEqual(8);
    }
    expect(node(kids, 'c').placement!.x).toBe(4);
  });
  it('first item in a folder, the others on the tab: the folder grows to its new minimum, no overlaps', () => {
    const d = deepFreeze({
      id: 'd', name: 'D', path: '/d', revision: 1,
      tabs: [{ id: 't1', name: 'One', root: { columns: 48, children: [
        folder('P', [tile('i1'), tile('i2')], p(0, 0, 4, 4), { itemSizing: 'own' }),
        tile('L', p(4, 0, 4, 4), 'large'), tile('n', p(0, 4)), tile('m', p(10, 0))
      ] } }]
    } as LayoutDashboard);
    const all = new Set(['d', 't1', 'P', 'i1', 'i2', 'L', 'n', 'm']);
    const wasMin = folderMinCells(folderIn(d, 'P'));
    const r = groupIntoNewFolder(d, ['i2', 'L', 'm'], all);
    expect(order(r.dashboard, 'P')).toEqual(['i1', r.folderId]);
    expect(order(r.dashboard, r.folderId)).toEqual(['i2', 'L', 'm']);
    expect(root(r.dashboard).map((x) => x.id)).toEqual(['P', 'n']);
    const P = folderIn(r.dashboard, 'P');
    // A sub-folder holding a Large tile needs more room open: P's box is raised to its minimum.
    const min = folderMinCells(P);
    expect(min.w > wasMin.w || min.h > wasMin.h).toBe(true);
    expect(P.placement!.w).toBeGreaterThanOrEqual(min.w);
    expect(P.placement!.h).toBeGreaterThanOrEqual(min.h);
    expect(() => assertGridNoOverlap({ columns: 48, children: root(r.dashboard) })).not.toThrow();
  });
  it('at the right edge the box shifts left over the items there and pushes them below', () => {
    const d = deepFreeze({
      id: 'd', name: 'D', path: '/d', revision: 1,
      tabs: [{ id: 't1', name: 'One', root: { columns: 48, children: [
        tile('w', p(18, 0)), tile('v', p(20, 0)), tile('e', p(22, 0))
      ] } }]
    } as LayoutDashboard);
    const r = groupIntoNewFolder(d, ['e'], new Set(['d', 't1', 'w', 'v', 'e']));
    const kids = root(r.dashboard);
    expect(node(kids, r.folderId).placement).toEqual({ x: 36, y: 0, w: 12, h: 8 });
    for (const id of ['w', 'v']) expect(node(kids, id).placement!.y).toBe(8);
    expect(() => assertGridNoOverlap({ columns: 48, children: kids })).not.toThrow();
  });
  it('a mixed tab-and-folder group leaves no overlaps on the tab', () => {
    const r = groupIntoNewFolder(dash(), ['a', 'L', 'x', 'z'], ALL);
    expect(() => assertGridNoOverlap({ columns: 48, children: root(r.dashboard) })).not.toThrow();
    expect(order(r.dashboard, r.folderId)).toEqual(['a', 'L', 'x', 'z']);
    expect(order(r.dashboard, 'f1')).toEqual(['y', 'f2']);
    expect(order(r.dashboard, 'f2')).toEqual([]);
  });
});

// 3.2: a folder made in HOPS shows each item at its own size (itemSizing 'own'); a 3.1 folder (no
// itemSizing) keeps one size. Discovery promote is the server's (TestPromote_CreatesOwnSizedFolder).
describe('new folder, merge and promote write itemSizing own', () => {
  it('a new folder (the dialog\'s blank folder) is own', () => {
    expect(blankFolder().itemSizing).toBe('own');
  });
  it('a merge on the tab and inside a folder makes an own folder', () => {
    const onTab = mergeIntoNewFolder(dash(), ['L'], 'a', ALL);
    expect(node(root(onTab.dashboard), onTab.folderId)).toMatchObject({ itemSizing: 'own' });
    const inside = mergeIntoNewFolder(dash(), ['y'], 'x', ALL);
    expect(folderIn(inside.dashboard, 'f1').content.children[0]).toMatchObject({ itemSizing: 'own' });
  });
  it('a Large tile merged into a default new folder on the tab: its box is at least its minimum (Large items)', () => {
    const r = mergeIntoNewFolder(dash(), ['L'], 'a', ALL);
    const f = node(root(r.dashboard), r.folderId) as FolderNode;
    expect(folderMinCells(f)).toEqual({ w: 10, h: 12 });
    expect(f.placement!.w).toBeGreaterThanOrEqual(10);
    expect(f.placement!.h).toBeGreaterThanOrEqual(12);
  });
  it('inside an own folder the new sub-folder takes the target\'s size (it is drawn at its own size there)', () => {
    const d = deepFreeze({
      id: 'd', name: 'D', path: '/d', revision: 1,
      tabs: [{ id: 't1', name: 'One', root: { columns: 48, children: [
        folder('P', [tile('i1'), tile('i2', undefined, 'large'), tile('i3', undefined, 'small')], p(0, 0, 12, 12), { itemSizing: 'own' })
      ] } }]
    } as LayoutDashboard);
    const r = mergeIntoNewFolder(d, ['i3'], 'i2', new Set(['d', 't1', 'P', 'i1', 'i2', 'i3']));
    expect(folderIn(r.dashboard, 'P').content.children[1]).toMatchObject({ size: 'large', itemSizing: 'own' });
  });
});

describe('tab-level helpers', () => {
  it('resolveContainer says whether a container is a tab or a folder', () => {
    expect(resolveContainer(dash(), { tabId: 't1' }).kind).toBe('tab');
    expect(resolveContainer(dash(), { tabId: 't1', folderId: 'f2' }).kind).toBe('folder');
  });
  it('only items on the tab resize', () => {
    expect(() => resizedPlacement(dash(), 'x', 4, 4)).toThrow(TreeOpError);
  });
  it('a folder is no longer grown to fit its contents: it resizes down to bar + padding + one item + page bar', () => {
    // Medium contents (geometry.minOpenFolderCells): 4 cells + the 18 px padding at the narrowest cell
    // wide (6), and 4 cells + 4 rows for the 40 px bar, 24 px tab allowance, 18 px padding and 32 px
    // page bar high (8): 3.1's 3 x 4 doubled — plus one cell each way, as f1 holds a folder (ruling E:
    // room for it open with a row of its tiles) — and across, never narrower than that folder's title
    // bar (11 cells, NESTED_BAR_MIN_CELLS, batch D2) and the padding: 13.
    expect(resizedPlacement(dash(), 'f1', 1, 1)).toEqual({ x: 0, y: 12, w: 13, h: 9 });
  });
  it('firstFreeCell is grid only', () => {
    expect(firstFreeCell({ columns: 48, children: [tile('a', p(0, 0))] }, 4, 4)).toEqual(p(2, 0));
  });
});

// the minimum is the folder's LARGEST contents size (its own or any sub-folder's), and a
// folder whose contents size went up grows to that minimum, pushing its neighbours aside.
describe('the minimum at the largest contents size', () => {
  /** t1: f1 (Small contents, at its Small minimum 4 x 6) holding sub-folder f2 (contents `inner`), tile `below` under it. */
  function small(inner: 'small' | 'large', columns = 48): LayoutDashboard {
    return deepFreeze({
      id: 'd', name: 'D', path: '/d', revision: 1,
      tabs: [{ id: 't1', name: 'One', root: { columns, children: [
        folder('f1', [tile('x'), folder('f2', [tile('z')], undefined, { contentSize: inner })], p(0, 0, 2, 3), { contentSize: 'small' }),
        tile('below', p(0, 3))
      ] } }]
    } as LayoutDashboard);
  }
  const at = (d: LayoutDashboard, id: string) => (d.tabs[0].root.children.find((n) => n.id === id) as LayoutNode).placement;

  it('resizing stops at the room a sub-folder needs open (Large contents: 10 x 12, plus its chrome: 11 x 13; its bar: 13 across)', () => {
    expect(resizedPlacement(small('large'), 'f1', 1, 1)).toEqual({ x: 0, y: 0, w: 13, h: 13 });
    expect(resizedPlacement(small('small'), 'f1', 1, 1)).toEqual({ x: 0, y: 0, w: 13, h: 7 });
  });

  it('fitFolderMinimum grows a box below its minimum and pushes the neighbours aside; a box that fits is untouched', () => {
    const d = small('large');
    const r = fitFolderMinimum(d, 'f2'); // any folder inside: its tab-level folder is fitted
    expect(at(r, 'f1')).toEqual({ x: 0, y: 0, w: 13, h: 13 });
    const b = at(r, 'below')!; // pushed directly below the grown box, clear of it
    expect(b).not.toEqual(p(0, 3));
    expect(b.x >= 13 || b.y >= 13).toBe(true);
    const ok = fitFolderMinimum(small('small'), 'f1');
    expect(fitFolderMinimum(ok, 'f1')).toBe(ok);
  });

  it('no room across the tab: refused with a reason, nothing changed', () => {
    const d = small('large', 8);
    expect(() => fitFolderMinimum(d, 'f1')).toThrow(TreeOpError);
    expect(() => fitFolderMinimum(d, 'f1')).toThrow(/room/);
  });
});

// An open folder box is never below its minimum. (a) A new folder's default box is raised to
// its minimum; (b) moving a folder (or contents) whose subtree has a larger contents size into a folder
// grows the receiving tab-level open box to the new minimum, pushing its neighbours by the push-aside rules, in
// the SAME operation (one undo step); no room across the tab is refused with the reason.
describe('the receiving open box grows to the new minimum', () => {
  /** t1: f1 (Medium contents, at its Medium minimum 6 x 8) with tile x; tile `below` under it; G (Large contents) on the tab. */
  function d7(columns = 48): LayoutDashboard {
    return deepFreeze({
      id: 'd', name: 'D', path: '/d', revision: 1,
      tabs: [
        { id: 't1', name: 'One', root: { columns, children: [
          folder('f1', [tile('x')], p(0, 0, 3, 4)),
          tile('below', p(0, 4)),
          folder('G', [tile('g1')], p(columns >= 16 ? 10 : 0, columns >= 16 ? 0 : 6, 5, 6), { contentSize: 'large' })
        ] } },
        { id: 't2', name: 'Two', root: { columns, children: [
          folder('H', [folder('Hs', [tile('h1')], undefined, { contentSize: 'large' })], p(0, 0, 5, 6))
        ] } }
      ]
    } as LayoutDashboard);
  }
  const ALL7 = new Set(['d', 't1', 't2', 'f1', 'x', 'below', 'G', 'g1', 'H', 'Hs', 'h1']);
  const at = (d: LayoutDashboard, id: string, t = 't1') => (root(d, t).find((n) => n.id === id) as LayoutNode).placement;
  const clear = (d: LayoutDashboard) => {
    const b = at(d, 'below')!;
    expect(b).not.toEqual(p(0, 4));
    expect(b.x >= 13 || b.y >= 13).toBe(true);
  };

  it('moving a Large-contents folder from the tab into a Medium folder grows that folder to 10 x 12 and pushes', () => {
    const r = moveBetween(d7(), ['G'], { tabId: 't1', folderId: 'f1' }, 1);
    expect(order(r, 'f1')).toEqual(['x', 'G']);
    expect(at(r, 'f1')).toEqual({ x: 0, y: 0, w: 13, h: 13 });
    clear(r);
  });
  it('moving a sub-folder with Large contents out of another tab\'s folder grows the receiving box', () => {
    const r = moveBetween(d7(), ['Hs'], { tabId: 't1', folderId: 'f1' }, 0);
    expect(at(r, 'f1')).toEqual({ x: 0, y: 0, w: 13, h: 13 });
    clear(r);
  });
  it('copy and paste grow it the same way', () => {
    expect(at(copyNodes(d7(), ['G'], { tabId: 't1', folderId: 'f1' }, 0, ALL7).dashboard, 'f1')).toEqual({ x: 0, y: 0, w: 13, h: 13 });
    const snap = [folderIn(d7(), 'Hs')];
    expect(at(pasteSnapshot(d7(), snap, { tabId: 't1', folderId: 'f1' }, 0, ALL7).dashboard, 'f1')).toEqual({ x: 0, y: 0, w: 13, h: 13 });
  });
  it('a NEW folder with Large contents inserted into a folder grows it', () => {
    const fresh = folder('n', [], undefined, { contentSize: 'large' }) as LayoutNode;
    expect(at(insertNode(d7(), fresh, { tabId: 't1', folderId: 'f1' }, 0), 'f1')).toEqual({ x: 0, y: 0, w: 13, h: 13 });
  });
  it('moving into a sub-folder grows the TAB-LEVEL folder that holds it', () => {
    const d = deepFreeze({
      ...d7(),
      tabs: [{ id: 't1', name: 'One', root: { columns: 48, children: [
        folder('f1', [folder('f2', [tile('z')])], p(0, 0, 3, 4)),
        folder('G', [tile('g1')], p(10, 0, 5, 6), { contentSize: 'large' })
      ] } }]
    } as LayoutDashboard);
    expect(at(moveBetween(d, ['G'], { tabId: 't1', folderId: 'f2' }, 0), 'f1')).toEqual({ x: 0, y: 0, w: 14, h: 14 }); // two levels of chrome (across: the inner bar, 11, a level of chrome and the padding)
  });
  it('a move that does not raise the minimum leaves the box as it is (same placement)', () => {
    const r = moveBetween(d7(), ['below'], { tabId: 't1', folderId: 'f1' }, 0);
    expect(at(r, 'f1')).toEqual(p(0, 0, 3, 4));
  });
  it('no room across the tab: refused with the reason; nothing changes', () => {
    const d = d7(8); // 8 columns: a Large-contents folder needs 10
    expect(() => moveBetween(d, ['G'], { tabId: 't1', folderId: 'f1' }, 0)).toThrow(TreeOpError);
    expect(() => moveBetween(d, ['G'], { tabId: 't1', folderId: 'f1' }, 0)).toThrow(/room/);
  });
  it('merging onto a tile inside a folder with a Large-contents folder grows the tab-level box', () => {
    const r = mergeIntoNewFolder(d7(), ['G'], 'x', ALL7);
    expect(at(r.dashboard, 'f1')).toEqual({ x: 0, y: 0, w: 14, h: 14 }); // the new folder, holding G: two levels
    clear(r.dashboard);
  });
  it('merging on the tab: the new folder\'s box is its default raised to its minimum', () => {
    const r = mergeIntoNewFolder(d7(), ['G'], 'below', ALL7);
    expect(at(r.dashboard, r.folderId)).toMatchObject({ w: 13, h: 13 }); // 12 x 8 default; G open inside: 13 high, and its bar: 13 across
  });
  it('a folder moved out of a folder onto the tab takes a box no smaller than its minimum; a smaller one is refused', () => {
    expect(() => moveBetween(d7(), ['Hs'], { tabId: 't1' }, [p(16, 0, 6, 4)])).toThrow(/at least 10 x 12/);
    const r = moveBetween(d7(), ['Hs'], { tabId: 't1' }, [p(16, 0, 6, 8)]);
    expect(at(r, 'Hs')).toEqual(p(16, 0, 6, 8));
  });
});

describe('mergeIntoNewFolder: New item size', () => {
  const two = (extra: object = {}) => ({
    id: 'd', name: 'D', path: '/d', revision: 1, ...extra,
    tabs: [{ id: 't1', name: 'One', root: { columns: 48, children: [tile('a', p(0, 0)), tile('c', p(4, 0))] } }]
  }) as unknown as LayoutDashboard;
  const ids = new Set(['d', 't1', 'a', 'c']);
  it("on a tab the new folder is closed at the dashboard's New item size; contents stay Medium, own sizes", () => {
    const r = mergeIntoNewFolder(two({ newItemSize: 'large' }), ['c'], 'a', ids);
    const f = findFolder(r.dashboard, r.folderId);
    expect(f.size).toBe('large');
    expect(f.contentSize).toBe('medium');
    expect(f.itemSizing).toBe('own');
    expect(f.placement).toMatchObject({ w: 24, h: 16 });
  });
  it("inside a folder the setting is not used: the parent's sizing decides", () => {
    const inFolder = (over: Partial<FolderNode>) => ({
      id: 'd', name: 'D', path: '/d', revision: 1, newItemSize: 'large',
      tabs: [{ id: 't1', name: 'One', root: { columns: 48, children: [
        folder('f', [tile('a', undefined, 'small'), tile('c', undefined, 'small')], p(0, 0, 8, 6), over)
      ] } }]
    }) as unknown as LayoutDashboard;
    const fids = new Set(['d', 't1', 'f', 'a', 'c']);
    // A one-size folder: the new folder is its contents size, whatever the setting.
    let r = mergeIntoNewFolder(inFolder({ itemSizing: 'one', contentSize: 'small' }), ['c'], 'a', fids);
    let f = findFolder(r.dashboard, r.folderId);
    expect([f.size, f.contentSize, f.itemSizing]).toEqual(['small', 'small', 'own']);
    // An own-size folder: it takes the target's size.
    r = mergeIntoNewFolder(inFolder({ itemSizing: 'own' }), ['c'], 'a', fids);
    f = findFolder(r.dashboard, r.folderId);
    expect([f.size, f.contentSize]).toEqual(['small', 'small']);
  });
  it('missing = Medium, as before', () => {
    const r = mergeIntoNewFolder(two(), ['c'], 'a', ids);
    const f = findFolder(r.dashboard, r.folderId);
    expect([f.size, f.contentSize]).toEqual(['medium', 'medium']);
    expect(f.placement).toMatchObject({ w: 12, h: 8 });
  });
});

function findFolder(d: LayoutDashboard, id: string): FolderNode {
  const walk = (kids: LayoutNode[]): FolderNode | undefined => {
    for (const k of kids) {
      if (k.kind !== 'folder') continue;
      if (k.id === id) return k;
      const r = walk(k.content.children);
      if (r) return r;
    }
  };
  for (const t of d.tabs) {
    const r = walk(t.root.children);
    if (r) return r;
  }
  throw new Error('no folder ' + id);
}

describe('extractFolder (Extract and delete)', () => {
  const place = (d: LayoutDashboard, id: string): Placement => {
    const walk = (c: LayoutNode[]): LayoutNode | undefined => {
      for (const n of c) {
        if (n.id === id) return n;
        if (n.kind === 'folder') { const r = walk(n.content.children); if (r) return r; }
      }
      return undefined;
    };
    return walk(root(d))!.placement as Placement;
  };
  const noOverlap = (d: LayoutDashboard) => treeOps.assertGridNoOverlap(d.tabs[0].root);

  it('on a tab: the items land near the folder\'s old place, none overlapping, a folder inside kept whole (minimised)', () => {
    const r = extractFolder(dash(), 'f1');
    expect(root(r).find((n) => n.id === 'f1')).toBeUndefined();
    const f2 = root(r).find((n) => n.id === 'f2') as FolderNode;
    expect(f2.content.children.map((n) => n.id)).toEqual(['z']);
    expect(f2.display).toBe('collapsed');
    for (const id of ['x', 'y', 'f2']) {
      const at = place(r, id);
      expect(Math.abs(at.x - 0) + Math.abs(at.y - 12)).toBeLessThanOrEqual(24);
    }
    expect(place(r, 'x')).toMatchObject({ x: 0, y: 12, w: 4, h: 4 }); // the first takes the folder's corner
    noOverlap(r);
    expect(root(r).map((n) => n.id).sort()).toEqual(['L', 'a', 'f2', 'x', 'y']);
  });

  it('inside a parent folder: they take the folder\'s index, in their own order', () => {
    const d: LayoutDashboard = deepFreeze({
      id: 'd', name: 'D', path: '/d', revision: 1,
      tabs: [{ id: 't1', name: 'One', root: { columns: 48, children: [
        folder('P', [tile('p1'), folder('Q', [tile('q1'), tile('q2')]), tile('p2')], p(0, 0, 8, 6))
      ] } }]
    } as LayoutDashboard);
    const r = extractFolder(d, 'Q');
    expect(folderIn(r, 'P').content.children.map((n) => n.id)).toEqual(['p1', 'q1', 'q2', 'p2']);
    expect(folderIn(r, 'P').content.children.every((n) => !('placement' in n))).toBe(true);
  });

  it('no room: throws, naming both, and leaves the draft untouched', () => {
    const d = dash();
    // a 1-column tab cannot take a Medium tile (4 wide)
    const narrow: LayoutDashboard = { ...d, tabs: [{ id: 't1', name: 'One', root: { columns: 2, children: [
      folder('f', [tile('m1'), tile('m2')], { x: 0, y: 0, w: 2, h: 2 })
    ] } }] } as LayoutDashboard;
    expect(() => extractFolder(narrow, 'f')).toThrow(TreeOpError);
    expect(() => extractFolder(narrow, 'f')).toThrow("There isn't room in 'One' for everything in 'f' (2 tiles and folders).");
    expect(root(narrow).map((n) => n.id)).toEqual(['f']);
  });

  it('an empty folder is refused', () => {
    const d: LayoutDashboard = { ...dash(), tabs: [{ id: 't1', name: 'One', root: { columns: 48, children: [folder('e', [], p(0, 0, 4, 4))] } }] } as LayoutDashboard;
    expect(() => extractFolder(d, 'e')).toThrow(/empty/);
    expect(() => extractFolder(dash(), 'a')).toThrow(TreeOpError);
  });
});

describe('extractFolder: limits and bigger parents', () => {
  const place = (d: LayoutDashboard, id: string): Placement => root(d).find((n) => n.id === id)!.placement as Placement;
  const one = (children: LayoutNode[], cols = 48): LayoutDashboard => deepFreeze({
    id: 'd', name: 'D', path: '/d', revision: 1, tabs: [{ id: 't1', name: 'One', root: { columns: cols, children } }]
  } as LayoutDashboard);

  it('a parent folder that cannot grow to hold them: refused, naming parent and folder, draft untouched', () => {
    const big = (id: string) => tile(id, undefined, 'large');
    // P is a small folder (one-size Small contents) on a 12-column tab; Q holds Large tiles that would raise P's smallest open box past the tab.
    const d = one([
      folder('P', [folder('Q', [big('l1'), big('l2'), big('l3'), big('l4')], undefined, { contentSize: 'large' })], { x: 0, y: 0, w: 4, h: 4 }, { contentSize: 'small', itemSizing: 'own' })
    ], 6);
    let err: unknown;
    try { extractFolder(d, 'Q'); } catch (e) { err = e; }
    expect(err).toBeInstanceOf(TreeOpError);
    expect((err as Error).message).toBe("There isn't room in 'P' for everything in 'Q' (4 tiles and folders).");
    expect(folderIn(d, 'P').content.children.map((n) => n.id)).toEqual(['Q']);
  });

  it('a paged parent (many items): they take the folder\'s index in order, wherever its page is', () => {
    const kidsOf = Array.from({ length: 30 }, (_, i) => (i === 25 ? folder('Q', [tile('q1'), tile('q2'), tile('q3')]) : tile(`k${i}`)));
    const r = extractFolder(one([folder('P', kidsOf, p(0, 0, 8, 6))]), 'Q');
    const ids = folderIn(r, 'P').content.children.map((n) => n.id);
    expect(ids).toHaveLength(32);
    expect(ids.slice(24, 29)).toEqual(['k24', 'q1', 'q2', 'q3', 'k26']);
  });

  it('a full grid: the items land below, none overlapping, none lost', () => {
    const fill: LayoutNode[] = [];
    for (let y = 0; y < 3; y++) for (let x = 0; x < 6; x++) fill.push(tile(`t${x}-${y}`, { x: 4 * x, y: 4 * y, w: 4, h: 4 }));
    const r = extractFolder(one([...fill, folder('F', [tile('a1'), tile('a2'), tile('a3')], { x: 0, y: 12, w: 8, h: 6 })], 24), 'F');
    treeOps.assertGridNoOverlap(r.tabs[0].root);
    expect(root(r)).toHaveLength(21);
    for (const id of ['a1', 'a2', 'a3']) expect(place(r, id).y).toBeGreaterThanOrEqual(12);
  });
});
