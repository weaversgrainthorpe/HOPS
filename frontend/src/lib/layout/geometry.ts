import { PIN_RED } from '$lib/constants/colors';
import type {
  FolderItem, FolderShape, ItemSize, TreeItem, TreeTab, NoteFold, NotePin, NotePinAt, NoteShape, NoteTail, NoteTape, PinMetal, PlacedItem, GridBox, TabPosition, Placement
} from '../types/layout';
import {
  ITEM_KINDS, ITEM_SIZES, FOLDER_SHAPES, FOLDER_SHAPES_WITH_TAB, TAB_POSITIONS, SHAPE_CREATED, NOTE_SHAPES, NOTE_PINS, PIN_METALS,
  NOTE_TAPES, NOTE_TAILS, NOTE_PIN_ATS, NOTE_FOLDS
} from '$lib/generated/lists';
import {
  ROOT_COLUMNS, PHONE_BREAKPOINT_PX, PAGE_BAR_PX, MIN_GRID_CELL_PX, REFERENCE_CELL_PX,
  MIN_HEIGHT_CHROME_CELLS, NESTED_CHROME_CELLS, NESTED_BAR_MIN_CELLS, FOLDER_PAD_BORDER_PX, FOLDER_TAB_PX,
  FOLDER_TITLE_PX, SIZE_SPANS
} from '$lib/generated/layout';

/*
 * The lists and numbers the server shares are generated from its Go lists ($lib/generated, `npm run
 * twins`); they are re-exported here, where the layout code has always found them.
 */
export {
  ITEM_SIZES, FOLDER_SHAPES, TAB_POSITIONS, SHAPE_CREATED, NOTE_SHAPES, NOTE_PINS, PIN_METALS, NOTE_TAPES, NOTE_TAILS,
  NOTE_PIN_ATS, NOTE_FOLDS, ROOT_COLUMNS, PHONE_BREAKPOINT_PX, PAGE_BAR_PX, MIN_GRID_CELL_PX,
  REFERENCE_CELL_PX, MIN_HEIGHT_CHROME_CELLS, NESTED_CHROME_CELLS, NESTED_BAR_MIN_CELLS
};

/*
 * A tab's grid: ROOT_COLUMNS (48) columns. Every tab is a grid tab (free layout is removed).
 * Tiles on a tab are exactly square at their size's span: Small 2 x 2 cells, Small+ 3 x 3,
 * Medium 4 x 4, Medium+ 6 x 6, Large 8 x 8 (sizeSpan). 3.1's 24-column layouts convert by doubling
 * every position and span, and draw at the same px (gridTrackStyle).
 *
 * The page never sees a layout version: it reads and writes the wire form (READ_FORMAT), and the server refuses
 * another (409). A file from an older HOPS carries its layout version (configdoc.LayoutVersion), which the server
 * converts on import: 2, the open-folder minimum counts the tab allowance; 3, 48 columns and five sizes, every
 * layout-2 position and span doubled.
 */
/** Cells a Medium item spans each way. */
export const MEDIUM_CELLS = SIZE_SPANS.medium;

/** Each size's name as the UI shows it. */
export const SIZE_LABELS: Record<ItemSize, string> = {
  small: 'Small', smallplus: 'Small+', medium: 'Medium', mediumplus: 'Medium+', large: 'Large'
};

/** Cells each way per size: Small 2, Small+ 3, Medium 4, Medium+ 6, Large 8 (generated from configdoc.SizeSpan). */
const SPAN = SIZE_SPANS;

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
export function readingOrder<T extends { placement?: { x: number; y: number } }>(children: T[]): T[] {
  const valid: { c: T; i: number }[] = [];
  const bad: T[] = [];
  children.forEach((c, i) => (hasPos(c) ? valid.push({ c, i }) : bad.push(c)));
  valid.sort((a, b) => {
    const ap = a.c.placement!, bp = b.c.placement!;
    return ap.y - bp.y || ap.x - bp.x || a.i - b.i;
  });
  return [...valid.map((e) => e.c), ...bad];
}

function fin(v: unknown, dflt: number): number {
  return typeof v === 'number' && Number.isFinite(v) ? Math.floor(v) : dflt;
}

export function clampPlacement(p: GridBox, columns: number): GridBox {
  const cols = resolveColumns(columns, ROOT_COLUMNS);
  const x = Math.min(Math.max(fin(p?.x, 0), 0), cols - 1);
  const w = Math.min(Math.max(fin(p?.w, 1), 1), cols - x);
  return { x, y: Math.max(fin(p?.y, 0), 0), w, h: Math.max(fin(p?.h, 1), 1) };
}

/** How many items' icons a closed folder shows: 9 for its 3 × 3 preview (minimisedIcon 'contents9'), else 4 (2 × 2). */
export function previewCount(folder: { folder: Pick<FolderItem['folder'], 'minimisedIcon'> }): number {
  return folder.folder.minimisedIcon === 'contents9' ? 9 : 4;
}

/** First previewCount renderable children, in their order; non-renderable ones are skipped. */
export function previewChildren(folder: FolderItem): TreeItem[] {
  const kids = Array.isArray(folder.folder?.items) ? folder.folder.items : [];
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
export function nodeFit(p: GridBox, m: ContainerMetrics): TileFit {
  const c = clampPlacement(p, m.columns);
  if (c.w <= SPAN.small && c.h <= SPAN.small) return 'compact';
  const b = nodeBox(p, m);
  return tileFit(b.widthPx, b.heightPx);
}

/**
 * A stacked (phone) plan carries the canvas width: the tab is phoneColumns cells across it (ruling 7),
 * its items in reading order at their spans, an open folder the full width (inPlace.phoneTabFlow).
 */
export type CanvasPlan =
  | { kind: 'grid'; cellPx: number }
  | { kind: 'stacked'; widthPx?: number };

/** A tab's canvas: its 48-column grid at this width, or stacked on a phone / unmeasured width. */
export function planCanvas(widthPx: number): CanvasPlan {
  if (!isNum(widthPx) || widthPx < PHONE_BREAKPOINT_PX) return { kind: 'stacked', widthPx: nonNeg(widthPx) };
  return { kind: 'grid', cellPx: widthPx / ROOT_COLUMNS };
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
  flow?: { span: number; perRow: number };
}

const nonNeg = (v: unknown): number => (isNum(v) && v > 0 ? v : 0);

/** A grid's metrics (a tab's: ROOT_COLUMNS columns): square cells unless `opts.rowPx` is given. */
export function containerMetrics(gridColumns: number, boxWidthPx: number, opts: { rowPx?: number } = {}): ContainerMetrics {
  const columns = resolveColumns(gridColumns, ROOT_COLUMNS);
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
export function nodeBox(p: GridBox, m: ContainerMetrics): NodeBox {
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
 * shape parameter. Its numbers are generated from configdoc.FolderTitlePx / FolderTabPx / FolderPadPx
 * (padding and border, each way: 2 × FOLDER_PAD_PX + 2 × FOLDER_BORDER_PX, which folderShapes.test.ts checks).
 */
const FOLDER_BORDER_PX = 1;
const FOLDER_PAD_PX = 8;
export const FOLDER_CHROME = {
  titlePx: FOLDER_TITLE_PX, tabPx: FOLDER_TAB_PX, padXPx: FOLDER_PAD_BORDER_PX, padYPx: FOLDER_PAD_BORDER_PX
} as const;
/*
 * Generated from the Go layout numbers (configdoc/layout.go), re-exported above:
 *  - PAGE_BAR_PX: the page bar (« ‹ 1 2 3 › »), shown only when a folder has more than one page;
 *  - MIN_GRID_CELL_PX: the narrowest a tab's grid cell gets: below PHONE_BREAKPOINT_PX the tab stacks
 *    (planCanvas), so a grid cell is never under PHONE_BREAKPOINT_PX / ROOT_COLUMNS = 16 px;
 *  - REFERENCE_CELL_PX: rule 1, the desktop cell the minimum is counted at. A 1920 px screen's tab canvas
 *    is 1856 px (the page's 32 px gutters), so 1856 / 48 = 38.67, floored;
 *  - MIN_HEIGHT_CHROME_CELLS: the rows an open folder's minimum keeps for its bar, the tab allowance,
 *    border, padding and the page bar (114 px): 3.1's two rows doubled. 114 px is exactly 3 reference
 *    cells, which would leave no slack; 4 rows (152 px at the reference) still show one row of items on a
 *    1280 px screen as 3.1's minimum did, and every converted 3.1 minimum box is exactly at the new one.
 * The folder minimum rules below are two copies (configdoc/layout.go) that both pass one shared file of
 * cases (decision 16).
 */
/**
 * The smallest open folder on a tab, in whole cells: ONE item at its contents size plus, in height,
 * MIN_HEIGHT_CHROME_CELLS for its bar, the tab allowance, border, padding and page bar; in width, the
 * padding at the narrowest grid cell (MIN_GRID_CELL_PX), so one item never clips there: Small 4×6,
 * Small+ 5×7, Medium 6×8, Medium+ 8×10, Large 10×12. On a narrower grid a box at its minimum may be too
 * short for its items at their size: it is still drawn at its stored size, in view and edit mode alike (Task 38);
 * what does not fit pages, and an item that can't be drawn at its size is drawn smaller and named.
 * Twin of configdoc.FolderMinCells (Go, backend/internal/configdoc/layout.go) for an empty folder.
 * Shared cases: backend/internal/store/testdata/folder_min_cases.json.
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
 * its contents size when it is empty. The browser's alone: it words what sets a folder's minimum (folderFit.ts);
 * the server has no copy.
 */
export function levelItemSize(f: FolderItem): ItemSize {
  const kids = Array.isArray(f.folder?.items) ? f.folder.items : [];
  if (f.folder.itemSizing !== 'own' || kids.length === 0) return sizeOf(f.folder.contentSize);
  let best: ItemSize = 'small';
  for (const k of kids) {
    const s = sizeOf((k as { size?: unknown } | null)?.size);
    if (sizeSpan(s) > sizeSpan(best)) best = s;
  }
  return best;
}

/**
 * The room the items of `f` need when it is open, in its own cells: one of its largest items each way —
 * a tile its size (its own, or `f`'s one size); a folder inside it the larger of its square and its own
 * open minimum (NESTED_CHROME_CELLS around ITS items' room, recursively, and never narrower than its
 * title bar needs: `barCells`, NESTED_BAR_MIN_CELLS), so a folder open inside always has room
 * for one row of its tiles at their size and its whole title bar (ruling E). Empty: one item of its
 * contents size. Twin of configdoc's MinFolder.itemsMin (Go, backend/internal/configdoc/layout.go; it always
 * counts NESTED_BAR_MIN_CELLS, InnerBarMinCells there; the renderer passes the fewer cells its bar needs at the
 * screen's real cell, inPlace.barMinCols).
 * Shared cases: backend/internal/store/testdata/folder_min_cases.json.
 */
export function itemsMinCells(f: FolderItem, barCells: number = NESTED_BAR_MIN_CELLS): { w: number; h: number } {
  const kids = Array.isArray(f.folder?.items) ? f.folder.items : [];
  if (kids.length === 0) {
    const s = sizeSpan(f.folder.contentSize);
    return { w: s, h: s };
  }
  let w = 0, h = 0;
  for (const k of kids) {
    const s = sizeSpan(f.folder.itemSizing === 'own' ? (k as { size?: unknown } | null)?.size : f.folder.contentSize);
    let iw = s, ih = s;
    if (k && (k as { kind?: unknown }).kind === 'folder' && (k as FolderItem).folder) {
      const m = itemsMinCells(k as FolderItem, barCells);
      iw = Math.max(s, m.w + NESTED_CHROME_CELLS, barCells);
      ih = Math.max(s, m.h + NESTED_CHROME_CELLS);
    }
    w = Math.max(w, iw);
    h = Math.max(h, ih);
  }
  return { w, h };
}

/**
 * The smallest open box of `folder` on a tab: its bar, tab allowance, border, padding and page bar
 * (minOpenFolderCells' chrome) around the room its items need (itemsMinCells: one of its largest, and
 * a folder inside it open with one row of its tiles, at every depth). Twin of configdoc.FolderMinCells (Go,
 * backend/internal/configdoc/layout.go: the one rule the store and an older file's folder both use).
 * Shared cases: backend/internal/store/testdata/folder_min_cases.json.
 */
export function folderMinCells(folder: FolderItem): { w: number; h: number } {
  const m = itemsMinCells(folder);
  return { w: m.w + Math.ceil(FOLDER_CHROME.padXPx / MIN_GRID_CELL_PX), h: m.h + MIN_HEIGHT_CHROME_CELLS };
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

// FOLDER_SHAPES (the folder looks, in spec order), TAB_POSITIONS and SHAPE_CREATED (the look of a folder
// made in HOPS — new, merge, Discovery promote) are generated from the Go lists (re-exported above).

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
/** A shape in FOLDER_SHAPES_WITH_TAB (generated from the server's list) draws a tab above its body (the name sits on it). */
export function hasTab(shape: unknown): boolean {
  return FOLDER_SHAPES_WITH_TAB.includes(shapeOf(shape));
}

// ---------------------------------------------------------------- note tiles (Task 108)

// NOTE_SHAPES (the note looks, in the picker's order: Rounded (`plain`) first, the default) and the
// Pinned, Taped, Speech and Sticky notes' lists below are generated from the Go lists (re-exported above).

export function isNoteShape(v: unknown): v is NoteShape {
  return typeof v === 'string' && (NOTE_SHAPES as readonly string[]).includes(v);
}
/**
 * The shape a note is drawn as: its own, or Rounded (`plain`) when missing or unknown. Never a conversion of stored
 * data: the server refuses an unknown shape (and a shape on any other tile).
 */
export function noteShapeOf(v: unknown): NoteShape {
  return isNoteShape(v) ? v : 'plain';
}

// NOTE_PINS (Push pin first, the default), PIN_METALS (Brass first), NOTE_TAPES (Top first), NOTE_TAILS
// (Left first), NOTE_PIN_ATS (Centre first) and NOTE_FOLDS (Right first): generated, re-exported above.
/** A pin's colour when none is chosen: the colour picker's Red. */
export const PIN_DEFAULT_COLOUR = PIN_RED;

/** The pin a Pinned note is drawn with: its own, or Push pin when missing or unknown. */
export function notePinOf(v: unknown): NotePin {
  return typeof v === 'string' && (NOTE_PINS as readonly string[]).includes(v) ? (v as NotePin) : 'push';
}
/** A Thumbtack's metal: its own, or Brass when missing or unknown. */
export function pinMetalOf(v: unknown): PinMetal {
  return v === 'silver' ? 'silver' : 'brass';
}
/** Where a Taped note's tape goes: its own, or Top when missing or unknown. */
export function noteTapeOf(v: unknown): NoteTape {
  return typeof v === 'string' && (NOTE_TAPES as readonly string[]).includes(v) ? (v as NoteTape) : 'top';
}
/** Where a bubble's tail (or a thought's bubbles) sit: its own, or Left when missing or unknown. */
export function noteTailOf(v: unknown): NoteTail {
  return typeof v === 'string' && (NOTE_TAILS as readonly string[]).includes(v) ? (v as NoteTail) : 'left';
}
/** Where a Pinned note's pin goes: its own, or Centre when missing or unknown. */
export function notePinAtOf(v: unknown): NotePinAt {
  return typeof v === 'string' && (NOTE_PIN_ATS as readonly string[]).includes(v) ? (v as NotePinAt) : 'centre';
}
/** Which bottom corner of a Sticky note is folded: its own, or Right when missing or unknown. */
export function noteFoldOf(v: unknown): NoteFold {
  return v === 'left' ? 'left' : 'right';
}
/** A pin's colour: its own when it is a #rgb or #rrggbb colour (as the colour picker makes), else red. */
export function pinColourOf(v: unknown): string {
  return typeof v === 'string' && /^#(?:[0-9a-f]{3}|[0-9a-f]{6})$/i.test(v) ? v : PIN_DEFAULT_COLOUR;
}

/**
 * A wide note (Task 108): a note tile on a tab placed wider than its Size's span (configdoc.IsWideNote).
 * Its box is its own (its height follows its text, noteFit.noteFitRows), not its Size's square. A note
 * inside a folder has no placement, so it is never wide there: it is a normal square tile.
 */
export function isWideNote(n: unknown): boolean {
  if (!n || typeof n !== 'object') return false;
  const o = n as { kind?: unknown; size?: unknown; placement?: unknown };
  if (o.kind !== 'note' || !validBox(o.placement)) return false;
  const p = o.placement as GridBox;
  return Number.isInteger(p.w) && Number.isInteger(p.h) && p.h >= 1 && p.w > sizeSpan(o.size);
}

/**
 * Open flap (folder-open): how far in the flap's top edge tilts, each side. The tilt lives in the body
 * padding (<= 8 px), so tiles sit in the flap's upright area, never skewed, and the one
 * minimum still holds.
 */
export const FLAP_TILT_PX = 8;
/** A tab's width: an untitled tab is TAB_MIN_PX; a name grows it while there is room (then ellipsised). */
export const TAB_MIN_PX = 48;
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
 * its name asks for (folderShapePaths.tabWantPx: the name measured, with its padding and icon; missing = an untitled tab): at least TAB_MIN_PX, at
 * most TAB_MAX_SHARE of the box, and never wider than fits between the edges.
 * Left / right sit TAB_EDGE_PX in from that side; centre is centred.
 */
export function folderTabRect(
  shape: unknown, tabPosition: unknown, box: { widthPx: number; heightPx: number }, wantPx?: number
): InsetRect | null {
  if (!hasTab(shape)) return null;
  const w = nonNeg(box.widthPx);
  const room = nonNeg(w - 2 * TAB_EDGE_PX);
  const max = Math.min(TAB_MAX_SHARE * w, room);
  const min = Math.min(TAB_MIN_PX, max);
  const width = Math.min(max, Math.max(min, isNum(wantPx) ? wantPx : 0));
  const pos = tabPositionOf(tabPosition);
  const leftPx = pos === 'left' ? Math.min(TAB_EDGE_PX, w - width) : pos === 'right' ? Math.max(0, w - width - TAB_EDGE_PX) : (w - width) / 2;
  return { leftPx, topPx: 0, widthPx: width, heightPx: FOLDER_CHROME.tabPx };
}

/*
 * Generated from the Go layout numbers, re-exported above:
 *  - NESTED_CHROME_CELLS: a folder open in place inside a folder on a tab: its chrome scales with the
 *    cells (ruling E) — ONE cell across (a 1px border and side padding, half a cell each side) and ONE
 *    cell down (its bar, 3/4 of a cell, and a 1px border and padding in the rest) around its items, at
 *    every screen width, so the room it needs is the same number of cells everywhere
 *    (configdoc.InnerChromeCells);
 *  - NESTED_BAR_MIN_CELLS: the fewest cells across a folder open in place can be for its title bar
 *    (so the name never falls to "…"): pageNav.innerBarMinPx — its name's readable minimum, ‹ current ›, its
 *    close and one note — at the narrowest grid cell (MIN_GRID_CELL_PX, 16 px: 169 px is 10.6 cells), so
 *    at every desktop width its bar never overflows and its name never falls to "…". Counted in every
 *    folder minimum (itemsMinCells). configdoc.InnerBarMinCells; a unit test pins it to innerBarMinPx.
 */
/**
 * A folder open in place on a PHONE (a full-width row, not cells): a 1px border, a compact 28px head bar
 * and 8px body padding. `tabPx` is kept for the record only and is never drawn.
 */
export const NESTED_CHROME = {
  titlePx: 28, tabPx: FOLDER_CHROME.tabPx, padPx: 8, borderPx: 1, padXPx: 2 * 8 + 2 * 1, padYPx: 2 * 8 + 2 * 1
} as const;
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

// ---- phones (stacked): the tab's cells, fewer of them (ruling 7; Task 7: phones keep sizes)

/** A phone canvas this wide or narrower has PHONE_MIN_COLUMNS cells across (ruling 7). */
export const PHONE_NARROW_PX = 480;
/** The fewest cells across a phone tab has: a Medium (4) is a third of it, a Large (8) two thirds. */
export const PHONE_MIN_COLUMNS = 12;
/** A wider phone canvas has a cell about this wide (ruling 7: cells stay ~30 px). */
export const PHONE_CELL_TARGET_PX = 32;

/**
 * The cells across a tab on a phone (ruling 7): 12 at 480 px and narrower, else max(12, floor(w / 32)),
 * so a cell stays about 30 px. Every item keeps its span of them (a tile its placement's, a folder's
 * items theirs); only an open folder is drawn the full width.
 */
export function phoneColumns(canvasWidthPx: number): number {
  const w = isNum(canvasWidthPx) ? canvasWidthPx : 0;
  return w <= PHONE_NARROW_PX ? PHONE_MIN_COLUMNS : Math.max(PHONE_MIN_COLUMNS, Math.floor(w / PHONE_CELL_TARGET_PX));
}

/** A phone tab's metrics: phoneColumns square cells across its canvas. */
export function phoneMetrics(canvasWidthPx: number): ContainerMetrics {
  const w = nonNeg(canvasWidthPx);
  const columns = phoneColumns(w);
  const unitPx = w / columns;
  return { columns, unitPx, rowPx: unitPx, innerWidthPx: w };
}

/** The metrics one page is drawn (and hit-tested) with: `perRow` items of `span` cells in a row. */
export function folderFlowMetrics(g: Pick<FolderPaging, 'span' | 'perRow'>, cellPx: number, widthPx: number): ContainerMetrics {
  const unitPx = nonNeg(cellPx);
  return { columns: g.perRow * g.span, unitPx, rowPx: unitPx, innerWidthPx: nonNeg(widthPx), flow: { span: g.span, perRow: g.perRow } };
}

/** Box width of a tab's grid for a plan (0 when stacked). */
export function rootBoxWidthPx(plan: CanvasPlan): number {
  return plan.kind === 'grid' ? plan.cellPx * ROOT_COLUMNS : 0;
}

function isNum(v: unknown): v is number {
  return typeof v === 'number' && Number.isFinite(v);
}

function validBox(p: unknown): p is GridBox {
  if (!p || typeof p !== 'object') return false;
  const o = p as Record<string, unknown>;
  return isNum(o.x) && isNum(o.y) && isNum(o.w) && isNum(o.h);
}

/**
 * A node's place on a tab: a folder's is its open box; a tile's its top-left cell (its box is its Size's square),
 * with a width and height only on a wide note.
 */
function validPlacement(n: Record<string, unknown>): boolean {
  const p = n.placement;
  if (!p || typeof p !== 'object') return false;
  const o = p as Record<string, unknown>;
  if (!isNum(o.x) || !isNum(o.y)) return false;
  if (n.kind === 'folder') return isNum(o.w) && isNum(o.h);
  return (o.w === undefined || isNum(o.w)) && (o.h === undefined || isNum(o.h));
}

/**
 * The place a node keeps for box `b` on a tab, as the server holds it: a folder its whole open box; a tile its
 * top-left cell (its box is its Size's square), and a wide note (a note wider than its Size) its own box too.
 */
export function placeFor(n: Pick<TreeItem, 'kind'> & { size?: unknown }, b: GridBox): GridBox | Placement {
  if (n.kind === 'folder') return { x: b.x, y: b.y, w: b.w, h: b.h };
  if (n.kind === 'note' && b.w > sizeSpan(n.size) && b.h >= 1) return { x: b.x, y: b.y, w: b.w, h: b.h };
  return { x: b.x, y: b.y };
}

/** The box a placed node takes on its tab, in cells: its place and its span (tabSpan). */
export function boxOf(n: PlacedItem): GridBox {
  return { x: n.placement.x, y: n.placement.y, ...tabSpan(n) };
}

/**
 * SHALLOW check: validates this node only (and that a folder's folder.items is an array).
 * Contract: the renderer calls it on every child at every container level.
 * True only for nodes the renderer can draw; false => show a visible placeholder.
 * Folder contents have no placements: a tab-level node must also pass isPlaced.
 */
export function isRenderable(n: unknown): n is TreeItem {
  if (!n || typeof n !== 'object') return false;
  const o = n as Record<string, unknown>;
  if (!(ITEM_KINDS as readonly unknown[]).includes(o.kind)) return false;
  if (o.kind === 'folder') {
    const f = o.folder as Record<string, unknown> | undefined;
    if (!f || typeof f !== 'object' || !Array.isArray(f.items)) return false;
  }
  return true;
}

/** A renderable node with a valid placement: what may sit on a tab. */
export function isPlaced(n: unknown): n is PlacedItem {
  return isRenderable(n) && validPlacement(n as unknown as Record<string, unknown>);
}

/**
 * GridBox of a folder minimised on a tab (per-browser view or saved): a tile of its own size
 * (sizeSpan) at the top-left of the space it keeps, clamped to that space so it never draws over a
 * neighbour.
 */
export function minimisedPlacement(p: GridBox, size: unknown): GridBox {
  const span = sizeSpan(size);
  // A non-finite side (unreachable for placed nodes) is the span, never NaN.
  const w = isNum(p.w) ? Math.min(span, Math.max(1, p.w)) : span;
  const h = isNum(p.h) ? Math.min(span, Math.max(1, p.h)) : span;
  return { x: p.x, y: p.y, w, h };
}

/**
 * The default open box of a folder that has none: its size in cells x 3 wide, x 2 high —
 * raised, each way, to its smallest open box at its largest contents size (folderMinCells), since an
 * open folder box is never below its minimum. Medium with Medium contents: 12 x 8.
 */
export function defaultFolderBox(f: { size?: FolderItem['size']; folder: Partial<FolderItem['folder']> }): {
  w: number; h: number;
} {
  const s = sizeSpan(f.size);
  const min = folderMinCells({ ...f, folder: { items: [], ...f.folder } } as FolderItem);
  return { w: Math.max(3 * s, min.w), h: Math.max(2 * s, min.h) };
}

/**
 * The cells an item takes when it is placed on a tab: a tile its Size's span (square), a wide note its own
 * box; a folder its stored open box, or the default box when it has none (it comes from inside a folder).
 */
export function tabSpan(
  n: Pick<TreeItem, 'kind' | 'placement'> & { size?: unknown; folder?: unknown }
): { w: number; h: number } {
  if (n.kind !== 'folder') {
    // A wide note keeps its own box (Task 108), as a folder does; every other tile is its Size's square.
    if (isWideNote(n)) return { w: n.placement!.w!, h: n.placement!.h! };
    const s = sizeSpan(n.size);
    return { w: s, h: s };
  }
  const p = n.placement;
  if (p && isNum(p.w) && isNum(p.h)) return { w: Math.max(1, Math.floor(p.w)), h: Math.max(1, Math.floor(p.h)) };
  return defaultFolderBox(n as FolderItem);
}

