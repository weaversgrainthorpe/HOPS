import type {
  Container, FolderNode, FolderShape, ItemSize, LayoutNode, LayoutTab, PlacedNode, Placement, TabPosition
} from '../types/layout';

/**
 * A tab's grid: 48 columns. Every tab is a grid tab (free layout is removed).
 * Tiles on a tab are exactly square at their size's span: Small 2 x 2 cells, Small+ 3 x 3,
 * Medium 4 x 4, Medium+ 6 x 6, Large 8 x 8 (sizeSpan). 3.1's 24-column layouts convert by doubling
 * every position and span, and draw at the same px (gridTrackStyle, screenGrowth's step).
 */
export const ROOT_COLUMNS = 48;
/**
 * The stored layout format this build reads and writes. Every placement-carrying write
 * sends it; the server refuses a mismatch (409). Bumped whenever the stored layout format changes.
 * 2: the open-folder minimum counts the tab allowance.
 * 3: 48 columns and five sizes; every 2 position and span doubled (configdoc.LayoutVersion).
 */
export const LAYOUT_VERSION = 3;
/** Cells a Medium item spans each way. */
export const MEDIUM_CELLS = 4;
export const PHONE_BREAKPOINT_PX = 768;

/** The item sizes, smallest first (the size slider's order). Twin of configdoc.ItemSizes. */
export const ITEM_SIZES: readonly ItemSize[] = ['small', 'smallplus', 'medium', 'mediumplus', 'large'];
/** Each size's name as the UI shows it. */
export const SIZE_LABELS: Record<ItemSize, string> = {
  small: 'Small', smallplus: 'Small+', medium: 'Medium', mediumplus: 'Medium+', large: 'Large'
};

/** Cells each way per size: Small 2, Small+ 3, Medium 4, Medium+ 6, Large 8. Twin of configdoc's sizeSpans. */
const SPAN: Record<ItemSize, number> = { small: 2, smallplus: 3, medium: MEDIUM_CELLS, mediumplus: 6, large: 2 * MEDIUM_CELLS };

/**
 * A size as the client draws it: anything but one of ITEM_SIZES is drawn as Medium. Never a
 * conversion of stored data: the server refuses an unknown size (400), and only the v2→v3
 * migration maps one to Medium, with a visible notice.
 */
export function sizeOf(size: unknown): ItemSize {
  return typeof size === 'string' && (ITEM_SIZES as readonly string[]).includes(size) ? (size as ItemSize) : 'medium';
}

/** THE span table: the cells an item of `size` spans each way (2, 3, 4, 6, 8; unknown drawn as Medium). */
export function sizeSpan(size: unknown): number {
  return SPAN[sizeOf(size)];
}

/**
 * How many items one page of an open folder holds: its content box (px) filled row by row with
 * items of `contentSize`, each sizeSpan(contentSize) tab cells (`cellPx`) square. At least one per
 * row and one row, so a box too small for one item (or an unmeasurable one) still shows one.
 */
export function folderPage(
  box: { widthPx: number; heightPx: number }, contentSize: unknown, cellPx: number
): { perRow: number; rowsPerPage: number; perPage: number } {
  const item = sizeSpan(contentSize) * cellPx;
  const fit = (px: number) => (isNum(item) && item > 0 && isNum(px) && px > 0 ? Math.max(1, Math.floor(px / item + 1e-9)) : 1);
  const perRow = fit(box.widthPx);
  const rowsPerPage = fit(box.heightPx);
  return { perRow, rowsPerPage, perPage: perRow * rowsPerPage };
}

/** True when c is an object whose placement has finite numeric x and y (it has a position). */
export function hasPosition(c: unknown): boolean {
  return hasPos(c);
}

function hasPos(c: unknown): boolean {
  if (!c || typeof c !== 'object') return false;
  const p = (c as { placement?: unknown }).placement as Record<string, unknown> | undefined;
  return !!p && typeof p === 'object' && isNum(p.x) && isNum(p.y);
}

/**
 * Stable sort by placement.y, then placement.x, then original index. Does not mutate.
 * Never throws: anything that is not an object with finite numeric placement x/y
 * sorts AFTER the valid children, in original array order. (Tab level only: folder contents
 * are already in order.)
 */
export function readingOrder<T extends { placement?: Placement }>(children: T[]): T[] {
  const valid: { c: T; i: number }[] = [];
  const bad: T[] = [];
  children.forEach((c, i) => (hasPos(c) ? valid.push({ c, i }) : bad.push(c)));
  valid.sort((a, b) => {
    const ap = a.c.placement as Placement, bp = b.c.placement as Placement;
    return ap.y - bp.y || ap.x - bp.x || a.i - b.i;
  });
  return [...valid.map((e) => e.c), ...bad];
}

function fin(v: unknown, dflt: number): number {
  return typeof v === 'number' && Number.isFinite(v) ? Math.floor(v) : dflt;
}

export function clampPlacement(p: Placement, columns: number): Placement {
  const cols = resolveColumns(columns, ROOT_COLUMNS);
  const x = Math.min(Math.max(fin(p?.x, 0), 0), cols - 1);
  const w = Math.min(Math.max(fin(p?.w, 1), 1), cols - x);
  const out: Placement = { x, y: Math.max(fin(p?.y, 0), 0), w, h: Math.max(fin(p?.h, 1), 1) };
  if (typeof p?.z === 'number' && Number.isFinite(p.z)) out.z = Math.min(1000, Math.max(-1000, Math.trunc(p.z)));
  return out;
}

/** How many items' icons a closed folder shows: 9 for its 3 × 3 preview (minimisedIcon 'contents9'), else 4 (2 × 2). */
export function previewCount(folder: Pick<FolderNode, 'minimisedIcon'>): number {
  return folder.minimisedIcon === 'contents9' ? 9 : 4;
}

/** First previewCount renderable children, in their order; non-renderable ones are skipped. */
export function previewChildren(folder: FolderNode): LayoutNode[] {
  const kids = Array.isArray(folder.content?.children) ? folder.content.children : [];
  return kids.filter(isRenderable).slice(0, previewCount(folder));
}

/**
 * THE columns rule: floor a finite value; if that is not >= 1, use `fallback` (itself floored;
 * 1 if it is no good either).
 */
export function resolveColumns(raw: unknown, fallback: number): number {
  const c = isNum(raw) ? Math.floor(raw) : NaN;
  if (c >= 1) return c;
  const f = isNum(fallback) ? Math.floor(fallback) : NaN;
  return f >= 1 ? f : 1;
}

/** A tab root's column count (48; a bad value falls back to ROOT_COLUMNS). */
export function containerColumns(container: Container | undefined): number {
  return resolveColumns(container?.columns, ROOT_COLUMNS);
}

/**
 * A tile box narrower or shorter than this is marked compact. A Medium 4 x 4 tile at the
 * usual cell is above it; only a note tile drops its body when compact.
 */
export const COMPACT_TILE_PX = 110;
export type TileFit = 'fill' | 'compact';

/** How a tile in the layout renderer fits its box of wPx × hPx: always fills it; compact when small. */
export function tileFit(wPx: number, hPx: number): TileFit {
  const m = Math.min(wPx, hPx);
  return isNum(m) && m < COMPACT_TILE_PX ? 'compact' : 'fill';
}

/**
 * How an item `span` cells square fits at `cellPx` per cell: a Small item (SPAN.small cells) is always
 * compact, so it is clearly smaller than the sizes above it at any width; otherwise tileFit on its box.
 * The same rule on a tab and in a folder (consistent sizes).
 */
export function spanFit(span: number, cellPx: number): TileFit {
  if (span <= SPAN.small) return 'compact';
  return tileFit(span * cellPx, span * cellPx);
}

/** How a tile placed at `p` on a tab fits (spanFit on its span; Small and smaller are compact). */
export function nodeFit(p: Placement, m: ContainerMetrics): TileFit {
  const c = clampPlacement(p, m.columns);
  if (c.w <= SPAN.small && c.h <= SPAN.small) return 'compact';
  const b = nodeBox(p, m);
  return tileFit(b.widthPx, b.heightPx);
}

/**
 * A stacked (phone) plan carries the canvas width and the viewport (window) size: an open folder there
 * is the canvas wide, its items are the phone tab's tiles, and a page fits the viewport.
 */
export type CanvasPlan =
  | { kind: 'grid'; cellPx: number }
  | { kind: 'stacked'; widthPx?: number; viewportWidthPx?: number; viewportHeightPx?: number };

/** A tab's canvas: its 48-column grid at this width, or stacked on a phone / unmeasured width. */
export function planCanvas(widthPx: number, tab: LayoutTab, viewport?: { widthPx: number; heightPx: number }): CanvasPlan {
  if (!isNum(widthPx) || widthPx < PHONE_BREAKPOINT_PX) {
    const plan: CanvasPlan = { kind: 'stacked', widthPx: nonNeg(widthPx) };
    if (viewport) {
      plan.viewportWidthPx = nonNeg(viewport.widthPx);
      plan.viewportHeightPx = nonNeg(viewport.heightPx);
    }
    return plan;
  }
  return { kind: 'grid', cellPx: widthPx / containerColumns(tab.root) };
}

// ---------------------------------------------------------------------------
// One geometry source. The renderer (and the editor's hit-testing and resize
// handles) take every size from the functions below; nothing else derives a
// column width, row height, folder chrome or box.
// ---------------------------------------------------------------------------

export interface NodeBox { leftPx: number; topPx: number; widthPx: number; heightPx: number }

export interface ContainerMetrics {
  columns: number;
  /** Width in px of one column (one tab cell). */
  unitPx: number;
  /** Height in px of one row. */
  rowPx: number;
  /** Width in px of the container's content box. */
  innerWidthPx: number;
  /**
   * A folder's content: no placements; items flow in order, each `span` cells square
   * (its contents size), `perRow` to a row. Absent for a tab root.
   */
  flow?: { span: number; perRow: number; phone?: { colPx: number; gapPx: number } };
}

const nonNeg = (v: unknown): number => (isNum(v) && v > 0 ? v : 0);

/** A tab root's metrics: square cells unless `opts.rowPx` is given. */
export function containerMetrics(container: Container, boxWidthPx: number, opts: { rowPx?: number } = {}): ContainerMetrics {
  const columns = containerColumns(container);
  const innerWidthPx = nonNeg(boxWidthPx);
  const unitPx = innerWidthPx / columns;
  const rowPx = opts.rowPx !== undefined ? nonNeg(opts.rowPx) : unitPx;
  return { columns, unitPx, rowPx, innerWidthPx };
}

/**
 * A tab grid's CSS tracks (grid-template-columns and grid-auto-rows) for `columns` columns of `unitPx`
 * (rows `rowPx`, square by default). With an even column count each PAIR of columns is drawn as 3.1's one
 * 24-column track — floor(2 x unit, 0.01 px) wide (rows: rounded) — split into two halves that are each a
 * whole 1/64 px (Chromium's layout unit) and sum to it exactly. So a doubled 3.1 layout draws
 * pixel-identically to 3.1 (tests/prerelease/upgrade/track-spike.spec.ts). 2 x unitPx is exactly
 * canvas / 24 (halving a double is exact), so the pair is exactly 3.1's track. An odd count (a malformed
 * stored root) keeps plain floored tracks.
 */
export function gridTrackStyle(columns: number, unitPx: number, rowPx: number = unitPx): string {
  const cols = resolveColumns(columns, ROOT_COLUMNS);
  const u = nonNeg(unitPx), r = nonNeg(rowPx);
  const floor2 = (v: number) => Math.floor(v * 100) / 100;
  const round2 = (v: number) => Math.round(v * 100) / 100;
  if (cols % 2 !== 0) return `grid-template-columns:repeat(${cols}, ${floor2(u)}px);grid-auto-rows:${round2(r)}px;`;
  // Keep the +1e-6: a track like 77.33 is 4949.1199… x 64 in floating point, which must count as 4949.
  const pair = (px: number) => {
    const q = Math.floor(px * 64 + 1e-6);
    return `${Math.ceil(q / 2) / 64}px ${Math.floor(q / 2) / 64}px`;
  };
  return `grid-template-columns:repeat(${cols / 2}, ${pair(floor2(2 * u))});grid-auto-rows:${pair(round2(2 * r))};`;
}

/** A node's box on a tab, after clampPlacement (so fractional x/y/w/h are floored). */
export function nodeBox(p: Placement, m: ContainerMetrics): NodeBox {
  const c = clampPlacement(p, m.columns);
  return { leftPx: c.x * m.unitPx, topPx: c.y * m.rowPx, widthPx: c.w * m.unitPx, heightPx: c.h * m.rowPx };
}

/**
 * The cell under a point, given in px from the container's content-box origin. Clamped to the
 * columns and to x, y >= 0.
 */
export function pointToCell(m: ContainerMetrics, dxPx: number, dyPx: number): { x: number; y: number } {
  if (!(m.unitPx > 0) || !(m.rowPx > 0)) return { x: 0, y: 0 };
  const x = Math.floor((isNum(dxPx) ? dxPx : 0) / m.unitPx);
  const y = Math.floor((isNum(dyPx) ? dyPx : 0) / m.rowPx);
  return { x: Math.min(Math.max(x, 0), Math.max(0, m.columns - 1)), y: Math.max(y, 0) };
}

/**
 * An open folder's own chrome (Folder.svelte's CSS, global border-box): a 1px border, a 40px bar
 * (titled or not, it holds the minimise control and the breadcrumb; on a tab shape it is
 * the body's controls row, the name being on the tab) and 8px body padding. `tabPx` is the
 * tab-height allowance: ONE constant for every shape, Rounded too, so the minimum has no
 * shape parameter. Twin of configdoc.FolderTitlePx / FolderTabPx / FolderPadPx.
 */
const FOLDER_BORDER_PX = 1;
const FOLDER_PAD_PX = 8;
export const FOLDER_CHROME = {
  titlePx: 40, tabPx: 24, padXPx: 2 * FOLDER_PAD_PX + 2 * FOLDER_BORDER_PX, padYPx: 2 * FOLDER_PAD_PX + 2 * FOLDER_BORDER_PX
} as const;
/**
 * The page bar (« ‹ 1 2 3 › »), shown only when a folder has more than one page. FOLDER_CHROME,
 * PAGE_BAR_PX and MIN_GRID_CELL_PX have a Go twin (configdoc/layout.go: FolderTitlePx, FolderPadPx,
 * PageBarPx, MinGridCellPx); the shared table backend/internal/configdoc/testdata/folder_min_cases.json
 * is run by both suites.
 */
export const PAGE_BAR_PX = 32;
/**
 * The narrowest a tab's grid cell gets: below PHONE_BREAKPOINT_PX the tab stacks (planCanvas), so a
 * grid cell is never under PHONE_BREAKPOINT_PX / ROOT_COLUMNS = 16 px.
 */
export const MIN_GRID_CELL_PX = PHONE_BREAKPOINT_PX / ROOT_COLUMNS;
/**
 * rule 1: the desktop cell the minimum is counted at. A 1920 px screen's tab canvas is 1856 px
 * (the page's 32 px gutters), so 1856 / 48 = 38.67, floored. Twin of configdoc.ReferenceCellPx.
 */
export const REFERENCE_CELL_PX = 38;
/**
 * The rows an open folder's minimum keeps for its bar, the tab allowance, border, padding and the page
 * bar (114 px): 3.1's two rows doubled. 114 px is exactly 3 reference cells, which would leave no
 * slack; 4 rows (152 px at the reference) still show one row of items on a 1280 px screen as 3.1's
 * minimum did, and every converted 3.1 minimum box is exactly at the new one.
 * Twin of configdoc.minHeightChromeCells.
 */
export const MIN_HEIGHT_CHROME_CELLS = 4;
/**
 * The smallest open folder on a tab, in whole cells: ONE item at its contents size plus, in height,
 * MIN_HEIGHT_CHROME_CELLS for its bar, the tab allowance, border, padding and page bar; in width, the
 * padding at the narrowest grid cell (MIN_GRID_CELL_PX), so one item never clips there: Small 4×6,
 * Small+ 5×7, Medium 6×8, Medium+ 8×10, Large 10×12. On a narrower grid a box at its minimum may be too
 * short; it is then drawn taller there (screenGrowth), never clipped or squashed.
 * Twin of configdoc.FolderMinCells.
 */
export function minOpenFolderCells(contentSize: unknown): { w: number; h: number } {
  const span = sizeSpan(contentSize);
  return {
    w: span + Math.ceil(FOLDER_CHROME.padXPx / MIN_GRID_CELL_PX),
    h: span + MIN_HEIGHT_CHROME_CELLS
  };
}
/**
 * The largest item one level of `folder` shows (its page holds at least one of it): a one-size folder
 * (itemSizing missing or 'one') its contents size; an own-size folder its largest item's own size, or
 * its contents size when it is empty. Twin of configdoc.levelItemSize.
 */
export function levelItemSize(f: FolderNode): ItemSize {
  const kids = Array.isArray(f.content?.children) ? f.content.children : [];
  if (f.itemSizing !== 'own' || kids.length === 0) return sizeOf(f.contentSize);
  let best: ItemSize = 'small';
  for (const k of kids) {
    const s = sizeOf((k as { size?: unknown } | null)?.size);
    if (sizeSpan(s) > sizeSpan(best)) best = s;
  }
  return best;
}

/**
 * The largest item size any level of `folder` shows (levelItemSize), over it and every folder inside
 * it, however deep. A drilled-into sub-folder's page is drawn in the same open box at ITS item sizes,
 * so the box must fit one of the largest. (A one-size folder's tiles do not count; an own-size
 * folder's do.)
 */
export function largestContentSize(folder: FolderNode): ItemSize {
  let best = levelItemSize(folder);
  const walk = (f: FolderNode) => {
    for (const k of Array.isArray(f.content?.children) ? f.content.children : []) {
      if (!k || (k as { kind?: unknown }).kind !== 'folder') continue;
      const sub = k as FolderNode;
      const s = levelItemSize(sub);
      if (sizeSpan(s) > sizeSpan(best)) best = s;
      walk(sub);
    }
  };
  walk(folder);
  return best;
}

/** The smallest open box of `folder` on a tab: minOpenFolderCells at its largest contents size. */
export function folderMinCells(folder: FolderNode): { w: number; h: number } {
  return minOpenFolderCells(largestContentSize(folder));
}

/**
 * The content box inside an open folder's box: shapeInset's size. With no shape it is Rounded's (the
 * bar, border and padding taken off), which is what the renderer draws until it draws shapes.
 */
export function openFolderContentBox(
  box: { widthPx: number; heightPx: number }, shape: unknown = 'rounded', tabPosition?: unknown
): { widthPx: number; heightPx: number } {
  const r = shapeInset(shape, tabPosition, box);
  return { widthPx: r.widthPx, heightPx: r.heightPx };
}

// ---------------------------------------------------------------- folder shapes

/** The folder looks, in spec order. Twin of configdoc.FolderShapes. */
export const FOLDER_SHAPES: readonly FolderShape[] = [
  'rounded', 'simple-tab', 'folder-flat', 'folder-paper', 'folder-outline', 'folder-cartoon', 'folder-open'
];
/** Where a tab shape's tab can sit. Twin of configdoc.FolderTabPositions. */
export const TAB_POSITIONS: readonly TabPosition[] = ['left', 'centre', 'right'];
/** The look of a folder made in HOPS — new, merge, Discovery promote. Twin of configdoc.ShapeCreated. */
export const SHAPE_CREATED: FolderShape = 'folder-flat';

export function isFolderShape(v: unknown): v is FolderShape {
  return typeof v === 'string' && (FOLDER_SHAPES as readonly string[]).includes(v);
}
export function isTabPosition(v: unknown): v is TabPosition {
  return typeof v === 'string' && (TAB_POSITIONS as readonly string[]).includes(v);
}
/**
 * The shape a folder is drawn as: its own, or Rounded when missing or unknown. Never a conversion of
 * stored data: the server refuses an unknown shape, and the renderer shows a note in edit mode for one.
 */
export function shapeOf(v: unknown): FolderShape {
  return isFolderShape(v) ? v : 'rounded';
}
/** A tab's position: its own, or left when missing or unknown. */
export function tabPositionOf(v: unknown): TabPosition {
  return isTabPosition(v) ? v : 'left';
}
/** Every shape but Rounded draws a tab above its body (the name sits on it). */
export function hasTab(shape: unknown): boolean {
  return shapeOf(shape) !== 'rounded';
}

/**
 * Open flap (folder-open): how far in the flap's top edge tilts, each side. The tilt lives in the body
 * padding (<= 8 px), so tiles sit in the flap's upright area, never skewed, and the one
 * minimum still holds.
 */
export const FLAP_TILT_PX = 8;
/** A tab's width: an untitled tab is TAB_MIN_PX; a name grows it up to TAB_MAX_PX (then ellipsised). */
export const TAB_MIN_PX = 48;
export const TAB_MAX_PX = 240;
/** A tab never takes more than this share of the box's width, so it reads as a tab. */
export const TAB_MAX_SHARE = 0.6;
/** A left or right tab sits this far in from the box's side (it starts past the body's corner). */
export const TAB_EDGE_PX = 8;

export interface InsetRect { leftPx: number; topPx: number; widthPx: number; heightPx: number }

/**
 * THE rectangular content area of a folder drawn as `shape` in `box` (px from the box's top-left), the
 * same open, nested or in the dialog preview:
 *  - Rounded: the plain look — 1 px border, the 40 px title bar, 8 px padding. The tab allowance it does
 *    not draw is spare room at the bottom (the minimum counts it for every shape).
 *  - Tab shapes: the tab (FOLDER_CHROME.tabPx) above the body; in the body the border, the controls
 *    row (the minimise control and edit handle at its top-right) and padding.
 *  - Open flap: as the tab shapes, inset by at least the flap's tilt each side (its upright area).
 * The tab position moves only the tab. An unknown shape insets as Rounded (it draws Rounded).
 */
export function shapeInset(shape: unknown, _tabPosition: unknown, box: { widthPx: number; heightPx: number }): InsetRect {
  const s = shapeOf(shape);
  const border = FOLDER_BORDER_PX;
  const pad = FOLDER_PAD_PX;
  const tab = s === 'rounded' ? 0 : FOLDER_CHROME.tabPx;
  const side = border + (s === 'folder-open' ? Math.max(pad, FLAP_TILT_PX) : pad);
  const top = tab + border + FOLDER_CHROME.titlePx + pad;
  return {
    leftPx: side,
    topPx: top,
    widthPx: nonNeg(nonNeg(box.widthPx) - 2 * side),
    heightPx: nonNeg(nonNeg(box.heightPx) - top - border - pad)
  };
}

/**
 * Where a tab shape draws its tab in `box` (px from the box's top-left), or null for Rounded (and an
 * unknown shape, which draws Rounded). It is the tab allowance high, at the top. `wantPx` is the width
 * its name asks for (measured by the component; missing = an untitled tab): at least TAB_MIN_PX, at
 * most TAB_MAX_PX and TAB_MAX_SHARE of the box, and never wider than fits between the edges.
 * Left / right sit TAB_EDGE_PX in from that side; centre is centred.
 */
export function folderTabRect(
  shape: unknown, tabPosition: unknown, box: { widthPx: number; heightPx: number }, wantPx?: number
): InsetRect | null {
  if (!hasTab(shape)) return null;
  const w = nonNeg(box.widthPx);
  const room = nonNeg(w - 2 * TAB_EDGE_PX);
  const max = Math.min(TAB_MAX_PX, TAB_MAX_SHARE * w, room);
  const min = Math.min(TAB_MIN_PX, max);
  const width = Math.min(max, Math.max(min, isNum(wantPx) ? wantPx : 0));
  const pos = tabPositionOf(tabPosition);
  const leftPx = pos === 'left' ? Math.min(TAB_EDGE_PX, w - width) : pos === 'right' ? Math.max(0, w - width - TAB_EDGE_PX) : (w - width) / 2;
  return { leftPx, topPx: 0, widthPx: width, heightPx: FOLDER_CHROME.tabPx };
}

/**
 * A drilled-in sub-folder's inset box (a folder inside a folder, one box a level). Folder.svelte's
 * .nested-box CSS: the tab allowance above it (a nested level draws its shape's tab there),
 * a 1px border, a compact 28px title bar (its name and minimise), 8px body padding. It fills
 * the body of the level above it.
 */
export const NESTED_CHROME = {
  titlePx: 28, tabPx: FOLDER_CHROME.tabPx, padPx: 8, borderPx: 1, padXPx: 2 * 8 + 2 * 1, padYPx: 2 * 8 + 2 * 1
} as const;
/** The height one nested level takes off the level above: its tab allowance, bar, border and padding. */
export const NESTED_LEVEL_Y_PX = NESTED_CHROME.tabPx + NESTED_CHROME.titlePx + NESTED_CHROME.padYPx;

/** The content box `levels` inset boxes in from an open folder's own content box (level 0 = its own). */
export function nestedContentBox(content: { widthPx: number; heightPx: number }, levels: number): { widthPx: number; heightPx: number } {
  const n = isNum(levels) && levels > 0 ? Math.floor(levels) : 0;
  if (n === 0) return { widthPx: content.widthPx, heightPx: content.heightPx };
  return {
    widthPx: nonNeg(content.widthPx - n * NESTED_CHROME.padXPx),
    heightPx: nonNeg(content.heightPx - n * NESTED_LEVEL_Y_PX)
  };
}

/** The "Not enough room" note's height: it goes inside the innermost box only when its body is this tall. */
export const NO_ROOM_NOTE_PX = 24;

/**
 * The page of the innermost box, `levels` deep inside an open folder whose content box is `content`
 * (folderPaging in nestedContentBox). `noRoom`: a drilled level whose box cannot show its page — not
 * even one item at its contents size, or not the page bar its items need (tooSmall) — so Folder.svelte
 * says "Not enough room" and draws no clipped items. An empty level only needs the height of its
 * "Empty folder" line (the width rule still applies). `noRoomInside`: the innermost box's body is tall
 * enough to hold that note; otherwise (the inset bars themselves run out of room) the note goes on the
 * folder's own body, where it is always seen. Opening a sub-folder never resizes the saved box: outside
 * edit mode the box is drawn taller instead (drilledFolderRows, screenGrowth), so this note is left for
 * what height can't help (too narrow for one item) and for edit mode, which shows the saved box.
 */
export function nestedPaging(
  content: { widthPx: number; heightPx: number }, levels: number, contentSize: unknown, cellPx: number, count: number, page: number
): FolderPaging & { noRoom: boolean; noRoomInside: boolean } {
  const inner = nestedContentBox(content, levels);
  const g = folderPaging(inner, contentSize, cellPx, count, page);
  const eps = 0.5;
  const n = isNum(levels) && levels >= 1 ? Math.floor(levels) : 0;
  // The innermost body as drawn: its content height (unclamped) plus its padding.
  const bodyPx = content.heightPx - n * NESTED_LEVEL_Y_PX + 2 * NESTED_CHROME.padPx;
  // An empty folder needs no item's height: only room to say "Empty folder", a line like the note.
  const short = count > 0 ? inner.heightPx + eps < g.itemPx : bodyPx + eps < NO_ROOM_NOTE_PX;
  const noRoom = n > 0 && (g.tooSmall || inner.widthPx + eps < g.itemPx || short);
  return { ...g, noRoom, noRoomInside: noRoom && bodyPx + eps >= NO_ROOM_NOTE_PX };
}

/** One page of an open folder: which items show, and whether there is a page bar. */
export interface FolderPaging {
  /** Cells each item spans each way (its contents size) and its side in px. */
  span: number;
  itemPx: number;
  perRow: number;
  rowsPerPage: number;
  perPage: number;
  pages: number;
  /** A page bar is drawn only when there is more than one page. */
  pageBar: boolean;
  /** The page shown: the asked-for page clamped to 0 .. pages - 1. */
  page: number;
  /** Items [start, end) of the folder's order are on this page. */
  start: number;
  end: number;
  /**
   * The box cannot show one item, or the page bar its items need (a box below its minimum, which the
   * server refuses). The folder then says so visibly; it never clips silently.
   */
  tooSmall: boolean;
}

/**
 * THE page model of an open folder: `count` items of `contentSize` (in `cellPx` cells) fill its
 * content box row by row (folderPage). When they don't all fit, the page bar takes its height off
 * first. `page` (a remembered one) is clamped, so a folder made smaller or emptied still shows a
 * real page.
 */
export function folderPaging(
  content: { widthPx: number; heightPx: number }, contentSize: unknown, cellPx: number, count: number, page: number
): FolderPaging {
  const span = sizeSpan(contentSize);
  const n = isNum(count) && count > 0 ? Math.floor(count) : 0;
  let fit = folderPage(content, contentSize, cellPx);
  const pageBar = n > fit.perPage;
  if (pageBar) fit = folderPage({ widthPx: content.widthPx, heightPx: content.heightPx - PAGE_BAR_PX }, contentSize, cellPx);
  const itemPx = span * nonNeg(cellPx);
  // folderPage shows at least one item a row and one row; this is when even that one does not fit.
  const eps = 0.5;
  const tooSmall =
    n > 0 &&
    (nonNeg(content.widthPx) + eps < itemPx || nonNeg(content.heightPx) - (pageBar ? PAGE_BAR_PX : 0) + eps < itemPx);
  return { span, itemPx, ...fit, ...pageOf(n, fit.perPage, page), pageBar, tooSmall };
}

/** The page shown of `n` items at `perPage` a page: the asked-for page clamped, and its item range. */
function pageOf(n: number, perPage: number, page: number): { pages: number; page: number; start: number; end: number } {
  const pages = Math.max(1, Math.ceil(n / perPage));
  const asked = isNum(page) ? Math.floor(page) : 0;
  const p = Math.min(Math.max(0, asked), pages - 1);
  const start = p * perPage;
  return { pages, page: p, start, end: Math.min(n, start + perPage) };
}

// ---- phones (stacked): a folder's items are the phone tab's tiles (one size everywhere)

/** A phone tab tile's height by size: the unfitted tile's own minimum (Entry.svelte .small/.smallplus/.medium/.mediumplus/.large). */
export const PHONE_TILE_MIN_PX: Record<ItemSize, number> = { small: 100, smallplus: 110, medium: 120, mediumplus: 140, large: 160 };
/**
 * The phone tab grid (ContainerView .container-stacked, the same media queries): its column minimum
 * and gap at this viewport width.
 */
export function phoneTrack(viewportWidthPx: number): { minPx: number; gapPx: number } {
  const vw = isNum(viewportWidthPx) ? viewportWidthPx : 0;
  if (vw <= 480) return { minPx: 100, gapPx: 12 };
  if (vw <= 768) return { minPx: 120, gapPx: 12 };
  return { minPx: 135, gapPx: 14 };
}

/** A phone tab column's width: as many columns as fit the canvas (auto-fill), sharing it (1fr). */
export function phoneColumnPx(canvasWidthPx: number, track: { minPx: number; gapPx: number }): number {
  const w = nonNeg(canvasWidthPx);
  const n = Math.max(1, Math.floor((w + track.gapPx) / (track.minPx + track.gapPx)));
  return n === 1 ? w : (w - (n - 1) * track.gapPx) / n;
}

/**
 * THE page model of an open folder on a phone. Items are the phone tab's tiles: a tab column wide
 * (phoneColumnPx of the canvas) and their size's height (PHONE_TILE_MIN_PX), as many a row as fit the
 * folder's content width. Never paged: the folder grows to show every item, nested
 * levels too, so one page holds them all. Only the viewport's width is read (its track); its height is not.
 */
export function phonePaging(
  contentWidthPx: number, canvasWidthPx: number, viewport: { widthPx: number; heightPx: number },
  contentSize: unknown, count: number, page: number
): FolderPaging & { rowPx: number; gapPx: number } {
  const track = phoneTrack(viewport.widthPx);
  const col = phoneColumnPx(canvasWidthPx, track);
  const gap = track.gapPx;
  const perRow = col > 0 ? Math.max(1, Math.floor((nonNeg(contentWidthPx) + gap) / (col + gap) + 1e-9)) : 1;
  const rowPx = PHONE_TILE_MIN_PX[sizeOf(contentSize)];
  const n = isNum(count) && count > 0 ? Math.floor(count) : 0;
  // rule 4: on a phone an open folder grows to show every item; it never pages.
  const rowsPerPage = Math.max(1, Math.ceil(n / perRow));
  const perPage = perRow * rowsPerPage;
  return {
    span: 1, itemPx: col, rowPx, gapPx: gap, perRow, rowsPerPage, perPage, pageBar: n > perPage, ...pageOf(n, perPage, page),
    tooSmall: false
  };
}

/** The metrics one phone page is drawn (and hit-tested) with: perRow tab-tile columns, unfitted tiles. */
export function phoneFlowMetrics(g: FolderPaging & { rowPx: number; gapPx: number }, widthPx: number): ContainerMetrics {
  return {
    columns: g.perRow, unitPx: g.itemPx, rowPx: g.rowPx, innerWidthPx: nonNeg(widthPx),
    flow: { span: 1, perRow: g.perRow, phone: { colPx: g.itemPx, gapPx: g.gapPx } }
  };
}

/** The metrics one page is drawn (and hit-tested) with: `perRow` items of `span` cells in a row. */
export function folderFlowMetrics(g: Pick<FolderPaging, 'span' | 'perRow'>, cellPx: number, widthPx: number): ContainerMetrics {
  const unitPx = nonNeg(cellPx);
  return { columns: g.perRow * g.span, unitPx, rowPx: unitPx, innerWidthPx: nonNeg(widthPx), flow: { span: g.span, perRow: g.perRow } };
}

/** Box width of a tab's root container for a plan (0 when stacked). */
export function rootBoxWidthPx(plan: CanvasPlan, tab: LayoutTab): number {
  return plan.kind === 'grid' ? plan.cellPx * containerColumns(tab.root) : 0;
}

function isNum(v: unknown): v is number {
  return typeof v === 'number' && Number.isFinite(v);
}

function validPlacement(p: unknown): p is Placement {
  if (!p || typeof p !== 'object') return false;
  const o = p as Record<string, unknown>;
  return isNum(o.x) && isNum(o.y) && isNum(o.w) && isNum(o.h);
}

/**
 * SHALLOW check: validates this node only (and that a folder's content.children is an array).
 * Contract: the renderer calls it on every child at every container level.
 * True only for nodes the renderer can draw; false => show a visible placeholder.
 * Folder contents have no placements: a tab-level node must also pass isPlaced.
 */
export function isRenderable(n: unknown): n is LayoutNode {
  if (!n || typeof n !== 'object') return false;
  const o = n as Record<string, unknown>;
  if (o.kind !== 'tile' && o.kind !== 'folder') return false;
  if (o.kind === 'folder') {
    const c = o.content as Record<string, unknown> | undefined;
    if (!c || typeof c !== 'object' || !Array.isArray(c.children)) return false;
  }
  return true;
}

/** A renderable node with a valid placement: what may sit on a tab. */
export function isPlaced(n: unknown): n is PlacedNode {
  return isRenderable(n) && validPlacement((n as { placement?: unknown }).placement);
}

/**
 * Placement of a folder minimised on a tab (per-browser view or saved): a tile of its own size
 * (sizeSpan) at the top-left of the space it keeps, clamped to that space so it never draws over a
 * neighbour.
 */
export function minimisedPlacement(p: Placement, size: unknown): Placement {
  const span = sizeSpan(size);
  // A non-finite side (unreachable for placed nodes) is the span, never NaN.
  const w = isNum(p.w) ? Math.min(span, Math.max(1, p.w)) : span;
  const h = isNum(p.h) ? Math.min(span, Math.max(1, p.h)) : span;
  const out: Placement = { x: p.x, y: p.y, w, h };
  if (p.z !== undefined) out.z = p.z;
  return out;
}

/**
 * The default open box of a folder that has none: its size in cells x 3 wide, x 2 high —
 * raised, each way, to its smallest open box at its largest contents size (folderMinCells), since an
 * open folder box is never below its minimum. Medium with Medium contents: 12 x 8.
 */
export function defaultFolderBox(folder: Pick<FolderNode, 'size' | 'contentSize'> & { content?: FolderNode['content'] }): {
  w: number; h: number;
} {
  const s = sizeSpan(folder.size);
  const min = folderMinCells({ content: { children: [] }, ...folder } as FolderNode);
  return { w: Math.max(3 * s, min.w), h: Math.max(2 * s, min.h) };
}

/**
 * The cells an item takes when it is placed on a tab: a tile its Size's span (square); a folder
 * its stored open box, or the default box when it has none (it comes from inside a folder).
 */
export function tabSpan(
  n: Pick<LayoutNode, 'kind' | 'placement'> & { size?: unknown; contentSize?: unknown; content?: unknown }
): { w: number; h: number } {
  if (n.kind === 'tile') {
    const s = sizeSpan(n.size);
    return { w: s, h: s };
  }
  const p = n.placement;
  if (p && isNum(p.w) && isNum(p.h)) return { w: Math.max(1, Math.floor(p.w)), h: Math.max(1, Math.floor(p.h)) };
  return defaultFolderBox(n as FolderNode);
}

// ---------------------------------------------------------------- render-only growth 


/**
 * Render-only growth steps this many rows at a time, up to GROWTH_MAX_ROWS: 3.1 grew one 24-column
 * row at a time (at most 24), so a converted dashboard grows by exactly the px it did in 3.1 at every width.
 */
export const GROWTH_STEP_ROWS = 2;
const GROWTH_MAX_ROWS = 24 * GROWTH_STEP_ROWS;

/** Whole rows of `rowPx` in `roomPx`, one screen below the navbar (screenRoomPx): the most a drilled folder grows to. */
export function screenRows(roomPx: number, rowPx: number): number {
  if (!(rowPx > 0)) return 0;
  return Math.max(0, Math.floor(nonNeg(roomPx) / rowPx));
}

/**
 * Where screenGrowth files a placeholder (a node that can't be drawn, kept at its stored position),
 * by its place in the list given: such a node's id is as untrustworthy as the rest of it.
 */
export function placeholderKey(index: number): string {
  return `placeholder:${index}`;
}

/**
 * The rows (never fewer than stored) the open folder `p` wants to be drawn so the sub-folder it is
 * drilled into shows: every one of `count` items at `contentSize`, `levels` inset boxes in. Above
 * `maxRows` it stops and the page bar pages the rest, though never below one row of items and the page
 * bar they need. Too narrow for one item: height can't help, so the stored rows (its note stays).
 * Reads only the stored box and this width (a box's content width does not depend on its height), so
 * growing can never change what is wanted. The test is nestedPaging itself: what is drawn agrees.
 */
export function drilledFolderRows(
  folder: { shape?: unknown; tabPosition?: unknown }, p: Pick<Placement, 'w' | 'h'>, m: ContainerMetrics,
  drill: { levels: number; contentSize: unknown; count: number }, maxRows: number
): number {
  const { levels, contentSize, count } = drill;
  const content = (h: number) => openFolderContentBox(nodeBox({ x: 0, y: 0, w: p.w, h }, m), folder.shape, folder.tabPosition);
  const paging = (h: number) => nestedPaging(content(h), levels, contentSize, m.unitPx, count, 0);
  const canShow = (h: number) => !paging(h).noRoom;
  const showsAll = (h: number) => canShow(h) && paging(h).pages === 1;
  if (!(m.unitPx > 0) || !(m.rowPx > 0)) return p.h;
  if (nestedContentBox(content(p.h), levels).widthPx + 0.5 < paging(p.h).itemPx) return p.h;
  let h = p.h;
  while (h + GROWTH_STEP_ROWS <= maxRows && !showsAll(h)) h += GROWTH_STEP_ROWS;
  while (!canShow(h)) h += GROWTH_STEP_ROWS; // the floor: past the cap if it must be. It ends: the width fits one item.
  return h;
}

/**
 * rule 3: an open folder on a tab whose STORED box is too short at THIS screen's cell (its
 * page cannot show one row, or one row plus the page bar it needs) is drawn taller, GROWTH_STEP_ROWS
 * rows at a time (at most GROWTH_MAX_ROWS), until
 * it can; everything below it in the columns it covers moves down by the same amount, transitively
 * (an item is pushed by the most any item above it in an overlapping column was pushed or grew).
 * Render-only: never saved, never in edit mode (edit mode shows the stored box and says it is taller
 * here). A folder drilled into a sub-folder (`drill`, this browser's memory) is drawn taller the same
 * way, to the larger of that and drilledFolderRows: the two are one height, never added, and each is
 * measured at this cell. Proof of no new overlap: if A is above B in a shared column (A.y + A.h <= B.y) then
 * delta(B) >= delta(A) + extra(A), so B.y' >= A.y' + A.h'. Items in disjoint columns cannot meet.
 * A positioned node that can't be drawn (its placeholder keeps that position) never grows but moves
 * and pushes like any other, so it is never slid under. Nodes with no position are not on the grid.
 * Returns only the nodes whose drawn placement differs, by id (a placeholder: placeholderKey), with
 * `extra` rows of growth.
 */
export function screenGrowth(
  kids: unknown[], m: ContainerMetrics, drill?: { path: (f: FolderNode) => FolderNode[]; maxRows: () => number }
): Map<string, { placement: Placement; extra: number }> {
  const out = new Map<string, { placement: Placement; extra: number }>();
  if (!(m.unitPx > 0) || m.flow) return out;
  type N = { id: string; p: Placement; extra: number; delta: number };
  const nodes: N[] = [];
  for (const [i, k] of kids.entries()) {
    if (!isPlaced(k)) {
      if (hasPos(k)) {
        const stored = (k as { placement: Placement }).placement;
        nodes.push({ id: placeholderKey(i), p: clampPlacement(stored, m.columns), extra: 0, delta: 0 });
      }
      continue;
    }
    const p = clampPlacement(k.placement, m.columns);
    let extra = 0;
    if (k.kind === 'folder' && (k as FolderNode).display !== 'collapsed') {
      const f = k as FolderNode;
      const count = Array.isArray(f.content?.children) ? f.content.children.length : 0;
      const content = (h: number) => openFolderContentBox(nodeBox({ ...p, h }, m), f.shape, f.tabPosition);
      // One of its largest items (levelItemSize: a one-size folder's contents size) must fit.
      const size = levelItemSize(f);
      const short = (h: number) => folderPaging(content(h), size, m.unitPx, count, 0).tooSmall;
      // Only height is grown: a box too NARROW for one item keeps its visible "too small" note.
      const narrow = content(p.h).widthPx + 0.5 < sizeSpan(size) * m.unitPx;
      while (!narrow && extra < GROWTH_MAX_ROWS && short(p.h + extra)) extra += GROWTH_STEP_ROWS;
      const path = drill?.path(f) ?? [];
      if (path.length > 0) {
        const shown = path[path.length - 1];
        const items = Array.isArray(shown.content?.children) ? shown.content.children.length : 0;
        const wanted = { levels: path.length, contentSize: levelItemSize(shown), count: items };
        extra = Math.max(extra, drilledFolderRows(f, p, m, wanted, drill!.maxRows()) - p.h);
      }
    }
    nodes.push({ id: (k as { id: string }).id, p, extra, delta: 0 });
  }
  nodes.sort((a, b) => a.p.y - b.p.y || a.p.x - b.p.x);
  for (let i = 0; i < nodes.length; i++) {
    const b = nodes[i];
    for (let j = 0; j < i; j++) {
      const a = nodes[j];
      const colsMeet = a.p.x < b.p.x + b.p.w && b.p.x < a.p.x + a.p.w;
      if (colsMeet && a.p.y + a.p.h <= b.p.y) b.delta = Math.max(b.delta, a.delta + a.extra);
    }
    if (b.delta > 0 || b.extra > 0) {
      out.set(b.id, { placement: { ...b.p, y: b.p.y + b.delta, h: b.p.h + b.extra }, extra: b.extra });
    }
  }
  return out;
}
