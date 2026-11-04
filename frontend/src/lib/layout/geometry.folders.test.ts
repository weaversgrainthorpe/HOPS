// One folder model, consistent tile sizes: the span table, the folder page maths, the
// minimised-folder footprint and the removal of free mode.
import { describe, it, expect } from 'vitest';
import {
  LAYOUT_VERSION, sizeSpan, folderPage, minimisedPlacement, planCanvas, isRenderable, isPlaced,
  containerMetrics, previewChildren, ROOT_COLUMNS, nodeBox, FOLDER_CHROME, openFolderContentBox, folderPaging,
  folderFlowMetrics, PAGE_BAR_PX, phoneTrack, phoneColumnPx, phonePaging, PHONE_TILE_MIN_PX,
  minOpenFolderCells, MIN_GRID_CELL_PX, MIN_HEIGHT_CHROME_CELLS, REFERENCE_CELL_PX, screenGrowth, largestContentSize, folderMinCells, defaultFolderBox, tabSpan,
  NESTED_CHROME, nestedContentBox, nestedPaging, NO_ROOM_NOTE_PX, FOLDER_SHAPES
} from './geometry';
import type { FolderNode, LayoutNode, LayoutTab } from '../types/layout';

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

describe('phone (stacked): folder items are the phone tab tiles, never paged', () => {
  it('the phone tab grid per viewport width (ContainerView .container-stacked): column minimum and gap', () => {
    expect(phoneTrack(390)).toEqual({ minPx: 100, gapPx: 12 });
    expect(phoneTrack(700)).toEqual({ minPx: 120, gapPx: 12 });
    expect(phoneTrack(1000)).toEqual({ minPx: 135, gapPx: 14 });
  });
  it('a phone tab column: as many as fit the canvas, sharing it (auto-fill, 1fr)', () => {
    expect(phoneColumnPx(358, { minPx: 100, gapPx: 12 })).toBeCloseTo((358 - 2 * 12) / 3);
    expect(phoneColumnPx(50, { minPx: 100, gapPx: 12 })).toBe(50);
  });
  it('items are the tab tile\'s column wide and its size\'s height; as many a row as fit the folder', () => {
    const vp = { widthPx: 390, heightPx: 844 };
    const g = phonePaging(358 - FOLDER_CHROME.padXPx, 358, vp, 'medium', 30, 0);
    const col = (358 - 24) / 3;
    expect(g.itemPx).toBeCloseTo(col);
    expect(g.rowPx).toBe(PHONE_TILE_MIN_PX.medium);
    expect(g.gapPx).toBe(12);
    expect(g.perRow).toBe(2); // 340 px < 3 columns + 2 gaps
    expect(g).toMatchObject({ pages: 1, pageBar: false, start: 0, end: 30 }); // all 30 on one page
  });
  it('every item shows on one page whatever the viewport height — Large included, and a tiny viewport', () => {
    for (const vp of [{ widthPx: 390, heightPx: 844 }, { widthPx: 390, heightPx: 100 }]) {
      for (const size of ['small', 'medium', 'large'] as const) {
        const g = phonePaging(340, 358, vp, size, 100, 0);
        expect(g, size).toMatchObject({ pages: 1, pageBar: false, start: 0, end: 100 });
        expect(g.rowsPerPage * g.perRow, size).toBeGreaterThanOrEqual(100);
      }
    }
    // An empty folder still has one (empty) row, never zero.
    expect(phonePaging(340, 358, { widthPx: 390, heightPx: 844 }, 'large', 0, 0).rowsPerPage).toBe(1);
  });
  it('the page is clamped as on a tab', () => {
    const vp = { widthPx: 390, heightPx: 844 };
    const g = phonePaging(340, 358, vp, 'medium', 3, 9);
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
// grid cell (MIN_GRID_CELL_PX). Narrower grids grow it (screenGrowth).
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
  it.each([16, 20, 25])('at %i px cells (narrower than the reference) a minimum box is drawn taller until one item and the page bar fit, in every shape', (cell) => {
    for (const [size, shape] of (['small', 'smallplus', 'medium', 'mediumplus', 'large'] as const).flatMap((z) => FOLDER_SHAPES.map((sh) => [z, sh] as const))) {
      const m = minOpenFolderCells(size);
      const kids = Array.from({ length: 50 }, (_, i) => ({ kind: 'tile', id: `t${i}`, name: 't' }));
      const node = { kind: 'folder', id: 'f', name: 'f', display: 'expanded', size: 'medium', contentSize: size, shape,
        placement: { x: 0, y: 0, w: m.w, h: m.h }, content: { children: kids } };
      const metrics = { columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: 48 * cell };
      const grown = screenGrowth([node], metrics).get('f')?.placement ?? node.placement;
      const content = openFolderContentBox({ widthPx: grown.w * cell, heightPx: grown.h * cell }, shape);
      expect(content.heightPx - PAGE_BAR_PX, `${size} ${shape}`).toBeGreaterThanOrEqual(sizeSpan(size) * cell);
      expect(folderPaging(content, size, cell, 50, 0).tooSmall, `${size} ${shape}`).toBe(false);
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
    expect(folderMinCells(f('a', 'small', [f('b', 'large')]))).toEqual(minOpenFolderCells('large'));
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
    expect(defaultFolderBox(deep)).toEqual({ w: 12, h: 12 });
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
    // At a 16 px cell the same box is too small for the page bar: screenGrowth draws it taller there.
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
  it('phone paging is never flagged (it sizes its own rows)', () => {
    expect(phonePaging(300, 360, { widthPx: 360, heightPx: 700 }, 'large', 10, 0).tooSmall).toBe(false);
  });
});

// A drilled-in sub-folder is a folder inside a folder, one inset box a level.
describe('nested boxes: every drilled level is an inset box inside the last', () => {
  it('each level: an 8 px inset (its padding), a 1 px border, a compact 28 px title bar and the 24 px tab allowance', () => {
    expect(NESTED_CHROME).toEqual({ titlePx: 28, tabPx: 24, padPx: 8, borderPx: 1, padXPx: 18, padYPx: 18 });
  });
  it('the inner box metrics: one inset box per level comes off the outer content box', () => {
    const outer = { widthPx: 702, heightPx: 350 };
    expect(nestedContentBox(outer, 0)).toEqual(outer);
    expect(nestedContentBox(outer, 1)).toEqual({ widthPx: 684, heightPx: 280 });
    expect(nestedContentBox(outer, 2)).toEqual({ widthPx: 666, heightPx: 210 });
    expect(nestedContentBox({ widthPx: 20, heightPx: 40 }, 3)).toEqual({ widthPx: 0, heightPx: 0 });
    expect(nestedContentBox(outer, -1)).toEqual(outer);
  });
  it('per level: the innermost box pages at its own contents size in its own (smaller) box', () => {
    const outer = { widthPx: 702, heightPx: 350 };
    // Level 0 is the folder's own page: 5 x 2 Medium items at 30 px cells.
    expect(nestedPaging(outer, 0, 'medium', 30, 10, 0)).toMatchObject({ perRow: 5, rowsPerPage: 2, perPage: 10, noRoom: false });
    // One level in: 684 x 280 → 5 a row, 2 rows.
    expect(nestedPaging(outer, 1, 'medium', 30, 10, 0)).toMatchObject({ perRow: 5, rowsPerPage: 2, perPage: 10, pageBar: false, noRoom: false });
    // Two levels in: 666 x 210 → 5 a row, 1 row; 7 items → a page bar, page 2 holds the rest.
    expect(nestedPaging(outer, 2, 'medium', 30, 7, 1)).toMatchObject({ perRow: 5, rowsPerPage: 1, perPage: 5, pages: 2, pageBar: true, page: 1, start: 5, end: 7 });
    // Its own contents size: Small in a Large-contents parent.
    expect(nestedPaging(outer, 1, 'small', 30, 1, 0)).toMatchObject({ span: 2, itemPx: 60, perRow: 11, rowsPerPage: 4 });
  });
  it('not enough room: a deep level in a small folder cannot show one item — flagged, never clipped', () => {
    // A 12 x 12 box at 16 px cells: 174 x 134 content.
    const outer = openFolderContentBox({ widthPx: 12 * 16, heightPx: 12 * 16 });
    expect(nestedPaging(outer, 0, 'medium', 16, 1, 0).noRoom).toBe(false);
    expect(nestedPaging(outer, 1, 'medium', 16, 1, 0).noRoom).toBe(false); // 156 x 64: exactly one item
    expect(nestedPaging(outer, 2, 'medium', 16, 1, 0).noRoom).toBe(true); // 138 x 0 < 64
    // An empty level with no room says so too (its "Empty folder" note would have no room either).
    expect(nestedPaging(outer, 2, 'medium', 16, 0, 0).noRoom).toBe(true);
    // Level 0 never says "not enough room": its own backstop is tooSmall (resize it).
    expect(nestedPaging({ widthPx: 10, heightPx: 10 }, 0, 'medium', 16, 1, 0)).toMatchObject({ noRoom: false, tooSmall: true });
    // Room for exactly one item is room.
    expect(nestedPaging({ widthPx: 64 + 18, heightPx: 64 + 70 }, 1, 'medium', 16, 1, 0).noRoom).toBe(false);
  });
});

// A page bar counts; where the note goes.
describe('nested boxes: not enough room counts the page bar, and says where the note fits', () => {
  it('room for one item but not for the page bar it needs is NOT room', () => {
    // Inner content 64 x 64 at 16 px cells: one Medium item fits, but 2 items need a 32 px page bar.
    const g = nestedPaging({ widthPx: 82, heightPx: 134 }, 1, 'medium', 16, 2, 0);
    expect(g.pageBar).toBe(true);
    expect(g.noRoom).toBe(true);
    // One item, no page bar: room.
    expect(nestedPaging({ widthPx: 82, heightPx: 134 }, 1, 'medium', 16, 1, 0).noRoom).toBe(false);
    // Room for the item AND the page bar: room.
    expect(nestedPaging({ widthPx: 82, heightPx: 134 + 32 }, 1, 'medium', 16, 2, 0).noRoom).toBe(false);
  });
  it('the note goes inside the innermost box when its body is at least NO_ROOM_NOTE_PX tall, else on the top body', () => {
    expect(NO_ROOM_NOTE_PX).toBe(24);
    // A level takes 70 px (24 tab allowance + 28 bar + 18 border and padding).
    // Level 1 in 148 px of content: the innermost body is 148 - 70 + 16 = 94 px → inside.
    expect(nestedPaging({ widthPx: 300, heightPx: 148 }, 1, 'large', 16, 1, 0)).toMatchObject({ noRoom: true, noRoomInside: true });
    // Level 2 in 148 px: 148 - 140 + 16 = 24 px → still inside (exactly the note).
    expect(nestedPaging({ widthPx: 300, heightPx: 148 }, 2, 'medium', 16, 1, 0)).toMatchObject({ noRoom: true, noRoomInside: true });
    // Level 3 in 148 px: the inset bars themselves no longer fit → on the top body, always seen.
    expect(nestedPaging({ widthPx: 300, heightPx: 148 }, 3, 'medium', 16, 1, 0)).toMatchObject({ noRoom: true, noRoomInside: false });
    // Room: no note anywhere.
    expect(nestedPaging({ widthPx: 300, heightPx: 300 }, 1, 'medium', 16, 1, 0)).toMatchObject({ noRoom: false, noRoomInside: false });
  });
});
