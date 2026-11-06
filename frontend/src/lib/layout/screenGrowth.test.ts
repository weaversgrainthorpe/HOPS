// rule 3: between the phone breakpoint and the reference width, an open folder whose stored
// box is too short at THIS cell is drawn taller, and what is below it in its columns moves down.
// Render-only: the stored placements are never changed.
import { describe, it, expect } from 'vitest';
import {
  screenGrowth, clampPlacement, minOpenFolderCells, nodeBox, openFolderContentBox, PAGE_BAR_PX,
  placeholderKey, REFERENCE_CELL_PX, type ContainerMetrics
} from './geometry';
import { openGrowthRows, pagedFolder, type OpenOf } from './inPlace';
import type { FolderNode, Placement } from '../types/layout';

const m = (cell: number): ContainerMetrics => ({ columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: 48 * cell });
const p = (x: number, y: number, w: number, h: number): Placement => ({ x, y, w, h });
const kids = (n: number) => Array.from({ length: n }, (_, i) => ({ kind: 'tile', id: `k${i}`, name: 'k' }));
const folder = (id: string, pl: Placement, n = 12, extra: Record<string, unknown> = {}) => ({
  kind: 'folder', id, name: id, size: 'medium', contentSize: 'medium', display: 'expanded', shape: 'folder-flat',
  placement: pl, content: { children: kids(n) }, ...extra
});
const tile = (id: string, pl: Placement) => ({ kind: 'tile', id, name: id, size: 'medium', placement: pl });

describe('screenGrowth (render-only growth)', () => {
  it('at the reference cell and wider, a folder at its minimum is not grown: nothing moves', () => {
    const min = minOpenFolderCells('medium');
    const list = [folder('f', p(0, 0, 24, min.h)), tile('t', p(0, min.h, 2, 2))];
    for (const cell of [REFERENCE_CELL_PX, 40, 52]) expect(screenGrowth(list, m(cell)).size).toBe(0);
  });

  it('at a 20 px cell, a 48 x 8 folder with a full row grows two rows (3.1\'s one) and the tile below moves down by them', () => {
    const list = [folder('f', p(0, 0, 48, 8)), tile('t', p(8, 8, 4, 4))];
    const g = screenGrowth(list, m(20));
    expect(g.get('f')).toEqual({ placement: p(0, 0, 48, 10), extra: 2, openExtra: 0 });
    expect(g.get('t')).toEqual({ placement: p(8, 10, 4, 4), extra: 0, openExtra: 0 });
    // The stored placements are untouched (render-only).
    expect(list[0].placement).toEqual(p(0, 0, 48, 8));
    expect(list[1].placement).toEqual(p(8, 8, 4, 4));
  });

  it('only items in the columns it covers move; items beside it stay', () => {
    const list = [folder('f', p(0, 0, 24, 8)), tile('beside', p(24, 0, 4, 4)), tile('below', p(0, 8, 4, 4)), tile('far', p(28, 12, 4, 4))];
    const g = screenGrowth(list, m(20));
    expect(g.get('f')!.extra).toBe(2);
    expect(g.get('below')!.placement).toEqual(p(0, 10, 4, 4));
    expect(g.has('beside')).toBe(false);
    expect(g.has('far')).toBe(false);
  });

  it('pushes are transitive: what is below a pushed item moves too, and two growths add up', () => {
    const list = [folder('a', p(0, 0, 48, 8)), folder('b', p(0, 8, 24, 8)), tile('c', p(0, 16, 4, 4)), tile('d', p(40, 16, 4, 4))];
    const g = screenGrowth(list, m(20));
    expect(g.get('b')).toEqual({ placement: p(0, 10, 24, 10), extra: 2, openExtra: 0 });
    expect(g.get('c')!.placement).toEqual(p(0, 20, 4, 4)); // pushed by a (2) and by b's growth (2)
    expect(g.get('d')!.placement).toEqual(p(40, 18, 4, 4)); // only under a
  });

  it('a minimised folder never grows (it keeps its space), and a one-tile Rounded folder fits as stored', () => {
    const list = [folder('min', p(0, 0, 48, 8), 12, { display: 'collapsed' }), folder('r', p(0, 8, 48, 8), 1, { shape: 'rounded' })];
    expect(screenGrowth(list, m(20)).size).toBe(0);
  });

  it('a box too NARROW for one item is not grown (its "too small" note shows instead)', () => {
    expect(screenGrowth([folder('f', p(0, 0, 4, 8))], m(20)).size).toBe(0);
  });

  it('a folder page (flow metrics) and an unmeasured width never grow', () => {
    const list = [folder('f', p(0, 0, 48, 8))];
    expect(screenGrowth(list, { ...m(20), flow: { span: 4, perRow: 4 } }).size).toBe(0);
    expect(screenGrowth(list, m(0)).size).toBe(0);
  });

  it('never makes an overlap that was not stored: random packed layouts at 32, 40 and 50 px cells', () => {
    let seed = 7;
    const rnd = (n: number) => ((seed = (seed * 1103515245 + 12345) % 2 ** 31) % n);
    for (let run = 0; run < 200; run++) {
      // Shelf-pack a random mix of folders (at or above a small minimum) and tiles: no stored overlaps.
      const list: ReturnType<typeof folder | typeof tile>[] = [];
      let x = 0, y = 0, shelf = 0;
      for (let i = 0; i < 12; i++) {
        const isF = rnd(2) === 0;
        const w = isF ? 2 * (3 + rnd(10)) : 4, h = isF ? 2 * (3 + rnd(3)) : 4;
        if (x + w > 48) { x = 0; y += shelf; shelf = 0; }
        list.push(isF ? folder(`n${i}`, p(x, y, w, h), rnd(20)) : tile(`n${i}`, p(x, y, w, h)));
        x += w + 2 * rnd(2);
        shelf = Math.max(shelf, h + 2 * rnd(2));
      }
      for (const cell of [16, 20, 25]) {
        const g = screenGrowth(list, m(cell));
        const drawn = list.map((n) => clampPlacement(g.get(n.id)?.placement ?? n.placement, 48));
        for (let i = 0; i < drawn.length; i++) {
          for (let j = i + 1; j < drawn.length; j++) {
            const a = drawn[i], b = drawn[j];
            const meet = a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
            expect(meet, `run ${run} cell ${cell}: ${list[i].id} / ${list[j].id}`).toBe(false);
          }
        }
        for (const [, v] of g) expect(v.extra).toBeGreaterThanOrEqual(0);
      }
    }
  });

  it('items stored overlapping (z-stacked) are neither above the other: each moves only by what is above it', () => {
    const list = [folder('f', p(0, 0, 48, 8)), tile('a', p(0, 8, 8, 8)), tile('b', p(4, 12, 4, 4), )];
    const g = screenGrowth(list, m(20));
    expect(g.get('a')!.placement.y).toBe(10);
    expect(g.get('b')!.placement.y).toBe(14);
  });
});

// A folder opened inside a folder: the outer box is drawn tall enough for ALL its items, up to about
// one screen; past that its page bar pages them. Render-only, like the narrow-screen growth.
// A folder open in place inside a box, on the page showing, draws the box taller (never pages);
// what is below it in its columns moves down. A box with nothing open inside draws as stored.
describe('screenGrowth with a folder open in place inside a box', () => {
  const t = (id: string, size = 'medium') => ({ kind: 'tile', id, name: id, size });
  const inner = (id: string, n: number) => ({
    kind: 'folder', id, name: id, size: 'medium', itemSizing: 'own', content: { children: Array.from({ length: n }, (_, i) => t(`${id}-${i}`)) }
  });
  /** An own-size box: two tiles, the sub-folder 's' (n items), then `after` tiles. */
  const box = (id: string, pl: Placement, n = 9, after = 2, extra: Record<string, unknown> = {}) => ({
    kind: 'folder', id, name: id, size: 'medium', display: 'expanded', itemSizing: 'own', placement: pl,
    content: { children: [t(`${id}a`), t(`${id}b`), inner(`${id}s`, n), ...Array.from({ length: after }, (_, i) => t(`${id}z${i}`))] },
    ...extra
  }) as unknown as FolderNode;
  const openAll: OpenOf = (f) => (f.content.children.some((c) => c?.kind === 'folder' && c.id === `${f.id}s`) ? `${f.id}s` : null);
  const growWith = (cell: number, openOf: OpenOf, page: (f: FolderNode) => number = () => 0) =>
    (f: FolderNode, pl: Placement) => openGrowthRows(f, pl, m(cell), openOf, page(f));
  const content = (f: FolderNode, pl: Placement, cell: number) => openFolderContentBox(nodeBox(pl, m(cell)), f.shape, f.tabPosition);

  it('opening a folder never pages: the box draws taller on the page showing; boxes below move down', () => {
    const f = box('f', p(0, 0, 24, 12));
    const list = [f, tile('below', p(0, 12, 4, 4)), tile('beside', p(24, 0, 4, 4))];
    const shut = pagedFolder(f, content(f, f.placement!, 30), 30, () => null, 0);
    expect(shut.pages).toBe(1); // everything fits closed: no page bar
    const g = screenGrowth(list, m(30), growWith(30, openAll));
    const fg = g.get('f')!;
    expect(fg.openExtra).toBeGreaterThan(0);
    expect(fg).toEqual({ placement: p(0, 0, 24, 12 + fg.openExtra), extra: fg.openExtra, openExtra: fg.openExtra });
    expect(g.get('below')!.placement).toEqual(p(0, 12 + fg.openExtra, 4, 4));
    expect(g.has('beside')).toBe(false);
    // Still one page (it pages at its stored height), and the open page fits the box as drawn, with nothing to spare.
    const opened = pagedFolder(f, content(f, f.placement!, 30), 30, openAll, 0);
    expect(opened.pages).toBe(1);
    expect(opened.pageBar).toBe(false);
    const need = opened.openRows * 30;
    expect(need).toBeLessThanOrEqual(content(f, fg.placement, 30).heightPx + 0.5);
    expect(need).toBeGreaterThan(content(f, { ...fg.placement, h: fg.placement.h - 1 }, 30).heightPx + 0.5);
  });

  it('a box that pages keeps its page bar; an inner folder opened on page 2 grows the box on page 2 only', () => {
    // Eight tiles, the sub-folder, six more: a 24 x 8 box holds one row of six Medium items a page,
    // so the sub-folder is on page 2.
    const g2 = box('g', p(0, 0, 24, 8), 9, 0);
    g2.content.children = [
      ...Array.from({ length: 8 }, (_, i) => t(`g-pre${i}`)), inner('gs', 9), ...Array.from({ length: 6 }, (_, i) => t(`g-post${i}`))
    ] as FolderNode['content']['children'];
    const cg = content(g2, g2.placement!, 30);
    const pages = pagedFolder(g2, cg, 30, () => null, 0);
    expect(pages.pageBar).toBe(true);
    const sPage = pages.starts.findIndex((st, i) => st <= 8 && 8 < (pages.starts[i + 1] ?? Infinity));
    expect(sPage).toBe(1);
    const onP1 = screenGrowth([g2], m(30), growWith(30, openAll, () => 0));
    const onP2 = screenGrowth([g2], m(30), growWith(30, openAll, () => 1));
    expect(onP1.size).toBe(0); // the open folder is on page 2: page 1 draws as stored
    expect(onP2.get('g')!.openExtra).toBeGreaterThan(0);
    // Opening never pages: the same pages, with the page bar, open or not.
    const open2 = pagedFolder(g2, cg, 30, openAll, 1);
    expect(open2.starts).toEqual(pages.starts);
    expect(open2.pageBar).toBe(true);
    expect(open2.openRows * 30 + PAGE_BAR_PX).toBeLessThanOrEqual(content(g2, onP2.get('g')!.placement, 30).heightPx + 0.5);
  });

  it('nothing open inside (or open on another page): exactly as without, at every width (ruling 2)', () => {
    const list = [box('f', p(0, 0, 24, 12)), tile('below', p(0, 12, 4, 4))];
    for (const cell of [16, 20, 25, 30, 38, 52]) {
      expect(screenGrowth(list, m(cell), growWith(cell, () => null))).toEqual(screenGrowth(list, m(cell)));
    }
  });

  it('an open folder that already fits the box: no growth', () => {
    const list = [box('f', p(0, 0, 48, 24), 2)];
    expect(screenGrowth(list, m(30), growWith(30, openAll)).size).toBe(0);
  });

  it('a minimised box never grows for a folder open inside it, and a folder page (flow) never grows', () => {
    const shut = box('f', p(0, 0, 24, 12), 9, 2, { display: 'collapsed' });
    expect(screenGrowth([shut], m(30), growWith(30, openAll)).size).toBe(0);
    const flow = { ...m(30), flow: { span: 4, perRow: 6 } };
    expect(screenGrowth([box('f', p(0, 0, 24, 12))], flow, growWith(30, openAll)).size).toBe(0);
  });

  it('opening never changes the stored layout (placements untouched)', () => {
    const list = [box('f', p(0, 0, 24, 12)), tile('below', p(0, 12, 4, 4))];
    const before = JSON.stringify(list);
    screenGrowth(list, m(30), growWith(30, openAll));
    expect(JSON.stringify(list)).toBe(before);
  });

  it('a box below one item (nothing open, nothing to say) draws as 3.1 drew it: no open growth, at every size', () => {
    const oneSize = (id: string, pl: Placement) => ({
      kind: 'folder', id, name: id, size: 'medium', contentSize: 'medium', display: 'expanded', placement: pl,
      content: { children: [t(`${id}1`), t(`${id}2`), t(`${id}3`)] }
    });
    for (const [w, h] of [[2, 2], [3, 3], [2, 6], [1, 1], [4, 4], [2, 12]]) {
      const list = [oneSize('f', p(0, 0, w, h)), tile('below', p(0, h, 4, 4))];
      for (const cell of [16, 21.33, 30, 38.67]) {
        const g = screenGrowth(list, m(cell), growWith(cell, () => null));
        expect(g, `${w}x${h} at ${cell}`).toEqual(screenGrowth(list, m(cell)));
        expect(g.get('f')?.openExtra ?? 0, `${w}x${h} at ${cell}`).toBe(0);
      }
    }
    // An own-size box below one cell: no growth either (its "Too small" note replaces its contents).
    const own = box('o', p(0, 0, 1, 1));
    expect(openGrowthRows(own, own.placement!, m(30), () => null, 0)).toBe(0);
  });

  it('a box with notes grows for its strip; the strip as drawn (measured) wins when it is taller than the estimate', () => {
    // A 6-cell-wide own box with a Large tile: drawn smaller, and said in its strip.
    const f = { kind: 'folder', id: 'n', name: 'n', size: 'medium', display: 'expanded', itemSizing: 'own', placement: p(0, 0, 6, 14),
      content: { children: [t('L', 'large')] } } as unknown as FolderNode;
    const est = openGrowthRows(f, f.placement!, m(30), () => null, 0);
    const measured = openGrowthRows(f, f.placement!, m(30), () => null, 0, 400);
    expect(measured).toBeGreaterThan(est);
    // Without anything to say, a measured strip changes nothing (there is none).
    const plain = box('q', p(0, 0, 24, 12));
    expect(openGrowthRows(plain, plain.placement!, m(30), () => null, 0, 400)).toBe(0);
  });

  it('the narrow-screen growth and the open growth add up: it pages at the narrow-grown height', () => {
    // At 16 px a 48 x 8 one-size box with a full row is grown 2 rows (3.1); a folder open in it adds more.
    const f = box('f', p(0, 0, 48, 8), 30, 12, { itemSizing: undefined, contentSize: 'medium' });
    const narrow = screenGrowth([f], m(16)).get('f')?.extra ?? 0;
    const both = screenGrowth([f], m(16), growWith(16, openAll)).get('f')!;
    expect(both.extra).toBe(narrow + both.openExtra);
    expect(both.openExtra).toBe(openGrowthRows(f, { ...f.placement!, h: 8 + narrow }, m(16), openAll, 0));
  });

  it('never makes an overlap that was not stored: random packed layouts with random open folders', () => {
    let seed = 11;
    const rnd = (n: number) => ((seed = (seed * 1103515245 + 12345) % 2 ** 31) % n);
    for (let run = 0; run < 150; run++) {
      const list: unknown[] = [];
      const open = new Set<string>();
      let x = 0, y = 0, shelf = 0;
      for (let i = 0; i < 12; i++) {
        const isF = rnd(2) === 0;
        const w = isF ? 2 * (5 + rnd(8)) : 4, h = isF ? 2 * (4 + rnd(3)) : 4;
        if (x + w > 48) { x = 0; y += shelf; shelf = 0; }
        list.push(isF ? box(`n${i}`, p(x, y, w, h), rnd(30), rnd(8)) : tile(`n${i}`, p(x, y, w, h)));
        if (isF && rnd(2) === 0) open.add(`n${i}`);
        x += w + 2 * rnd(2);
        shelf = Math.max(shelf, h + 2 * rnd(2));
      }
      const openOf: OpenOf = (f) => (open.has(f.id) ? `${f.id}s` : null);
      for (const cell of [16, 20, 25, 38]) {
        const g = screenGrowth(list, m(cell), growWith(cell, openOf));
        const drawn = list.map((n: any) => clampPlacement(g.get(n.id)?.placement ?? n.placement, 48));
        for (let i = 0; i < drawn.length; i++) {
          for (let j = i + 1; j < drawn.length; j++) {
            const a = drawn[i], b = drawn[j];
            const meet = a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
            expect(meet, `run ${run} cell ${cell}: ${(list[i] as any).id} / ${(list[j] as any).id}`).toBe(false);
          }
        }
      }
    }
  });
});

describe('screenGrowth: positioned placeholders (unrenderable nodes)', () => {
  const bad = (id: unknown, pl: unknown) => ({ kind: 'mystery', id, placement: pl });

  it('moves down with everything else, and passes the push on to what is below it', () => {
    const list = [folder('f', p(0, 0, 48, 8)), bad('b', p(0, 8, 4, 4)), tile('t', p(0, 12, 4, 4))];
    const g = screenGrowth(list, m(20));
    expect(g.get('f')!.extra).toBe(2);
    expect(g.get(placeholderKey(1))).toEqual({ placement: p(0, 10, 4, 4), extra: 0, openExtra: 0 });
    expect(g.get('t')!.placement).toEqual(p(0, 14, 4, 4));
  });

  it('never grows, and one with no id or a broken size is still pushed, each on its own', () => {
    const list = [
      folder('f', p(0, 0, 48, 8)), bad(undefined, { x: 6, y: 8, w: 'wide' }), bad(undefined, { x: 18, y: 8 })
    ];
    const g = screenGrowth(list, m(20));
    expect(g.get(placeholderKey(1))).toEqual({ placement: p(6, 10, 1, 1), extra: 0, openExtra: 0 });
    expect(g.get(placeholderKey(2))).toEqual({ placement: p(18, 10, 1, 1), extra: 0, openExtra: 0 });
  });

  it('with no position it stays out of it (it stacks after the grid), and beside the folder nothing moves', () => {
    const list = [folder('f', p(0, 0, 24, 8)), { kind: 'mystery', id: 'x' }, bad('beside', p(24, 0, 4, 4))];
    const g = screenGrowth(list, m(20));
    expect(g.get(placeholderKey(1))).toBeUndefined();
    expect(g.get(placeholderKey(2))).toBeUndefined();
  });

  it('a placeholder sharing a real id keeps both apart', () => {
    const list = [folder('f', p(0, 0, 48, 8)), tile('same', p(0, 8, 4, 4)), bad('same', p(8, 8, 4, 4))];
    const g = screenGrowth(list, m(20));
    expect(g.get('same')!.placement).toEqual(p(0, 10, 4, 4));
    expect(g.get(placeholderKey(2))!.placement).toEqual(p(8, 10, 4, 4));
  });
});
