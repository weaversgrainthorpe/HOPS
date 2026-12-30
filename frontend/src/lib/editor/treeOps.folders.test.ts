// Ordered folder operations: folder contents are an ordered list with no placements; only the
// tab level is placed (48 columns, tiles at their Size's span). Tab placements are written in 3.1's
// 24-column cells and doubled by `p`, as 3.2 converts every 3.1 layout.
import { wireFixture } from '../../test/wireShape';
import { describe, it, expect } from 'vitest';
import { boxOf } from '#lib/layout/geometry.ts';
import {
  TreeOpError, groupIntoNewFolder, assertGridNoOverlap, moveBetween, moveNodes, copyNodes, mergeIntoNewFolder,
  duplicateNode, pasteSnapshot, insertNode, extractFolder, resolveContainer, resizedPlacement, firstFreeCell, fitFolderMinimum
} from './treeOps';
import * as treeOps from './treeOps';
import { blankFolder } from './editorActions';
import { folderMinCells } from '../layout/geometry';
import { MAX_NESTING_DEPTH, measureBounds } from './bounds';
import { everyLine } from '../../test/everyLine';
import type { FolderItem, TreeDashboard, TreeItem, GridBox } from '../types/layout';

/** A placement in 3.1 cells (Medium 2 x 2 by default), doubled onto the 48-column grid. */
const p = (x: number, y: number, w = 2, h = 2): GridBox => ({ x: 2 * x, y: 2 * y, w: 2 * w, h: 2 * h });
/** A tile; `pl` only at the tab level (folder children have none). */
const tile = (id: string, pl?: GridBox, size: 'small' | 'medium' | 'large' = 'medium'): TreeItem =>
  { const it = ({ kind: 'link', id, name: id, link: { url: 'http://x', statusCheck: false }, size, ...(pl ? { placement: { x: pl.x, y: pl.y } } : {}) }) as unknown as TreeItem; return wireFixture(it, 'item', 'placement' in (it as object)); };
const folder = (id: string, children: TreeItem[], pl?: GridBox, over: Omit<Partial<FolderItem>, 'folder'> & { folder?: Partial<FolderItem['folder']> } = {}): FolderItem =>
  { const it = ({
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

/** t1: a (Medium), L (Large), f1 [x, y, f2 [z]]; t2: b. */
function dash(): TreeDashboard {
  return deepFreeze(wireFixture({
    id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
    tabs: [
      { id: 't1', name: 'One', stopsStatusChecks: false, items: [
        tile('a', p(0, 0)), tile('L', p(6, 0, 4, 4), 'large'),
        folder('f1', [tile('x'), tile('y'), folder('f2', [tile('z')])], p(0, 6, 8, 6))
      ] },
      { id: 't2', name: 'Two', stopsStatusChecks: false, items: [tile('b', p(0, 0))] }
    ]
  } as unknown as TreeDashboard) as TreeDashboard);
}
const ALL = new Set(['d', 't1', 't2', 'a', 'L', 'f1', 'x', 'y', 'f2', 'z', 'b']);
const root = (d: TreeDashboard, t = 't1') => d.tabs.find((x) => x.id === t)!.items;
function folderIn(d: TreeDashboard, id: string): FolderItem {
  const walk = (c: TreeItem[]): FolderItem | undefined => {
    for (const n of c) {
      if (n.kind !== 'folder') continue;
      if (n.id === id) return n;
      const r = walk(n.folder.items);
      if (r) return r;
    }
    return undefined;
  };
  for (const t of d.tabs) {
    const f = walk(t.items);
    if (f) return f;
  }
  throw new Error('no folder ' + id);
}
const order = (d: TreeDashboard, id: string) => folderIn(d, id).folder.items.map((n) => n.id);
const node = (list: TreeItem[], id: string) => list.find((n) => n.id === id)!;

describe('the removed free-mode code', () => {
  it('has no conversion path any more', () => {
    for (const gone of ['convertNode', 'adaptNode', 'originOf', 'freeSide', 'setTabLayout', 'setFolderLayout', 'setZ']) {
      expect((treeOps as Record<string, unknown>)[gone]).toBeUndefined();
    }
  });
});

describe('moveBetween', () => {
  it('tab → folder at an index: the placement is removed, the own size kept', () => {
    const d = moveBetween(dash(), ['L'], { tabId: 't1', folderId: 'f1' }, 1);
    expect(order(d, 'f1')).toEqual(['x', 'L', 'y', 'f2']);
    const L = node(folderIn(d, 'f1').folder.items, 'L');
    expect('placement' in L).toBe(false);
    expect((L as { size?: string }).size).toBe('large');
    expect(root(d).map((n) => n.id)).toEqual(['a', 'f1']);
  });
  it('folder → tab: placed where asked; a tile takes its Size\'s span', () => {
    const d = moveBetween(dash(), ['x'], { tabId: 't1' }, [p(12, 0, 2, 2)]);
    expect(boxOf(node(root(d), 'x') as never)).toEqual(p(12, 0, 2, 2));
    expect(order(d, 'f1')).toEqual(['y', 'f2']);
    // A Large tile asked into a 4 x 4 goes in at 4 x 4.
    const inF = moveBetween(dash(), ['L'], { tabId: 't1', folderId: 'f1' }, 0);
    const d2 = moveBetween(inF, ['L'], { tabId: 't2' }, [p(10, 10, 4, 4)]);
    expect(boxOf(node(root(d2, 't2'), 'L') as never)).toEqual(p(10, 10, 4, 4));
  });
  it('a tile asked onto a tab at a footprint other than its Size\'s span is REFUSED (never silently resized)', () => {
    const inF = moveBetween(dash(), ['L'], { tabId: 't1', folderId: 'f1' }, 0);
    expect(() => moveBetween(inF, ['L'], { tabId: 't2' }, [p(10, 10, 2, 2)])).toThrow(TreeOpError);
    try {
      moveBetween(inF, ['L'], { tabId: 't2' }, [p(10, 10, 2, 2)]);
    } catch (e) {
      everyLine('move refusal, a Large tile at another size', (e as Error).message);
    }
    expect(() => moveBetween(inF, ['L'], { tabId: 't2' }, [p(10, 10, 2, 2)])).toThrow(
      "A Large tile is always the square its Size gives it, so it can't go on a tab at another size. Nothing was moved."
    );
    // Each size by the name the screens show.
    const small = { ...tile('s'), size: 'smallplus' } as TreeItem;
    expect(() => insertNode(dash(), small, { tabId: 't2' }, p(10, 10, 2, 2))).toThrow(/^A Small\+ tile is always/);
  });
  it('a folder leaving a folder for the tab arrives minimised, at the box it is given', () => {
    const d = moveBetween(dash(), ['f2'], { tabId: 't1' }, [p(12, 0, 6, 6)]);
    const f2 = node(root(d), 'f2') as FolderItem;
    expect(f2.folder.open).toBe(false);
    expect(boxOf(f2 as never)).toEqual(p(12, 0, 6, 6));
    expect(f2.folder.items.map((n) => n.id)).toEqual(['z']);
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
    const kids = folderIn(r.dashboard, 'f1').folder.items;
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
    expect({ w: boxOf(copy as never).w, h: boxOf(copy as never).h }).toEqual({ w: 8, h: 8 });
  });
  it('pasteSnapshot into a folder at an index', () => {
    const snap = [structuredClone(node(root(dash()), 'L'))];
    const r = pasteSnapshot(dash(), snap, { tabId: 't1', folderId: 'f1' }, 1, ALL);
    expect(order(r.dashboard, 'f1')).toEqual(['x', r.newIds[0], 'y', 'f2']);
    expect('placement' in node(folderIn(r.dashboard, 'f1').folder.items, r.newIds[0])).toBe(false);
  });
  it('insertNode into a folder at an index', () => {
    expect(order(insertNode(dash(), tile('n'), { tabId: 't1', folderId: 'f1' }, 0), 'f1')).toEqual(['n', 'x', 'y', 'f2']);
  });
});

// A save refuses 2 folders open inside one folder (the server's checkOneOpen), so a folder that arrives in a folder
// arrives closed, as the server's own move to another dashboard and the upgrade have it.
describe('a folder put into a folder arrives closed, so a save never refuses 2 open in one', () => {
  /** t1: Media and Tools, both starting Open, a tile, and Box, which holds an open folder already. */
  const d = deepFreeze(wireFixture({
    id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
    tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [
      folder('media', [tile('m')], p(0, 0, 8, 6)), folder('tools', [tile('o')], p(8, 0, 8, 6)), tile('a', p(16, 0)),
      folder('box', [folder('in', [tile('i')]), tile('n')], p(0, 6, 8, 6))
    ] }]
  } as unknown as TreeDashboard) as TreeDashboard);
  const ids = new Set(['d', 't1', 'media', 'm', 'tools', 'o', 'a', 'box', 'in', 'i', 'n']);
  /** The folders open directly inside folder `id`, by name. */
  const openIn = (dd: TreeDashboard, id: string) =>
    folderIn(dd, id).folder.items.filter((n) => n.kind === 'folder' && n.folder.open).map((n) => n.name);

  it('Make a folder, of 2 folders', () => {
    const r = groupIntoNewFolder(d, ['media', 'tools'], ids);
    expect(order(r.dashboard, r.folderId)).toEqual(['media', 'tools']);
    expect(openIn(r.dashboard, r.folderId)).toEqual([]);
  });
  it('dropped on a tile to make a folder', () => {
    const r = mergeIntoNewFolder(d, ['media', 'tools'], 'a', ids);
    expect(openIn(r.dashboard, r.folderId)).toEqual([]);
  });
  it('moved in, one after the other', () => {
    const one = moveNodes(d, ['media'], { tabId: 't1', folderId: 'box' }, []);
    const two = moveNodes(one, ['tools'], { tabId: 't1', folderId: 'box' }, []);
    expect(order(two, 'box')).toEqual(['in', 'n', 'media', 'tools']);
    expect(openIn(two, 'box')).toEqual(['in']);
  });
  it('moved from one folder to another', () => {
    const r = moveBetween(d, ['in'], { tabId: 't1', folderId: 'media' }, 0);
    expect(openIn(r, 'media')).toEqual([]);
  });
  it('pasted, copied and duplicated in', () => {
    const nodes = [node(root(d), 'media'), node(root(d), 'tools')];
    expect(openIn(pasteSnapshot(d, nodes, { tabId: 't1', folderId: 'box' }, 0, ids).dashboard, 'box')).toEqual(['in']);
    expect(openIn(copyNodes(d, ['media', 'tools'], { tabId: 't1', folderId: 'box' }, 0, ids).dashboard, 'box')).toEqual(['in']);
    expect(openIn(duplicateNode(d, 'in', ids).dashboard, 'box')).toEqual(['in']);
  });
  it('a new folder added in a folder', () => {
    const r = insertNode(d, { ...blankFolder(), id: 'new' }, { tabId: 't1', folderId: 'box' }, 0);
    expect(openIn(r, 'box')).toEqual(['in']);
  });
  it('taken out into the folder above (Extract and delete)', () => {
    const deep = moveBetween(d, ['box'], { tabId: 't1', folderId: 'media' }, 0);
    expect(openIn(extractFolder(deep, 'box'), 'media')).toEqual([]);
  });
  it('one only given another place in the folder it is in is left as it was', () => {
    const r = moveBetween(d, ['in'], { tabId: 't1', folderId: 'box' }, 1);
    expect(order(r, 'box')).toEqual(['n', 'in']);
    expect(openIn(r, 'box')).toEqual(['in']);
  });
});

describe('mergeIntoNewFolder', () => {
  it('on the tab: a Medium folder, its items at their own size, [target, dragged] at the target\'s position', () => {
    const r = mergeIntoNewFolder(dash(), ['L'], 'a', ALL);
    const f = node(root(r.dashboard), r.folderId) as FolderItem;
    expect(f).toMatchObject({ kind: 'folder', size: 'medium', folder: { open: false, shape: 'folder-flat', showTitle: true, stopsStatusChecks: false } }); // decision 4: a folder made with its items at their own size keeps no one size for them
    expect(f.folder.items).toEqual([expect.objectContaining({ id: 'a' }), expect.objectContaining({ id: 'L' })]);
    expect(f.folder.items.every((c) => !('placement' in c))).toBe(true);
    expect('layout' in f).toBe(false);
    // The open box: size cells x 3 wide by x 2 high, raised to its minimum (it holds L, a Large tile:
    // 10 x 12), at the target's top-left.
    expect(boxOf(f as never)).toEqual(p(0, 0, 6, 6));
  });
  it('inside a folder: the new folder takes the target\'s place in the order', () => {
    const r = mergeIntoNewFolder(dash(), ['y'], 'x', ALL);
    const kids = folderIn(r.dashboard, 'f1').folder.items;
    expect(kids.map((n) => n.id)).toEqual([r.folderId, 'f2']);
    const f = kids[0] as FolderItem;
    expect('placement' in f).toBe(false);
    expect(f.folder.items.map((n) => n.id)).toEqual(['x', 'y']);
  });
  it('refuses merging a folder into its own descendant', () => {
    expect(() => mergeIntoNewFolder(dash(), ['f1'], 'z', ALL)).toThrow(/into itself/);
  });
  // Merge works the same inside folders; the new sub-folder is an item of
  // its parent, so it is drawn at — and its own size is — the parent's contents size; its items keep their own size.
  for (const cs of ['small', 'medium', 'large'] as const)
    it(`inside a ${cs}-contents folder: the new sub-folder's size is ${cs} (the parent's), its items at their own size`, () => {
      const d = deepFreeze({
        id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
        tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [
          tile('B', p(0, 0, 4, 4), 'large'),
          folder('P', [tile('i1'), tile('i2', undefined, 'large')], p(6, 0, 12, 12), { folder: { contentSize: cs } })
        ] }]
      } as TreeDashboard);
      const r = mergeIntoNewFolder(d, ['B'], 'i2', new Set(['d', 't1', 'B', 'P', 'i1', 'i2']));
      const kids = folderIn(r.dashboard, 'P').folder.items;
      expect(kids.map((n) => n.id)).toEqual(['i1', r.folderId]);
      const f = kids[1] as FolderItem;
      expect(f).toMatchObject({ kind: 'folder', size: cs, folder: { open: false, showTitle: true, stopsStatusChecks: false } }); // decision 4: a folder made with its items at their own size keeps no one size for them
      expect(f.folder.items.map((n) => n.id)).toEqual(['i2', 'B']);
      expect('placement' in f).toBe(false);
      // Each member keeps its own size; the dragged tile leaves the tab.
      expect(f.folder.items.map((n) => (n as { size?: string }).size)).toEqual(['large', 'large']);
      expect(root(r.dashboard).map((n) => n.id)).toEqual(['P']);
    });
  it('on the tab the new folder is still Medium, its items at their own size (unchanged)', () => {
    const r = mergeIntoNewFolder(dash(), ['a'], 'L', ALL);
    expect(node(root(r.dashboard), r.folderId)).toMatchObject({ size: 'medium', folder: { itemSizing: 'own' } });
  });
});

describe('groupIntoNewFolder (Make a folder)', () => {
  it('groupIntoNewFolder on a tab sits at the first item in reading order', () => {
    const r = groupIntoNewFolder(dash(), ['a', 'L'], ALL);
    const f = node(root(r.dashboard), r.folderId) as FolderItem;
    expect(f).toMatchObject({
      kind: 'folder', name: 'New folder', folder: { open: false, itemSizing: 'own', showTitle: true, stopsStatusChecks: false }, size: 'medium'
    });
    // The default open box raised to its minimum (it holds L, a Large tile: 10 x 12), at a's top-left.
    expect(boxOf(f as never)).toEqual({ x: 0, y: 0, w: 12, h: 12 });
    expect(root(r.dashboard).map((n) => n.id)).toEqual([r.folderId, 'f1']);
    expect(ALL.has(r.folderId)).toBe(false);
  });
  it('the folder is at the dashboard\'s New item size', () => {
    const d = deepFreeze({ ...dash(), newItemSize: 'large' } as TreeDashboard);
    const r = groupIntoNewFolder(d, ['a'], ALL);
    expect(node(root(r.dashboard), r.folderId)).toMatchObject({ size: 'large', folder: { itemSizing: 'own' } });
  });
  it('holds items in reading order', () => {
    const r = groupIntoNewFolder(dash(), ['a', 'L', 'b'], ALL);
    const f = node(root(r.dashboard), r.folderId) as FolderItem;
    expect(f.folder.items.map((n) => n.id)).toEqual(['a', 'L', 'b']);
    expect(f.folder.items.every((c) => !('placement' in c))).toBe(true);
    expect(root(r.dashboard, 't2')).toEqual([]);
  });
  it('first item a folder works', () => {
    const r = groupIntoNewFolder(dash(), ['f1', 'b'], ALL);
    const f = node(root(r.dashboard), r.folderId) as FolderItem;
    expect(f.folder.items.map((n) => n.id)).toEqual(['f1', 'b']);
    expect(boxOf(f as never)).toMatchObject({ x: 0, y: 12 });
    // f1 keeps its own contents.
    expect(order(r.dashboard, 'f1')).toEqual(['x', 'y', 'f2']);
    expect(root(r.dashboard).map((n) => n.id)).toEqual(['a', 'L', r.folderId]);
  });
  it('items from a tab and a folder together', () => {
    const r = groupIntoNewFolder(dash(), ['a', 'x'], ALL);
    const f = node(root(r.dashboard), r.folderId) as FolderItem;
    expect(f.folder.items.map((n) => n.id)).toEqual(['a', 'x']);
    expect(boxOf(f as never)).toMatchObject({ x: 0, y: 0 });
    expect(order(r.dashboard, 'f1')).toEqual(['y', 'f2']);
  });
  it('inside a folder takes the first item\'s index', () => {
    const r = groupIntoNewFolder(dash(), ['y', 'z'], ALL);
    expect(order(r.dashboard, 'f1')).toEqual(['x', r.folderId, 'f2']);
    const f = folderIn(r.dashboard, r.folderId);
    expect('placement' in f).toBe(false);
    expect(f).toMatchObject({ name: 'New folder', folder: { open: false, itemSizing: 'own' } });
    expect(f.folder.items.map((n) => n.id)).toEqual(['y', 'z']);
    expect(order(r.dashboard, 'f2')).toEqual([]);
  });
  it('refuses a too-deep landing with the reason', () => {
    // A tile 12 levels down (11 folders, then the tile): a new folder in its place would put it 13 down.
    let inner: TreeItem = tile('deep');
    for (let i = 11; i >= 2; i--) inner = folder(`n${i}`, [inner]);
    const d = deepFreeze({
      id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
      tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [folder('n1', [inner], p(0, 0, 12, 12))] }]
    } as TreeDashboard);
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
      id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
      tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [
        tile('a', p(0, 0)), tile('c', p(2, 0)), tile('e', p(4, 2)), tile('g', p(0, 3)), tile('h', p(10, 0))
      ] }]
    } as TreeDashboard);
    const r = groupIntoNewFolder(d, ['a', 'h'], new Set(['d', 't1', 'a', 'c', 'e', 'g', 'h']));
    const kids = root(r.dashboard);
    expect(() => assertGridNoOverlap(kids)).not.toThrow();
    const f = node(kids, r.folderId) as FolderItem;
    expect(boxOf(f as never)).toEqual({ x: 0, y: 0, w: 12, h: 8 });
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
      id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
      tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [
        folder('P', [tile('i1'), tile('i2')], p(0, 0, 4, 4), { folder: { itemSizing: 'own' } }),
        tile('L', p(4, 0, 4, 4), 'large'), tile('n', p(0, 4)), tile('m', p(10, 0))
      ] }]
    } as TreeDashboard);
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
    expect(() => assertGridNoOverlap(root(r.dashboard))).not.toThrow();
  });
  it('at the right edge the box shifts left over the items there and pushes them below', () => {
    const d = deepFreeze({
      id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
      tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [
        tile('w', p(18, 0)), tile('v', p(20, 0)), tile('e', p(22, 0))
      ] }]
    } as TreeDashboard);
    const r = groupIntoNewFolder(d, ['e'], new Set(['d', 't1', 'w', 'v', 'e']));
    const kids = root(r.dashboard);
    expect(boxOf(node(kids, r.folderId) as never)).toEqual({ x: 36, y: 0, w: 12, h: 8 });
    for (const id of ['w', 'v']) expect(node(kids, id).placement!.y).toBe(8);
    expect(() => assertGridNoOverlap(kids)).not.toThrow();
  });
  it('a mixed tab-and-folder group leaves no overlaps on the tab', () => {
    const r = groupIntoNewFolder(dash(), ['a', 'L', 'x', 'z'], ALL);
    expect(() => assertGridNoOverlap(root(r.dashboard))).not.toThrow();
    expect(order(r.dashboard, r.folderId)).toEqual(['a', 'L', 'x', 'z']);
    expect(order(r.dashboard, 'f1')).toEqual(['y', 'f2']);
    expect(order(r.dashboard, 'f2')).toEqual([]);
  });
});

// 3.2: a folder made in HOPS shows each item at its own size (itemSizing 'own'); a 3.1 folder (no
// itemSizing) keeps one size. Discovery promote is the server's (TestPromote_CreatesOwnSizedFolder).
describe('new folder, merge and promote write itemSizing own', () => {
  it('a new folder (the dialog\'s blank folder) is own', () => {
    expect(blankFolder().folder.itemSizing).toBe('own');
  });
  it('a merge on the tab and inside a folder makes an own folder', () => {
    const onTab = mergeIntoNewFolder(dash(), ['L'], 'a', ALL);
    expect(node(root(onTab.dashboard), onTab.folderId)).toMatchObject({ folder: { itemSizing: 'own' } });
    const inside = mergeIntoNewFolder(dash(), ['y'], 'x', ALL);
    expect(folderIn(inside.dashboard, 'f1').folder.items[0]).toMatchObject({ folder: { itemSizing: 'own' } });
  });
  it('a Large tile merged into a default new folder on the tab: its box is at least its minimum (Large items)', () => {
    const r = mergeIntoNewFolder(dash(), ['L'], 'a', ALL);
    const f = node(root(r.dashboard), r.folderId) as FolderItem;
    expect(folderMinCells(f)).toEqual({ w: 10, h: 12 });
    expect(f.placement!.w).toBeGreaterThanOrEqual(10);
    expect(f.placement!.h).toBeGreaterThanOrEqual(12);
  });
  it('inside an own folder the new sub-folder takes the target\'s size (it is drawn at its own size there)', () => {
    const d = deepFreeze({
      id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
      tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [
        folder('P', [tile('i1'), tile('i2', undefined, 'large'), tile('i3', undefined, 'small')], p(0, 0, 12, 12), { folder: { itemSizing: 'own' } })
      ] }]
    } as TreeDashboard);
    const r = mergeIntoNewFolder(d, ['i3'], 'i2', new Set(['d', 't1', 'P', 'i1', 'i2', 'i3']));
    expect(folderIn(r.dashboard, 'P').folder.items[1]).toMatchObject({ size: 'large', folder: { itemSizing: 'own' } });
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
    // Medium contents (geometry.folderMinCells): 4 cells + the 18 px padding at the narrowest cell
    // wide (6), and 4 cells + 4 rows for the 40 px bar, 24 px tab allowance, 18 px padding and 32 px
    // page bar high (8): 3.1's 3 x 4 doubled — plus one cell each way, as f1 holds a folder (ruling E:
    // room for it open with a row of its tiles) — and across, never narrower than that folder's title
    // bar (11 cells, NESTED_BAR_MIN_CELLS) and the padding: 13.
    expect(resizedPlacement(dash(), 'f1', 1, 1)).toEqual({ x: 0, y: 12, w: 13, h: 9 });
  });
  it('firstFreeCell is grid only', () => {
    expect(firstFreeCell([tile('a', p(0, 0))], 4, 4)).toEqual(p(2, 0));
  });
});

// the minimum is the folder's LARGEST contents size (its own or any sub-folder's), and a
// folder whose contents size went up grows to that minimum, pushing its neighbours aside.
describe('the minimum at the largest contents size', () => {
  /** t1: f1 (Small contents, at its Small minimum 4 x 6) holding sub-folder f2 (contents `inner`), tile `below` under it. */
  function small(inner: 'small' | 'large'): TreeDashboard {
    return deepFreeze({
      id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
      tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [
        folder('f1', [tile('x'), folder('f2', [tile('z')], undefined, { folder: { contentSize: inner } })], p(0, 0, 2, 3), { folder: { contentSize: 'small' } }),
        tile('below', p(0, 3))
      ] }]
    } as TreeDashboard);
  }
  const at = (d: TreeDashboard, id: string) => boxOf(d.tabs[0].items.find((n) => n.id === id) as never);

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

  // A tab is 48 columns wide and a folder's smallest open box at most 23 (twelve levels down, the most a
  // dashboard allows, each level one more): a narrow folder always grows, it is never refused for room.
  it('a narrow folder holding folders twelve levels down, each with Large contents, grows to fit across the tab', () => {
    let inner: FolderItem = folder('n12', [], undefined, { folder: { contentSize: 'large' } });
    for (let level = 11; level >= 2; level--) inner = folder(`n${level}`, [inner], undefined, { folder: { contentSize: 'large' } });
    const d = deepFreeze({
      id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
      tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [
        folder('f1', [inner], p(0, 0, 1, 1), { folder: { contentSize: 'large' } }), tile('below', p(0, 1))
      ] }]
    } as TreeDashboard);
    expect(measureBounds(d).depth).toBe(MAX_NESTING_DEPTH);
    const r = fitFolderMinimum(d, 'f1');
    expect(at(r, 'f1')).toEqual({ x: 0, y: 0, ...folderMinCells(folderIn(d, 'f1')) });
    expect(at(r, 'f1')!.w).toBeLessThanOrEqual(48);
    const b = at(r, 'below')!;
    expect(b.x >= at(r, 'f1')!.w || b.y >= at(r, 'f1')!.h).toBe(true);
  });
});

// An open folder box is never below its minimum. (a) A new folder's default box is raised to
// its minimum; (b) moving a folder (or contents) whose subtree has a larger contents size into a folder
// grows the receiving tab-level open box to the new minimum, pushing its neighbours by the push-aside rules, in
// the SAME operation (one undo step) (a tab has room across for any folder).
describe('the receiving open box grows to the new minimum', () => {
  /** t1: f1 (Medium contents, at its Medium minimum 6 x 8) with tile x; tile `below` under it; G (Large contents) on the tab. */
  function d7(): TreeDashboard {
    return deepFreeze({
      id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
      tabs: [
        { id: 't1', name: 'One', stopsStatusChecks: false, items: [
          folder('f1', [tile('x')], p(0, 0, 3, 4)),
          tile('below', p(0, 4)),
          folder('G', [tile('g1')], p(10, 0, 5, 6), { folder: { contentSize: 'large' } })
        ] },
        { id: 't2', name: 'Two', stopsStatusChecks: false, items: [
          folder('H', [folder('Hs', [tile('h1')], undefined, { folder: { contentSize: 'large' } })], p(0, 0, 5, 6))
        ] }
      ]
    } as TreeDashboard);
  }
  const ALL7 = new Set(['d', 't1', 't2', 'f1', 'x', 'below', 'G', 'g1', 'H', 'Hs', 'h1']);
  const at = (d: TreeDashboard, id: string, t = 't1') => boxOf(root(d, t).find((n) => n.id === id) as never);
  const clear = (d: TreeDashboard) => {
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
    const fresh = folder('n', [], undefined, { folder: { contentSize: 'large' } }) as TreeItem;
    expect(at(insertNode(d7(), fresh, { tabId: 't1', folderId: 'f1' }, 0), 'f1')).toEqual({ x: 0, y: 0, w: 13, h: 13 });
  });
  it('moving into a sub-folder grows the TAB-LEVEL folder that holds it', () => {
    const d = deepFreeze({
      ...d7(),
      tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [
        folder('f1', [folder('f2', [tile('z')])], p(0, 0, 3, 4)),
        folder('G', [tile('g1')], p(10, 0, 5, 6), { folder: { contentSize: 'large' } })
      ] }]
    } as TreeDashboard);
    expect(at(moveBetween(d, ['G'], { tabId: 't1', folderId: 'f2' }, 0), 'f1')).toEqual({ x: 0, y: 0, w: 14, h: 14 }); // two levels of chrome (across: the inner bar, 11, a level of chrome and the padding)
  });
  it('a move that does not raise the minimum leaves the box as it is (same placement)', () => {
    const r = moveBetween(d7(), ['below'], { tabId: 't1', folderId: 'f1' }, 0);
    expect(at(r, 'f1')).toEqual(p(0, 0, 3, 4));
  });
  it('a narrow receiving folder grows the same way (never refused for room)', () => {
    const d = d7();
    const narrow = deepFreeze({ ...d, tabs: [{ ...d.tabs[0], items: d.tabs[0].items.map((n) =>
      n.id === 'f1' ? { ...n, placement: p(0, 0, 1, 1) } : n) }, d.tabs[1]] } as TreeDashboard);
    const r = moveBetween(narrow, ['G'], { tabId: 't1', folderId: 'f1' }, 0);
    expect(at(r, 'f1')).toEqual({ x: 0, y: 0, w: 13, h: 13 });
    clear(r);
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
    expect(() => moveBetween(d7(), ['Hs'], { tabId: 't1' }, [p(16, 0, 6, 4)])).toThrow('"Hs" is too small to open on a tab: it needs more room to show what\'s in it. Nothing was moved.');
    const r = moveBetween(d7(), ['Hs'], { tabId: 't1' }, [p(16, 0, 6, 8)]);
    expect(at(r, 'Hs')).toEqual(p(16, 0, 6, 8));
  });
});

describe('mergeIntoNewFolder: New item size', () => {
  const two = (extra: object = {}) => ({
    id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1, ...extra,
    tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [tile('a', p(0, 0)), tile('c', p(4, 0))] }]
  }) as unknown as TreeDashboard;
  const ids = new Set(['d', 't1', 'a', 'c']);
  it("on a tab the new folder is closed at the dashboard's New item size; contents stay Medium, own sizes", () => {
    const r = mergeIntoNewFolder(two({ newItemSize: 'large' }), ['c'], 'a', ids);
    const f = findFolder(r.dashboard, r.folderId);
    expect(f.size).toBe('large');
    expect(f.folder.contentSize).toBeUndefined(); // decision 4: a folder made with its items at their own size keeps no one size for them
    expect(f.folder.itemSizing).toBe('own');
    expect(boxOf(f as never)).toMatchObject({ w: 24, h: 16 });
  });
  it("inside a folder the setting is not used: the parent's sizing decides", () => {
    const inFolder = (over: Omit<Partial<FolderItem>, 'folder'> & { folder?: Partial<FolderItem['folder']> }) => ({
      id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1, newItemSize: 'large',
      tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [
        folder('f', [tile('a', undefined, 'small'), tile('c', undefined, 'small')], p(0, 0, 8, 6), over)
      ] }]
    }) as unknown as TreeDashboard;
    const fids = new Set(['d', 't1', 'f', 'a', 'c']);
    // A one-size folder: the new folder is its contents size, whatever the setting.
    let r = mergeIntoNewFolder(inFolder({ folder: { itemSizing: 'one', contentSize: 'small' } }), ['c'], 'a', fids);
    let f = findFolder(r.dashboard, r.folderId);
    expect([f.size, f.folder.contentSize, f.folder.itemSizing]).toEqual(['small', undefined, 'own']);
    // An own-size folder: it takes the target's size.
    r = mergeIntoNewFolder(inFolder({ folder: { itemSizing: 'own' } }), ['c'], 'a', fids);
    f = findFolder(r.dashboard, r.folderId);
    expect([f.size, f.folder.contentSize]).toEqual(['small', undefined]);
  });
  it('missing = Medium, as before', () => {
    const r = mergeIntoNewFolder(two(), ['c'], 'a', ids);
    const f = findFolder(r.dashboard, r.folderId);
    expect([f.size, f.folder.contentSize]).toEqual(['medium', undefined]);
    expect(boxOf(f as never)).toMatchObject({ w: 12, h: 8 });
  });
});

function findFolder(d: TreeDashboard, id: string): FolderItem {
  const walk = (kids: TreeItem[]): FolderItem | undefined => {
    for (const k of kids) {
      if (k.kind !== 'folder') continue;
      if (k.id === id) return k;
      const r = walk(k.folder.items);
      if (r) return r;
    }
  };
  for (const t of d.tabs) {
    const r = walk(t.items);
    if (r) return r;
  }
  throw new Error('no folder ' + id);
}

describe('extractFolder (Extract and delete)', () => {
  const place = (d: TreeDashboard, id: string): GridBox => {
    const walk = (c: TreeItem[]): TreeItem | undefined => {
      for (const n of c) {
        if (n.id === id) return n;
        if (n.kind === 'folder') { const r = walk(n.folder.items); if (r) return r; }
      }
      return undefined;
    };
    return boxOf(walk(root(d)) as never);
  };
  const noOverlap = (d: TreeDashboard) => treeOps.assertGridNoOverlap(d.tabs[0].items);

  it('on a tab: the items land near the folder\'s old place, none overlapping, a folder inside kept whole (minimised)', () => {
    const r = extractFolder(dash(), 'f1');
    expect(root(r).find((n) => n.id === 'f1')).toBeUndefined();
    const f2 = root(r).find((n) => n.id === 'f2') as FolderItem;
    expect(f2.folder.items.map((n) => n.id)).toEqual(['z']);
    expect(f2.folder.open).toBe(false);
    for (const id of ['x', 'y', 'f2']) {
      const at = place(r, id);
      expect(Math.abs(at.x - 0) + Math.abs(at.y - 12)).toBeLessThanOrEqual(24);
    }
    expect(place(r, 'x')).toMatchObject({ x: 0, y: 12, w: 4, h: 4 }); // the first takes the folder's corner
    noOverlap(r);
    expect(root(r).map((n) => n.id).sort()).toEqual(['L', 'a', 'f2', 'x', 'y']);
  });

  it('inside a parent folder: they take the folder\'s index, in their own order', () => {
    const d: TreeDashboard = deepFreeze({
      id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
      tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [
        folder('P', [tile('p1'), folder('Q', [tile('q1'), tile('q2')]), tile('p2')], p(0, 0, 8, 6))
      ] }]
    } as TreeDashboard);
    const r = extractFolder(d, 'Q');
    expect(folderIn(r, 'P').folder.items.map((n) => n.id)).toEqual(['p1', 'q1', 'q2', 'p2']);
    expect(folderIn(r, 'P').folder.items.every((n) => !('placement' in n))).toBe(true);
  });

  it('a narrow folder: its tiles take their own size on the tab, none overlapping (there is always room)', () => {
    const narrow: TreeDashboard = deepFreeze({ ...dash(), tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [
      folder('f', [tile('m1'), tile('m2')], { x: 0, y: 0, w: 2, h: 2 })
    ] }] } as TreeDashboard);
    const r = extractFolder(narrow, 'f');
    expect(root(r).map((n) => n.id)).toEqual(['m1', 'm2']);
    expect(place(r, 'm1')).toEqual({ x: 0, y: 0, w: 4, h: 4 });
    expect(place(r, 'm2')).toMatchObject({ w: 4, h: 4 });
    noOverlap(r);
    expect(root(narrow).map((n) => n.id)).toEqual(['f']); // the draft it was given is untouched
  });

  it('an empty folder is refused', () => {
    const d: TreeDashboard = { ...dash(), tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [folder('e', [], p(0, 0, 4, 4))] }] } as TreeDashboard;
    expect(() => extractFolder(d, 'e')).toThrow('"e" is empty, so there is nothing to take out.');
    expect(() => extractFolder(dash(), 'a')).toThrow(TreeOpError);
  });
});

describe('extractFolder: limits and bigger parents', () => {
  const place = (d: TreeDashboard, id: string): GridBox => boxOf(root(d).find((n) => n.id === id) as never);
  const one = (children: TreeItem[]): TreeDashboard => deepFreeze({
    id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1, tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: children }]
  } as TreeDashboard);

  it('a narrow parent folder grows to hold them at their own size (never refused for room)', () => {
    const big = (id: string) => tile(id, undefined, 'large');
    // P is a narrow folder whose items keep their own size; Q holds Large tiles, which raise P's smallest open box.
    const d = one([
      folder('P', [folder('Q', [big('l1'), big('l2'), big('l3'), big('l4')], undefined, { folder: { contentSize: 'large' } })], { x: 0, y: 0, w: 4, h: 4 }, { folder: { contentSize: 'small', itemSizing: 'own' } })
    ]);
    const r = extractFolder(d, 'Q');
    expect(folderIn(r, 'P').folder.items.map((n) => n.id)).toEqual(['l1', 'l2', 'l3', 'l4']);
    expect(place(r, 'P')).toEqual({ x: 0, y: 0, ...folderMinCells(folderIn(r, 'P')) });
    expect(folderIn(d, 'P').folder.items.map((n) => n.id)).toEqual(['Q']); // the draft it was given is untouched
  });

  it('a paged parent (many items): they take the folder\'s index in order, wherever its page is', () => {
    const kidsOf = Array.from({ length: 30 }, (_, i) => (i === 25 ? folder('Q', [tile('q1'), tile('q2'), tile('q3')]) : tile(`k${i}`)));
    const r = extractFolder(one([folder('P', kidsOf, p(0, 0, 8, 6))]), 'Q');
    const ids = folderIn(r, 'P').folder.items.map((n) => n.id);
    expect(ids).toHaveLength(32);
    expect(ids.slice(24, 29)).toEqual(['k24', 'q1', 'q2', 'q3', 'k26']);
  });

  it('a full grid: the items land below, none overlapping, none lost', () => {
    const fill: TreeItem[] = [];
    for (let y = 0; y < 3; y++) for (let x = 0; x < 12; x++) fill.push(tile(`t${x}-${y}`, { x: 4 * x, y: 4 * y, w: 4, h: 4 }));
    const r = extractFolder(one([...fill, folder('F', [tile('a1'), tile('a2'), tile('a3')], { x: 0, y: 12, w: 8, h: 6 })]), 'F');
    treeOps.assertGridNoOverlap(r.tabs[0].items);
    expect(root(r)).toHaveLength(39);
    for (const id of ['a1', 'a2', 'a3']) expect(place(r, id).y).toBeGreaterThanOrEqual(12);
  });
});
