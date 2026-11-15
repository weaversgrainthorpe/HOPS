// 3.2: the 48-column grid with five square sizes (Small 2, Small+ 3, Medium 4, Medium+ 6, Large 8).
// Every 3.1 (24-column) layout converts by doubling each position and span, and must then draw at
// exactly the same px. `v31` below is a frozen copy of 3.1's geometry (sizes, nodeBox, folder paging)
// for comparison; it must never be changed to follow the live code. (3.1's render-only growth is gone: a
// folder is drawn at its stored size on every screen, Task 38.)
import { describe, it, expect } from 'vitest';
import cases from '../../../../backend/internal/configdoc/testdata/folder_min_cases.json';
import {
  ITEM_SIZES, LAYOUT_VERSION, MEDIUM_CELLS, MIN_GRID_CELL_PX, REFERENCE_CELL_PX, phoneMetrics, ROOT_COLUMNS,
  SIZE_LABELS, containerMetrics, folderMinCells, folderPaging, gridTrackStyle, minOpenFolderCells, minimisedPlacement, nodeBox, nodeFit,
  openFolderContentBox, sizeSpan, spanFit, type ContainerMetrics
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
  /** 3.1's track CSS (ContainerView): floored columns, rounded rows. */
  const floor2 = (v: number) => Math.floor(v * 100) / 100;
  return { span, metrics, box, inset, paging, floor2 };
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
