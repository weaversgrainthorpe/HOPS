// 3.2: the 48-column grid with five square sizes (Small 2, Small+ 3, Medium 4, Medium+ 6, Large 8).
// Every 3.1 (24-column) layout converts by doubling each position and span, and must then draw at
// exactly the same px. `v31` below is a frozen copy of 3.1's geometry (sizes, nodeBox, folder paging,
// render-only growth) for comparison; it must never be changed to follow the live code.
import { describe, it, expect } from 'vitest';
import cases from '../../../../backend/internal/configdoc/testdata/folder_min_cases.json';
import {
  GROWTH_STEP_ROWS, ITEM_SIZES, LAYOUT_VERSION, MEDIUM_CELLS, MIN_GRID_CELL_PX, REFERENCE_CELL_PX, phoneMetrics, ROOT_COLUMNS,
  SIZE_LABELS, containerMetrics, folderMinCells, folderPaging, gridTrackStyle, minOpenFolderCells, minimisedPlacement, nodeBox, nodeFit,
  openFolderContentBox, screenGrowth, sizeSpan, spanFit, type ContainerMetrics
} from './geometry';
import { blankFolder, blankTile } from '$lib/editor/editorActions';
import type { FolderNode, Placement } from '$lib/types/layout';

// ------------------------------------------------------------------ frozen 3.1 (24 columns)
const v31 = (() => {
  const COLS = 24;
  const span = (s: unknown) => (s === 'small' ? 1 : s === 'large' ? 4 : 2);
  const isNum = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v);
  const nonNeg = (v: unknown): number => (isNum(v) && v > 0 ? v : 0);
  const fin = (v: unknown, d: number) => (isNum(v) ? Math.floor(v) : d);
  const clamp = (p: Placement): Placement => {
    const x = Math.min(Math.max(fin(p.x, 0), 0), COLS - 1);
    const w = Math.min(Math.max(fin(p.w, 1), 1), COLS - x);
    return { x, y: Math.max(fin(p.y, 0), 0), w, h: Math.max(fin(p.h, 1), 1) };
  };
  /** 3.1's open-folder content box (shapeInset): 1 px border, 40 px bar, 8 px padding; a tab shape's 24 px tab above. */
  const inset = (b: { widthPx: number; heightPx: number }, shape: unknown = 'rounded') => {
    const tabbed = typeof shape === 'string' && shape !== 'rounded' &&
      ['simple-tab', 'folder-flat', 'folder-paper', 'folder-outline', 'folder-cartoon', 'folder-open'].includes(shape);
    const top = (tabbed ? 24 : 0) + 1 + 40 + 8;
    return { widthPx: nonNeg(nonNeg(b.widthPx) - 18), heightPx: nonNeg(nonNeg(b.heightPx) - top - 9) };
  };
  const metrics = (canvas: number): ContainerMetrics => ({ columns: COLS, unitPx: canvas / COLS, rowPx: canvas / COLS, innerWidthPx: canvas });
  const box = (p: Placement, m: ContainerMetrics) => {
    const c = clamp(p);
    return { leftPx: c.x * m.unitPx, topPx: c.y * m.rowPx, widthPx: c.w * m.unitPx, heightPx: c.h * m.rowPx };
  };
  const page = (b: { widthPx: number; heightPx: number }, size: unknown, cell: number) => {
    const item = span(size) * cell;
    const fit = (px: number) => (item > 0 && px > 0 ? Math.max(1, Math.floor(px / item + 1e-9)) : 1);
    const perRow = fit(b.widthPx), rowsPerPage = fit(b.heightPx);
    return { perRow, rowsPerPage, perPage: perRow * rowsPerPage };
  };
  const paging = (content: { widthPx: number; heightPx: number }, size: unknown, cell: number, count: number) => {
    let f = page(content, size, cell);
    const bar = count > f.perPage;
    if (bar) f = page({ widthPx: content.widthPx, heightPx: content.heightPx - 32 }, size, cell);
    const itemPx = span(size) * cell;
    const tooSmall = count > 0 && (nonNeg(content.widthPx) + 0.5 < itemPx || nonNeg(content.heightPx) - (bar ? 32 : 0) + 0.5 < itemPx);
    return { ...f, pages: Math.max(1, Math.ceil(count / f.perPage)), pageBar: bar, tooSmall };
  };
  type K = { kind: string; id: string; display?: string; contentSize?: string; shape?: string; placement: Placement; content?: { children: unknown[] } };
  const growth = (kids: K[], m: ContainerMetrics) => {
    const out = new Map<string, { placement: Placement; extra: number }>();
    const nodes = kids.map((k) => {
      const p = clamp(k.placement);
      let extra = 0;
      if (k.kind === 'folder' && k.display !== 'collapsed') {
        const count = k.content?.children.length ?? 0;
        const content = (h: number) => inset(box({ ...p, h }, m), k.shape);
        const short = (h: number) => paging(content(h), k.contentSize, m.unitPx, count).tooSmall;
        const narrow = content(p.h).widthPx + 0.5 < span(k.contentSize) * m.unitPx;
        while (!narrow && extra < 24 && short(p.h + extra)) extra++;
      }
      return { id: k.id, p, extra, delta: 0 };
    });
    nodes.sort((a, b) => a.p.y - b.p.y || a.p.x - b.p.x);
    for (let i = 0; i < nodes.length; i++) {
      const b = nodes[i];
      for (let j = 0; j < i; j++) {
        const a = nodes[j];
        if (a.p.x < b.p.x + b.p.w && b.p.x < a.p.x + a.p.w && a.p.y + a.p.h <= b.p.y) b.delta = Math.max(b.delta, a.delta + a.extra);
      }
      if (b.delta > 0 || b.extra > 0) out.set(b.id, { placement: { ...b.p, y: b.p.y + b.delta, h: b.p.h + b.extra }, extra: b.extra });
    }
    return out;
  };
  /** 3.1's track CSS (ContainerView): floored columns, rounded rows. */
  const floor2 = (v: number) => Math.floor(v * 100) / 100;
  return { span, metrics, box, inset, paging, growth, floor2 };
})();

const double = (p: Placement): Placement => ({ x: 2 * p.x, y: 2 * p.y, w: 2 * p.w, h: 2 * p.h });
const m48 = (canvas: number) => containerMetrics({ columns: 48, children: [] }, canvas);
const p = (x: number, y: number, w: number, h: number): Placement => ({ x, y, w, h });

let seed = 11;
const rnd = (n: number) => ((seed = (seed * 1103515245 + 12345) % 2 ** 31) % n);

describe('layout version 3: 48 columns and five square sizes', () => {
  it('the grid is 48 columns at layout version 3; Medium spans 4', () => {
    expect(ROOT_COLUMNS).toBe(48);
    expect(LAYOUT_VERSION).toBe(3);
    expect(MEDIUM_CELLS).toBe(4);
    expect(REFERENCE_CELL_PX).toBe(38);
    expect(MIN_GRID_CELL_PX).toBe(16);
  });
  it('sizeSpan has five sizes', () => {
    expect(ITEM_SIZES).toEqual(['small', 'smallplus', 'medium', 'mediumplus', 'large']);
    expect(ITEM_SIZES.map(sizeSpan)).toEqual([2, 3, 4, 6, 8]);
    expect(sizeSpan('huge')).toBe(4);
    expect(sizeSpan(undefined)).toBe(4);
    expect(SIZE_LABELS).toEqual({ small: 'Small', smallplus: 'Small+', medium: 'Medium', mediumplus: 'Medium+', large: 'Large' });
    // A phone keeps the sizes too (Task 7): the same spans of its 12 cells — a Medium a third of it.
    expect(nodeBox(p(0, 0, 4, 4), phoneMetrics(358)).widthPx).toBeCloseTo(358 / 3, 9);
    expect(nodeBox(p(0, 0, 8, 8), phoneMetrics(358)).widthPx).toBeCloseTo((2 * 358) / 3, 9);
  });
  it('a Medium tile at 1280 is the same px as in 3.1', () => {
    expect(nodeBox(p(0, 0, 4, 4), m48(1280)).widthPx).toBeCloseTo(1280 / 12, 9);
    expect(nodeBox(p(0, 0, 4, 4), m48(1280))).toEqual(v31.box(p(0, 0, 2, 2), v31.metrics(1280)));
  });
  it('doubled placements draw at the same px', () => {
    for (const canvas of [1856, 1280, 1024]) {
      for (let i = 0; i < 20; i++) {
        const w = 1 + rnd(12), h = 1 + rnd(12);
        const pl = p(rnd(24 - w + 1), rnd(30), w, h);
        expect(nodeBox(double(pl), m48(canvas)), `${canvas} ${JSON.stringify(pl)}`).toEqual(v31.box(pl, v31.metrics(canvas)));
      }
    }
  });
  it('folder paging is identical after doubling', () => {
    for (const canvas of [1856, 1280, 1024]) {
      for (const size of ['small', 'medium', 'large']) {
        for (let i = 0; i < 20; i++) {
          const pl = p(0, 0, 3 + rnd(22), 3 + rnd(10));
          const count = rnd(40);
          const old = v31.paging(v31.inset(v31.box(pl, v31.metrics(canvas)), 'folder-flat'), size, canvas / 24, count);
          const neu = folderPaging(openFolderContentBox(nodeBox(double(pl), m48(canvas)), 'folder-flat'), size, canvas / 48, count, 0);
          expect({ perRow: neu.perRow, rowsPerPage: neu.rowsPerPage, pages: neu.pages, pageBar: neu.pageBar, tooSmall: neu.tooSmall })
            .toEqual({ perRow: old.perRow, rowsPerPage: old.rowsPerPage, pages: old.pages, pageBar: old.pageBar, tooSmall: old.tooSmall });
        }
      }
    }
  });
  it('screenGrowth after doubling grows exactly twice the rows', () => {
    expect(GROWTH_STEP_ROWS).toBe(2);
    const kids = (n: number) => Array.from({ length: n }, (_, i) => ({ kind: 'tile', id: `k${i}`, name: 'k' }));
    const folder = (id: string, pl: Placement, n = 12, extra: Record<string, unknown> = {}) => ({
      kind: 'folder', id, name: id, size: 'medium', contentSize: 'medium', display: 'expanded', shape: 'folder-flat',
      placement: pl, content: { children: kids(n) }, ...extra
    });
    const tile = (id: string, pl: Placement) => ({ kind: 'tile', id, name: id, size: 'medium', placement: pl });
    // The screenGrowth.test.ts cases (3.1 coordinates), plus random shelf-packed layouts.
    const layouts: ReturnType<typeof folder | typeof tile>[][] = [
      [folder('f', p(0, 0, 24, 4)), tile('t', p(4, 4, 2, 2))],
      [folder('f', p(0, 0, 12, 4)), tile('beside', p(12, 0, 2, 2)), tile('below', p(0, 4, 2, 2)), tile('far', p(14, 6, 2, 2))],
      [folder('a', p(0, 0, 24, 4)), folder('b', p(0, 4, 12, 4)), tile('c', p(0, 8, 2, 2)), tile('d', p(20, 8, 2, 2))],
      [folder('min', p(0, 0, 24, 4), 12, { display: 'collapsed' }), folder('r', p(0, 4, 24, 4), 1, { shape: 'rounded' })],
      [folder('f', p(0, 0, 2, 4))],
      [folder('f', p(0, 0, 24, 4)), tile('a', p(0, 4, 4, 4)), tile('b', p(2, 6, 2, 2))],
      [folder('s', p(0, 0, 3, 3), 30, { contentSize: 'small' }), folder('l', p(3, 0, 6, 6), 5, { contentSize: 'large' })]
    ];
    for (let run = 0; run < 60; run++) {
      const list: ReturnType<typeof folder | typeof tile>[] = [];
      let x = 0, y = 0, shelf = 0;
      for (let i = 0; i < 12; i++) {
        const isF = rnd(2) === 0;
        const w = isF ? 3 + rnd(10) : 2, h = isF ? 3 + rnd(3) : 2;
        if (x + w > 24) { x = 0; y += shelf; shelf = 0; }
        list.push(isF ? folder(`n${i}`, p(x, y, w, h), rnd(20), { contentSize: ['small', 'medium', 'large'][rnd(3)] }) : tile(`n${i}`, p(x, y, w, h)));
        x += w + rnd(2);
        shelf = Math.max(shelf, h + rnd(2));
      }
      layouts.push(list);
    }
    let grew = 0;
    for (const list of layouts) {
      for (const canvas of [833, 1024, 1280]) {
        const old = v31.growth(list as never, v31.metrics(canvas));
        const neu = screenGrowth(list.map((n) => ({ ...n, placement: double(n.placement) })), m48(canvas));
        const want = new Map([...old].map(([id, g]) => [id, { placement: double(g.placement), extra: 2 * g.extra }]));
        expect(neu, String(canvas)).toEqual(want);
        grew += [...old.values()].filter((g) => g.extra > 0).length;
      }
    }
    expect(grew).toBeGreaterThan(0); // the cases do exercise growth
  });
  it('Small is compact, Small+ fills at 1920', () => {
    expect(spanFit(2, 38.67)).toBe('compact');
    expect(spanFit(3, 38.67)).toBe('fill');
    const m = m48(1856);
    expect(nodeFit(p(0, 0, 2, 2), m)).toBe('compact');
    expect(nodeFit(p(0, 0, 3, 3), m)).toBe('fill');
  });
  it('the min table matches folder_min_cases.json', () => {
    for (const c of cases.minOpen) expect(minOpenFolderCells(c.contentSize), String(c.contentSize)).toEqual(c.want);
    for (const c of cases.folders) expect(folderMinCells(c.folder as unknown as FolderNode), c.name).toEqual(c.min);
  });
});

describe('gridTrackStyle: 48 tracks drawn exactly where 3.1 drew 24', () => {
  // Task 1's spike (tests/prerelease/upgrade/track-spike.spec.ts): each 3.1 track split into two whole
  // 1/64 px halves that sum to it. Here: the "old" track gridTrackStyle derives from unitPx = canvas/48 is
  // exactly floor2(canvas/24), so the split halves always sum to 3.1's track.
  const parse = (s: string) => {
    const cols = /grid-template-columns:repeat\(24, ([\d.]+)px ([\d.]+)px\);/.exec(s);
    const rows = /grid-auto-rows:([\d.]+)px ([\d.]+)px;/.exec(s);
    return { a: Number(cols?.[1]), b: Number(cols?.[2]), ra: Number(rows?.[1]), rb: Number(rows?.[2]) };
  };
  it('at every width of the spike sweep (833..2560) the halves sum to 3.1\'s tracks and are whole 1/64 px', () => {
    for (let vw = 833; vw <= 2560; vw += 1) {
      const canvas = vw - 64;
      const unit = canvas / 48;
      const t = parse(gridTrackStyle(48, unit));
      const old = v31.floor2(canvas / 24);
      const oldRow = Math.round((canvas / 24) * 100) / 100;
      const q = Math.floor(old * 64 + 1e-6), qr = Math.floor(oldRow * 64 + 1e-6);
      expect(t.a * 64, `${vw}`).toBe(Math.ceil(q / 2));
      expect(t.b * 64, `${vw}`).toBe(Math.floor(q / 2));
      expect(t.ra * 64, `${vw}`).toBe(Math.ceil(qr / 2));
      expect(t.rb * 64, `${vw}`).toBe(Math.floor(qr / 2));
      expect(Math.abs(t.a + t.b - old)).toBeLessThan(1 / 64);
    }
  });
  it('the example at 1920: 1856 / 24 = 77.33', () => {
    expect(gridTrackStyle(48, 1856 / 48)).toBe('grid-template-columns:repeat(24, 38.671875px 38.65625px);grid-auto-rows:38.671875px 38.65625px;');
  });
  it('an odd column count (a malformed stored root) keeps plain floored tracks', () => {
    expect(gridTrackStyle(5, 100.123)).toBe('grid-template-columns:repeat(5, 100.12px);grid-auto-rows:100.12px;');
  });
  it('an unmeasured width draws zero tracks, never NaN', () => {
    expect(gridTrackStyle(48, 0)).not.toContain('NaN');
  });
});

describe('new items at 48 columns', () => {
  it('a new tile is Medium and has no placement until it is put somewhere', () => {
    expect(blankTile().size).toBe('medium');
    expect('placement' in blankTile()).toBe(false);
  });
  it('a new folder is Medium with Medium contents and the default open box 12 x 8 (3.1\'s 6 x 4 doubled), Flat', () => {
    expect(blankFolder()).toMatchObject({ size: 'medium', contentSize: 'medium', placement: { x: 0, y: 0, w: 12, h: 8 }, shape: 'folder-flat' });
  });
  it('a minimised folder is a tile of its own size at its top-left, never larger than its footprint', () => {
    expect(minimisedPlacement({ x: 8, y: 12, w: 16, h: 12 }, 'medium')).toEqual({ x: 8, y: 12, w: 4, h: 4 });
    expect(minimisedPlacement({ x: 8, y: 12, w: 16, h: 12 }, 'mediumplus')).toEqual({ x: 8, y: 12, w: 6, h: 6 });
    expect(minimisedPlacement({ x: 46, y: 6, w: 2, h: 2 }, 'medium')).toEqual({ x: 46, y: 6, w: 2, h: 2 });
  });
});
