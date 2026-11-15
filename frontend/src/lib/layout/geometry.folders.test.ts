// One folder model, consistent tile sizes: the span table, the folder page maths, the
// minimised-folder footprint and the removal of free mode.
import { describe, it, expect } from 'vitest';
import {
  LAYOUT_VERSION, sizeSpan, folderPage, minimisedPlacement, planCanvas, isRenderable, isPlaced,
  containerMetrics, previewChildren, ROOT_COLUMNS, nodeBox, FOLDER_CHROME, openFolderContentBox, folderPaging,
  folderFlowMetrics, PAGE_BAR_PX, phoneColumns, phoneMetrics,
  minOpenFolderCells, MIN_GRID_CELL_PX, MIN_HEIGHT_CHROME_CELLS, REFERENCE_CELL_PX, largestContentSize, folderMinCells, defaultFolderBox, tabSpan,
  NESTED_CHROME, NESTED_BAR_MIN_CELLS, FOLDER_SHAPES
} from './geometry';
import type { FolderNode, LayoutNode, LayoutTab } from '../types/layout';
import { pagedFolder } from './inPlace';

const tab: LayoutTab = { id: 't', name: 't', root: { columns: 48, children: [] } };
const tile = (id: string, extra: Record<string, unknown> = {}): LayoutNode =>
  ({ kind: 'tile', id, name: id, url: 'http://x', ...extra }) as unknown as LayoutNode;

describe('the layout version marker', () => {
  it('is 3 (the form the server stores: 48 columns, five sizes)', () => {
    expect(LAYOUT_VERSION).toBe(3);
  });
});

describe('sizeSpan: the one span table (S 2, S+ 3, M 4, M+ 6, L 8 cells each way)', () => {
  it('maps each size to its cells', () => {
    expect(sizeSpan('small')).toBe(2);
    expect(sizeSpan('smallplus')).toBe(3);
    expect(sizeSpan('medium')).toBe(4);
    expect(sizeSpan('mediumplus')).toBe(6);
    expect(sizeSpan('large')).toBe(8);
  });
  it('a missing or unknown size is drawn as Medium (the server refuses one on write)', () => {
    for (const s of [undefined, null, '', 'custom', 3]) expect(sizeSpan(s)).toBe(4);
  });
});

describe('folderPage: how many items one page of an open folder holds', () => {
  it('Medium items (4 x 4 cells) in a 500 x 300 px content box at 25 px cells', () => {
    expect(folderPage({ widthPx: 500, heightPx: 300 }, 'medium', 25)).toEqual({ perRow: 5, rowsPerPage: 3, perPage: 15 });
  });
  it('Small and Large contents', () => {
    expect(folderPage({ widthPx: 500, heightPx: 300 }, 'small', 25)).toEqual({ perRow: 10, rowsPerPage: 6, perPage: 60 });
    expect(folderPage({ widthPx: 500, heightPx: 300 }, 'large', 25)).toEqual({ perRow: 2, rowsPerPage: 1, perPage: 2 });
  });
  it('an exact fit counts despite float error', () => {
    // 200 / (4 * 100/6) is 2.9999999999999996 in floating point.
    expect(folderPage({ widthPx: 200, heightPx: 200 }, 'medium', 100 / 6).perRow).toBe(3);
  });
  it('a box smaller than one item still shows one (never zero, never NaN)', () => {
    expect(folderPage({ widthPx: 10, heightPx: 10 }, 'large', 25)).toEqual({ perRow: 1, rowsPerPage: 1, perPage: 1 });
    for (const bad of [0, -5, NaN, Infinity]) {
      expect(folderPage({ widthPx: 500, heightPx: 300 }, 'medium', bad)).toEqual({ perRow: 1, rowsPerPage: 1, perPage: 1 });
    }
    expect(folderPage({ widthPx: NaN, heightPx: -1 }, 'medium', 25)).toEqual({ perRow: 1, rowsPerPage: 1, perPage: 1 });
  });
  it('a bigger box shows more per page', () => {
    const small = folderPage({ widthPx: 400, heightPx: 200 }, 'medium', 25).perPage;
    const big = folderPage({ widthPx: 800, heightPx: 400 }, 'medium', 25).perPage;
    expect(big).toBeGreaterThan(small);
  });
});

describe('minimisedPlacement: a minimised folder is a tile of its own size in its kept space', () => {
  it('draws at its size at the top-left of the space it keeps', () => {
    expect(minimisedPlacement({ x: 6, y: 8, w: 16, h: 12, z: 2 }, 'large')).toEqual({ x: 6, y: 8, w: 8, h: 8, z: 2 });
    expect(minimisedPlacement({ x: 6, y: 8, w: 16, h: 12 }, 'small')).toEqual({ x: 6, y: 8, w: 2, h: 2 });
    expect(minimisedPlacement({ x: 6, y: 8, w: 16, h: 12 }, 'smallplus')).toEqual({ x: 6, y: 8, w: 3, h: 3 });
    expect(minimisedPlacement({ x: 6, y: 8, w: 16, h: 12 }, undefined)).toEqual({ x: 6, y: 8, w: 4, h: 4 });
  });
  it('is clamped to the kept space when the tile would be bigger', () => {
    expect(minimisedPlacement({ x: 0, y: 0, w: 6, h: 2 }, 'large')).toEqual({ x: 0, y: 0, w: 6, h: 2 });
  });
});

describe('free mode is gone', () => {
  it('planCanvas is grid (48 columns) or stacked, whatever the tab says', () => {
    const legacy = { ...tab, layout: 'free', designWidth: 1280 } as unknown as LayoutTab;
    expect(planCanvas(1200, legacy)).toEqual({ kind: 'grid', cellPx: 1200 / ROOT_COLUMNS });
    expect(planCanvas(500, tab)).toEqual({ kind: 'stacked', widthPx: 500 });
    expect(planCanvas(0, tab)).toEqual({ kind: 'stacked', widthPx: 0 });
  });
  it('container metrics have no mode', () => {
    const m = containerMetrics(tab.root, 1200);
    expect(m).toEqual({ columns: 48, unitPx: 25, rowPx: 25, innerWidthPx: 1200 });
  });
});

describe('folder contents have no placements', () => {
  it('a child without a placement is renderable; only a placed node can sit on a tab', () => {
    expect(isRenderable(tile('a'))).toBe(true);
    expect(isPlaced(tile('a'))).toBe(false);
    expect(isPlaced(tile('a', { placement: { x: 0, y: 0, w: 2, h: 2 } }))).toBe(true);
    expect(isRenderable({ kind: 'folder', id: 'f', content: {} })).toBe(false);
  });
  it('previews are the first four renderable children in their order', () => {
    const f = {
      kind: 'folder', id: 'f', name: 'f', display: 'collapsed', size: 'medium', contentSize: 'medium',
      placement: { x: 0, y: 0, w: 6, h: 4 },
      content: { children: [tile('e'), tile('d'), { bad: 1 }, tile('c'), tile('b'), tile('a')] }
    } as unknown as FolderNode;
    expect(previewChildren(f).map((n) => n.id)).toEqual(['e', 'd', 'c', 'b']);
  });
  it("an open folder's contents flow at its contents size, in the tab's cell", () => {
    const f = {
      kind: 'folder', id: 'f', name: 'f', display: 'expanded', size: 'medium', contentSize: 'medium',
      placement: { x: 0, y: 0, w: 16, h: 12 }, content: { children: [] }
    } as unknown as FolderNode;
    const parent = containerMetrics(tab.root, 1200); // 25 px cells
    const content = openFolderContentBox(nodeBox(f.placement!, parent));
    const g = folderPaging(content, f.contentSize, parent.unitPx, 0, 0);
    expect(folderFlowMetrics(g, parent.unitPx, content.widthPx).unitPx).toBe(25);
    expect(folderFlowMetrics(g, parent.unitPx, content.widthPx).flow).toEqual({ span: 4, perRow: 3 }); // (400 - 18) px / 100 px
    const small = folderPaging(content, 'small', parent.unitPx, 0, 0);
    expect(folderFlowMetrics(small, parent.unitPx, content.widthPx).flow).toEqual({ span: 2, perRow: 7 });
  });
});

// One Folder component pages its contents.
describe('openFolderContentBox: an open folder always has its title bar', () => {
  it('takes the bar, the border and the body padding off its box, whatever its title (Rounded, the default look)', () => {
    expect(FOLDER_CHROME).toEqual({ titlePx: 40, tabPx: 24, padXPx: 18, padYPx: 18 });
    expect(openFolderContentBox({ widthPx: 360, heightPx: 240 })).toEqual({ widthPx: 342, heightPx: 182 });
    expect(openFolderContentBox({ widthPx: 10, heightPx: 10 })).toEqual({ widthPx: 0, heightPx: 0 });
  });
});

describe('folderPaging: one page at a time, a page bar only when there is more than one page', () => {
  // 30 px cells: a Medium item (4 cells) is 120 px. 360 x 240 content: 3 per row, 2 rows = 6 a page.
  const box = { widthPx: 360, heightPx: 240 };
  it('everything fits: one page, no page bar', () => {
    const g = folderPaging(box, 'medium', 30, 6, 0);
    expect(g).toMatchObject({ span: 4, itemPx: 120, perRow: 3, rowsPerPage: 2, perPage: 6, pages: 1, pageBar: false, page: 0, start: 0, end: 6 });
  });
  it('overfull: the page bar takes its height first, then the rest pages', () => {
    const g = folderPaging(box, 'medium', 30, 7, 0);
    // 240 - 32 = 208 → one row of 3 a page.
    expect(g).toMatchObject({ pageBar: true, rowsPerPage: 1, perPage: 3, pages: 3, start: 0, end: 3 });
    expect(PAGE_BAR_PX).toBe(32);
  });
  it('page 2 shows the rest; a remembered page past the end clamps to the last (folder resized / items removed)', () => {
    expect(folderPaging(box, 'medium', 30, 7, 1)).toMatchObject({ page: 1, start: 3, end: 6 });
    expect(folderPaging(box, 'medium', 30, 7, 2)).toMatchObject({ page: 2, start: 6, end: 7 });
    expect(folderPaging(box, 'medium', 30, 7, 9)).toMatchObject({ page: 2, start: 6, end: 7 });
    expect(folderPaging(box, 'medium', 30, 4, 9)).toMatchObject({ page: 0, pages: 1, pageBar: false });
    for (const bad of [-1, NaN, 1.5, Infinity]) expect(folderPaging(box, 'medium', 30, 7, bad).page).toBe(bad === 1.5 ? 1 : 0);
  });
  it('a bigger box shows more per page', () => {
    const small = folderPaging(box, 'medium', 30, 20, 0);
    const big = folderPaging({ widthPx: 720, heightPx: 480 }, 'medium', 30, 20, 0);
    expect(big.perPage).toBeGreaterThan(small.perPage);
  });
  it('the contents size sets the item: Small 2 cells, Large 8', () => {
    expect(folderPaging(box, 'small', 30, 1, 0)).toMatchObject({ span: 2, itemPx: 60, perRow: 6 });
    expect(folderPaging(box, 'large', 30, 1, 0)).toMatchObject({ span: 8, itemPx: 240, perRow: 1 });
  });
  it('an empty folder is one empty page', () => {
    expect(folderPaging(box, 'medium', 30, 0, 3)).toMatchObject({ pages: 1, page: 0, start: 0, end: 0, pageBar: false });
  });
  it('the flow metrics of a page: perRow items of span cells, in the tab cell', () => {
    const g = folderPaging(box, 'medium', 30, 7, 0);
    expect(folderFlowMetrics(g, 30, 360)).toEqual({ columns: 12, unitPx: 30, rowPx: 30, innerWidthPx: 360, flow: { span: 4, perRow: 3 } });
  });
});

describe('phone (stacked): the tab\'s cells, fewer of them; a box full width at its stored height, paged (Task 7)', () => {
  const phoneKids = (n: number) => Array.from({ length: n }, (_, i) => ({ kind: 'tile', id: `k${i}`, name: `k${i}`, url: 'http://x', size: 'medium' }) as unknown as LayoutNode);
  const phoneBox = (n: number, size: 'small' | 'medium' | 'large' = 'medium'): FolderNode =>
    ({ kind: 'folder', id: 'f', name: 'f', display: 'expanded', size: 'medium', contentSize: size, content: { children: phoneKids(n) } }) as FolderNode;
  it('the phone tab grid per canvas width: 12 cells to 480 px, then about 32 px cells (ruling 7)', () => {
    expect(phoneMetrics(358)).toEqual({ columns: 12, unitPx: 358 / 12, rowPx: 358 / 12, innerWidthPx: 358 });
    expect(phoneMetrics(700).columns).toBe(21);
    expect(phoneColumns(1000)).toBe(31);
  });
  it('a phone cell: the canvas shared by its cells (never narrower than a 480 px phone\'s)', () => {
    expect(phoneMetrics(358).unitPx).toBeCloseTo(358 / 12);
    expect(phoneMetrics(50).unitPx).toBeCloseTo(50 / 12);
    for (const w of [481, 600, 700, 767]) expect(phoneMetrics(w).unitPx, `${w}`).toBeGreaterThanOrEqual(32);
  });
  it('items keep their size (a tab tile\'s span of the phone\'s cells); as many a row as fit the box', () => {
    const m = phoneMetrics(358);
    const content = openFolderContentBox(nodeBox({ x: 0, y: 0, w: 12, h: 20 }, m), 'rounded', undefined);
    const g = pagedFolder(phoneBox(30), content, m.unitPx, () => null, 0, undefined, { phone: true }); // the phone path, as Folder.svelte draws it (Task 7 review M3)
    // Two Mediums (4 cells each) across the box's 11 whole cells; each the px of a Medium tab tile.
    expect(g.cols).toBe(8);
    expect(g.slots[0]).toMatchObject({ x: 0, y: 0, w: 4, h: 4 });
    expect(g.slots[1]).toMatchObject({ x: 4, y: 0, w: 4, h: 4 });
  });
  it('a box\'s stored height is its maximum: more items page, by the one paging rule — Large included', () => {
    const m = phoneMetrics(358);
    for (const size of ['small', 'medium', 'large'] as const) {
      const content = openFolderContentBox(nodeBox({ x: 0, y: 0, w: 12, h: 12 }, m), 'rounded', undefined);
      const g = pagedFolder(phoneBox(100, size), content, m.unitPx, () => null, 0, undefined, { phone: true });
      expect(g.pages, size).toBeGreaterThan(1);
      expect(g.pageBar, size).toBe(true);
      expect(g.slots.length, size).toBeGreaterThan(0);
    }
    // An empty box is one empty page, never zero.
    const empty = pagedFolder(phoneBox(0, 'large'), { widthPx: 330, heightPx: 300 }, m.unitPx, () => null, 0, undefined, { phone: true });
    expect(empty).toMatchObject({ pages: 1, pageBar: false });
  });
  it('the page is clamped as on a tab', () => {
    const m = phoneMetrics(358);
    const g = pagedFolder(phoneBox(3), { widthPx: 330, heightPx: 400 }, m.unitPx, () => null, 9, undefined, { phone: true });
    expect(g).toMatchObject({ page: 0, pages: 1, pageBar: false, start: 0, end: 3 });
  });
});

describe('the pop-over / maximise sizing is gone (one component draws every folder)', () => {
  it('has no overlay or folder-interior row-fitting exports', async () => {
    const g = await import('./geometry');
    for (const k of ['overlayMetrics', 'overlayBodyPx', 'OVERLAY_GUTTER_PX', 'OVERLAY_PANEL_CHROME_PX', 'folderInnerMetrics', 'folderChrome']) {
      expect(k in g, k).toBe(false);
    }
  });
});

// The smallest open folder holds its bar, its border and
// padding, one item at its contents size and the page bar — at the desktop reference cell
// (REFERENCE_CELL_PX = 38, a 1920 screen) and every wider one; its width's padding at the narrowest
// grid cell (MIN_GRID_CELL_PX). Narrower grids draw it at its stored size too (Task 38): what does not
// fit pages, and an item that can't be drawn at its size is drawn smaller and named.
describe('minOpenFolderCells: the smallest open folder', () => {
  it('is title + tab allowance + padding + one item + page bar, in whole cells', () => {
    expect(MIN_GRID_CELL_PX).toBe(16);
    expect(REFERENCE_CELL_PX).toBe(38); // (1920 - 64) / 48 = 38.67, floored
    expect(minOpenFolderCells('small')).toEqual({ w: 4, h: 6 });
    expect(minOpenFolderCells('smallplus')).toEqual({ w: 5, h: 7 });
    expect(minOpenFolderCells('medium')).toEqual({ w: 6, h: 8 });
    expect(minOpenFolderCells('mediumplus')).toEqual({ w: 8, h: 10 });
    expect(minOpenFolderCells('large')).toEqual({ w: 10, h: 12 });
  });
  it('the chrome rows (4) hold the bar, tab allowance, padding and page bar with slack at the reference cell and wider', () => {
    const chrome = FOLDER_CHROME.titlePx + FOLDER_CHROME.tabPx + FOLDER_CHROME.padYPx + PAGE_BAR_PX;
    expect(chrome).toBe(114); // exactly 3 reference cells: 3 rows would leave no slack
    for (const cell of [38, 47, 56, 77]) expect(MIN_HEIGHT_CHROME_CELLS * cell, String(cell)).toBeGreaterThan(chrome);
    // 3.1's minima doubled: Small 2 x 3, Medium 3 x 4, Large 5 x 6.
    expect([minOpenFolderCells('small'), minOpenFolderCells('medium'), minOpenFolderCells('large')])
      .toEqual([{ w: 4, h: 6 }, { w: 6, h: 8 }, { w: 10, h: 12 }]);
  });
  // Narrower than the reference cell the box keeps its stored size (Task 38: no render growth), so its fixed
  // px chrome (title, padding, page bar) leaves fewer cells: an item may be drawn smaller, or, in the
  // smallest boxes on the narrowest grids (a Small box at its minimum at 16–20 px cells), not drawn at all.
  // Never silently: every item is drawn on its page or named (scaled / hidden), and the page bar stays.
  it.each([16, 20, 25])('at %i px cells (narrower than the reference) a minimum box is drawn at its stored size: the page bar stays, and every item is drawn or named, in every shape', (cell) => {
    for (const [size, shape] of (['small', 'smallplus', 'medium', 'mediumplus', 'large'] as const).flatMap((z) => FOLDER_SHAPES.map((sh) => [z, sh] as const))) {
      const m = minOpenFolderCells(size);
      const kids = Array.from({ length: 50 }, (_, i) => ({ kind: 'tile', id: `t${i}`, name: 't' }));
      const node = { kind: 'folder', id: 'f', name: 'f', display: 'expanded', size: 'medium', contentSize: size, shape,
        placement: { x: 0, y: 0, w: m.w, h: m.h }, content: { children: kids } } as unknown as FolderNode;
      const content = openFolderContentBox({ widthPx: m.w * cell, heightPx: m.h * cell }, shape);
      const q0 = pagedFolder(node, content, cell, () => null, 0);
      expect(q0.pageBar, `${size} ${shape}: the page bar`).toBe(true);
      const accounted = new Set<string>();
      for (let pg = 0; pg < q0.pages; pg++) {
        const q = pagedFolder(node, content, cell, () => null, pg);
        const named = new Set(q.scaled.map((n) => n.id));
        for (const n of q.hidden) accounted.add(n.id);
        for (const x of q.slots) {
          accounted.add(x.node.id);
          if (x.w < sizeSpan(size)) expect(named.has(x.node.id), `${size} ${shape} p${pg}: ${x.node.id} drawn smaller is named`).toBe(true);
        }
      }
      expect([...accounted].sort(), `${size} ${shape}: every item drawn or named`).toEqual(kids.map((k) => k.id).sort());
      // From 25 px cells (a 1280 px screen) every item is drawn.
      if (cell >= 25) expect(q0.hidden, `${size} ${shape}: nothing hidden at ${cell} px`).toEqual([]);
    }
  });
  it.each([38, 40, 52])('at %i px cells, one item and the page bar fit inside that box, in every shape', (cell) => {
    for (const [size, shape] of (['small', 'smallplus', 'medium', 'mediumplus', 'large'] as const).flatMap((z) => FOLDER_SHAPES.map((sh) => [z, sh] as const))) {
      const m = minOpenFolderCells(size);
      const content = openFolderContentBox({ widthPx: m.w * cell, heightPx: m.h * cell }, shape);
      expect(content.widthPx).toBeGreaterThanOrEqual(sizeSpan(size) * cell);
      expect(content.heightPx - PAGE_BAR_PX).toBeGreaterThanOrEqual(sizeSpan(size) * cell);
      // Overfull: the page bar shows, and the rows shown really fit above it (never a clipped item).
      const g = folderPaging(content, size, cell, 50, 0);
      expect(g.pageBar).toBe(true);
      expect(g.rowsPerPage * g.itemPx).toBeLessThanOrEqual(content.heightPx - PAGE_BAR_PX);
      expect(g.perRow * g.itemPx).toBeLessThanOrEqual(content.widthPx);
    }
  });
});

// the minimum is taken at the LARGEST contents size of the folder and every folder in it
// (a drilled-into sub-folder's page is drawn in the same box, at its own contents size).
describe('the smallest open folder fits its largest contents size', () => {
  const f = (id: string, contentSize: string, children: unknown[] = []) =>
    ({ kind: 'folder', id, name: id, display: 'expanded', size: 'medium', contentSize, content: { children } }) as unknown as FolderNode;
  it('is the largest of the folder and every sub-folder, however deep', () => {
    expect(largestContentSize(f('a', 'small'))).toBe('small');
    expect(largestContentSize(f('a', 'small', [tile('t'), f('b', 'medium', [f('c', 'large')])]))).toBe('large');
    expect(largestContentSize(f('a', 'medium', [f('b', 'small')]))).toBe('medium');
  });
  it('folderMinCells uses it', () => {
    // A sub-folder counts open: its contents size plus one cell of its chrome each way (ruling E), and
    // never narrower than its title bar (NESTED_BAR_MIN_CELLS, batch D2) and the padding.
    const l = minOpenFolderCells('large');
    const pad = l.w - sizeSpan('large');
    expect(folderMinCells(f('a', 'small', [f('b', 'large')]))).toEqual({ w: Math.max(l.w + 1, NESTED_BAR_MIN_CELLS + pad), h: l.h + 1 });
    expect(folderMinCells(f('a', 'small', [f('b', 'small')])).w).toBe(NESTED_BAR_MIN_CELLS + pad);
    expect(folderMinCells(f('a', 'small'))).toEqual(minOpenFolderCells('small'));
  });
});

// An open folder box is never below its minimum. The default open box is its size in
// cells x 3 wide by x 2 high, raised to its minimum (at its largest contents size) where that is bigger.
describe('defaultFolderBox: never below the minimum', () => {
  const f = (size: string, contentSize: string, children: unknown[] = []) =>
    ({ kind: 'folder', id: 'f', name: 'f', display: 'collapsed', size, contentSize, content: { children } }) as unknown as FolderNode;
  it('is max(size x 3 by size x 2, the minimum), each way', () => {
    expect(defaultFolderBox(f('medium', 'medium'))).toEqual({ w: 12, h: 8 }); // 12 x 8, at the 6 x 8 minimum height
    expect(defaultFolderBox(f('small', 'small'))).toEqual({ w: 6, h: 6 }); // 6 x 4, raised to 6 high (4 x 6)
    expect(defaultFolderBox(f('large', 'medium'))).toEqual({ w: 24, h: 16 }); // already above 6 x 8
    expect(defaultFolderBox(f('small', 'large'))).toEqual({ w: 10, h: 12 }); // 6 x 4 is below 10 x 12
  });
  it('takes the largest contents size of any sub-folder, however deep', () => {
    const deep = f('medium', 'small', [tile('t'), f('medium', 'medium', [f('small', 'large')])]);
    // Large two levels in: 10 x 12 and two chrome cells; across, its bar (11) and one chrome cell, and the padding.
    expect(defaultFolderBox(deep)).toEqual({ w: 14, h: 14 });
  });
  it('tabSpan of a folder with no box (it comes from inside a folder) is that default box', () => {
    expect(tabSpan(f('medium', 'large') as unknown as LayoutNode)).toEqual({ w: 12, h: 12 });
    expect(tabSpan(f('small', 'small') as unknown as LayoutNode)).toEqual({ w: 6, h: 6 });
  });
});

// Backstop: a box that cannot show one item (and the page bar it needs) says so,
// never clips silently. Content boxes are in px; cells 16 px; a Medium item (4 cells) is 64 px.
describe('folderPaging.tooSmall: an undersized box is flagged, never clipped silently', () => {
  it('a box at its minimum is not too small at the reference cell, with or without a page bar', () => {
    const min = minOpenFolderCells('medium');
    const c = REFERENCE_CELL_PX;
    const box = openFolderContentBox({ widthPx: min.w * c, heightPx: min.h * c });
    expect(folderPaging(box, 'medium', c, 1, 0).tooSmall).toBe(false);
    expect(folderPaging(box, 'medium', c, 50, 0).tooSmall).toBe(false);
    // At a 16 px cell the same box is too small for the page bar at its items' size (it is still drawn at
    // its stored size: pagedFolder draws them smaller and names them).
    const narrow = openFolderContentBox({ widthPx: min.w * 16, heightPx: min.h * 16 });
    expect(folderPaging(narrow, 'medium', 16, 50, 0).tooSmall).toBe(true);
  });
  it('48 x 8 at a 16 px cell: one row fits, but the page bar a full row needs does not', () => {
    const box = openFolderContentBox({ widthPx: 48 * 16, heightPx: 8 * 16 });
    expect(folderPaging(box, 'medium', 16, 3, 0).tooSmall).toBe(false);
    const g = folderPaging(box, 'medium', 16, 12, 0);
    expect(g.pageBar).toBe(true);
    expect(g.tooSmall).toBe(true);
  });
  it('too narrow or too short for one item is too small', () => {
    expect(folderPaging({ widthPx: 40, heightPx: 200 }, 'medium', 16, 1, 0).tooSmall).toBe(true);
    expect(folderPaging({ widthPx: 200, heightPx: 40 }, 'medium', 16, 1, 0).tooSmall).toBe(true);
  });
  it('an empty folder is never too small (it shows its empty note)', () => {
    expect(folderPaging({ widthPx: 10, heightPx: 10 }, 'medium', 16, 0, 0).tooSmall).toBe(false);
  });
  it('a phone box is never flagged: a Large fits its full width', () => {
    const m = phoneMetrics(358);
    expect(folderPaging(openFolderContentBox(nodeBox({ x: 0, y: 0, w: 12, h: 12 }, m), 'rounded', undefined), 'large', m.unitPx, 10, 0).tooSmall).toBe(false);
  });
});

// A folder open in place inside a folder: a compact head bar, a 1 px border and 8 px padding (no tab).
describe('NESTED_CHROME: a folder open in place', () => {
  it('an 8 px inset (its padding), a 1 px border, a compact 28 px head bar (tabPx is never drawn or counted)', () => {
    expect(NESTED_CHROME).toEqual({ titlePx: 28, tabPx: 24, padPx: 8, borderPx: 1, padXPx: 18, padYPx: 18 });
  });
});
