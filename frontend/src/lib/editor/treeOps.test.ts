import { wireFixture } from '../../test/wireShape';
import { describe, it, expect } from 'vitest';
import { boxOf } from '$lib/layout/geometry';
// tabs are 48-column grids of placed items; folder contents are ordered lists
// with no placements (the ordered operations themselves are in treeOps.folders.test.ts).
// Placements here are written in 3.1's 24-column cells and doubled by `p` (3.2 converts every 3.1
// layout that way), so each case also checks that a converted layout edits exactly as it did.
import {
  TreeOpError, newNodeId, locate, isDescendant, moveNodes, copyNodes, mergeIntoNewFolder, insertNode,
  updateNode, deleteNodes, duplicateNode, resizeNode, reorderTabs, addTab, updateTab, deleteTab,
  firstFreeCell, pushAside, assertGridNoOverlap, setFolderOpen, duplicateTab
} from './treeOps';
import type { FolderItem, TreeDashboard, TreeItem, GridBox } from '../types/layout';
import pushCases from '../../../../backend/internal/configdoc/testdata/push_below_cases.json';
import freeCellCases from '../../../../backend/internal/api/testdata/first_free_cell_cases.json';

/** A placement in 3.1 cells, doubled onto the 48-column grid. */
const p = (x: number, y: number, w = 1, h = 1): GridBox => ({ x: 2 * x, y: 2 * y, w: 2 * w, h: 2 * h });
/** A placement as given, in 48-column cells (the pure grid mechanics). */
const q = (x: number, y: number, w = 1, h = 1): GridBox => ({ x, y, w, h });
/** A Medium tile's span (4 x 4 on 48 columns: 2 x 2 in 3.1 cells). */
const M = (x: number, y: number): GridBox => p(x, y, 2, 2);
/** A tile (Medium unless `size`); `pl` only on a tab. */
const tile = (id: string, pl?: GridBox, size?: string): TreeItem =>
  { const it = ({ kind: 'link', id, name: id, link: { url: 'http://x', statusCheck: false }, ...(size ? { size } : {}), ...(pl ? { placement: { x: pl.x, y: pl.y } } : {}) }) as unknown as TreeItem; return wireFixture(it, 'item', 'placement' in (it as object)); };
/** A box of any shape on the tab (the grid mechanics): a folder holds its whole box; a tile only its corner. */
const held = (id: string, pl?: GridBox): TreeItem =>
  { const it = ({ kind: 'folder', id, name: id, ...(pl ? { placement: pl } : {}), folder: { open: true, showTitle: true, stopsStatusChecks: false, items: [] } }) as unknown as TreeItem; return wireFixture(it, 'item', 'placement' in (it as object)); };
const folder = (id: string, pl: GridBox | undefined, children: TreeItem[] = [], over: Omit<Partial<FolderItem>, 'folder'> & { folder?: Partial<FolderItem['folder']> } = {}): FolderItem => { const it = ({
  kind: 'folder', id, name: id, size: 'medium',
  ...(pl ? { placement: pl } : {}), ...over, folder: { open: true, contentSize: 'medium', items: children, showTitle: true, stopsStatusChecks: false, ...over.folder }
}) as FolderItem; return wireFixture(it, 'item', 'placement' in (it as object)); };
function deepFreeze<T>(o: T): T {
  if (o && typeof o === 'object' && !Object.isFrozen(o)) {
    Object.freeze(o);
    Object.values(o as object).forEach(deepFreeze);
  }
  return o;
}
/** 48 columns, Medium tiles 4 x 4; f1 holds [x, f2 [y]] in order. */
function dash(): TreeDashboard {
  return deepFreeze(wireFixture({
    id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
    tabs: [
      {
        id: 't1', name: 'One', stopsStatusChecks: false,
        items: [
            tile('a', M(0, 0)), tile('b', M(6, 0)), tile('c', M(12, 4)),
            folder('f1', p(0, 6, 8, 6), [tile('x'), folder('f2', undefined, [tile('y')])])
          ]
      },
      { id: 't2', name: 'Two', stopsStatusChecks: false, items: [tile('z', M(10, 10))] }
    ]
  } as unknown as TreeDashboard) as TreeDashboard);
}
const rootOf = (d: TreeDashboard, t = 't1'): TreeItem[] => d.tabs.find((x) => x.id === t)!.items;
const byId = (kids: TreeItem[], id: string) => kids.find((k) => k.id === id)!;
function allNodeIds(d: TreeDashboard): string[] {
  const out: string[] = [];
  const walk = (cs: TreeItem[]) => cs.forEach((n) => { out.push(n.id); if (n.kind === 'folder') walk(n.folder.items); });
  d.tabs.forEach((t) => walk(t.items));
  return out;
}

describe('ids and lookup', () => {
  it('newNodeId is prefixed and unique', () => {
    const a = newNodeId('tile'), b = newNodeId('tile');
    expect(a).toMatch(/^tile-./);
    expect(newNodeId('folder')).toMatch(/^folder-/);
    expect(newNodeId('tab')).toMatch(/^tab-/);
    expect(a).not.toBe(b);
  });
  it('locate finds nested nodes', () => {
    const d = dash();
    expect(locate(d, 'y')).toEqual({ tabId: 't1', folderChain: ['f1', 'f2'], index: 0 });
    expect(locate(d, 'z')).toEqual({ tabId: 't2', folderChain: [], index: 0 });
    expect(locate(d, 'nope')).toBeUndefined();
  });
  it('isDescendant', () => {
    const d = dash();
    expect(isDescendant(d, 'f1', 'y')).toBe(true);
    expect(isDescendant(d, 'f2', 'x')).toBe(false);
    expect(isDescendant(d, 'f1', 'f1')).toBe(false);
  });
});

describe('moveNodes', () => {
  it('moves within a tab, other placements untouched (gaps persist)', () => {
    const d = dash();
    const r = moveNodes(d, ['a'], { tabId: 't1' }, [M(18, 18)]);
    expect(boxOf(byId(rootOf(r), 'a') as never)).toEqual(M(18, 18));
    expect(boxOf(byId(rootOf(r), 'b') as never)).toEqual(M(6, 0));
    expect(boxOf(byId(rootOf(r), 'c') as never)).toEqual(M(12, 4));
    expect(rootOf(r).filter((n) => n.id === 'a')).toHaveLength(1);
  });
  it('moves across tabs and into folders, keeping others', () => {
    const d = dash();
    const r = moveNodes(d, ['a', 'b'], { tabId: 't2' }, [M(0, 0), M(2, 0)]);
    expect(rootOf(r, 't2').map((n) => n.id).sort()).toEqual(['a', 'b', 'z']);
    expect(boxOf(byId(rootOf(r, 't2'), 'z') as never)).toEqual(M(10, 10));
    expect(boxOf(byId(rootOf(r), 'c') as never)).toEqual(M(12, 4));
    const r2 = moveNodes(d, ['c'], { tabId: 't1', folderId: 'f2' }, []);
    expect(locate(r2, 'c')).toEqual({ tabId: 't1', folderChain: ['f1', 'f2'], index: 1 });
    expect('placement' in (r2.tabs[0].items.find((n) => n.id === 'f1') as FolderItem).folder.items[1]).toBe(false);
  });
  it('rejects a folder into itself or its descendant', () => {
    const d = dash();
    expect(() => moveNodes(d, ['f1'], { tabId: 't1', folderId: 'f1' }, [p(0, 0)])).toThrow(TreeOpError);
    expect(() => moveNodes(d, ['f1'], { tabId: 't1', folderId: 'f2' }, [p(0, 0)])).toThrow(TreeOpError);
  });
  it('rejects placing outside the grid, fractional cells, unknown ids, mismatched lengths', () => {
    const d = dash();
    expect(() => moveNodes(d, ['a'], { tabId: 't1' }, [p(23, 0, 2, 2)])).toThrow(TreeOpError);
    expect(() => moveNodes(d, ['a'], { tabId: 't1' }, [p(-1, 0)])).toThrow(TreeOpError);
    expect(() => moveNodes(d, ['a'], { tabId: 't1' }, [p(18.5, 18)])).toThrow(TreeOpError);
    expect(() => moveNodes(d, ['nope'], { tabId: 't1' }, [p(0, 0)])).toThrow(TreeOpError);
    expect(() => moveNodes(d, ['a'], { tabId: 'zz' }, [p(0, 0)])).toThrow(TreeOpError);
    expect(() => moveNodes(d, ['a', 'b'], { tabId: 't1' }, [p(0, 0)])).toThrow(TreeOpError);
  });
});

describe('copyNodes / duplicateNode', () => {
  it('deep-copies with ids unique document-wide (same folder twice)', () => {
    const d = dash();
    const all = new Set(allNodeIds(d));
    const r1 = copyNodes(d, ['f1'], { tabId: 't2' }, [p(0, 0, 8, 6)], all);
    const r2 = copyNodes(r1.dashboard, ['f1'], { tabId: 't2' }, [p(8, 0, 8, 6)], all);
    const ids = allNodeIds(r2.dashboard);
    expect(new Set(ids).size).toBe(ids.length);
    const added = ids.filter((i) => !all.has(i));
    expect(added).toHaveLength(8); // (f1,x,f2,y) twice
    expect(r1.newIds).toHaveLength(1);
    expect(all.has(r1.newIds[0])).toBe(false);
    // copy is deep: same shape
    const copy = byId(rootOf(r2.dashboard, 't2'), r1.newIds[0]) as FolderItem;
    expect(copy.folder.items).toHaveLength(2);
    expect(boxOf(copy as never)).toEqual(p(0, 0, 8, 6));
  });
  it('avoids ids already in allIds even if generator collides', () => {
    const d = dash();
    const r = copyNodes(d, ['a', 'b'], { tabId: 't2' }, [M(0, 0), M(2, 0)], new Set(allNodeIds(d)));
    expect(new Set(r.newIds).size).toBe(2);
  });
  it('duplicateNode places the copy at the first free cell of the same container', () => {
    const d = dash();
    const r = duplicateNode(d, 'a', new Set(allNodeIds(d)));
    const copy = byId(rootOf(r.dashboard), r.newId);
    expect(boxOf(copy as never)).toEqual(M(2, 0));
    expect(copy.kind).toBe('link');
    const r2 = duplicateNode(d, 'y', new Set(allNodeIds(d)));
    expect(locate(r2.dashboard, r2.newId)).toEqual({ tabId: 't1', folderChain: ['f1', 'f2'], index: 1 });
  });
  it("Task 139: a note's copy keeps where its tail, pin and fold go, and its droop", () => {
    const d = dash();
    const look = { shape: 'pinned', noteTail: 'centre', notePinAt: 'right', noteDroop: true, noteFold: 'left' };
    const withLook = updateNode(d, 'a', { kind: 'note', ...look } as Partial<TreeItem>);
    const r = duplicateNode(withLook, 'a', new Set(allNodeIds(withLook)));
    expect(byId(rootOf(r.dashboard), r.newId)).toMatchObject(look);
  });
});

describe('mergeIntoNewFolder', () => {
  it('builds a minimised Medium folder at the target: [target, ...dragged] in order, no placements', () => {
    const d = dash();
    const r = mergeIntoNewFolder(d, ['b', 'a'], 'c', new Set(allNodeIds(d)));
    const f = byId(rootOf(r.dashboard), r.folderId) as FolderItem;
    expect(f).toMatchObject({ kind: 'folder', name: 'New folder', folder: { open: false, itemSizing: 'own', shape: 'folder-flat', showTitle: true, stopsStatusChecks: false }, size: 'medium' });
    expect(f.folder.contentSize).toBeUndefined(); // decision 4: a folder made with its items at their own size keeps no one size for them
    expect(boxOf(f as never)).toEqual({ x: 24, y: 8, w: 12, h: 8 }); // the default open box of a Medium folder
    expect(f.folder.items.map((c) => c.id)).toEqual(['c', 'b', 'a']);
    expect(f.folder.items.every((c) => !('placement' in c))).toBe(true);
    expect(locate(r.dashboard, 'a')!.folderChain).toEqual([r.folderId]);
    expect(rootOf(r.dashboard).some((n) => n.id === 'c')).toBe(false);
    expect(boxOf(byId(rootOf(r.dashboard), 'f1') as never)).toEqual(p(0, 6, 8, 6));
  });
  it('any number of members: the same box (the folder pages its contents)', () => {
    const d = dash();
    const r = mergeIntoNewFolder(d, ['a', 'b', 'x', 'z', 'y'], 'c', new Set(allNodeIds(d)));
    const f = byId(rootOf(r.dashboard), r.folderId) as FolderItem;
    expect(boxOf(f as never)).toMatchObject({ w: 12, h: 8 });
    expect(f.folder.items.map((n) => n.id)).toEqual(['c', 'a', 'b', 'x', 'z', 'y']);
  });
  it('rejects bad input', () => {
    const d = dash();
    const ALL = new Set(allNodeIds(d));
    expect(() => mergeIntoNewFolder(d, ['c'], 'c', ALL)).toThrow(TreeOpError);
    expect(() => mergeIntoNewFolder(d, ['a'], 'f1', ALL)).toThrow(TreeOpError);
    expect(() => mergeIntoNewFolder(d, ['f1'], 'y', ALL)).toThrow(TreeOpError);
    expect(() => mergeIntoNewFolder(d, ['nope'], 'c', ALL)).toThrow(TreeOpError);
  });
  it('each member keeps its own size inside (shown at it: the box holds its Large one)', () => {
    const d = deepFreeze({
      id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
      tabs: [{ id: 't', name: 'T', stopsStatusChecks: false, items: [tile('a', p(10, 10, 4, 4), 'large'), tile('b', p(0, 0, 1, 1), 'small')] }]
    } as TreeDashboard);
    const r = mergeIntoNewFolder(d, ['b'], 'a', new Set(['a', 'b']));
    const f = r.dashboard.tabs[0].items.find((n) => n.id === r.folderId) as FolderItem;
    // 12 wide (3 x Medium), and 12 high: an own-size folder's minimum holds its Large item (10 x 12).
    expect(boxOf(f as never)).toEqual({ x: 20, y: 20, w: 12, h: 12 });
    expect(f.folder.items.map((c) => (c as { size?: string }).size)).toEqual(['large', 'small']);
  });
});

describe('merge safety', () => {
  const ids = (d: TreeDashboard) => new Set(allNodeIds(d));
  it('rejects a dragged folder together with its own descendant', () => {
    const d = dash();
    expect(() => mergeIntoNewFolder(d, ['f1', 'y'], 'c', ids(d))).toThrow(TreeOpError);
    expect(() => mergeIntoNewFolder(d, ['y', 'f1'], 'c', ids(d))).toThrow(TreeOpError);
  });
  it('keeps the folder inside the grid at the right edge', () => {
    const d = deepFreeze({
      id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
      tabs: [{ id: 't', name: 'T', stopsStatusChecks: false, items: [tile('a', M(22, 0)), tile('b', M(0, 0)), tile('c', M(0, 10)), tile('n', p(18, 0, 4, 4))] }]
    } as TreeDashboard);
    const r = mergeIntoNewFolder(d, ['b', 'c'], 'a', ids(d));
    const root = r.dashboard.tabs[0].items;
    const f = root.find((x) => x.id === r.folderId)!;
    expect(boxOf(f as never)).toEqual({ x: 36, y: 0, w: 12, h: 8 });
    const n = root.find((x) => x.id === 'n')!;
    expect(n.placement!.x === 36 && n.placement!.y === 0).toBe(false); // pushed off the footprint
    expect(() => assertGridNoOverlap(root)).not.toThrow();
  });
  it('new folder id avoids allIds', () => {
    const d = dash();
    const r = mergeIntoNewFolder(d, ['a'], 'c', ids(d));
    expect(ids(d).has(r.folderId)).toBe(false);
  });
});

describe('grid overlap contract', () => {
  const ids = (d: TreeDashboard) => new Set(allNodeIds(d));
  const root = (d: TreeDashboard) => d.tabs[0].items;
  it('moveNodes refuses an overlap without push, succeeds with pushAside', () => {
    const d = dash();
    expect(() => moveNodes(d, ['c'], { tabId: 't1' }, [M(6, 0)])).toThrow('That space is taken');
    const push = pushAside(root(d), new Set(['c']), M(6, 0));
    const r = moveNodes(d, ['c'], { tabId: 't1' }, [M(6, 0)], push);
    expect(boxOf(byId(rootOf(r), 'c') as never)).toEqual(M(6, 0));
    expect(byId(rootOf(r), 'b').placement).not.toEqual(M(6, 0));
    expect(() => assertGridNoOverlap(r.tabs[0].items)).not.toThrow();
  });
  it('copyNodes refuses an overlap without push, succeeds with it', () => {
    const d = dash();
    expect(() => copyNodes(d, ['c'], { tabId: 't1' }, [M(0, 0)], ids(d))).toThrow('That space is taken');
    const push = pushAside(root(d), new Set(), M(0, 0));
    const r = copyNodes(d, ['c'], { tabId: 't1' }, [M(0, 0)], ids(d), push);
    expect(() => assertGridNoOverlap(r.dashboard.tabs[0].items)).not.toThrow();
  });
  it('insertNode refuses an overlap without push, succeeds with it', () => {
    const d = dash();
    expect(() => insertNode(d, tile('n', M(0, 0)), { tabId: 't1' }, M(0, 0))).toThrow('That space is taken');
    const push = pushAside(root(d), new Set(), M(0, 0));
    const r = insertNode(d, tile('n', M(0, 0)), { tabId: 't1' }, M(0, 0), push);
    expect(() => assertGridNoOverlap(r.tabs[0].items)).not.toThrow();
  });
  it('resizeNode into a neighbour is refused without push', () => {
    const d = moveNodes(dash(), ['c'], { tabId: 't1' }, [M(10, 6)]); // c beside f1
    expect(() => resizeNode(d, 'f1', 28, 12)).toThrow('That space is taken');
    const push = pushAside(root(d), new Set(['f1']), p(0, 6, 14, 6));
    const r = resizeNode(d, 'f1', 28, 12, push);
    expect(boxOf(byId(rootOf(r), 'f1') as never)).toEqual(p(0, 6, 14, 6));
    expect(() => assertGridNoOverlap(r.tabs[0].items)).not.toThrow();
  });
});

describe('insert/update/delete', () => {
  it('insertNode adds with the given placement on a tab, at an index in a folder; ids must be new', () => {
    const d = dash();
    const r = insertNode(d, tile('n', M(0, 0)), { tabId: 't1' }, M(16, 16));
    expect(boxOf(byId(rootOf(r), 'n') as never)).toEqual(M(16, 16));
    const r2 = insertNode(d, tile('n'), { tabId: 't1', folderId: 'f1' }, 1);
    expect(locate(r2, 'n')).toEqual({ tabId: 't1', folderChain: ['f1'], index: 1 });
    expect(() => insertNode(d, tile('a', M(0, 0)), { tabId: 't1' }, M(0, 0))).toThrow(TreeOpError);
    const nested = folder('nf', M(0, 0), [tile('z')]); // z exists in another tab
    expect(() => insertNode(d, nested, { tabId: 't1' }, p(16, 16, 4, 4))).toThrow(TreeOpError);
    const dup = folder('nf2', M(0, 0), [tile('q'), tile('q')]);
    expect(() => insertNode(d, dup, { tabId: 't1' }, p(16, 16, 4, 4))).toThrow(TreeOpError);
  });
  it('updateNode patches and refuses id/kind changes', () => {
    const d = dash();
    for (const bad of [{ id: 'y' }, { kind: 'tile' }, { placement: p(0, 0) }, { folder: { items: [] } }]) {
      expect(() => updateNode(d, 'y', bad as unknown as Partial<TreeItem>)).toThrow(TreeOpError);
    }
    const r = updateNode(d, 'y', { name: 'renamed' } as Partial<TreeItem>);
    const y = byId(((byId((byId(rootOf(r), 'f1') as FolderItem).folder.items, 'f2')) as FolderItem).folder.items, 'y');
    expect(y.name).toBe('renamed');
    expect(() => updateNode(d, 'y', { id: 'q' } as Partial<TreeItem>)).toThrow(TreeOpError);
    expect(() => updateNode(d, 'nope', {})).toThrow(TreeOpError);
  });
  it('deleteNodes removes without shifting others', () => {
    const d = dash();
    const r = deleteNodes(d, ['a', 'y']);
    expect(locate(r, 'a')).toBeUndefined();
    expect(locate(r, 'y')).toBeUndefined();
    expect(boxOf(byId(rootOf(r), 'b') as never)).toEqual(M(6, 0));
    expect(() => deleteNodes(d, ['nope'])).toThrow(TreeOpError);
  });
  // Task 169 Q5: the database check's advice for two items sharing an internal name must be true.
  // Deleting one of them in edit mode (Delete tile, deleteNodes by id) deletes BOTH, wherever they
  // sit on the dashboard; changing one (updateNode by id) changes both. The check's words say so.
  it('two items with the same internal name: deleting one deletes both, changing one changes both', () => {
    const d = deepFreeze({
      ...dash(),
      tabs: [
        { id: 't1', name: 'One', stopsStatusChecks: false, items: [tile('a', M(0, 0)), folder('f1', p(0, 6, 8, 6), [tile('dup')])] },
        { id: 't2', name: 'Two', stopsStatusChecks: false, items: [tile('dup', M(10, 10))] }
      ]
    } as TreeDashboard);
    const r = deleteNodes(d, ['dup']);
    expect(allNodeIds(r).filter((id) => id === 'dup')).toEqual([]);
    expect(allNodeIds(r)).toContain('a');
    const u = updateNode(d, 'dup', { name: 'renamed' } as Partial<TreeItem>);
    const names: string[] = [];
    const walk = (cs: TreeItem[]) => cs.forEach((n) => { if (n.id === 'dup') names.push(n.name ?? ''); if (n.kind === 'folder') walk(n.folder.items); });
    u.tabs.forEach((t) => walk(t.items));
    expect(names).toEqual(['renamed', 'renamed']);
  });
});

describe('resizeNode', () => {
  it('a tile is never resized: its Size sets its span', () => {
    expect(() => resizeNode(dash(), 'a', 12, 8)).toThrow(/Size/);
  });
  it('a folder clamps to the columns and never shrinks below its bar, padding, one item and the page bar', () => {
    const d = dash();
    const r = resizeNode(d, 'f1', 16, 2);
    // geometry.folderMinCells: Medium (6 x 8, with the tab allowance, at the reference cell) plus one cell
    // each way for f2, the folder inside it, open (ruling E); across, f2's title bar (11 cells, batch D2).
    expect(boxOf(byId(rootOf(r), 'f1') as never)).toMatchObject({ w: 16, h: 9 });
    expect(byId(rootOf(resizeNode(d, 'f1', 2, 16)), 'f1').placement).toMatchObject({ w: 13, h: 16 });
    const r2 = resizeNode(d, 'f1', 20, 24);
    expect(boxOf(byId(rootOf(r2), 'f1') as never)).toMatchObject({ w: 20, h: 24 });
    const r3 = resizeNode(d, 'f1', 99, 12);
    expect(boxOf(byId(rootOf(r3), 'f1') as never)).toMatchObject({ x: 0, w: 48 });
  });
  it('throws for an unknown id and for an item inside a folder', () => {
    expect(() => resizeNode(dash(), 'nope', 1, 1)).toThrow(TreeOpError);
    expect(() => resizeNode(dash(), 'f2', 4, 4)).toThrow(TreeOpError);
  });
});

describe('tabs', () => {
  it('reorderTabs / addTab / updateTab / deleteTab', () => {
    const d = dash();
    expect(reorderTabs(d, ['t2', 't1']).tabs.map((t) => t.id)).toEqual(['t2', 't1']);
    expect(() => reorderTabs(d, ['t2'])).toThrow(TreeOpError);
    expect(() => reorderTabs(d, ['t2', 't2'])).toThrow(TreeOpError);
    const a = addTab(d, ' Three ');
    expect(a.dashboard.tabs).toHaveLength(3);
    const nt = a.dashboard.tabs[2];
    expect(nt).toMatchObject({ id: a.tabId, name: 'Three', stopsStatusChecks: false, items: [] });
    expect(() => addTab(d, '  ')).toThrow(TreeOpError);
    expect(updateTab(d, 't1', { name: 'X' }).tabs[0]).toMatchObject({ name: 'X' });
    expect(() => updateTab(d, 't1', { id: 'q' })).toThrow(TreeOpError);
    expect(deleteTab(d, 't1').tabs.map((t) => t.id)).toEqual(['t2']);
    expect(() => deleteTab(deleteTab(d, 't1'), 't2')).toThrow(TreeOpError);
    expect(() => deleteTab(d, 'zz')).toThrow(TreeOpError);
  });
});

describe('firstFreeCell', () => {
  const p = q;
  // A tab is 48 columns (ROOT_COLUMNS).
  it('row-major first fit', () => {
    expect(firstFreeCell([], 2, 1)).toEqual(p(0, 0, 2, 1));
    // Boxes of any shape are folders' (a tile's box is its Size's square).
    expect(firstFreeCell([folder('a', p(0, 0, 47, 1))], 2, 1)).toEqual(p(0, 1, 2, 1));
    expect(firstFreeCell([folder('a', p(0, 0, 24, 1)), folder('b', p(24, 0, 23, 1))], 2, 1)).toEqual(p(0, 1, 2, 1));
    expect(firstFreeCell([folder('a', p(0, 0))], 1, 1)).toEqual(p(1, 0));
    expect(firstFreeCell([], 99, 1)).toEqual(p(0, 0, 48, 1));
  });
  it('items without a placement (never on a tab) take no cells', () => {
    expect(firstFreeCell([tile('a')], 1, 1)).toEqual(p(0, 0));
  });
});

describe('pushAside', () => {
  const p = q;
  const c = (kids: TreeItem[]): TreeItem[] => kids;
  it("a tile held by its corner only takes its Size's square (phase 3.2b step 11)", () => {
    const big = { kind: 'link', id: 'a', name: 'A', size: 'large', link: { statusCheck: false }, placement: { x: 0, y: 0 } } as unknown as TreeItem;
    // The target overlaps the Large tile's 8 x 8 box, though not its corner cell: it is pushed.
    expect(pushAside(c([big]), new Set(['m']), { x: 4, y: 4, w: 4, h: 4 }).has('a')).toBe(true);
  });
  const overlap = (a: GridBox, b: GridBox) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
  it('moves nothing when the target is free', () => {
    const cont = c([held('a', p(0, 0)), held('b', p(3, 3))]);
    expect(pushAside(cont, new Set(), p(1, 1)).size).toBe(0);
  });
  it('ignores the moving nodes themselves', () => {
    const cont = c([held('a', p(0, 0)), held('b', p(1, 0))]);
    expect(pushAside(cont, new Set(['a']), p(0, 0)).size).toBe(0);
  });
  it('displaces overlapped nodes without overlap', () => {
    const kids = [held('a', p(0, 0, 2, 2)), held('b', p(2, 0)), held('c', p(0, 2)), held('d', p(3, 0, 1, 2))];
    const target = p(0, 0, 3, 2);
    const moved = pushAside(c(kids), new Set(['m']), target);
    const final = kids.map((k) => moved.get(k.id) ?? boxOf(k as never));
    expect(moved.has('c')).toBe(true); // below the displacer's gap, so pushed down to make room (cascade)
    expect(moved.has('d')).toBe(false);
    expect(moved.has('a')).toBe(true);
    expect(moved.has('b')).toBe(true);
    for (let i = 0; i < final.length; i++) {
      expect(overlap(final[i], target) && moved.has(kids[i].id)).toBe(false);
      for (let j = i + 1; j < final.length; j++) expect(overlap(final[i], final[j])).toBe(false);
    }
    moved.forEach((pl, id) => {
      const orig = kids.find((k) => k.id === id)!.placement!;
      expect(pl.w).toBe(orig.w);
      expect(pl.h).toBe(orig.h);
      expect(pl.x + pl.w).toBeLessThanOrEqual(48);
    });
  });
});

// Jonathan's rule (2026-11-07): an item displaced by a resize or a move goes directly below the item
// that displaced it (its top = the displacer's bottom, its own x), and whatever was below in those
// columns is pushed down to make room, so the reading order is kept. Never to the bottom of the tab
// when a gap directly below the displacer can be made.
describe('pushAside: displaced items go directly below the displacer', () => {
  const c = (kids: TreeItem[]): TreeItem[] => kids;
  const noOverlap = (all: GridBox[]) => {
    for (let i = 0; i < all.length; i++) {
      for (let j = i + 1; j < all.length; j++) {
        const a = all[i], b = all[j];
        expect(a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h, `${i} vs ${j}`).toBe(false);
      }
    }
  };
  it('the repro: Services widened over New folder → New folder between Services and Development Tools', () => {
    const kids = [
      folder('svc', q(0, 0, 24, 12)), folder('nf', q(24, 0, 12, 8)), folder('dev', q(0, 12, 48, 10))
    ];
    const target = q(0, 0, 30, 12); // Services widened with its right handle
    const m = pushAside(c(kids), new Set(['svc']), target);
    expect(m.get('nf')).toEqual(q(24, 12, 12, 8)); // top = Services' bottom, own x
    expect(m.get('dev')).toEqual(q(0, 20, 48, 10)); // pushed below New folder (cascade)
    noOverlap([target, m.get('nf')!, m.get('dev')!]);
  });
  it('a resize that also grows taller: the displaced item still goes directly below, the rest after it', () => {
    const kids = [folder('svc', q(0, 0, 24, 12)), folder('nf', q(24, 0, 12, 8)), folder('dev', q(0, 12, 48, 10))];
    const target = q(0, 0, 30, 16); // overlaps New folder AND Development Tools
    const m = pushAside(c(kids), new Set(['svc']), target);
    expect(m.get('nf')).toEqual(q(24, 16, 12, 8));
    expect(m.get('dev')).toEqual(q(0, 24, 48, 10)); // reading order kept: New folder before Development Tools
  });
  it('a displaced item wider than the gap below the displacer: keeps its x, pushes what is below in all its columns', () => {
    const kids = [
      held('a', q(0, 0, 4, 4)), folder('wide', q(4, 0, 20, 4)), held('under', q(20, 4, 4, 4)), held('far', q(30, 4, 4, 4))
    ];
    const target = q(0, 0, 8, 4); // 'a' widened into 'wide' (gap below 'a' is 8 columns; 'wide' is 20)
    const m = pushAside(c(kids), new Set(['a']), target);
    expect(m.get('wide')).toEqual(q(4, 4, 20, 4));
    expect(m.get('under')).toEqual(q(20, 8, 4, 4)); // in the wide item's columns: pushed down
    expect(m.has('far')).toBe(false); // outside them: stays
    noOverlap([target, m.get('wide')!, m.get('under')!, q(30, 4, 4, 4)]);
  });
  it('a cascade of several items: each pushed below the one above, order kept', () => {
    const kids = [
      held('d1', q(8, 0, 4, 4)), held('s1', q(8, 4, 4, 4)), held('s2', q(8, 8, 4, 4)), held('s3', q(6, 12, 8, 2)),
      held('side', q(20, 0, 4, 4))
    ];
    const target = q(0, 0, 10, 4); // overlaps d1 only
    const m = pushAside(c(kids), new Set(['x']), target);
    expect(m.get('d1')).toEqual(q(8, 4, 4, 4));
    expect(m.get('s1')).toEqual(q(8, 8, 4, 4));
    expect(m.get('s2')).toEqual(q(8, 12, 4, 4));
    expect(m.get('s3')).toEqual(q(6, 16, 8, 2));
    expect(m.has('side')).toBe(false);
  });
  it('several items displaced at once keep their reading order below the displacer', () => {
    const kids = [held('top', q(10, 0, 4, 4)), held('mid', q(10, 4, 4, 4)), held('beside', q(14, 2, 4, 4))];
    const target = q(8, 0, 12, 8); // a move that lands on all three
    const m = pushAside(c(kids), new Set(['mover']), target);
    expect(m.get('top')).toEqual(q(10, 8, 4, 4));
    expect(m.get('beside')).toEqual(q(14, 8, 4, 4));
    expect(m.get('mid')).toEqual(q(10, 12, 4, 4)); // was below 'top', still is
  });
  it('a move: the item dropped on goes directly below the dropped item', () => {
    const kids = [held('m', q(40, 0, 4, 4)), held('b', q(0, 0, 8, 8)), held('c', q(0, 8, 8, 4))];
    const target = q(2, 0, 4, 4); // 'm' dropped onto the top of 'b'
    const m = pushAside(c(kids), new Set(['m']), target);
    expect(m.get('b')).toEqual(q(0, 4, 8, 8));
    expect(m.get('c')).toEqual(q(0, 12, 8, 4));
    expect(m.has('m')).toBe(false);
  });
  it("fixed ids (a group drop's placed items) never move: what is pushed goes below them", () => {
    const kids = [held('slot', q(0, 4, 8, 4)), held('b', q(0, 0, 8, 4))];
    const m = pushAside(c(kids), new Set(), q(0, 0, 8, 4), new Set(['slot']));
    expect(m.has('slot')).toBe(false);
    expect(m.get('b')).toEqual(q(0, 8, 8, 4));
  });
  it('nothing moves when there is no overlap', () => {
    const kids = [folder('svc', q(0, 0, 24, 12)), folder('nf', q(24, 0, 12, 8)), folder('dev', q(0, 12, 48, 10))];
    expect(pushAside(c(kids), new Set(['svc']), q(0, 0, 24, 12)).size).toBe(0);
    expect(pushAside(c(kids), new Set(['svc']), q(0, 0, 20, 10)).size).toBe(0);
  });
  it('the result goes through resizeNode as one change with no overlap', () => {
    const d = deepFreeze({
      id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
      tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [
        folder('svc', q(0, 0, 24, 12)), folder('nf', q(24, 0, 12, 8)), folder('dev', q(0, 12, 48, 10))
      ] }]
    } as TreeDashboard);
    const push = pushAside(d.tabs[0].items, new Set(['svc']), q(0, 0, 30, 12));
    const r = resizeNode(d, 'svc', 30, 12, push);
    const kids = rootOf(r);
    expect(boxOf(byId(kids, 'nf') as never)).toEqual(q(24, 12, 12, 8));
    expect(boxOf(byId(kids, 'dev') as never)).toEqual(q(0, 20, 48, 10));
    expect(() => assertGridNoOverlap(r.tabs[0].items)).not.toThrow();
  });
});

// Ruling K: the same table runs against the Go twin (configdoc pushAside, the upgrade's B3).
describe('pushAside: the shared push table (push_below_cases.json)', () => {
  it('has cases on a 48-column tab', () => {
    expect(pushCases.columns).toBe(48);
    expect(pushCases.cases.length).toBeGreaterThan(0);
  });
  for (const tc of pushCases.cases) {
    it(tc.name, () => {
      const cont = tc.kids.map((k) => held(k.id, q(k.x, k.y, k.w, k.h)));
      const m = pushAside(cont, new Set(tc.mover ? [tc.mover] : []), tc.target as GridBox);
      expect(Object.fromEntries(m)).toEqual(tc.want);
    });
  }
});

describe('pushAside on a full grid', () => {
  it('never overlaps when displaced nodes outnumber free cells', () => {
    const kidsN = [0, 1, 2, 3, 4].map((i) => tile('n' + i, p(0, i)));
    const cont = kidsN;
    const m = pushAside(cont, new Set(), p(0, 0, 1, 5));
    expect(m.size).toBe(5);
    const all = [...m.values(), p(0, 0, 1, 5)];
    for (let i = 0; i < all.length; i++) {
      for (let j = i + 1; j < all.length; j++) {
        const a = all[i], b = all[j];
        expect(a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h).toBe(false);
      }
    }
  });
});

describe('purity', () => {
  it('does not mutate frozen inputs', () => {
    const d = dash();
    const all = new Set(allNodeIds(d));
    const before = JSON.stringify(d);
    moveNodes(d, ['a'], { tabId: 't2' }, [M(0, 0)]);
    copyNodes(d, ['f1'], { tabId: 't2' }, [p(0, 0, 8, 6)], all);
    mergeIntoNewFolder(d, ['a'], 'c', all);
    insertNode(d, tile('n', M(0, 0)), { tabId: 't1' }, M(2, 2));
    updateNode(d, 'a', { name: 'q' } as Partial<TreeItem>);
    deleteNodes(d, ['f1']);
    duplicateNode(d, 'f1', all);
    resizeNode(d, 'f1', 6, 8);
    reorderTabs(d, ['t2', 't1']);
    addTab(d, 'n');
    updateTab(d, 't1', { name: 'n' });
    deleteTab(d, 't2');
    pushAside(d.tabs[0].items, new Set(), p(0, 0, 3, 3));
    expect(JSON.stringify(d)).toBe(before);
    expect(all.size).toBe(allNodeIds(d).length);
  });
});

// ---------------------------------------------------------------- additions

describe('setFolderOpen', () => {
  it("sets whether a folder is saved open and leaves everything else alone", () => {
    const d = dash();
    const out = setFolderOpen(d, 'f2', false);
    const f1 = rootOf(out).find((n) => n.id === 'f1') as FolderItem;
    const f2 = f1.folder.items.find((n) => n.id === 'f2') as FolderItem;
    expect(f2.folder.open).toBe(false);
    expect('placement' in f2).toBe(false);
    expect(rootOf(out).find((n) => n.id === 'a')).toBe(rootOf(d).find((n) => n.id === 'a'));
  });
  it('returns the same dashboard when nothing changes (no undo step)', () => {
    const d = dash();
    expect(setFolderOpen(d, 'f1', true)).toBe(d);
  });
  it('refuses tiles, unknown ids and bad values', () => {
    const d = dash();
    expect(() => setFolderOpen(d, 'a', false)).toThrow(TreeOpError);
    expect(() => setFolderOpen(d, 'nope', false)).toThrow(TreeOpError);
    expect(() => setFolderOpen(d, 'f1', 'maximised' as never)).toThrow(TreeOpError);
  });
});

describe('duplicateTab', () => {
  it('appends a deep copy with new ids for the tab and every node, named "(Copy)"', () => {
    const d = dash();
    const all = new Set(allNodeIds(d));
    const { dashboard, tabId } = duplicateTab(d, 't1', all);
    expect(dashboard.tabs).toHaveLength(3);
    const copy = dashboard.tabs[2];
    expect(copy.id).toBe(tabId);
    expect(copy.name).toBe('One (Copy)');
    const ids = (c: TreeItem[]): string[] =>
      c.flatMap((n) => [n.id, ...(n.kind === 'folder' ? ids(n.folder.items) : [])]);
    const copied = ids(copy.items);
    expect(copied).toHaveLength(ids(rootOf(d)).length);
    for (const id of copied) expect(all.has(id)).toBe(false);
    expect(new Set(copied).size).toBe(copied.length);
    expect(d.tabs).toHaveLength(2);
  });
  it('refuses an unknown tab', () => {
    expect(() => duplicateTab(dash(), 'nope', new Set())).toThrow(TreeOpError);
  });
});

// THE first-free-place rule's shared cases, run by the server's tests too (decision 16):
// backend/internal/api/testdata/first_free_cell_cases.json.
describe('firstFreeCell: the shared cases (first_free_cell_cases.json)', () => {
  it("gives the server's place for every case", () => {
    expect(freeCellCases.cases.length).toBeGreaterThan(0);
    for (const c of freeCellCases.cases) {
      // Each taken box held by a folder (a folder's place is its whole box; a tile's is its Size's square).
      const root = c.taken.map((p, i) => ({ kind: 'folder', id: `t${i}`, name: '', placement: p, folder: { open: true, showTitle: true, stopsStatusChecks: false, items: [] } })) as unknown as TreeItem[];
      expect(firstFreeCell(root, c.w, c.h), c.why).toEqual(c.want);
    }
  });
});
