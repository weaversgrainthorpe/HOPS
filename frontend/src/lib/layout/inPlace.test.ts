import { describe, it, expect } from 'vitest';
import { flowFolder, wantCols, itemSizingOf, itemSpan, pageFolder, pagedFolder, type FlowResult, type Slot } from './inPlace';
import { folderMinCells, folderPaging, screenGrowth, ITEM_SIZES, NESTED_CHROME_CELLS, PAGE_BAR_PX, nodeBox, openFolderContentBox, sizeSpan } from './geometry';
import { MAX_NESTING_DEPTH } from '../editor/bounds';
import type { FolderNode, ItemSize, LayoutNode } from '../types/layout';

const CELL = 20;
const tile = (id: string, size: ItemSize = 'medium'): LayoutNode =>
  ({ kind: 'tile', id, name: id, url: 'http://x', size }) as unknown as LayoutNode;
const folder = (id: string, children: LayoutNode[], o: Omit<Partial<FolderNode>, 'itemSizing'> & { itemSizing?: string } = {}): FolderNode => ({
  kind: 'folder', id, name: id, display: 'expanded', size: 'medium', contentSize: 'medium', content: { children }, ...(o as Partial<FolderNode>)
});
const own = (id: string, children: LayoutNode[], size: ItemSize = 'medium'): FolderNode =>
  folder(id, children, { itemSizing: 'own', size });
const mediums = (n: number, p = 't'): LayoutNode[] => Array.from({ length: n }, (_, i) => tile(`${p}${i}`));
/** openOf from a parent id -> open child id map. */
const opens = (m: Record<string, string>) => (f: FolderNode) => m[f.id] ?? null;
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
/** A parent holding just `f`, open. */
const holding = (f: FolderNode) => folder('p', [f], { itemSizing: 'own' });
const openIn = (f: FolderNode) => opens({ p: f.id });

describe('item sizing', () => {
  it('missing or unknown is one size; own reads each item', () => {
    expect(itemSizingOf(folder('f', []))).toBe('one');
    expect(itemSizingOf(folder('f', [], { itemSizing: 'bogus' }))).toBe('one');
    expect(itemSizingOf(folder('f', [], { itemSizing: 'own' }))).toBe('own');
    const one = folder('f', [], { contentSize: 'small' });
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
    const r = flowFolder(awtrix, 18, opens({ awtrix: 'newf' }), CELL);
    const b = slot(r, 'newf');
    expect(slot(r, 'nodered')).toMatchObject({ x: 0, y: 0, w: 8 });
    expect([b.x, b.y, b.w]).toEqual([8, 0, 10]);
    expect(b.open).toBeDefined();
    expect([slot(r, 'alight').x, slot(r, 'alight').y]).toEqual([0, 8]);
    expect([slot(r, 'mqtt').x, slot(r, 'mqtt').y]).toEqual([4, 8]);
    const after = (s: Slot) => s.y > b.y || (s.y === b.y && s.x > b.x);
    expect(after(slot(r, 'alight'))).toBe(true);
    expect(after(slot(r, 'mqtt'))).toBe(true);
    noOverlap(r);
    expect(r.squeezed).toBe(true); // New folder wants 11 columns; it gets 10
  });

  it('open shape is at least as wide as tall', () => {
    const shape = (n: number) => {
      const f = folder('f', mediums(n));
      const b = slot(flowFolder(holding(f), 48, openIn(f), CELL), 'f').open!;
      const xs = new Set(b.inner.slots.map((s) => s.x)), ys = new Set(b.inner.slots.map((s) => s.y));
      return [xs.size, ys.size];
    };
    expect(shape(5)).toEqual([3, 2]);
    expect(shape(3)).toEqual([3, 1]);
    expect(shape(4)).toEqual([2, 2]);
    const f = folder('f', mediums(5));
    expect(wantCols(f, none, CELL)).toBe(12 + NESTED_CHROME_CELLS); // its items, and its chrome (one cell: ruling E)
  });

  it('a squeezed open folder narrows and sets squeezed', () => {
    const f = folder('f', mediums(5));
    const r = flowFolder(holding(f), 10, openIn(f), CELL);
    const s = slot(r, 'f');
    expect(s.w).toBe(10);
    expect(s.open!.cols).toBe(10);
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
      expect(b.inner.rows, `${px}px`).toBe(8);
      // Its chrome is one cell each way at every cell size (ruling E).
      expect(b.innerCols + NESTED_CHROME_CELLS, `${px}px: width`).toBe(b.cols);
      expect(b.inner.rows + NESTED_CHROME_CELLS, `${px}px: height`).toBe(b.rows);
      expect(s.h).toBe(b.rows);
    }
  });

  it('nested open widens the outer want', () => {
    const deep = folder('deep', [tile('a'), tile('b'), tile('c')], { contentSize: 'large' });
    const mid = folder('mid', [deep]);
    const outer = folder('outer', [mid]);
    const openOf = opens({ p: 'outer', outer: 'mid', mid: 'deep' });
    // Each level wants its own padding around what the level inside wants (tiles keep their size).
    const pad = NESTED_CHROME_CELLS;
    expect(wantCols(deep, openOf, CELL)).toBe(24 + pad);
    expect(wantCols(mid, openOf, CELL)).toBe(24 + 2 * pad);
    expect(wantCols(outer, openOf, CELL)).toBe(24 + 3 * pad);
    const r = flowFolder(holding(outer), 48, openOf, CELL);
    const o = slot(r, 'outer');
    expect(o.w).toBe(24 + 3 * pad);
    const m = slot(o.open!.inner, 'mid');
    expect(m.w).toBe(24 + 2 * pad);
    expect(slot(m.open!.inner, 'deep').w).toBe(24 + pad);
    expect(r.squeezed).toBe(false);
    // Too narrow for the deepest: squeezed comes up from any level.
    expect(flowFolder(holding(outer), 20, openOf, CELL).squeezed).toBe(true);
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
        expect(s.open!.inner.slots[0].w, `${size} ${px}px`).toBe(itemSpan(one, one.content.children[0])); // its size
      }
    }
  });

  it('item wider than cols is clamped to cols, not clipped', () => {
    const r = flowFolder(own('f', [tile('l', 'large'), tile('m', 'medium')]), 6, none, CELL);
    expect(r.slots.map((s) => [s.x, s.y, s.w, s.h])).toEqual([[0, 0, 6, 6], [0, 6, 4, 4]]);
    // An open folder of Large items on 6 columns can't open there: it stays its square (never drawn
    // smaller or clipped), and the result says so (blocked).
    const f = own('f', [tile('a', 'large'), tile('b', 'large')]);
    const o = flowFolder(holding(f), 6, openIn(f), CELL);
    const s = slot(o, 'f');
    expect(s.open).toBeUndefined();
    expect(s.x + s.w).toBeLessThanOrEqual(6);
    expect(o.blocked).toBe(true);
    expect(flowFolder(holding(f), 12, openIn(f), CELL).blocked).toBe(false);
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
    // Desktop puts the same folder beside the Medium tile.
    expect(slot(flowFolder(p, 12, opens({ p: 'f' }), CELL), 'f').x).toBe(4);
  });

  it('nested open levels stay fast (3 and 4 levels x 30 mixed items < 20 ms)', () => {
    /** `levels` folders, each 30 Small/Large items with the next level open at index 5. */
    const chain = (levels: number) => {
      const m: Record<string, string> = { p: 'L0' };
      const mk = (d: number): FolderNode => {
        const kids: LayoutNode[] = Array.from({ length: 30 }, (_, i) => tile(`L${d}t${i}`, i % 2 ? 'large' : 'small'));
        if (d + 1 < levels) { kids.splice(5, 0, mk(d + 1)); m[`L${d}`] = `L${d + 1}`; }
        return own(`L${d}`, kids);
      };
      return { root: holding(mk(0)), openOf: opens(m) };
    };
    for (const levels of [3, 4]) {
      const { root, openOf } = chain(levels);
      for (const cols of [48, 20]) {
        flowFolder(root, cols, openOf, CELL); // warm up
        const t0 = performance.now();
        const r = flowFolder(root, cols, openOf, CELL);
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
    const kids: LayoutNode[] = Array.from({ length: 1000 }, (_, i) => tile(`t${i}`, sizes[i % 5]));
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
    const f = s.node as FolderNode;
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
          const r = flowFolder(services(levels), cols, openOf, cell);
          noOverlap(r);
          if (cols === 35) expect(r.blocked, 'a roomy box opens every level').toBe(false);
          // Every level that opens fits, its tiles at their size; one that can't open whole here is blocked.
          const depth = fitsAtEveryDepth(r, cell, `cols ${cols}`);
          expect(depth === levels || r.blocked, `cols ${cols}: depth ${depth}`).toBe(true);
          if (cols === 35) expect(depth).toBe(levels);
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
      const r = flowFolder(root, 30, opens({ root: 'top', top: 'mid', mid: 'deep' }), cell);
      noOverlap(r);
      expect(fitsAtEveryDepth(r, cell, `cell ${cell}`)).toBe(3);
    }
  });
  it('1000 items with 3 levels open < 20 ms', () => {
    const sizes: ItemSize[] = ['small', 'smallplus', 'medium', 'mediumplus', 'large'];
    const l3 = own('l3', mediums(30, 'c'));
    const l2 = own('l2', [...mediums(10, 'b'), l3, ...mediums(10, 'bb')]);
    const l1 = own('l1', [...mediums(10, 'a'), l2, ...mediums(10, 'aa')]);
    const kids: LayoutNode[] = Array.from({ length: 1000 }, (_, i) => tile(`t${i}`, sizes[i % 5]));
    kids.splice(500, 0, l1);
    const f = own('f', kids);
    const o = opens({ f: 'l1', l1: 'l2', l2: 'l3' });
    for (const cols of [48, 23]) {
      flowFolder(f, cols, o, 25.33); // warm up
      const t0 = performance.now();
      const r = flowFolder(f, cols, o, 25.33);
      const ms = performance.now() - t0;
      expect(r.slots).toHaveLength(1001);
      noOverlap(r);
      expect(fitsAtEveryDepth(r, 25.33, `cols ${cols}`)).toBe(3);
      expect(ms, `cols ${cols}`).toBeLessThan(20);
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
    let inner: FolderNode | null = null;
    for (let d = levels - 1; d >= 0; d--) {
      const kids: LayoutNode[] = Array.from({ length: per }, (_, i) => tile(`L${d}t${i}`, mixed ? sizes[i % 5] : 'medium'));
      if (inner) { kids.splice(Math.floor(per / 2), 0, inner); m[`L${d}`] = inner.id; }
      inner = own(`L${d}`, kids);
    }
    m.p = 'L0';
    return { root: holding(inner!), openOf: opens(m) };
  };
  /** Warm up, then the best of three runs: one layout's cost, not a busy machine's (the budget stays 20 ms). */
  const timed = (root: FolderNode, openOf: (f: FolderNode) => string | null, cols: number, cell: number) => {
    let r = flowFolder(root, cols, openOf, cell); // warm up
    let ms = Infinity;
    for (let i = 0; i < 3; i++) {
      const t0 = performance.now();
      r = flowFolder(root, cols, openOf, cell);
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
        const depth = fitsAtEveryDepth(r, 25.33, `cols ${cols}`);
        // Deep enough, a level is too narrow for its padding and its biggest tile: it stays its square (blocked).
        expect(depth === levels || r.blocked, `cols ${cols}: depth ${depth}`).toBe(true);
        expect(depth, `cols ${cols}`).toBeGreaterThanOrEqual(Math.min(levels, 5));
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
          const r = flowFolder(root, cols, openOf, cell);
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
      const r = flowFolder(root, 200, openOf, cell);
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
          const f = folder('f', mediums(n), { contentSize: size });
          for (const asked of [0, 1, 2, 99, -3]) {
            const g = folderPaging(box, size, CELL, n, asked);
            const what = `${size} ${box.widthPx}x${box.heightPx} n=${n} page ${asked}`;
            // On the box's own cells (3.1's perRow x rowsPerPage items of `size`):
            const span = sizeSpan(size);
            const p = pageFolder(f, g.perRow * span, g.rowsPerPage * span, none, CELL, asked);
            expect(p.pages, what).toBe(g.pages);
            expect(ids(p.slots), what).toEqual(f.content.children.slice(g.start, g.end).map((k) => k.id));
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
  it('everything fits: nothing is scaled; a one-size folder never scales', () => {
    expect(pagedFolder(own('f', [tile('L', 'large')]), { widthPx: 20 * CELL, heightPx: 20 * CELL }, CELL, none, 0).scaled).toEqual([]);
    expect(pagedFolder(folder('f', mediums(3)), { widthPx: 2 * CELL, heightPx: 2 * CELL }, CELL, none, 0).scaled).toEqual([]);
  });
});

describe('pagedFolder: a box is drawn at its saved size; an open folder pages (batch D, Ruling D)', () => {
  // Jonathan's dev case: Services, 28 x 12 at 1920, one size Medium; Google duplicated, then New folder
  // (Mediums), open.
  const cell = 1856 / 48;
  const tabM = { columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: 1856 };
  const box = (kids: LayoutNode[], w: number, h: number, o: Omit<Partial<FolderNode>, 'itemSizing'> & { itemSizing?: string } = {}) => {
    const f = folder('services', kids, { shape: 'rounded', placement: { x: 0, y: 0, w, h }, ...o });
    const content = openFolderContentBox(nodeBox(f.placement!, tabM), f.shape);
    return { f, content, fitRows: Math.floor(content.heightPx / cell + 1e-9) };
  };
  const services = (h: number, n = 3, before = 5) => box([...mediums(before, 'g'), folder('nf', mediums(n, 'n'))], 28, h);
  const openNf = opens({ services: 'nf' });
  /** Every page of the box, in order. */
  const pagesOf = (f: FolderNode, content: { widthPx: number; heightPx: number }, openOf: (f: FolderNode) => string | null, pageOf?: (f: FolderNode) => number) => {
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
  it('when its want (2 x 2 for four items) is too tall for the rows left, a wider block that fits is taken', () => {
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
  it('bigger than a whole page: it takes the whole page (full width, the page\'s rows) and pages its own items', () => {
    const { f, content, fitRows } = box([folder('nf', mediums(40, 'n'))], 28, 12);
    const q = pagedFolder(f, content, cell, openNf, 0);
    expect(q.pages).toBe(1);
    expect(q.pageBar).toBe(false);
    const b = q.slots[0];
    expect([b.x, b.y, b.w, b.h]).toEqual([0, 0, q.cols, fitRows]);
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
    const f = folder('services', [folder('nf', mediums(6, 'n'))], { shape: 'rounded', placement: { x: 0, y: 0, w: 24, h: 7 } });
    const content = openFolderContentBox(nodeBox(f.placement!, { columns: 48, unitPx: c1280, rowPx: c1280, innerWidthPx: 1216 }), f.shape);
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
    expect(ids).toEqual(f.content.children.map((c) => c.id)); // every item once, in order
    for (const q of all) noOverlap(q as unknown as FlowResult);
  });
  it('a box narrower than the open folder\'s biggest item: it takes the page, its too-big item is drawn smaller and named', () => {
    const nf = own('nf', [tile('L', 'large'), tile('m')]);
    const { f, content } = box([nf], 7, 20, { itemSizing: 'own' });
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
      let inner: FolderNode | null = null;
      for (let d = 11; d >= 0; d--) {
        const ks: LayoutNode[] = Array.from({ length: 12 }, (_, i) => tile(`L${d}t${i}`, sizes[i % 5]));
        if (inner) { ks.splice(6, 0, inner as unknown as LayoutNode); m[`L${d}`] = inner.id; }
        inner = own(`L${d}`, ks);
      }
      m.services = 'L0';
      const { f, content } = box([...mediums(5, 'g'), inner as unknown as LayoutNode], 48, rowsTall);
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
  it('flowFolder with no limit keeps the prototype rule: its own place when a block fits there, else the next row from the left', () => {
    const { f } = services(12);
    // Four columns are left beside the five tiles: too narrow for a Medium and its padding (R6).
    expect([slot(flowFolder(f, 24, openNf, cell), 'nf').x, slot(flowFolder(f, 24, openNf, cell), 'nf').y]).toEqual([0, 4]);
    // Eight are left at 28: it opens where its tile was.
    expect([slot(flowFolder(f, 28, openNf, cell), 'nf').x, slot(flowFolder(f, 28, openNf, cell), 'nf').y]).toEqual([20, 0]);
  });
});

describe('a box at its minimum on every common screen holds a folder open inside, whole (ruling F)', () => {
  // The review's R-b case: tiles before, the folder, two after (an open folder brings a page bar).
  it('1024 to 1920, Rounded and Folder flat, 0 / 2 / 6 tiles before: drawn as the screen draws it, nothing smaller, nothing clipped', () => {
    const bad: string[] = [];
    for (const shape of ['folder-flat', 'rounded']) for (const nBefore of [0, 2, 6]) for (const W of [1024, 1280, 1366, 1440, 1536, 1920]) {
      const inner = W - 64, cell = inner / 48;
      const nf = own('nf', [tile('a'), tile('b'), tile('c')]);
      const f0 = folder('box', [...mediums(nBefore, 'g'), nf, tile('z1'), tile('z2')], { itemSizing: 'own', shape });
      const min = folderMinCells(f0);
      const f = { ...f0, placement: { x: 0, y: 0, w: min.w, h: min.h } };
      const m = { columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: inner };
      const g = screenGrowth([f], m).get('box');
      const content = openFolderContentBox(nodeBox(g ? g.placement : f.placement, m), shape);
      const openOf = opens({ box: 'nf' });
      const pages = pagedFolder(f, content, cell, openOf, 0).pages;
      for (let p = 0; p < pages; p++) {
        const q = pagedFolder(f, content, cell, openOf, p);
        if (q.scaled.length) bad.push(`${shape} ${nBefore} ${W} p${p}: drawn smaller ${q.scaled.map((n) => n.id)}`);
        const b = q.slots.find((x) => x.node.id === 'nf');
        if (b) for (const x of b.open!.inner.slots) {
          if (x.y + x.h > b.open!.inner.rows) bad.push(`${shape} ${nBefore} ${W}: ${x.node.id} past its page`);
          if (x.w !== 4) bad.push(`${shape} ${nBefore} ${W}: ${x.node.id} not at its size`);
        }
      }
    }
    expect(bad).toEqual([]);
  });
});

describe('pagedFolder: an open folder is always drawn inside its box (batch D sweep)', () => {
  let cell = 1856 / 48;
  const meds = (n: number, p: string, size: ItemSize = 'medium') => Array.from({ length: n }, (_, i) => tile(`${p}${i}`, size));
  const sub = (id: string, children: LayoutNode[], o: Omit<Partial<FolderNode>, 'itemSizing'> & { itemSizing?: string } = {}) =>
    folder(id, children, o) as unknown as LayoutNode;
  const two = opens({ svc: 'nf', nf: 'deep' });
  const scenarios: Record<string, () => { kids: LayoutNode[]; openOf: (f: FolderNode) => string | null }> = {
    three: () => ({ kids: [...meds(5, 'g'), sub('nf', meds(3, 'n'))], openOf: opens({ svc: 'nf' }) }),
    two: () => ({ kids: [...meds(5, 'g'), sub('nf', [...meds(2, 'n'), sub('deep', meds(6, 'd'))])], openOf: two }),
    large: () => ({
      kids: [...meds(5, 'g'), sub('nf', [...meds(2, 'n'), sub('deep', [tile('L1', 'large'), ...meds(2, 'e')], { itemSizing: 'own' })])],
      openOf: two
    }),
    big: () => ({ kids: [...meds(3, 'g'), sub('nf', meds(12, 'n')), ...meds(4, 'a')], openOf: opens({ svc: 'nf' }) }),
    mixed: () => ({
      kids: [tile('L', 'large'), ...meds(3, 's', 'small'), sub('nf', [...meds(4, 'n'), sub('deep', [tile('X', 'large'), ...meds(5, 'q')], { itemSizing: 'own' })]), tile('M')],
      openOf: two
    }),
    late: () => ({ kids: [...meds(14, 'g'), sub('nf', [...meds(3, 'n'), sub('deep', meds(8, 'd'))]), ...meds(2, 'a')], openOf: two }),
    huge: () => ({ kids: [...meds(2, 'g'), sub('nf', [...meds(30, 'n'), sub('deep', meds(30, 'd'))]), ...meds(3, 'a')], openOf: two })
  };
  /** Every item reached at every depth, over every page at every level (each level's pages walked). */
  function reach(f: FolderNode, content: { widthPx: number; heightPx: number }, openOf: (f: FolderNode) => string | null, bad: string[], tag: string): string[] {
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
          // Tiles keep their size (R6), never named smaller, at every depth.
          if (s.open.inner.scaled?.length) bad.push(`${tag} ${path}: ${s.node.id} names items drawn smaller`);
          for (const x of s.open.inner.slots)
            if (!x.open && x.w !== itemSpan(s.node as FolderNode, x.node)) bad.push(`${tag} ${path}: ${x.node.id} not at its size`);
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
    it(`${name}: every box from 12 x 6 to 48 x 40 at or above its minimum, at 1920 / 1366 / 1280 / 1024, Rounded and Folder flat: every item reached exactly once, nothing clipped, tiles at their size, nothing overlaps; items before the open folder keep their closed places`, () => {
      const bad: string[] = [];
      let checked = 0;
      // The tab cells at 1920, 1366, 1280 and 1024 (canvas = width less 64 px), Rounded and Folder flat
      // (the default, with its tab allowance): the box drawn as this screen draws it (screenGrowth — ruling F).
      for (const W of [1920, 1366, 1280, 1024]) for (const shape of ['rounded', 'folder-flat']) {
      cell = (W - 64) / 48;
      const m = { columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: W - 64 };
      for (let w = 12; w <= 48; w += 4) {
        for (let h = 6; h <= 40; h += W === 1920 ? 2 : 4) {
          const { kids, openOf } = scenarios[name]();
          const f0 = folder('svc', kids, { shape, placement: { x: 0, y: 0, w, h } });
          // At or above its minimum only (ruling E; below it the handles stop, and old data is grown at upgrade).
          const min = folderMinCells(f0);
          if (w < min.w || h < min.h) continue;
          checked++;
          const g = screenGrowth([f0], m).get('svc');
          const f = g ? { ...f0, placement: g.placement } : f0;
          const tag = `${W} ${shape} w${w} h${h}`;
          const content = openFolderContentBox(nodeBox(f.placement!, m), f.shape);
          const ids = reach(f, content, openOf, bad, tag);
          // Each item of every open level is seen exactly once (a closed folder's items are not drawn).
          const want: string[] = [];
          const levels = (c: LayoutNode[], parent: FolderNode) => {
            const open = openOf(parent);
            for (const n of c) { want.push(n.id); if (n.kind === 'folder' && n.id === open) levels((n as FolderNode).content.children, n as FolderNode); }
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
