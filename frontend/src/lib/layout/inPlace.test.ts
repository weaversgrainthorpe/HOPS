import { describe, it, expect } from 'vitest';
import { flowFolder, wantCols, itemSizingOf, itemSpan, pageFolder, pagedFolder, MIN_SHRINK, type FlowResult, type Slot } from './inPlace';
import { folderPaging, ITEM_SIZES, NESTED_CHROME, nodeBox, openFolderContentBox, sizeSpan } from './geometry';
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
    expect(wantCols(f, none, CELL)).toBe(12);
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

  it('shrink never below 75 %; otherwise the block gains a row', () => {
    const f = folder('f', mediums(4));
    // 20 px cells: 8 rows less the header and padding would draw the items at 71 %, so a row is added.
    const small = slot(flowFolder(holding(f), 48, openIn(f), 20), 'f');
    expect(small.open!.inner.rows).toBe(8);
    expect(small.h).toBe(9);
    expect(small.open!.rows).toBe(9);
    expect(small.open!.frac).toBeGreaterThanOrEqual(MIN_SHRINK);
    expect(small.open!.frac).toBeLessThan(1);
    // 100 px cells: the chrome costs under 25 %, so no row is added.
    const big = slot(flowFolder(holding(f), 48, openIn(f), 100), 'f');
    expect(big.h).toBe(8);
    expect(big.open!.frac).toBeGreaterThanOrEqual(MIN_SHRINK);
    // Every open block across a range of cell sizes keeps the rule.
    for (const px of [8, 12, 16, 20, 25, 32, 50]) {
      const s = slot(flowFolder(holding(f), 48, openIn(f), px), 'f');
      expect(s.open!.frac, `${px}px`).toBeGreaterThanOrEqual(MIN_SHRINK);
      expect(s.h).toBe(s.open!.rows);
    }
  });

  it('nested open widens the outer want', () => {
    const deep = folder('deep', [tile('a'), tile('b'), tile('c')], { contentSize: 'large' });
    const mid = folder('mid', [deep]);
    const outer = folder('outer', [mid]);
    const openOf = opens({ p: 'outer', outer: 'mid', mid: 'deep' });
    expect(wantCols(deep, openOf, CELL)).toBe(24);
    expect(wantCols(mid, openOf, CELL)).toBe(24);
    expect(wantCols(outer, openOf, CELL)).toBe(24);
    const r = flowFolder(holding(outer), 48, openOf, CELL);
    const o = slot(r, 'outer');
    expect(o.w).toBe(24);
    const m = slot(o.open!.inner, 'mid');
    expect(m.w).toBe(24);
    expect(slot(m.open!.inner, 'deep').w).toBe(24);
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
      expect(e.open!.frac, `${px}px`).toBeGreaterThanOrEqual(MIN_SHRINK);
      for (const size of ['small', 'medium', 'large'] as ItemSize[]) {
        const one = own('f', [tile('a', size)]);
        const s = slot(flowFolder(holding(one), 48, openIn(one), px), 'f');
        expect(s.open!.inner.slots).toHaveLength(1);
        expect(s.w).toBeGreaterThanOrEqual(s.open!.inner.slots[0].w);
        expect(s.open!.frac, `${size} ${px}px`).toBeGreaterThanOrEqual(MIN_SHRINK);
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
 * Every open level is sized at its own drawn cell: a block on parent cells of `px` draws its items at
 * px x frac, and its chrome (NESTED_CHROME) and items fit it there. Never below MIN_SHRINK of its
 * parent's cell, at any depth, unless the block is squeezed narrower than its chrome allows.
 */
function fitsAtEveryDepth(r: FlowResult, px: number, where: string, depth = 1): number {
  let deepest = depth - 1;
  for (const s of r.slots) {
    if (!s.open) continue;
    const b = s.open;
    const q = px * b.frac;
    const at = `${where} › ${s.node.id} (depth ${depth}, parent cell ${px.toFixed(2)})`;
    expect(b.cols, at).toBe(s.w);
    expect(b.rows, at).toBe(s.h);
    expect(b.frac, `${at}: frac`).toBeGreaterThanOrEqual(MIN_SHRINK - 1e-9);
    expect(b.frac, `${at}: frac`).toBeLessThanOrEqual(1);
    expect(b.cols * q + NESTED_CHROME.padXPx, `${at}: width`).toBeLessThanOrEqual(b.cols * px + 1e-6);
    expect(b.inner.rows * q + NESTED_CHROME.titlePx + NESTED_CHROME.padYPx, `${at}: height`).toBeLessThanOrEqual(b.rows * px + 1e-6);
    noOverlap(b.inner);
    for (const t of b.inner.slots) expect(t.x + t.w, `${at}: ${t.node.id} inside`).toBeLessThanOrEqual(b.cols);
    deepest = Math.max(deepest, fitsAtEveryDepth(b.inner, q, at, depth + 1));
  }
  return deepest;
}

describe('every open level is sized at its own drawn cell (MIN_SHRINK at every depth)', () => {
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
      it(`${levels} levels open at a ${cell} px cell: every level fits its block at >= MIN_SHRINK`, () => {
        for (const cols of [35, 23, 16]) {
          const r = flowFolder(services(levels), cols, openOf, cell);
          noOverlap(r);
          if (cols === 35) expect(r.blocked, 'a roomy box opens every level').toBe(false);
          // Every level that opens fits at >= MIN_SHRINK; one that can't open here is said (blocked).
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
// for a bounded set of cells, so the work is linear in depth x items, never exponential in depth.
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
        // Deep enough, a level is too narrow at its cell for its chrome: it stays its square, and that is said.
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

describe('pagedFolder: an open folder takes a place that fits the box when there is one (batch C)', () => {
  // Jonathan's dev case: Services, 28 x 12 at 1920, one size Medium; Google duplicated four times,
  // then New folder (three Mediums), open. Beside the fifth Google only 4 columns are left: a block
  // there is one item wide and runs far past the box, while one row down, full width, it fits.
  const cell = 1856 / 48;
  const services = (h: number, n = 3) => {
    const nf = folder('nf', mediums(n, 'n'));
    const f = folder('services', [...mediums(5, 'g'), nf], { shape: 'rounded', placement: { x: 0, y: 0, w: 28, h } });
    const content = openFolderContentBox(nodeBox(f.placement!, { columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: 1856 }), f.shape);
    return { f, content };
  };
  const openNf = opens({ services: 'nf' });
  it('the block goes one row down at full width, inside the box; the items before it keep their places', () => {
    const { f, content } = services(12);
    const q = pagedFolder(f, content, cell, openNf, 0);
    const b = q.slots.find((s) => s.node.id === 'nf')!;
    expect(b.open).toBeTruthy();
    expect([b.x, b.y]).toEqual([0, 4]);
    expect(q.openRows * cell).toBeLessThanOrEqual(content.heightPx + 0.5);
    expect(q.slots.filter((s) => !s.open).map((s) => [s.x, s.y])).toEqual([[0, 0], [4, 0], [8, 0], [12, 0], [16, 0]]);
    expect(q.pageBar).toBe(false);
  });
  it('when its want (2 x 2 for four items) is too tall for the rows left, a wider block that fits is taken', () => {
    const { f, content } = services(12, 4);
    const q = pagedFolder(f, content, cell, openNf, 0);
    const b = q.slots.find((s) => s.node.id === 'nf')!;
    expect([b.x, b.y]).toEqual([0, 4]);
    expect(b.w).toBeGreaterThan(8);
    expect(q.openRows * cell).toBeLessThanOrEqual(content.heightPx + 0.5);
  });
  it('with no place inside the box, the block takes the place that needs the fewest rows', () => {
    const { f, content } = services(8);
    const q = pagedFolder(f, content, cell, openNf, 0);
    const b = q.slots.find((s) => s.node.id === 'nf')!;
    expect([b.x, b.y, b.w]).toEqual([0, 4, 12]); // 12 x 5 below (9 rows), not the 4 x 12 tower beside
    expect(q.openRows).toBe(9);
    expect(q.openRows * cell).toBeGreaterThan(content.heightPx);
  });
  it('fallback, fewest rows: a two-level chain needs 13 rows below the tiles, never the 4 x 32 tower beside them', () => {
    for (const h of [8, 10, 12, 14]) {
      const nf = folder('nf', [...mediums(2, 'n'), folder('deep', mediums(6, 'd'))]);
      const f = folder('services', [...mediums(5, 'g'), nf], { shape: 'rounded', placement: { x: 0, y: 0, w: 28, h } });
      const content = openFolderContentBox(nodeBox(f.placement!, { columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: 1856 }), f.shape);
      const q = pagedFolder(f, content, cell, opens({ services: 'nf', nf: 'deep' }), 0);
      const b = q.slots.find((s) => s.node.id === 'nf')!;
      expect([b.x, b.y], `h ${h}`).toEqual([0, 4]);
      expect(q.openRows, `h ${h}`).toBeLessThanOrEqual(13);
    }
  });
  it('a taller box (h 12 to 40) never gives a narrower or squeezed block: three Mediums', () => {
    const want = wantCols(folder('nf', mediums(3, 'n')), none, cell);
    for (let h = 12; h <= 40; h++) {
      const { f, content } = services(h);
      const b = pagedFolder(f, content, cell, openNf, 0).slots.find((s) => s.node.id === 'nf')!;
      expect([b.x, b.y, b.w], `h ${h}`).toEqual([0, 4, want]);
      expect(b.open!.inner.squeezed || b.open!.frac < MIN_SHRINK, `h ${h}`).toBe(false);
    }
  });
  it('a taller box (h 12 to 40) never opens fewer levels: a folder inside with a Large item opens at every height', () => {
    for (let h = 12; h <= 40; h++) {
      const deep = folder('deep', [tile('L1', 'large'), ...mediums(2, 'e')], { itemSizing: 'own' });
      const nf = folder('nf', [...mediums(2, 'n'), deep]);
      const f = folder('services', [...mediums(5, 'g'), nf], { shape: 'rounded', placement: { x: 0, y: 0, w: 28, h } });
      const content = openFolderContentBox(nodeBox(f.placement!, { columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: 1856 }), f.shape);
      const q = pagedFolder(f, content, cell, opens({ services: 'nf', nf: 'deep' }), 0);
      const b = q.slots.find((s) => s.node.id === 'nf')!;
      expect(q.cramped, `h ${h}`).toBe(false);
      expect(b.open!.inner.slots.find((s) => s.node.id === 'deep')!.open, `h ${h}: deep opens`).toBeTruthy();
      expect(b.w, `h ${h}`).toBeGreaterThan(4);
    }
  });
  it('items after a block that moved down flow on from the block\'s place (option B), leaving no hole', () => {
    const nf = folder('nf', mediums(3, 'n'));
    const f = folder('services', [...mediums(5, 'g'), nf, ...mediums(3, 'a')], { shape: 'rounded', placement: { x: 0, y: 0, w: 28, h: 12 } });
    const content = openFolderContentBox(nodeBox(f.placement!, { columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: 1856 }), f.shape);
    const q = pagedFolder(f, content, cell, openNf, 0);
    const at = (id: string) => { const x = q.slots.find((s) => s.node.id === id)!; return [x.x, x.y]; };
    expect(at('nf')).toEqual([0, 4]);
    expect([at('a0'), at('a1'), at('a2')]).toEqual([[12, 4], [16, 4], [20, 4]]);
    expect(q.openRows).toBe(9);
  });
  for (const rowsTall of [100, 200]) {
    it(`Pi Zero: a 12-level chain through pagedFolder in a 48 x ${rowsTall} box is fast (< 20 ms)`, () => {
      const sizes: ItemSize[] = ['small', 'smallplus', 'medium', 'mediumplus', 'large'];
      const m: Record<string, string> = {};
      let inner: FolderNode | null = null;
      for (let d = 11; d >= 0; d--) {
        const ks: LayoutNode[] = Array.from({ length: 12 }, (_, i) => tile(`L${d}t${i}`, sizes[i % 5]));
        if (inner) { ks.splice(6, 0, inner as unknown as LayoutNode); m[`L${d}`] = inner.id; }
        inner = own(`L${d}`, ks);
      }
      m.services = 'L0';
      const f = folder('services', [...mediums(5, 'g'), inner as unknown as LayoutNode], { shape: 'rounded', placement: { x: 0, y: 0, w: 48, h: rowsTall } });
      const content = openFolderContentBox(nodeBox(f.placement!, { columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: 1856 }), f.shape);
      const openOf = opens(m);
      let q = pagedFolder(f, content, cell, openOf, 0); // warm up, then the best of three (the budget stays 20 ms)
      let ms = Infinity;
      for (let i = 0; i < 3; i++) {
        const t0 = performance.now();
        q = pagedFolder(f, content, cell, openOf, 0);
        ms = Math.min(ms, performance.now() - t0);
      }
      expect(ms).toBeLessThan(20);
      expect(q.slots.find((s) => s.node.id === 'L0')!.open).toBeTruthy();
    });
  }
  it('flowFolder with no limit keeps the prototype rule: widest free width at its own place', () => {
    const { f } = services(12);
    const r = flowFolder(f, 24, openNf, cell);
    expect([slot(r, 'nf').x, slot(r, 'nf').y]).toEqual([20, 0]);
  });
});

describe('pagedFolder: more height never gives a worse open block (batch C ruling; the reviewer\'s sweep)', () => {
  const cell = 1856 / 48;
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
    late: () => ({ kids: [...meds(14, 'g'), sub('nf', [...meds(3, 'n'), sub('deep', meds(8, 'd'))]), ...meds(2, 'a')], openOf: two })
  };
  const levels = (sl: Slot): number => {
    let n = 0;
    for (let c: Slot | undefined = sl; c?.open; c = c.open.inner.slots.find((x) => x.open)) n++;
    return n;
  };
  type Pick = { lv: number; sq: boolean; frac: number; h: number; fit: boolean; at: string };
  /** New folder's block in scenario `name` in a w x h box, or null when it is not open on the page. */
  function pick(name: string, w: number, h: number, other: string[] = []): Pick | null {
    const { kids, openOf } = scenarios[name]();
    const f = folder('svc', kids, { shape: 'rounded', placement: { x: 0, y: 0, w, h } });
    const content = openFolderContentBox(nodeBox(f.placement!, { columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: 1856 }), f.shape);
    const q = pagedFolder(f, content, cell, openOf, 0);
    const shut = pagedFolder(f, content, cell, none, 0);
    const bi = kids.findIndex((k) => k.id === 'nf');
    for (let i = 0; i < bi; i++) {
      const a = q.slots.find((s) => s.node.id === kids[i].id), c = shut.slots.find((s) => s.node.id === kids[i].id);
      if (q.page === shut.page && a && c && (a.x !== c.x || a.y !== c.y)) other.push(`w${w} h${h}: ${kids[i].id} moved`);
    }
    for (let i = 0; i < q.slots.length; i++)
      for (let j = i + 1; j < q.slots.length; j++) if (overlaps(q.slots[i], q.slots[j])) other.push(`w${w} h${h}: overlap ${q.slots[i].node.id}/${q.slots[j].node.id}`);
    const b = q.slots.find((s) => s.node.id === 'nf');
    if (!b?.open) return null;
    return {
      lv: levels(b),
      sq: !!b.open.inner.squeezed || b.open.frac < MIN_SHRINK || b.w < wantCols(b.node as FolderNode, openOf, cell),
      frac: b.open.frac, h, fit: b.y + b.h <= Math.floor(content.heightPx / cell + 1e-9), at: `${b.x},${b.y} ${b.w}x${b.h}`
    };
  }
  /**
   * The sweep: per box width, h 6 .. 60, every transition where the block got worse. Worse, in the
   * ruled key order (authoritative): fewer levels open; or squeezed where it was not; or — only between
   * blocks with the same levels and the same squeeze status — a smaller shrink frac. (Unsqueezed beats a
   * larger frac: squeezed at 0.98 to unsqueezed at 0.96 is better, not worse.) Also: once it fits the
   * box it never stops fitting; items before it never move; nothing overlaps.
   * `edge`: a smaller frac exactly where the box first fits a block of the same squeeze status (it was
   * growing for a larger-frac one): the tier order puts "in the box" above "growing" at the same
   * wholeness, so these are listed apart (see the test below), never counted as passing silently.
   */
  function sweep(name: string) {
    const worse: string[] = [], other: string[] = [], edge: string[] = [];
    for (let w = 12; w <= 48; w += 2) {
      let prev: Pick | null = null;
      for (let h = 6; h <= 60; h++) {
        const cur = pick(name, w, h, other);
        if (!cur) { prev = null; continue; }
        if (prev) {
          const say = (why: string) => `w${w} h${prev!.h}->${h}: ${why}: ${prev!.at} (lv ${prev!.lv}, ${prev!.sq ? 'squeezed' : 'whole'}, frac ${prev!.frac.toFixed(3)}${prev!.fit ? '' : ', grows'}) -> ${cur.at} (lv ${cur.lv}, ${cur.sq ? 'squeezed' : 'whole'}, frac ${cur.frac.toFixed(3)}${cur.fit ? '' : ', grows'})`;
          if (prev.fit && !cur.fit) other.push(say('stopped fitting'));
          if (cur.lv < prev.lv || (cur.sq && !prev.sq)) worse.push(say('worse'));
          else if (cur.lv === prev.lv && cur.sq === prev.sq && cur.frac < prev.frac - 1e-9) (!prev.fit && cur.fit ? edge : worse).push(say('smaller frac'));
        }
        prev = cur;
      }
    }
    return { worse, other, edge };
  }
  for (const name of Object.keys(scenarios)) {
    it(`${name}: over h 6 to 60 at box widths 12 to 48, a taller box never gives a worse block (fewer levels; squeezed; a smaller frac at the same squeeze status); items before stay; nothing overlaps`, () => {
      const r = sweep(name);
      expect(r.other).toEqual([]);
      expect(r.worse).toEqual([]);
    });
  }
  // Round 2's tier boundary: 26 cases where one row more let a squeezed block that fitted the box beat
  // the whole block the box grew for. Ruled: a whole place beats everything, so each now keeps it.
  it('the 26 former tier-boundary cases keep a whole block (every level open, unsqueezed) one row taller, wherever one exists', () => {
    const cases: [string, number, number][] = [
      ['three', 30, 9],
      ['three', 32, 9],
      ['large', 34, 14],
      ['large', 36, 14],
      ['large', 38, 14],
      ['large', 40, 14],
      ['large', 42, 10],
      ['large', 44, 10],
      ['big', 26, 13],
      ['big', 28, 13],
      ['big', 38, 9],
      ['big', 40, 9],
      ['big', 42, 9],
      ['big', 44, 9],
      ['big', 46, 9],
      ['big', 48, 9],
      ['mixed', 14, 33],
      ['mixed', 16, 33],
      ['mixed', 30, 18],
      ['mixed', 32, 18],
      ['mixed', 34, 18],
      ['mixed', 36, 18],
      ['mixed', 46, 14],
      ['mixed', 48, 14],
      ['late', 42, 18],
      ['late', 44, 18]
    ];
    expect(cases).toHaveLength(26);
    for (const [name, w, h] of cases) {
      const at = (hh: number) => pick(name, w, hh)!;
      const a = at(h), b = at(h + 1);
      // Two of them (mixed at w14 and w16) have no whole place at either height: squeezed both times,
      // which is the fallback the ruling allows; every other case is whole at both heights.
      const noWhole = name === 'mixed' && (w === 14 || w === 16);
      expect([a.sq, b.sq], `${name} w${w} h${h}->${h + 1}: ${a.at} -> ${b.at}`).toEqual(noWhole ? [true, true] : [false, false]);
      expect(b.lv, `${name} w${w}`).toBeGreaterThanOrEqual(a.lv);
      if (a.fit === b.fit) expect(b.frac, `${name} w${w}`).toBeGreaterThanOrEqual(a.frac - 1e-9);
    }
  });
  // The one place a taller box gives a smaller frac: where the box first fits a block of the same
  // squeeze status that it was growing for before (in the box beats growing, at the same wholeness).
  // Never fewer levels, never squeezed after whole. Listed exactly, so any change is seen.
  const EDGE_CASES: string[] = [
    'big w26 h13->14: smaller frac: 0,4 16x12 (lv 1, whole, frac 0.886, grows) -> 0,4 24x8 (lv 1, whole, frac 0.851)',
    'big w28 h13->14: smaller frac: 0,4 16x12 (lv 1, whole, frac 0.886, grows) -> 0,4 24x8 (lv 1, whole, frac 0.851)',
    'big w38 h9->10: smaller frac: 12,0 16x12 (lv 1, whole, frac 0.886, grows) -> 12,0 24x8 (lv 1, whole, frac 0.851)',
    'big w40 h9->10: smaller frac: 12,0 16x12 (lv 1, whole, frac 0.886, grows) -> 12,0 24x8 (lv 1, whole, frac 0.851)',
    'big w42 h9->10: smaller frac: 12,0 16x12 (lv 1, whole, frac 0.886, grows) -> 12,0 24x8 (lv 1, whole, frac 0.851)',
    'big w44 h9->10: smaller frac: 12,0 16x12 (lv 1, whole, frac 0.886, grows) -> 12,0 24x8 (lv 1, whole, frac 0.851)',
    'big w46 h9->10: smaller frac: 12,0 16x12 (lv 1, whole, frac 0.886, grows) -> 12,0 24x8 (lv 1, whole, frac 0.851)',
    'big w48 h9->10: smaller frac: 12,0 16x12 (lv 1, whole, frac 0.886, grows) -> 12,0 24x8 (lv 1, whole, frac 0.851)',
    'mixed w14 h33->34: smaller frac: 0,8 12x25 (lv 2, squeezed, frac 0.960, grows) -> 4,4 8x28 (lv 2, squeezed, frac 0.941)',
    'mixed w16 h33->34: smaller frac: 0,8 12x25 (lv 2, squeezed, frac 0.960, grows) -> 4,4 8x28 (lv 2, squeezed, frac 0.941)',
  ];
  it('box edge: the exact cases where first fitting the box takes a smaller frac at the same squeeze status', () => {
    const all = Object.keys(scenarios).flatMap((n) => sweep(n).edge.map((x) => `${n} ${x}`));
    expect(all).toEqual(EDGE_CASES);
  });
});
