import { wireFixture } from '../../test/wireShape';
import { describe, it, expect } from 'vitest';
import { barMinCols, clampMaxTiles, flowFolder, phoneTabFlow, maxOutline, maxTilesLimits, maxTilesOf, tileUnitCells, wantCols, itemSizingOf, itemSpan, pageFolder, pagedFolder, type FlowResult, type OpenOf, type PageOf, type Slot } from './inPlace';
import { phoneColumns, folderMinCells, folderPaging, itemsMinCells, minOpenFolderCells, ITEM_SIZES, MIN_GRID_CELL_PX, NESTED_BAR_MIN_CELLS, NESTED_CHROME_CELLS, PAGE_BAR_PX, nodeBox, openFolderContentBox, sizeSpan } from './geometry';
import { NAME_MIN_PX, NAV_ARROWS_ONLY, PAGE_BAR_COMPACT, fitNav, innerArrowsFit, innerBarFreePx, innerFolderDrawable, innerBarMinPx, innerNavBudgetPx, innerNavMetrics, navParts, navWidthPx } from './pageNav';
import { MAX_NESTING_DEPTH } from '../editor/bounds';
import type { FolderItem, FolderShape, ItemSize, TreeItem } from '../types/layout';

const CELL = 20;
const tile = (id: string, size: ItemSize = 'medium'): TreeItem =>
  { const it = ({ kind: 'link', id, name: id, link: { url: 'http://x', statusCheck: false }, size }) as unknown as TreeItem; return wireFixture(it, 'item', 'placement' in (it as object)); };
const folder = (id: string, children: TreeItem[], o: Omit<Partial<FolderItem>, 'folder'> & { folder?: Partial<FolderItem['folder']> } = {}): FolderItem => { const it = ({
  kind: 'folder', id, name: id, size: 'medium', ...o, folder: { open: true, contentSize: 'medium', items: children, showTitle: true, stopsStatusChecks: false, ...o.folder }
}) as FolderItem; return wireFixture(it, 'item', 'placement' in (it as object)); };
const own = (id: string, children: TreeItem[], size: ItemSize = 'medium'): FolderItem =>
  folder(id, children, { folder: { itemSizing: 'own' }, size });
const mediums = (n: number, p = 't'): TreeItem[] => Array.from({ length: n }, (_, i) => tile(`${p}${i}`));
/** openOf from a parent id -> open child id map. */
const opens = (m: Record<string, string>) => (f: FolderItem) => m[f.id] ?? null;
const none = () => null;
const pos = (r: FlowResult) => r.slots.map((s) => [s.x, s.y]);
const slot = (r: FlowResult, id: string): Slot => {
  const s = r.slots.find((x) => x.node.id === id);
  if (!s) throw new Error(`no slot ${id}`);
  return s;
};
const overlaps = (a: Slot, b: Slot) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
function noOverlap(r: FlowResult) {
  const bad: string[] = [];
  for (let i = 0; i < r.slots.length; i++)
    for (let j = i + 1; j < r.slots.length; j++) if (overlaps(r.slots[i], r.slots[j])) bad.push(`${r.slots[i].node.id} / ${r.slots[j].node.id}`);
  expect(bad).toEqual([]);
}
/**
 * flowFolder showing, in each open folder that pages its items, the page its open folder is on — as the
 * dashboard does when a folder is opened inside a paged one (Folder.svelte showPageOf).
 */
function followOpen(root: FolderItem, cols: number, openOf: OpenOf, cell: number, opts: { fitRows?: number; phone?: boolean } = {}) {
  const pages: Record<string, number> = {};
  const pageOf: PageOf = (f) => pages[f.id] ?? 0;
  for (let i = 0; i < 64; i++) {
    const r = flowFolder(root, cols, openOf, cell, { ...opts, pageOf });
    let moved = false;
    const walk = (slots: Slot[]): void => {
      for (const s of slots) {
        if (!s.open || moved) continue;
        const f = s.node as FolderItem, pg = s.open.paged, kid = openOf(f);
        if (pg && kid) {
          const idx = f.folder.items.findIndex((c) => c.id === kid);
          let p = 0;
          while (p + 1 < pg.starts.length && pg.starts[p + 1] <= idx) p++;
          if (p !== pg.page) { pages[f.id] = p; moved = true; return; }
        }
        walk(s.open.inner.slots);
      }
    };
    walk(r.slots);
    if (!moved) return { r, pageOf };
  }
  throw new Error('followOpen did not settle');
}
/** A parent holding just `f`, open. */
const holding = (f: FolderItem) => folder('p', [f], { folder: { itemSizing: 'own' } });
const openIn = (f: FolderItem) => opens({ p: f.id });

describe('item sizing', () => {
  it('missing or unknown is one size; own reads each item', () => {
    expect(itemSizingOf(folder('f', []))).toBe('one');
    expect(itemSizingOf(folder('f', [], { folder: { itemSizing: 'bogus' as never } }))).toBe('one');
    expect(itemSizingOf(folder('f', [], { folder: { itemSizing: 'own' } }))).toBe('own');
    const one = folder('f', [], { folder: { contentSize: 'small' } });
    expect(itemSpan(one, tile('a', 'large'))).toBe(2);
    expect(itemSpan(own('f', []), tile('a', 'large'))).toBe(8);
  });
});

describe('flowFolder', () => {
  it("one size reproduces 3.1's perRow grid", () => {
    const r = flowFolder(folder('f', mediums(7)), 12, none, CELL);
    expect(pos(r)).toEqual([[0, 0], [4, 0], [8, 0], [0, 4], [4, 4], [8, 4], [0, 8]]);
    expect(r.rows).toBe(12);
    expect(r.squeezed).toBe(false);
  });

  it('own sizes flow first-fit', () => {
    const f = own('f', [tile('l', 'large'), tile('s1', 'small'), tile('s2', 'small'), tile('m', 'medium')]);
    const r = flowFolder(f, 12, none, CELL);
    expect(r.slots.map((s) => [s.x, s.y, s.w])).toEqual([[0, 0, 8], [8, 0, 2], [10, 0, 2], [8, 2, 4]]);
    expect(r.rows).toBe(8);
  });

  it('items before an open folder stay; after it fill the free spaces around its block (option B)', () => {
    // The prototype's Awtrix box: nodered, New folder (open), Awtrix Light, MQTT.
    const spares = own('spares', [tile('s1', 'small'), tile('s2', 'small'), tile('s3', 'small')], 'small');
    const newf = own('newf', [tile('uk'), tile('us'), tile('usn'), tile('ul'), spares]);
    const awtrix = own('awtrix', [tile('nodered', 'large'), newf, tile('alight', 'medium'), tile('mqtt', 'small')]);
    const r = flowFolder(awtrix, 24, opens({ awtrix: 'newf' }), CELL);
    const b = slot(r, 'newf');
    expect(slot(r, 'nodered')).toMatchObject({ x: 0, y: 0, w: 8 });
    // At most 4 Mediums across (R4's default 4 x 3): its four tiles, then the closed folder below them —
    // 16 + its chrome wide, too wide beside nodered, so the first place it fits is below it.
    expect([b.x, b.y, b.w, b.h]).toEqual([0, 8, 17, 7]);
    expect(b.open).toBeDefined();
    // The items after it fill the free space beside it.
    expect([slot(r, 'alight').x, slot(r, 'alight').y]).toEqual([17, 8]);
    expect([slot(r, 'mqtt').x, slot(r, 'mqtt').y]).toEqual([21, 8]);
    const after = (s: Slot) => s.y > b.y || (s.y === b.y && s.x > b.x);
    expect(after(slot(r, 'alight'))).toBe(true);
    expect(after(slot(r, 'mqtt'))).toBe(true);
    noOverlap(r);
    expect(r.squeezed).toBe(false);
  });

  it('open shape: its contents at most its maximum across (4 Medium by default), shrunk to what they take (R2, R4)', () => {
    const shape = (n: number, px = 38.67) => {
      const f = folder('f', mediums(n));
      const b = slot(flowFolder(holding(f), 48, openIn(f), px), 'f').open!;
      const xs = new Set(b.inner.slots.map((s) => s.x)), ys = new Set(b.inner.slots.map((s) => s.y));
      return [xs.size, ys.size, b.innerCols, b.inner.rows];
    };
    expect(shape(5)).toEqual([4, 2, 16, 8]);
    expect(shape(3)).toEqual([3, 1, 12, 4]);
    expect(shape(4)).toEqual([4, 1, 16, 4]);
    expect(shape(2)).toEqual([2, 1, 8, 4]);
    // Never narrower than its title bar (at 20 px a cell its bar needs 9 cells: 2 Mediums are 8).
    expect(shape(2, 20)[2]).toBe(barMinCols(20) - NESTED_CHROME_CELLS);
    expect(wantCols(folder('f', mediums(5)), none, CELL)).toBe(16 + NESTED_CHROME_CELLS); // its items, and its chrome (one cell: ruling E)
  });

  it('a squeezed open folder narrows to its parent and sets squeezed (R4: clamped to the parent)', () => {
    const f = folder('f', mediums(5));
    const r = flowFolder(holding(f), 10, openIn(f), CELL);
    const s = slot(r, 'f');
    expect(s.w).toBe(9); // two Mediums across and its chrome: what its contents take on the 9 cells left it
    expect(s.open!.cols).toBe(9);
    expect(new Set(s.open!.inner.slots.map((x) => x.x)).size).toBe(2);
    expect(r.squeezed).toBe(true);
    expect(flowFolder(holding(f), 48, openIn(f), CELL).squeezed).toBe(false);
  });

  it('tiles keep their size (R6): the block adds its bar and padding around them, at every cell size', () => {
    const f = folder('f', mediums(4));
    for (const px of [8, 12, 16, 20, 25, 32, 50, 100]) {
      const s = slot(flowFolder(holding(f), 48, openIn(f), px), 'f');
      const b = s.open!;
      expect(b.inner.slots.map((x) => x.w), `${px}px`).toEqual([4, 4, 4, 4]); // Medium, as on its parent
      expect(b.inner.rows, `${px}px`).toBe(4); // one row of four: its maximum is 4 across
      // Its chrome is one cell each way at every cell size (ruling E).
      expect(b.innerCols + NESTED_CHROME_CELLS, `${px}px: width`).toBe(b.cols);
      expect(b.inner.rows + NESTED_CHROME_CELLS, `${px}px: height`).toBe(b.rows);
      expect(s.h).toBe(b.rows);
    }
  });

  it('a folder open inside is clamped to its parent\'s maximum and pages (R4), at every level', () => {
    const deep = folder('deep', [tile('a'), tile('b'), tile('c')], { folder: { contentSize: 'large' } });
    const mid = folder('mid', [deep]);
    const outer = folder('outer', [mid]);
    const openOf = opens({ p: 'outer', outer: 'mid', mid: 'deep' });
    const pad = NESTED_CHROME_CELLS;
    // Alone, deep's three Large tiles (its maximum is 4 x 3 Large) are 24 cells across and its chrome.
    expect(wantCols(deep, openOf, CELL)).toBe(24 + pad);
    // mid's maximum is 4 x 3 Medium: deep is drawn at mid's size (15 cells inside it) and pages, a
    // Large a page; outer holds mid the same way.
    expect(wantCols(mid, openOf, CELL)).toBe(16 + pad);
    const r = flowFolder(holding(outer), 48, openOf, CELL);
    const o = slot(r, 'outer');
    const m = slot(o.open!.inner, 'mid');
    const d = slot(m.open!.inner, 'deep');
    expect(o.w).toBe(16 + pad);
    expect(m.w).toBeLessThanOrEqual(o.open!.innerCols);
    expect(d.w).toBeLessThanOrEqual(m.open!.innerCols);
    expect(d.open!.paged!.pages).toBe(3);
    expect(d.open!.inner.slots.map((x) => x.w)).toEqual([8]); // a Large, at its size
    // A parent narrower than outer's maximum: every level is clamped inside the one around it.
    const n = flowFolder(holding(outer), 14, openOf, CELL);
    expect(slot(n, 'outer').w).toBeLessThanOrEqual(14);
    expect(fitsAtEveryDepth(n, CELL, 'cols 14')).toBe(3);
  });

  it('empty and one-item open folders', () => {
    for (const px of [10, 20, 25, 40]) {
      const empty = folder('f', []);
      const e = slot(flowFolder(holding(empty), 48, openIn(empty), px), 'f');
      expect(e.open!.inner.slots).toEqual([]);
      expect(e.w).toBeGreaterThanOrEqual(2);
      for (const size of ['small', 'medium', 'large'] as ItemSize[]) {
        const one = own('f', [tile('a', size)]);
        const s = slot(flowFolder(holding(one), 48, openIn(one), px), 'f');
        expect(s.open!.inner.slots).toHaveLength(1);
        expect(s.w).toBeGreaterThanOrEqual(s.open!.inner.slots[0].w);
        expect(s.open!.inner.slots[0].w, `${size} ${px}px`).toBe(itemSpan(one, one.folder.items[0])); // its size
      }
    }
  });

  it('item wider than cols is clamped to cols, not clipped', () => {
    const r = flowFolder(own('f', [tile('l', 'large'), tile('m', 'medium')]), 6, none, CELL);
    expect(r.slots.map((s) => [s.x, s.y, s.w, s.h])).toEqual([[0, 0, 6, 6], [0, 6, 4, 4]]);
    // An open folder of Large items on 6 columns (only a box below its minimum): it still opens, clamped
    // to the room, its tiles as wide as it and named (never clipped silently); never "blocked".
    const f = own('f', [tile('a', 'large'), tile('b', 'large')]);
    const o = flowFolder(holding(f), 6, openIn(f), CELL);
    const s = slot(o, 'f');
    expect(s.open).toBeDefined();
    expect(s.x + s.w).toBeLessThanOrEqual(6);
    expect(s.open!.inner.scaled!.map((n) => n.id)).toEqual(['a', 'b']);
    expect(o.blocked).toBe(false);
    expect(flowFolder(holding(f), 24, openIn(f), CELL).slots[0].open!.inner.scaled).toBeUndefined();
    // A grid of one column or none still lays out.
    expect(flowFolder(folder('f', mediums(2)), 1, none, CELL).slots.map((x) => [x.x, x.y, x.w])).toEqual([[0, 0, 1], [0, 1, 1]]);
    expect(flowFolder(folder('f', mediums(2)), 0, none, CELL).slots).toHaveLength(2);
  });

  it('phone: open folder full width on its own row', () => {
    const f = folder('f', mediums(3));
    const p = own('p', [tile('m', 'medium'), f, tile('s', 'small')]);
    const r = flowFolder(p, 12, opens({ p: 'f' }), CELL, { phone: true });
    const b = slot(r, 'f');
    expect([b.x, b.y, b.w]).toEqual([0, 4, 12]);
    expect(slot(r, 's').y).toBeGreaterThanOrEqual(b.y + b.h);
    noOverlap(r);
    // Desktop draws it at what its contents take (two Mediums across on the 11 cells it has), below the
    // Medium tile (beside it there are only 8), the Small beside it.
    const d = flowFolder(p, 12, opens({ p: 'f' }), CELL);
    expect([slot(d, 'f').x, slot(d, 'f').y, slot(d, 'f').w]).toEqual([0, 4, 9]);
    expect(slot(flowFolder(p, 24, opens({ p: 'f' }), CELL), 'f').x).toBe(4);
  });

  it('nested open levels stay fast (3 and 4 levels x 30 mixed items < 20 ms)', () => {
    /** `levels` folders, each 30 Small/Large items with the next level open at index 5. */
    const chain = (levels: number) => {
      const m: Record<string, string> = { p: 'L0' };
      const mk = (d: number): FolderItem => {
        const kids: TreeItem[] = Array.from({ length: 30 }, (_, i) => tile(`L${d}t${i}`, i % 2 ? 'large' : 'small'));
        if (d + 1 < levels) { kids.splice(5, 0, mk(d + 1)); m[`L${d}`] = `L${d + 1}`; }
        return own(`L${d}`, kids);
      };
      return { root: holding(mk(0)), openOf: opens(m) };
    };
    for (const levels of [3, 4]) {
      const { root, openOf } = chain(levels);
      for (const cols of [48, 20]) {
        // Each level pages (30 items, at most 4 x 3 Medium); each shows the page its open folder is on.
        const { pageOf } = followOpen(root, cols, openOf, CELL);
        flowFolder(root, cols, openOf, CELL, { pageOf }); // warm up
        const t0 = performance.now();
        const r = flowFolder(root, cols, openOf, CELL, { pageOf });
        const ms = performance.now() - t0;
        expect(ms, `${levels} levels, cols ${cols}`).toBeLessThan(20);
        let s = slot(r, 'L0');
        for (let d = 1; d < levels; d++) s = slot(s.open!.inner, `L${d}`);
        expect(s.open, `${levels} levels, cols ${cols}`).toBeDefined();
      }
    }
  });

  it('1000 items < 20 ms', () => {
    const sizes: ItemSize[] = ['small', 'smallplus', 'medium', 'mediumplus', 'large'];
    const kids: TreeItem[] = Array.from({ length: 1000 }, (_, i) => tile(`t${i}`, sizes[i % 5]));
    const inner = own('open', mediums(20, 'o'));
    kids.splice(500, 0, inner);
    const f = own('f', kids);
    flowFolder(f, 48, opens({ f: 'open' }), CELL); // warm up
    const t0 = performance.now();
    const r = flowFolder(f, 48, opens({ f: 'open' }), CELL);
    const ms = performance.now() - t0;
    expect(r.slots).toHaveLength(1001);
    noOverlap(r);
    expect(ms).toBeLessThan(20);
  });
});

/**
 * Tiles keep their size at every depth (R6): an open block's items are on its parent's cells, at their
 * own size (or as wide as the block, when a box is narrower than an item), and its padding, bar and
 * items fit the block.
 */
function fitsAtEveryDepth(r: FlowResult, px: number, where: string, depth = 1): number {
  let deepest = depth - 1;
  for (const s of r.slots) {
    if (!s.open) continue;
    const b = s.open;
    const at = `${where} › ${s.node.id} (depth ${depth})`;
    expect(b.cols, at).toBe(s.w);
    expect(b.rows, at).toBe(s.h);
    expect(b.innerCols + NESTED_CHROME_CELLS, `${at}: width`).toBeLessThanOrEqual(b.cols);
    expect(b.inner.rows + NESTED_CHROME_CELLS, `${at}: height`).toBeLessThanOrEqual(b.rows);
    noOverlap(b.inner);
    const f = s.node as FolderItem;
    for (const t of b.inner.slots) {
      expect(t.x + t.w, `${at}: ${t.node.id} inside`).toBeLessThanOrEqual(b.innerCols);
      if (!t.open) expect(t.w, `${at}: ${t.node.id} at its size`).toBe(Math.min(itemSpan(f, t.node), b.innerCols));
    }
    deepest = Math.max(deepest, fitsAtEveryDepth(b.inner, px, at, depth + 1));
  }
  return deepest;
}

describe('tiles keep their size at every depth (R6)', () => {
  /** Services › New folder › Deeper (the 1280 e2e case), and one more level. */
  const services = (levels: 2 | 3) => {
    const deepest = levels === 3 ? own('d2', [tile('w1'), tile('w2', 'large')]) : null;
    const deeper = own('d', deepest ? [tile('wiki'), deepest] : [tile('wiki')]);
    const nf = own('nf', [tile('yt'), tile('gh'), deeper]);
    return own('svc', [tile('plex'), nf]);
  };
  const openOf = opens({ svc: 'nf', nf: 'd', d: 'd2' });
  for (const levels of [2, 3] as const) {
    for (const cell of [16, 20, 25.33, 30, 38.67, 52]) {
      it(`${levels} levels open at a ${cell} px cell: every level fits its block, its tiles at their size`, () => {
        for (const cols of [35, 23, 16]) {
          // Every level opens (a level that does not fit after its items is on its parent's next page,
          // shown as the dashboard shows it), fits, its tiles at their size.
          const { r } = followOpen(services(levels), cols, openOf, cell);
          noOverlap(r);
          expect(r.blocked).toBe(false);
          expect(fitsAtEveryDepth(r, cell, `cols ${cols}`), `cols ${cols}`).toBe(levels);
        }
      });
    }
  }
  it('three levels, the deepest with Large items inside a Small-sized middle folder (Review Focus 3)', () => {
    const deep = own('deep', [tile('L1', 'large'), tile('L2', 'large'), tile('s')]);
    const mid = own('mid', [tile('m'), deep], 'small');
    const top = own('top', [tile('a'), mid, tile('b')]);
    const root = own('root', [tile('r'), top, tile('z')]);
    for (const cell of [20, 30, 38]) {
      const { r } = followOpen(root, 30, opens({ root: 'top', top: 'mid', mid: 'deep' }), cell);
      noOverlap(r);
      expect(fitsAtEveryDepth(r, cell, `cell ${cell}`)).toBe(3);
    }
  });
  it('1000 items with 3 levels open < 20 ms', () => {
    const sizes: ItemSize[] = ['small', 'smallplus', 'medium', 'mediumplus', 'large'];
    const l3 = own('l3', mediums(30, 'c'));
    const l2 = own('l2', [...mediums(10, 'b'), l3, ...mediums(10, 'bb')]);
    const l1 = own('l1', [...mediums(10, 'a'), l2, ...mediums(10, 'aa')]);
    const kids: TreeItem[] = Array.from({ length: 1000 }, (_, i) => tile(`t${i}`, sizes[i % 5]));
    kids.splice(500, 0, l1);
    const f = own('f', kids);
    const o = opens({ f: 'l1', l1: 'l2', l2: 'l3' });
    for (const cols of [48, 23]) {
      const { pageOf } = followOpen(f, cols, o, 25.33);
      flowFolder(f, cols, o, 25.33, { pageOf }); // warm up
      const t0 = performance.now();
      const r = flowFolder(f, cols, o, 25.33, { pageOf });
      const ms = performance.now() - t0;
      expect(r.slots).toHaveLength(1001);
      noOverlap(r);
      expect(fitsAtEveryDepth(r, 25.33, `cols ${cols}`)).toBe(3);
      expect(ms, `cols ${cols}`).toBeLessThan(20);
      // Edit mode (batch D3, R3): every level at its maximum, the same budget.
      flowFolder(f, cols, o, 25.33, { pageOf, edit: true }); // warm up
      const e0 = performance.now();
      const e = flowFolder(f, cols, o, 25.33, { pageOf, edit: true });
      const ems = performance.now() - e0;
      expect(e.slots).toHaveLength(1001);
      noOverlap(e);
      expect(ems, `edit mode, cols ${cols}`).toBeLessThan(20);
    }
  });
});

// The Pi Zero tenet: open depth is bounded by the tree (MAX_NESTING_DEPTH), and each level is solved
// for a bounded set of widths, so the work is linear in depth x items, never exponential in depth.
describe('nested open levels: cost is linear in depth (Pi Zero)', () => {
  const sizes: ItemSize[] = ['small', 'smallplus', 'medium', 'mediumplus', 'large'];
  /** `levels` open folders, one inside the next, each with `per` own-size items before the next level. */
  const chain = (levels: number, per: number, mixed: boolean) => {
    const m: Record<string, string> = {};
    let inner: FolderItem | null = null;
    for (let d = levels - 1; d >= 0; d--) {
      const kids: TreeItem[] = Array.from({ length: per }, (_, i) => tile(`L${d}t${i}`, mixed ? sizes[i % 5] : 'medium'));
      if (inner) { kids.splice(Math.floor(per / 2), 0, inner); m[`L${d}`] = inner.id; }
      inner = own(`L${d}`, kids);
    }
    m.p = 'L0';
    return { root: holding(inner!), openOf: opens(m) };
  };
  /**
   * Warm up, then the best of three runs: one layout's cost, not a busy machine's (the budget stays 20 ms).
   * Each paged level shows the page its open folder is on (followOpen), so every level is drawn.
   */
  const timed = (root: FolderItem, openOf: (f: FolderItem) => string | null, cols: number, cell: number) => {
    const { pageOf } = followOpen(root, cols, openOf, cell);
    let r = flowFolder(root, cols, openOf, cell, { pageOf }); // warm up
    let ms = Infinity;
    for (let i = 0; i < 3; i++) {
      const t0 = performance.now();
      r = flowFolder(root, cols, openOf, cell, { pageOf });
      ms = Math.min(ms, performance.now() - t0);
    }
    return { r, ms };
  };
  for (const [levels, per, mixed] of [[6, 12, true], [MAX_NESTING_DEPTH, 12, true], [MAX_NESTING_DEPTH, 3, false]] as const) {
    it(`${levels} levels open, ${per} ${mixed ? 'mixed' : 'Medium'} items each: < 20 ms, and every level fits`, () => {
      const { root, openOf } = chain(levels, per, mixed);
      for (const cols of [48, 23]) {
        const { r, ms } = timed(root, openOf, cols, 25.33);
        noOverlap(r);
        // Every level opens: each is clamped to its parent and pages (R4); its minimum holds the levels inside.
        expect(fitsAtEveryDepth(r, 25.33, `cols ${cols}`), `cols ${cols}`).toBe(levels);
        expect(r.blocked).toBe(false);
        expect(ms, `${levels} levels, cols ${cols}`).toBeLessThan(20);
      }
    });
  }
  it('more room never opens fewer levels: the same tree at cols 48 / 100 / 200 / 400', () => {
    for (const [levels, per] of [[6, 12], [8, 6], [MAX_NESTING_DEPTH, 3]] as const) {
      const { root, openOf } = chain(levels, per, true);
      for (const cell of [20, 25.33, 30, 38.67]) {
        let prev = -1;
        for (const cols of [48, 100, 200, 400]) {
          const { r } = followOpen(root, cols, openOf, cell);
          const depth = fitsAtEveryDepth(r, cell, `cols ${cols}`);
          expect(depth, `${levels}x${per} at ${cell} px: cols ${cols} opened ${depth}, fewer cols opened ${prev}`).toBeGreaterThanOrEqual(prev);
          prev = depth;
        }
      }
    }
  });
  it(`all ${MAX_NESTING_DEPTH} levels open in a roomy box (12 mixed items each) < 20 ms`, () => {
    const { root, openOf } = chain(MAX_NESTING_DEPTH, 12, true);
    for (const [cols, cell] of [[48, 38.67], [120, 38.67], [200, 52]] as const) {
      const { r, ms } = timed(root, openOf, cols, cell);
      noOverlap(r);
      expect(r.blocked, `cols ${cols} cell ${cell}`).toBe(false);
      expect(fitsAtEveryDepth(r, cell, `cols ${cols}`)).toBe(MAX_NESTING_DEPTH);
      expect(ms, `cols ${cols} cell ${cell}`).toBeLessThan(20);
    }
  });
  it('a deep want never forces squeezed in a roomy box', () => {
    const { root, openOf } = chain(4, 4, false);
    for (const cell of [25.33, 38.67]) {
      const { r } = followOpen(root, 200, openOf, cell);
      expect(r.squeezed, `cell ${cell}`).toBe(false);
      expect(r.blocked).toBe(false);
    }
  });
});

describe('pageFolder: a box pages its own items by whole items (paging stays)', () => {
  const ids = (sl: Slot[]) => sl.map((x) => x.node.id);
  it("one: pages match 3.1 exactly (folderPaging's perRow x rows pages, every size, box and count)", () => {
    const boxes = [{ widthPx: 702, heightPx: 302 }, { widthPx: 500, heightPx: 900 }, { widthPx: 130, heightPx: 130 }, { widthPx: 1000, heightPx: 95 }];
    for (const size of ITEM_SIZES) {
      for (const box of boxes) {
        for (const n of [0, 1, 7, 25, 60]) {
          const f = folder('f', mediums(n), { folder: { contentSize: size } });
          for (const asked of [0, 1, 2, 99, -3]) {
            const g = folderPaging(box, size, CELL, n, asked);
            const what = `${size} ${box.widthPx}x${box.heightPx} n=${n} page ${asked}`;
            // On the box's own cells (3.1's perRow x rowsPerPage items of `size`):
            const span = sizeSpan(size);
            const p = pageFolder(f, g.perRow * span, g.rowsPerPage * span, none, CELL, asked);
            expect(p.pages, what).toBe(g.pages);
            expect(ids(p.slots), what).toEqual(f.folder.items.slice(g.start, g.end).map((k) => k.id));
            // And from the px box, page bar included:
            const q = pagedFolder(f, box, CELL, none, asked);
            expect([q.pages, q.page, q.start, q.end, q.pageBar], what).toEqual([g.pages, g.page, g.start, g.end, g.pageBar]);
            expect(ids(q.slots), what).toEqual(ids(p.slots));
          }
        }
      }
    }
  });
  it('own: a box too short for its items pages by whole items (page 2 starts with the first item that did not fit)', () => {
    // 12 x 8 cells: Large (0,0), Medium (8,0), Medium (8,4); the third Medium only fits at y 8.
    const f = own('f', [tile('L', 'large'), tile('m1'), tile('m2'), tile('m3'), tile('s', 'small')]);
    const p1 = pageFolder(f, 12, 8, none, CELL, 0);
    expect(p1.pages).toBe(2);
    expect(ids(p1.slots)).toEqual(['L', 'm1', 'm2']);
    const p2 = pageFolder(f, 12, 8, none, CELL, 1);
    expect(ids(p2.slots)).toEqual(['m3', 's']);
    expect(p2.slots.map((x) => [x.x, x.y])).toEqual([[0, 0], [4, 0]]); // flowed from the top of its page
  });
  it('own: a page is a prefix: a later item that would fit a gap waits for its turn', () => {
    // 23 x 9 cells: two Large side by side; the third Large is past the rows, so the Medium after it
    // (which would fit at x 16) starts page 2 with it.
    const f = own('f', [tile('L1', 'large'), tile('L2', 'large'), tile('L3', 'large'), tile('m')]);
    expect(ids(pageFolder(f, 23, 9, none, CELL, 0).slots)).toEqual(['L1', 'L2']);
    expect(ids(pageFolder(f, 23, 9, none, CELL, 1).slots)).toEqual(['L3', 'm']);
  });
  it('an item taller than the box gets a page of its own, drawn whole (never dropped or clipped)', () => {
    const f = own('f', [tile('L', 'large'), tile('s', 'small')]);
    const p = pageFolder(f, 12, 6, none, CELL, 0);
    expect(p.pages).toBe(2);
    expect(p.slots.map((x) => [x.node.id, x.w, x.h])).toEqual([['L', 8, 8]]);
    expect(ids(pageFolder(f, 12, 6, none, CELL, 1).slots)).toEqual(['s']);
  });
  it('an out-of-range page clamps; an empty folder is one empty page', () => {
    const f = own('f', mediums(5));
    expect(pageFolder(f, 8, 4, none, CELL, 99).page).toBe(2);
    expect(ids(pageFolder(f, 8, 4, none, CELL, 99).slots)).toEqual(['t4']);
    expect(ids(pageFolder(f, 8, 4, none, CELL, -1).slots)).toEqual(['t0', 't1']);
    expect(pageFolder(own('e', []), 8, 4, none, CELL, 0)).toMatchObject({ pages: 1, page: 0, slots: [] });
  });
  it('paging 1000 items is fast (< 20 ms)', () => {
    const f = own('f', Array.from({ length: 1000 }, (_, i) => tile(`t${i}`, (['small', 'medium', 'large'] as const)[i % 3])));
    const t0 = performance.now();
    const p = pageFolder(f, 23, 9, none, CELL, 50);
    expect(performance.now() - t0).toBeLessThan(20);
    expect(p.pages).toBeGreaterThan(50);
  });
});

describe('pagedFolder: an item that cannot fit the box is drawn smaller, inside it, and named', () => {
  it('too short: the item alone on its page is scaled to the rows, at the top-left, and listed as scaled', () => {
    // 12 x 6 cells: a Large (8) tile cannot fit the height.
    const f = own('f', [tile('L', 'large')]);
    const q = pagedFolder(f, { widthPx: 12 * CELL, heightPx: 6 * CELL }, CELL, none, 0);
    expect(q.slots.map((x) => [x.node.id, x.x, x.y, x.w, x.h])).toEqual([['L', 0, 0, 6, 6]]);
    expect(q.scaled.map((n) => n.id)).toEqual(['L']);
  });
  it('too narrow: an item wider than the box is drawn its width, and listed as scaled', () => {
    const f = own('f', [tile('L', 'large'), tile('s', 'small')]);
    const q = pagedFolder(f, { widthPx: 6 * CELL, heightPx: 20 * CELL }, CELL, none, 0);
    expect(q.slots[0]).toMatchObject({ w: 6, h: 6 });
    expect(q.scaled.map((n) => n.id)).toEqual(['L']);
  });
  it('everything fits: nothing is scaled; a one-size folder narrower than one item scales and names it (never a silent clip)', () => {
    expect(pagedFolder(own('f', [tile('L', 'large')]), { widthPx: 20 * CELL, heightPx: 20 * CELL }, CELL, none, 0).scaled).toEqual([]);
    expect(pagedFolder(folder('f', mediums(3)), { widthPx: 20 * CELL, heightPx: 20 * CELL }, CELL, none, 0).scaled).toEqual([]);
    const q = pagedFolder(folder('f', mediums(3)), { widthPx: 2 * CELL, heightPx: 2 * CELL }, CELL, none, 0);
    expect(q.scaled.map((n) => n.id)).toEqual(q.slots.map((x) => x.node.id));
    for (const x of q.slots) expect(x.x + x.w).toBeLessThanOrEqual(2);
  });
});

describe('pagedFolder: a box stored below one item (fix round 1, I2)', () => {
  const cell = 1216 / 48;
  for (const [wPx, hPx] of [[30, 10], [10, 80], [80, 20], [60, 60], [120, 30], [0, 0]]) {
    it(`content ${wPx} x ${hPx} px: no slot past its whole cells; what is not drawn at its size is named`, () => {
      const f = folder('f', mediums(3));
      const q = pagedFolder(f, { widthPx: wPx, heightPx: hPx }, cell, none, 0);
      const cols = Math.floor(wPx / cell + 1e-9), rows = Math.floor((hPx - (q.pageBar ? PAGE_BAR_PX : 0)) / cell + 1e-9);
      for (const x of q.slots) {
        if (x.fitPx !== undefined) {
          // Not one whole cell for any item: the page's one stand-in, fitted to the box (fix round 2), named.
          // Never bigger than its room (review 2, M2), and never nothing: at least 1 px.
          expect(x.fitPx).toBeGreaterThanOrEqual(1);
          expect(x.fitPx).toBeLessThanOrEqual(Math.max(1, Math.min(wPx, hPx - (q.pageBar ? PAGE_BAR_PX : 0))));
          expect(q.scaled.map((n) => n.id)).toContain(x.node.id);
          continue;
        }
        expect(x.x + x.w).toBeLessThanOrEqual(cols);
        expect(x.y + x.h).toBeLessThanOrEqual(rows);
      }
      expect(q.slots.length, 'never no item drawn').toBeGreaterThanOrEqual(1);
      const named = new Set([...q.scaled, ...q.hidden].map((n) => n.id));
      // Every item of the page shown (with no page bar: every item) is drawn at its size or named.
      const mine = q.pageBar ? f.folder.items.slice(q.start, q.end) : f.folder.items;
      for (const t of mine) if (!q.slots.some((x) => x.node.id === t.id && x.w === 4)) expect(named.has(t.id), `${t.id} named`).toBe(true);
    });
  }
});

describe('a box at its minimum never loses its page bar (fix round 2)', () => {
  // The re-review's probe: Small contents, a box exactly at its minimum (4 x 6), 30 Smalls, Rounded.
  for (const cell of [16, 17.9, 18, 21.33, 38.67]) {
    it(`at a ${cell} px cell: the page bar shows, every item is drawn or named (drawn from 18 px); its navigator fits (‹ › at the least)`, () => {
      const min = minOpenFolderCells('small');
      expect(min).toEqual({ w: 4, h: 6 });
      const f = folder('f', Array.from({ length: 30 }, (_, i) => tile(`s${i}`, 'small')), { folder: { contentSize: 'small', shape: 'rounded' }, placement: { x: 0, y: 0, ...min } });
      const m = { columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: 48 * cell };
      // As view and edit mode draw it on this screen: at its stored size (Task 38).
      const content = openFolderContentBox(nodeBox(f.placement!, m), 'rounded');
      const q0 = pagedFolder(f, content, cell, none, 0);
      expect(q0.pageBar, `${cell} px: the page bar`).toBe(true);
      // At its stored size (Task 38) a Small box at its minimum has no whole row beside its page bar on the
      // narrowest grids (16 and 17.9 px cells): its items are then named as not shown, never silently lost.
      // From 18 px cells every item is drawn.
      const seen: string[] = [];
      for (let p = 0; p < q0.pages; p++) {
        const q = pagedFolder(f, content, cell, none, p);
        // Every page draws at least one item (fix round 2: its first, fitted to the box when no whole cell fits).
        expect(q.slots.length, `${cell} px p${p}: an item drawn`).toBeGreaterThanOrEqual(1);
        seen.push(...q.slots.map((x) => x.node.id), ...q.hidden.map((n) => n.id));
        if (cell >= 18) expect(q.hidden, `${cell} px p${p}: nothing hidden`).toEqual([]);
      }
      // Each item exactly once, over every page: drawn there, or named there as not shown.
      expect([...seen].sort()).toEqual(f.folder.items.map((c) => c.id).sort());
      // Its navigator, in the room the bar really has (its content and the box's side padding), at least ‹ ›.
      const parts = fitNav(1, q0.pages, Math.max(0, content.widthPx - 16), PAGE_BAR_COMPACT, content.widthPx + 16);
      expect(parts.some((x) => x.kind === 'prev') && parts.some((x) => x.kind === 'next')).toBe(true);
      expect(navWidthPx(parts, PAGE_BAR_COMPACT, q0.pages)).toBeLessThanOrEqual(content.widthPx + 16 + 0.5);
    });
  }
  it('only a box stored below its minimum may drop its page bar, and it names what it can\'t reach', () => {
    const f = folder('f', Array.from({ length: 30 }, (_, i) => tile(`s${i}`, 'small')), { folder: { contentSize: 'small' } });
    const content = { widthPx: 30, heightPx: 40 };
    expect(pagedFolder(f, content, 16, none, 0).pageBar).toBe(true);
    const q = pagedFolder(f, content, 16, none, 0, undefined, { belowMin: true });
    expect(q.pageBar).toBe(false);
    expect(q.hidden.length + q.slots.length).toBe(30);
  });
});

describe('pagedFolder: a box is drawn at its saved size; an open folder pages (batch D, Ruling D)', () => {
  // Jonathan's dev case: Services, 28 x 12 at 1920, one size Medium; Google duplicated, then New folder
  // (Mediums), open.
  const cell = 1856 / 48;
  const tabM = { columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: 1856 };
  const box = (kids: TreeItem[], w: number, h: number, o: Omit<Partial<FolderItem>, 'folder'> & { folder?: Partial<FolderItem['folder']> } = {}) => {
    const f = folder('services', kids, { placement: { x: 0, y: 0, w, h }, ...o, folder: { shape: 'rounded', ...o.folder } });
    const content = openFolderContentBox(nodeBox(f.placement!, tabM), f.folder.shape);
    return { f, content, fitRows: Math.floor(content.heightPx / cell + 1e-9) };
  };
  const services = (h: number, n = 3, before = 5) => box([...mediums(before, 'g'), folder('nf', mediums(n, 'n'))], 28, h);
  const openNf = opens({ services: 'nf' });
  /** Every page of the box, in order. */
  const pagesOf = (f: FolderItem, content: { widthPx: number; heightPx: number }, openOf: (f: FolderItem) => string | null, pageOf?: (f: FolderItem) => number) => {
    const first = pagedFolder(f, content, cell, openOf, 0, pageOf);
    return Array.from({ length: first.pages }, (_, p) => pagedFolder(f, content, cell, openOf, p, pageOf));
  };
  /** The page rows a block may use (the box's whole cells, less the page bar). */
  const rowsOf = (q: ReturnType<typeof pagedFolder>, content: { heightPx: number }) =>
    Math.floor((content.heightPx - (q.pageBar ? PAGE_BAR_PX : 0)) / cell + 1e-9);

  it('the block goes one row down at full width, inside the box; the items before it keep their places', () => {
    const { f, content, fitRows } = services(12);
    const q = pagedFolder(f, content, cell, openNf, 0);
    const b = q.slots.find((s) => s.node.id === 'nf')!;
    expect(b.open).toBeTruthy();
    expect(b.open!.paged).toBeUndefined();
    expect([b.x, b.y]).toEqual([0, 4]);
    expect(b.y + b.h).toBeLessThanOrEqual(fitRows);
    expect(q.slots.filter((s) => !s.open).map((s) => [s.x, s.y])).toEqual([[0, 0], [4, 0], [8, 0], [12, 0], [16, 0]]);
    expect(q.pageBar).toBe(false);
    expect(q.pages).toBe(1);
  });
  it('four items: one row of four (its maximum is 4 across), below the items before it', () => {
    const { f, content, fitRows } = services(12, 4);
    const q = pagedFolder(f, content, cell, openNf, 0);
    const b = q.slots.find((s) => s.node.id === 'nf')!;
    expect([b.x, b.y]).toEqual([0, 4]);
    expect(b.w).toBeGreaterThan(8);
    expect(b.y + b.h).toBeLessThanOrEqual(fitRows);
  });
  it('no room after the items before it: it moves to the next page, whole, and they stay where they were', () => {
    const { f, content } = services(10);
    const [p0, p1] = pagesOf(f, content, openNf);
    expect(p0.pages).toBe(2);
    expect(p0.pageBar).toBe(true);
    expect(p0.slots.map((s) => [s.node.id, s.x, s.y])).toEqual([['g0', 0, 0], ['g1', 4, 0], ['g2', 8, 0], ['g3', 12, 0], ['g4', 16, 0]]);
    const b = p1.slots.find((s) => s.node.id === 'nf')!;
    expect([b.x, b.y]).toEqual([0, 0]);
    expect(b.open!.paged).toBeUndefined(); // whole: all three of its items
    expect(b.open!.inner.slots).toHaveLength(3);
    expect(b.y + b.h).toBeLessThanOrEqual(rowsOf(p1, content));
  });
  it('a two-level chain at h 8 to 14: always drawn inside the box, on its page, never below it', () => {
    for (const h of [8, 10, 12, 14]) {
      const nf = folder('nf', [...mediums(2, 'n'), folder('deep', mediums(6, 'd'))]);
      const { f, content } = box([...mediums(5, 'g'), nf], 28, h);
      for (const q of pagesOf(f, content, opens({ services: 'nf', nf: 'deep' }))) {
        for (const s of q.slots) expect(s.y + s.h, `h ${h} ${s.node.id}`).toBeLessThanOrEqual(rowsOf(q, content));
      }
    }
  });
  it('bigger than its maximum: it is drawn at its maximum, clamped to the page (R4), and pages its own items', () => {
    const { f, content, fitRows } = box([folder('nf', mediums(40, 'n'))], 28, 12);
    const q = pagedFolder(f, content, cell, openNf, 0);
    expect(q.pages).toBe(1);
    expect(q.pageBar).toBe(false);
    const b = q.slots[0];
    // 4 Medium across (its default maximum) and its chrome; as tall as the page (shorter than 3 rows of them).
    expect([b.x, b.y, b.w, b.h]).toEqual([0, 0, 16 + NESTED_CHROME_CELLS, fitRows]);
    const pg = b.open!.paged!;
    expect(pg.pages).toBeGreaterThan(1);
    expect(pg.pageBar).toBe(true);
    // Each of its items is on exactly one of its pages, and each page fits its block.
    const seen: string[] = [];
    for (let p = 0; p < pg.pages; p++) {
      const bp = pagedFolder(f, content, cell, openNf, 0, (x) => (x.id === 'nf' ? p : 0)).slots[0].open!;
      expect(bp.paged!.page).toBe(p);
      for (const s of bp.inner.slots) {
        seen.push(s.node.id);
        expect(s.y + s.h).toBeLessThanOrEqual(bp.inner.rows);
      }
      // Its page arrows are in its own bar: no page bar of its own under its items; its tiles at their size.
      expect(bp.inner.rows + NESTED_CHROME_CELLS).toBeLessThanOrEqual(b.h);
      for (const s of bp.inner.slots) expect(s.w).toBe(4);
    }
    expect(seen).toEqual(mediums(40, 'n').map((t) => t.id));
    // Asked past its last page: the last.
    expect(pagedFolder(f, content, cell, openNf, 0, () => 99).slots[0].open!.paged!.page).toBe(pg.pages - 1);
  });
  it('a page too short for one of its tiles (a box stored below its minimum): the tile is drawn as tall as the page and named, never clipped silently', () => {
    // A box stored 24 x 7 (below its minimum: an old save) at 1280: its page is about 119 px.
    const c1280 = 1216 / 48;
    const f = folder('services', [folder('nf', mediums(6, 'n'))], { folder: { shape: 'rounded' }, placement: { x: 0, y: 0, w: 24, h: 7 } });
    const content = openFolderContentBox(nodeBox(f.placement!, { columns: 48, unitPx: c1280, rowPx: c1280, innerWidthPx: 1216 }), f.folder.shape);
    const q = pagedFolder(f, content, c1280, openNf, 0);
    const b = q.slots[0].open!;
    expect(b.paged).toBeDefined();
    for (const x of b.inner.slots) expect(x.y + x.h).toBeLessThanOrEqual(b.inner.rows); // nothing past its page
    expect(q.scaled.map((n) => n.id)).toEqual(b.inner.slots.map((x) => x.node.id)); // each named
  });
  it('the same rule at every depth: a folder inside a paged folder is whole on its page, or on the next, or pages itself', () => {
    const deep = folder('deep', mediums(60, 'd'));
    const nf = folder('nf', [...mediums(3, 'n'), deep, ...mediums(2, 'z')]);
    const { f, content } = box([nf], 28, 12);
    const openOf = opens({ services: 'nf', nf: 'deep' });
    const q = pagedFolder(f, content, cell, openOf, 0);
    const pg = q.slots[0].open!.paged!;
    expect(pg.pages).toBeGreaterThan(1);
    // deep is on nf's second page (it does not fit after nf's three tiles), where it takes the whole page and pages.
    const at = (p: number, dp = 0) =>
      pagedFolder(f, content, cell, openOf, 0, (x) => (x.id === 'nf' ? p : x.id === 'deep' ? dp : 0)).slots[0].open!;
    expect(at(0).inner.slots.map((s) => s.node.id)).toEqual(['n0', 'n1', 'n2']);
    const d = at(1).inner.slots[0];
    expect(d.node.id).toBe('deep');
    expect([d.x, d.y, d.w, d.h]).toEqual([0, 0, at(1).innerCols, at(1).inner.rows]);
    expect(d.open!.paged!.pages).toBeGreaterThan(1);
    const seen: string[] = [];
    for (let dp = 0; dp < d.open!.paged!.pages; dp++) seen.push(...at(1, dp).inner.slots[0].open!.inner.slots.map((s) => s.node.id));
    expect(seen).toEqual(mediums(60, 'd').map((t) => t.id));
    // The items after deep go on nf's next page.
    expect(at(2).inner.slots.map((s) => s.node.id)).toEqual(['z0', 'z1']);
  });
  it('items after the block flow on from its place; those that no longer fit go to the next page', () => {
    const nf = folder('nf', mediums(3, 'n'));
    const { f, content } = box([...mediums(5, 'g'), nf, ...mediums(12, 'a')], 28, 14);
    const all = pagesOf(f, content, openNf);
    const at = (id: string) => { const x = all[0].slots.find((s) => s.node.id === id); return x ? [x.x, x.y] : null; };
    expect(at('nf')).toEqual([0, 4]);
    // The block is its want wide (13: three Mediums and its chrome); a0..a2 flow on beside it, on the
    // box's whole cells (27 here: with a folder open, the block's row may use them all).
    expect([at('a0'), at('a1'), at('a2')]).toEqual([[13, 4], [17, 4], [21, 4]]);
    expect(all[1].slots[0].node.id).not.toBe('a0');
    expect(all.length).toBeGreaterThan(1);
    const ids = all.flatMap((q) => q.slots.map((s) => s.node.id));
    expect(ids).toEqual(f.folder.items.map((c) => c.id)); // every item once, in order
    for (const q of all) noOverlap(q as unknown as FlowResult);
  });
  it('a box narrower than the open folder\'s biggest item: it takes the page, its too-big item is drawn smaller and named', () => {
    const nf = own('nf', [tile('L', 'large'), tile('m')]);
    const { f, content } = box([nf], 7, 20, { folder: { itemSizing: 'own' } });
    const q = pagedFolder(f, content, cell, openNf, 0);
    const b = q.slots[0];
    expect(b.open).toBeTruthy();
    expect(b.w).toBe(q.cols);
    expect(q.scaled.map((n) => n.id)).toContain('L');
  });
  it('opening and closing never change the folder it is given (the layout is never touched)', () => {
    const { f, content } = services(8);
    const before = JSON.stringify(f);
    pagesOf(f, content, openNf);
    expect(JSON.stringify(f)).toBe(before);
  });
  for (const rowsTall of [100, 200]) {
    it(`Pi Zero: a 12-level chain through pagedFolder in a 48 x ${rowsTall} box is fast on every page (< 20 ms)`, () => {
      const sizes: ItemSize[] = ['small', 'smallplus', 'medium', 'mediumplus', 'large'];
      const m: Record<string, string> = {};
      let inner: FolderItem | null = null;
      for (let d = 11; d >= 0; d--) {
        const ks: TreeItem[] = Array.from({ length: 12 }, (_, i) => tile(`L${d}t${i}`, sizes[i % 5]));
        if (inner) { ks.splice(6, 0, inner as unknown as TreeItem); m[`L${d}`] = inner.id; }
        inner = own(`L${d}`, ks);
      }
      m.services = 'L0';
      const { f, content } = box([...mediums(5, 'g'), inner as unknown as TreeItem], 48, rowsTall);
      const openOf = opens(m);
      const pages = pagedFolder(f, content, cell, openOf, 0).pages;
      let opened = false;
      for (let p = 0; p < pages; p++) {
        let q = pagedFolder(f, content, cell, openOf, p); // warm up, then the best of three (the budget stays 20 ms)
        let ms = Infinity;
        for (let i = 0; i < 3; i++) {
          const t0 = performance.now();
          q = pagedFolder(f, content, cell, openOf, p);
          ms = Math.min(ms, performance.now() - t0);
        }
        expect(ms, `page ${p}`).toBeLessThan(20);
        if (q.slots.find((s) => s.node.id === 'L0')?.open) opened = true;
      }
      expect(opened).toBe(true);
    });
  }
  // Task 7 review M4: on a phone each open box runs pagedFolder with `phone` (full-width blocks, its own memo
  // keys), so the same 12-level chain is timed on that path too, in a full-width box on a 358 px phone.
  it('Pi Zero: the 12-level chain through pagedFolder({ phone }) on a 358 px phone is fast on every page (< 20 ms)', () => {
    const sizes: ItemSize[] = ['small', 'smallplus', 'medium', 'mediumplus', 'large'];
    const m: Record<string, string> = {};
    let inner: FolderItem | null = null;
    for (let d = 11; d >= 0; d--) {
      const ks: TreeItem[] = Array.from({ length: 12 }, (_, i) => tile(`L${d}t${i}`, sizes[i % 5]));
      if (inner) { ks.splice(6, 0, inner as unknown as TreeItem); m[`L${d}`] = inner.id; }
      inner = own(`L${d}`, ks);
    }
    m.services = 'L0';
    const px = 358 / phoneColumns(358);
    const f = folder('services', [...mediums(5, 'g'), inner as unknown as TreeItem], { folder: { shape: 'rounded', itemSizing: 'own' } });
    const content = { widthPx: 11 * px, heightPx: 200 * px };
    const openOf = opens(m);
    const pages = pagedFolder(f, content, px, openOf, 0, undefined, { phone: true }).pages;
    let opened = false;
    for (let p = 0; p < pages; p++) {
      let q = pagedFolder(f, content, px, openOf, p, undefined, { phone: true });
      let ms = Infinity;
      for (let i = 0; i < 3; i++) {
        const t0 = performance.now();
        q = pagedFolder(f, content, px, openOf, p, undefined, { phone: true });
        ms = Math.min(ms, performance.now() - t0);
      }
      expect(ms, `page ${p}`).toBeLessThan(20);
      const l0 = q.slots.find((s) => s.node.id === 'L0');
      if (l0?.open) {
        opened = true;
        expect([l0.x, l0.w], 'full width on a phone').toEqual([0, q.cols]);
      }
    }
    expect(opened).toBe(true);
  });
  it('flowFolder with no limit keeps the prototype rule: its own place when a block fits there, else the next place it fits', () => {
    const { f } = services(12);
    // Its block is 13 across (three Mediums and its chrome): 4 or 8 columns beside the five tiles are too narrow.
    expect([slot(flowFolder(f, 24, openNf, cell), 'nf').x, slot(flowFolder(f, 24, openNf, cell), 'nf').y]).toEqual([0, 4]);
    expect([slot(flowFolder(f, 28, openNf, cell), 'nf').x, slot(flowFolder(f, 28, openNf, cell), 'nf').y]).toEqual([0, 4]);
    // 16 are left at 36: it opens where its tile was.
    expect([slot(flowFolder(f, 36, openNf, cell), 'nf').x, slot(flowFolder(f, 36, openNf, cell), 'nf').y]).toEqual([20, 0]);
  });
});

describe('a box at its minimum holding a folder open inside, drawn at its stored size on every common screen (Task 38)', () => {
  // The review's R-b case: tiles before, the folder, two after (an open folder brings a page bar). The box is
  // drawn at its stored size in view and edit mode alike (the owner's ruling, Task 38: no render growth).
  // At the reference screen (1920) its minimum holds everything at its size. On a narrower screen the same
  // cells are fewer px while the bars are not, so an item may be drawn smaller there: never past its page,
  // never unreachable, and always named (scaled), never a silent clip.
  it('1024 to 1920, Rounded and Folder flat, 0 / 2 / 6 tiles before: at 1920 nothing smaller; narrower, anything smaller is named; nothing clipped or lost', () => {
    const bad: string[] = [];
    for (const shape of ['folder-flat', 'rounded']) for (const nBefore of [0, 2, 6]) for (const W of [1024, 1280, 1366, 1440, 1536, 1920]) {
      const inner = W - 64, cell = inner / 48;
      const strict = W === 1920;
      const nf = own('nf', [tile('a'), tile('b'), tile('c')]);
      const f0 = folder('box', [...mediums(nBefore, 'g'), nf, tile('z1'), tile('z2')], { folder: { itemSizing: 'own', shape: shape as FolderShape } });
      const min = folderMinCells(f0);
      const f = { ...f0, placement: { x: 0, y: 0, w: min.w, h: min.h } };
      const m = { columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: inner };
      const content = openFolderContentBox(nodeBox(f.placement, m), shape);
      const openOf = opens({ box: 'nf' });
      const q0 = pagedFolder(f, content, cell, openOf, 0);
      if (q0.hidden.length) bad.push(`${shape} ${nBefore} ${W}: unreachable ${q0.hidden.map((n) => n.id)}`);
      const seen: string[] = [];
      for (let p = 0; p < q0.pages; p++) {
        const q = pagedFolder(f, content, cell, openOf, p);
        const named = new Set(q.scaled.map((n) => n.id));
        if (strict && q.scaled.length) bad.push(`${shape} ${nBefore} ${W} p${p}: drawn smaller ${q.scaled.map((n) => n.id)}`);
        for (const x of q.slots) {
          seen.push(x.node.id);
          if (!x.open && x.w !== 4 && !named.has(x.node.id)) bad.push(`${shape} ${nBefore} ${W} p${p}: ${x.node.id} smaller, not named`);
        }
        const b = q.slots.find((x) => x.node.id === 'nf');
        if (b) for (const x of b.open!.inner.slots) {
          seen.push(x.node.id);
          if (x.y + x.h > b.open!.inner.rows) bad.push(`${shape} ${nBefore} ${W}: ${x.node.id} past its page`);
          if (x.w !== 4 && (strict || !named.has(x.node.id))) bad.push(`${shape} ${nBefore} ${W}: ${x.node.id} not at its size${strict ? '' : ', not named'}`);
        }
      }
      // Every item of the box itself is on one of its pages (the open folder's own pages are the sweep's, below).
      for (const id of f0.folder.items.map((c) => c.id))
        if (!seen.includes(id)) bad.push(`${shape} ${nBefore} ${W}: ${id} never shown`);
    }
    expect(bad).toEqual([]);
  });
});

describe('pagedFolder: an open folder is always drawn inside its box (batch D sweep)', () => {
  let cell = 1856 / 48;
  const meds = (n: number, p: string, size: ItemSize = 'medium') => Array.from({ length: n }, (_, i) => tile(`${p}${i}`, size));
  const sub = (id: string, children: TreeItem[], o: Omit<Partial<FolderItem>, 'folder'> & { folder?: Partial<FolderItem['folder']> } = {}) =>
    folder(id, children, o) as unknown as TreeItem;
  const two = opens({ svc: 'nf', nf: 'deep' });
  const scenarios: Record<string, () => { kids: TreeItem[]; openOf: (f: FolderItem) => string | null }> = {
    three: () => ({ kids: [...meds(5, 'g'), sub('nf', meds(3, 'n'))], openOf: opens({ svc: 'nf' }) }),
    two: () => ({ kids: [...meds(5, 'g'), sub('nf', [...meds(2, 'n'), sub('deep', meds(6, 'd'))])], openOf: two }),
    large: () => ({
      kids: [...meds(5, 'g'), sub('nf', [...meds(2, 'n'), sub('deep', [tile('L1', 'large'), ...meds(2, 'e')], { folder: { itemSizing: 'own' } })])],
      openOf: two
    }),
    big: () => ({ kids: [...meds(3, 'g'), sub('nf', meds(12, 'n')), ...meds(4, 'a')], openOf: opens({ svc: 'nf' }) }),
    mixed: () => ({
      kids: [tile('L', 'large'), ...meds(3, 's', 'small'), sub('nf', [...meds(4, 'n'), sub('deep', [tile('X', 'large'), ...meds(5, 'q')], { folder: { itemSizing: 'own' } })]), tile('M')],
      openOf: two
    }),
    late: () => ({ kids: [...meds(14, 'g'), sub('nf', [...meds(3, 'n'), sub('deep', meds(8, 'd'))]), ...meds(2, 'a')], openOf: two }),
    huge: () => ({ kids: [...meds(2, 'g'), sub('nf', [...meds(30, 'n'), sub('deep', meds(30, 'd'))]), ...meds(3, 'a')], openOf: two })
  };
  /** Every item reached at every depth, over every page at every level (each level's pages walked). */
  /** `strict`: every tile at its size (the reference screen); else one drawn smaller must be named (scaled). */
  function reach(f: FolderItem, content: { widthPx: number; heightPx: number }, openOf: (f: FolderItem) => string | null, bad: string[], tag: string, strict = true): string[] {
    const ids: string[] = [];
    const pageOf: Record<string, number> = {};
    const q0 = pagedFolder(f, content, cell, openOf, 0);
    for (let p = 0; p < q0.pages; p++) {
      const walk = (slots: Slot[], rows: number, path: string): void => {
        for (const s of slots) {
          // Never past its page (ruling E: a box at or above its minimum holds every level open, a row at least).
          if (s.y + s.h > rows) bad.push(`${tag} ${path}: ${s.node.id} ends at ${s.y + s.h} > ${rows}`);
          ids.push(s.node.id);
          if (!s.open) continue;
          // Tiles keep their size (R6), never named smaller, at every depth — at the reference screen. Narrower
          // (the box at its stored size, Task 38) one drawn smaller is named, never a silent clip.
          const named = new Set((s.open.inner.scaled ?? []).map((n) => n.id));
          if (strict && named.size) bad.push(`${tag} ${path}: ${s.node.id} names items drawn smaller`);
          for (const x of s.open.inner.slots)
            if (!x.open && x.w !== itemSpan(s.node as FolderItem, x.node) && (strict || !named.has(x.node.id))) bad.push(`${tag} ${path}: ${x.node.id} not at its size${strict ? '' : ', not named'}`);
          if (!s.open.paged) { walk(s.open.inner.slots, Infinity, `${path}/${s.node.id}`); continue; }
          const id = s.node.id;
          const pages = s.open.paged.pages;
          for (let ip = 0; ip < pages; ip++) {
            pageOf[id] = ip;
            const again = findOpen(pagedFolder(f, content, cell, openOf, p, (x) => pageOf[x.id] ?? 0).slots, id)!;
            walk(again.open!.inner.slots, again.open!.inner.rows, `${path}/${id}#${ip}`);
          }
          pageOf[id] = 0;
        }
      };
      const q = pagedFolder(f, content, cell, openOf, p);
      for (let i = 0; i < q.slots.length; i++)
        for (let j = i + 1; j < q.slots.length; j++) if (overlaps(q.slots[i], q.slots[j])) bad.push(`${tag} p${p}: overlap ${q.slots[i].node.id}/${q.slots[j].node.id}`);
      walk(q.slots, Math.max(q.rows, Math.floor((content.heightPx - (q.pageBar ? PAGE_BAR_PX : 0)) / cell + 1e-9)), `p${p}`);
    }
    return ids;
  }
  const findOpen = (slots: Slot[], id: string): Slot | undefined => {
    for (const s of slots) {
      if (s.node.id === id) return s;
      if (s.open) { const t = findOpen(s.open.inner.slots, id); if (t) return t; }
    }
    return undefined;
  };
  for (const name of Object.keys(scenarios)) {
    it(`${name}: every box from 12 x 6 to 48 x 40 at or above its minimum, at 1920 / 1366 / 1280 / 1024, Rounded and Folder flat: every item reached exactly once, nothing clipped, tiles at their size at 1920 (narrower: any drawn smaller named), nothing overlaps; items before the open folder keep their closed places`, () => {
      const bad: string[] = [];
      let checked = 0;
      // The tab cells at 1920, 1366, 1280 and 1024 (canvas = width less 64 px), Rounded and Folder flat
      // (the default, with its tab allowance): the box drawn at its stored size, as view and edit mode draw it (Task 38).
      for (const W of [1920, 1366, 1280, 1024]) for (const shape of ['rounded', 'folder-flat']) {
      cell = (W - 64) / 48;
      const m = { columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: W - 64 };
      for (let w = 12; w <= 48; w += 4) {
        for (let h = 6; h <= 40; h += W === 1920 ? 2 : 4) {
          const { kids, openOf } = scenarios[name]();
          const f0 = folder('svc', kids, { folder: { shape: shape as FolderShape }, placement: { x: 0, y: 0, w, h } });
          // At or above its minimum only (ruling E; below it the handles stop, and old data is grown at upgrade).
          const min = folderMinCells(f0);
          if (w < min.w || h < min.h) continue;
          checked++;
          const f = f0;
          const tag = `${W} ${shape} w${w} h${h}`;
          const content = openFolderContentBox(nodeBox(f.placement!, m), f.folder.shape);
          const ids = reach(f, content, openOf, bad, tag, W === 1920);
          // Each item of every open level is seen exactly once (a closed folder's items are not drawn).
          const want: string[] = [];
          const levels = (c: TreeItem[], parent: FolderItem) => {
            const open = openOf(parent);
            for (const n of c) { want.push(n.id); if (n.kind === 'folder' && n.id === open) levels((n as FolderItem).folder.items, n as FolderItem); }
          };
          levels(kids, f);
          if (JSON.stringify([...ids].sort()) !== JSON.stringify([...want].sort()) || new Set(ids).size !== ids.length) bad.push(`${tag}: items ${ids.length} unique ${new Set(ids).size}`);
          // The items before the open folder: on its page, where they are with nothing open.
          const bi = kids.findIndex((k) => k.id === 'nf');
          const shut = pagedFolder(f, content, cell, none, 0);
          const q = pagedFolder(f, content, cell, openOf, 0);
          for (let i = 0; i < bi; i++) {
            const a = q.slots.find((s) => s.node.id === kids[i].id), c = shut.slots.find((s) => s.node.id === kids[i].id);
            if (a && c && (a.x !== c.x || a.y !== c.y)) bad.push(`${tag}: ${kids[i].id} moved`);
          }
        }
      }
      }
      expect(checked).toBeGreaterThan(10);
      expect(bad).toEqual([]);
    });
  }
});

describe('a folder inside a folder: its maximum in its own tiles (batch D2: R2, R4, R5)', () => {
  const C = 1856 / 48; // 1920: its bar needs 6 cells
  const mt = (cols: number, rows: number) => ({ folder: { maxTiles: { cols, rows } } });
  /** f open alone in a parent of `cols` cells and (optionally) `rows` page rows. */
  const blockOf = (f: FolderItem, cols = 48, rows?: number, px = C, pageOf?: PageOf) =>
    slot(flowFolder(holding(f), cols, openIn(f), px, { fitRows: rows, pageOf }), f.id).open!;
  it('missing is 4 x 3 of its own tiles; a stored one is read; a value the server would refuse reads as the default', () => {
    expect(maxTilesOf(folder('f', []))).toEqual({ cols: 4, rows: 3 });
    expect(maxTilesOf(folder('f', [], mt(6, 2)))).toEqual({ cols: 6, rows: 2 });
    expect(maxTilesOf(folder('f', [], mt(0, 13)))).toEqual({ cols: 4, rows: 3 });
    expect(maxTilesOf(folder('f', [], { folder: { maxTiles: { cols: 2.5, rows: '2' } } } as never))).toEqual({ cols: 4, rows: 3 });
  });
  it('default 4 x 3: 12 Mediums fill it exactly (16 x 12 cells and its chrome), one page', () => {
    const b = blockOf(folder('f', mediums(12)));
    expect([b.cols, b.rows, b.innerCols, b.inner.rows]).toEqual([17, 13, 16, 12]);
    expect(b.paged).toBeUndefined();
  });
  it('fewer contents draw it smaller (R2): 2 Mediums are 2 x 1, 5 are 4 across and 2 down', () => {
    expect([blockOf(folder('f', mediums(2))).innerCols, blockOf(folder('f', mediums(2))).inner.rows]).toEqual([8, 4]);
    expect([blockOf(folder('f', mediums(5))).innerCols, blockOf(folder('f', mediums(5))).inner.rows]).toEqual([16, 8]);
    // An empty folder: as narrow as its bar, a row for its "Empty folder" note.
    const e = blockOf(folder('f', []));
    expect([e.innerCols, e.inner.rows]).toEqual([barMinCols(C) - NESTED_CHROME_CELLS, 2]);
  });
  it('more contents than its maximum page (R1): at its maximum, 12 a page, every item on one page', () => {
    const f = folder('f', mediums(20));
    const b = blockOf(f);
    expect([b.cols, b.rows]).toEqual([17, 13]);
    expect(b.paged!.pages).toBe(2);
    expect(b.paged!.starts).toEqual([0, 12]);
    expect(blockOf(f, 48, undefined, C, () => 1).inner.slots.map((s) => s.node.id)).toEqual(mediums(8).map((_, i) => `t${12 + i}`));
    // A stored maximum: 2 x 1 Medium, two a page.
    const g = folder('g', mediums(5), mt(2, 1));
    const gb = blockOf(g);
    expect([gb.innerCols, gb.inner.rows, gb.paged!.pages]).toEqual([8, 4, 3]);
  });
  it("its tile unit: 'one' counts in its contents size, 'own' in Medium (whatever its tiles' sizes)", () => {
    expect(tileUnitCells(folder('f', [], { folder: { contentSize: 'small' } }))).toBe(2);
    expect(tileUnitCells(folder('f', [], { folder: { contentSize: 'large' } }))).toBe(8);
    expect(tileUnitCells(own('f', []))).toBe(4);
    // 'one' Small: 4 x 3 Smalls (8 x 6 cells) a page; 20 Smalls page.
    const one = blockOf(folder('f', mediums(20), { folder: { contentSize: 'small' } }));
    expect([one.innerCols, one.inner.rows, one.paged!.pages]).toEqual([8, 6, 2]);
    // 'own' Small tiles: the maximum is 4 x 3 Medium (16 x 12 cells), so 20 Smalls fit: 8 across, 3 down.
    const smalls = own('f', Array.from({ length: 20 }, (_, i) => tile(`s${i}`, 'small')));
    const ob = blockOf(smalls);
    expect([ob.innerCols, ob.inner.rows, ob.paged]).toEqual([16, 6, undefined]);
    // A Large in an 'own' folder whose maximum is 1 x 1 Medium: raised to its minimum (one Large), so it
    // fits and pages — never overflows.
    const big = own('b', [tile('L', 'large'), tile('m')]);
    big.folder.maxTiles = { cols: 1, rows: 1 };
    const bb = blockOf(big);
    expect([bb.innerCols, bb.inner.rows, bb.paged!.pages]).toEqual([8, 8, 2]);
    for (const x of bb.inner.slots) expect(x.w).toBe(itemSpan(big, x.node));
  });
  it('clamped to a smaller parent (R4): drawn at the parent\'s size and pages; the stored maximum is untouched', () => {
    const f = folder('f', mediums(12));
    const before = JSON.stringify(f);
    // A parent page 10 x 9 cells: 9 x 8 inside it, four Mediums (2 x 2) a page.
    const b = blockOf(f, 10, 9);
    expect(b.cols).toBeLessThanOrEqual(10);
    expect(b.rows).toBeLessThanOrEqual(9);
    expect([b.innerCols, b.inner.rows, b.paged!.pages]).toEqual([9, 8, 3]);
    expect(b.squeezed).toBe(true);
    // Every item reached exactly once over its pages.
    const seen: string[] = [];
    for (let p = 0; p < b.paged!.pages; p++) seen.push(...blockOf(f, 10, 9, C, () => p).inner.slots.map((s) => s.node.id));
    expect(seen).toEqual(f.folder.items.map((c) => c.id));
    expect(JSON.stringify(f)).toBe(before);
    expect(maxTilesOf(f)).toEqual({ cols: 4, rows: 3 });
  });
  it('its tile grid is never more than its maximum at any screen width; the bar only widens its outline (fix round 1, I1)', () => {
    const perRow = (b: ReturnType<typeof blockOf>) => {
      const rows = new Map<number, number>();
      for (const x of b.inner.slots) rows.set(x.y, (rows.get(x.y) ?? 0) + 1);
      return Math.max(...rows.values());
    };
    for (const px of [16, 1024 / 48 - 4 / 3, 1856 / 48]) {
      // No stored maximum, Small contents: 4 x 3 Smalls a page (12), 4 a row, at every cell.
      const small = folder('f', mediums(20), { folder: { contentSize: 'small' } });
      const sb = blockOf(small, 48, undefined, px);
      expect(perRow(sb), `${px} px: Small, 4 a row`).toBe(4);
      expect(sb.inner.slots, `${px} px: 12 a page`).toHaveLength(12);
      expect(sb.paged!.starts, `${px} px`).toEqual([0, 12]);
      for (const x of sb.inner.slots) expect(x.x + x.w, `${px} px: inside its 8-cell grid`).toBeLessThanOrEqual(8);
      // Its outline is still as wide as its bar needs.
      expect(sb.cols * px, `${px} px: its bar fits`).toBeGreaterThanOrEqual(innerBarMinPx(px) - 0.5);
      // maxTiles 1 column of Mediums: one a row, three a page.
      const one = folder('g', mediums(7), mt(1, 3));
      const ob = blockOf(one, 48, undefined, px);
      expect(perRow(ob), `${px} px: 1 column`).toBe(1);
      expect(ob.inner.slots, `${px} px: 3 a page`).toHaveLength(3);
      expect(ob.paged!.pages, `${px} px`).toBe(3);
      expect(ob.cols * px, `${px} px: its bar fits`).toBeGreaterThanOrEqual(innerBarMinPx(px) - 0.5);
    }
  });
  it('never narrower than its title bar: its bar cells at the screen\'s cell, never more than every minimum keeps', () => {
    expect(NESTED_BAR_MIN_CELLS).toBe(Math.ceil(innerBarMinPx(MIN_GRID_CELL_PX) / MIN_GRID_CELL_PX));
    expect(barMinCols(MIN_GRID_CELL_PX)).toBe(NESTED_BAR_MIN_CELLS);
    expect(barMinCols(0)).toBe(NESTED_BAR_MIN_CELLS);
    for (const px of [16, 18.75, 20, 21.33, 25.33, 38.67, 52]) {
      expect(barMinCols(px) * px, `${px} px`).toBeGreaterThanOrEqual(innerBarMinPx(px));
      expect(barMinCols(px)).toBeLessThanOrEqual(NESTED_BAR_MIN_CELLS);
      expect(blockOf(folder('f', [tile('a', 'small')]), 48, undefined, px).cols, `${px} px`).toBe(Math.max(barMinCols(px), 2 + NESTED_CHROME_CELLS));
    }
  });
  it('a box at its minimum holds a folder open inside it with its whole bar, at every desktop cell', () => {
    for (const px of [16, 21.33, 25.33, 38.67]) {
      const nf = folder('nf', mediums(12));
      const box = folder('box', [nf], { folder: { itemSizing: 'own' } });
      const min = itemsMinCells(box);
      const b = slot(flowFolder(box, min.w, opens({ box: 'nf' }), px, { fitRows: min.h }), 'nf');
      expect(b.w * px, `${px} px: its bar fits`).toBeGreaterThanOrEqual(innerBarMinPx(px) - 0.5);
      expect(b.x + b.w).toBeLessThanOrEqual(min.w);
      expect(b.y + b.h).toBeLessThanOrEqual(min.h);
      expect(b.open!.inner.slots.length).toBeGreaterThan(0);
    }
  });
});

describe('edit mode outlines a folder inside a folder at its maximum, drawn as view mode (R3; Task 6 page-count bug)', () => {
  const C = 1856 / 48;
  const host = (f: FolderItem, before: TreeItem[] = []) => folder('host', [...before, f]);
  const at = (f: FolderItem, edit: boolean, cols = 48, rows?: number, before: TreeItem[] = []) =>
    flowFolder(host(f, before), cols, opens({ host: f.id }), C, { fitRows: rows, edit });
  const shape = (r: ReturnType<typeof flowFolder>) => r.slots.map((s) => [s.node.id, s.x, s.y, s.w, s.h]);
  it('two Mediums: the block, its items and its place are view mode\'s; its 4 x 3 maximum is what its handles set', () => {
    const f = folder('f', mediums(2));
    const v = slot(at(f, false), 'f').open!;
    const e = slot(at(f, true), 'f').open!;
    expect([v.innerCols, v.inner.rows]).toEqual([8, 4]);
    expect(e.atMax).toBe(true);
    expect([e.cols, e.rows, e.innerCols]).toEqual([v.cols, v.rows, v.innerCols]);
    expect(e.max).toEqual({ cols: 17, rows: 13 });
    expect(e.inner.slots.map((s) => [s.node.id, s.x, s.y, s.w, s.h])).toEqual(v.inner.slots.map((s) => [s.node.id, s.x, s.y, s.w, s.h]));
    expect(v.atMax).toBeUndefined();
    expect(v.max).toBeUndefined();
  });
  it('a stored maximum (2 x 2) and a parent smaller than it (clamped: R4); its room is reported for the handles', () => {
    const f = folder('f', mediums(2), { folder: { maxTiles: { cols: 2, rows: 2 } } });
    const e = slot(at(f, true), 'f').open!;
    expect([e.max!.cols - NESTED_CHROME_CELLS, e.max!.rows - NESTED_CHROME_CELLS]).toEqual([Math.max(8, barMinCols(C) - 1), 8]);
    expect(e.room).toEqual({ cols: 47, rows: Infinity });
    const big = folder('g', mediums(30), { folder: { maxTiles: { cols: 12, rows: 12 } } });
    const c = slot(at(big, true, 20, 10), 'g').open!;
    expect(c.max).toEqual({ cols: 20, rows: 10 });
    expect(c.room).toEqual({ cols: 19, rows: 9 });
  });
  it('T1 (owner try): an empty folder after two tiles in an 18-cell folder — its room, maximum and outline start where it is, so its handles never reach past the folder holding it', () => {
    // The Sample case: a folder on the tab holding Netflix and Spotify (Mediums) and a new, empty folder
    // open in place after them. Its room was its parent's whole page from the left edge, so the 4 x 3
    // default maximum was outlined from its own top-left, far past the folder holding it.
    const f = own('f', []);
    for (const [cols, rows] of [[17, 13], [18, 14], [24, 10], [30, 20]] as const) {
      const s = slot(at(f, true, cols, rows, mediums(2, 'm')), 'f');
      const e = s.open!;
      expect(s.x, `${cols}: it sits after the two tiles`).toBe(8);
      expect(e.room).toEqual({ cols: cols - s.x - NESTED_CHROME_CELLS, rows: rows - s.y - NESTED_CHROME_CELLS });
      expect(s.x + e.max!.cols, `${cols}: its maximum stays inside`).toBeLessThanOrEqual(cols);
      expect(s.y + e.max!.rows, `${cols}: its maximum stays inside`).toBeLessThanOrEqual(rows);
      const lim = maxTilesLimits(f, e.room!);
      // Every maximum its handles can set (and the stored one, clamped as the press shows it) outlines inside.
      const shown = [clampMaxTiles(maxTilesOf(f), lim), lim.max, lim.min];
      for (const t of shown) {
        const o = maxOutline(f, t, e.room!, C);
        expect(s.x + o.w, `${cols}: ${t.cols} x ${t.rows} across`).toBeLessThanOrEqual(cols);
        expect(s.y + o.h, `${cols}: ${t.cols} x ${t.rows} down`).toBeLessThanOrEqual(rows);
      }
    }
  });
  it('maxOutline is the maximum edit mode outlines, for every maximum the handles can set', () => {
    const f = own('f', mediums(3));
    for (let cols = 1; cols <= 6; cols++)
      for (let rows = 1; rows <= 4; rows++) {
        const g = { ...f, folder: { ...f.folder, maxTiles: { cols, rows } } };
        const e = slot(at(g, true, 30, 18), 'f').open!;
        expect(maxOutline(g, { cols, rows }, e.room!, C), `${cols} x ${rows}`).toEqual({ w: e.max!.cols, h: e.max!.rows });
      }
  });
  it('the parent\'s flow is view mode\'s: same places and same pages (nothing of edit mode lies over the items after it)', () => {
    const f = folder('f', mediums(1));
    const v = at(f, false, 24, undefined, mediums(1, 'a'));
    const e = at(f, true, 24, undefined, mediums(1, 'a'));
    noOverlap(v);
    noOverlap(e);
    expect(shape(e)).toEqual(shape(v));
  });
  it('deeper levels: every open folder is outlined at its maximum, each clamped to the one around it; all drawn as view mode', () => {
    const deep = folder('deep', mediums(1));
    const mid = folder('mid', [deep], { folder: { maxTiles: { cols: 5, rows: 3 } } });
    const r = flowFolder(folder('host', [mid]), 48, opens({ host: 'mid', mid: 'deep' }), C, { edit: true });
    const rv = flowFolder(folder('host', [mid]), 48, opens({ host: 'mid', mid: 'deep' }), C);
    const m = slot(r, 'mid').open!;
    const d = slot(m.inner, 'deep').open!;
    expect(m.atMax && d.atMax).toBe(true);
    expect(shape(r)).toEqual(shape(rv));
    expect(shape(m.inner)).toEqual(shape(slot(rv, 'mid').open!.inner));
    expect(d.max!.cols).toBeLessThanOrEqual(m.max!.cols - NESTED_CHROME_CELLS);
    expect(d.max!.rows).toBeLessThanOrEqual(m.max!.rows - NESTED_CHROME_CELLS);
    // C1 (re-review 2): the deeper folder, its edit edge and its handles (R3': inside its own drawn block) lie
    // inside what its parent draws, also when the parent is shrunk to its contents.
    const ds = slot(m.inner, 'deep');
    expect(ds.x + ds.w).toBeLessThanOrEqual(m.innerCols);
    expect(ds.y + ds.h).toBeLessThanOrEqual(m.inner.rows);
    expect(m.innerCols, 'the parent is drawn shrunk (R2), smaller than its maximum').toBeLessThan(m.max!.cols - NESTED_CHROME_CELLS);
    // And beside a tile, in a shrunk parent:
    const mid2 = folder('mid2', [...mediums(1, 'a'), deep], { folder: { maxTiles: { cols: 6, rows: 4 } } });
    const r2 = flowFolder(folder('host', [mid2]), 48, opens({ host: 'mid2', mid2: 'deep' }), C, { edit: true });
    const m2 = slot(r2, 'mid2').open!;
    const d2 = slot(m2.inner, 'deep');
    expect(d2.open!.atMax).toBe(true);
    expect(d2.x + d2.w).toBeLessThanOrEqual(m2.innerCols);
    expect(d2.y + d2.h).toBeLessThanOrEqual(m2.inner.rows);
  });
  it('the bug: an open folder inside an open inner folder pages that folder the same in both modes (2 pages, not 3)', () => {
    // Jonathan's shape: an inner folder (maxTiles 6 x 3) of 9 tiles, a folder (open inside it) and 6 more tiles.
    const nf2 = folder('nf2', mediums(1, 'h'));
    const nf = folder('nf', [...mediums(9, 'g'), nf2, ...mediums(6, 'j')], { folder: { maxTiles: { cols: 6, rows: 3 } } });
    for (const px of [21.33, 25.33, 38.67]) {
      for (const rows of [20, 23, 30]) {
        const o = opens({ host: 'nf', nf: 'nf2' });
        const pv = slot(flowFolder(folder('host', [nf]), 25, o, px, { fitRows: rows }), 'nf').open!;
        const pe = slot(flowFolder(folder('host', [nf]), 25, o, px, { fitRows: rows, edit: true }), 'nf').open!;
        expect(pe.paged?.pages, `${px} px, ${rows} rows: pages`).toBe(pv.paged?.pages);
        expect(pe.paged?.starts, `${px} px, ${rows} rows: items a page`).toEqual(pv.paged?.starts);
        expect(pe.inner.slots.map((x) => [x.node.id, x.x, x.y, x.w, x.h])).toEqual(pv.inner.slots.map((x) => [x.node.id, x.x, x.y, x.w, x.h]));
      }
    }
  });
});

describe('phones keep sizes (Task 7; ruling 7; revision: folders full width, maximum height applies)', () => {
  // The wire form: a tile on a tab is placed by its corner, its Size its span (2, 4 or 8 cells); only a wide note
  // keeps its own box. (These were written with a w and h on every tile, which the server never sends: the phone
  // then read the span from them, and drew every real tile Medium.)
  const SIZE_OF: Record<number, string> = { 2: 'small', 4: 'medium', 8: 'large' };
  const placed = (id: string, x: number, y: number, w: number, h = w): TreeItem =>
    (w === h && SIZE_OF[w]
      ? { kind: 'link', id, name: id, link: { url: 'http://x', statusCheck: false }, size: SIZE_OF[w], placement: { x, y } }
      : { kind: 'note', id, name: id, note: {}, size: 'medium', placement: { x, y, w, h } }) as unknown as TreeItem;
  const box = (id: string, p: { x: number; y: number; w: number; h: number }, children: TreeItem[], o: Omit<Partial<FolderItem>, 'folder'> & { folder?: Partial<FolderItem['folder']> } = {}): FolderItem =>
    ({ ...folder(id, children, { ...o, folder: { itemSizing: 'own', ...o.folder } }), placement: p }) as FolderItem;
  const tabSlot = (r: { slots: { node: unknown; x: number; y: number; w: number; h: number }[] }, id: string) => {
    const s = r.slots.find((x) => (x.node as { id?: string }).id === id);
    if (!s) throw new Error(`no slot ${id}`);
    return [s.x, s.y, s.w, s.h];
  };
  const stored = (f: FolderItem) => (!f.folder.open ? null : f.placement!.h);

  it('phoneColumns: 12 at 480 px and below, else max(12, floor(w / 32))', () => {
    expect(phoneColumns(358)).toBe(12);
    expect(phoneColumns(700)).toBe(21);
    expect(phoneColumns(480)).toBe(12);
    expect(phoneColumns(481)).toBe(15);
    expect(phoneColumns(767)).toBe(23);
    expect(phoneColumns(0)).toBe(12);
    expect(phoneColumns(NaN)).toBe(12);
  });

  it('phone: Medium is a third of the width, Large two thirds (the tab keeps every item\'s span)', () => {
    const cols = phoneColumns(358);
    const r = phoneTabFlow([placed('m', 0, 0, 4), placed('l', 4, 0, 8), placed('s', 12, 0, 2), placed('m2', 14, 0, 4)], cols, stored);
    expect(tabSlot(r, 'm')).toEqual([0, 0, 4, 4]);
    expect(tabSlot(r, 'm')[2] / cols).toBeCloseTo(1 / 3);
    expect(tabSlot(r, 'l')).toEqual([4, 0, 8, 8]);
    expect(tabSlot(r, 'l')[2] / cols).toBeCloseTo(2 / 3);
    // First fit in reading order: the Small and the second Medium fill the space under the first Medium.
    expect(tabSlot(r, 's')).toEqual([0, 4, 2, 2]);
    expect(tabSlot(r, 'm2')).toEqual([0, 6, 4, 4]);
    // A wider phone has more cells of about the same size: the same spans, more across.
    const w = phoneTabFlow([placed('m', 0, 0, 4), placed('l', 4, 0, 8), placed('m2', 14, 0, 4)], phoneColumns(700), stored);
    expect(tabSlot(w, 'm2')).toEqual([12, 0, 4, 4]);
    // Nothing is wider than the phone (a 48-wide item is drawn the phone's width).
    expect(tabSlot(phoneTabFlow([placed('wide', 0, 0, 48, 2)], 12, stored), 'wide')).toEqual([0, 0, 12, 2]);
  });

  it('phone: an open box takes the full width on its own row at its stored height; a closed one is its square', () => {
    const open = box('b', { x: 10, y: 0, w: 20, h: 10 }, mediums(3));
    // Closed: its placement is its open box (as stored); it is drawn as its Medium square.
    const shut = box('c', { x: 30, y: 0, w: 12, h: 8 }, mediums(2), { folder: { open: false } });
    const r = phoneTabFlow([placed('a', 0, 0, 4), open, shut, placed('z', 0, 20, 2)], 12, stored);
    expect(tabSlot(r, 'a')).toEqual([0, 0, 4, 4]);
    expect(tabSlot(r, 'b')).toEqual([0, 4, 12, 10]);
    expect(tabSlot(r, 'c')).toEqual([0, 14, 4, 4]);
    expect(tabSlot(r, 'z')).toEqual([4, 14, 2, 2]);
    // An unreadable item keeps a Medium square (its placeholder), never dropped.
    const bad = phoneTabFlow([{ kind: 'link', id: 'x' }, placed('a', 0, 0, 4)], 12, stored);
    expect(bad.slots).toHaveLength(2);
    expect(tabSlot(bad, 'x')).toEqual([0, 0, 4, 4]);
  });

  // Task 7 review M1, fixed in Batch I (Task 8 concern 1: no silent unreachable pages) and fix round 1 (I1,
  // Jonathan 2026-11-09: "say so on tap"): on a phone every level open inside another is one cell narrower
  // (its own chrome), so a chain of open folders runs out of width. On the narrowest phone (320 px: 12 cells
  // of 26.7 px) the ‹ › arrows fit, with the name given way, through 7 levels; at 8 and 9 the bar shows the
  // more-pages note in their place (a 24 px target at least); from 10 the bar has no room even for the note,
  // so such a folder is not opened there (TOO_DEEP_TEXT; Folder.svelte) — never drawn with nothing.
  it('the narrowest phone: ‹ › through 7 levels, the note at 8 and 9, and from 10 a folder is too narrow to open', () => {
    const px = 320 / phoneColumns(320);
    let chain: FolderItem = own('L12', mediums(30, 'x'));
    const map: Record<string, string> = {};
    for (let d = 11; d >= 0; d--) { const p = own(`L${d}`, [chain]); map[p.id] = chain.id; chain = p; }
    const r = flowFolder(chain, phoneColumns(320) - NESTED_CHROME_CELLS, opens(map), px, { phone: true, fitRows: 200 });
    const m = innerNavMetrics(px);
    const arrows: boolean[] = [];
    const drawable: boolean[] = [];
    const noteRoom: number[] = [];
    let slots = r.slots;
    for (let depth = 1; depth <= 12; depth++) {
      const s = slots.find((x) => x.open)!;
      expect(s, `level ${depth} open`).toBeTruthy();
      const pages = s.open!.paged?.pages ?? 1;
      const budget = innerNavBudgetPx({ widthPx: s.w * px, cellPx: px, icon: true, iconBacked: true, name: 'Name' });
      const fit = innerArrowsFit(budget, Math.max(2, pages), m);
      arrows.push(fit);
      drawable.push(innerFolderDrawable(s.w * px, px));
      // The note's room (it takes the icon's and name's place) is the bar's free room.
      const free = innerBarFreePx(s.w * px, px);
      expect(Math.abs(free - (budget + NAME_MIN_PX + Math.min(18, px * 0.5) + px * 0.2 + 4.8))).toBeLessThan(1e-9);
      if (!fit) noteRoom.push(free);
      slots = s.open!.inner.slots;
    }
    expect(arrows).toEqual([true, true, true, true, true, true, true, false, false, false, false, false]);
    expect(drawable).toEqual([true, true, true, true, true, true, true, true, true, false, false, false]);
    // Wherever it can be opened and its arrows don't fit, the note has a full 24 px target.
    expect(noteRoom[0]).toBeGreaterThanOrEqual(24);
    expect(noteRoom[1]).toBeGreaterThanOrEqual(24);
  });

  it('the open-here threshold follows the geometry at every phone width: drawable always means arrows or a 24 px note', () => {
    for (const widthPx of [320, 358, 400, 540, 767]) {
      const cols = phoneColumns(widthPx);
      const px = widthPx / cols;
      let firstRefused = 0;
      // Level d open inside a box is (cols - d) cells across (one cell of chrome per level).
      for (let d = 1; cols - d >= 1; d++) {
        const w = (cols - d) * px;
        const ok = innerFolderDrawable(w, px);
        if (!ok && !firstRefused) firstRefused = d;
        if (firstRefused) expect(ok, `${widthPx} px, level ${d}: narrower still, also refused`).toBe(false);
        if (ok) {
          const budget = innerNavBudgetPx({ widthPx: w, cellPx: px, icon: true, iconBacked: true, name: 'Name' });
          expect(innerArrowsFit(budget, 30, innerNavMetrics(px)) || innerBarFreePx(w, px) >= 24).toBe(true);
        }
      }
      expect(firstRefused, `${widthPx} px refuses some depth`).toBeGreaterThan(0);
      if (widthPx === 320) expect(firstRefused).toBe(10);
    }
  });

  it('open folder full width on its own row, its height capped by its maximum rows, more pages — at every depth', () => {
    // Three levels open inside a box on a 12-column phone: each is the full width of its parent's cells.
    const deep = own('deep', mediums(20, 'd'));
    const mid = own('mid', [tile('m0'), deep, tile('m1')]);
    const top = own('top', [tile('t0', 'small'), mid, tile('t1')]);
    const root = own('root', [tile('r0'), top, tile('r1')]);
    // Each level shows the page its open folder is on (as the dashboard does).
    const { r } = followOpen(root, 11, opens({ root: 'top', top: 'mid', mid: 'deep' }), CELL, { phone: true, fitRows: 60 });
    noOverlap(r);
    const t = slot(r, 'top');
    expect([t.x, t.w]).toEqual([0, 11]);
    expect(t.y).toBeGreaterThanOrEqual(slot(r, 'r0').y + 4);
    expect(slot(r, 'r1').y).toBeGreaterThanOrEqual(t.y + t.h);
    const m = t.open!.inner.slots.find((s) => s.node.id === 'mid')!;
    expect([m.x, m.w]).toEqual([0, t.open!.innerCols]);
    const d = m.open!.inner.slots.find((s) => s.node.id === 'deep')!;
    expect([d.x, d.w]).toEqual([0, m.open!.innerCols]);
    // Its maximum rows (3 Medium rows by default: 12 cells) cap its height; its 20 items page.
    expect(d.open!.rows).toBeLessThanOrEqual(3 * 4 + NESTED_CHROME_CELLS);
    expect(d.open!.paged?.pageBar).toBe(true);
    expect(d.open!.paged!.pages).toBeGreaterThan(1);
    // Columns are what fits the width, not maxTiles.cols: a 2 x 1 maximum is still the full width.
    const narrow = own('n', mediums(6, 'n'), 'medium');
    narrow.folder.maxTiles = { cols: 2, rows: 1 };
    const p = flowFolder(own('p', [narrow]), 21, opens({ p: 'n' }), CELL, { phone: true });
    const ns = slot(p, 'n');
    expect(ns.w).toBe(21);
    expect(ns.open!.inner.slots.length).toBe(5); // five Mediums across 20 inner cells, one row
    expect(ns.open!.rows).toBe(4 + NESTED_CHROME_CELLS);
    expect(ns.open!.paged!.pages).toBe(2);
  });

  it('Pi Zero: a phone tab of 1000 mixed items (open boxes among them) lays out in < 20 ms', () => {
    const sizes = [2, 3, 4, 6, 8];
    const nodes: unknown[] = Array.from({ length: 1000 }, (_, i) =>
      i % 50 === 7 ? box(`b${i}`, { x: 0, y: i, w: 24, h: 12 }, mediums(3, `b${i}k`)) : placed(`t${i}`, (i * 4) % 48, i, sizes[i % 5]));
    phoneTabFlow(nodes, 12, stored);
    const t = performance.now();
    const r = phoneTabFlow(nodes, 12, stored);
    expect(performance.now() - t).toBeLessThan(20);
    expect(r.slots).toHaveLength(1000);
  });

  it('pagedFolder({ phone }): a box on a phone gives a folder open inside the full width; no editing handles there', () => {
    const sub = own('s', mediums(4, 's'));
    const f = own('f', [tile('a'), sub, tile('b')]);
    const content = { widthPx: 11 * 30, heightPx: 20 * 30 };
    const ph = pagedFolder(f, content, 30, opens({ f: 's' }), 0, undefined, { phone: true, edit: true });
    const s = ph.slots.find((x) => x.node.id === 's')!;
    expect([s.x, s.w]).toEqual([0, 11]);
    // No editing on a phone (unchanged): no maximum handles on a folder open inside.
    expect(s.open!.atMax).toBeUndefined();
    const desk = pagedFolder(f, content, 30, opens({ f: 's' }), 0, undefined, { edit: true });
    expect(desk.slots.find((x) => x.node.id === 's')!.open!.atMax).toBe(true);
  });
});
