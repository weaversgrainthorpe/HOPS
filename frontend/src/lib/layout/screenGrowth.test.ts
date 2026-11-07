// rule 3: between the phone breakpoint and the reference width, an open folder whose stored
// box is too short at THIS cell is drawn taller, and what is below it in its columns moves down.
// Render-only: the stored placements are never changed.
import { describe, it, expect } from 'vitest';
import {
  screenGrowth, clampPlacement, folderMinCells, folderPaging, itemsMinCells, minOpenFolderCells, nodeBox, openFolderContentBox, PAGE_BAR_PX,
  placeholderKey, REFERENCE_CELL_PX, type ContainerMetrics
} from './geometry';
import { pagedFolder, type OpenOf } from './inPlace';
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
    expect(g.get('f')).toEqual({ placement: p(0, 0, 48, 10), extra: 2 });
    expect(g.get('t')).toEqual({ placement: p(8, 10, 4, 4), extra: 0 });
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
    expect(g.get('b')).toEqual({ placement: p(0, 10, 24, 10), extra: 2 });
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
describe('a box with a folder open in place inside it is drawn at its saved size (batch D, Ruling D)', () => {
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
  const content = (f: FolderNode, pl: Placement, cell: number) => openFolderContentBox(nodeBox(pl, m(cell)), f.shape, f.tabPosition);

  it('screenGrowth takes nothing about what is open: a box with a folder open inside never grows, and nothing below moves', () => {
    const f = box('f', p(0, 0, 24, 12));
    const list = [f, tile('below', p(0, 12, 4, 4))];
    // Roomy at 30 px (its 3.1 growth is none): drawn as stored, whatever is open inside it.
    expect(screenGrowth(list, m(30)).size).toBe(0);
  });

  it('what opening does not fit, pages: every page of the box (open or not) fits its saved content box', () => {
    for (const [w, h] of [[24, 12], [24, 8], [12, 8], [48, 10], [16, 20]]) {
      const f = box('f', p(0, 0, w, h), 30, 6);
      const c = content(f, f.placement!, 30);
      const first = pagedFolder(f, c, 30, openAll, 0);
      for (let pg = 0; pg < first.pages; pg++) {
        const q = pagedFolder(f, c, 30, openAll, pg);
        const used = q.slots.reduce((r, x) => Math.max(r, x.y + x.h), 0);
        expect(used * 30 + (q.pageBar ? PAGE_BAR_PX : 0), `${w}x${h} page ${pg}`).toBeLessThanOrEqual(c.heightPx + 0.5);
      }
    }
  });

  it('opening never changes the stored layout (placements untouched)', () => {
    const list = [box('f', p(0, 0, 24, 12)), tile('below', p(0, 12, 4, 4))];
    const before = JSON.stringify(list);
    pagedFolder(list[0] as FolderNode, content(list[0] as FolderNode, (list[0] as FolderNode).placement!, 30), 30, openAll, 0);
    screenGrowth(list, m(30));
    expect(JSON.stringify(list)).toBe(before);
  });
});

describe('screenGrowth counts the room the folders inside a box need (ruling F)', () => {
  const t = (id: string) => ({ kind: 'tile', id, name: id, size: 'medium' });
  const sub = { kind: 'folder', id: 's', name: 's', size: 'medium', contentSize: 'medium', content: { children: [t('x')] } };
  const box = (kids: unknown[], shape: string, pl: Placement) =>
    ({ kind: 'folder', id: 'f', name: 'f', size: 'medium', contentSize: 'medium', display: 'expanded', shape, placement: pl, content: { children: kids } }) as unknown as FolderNode;
  it('a box at its minimum holding a folder is drawn taller on a narrow screen, so it holds that folder open with a row (with a page bar)', () => {
    for (const shape of ['folder-flat', 'rounded']) for (const W of [1024, 1280, 1366]) {
      const cell = (W - 64) / 48;
      const f0 = box([t('a'), sub, t('z')], shape, p(0, 0, 0, 0));
      const min = folderMinCells(f0);
      const f = { ...f0, placement: p(0, 0, min.w, min.h) };
      const g = screenGrowth([f], m(cell)).get('f');
      const drawn = g ? g.placement : f.placement!;
      const c = openFolderContentBox(nodeBox(drawn, m(cell)), shape);
      expect(c.heightPx - PAGE_BAR_PX + 0.5, `${shape} ${W}`).toBeGreaterThanOrEqual(itemsMinCells(f).h * cell);
    }
  });
  it('a box holding no folder grows exactly as 3.1 did (the same rule as before)', () => {
    for (const W of [1024, 1280, 1366, 1920]) {
      const cell = (W - 64) / 48;
      const f = box([t('a'), t('b'), t('z')], 'folder-flat', p(0, 0, 6, 8));
      const g = screenGrowth([f], m(cell)).get('f');
      const content = (h: number) => openFolderContentBox(nodeBox({ ...f.placement!, h }, m(cell)), f.shape);
      // 3.1's rule: grown (in steps of 2) only while its page can't show one row.
      let extra = 0;
      while (folderPaging(content(8 + extra), 'medium', cell, 3, 0).tooSmall) extra += 2;
      expect(g?.extra ?? 0, `${W}`).toBe(extra);
    }
  });
});

describe('screenGrowth: positioned placeholders (unrenderable nodes)', () => {
  const bad = (id: unknown, pl: unknown) => ({ kind: 'mystery', id, placement: pl });

  it('moves down with everything else, and passes the push on to what is below it', () => {
    const list = [folder('f', p(0, 0, 48, 8)), bad('b', p(0, 8, 4, 4)), tile('t', p(0, 12, 4, 4))];
    const g = screenGrowth(list, m(20));
    expect(g.get('f')!.extra).toBe(2);
    expect(g.get(placeholderKey(1))).toEqual({ placement: p(0, 10, 4, 4), extra: 0 });
    expect(g.get('t')!.placement).toEqual(p(0, 14, 4, 4));
  });

  it('never grows, and one with no id or a broken size is still pushed, each on its own', () => {
    const list = [
      folder('f', p(0, 0, 48, 8)), bad(undefined, { x: 6, y: 8, w: 'wide' }), bad(undefined, { x: 18, y: 8 })
    ];
    const g = screenGrowth(list, m(20));
    expect(g.get(placeholderKey(1))).toEqual({ placement: p(6, 10, 1, 1), extra: 0 });
    expect(g.get(placeholderKey(2))).toEqual({ placement: p(18, 10, 1, 1), extra: 0 });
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
