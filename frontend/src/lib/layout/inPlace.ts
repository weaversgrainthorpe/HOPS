import { DEFAULT_MAX_TILES, MAX_TILES_LIMIT, type FolderItem, type TreeItem, type MaxTiles, type TileItem } from '../types/layout';
import { FOLDER_CHROME, NESTED_BAR_MIN_CELLS, NESTED_CHROME_CELLS, PAGE_BAR_PX, folderPage, itemsMinCells, sizeSpan, tabSpan } from './geometry';
import { PAGE_BAR_COMPACT, innerBarMinPx } from './pageNav';

/**
 * Folders open in place: an open folder's items flow on its parent's cells, and a folder open inside
 * it becomes a block among them, drawn where its closed square was. The prototype's Grid, wantCols,
 * flow and block (design: 2026-11-05 folders in place). Pure: positions are in the parent's cells.
 */

/** How a folder's items are sized: each its own `size`, or all at the folder's `contentSize` (3.1's one size). Generated from the server's list. */
export type { ItemSizing } from '$lib/generated/lists';
import type { ItemSizing } from '$lib/generated/lists';

/** A folder's item sizing; missing or unknown is 'one'. */
export function itemSizingOf(f: FolderItem): ItemSizing {
  return f.folder.itemSizing === 'own' ? 'own' : 'one';
}

/** The cells an item spans each way inside `parent` (an unreadable child, drawn as a placeholder, as Medium). */
export function itemSpan(parent: FolderItem, item: TreeItem): number {
  return sizeSpan(itemSizingOf(parent) === 'own' ? (item as { size?: unknown } | null)?.size : parent.folder.contentSize);
}

/**
 * An open folder's paging when it is bigger than a whole page of its parent (batch D): it takes that
 * whole page and pages its own items, `inner` holding the page shown. Same fields as FolderPage.
 */
export interface BlockPaging { pages: number; page: number; start: number; end: number; starts: number[]; pageBar: boolean }
/**
 * An open folder's block: `cols` x `rows` parent cells. Its items keep their size (R6: the same cells as
 * its parent's, at every depth), laid out as `inner` on `innerCols` cells — the block's width less its
 * side padding. `paged`: it holds a whole page of its parent and pages its own items (`inner` is the
 * page shown).
 */
export interface OpenBlock {
  cols: number; innerCols: number; rows: number; inner: FlowResult; paged?: BlockPaging;
  /** Drawn smaller than its maximum because its parent's page is smaller (R4: it pages instead). */
  squeezed?: boolean;
  /**
   * The room it has (its parent's page less its chrome, in parent cells; Infinity: no limit) — what its
   * handles stop at (R4, batch D3: maxTilesLimits).
   */
  room?: { cols: number; rows: number };
  /**
   * Edit mode (R3'): it has handles that set its maximum (`max`: in parent cells, its chrome included,
   * clamped to its room). Its block (`cols`, `rows`), its contents and every page of its parent stay exactly
   * as view mode draws them (Jonathan, Task 6 bug: the page count must not differ between the modes); its own
   * edge is the edit edge, and the maximum is outlined only while a handle is dragged.
   */
  atMax?: boolean;
  max?: { cols: number; rows: number };
  /** Edit mode: where it is placed on its parent's page (parent cells): its room is counted from here (T1). */
  at?: { x: number; y: number };
}
/** One item's square (or an open folder's block) in its parent's cells. */
export interface Slot {
  node: TreeItem; x: number; y: number; w: number; h: number; open?: OpenBlock;
  /**
   * Drawn this many px square instead of its cells (pagedFolder): the one item a page shows when its box has
   * not one whole cell for any item at this screen's cell (Task 38 fix round 2: a folder never draws no item).
   */
  fitPx?: number;
}
/**
 * A folder's layout: its slots in item order, the rows used, whether an open folder (at any depth) got
 * fewer columns than it wants, and whether one (at any depth) could not open whole here — too narrow
 * for its padding and its biggest item (then a page takes it: layout's `fitRows`).
 */
export interface FlowResult {
  slots: Slot[]; rows: number; squeezed: boolean; blocked: boolean;
  /** A paged open level's items wider than its page, drawn as wide as it and named by the box. */
  scaled?: TreeItem[];
}

export type OpenOf = (f: FolderItem) => string | null;
/** The page an open folder that pages its own items shows (openInPlace: this browser's view; 0 = the first). */
export type PageOf = (f: FolderItem) => number;
const firstPage: PageOf = () => 0;

/** Cells free test and marking on a sparse grid `cols` wide. */
function grid(cols: number) {
  const taken = new Set<number>();
  const key = (x: number, y: number) => y * cols + x;
  const free = (x: number, y: number, w: number, h: number) => {
    if (x < 0 || x + w > cols) return false;
    for (let j = y; j < y + h; j++) for (let i = x; i < x + w; i++) if (taken.has(key(i, j))) return false;
    return true;
  };
  return {
    free,
    /** How many cells from x (up to w) are free on every row y .. y + h - 1. */
    run(x: number, y: number, w: number, h: number) {
      let r = Math.min(w, cols - x);
      for (let j = y; j < y + h && r > 0; j++) for (let i = x; i < x + r; i++) if (taken.has(key(i, j))) { r = i - x; break; }
      return Math.max(0, r);
    },
    take(x: number, y: number, w: number, h: number) {
      for (let j = y; j < y + h; j++) for (let i = x; i < x + w; i++) taken.add(key(i, j));
    },
    /** First free place for a w x h square at or after reading-order index `from` (w <= cols, so one always comes). */
    find(w: number, h: number, from: number, within = cols) {
      for (let idx = Math.max(0, from); ; idx++) {
        const x = idx % cols, y = Math.floor(idx / cols);
        if (x + w <= within && free(x, y, w, h)) return { x, y, idx };
      }
    }
  };
}

/** The index of f's open child folder, or -1. */
function openChild(f: FolderItem, openOf: OpenOf): number {
  const id = openOf(f);
  return id === null ? -1 : f.folder.items.findIndex((c) => c?.kind === 'folder' && c.id === id);
}

/** A positive cell size, or 0 (unmeasurable: the bar's minimum is the one every screen keeps). */
const cellOf = (px: number) => (Number.isFinite(px) && px > 0 ? px : 0);

/** The cells one of a folder's own tiles takes each way (R4): its contentSize's when 'one', Medium's when 'own'. */
export function tileUnitCells(f: FolderItem): number {
  return sizeSpan(itemSizingOf(f) === 'own' ? 'medium' : f.folder.contentSize);
}

/** A whole number 1..MAX_TILES_LIMIT, or null. */
function tileCount(v: unknown): number | null {
  return typeof v === 'number' && Number.isInteger(v) && v >= 1 && v <= MAX_TILES_LIMIT ? v : null;
}

/**
 * A folder inside a folder's maximum in its own tiles (R4): its stored maxTiles, or 4 × 3 when it has
 * none. (The server refuses a value outside 1..12, so one here is never stored; read as the default.)
 */
export function maxTilesOf(f: FolderItem): MaxTiles {
  const m = f.folder.maxTiles as { cols?: unknown; rows?: unknown } | undefined;
  return { cols: tileCount(m?.cols) ?? DEFAULT_MAX_TILES.cols, rows: tileCount(m?.rows) ?? DEFAULT_MAX_TILES.rows };
}

/**
 * The cells across a folder open in place needs for its title bar at cell `px` (pageNav.innerBarMinPx:
 * its name's readable minimum, ‹ current ›, its close and one note) — never more than the
 * NESTED_BAR_MIN_CELLS every minimum keeps (counted at the narrowest cell), so its parent always has room.
 */
export function barMinCols(px: number): number {
  const c = cellOf(px);
  if (c === 0) return NESTED_BAR_MIN_CELLS;
  return Math.min(NESTED_BAR_MIN_CELLS, Math.max(1, Math.ceil(innerBarMinPx(c) / c - 1e-9)));
}

/**
 * One flowFolder, pageFolder or pagedFolder call's inputs and memos: a folder's block in a given room is
 * worked out once (Pi Zero: a folder's work is bounded by its rooms, never by its depth).
 */
interface Ctx {
  openOf: OpenOf;
  pageOf: PageOf;
  phone: boolean;
  blocks: Map<FolderItem, Map<string, OpenBlock>>;
  /** Edit mode (R3): every folder open inside a folder is drawn at its maximum (clamped to its room). */
  edit?: boolean;
  /** Only the pages are wanted (pagedFolder's page bar test, a page not shown): a block's size, not its insides. */
  shallow?: boolean;
}

const ctxOf = (openOf: OpenOf, phone: boolean, pageOf: PageOf = firstPage, edit = false): Ctx => ({
  openOf, pageOf, phone, blocks: new Map(), ...(edit ? { edit: true } : {})
});

/**
 * An open inner folder's maximum in parent cells (its chrome not counted) for `mt` of its own tiles in a
 * room of `roomCols` x `roomRows` (Infinity: no limit) at cell `px`: maxTiles of its tiles, raised to its
 * minimum (its items' — itemsMinCells at its bar — and its bar's), clamped to the room (R4). `capC` / `capR`:
 * before the clamp. The one rule block() draws by and the handles preview (maxOutline).
 */
function capOf(n: FolderItem, mt: MaxTiles, roomCols: number, roomRows: number, px: number, phone: boolean) {
  const ch = NESTED_CHROME_CELLS;
  const bar = barMinCols(px);
  const mi = itemsMinCells(n, bar);
  const unit = tileUnitCells(n);
  // A phone (Task 7): the full width of its room, with no bar floor — every level open inside another is one
  // cell (its chrome) narrower, so a long chain runs out of width for its bar: on the narrowest phone the
  // ‹ › arrows fit through 7 levels; from 8 its bar shows the more-pages note in their place, and a tap on it
  // pages (pageNav.innerArrowsFit, Folder.svelte; pinned in inPlace.test).
  const capC = phone && Number.isFinite(roomCols) ? roomCols - ch : Math.max(mt.cols * unit, mi.w, bar - ch);
  const capR = Math.max(mt.rows * unit, mi.h);
  const ic = Math.max(1, Math.floor(Math.min(capC, Number.isFinite(roomCols) ? roomCols - ch : capC)));
  const ir = Math.max(1, Math.floor(Math.min(capR, Number.isFinite(roomRows) ? roomRows - ch : capR)));
  return { ic, ir, capC, capR, bar, unit };
}

/**
 * What an open inner folder's handles may set its maximum to (R4, R5; batch D3), in its own tiles
 * (`unit` cells each way): at least its minimum — one of its largest items, a folder inside it at that
 * folder's minimum (the 13-column rule), each counted in tiles and rounded up — and at most its room
 * (`room`: its parent's page less its chrome, OpenBlock.room) and MAX_TILES_LIMIT. Never a "too small":
 * the handles just stop.
 */
export function maxTilesLimits(f: FolderItem, room: { cols: number; rows: number }): { unit: number; min: MaxTiles; max: MaxTiles } {
  const unit = tileUnitCells(f);
  const mi = itemsMinCells(f);
  const lim = MAX_TILES_LIMIT;
  const up = (cells: number) => Math.min(lim, Math.max(1, Math.ceil(cells / unit - 1e-9)));
  const down = (cells: number) => (Number.isFinite(cells) ? Math.min(lim, Math.floor(cells / unit + 1e-9)) : lim);
  const min = { cols: up(mi.w), rows: up(mi.h) };
  return { unit, min, max: { cols: Math.max(min.cols, down(room.cols)), rows: Math.max(min.rows, down(room.rows)) } };
}

/** maxTiles clamped to its limits (maxTilesLimits). */
export function clampMaxTiles(t: MaxTiles, l: { min: MaxTiles; max: MaxTiles }): MaxTiles {
  const c = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, Math.round(v)));
  return { cols: c(t.cols, l.min.cols, l.max.cols), rows: c(t.rows, l.min.rows, l.max.rows) };
}

/**
 * The outline (parent cells, its chrome included) an open inner folder is drawn at in edit mode with a
 * maximum of `t` of its tiles in `room` (OpenBlock.room) at cell `px`: what its handles preview while
 * dragged — the same rule block() draws by.
 */
export function maxOutline(f: FolderItem, t: MaxTiles, room: { cols: number; rows: number }, px: number): { w: number; h: number } {
  const ch = NESTED_CHROME_CELLS;
  const c = capOf(f, t, Number.isFinite(room.cols) ? room.cols + ch : Infinity, Number.isFinite(room.rows) ? room.rows + ch : Infinity, cellOf(px), false);
  return { w: c.ic + ch, h: c.ir + ch };
}

/**
 * The columns (parent cells, its chrome included) an open folder is drawn across with nothing around it
 * to limit it: its contents laid out at no more than its maximum (maxTiles), shrunk to what they take,
 * never narrower than its title bar.
 */
export function wantCols(f: FolderItem, openOf: OpenOf, cellPx: number): number {
  return block(f, Infinity, Infinity, ctxOf(openOf, false), cellOf(cellPx)).cols;
}

/**
 * Lay out folder f's items on `cols` cells, first-fit in item order. The open folder (openOf) is a block
 * of its own size (`block`: at most its maximum, shrunk to its contents, never bigger than the page it
 * is on): at its closed square when the block is free there, else the first place in reading order after
 * it where the block fits the page; the items after it fill the free spaces around it. With no such
 * place after the items before it, it starts the next page (its slot is put below the page and
 * pageFolder cuts there); the first item on its page always fits (it is clamped to the page).
 * `phone`: an open folder takes the full width, on the first free full row.
 * `fitRows`: the rows of the page it is drawn on (none: no limit but its own maximum).
 */
export function flowFolder(
  f: FolderItem, cols: number, openOf: OpenOf, cellPx: number, opts?: { phone?: boolean; fitRows?: number; pageOf?: PageOf; edit?: boolean }
): FlowResult {
  const fit = opts?.fitRows;
  return layout(f, cols, ctxOf(openOf, !!opts?.phone, opts?.pageOf, !!opts?.edit), cellOf(cellPx), Infinity, fit !== undefined && Number.isFinite(fit) ? Math.max(1, Math.floor(fit)) : Infinity);
}

/**
 * flowFolder on cells of `px`. `stopBelow` (pageFolder): stop after the first item that ends below that
 * many rows (the items after it are on a later page).
 */
function layout(f: FolderItem, colsIn: number, cx: Ctx, px: number, stopBelow = Infinity, fitRows = Infinity, tileColsIn = Infinity): FlowResult {
  const { phone } = cx;
  const cols = Number.isFinite(colsIn) ? Math.max(1, Math.floor(colsIn)) : 1;
  // Its tiles (and closed folders) keep to the first `tileCols` columns: a folder inside a folder's grid is
  // at most its maximum across (R4); only a folder open inside it may use the rest of its width.
  const tileCols = Number.isFinite(tileColsIn) ? Math.max(1, Math.min(cols, Math.floor(tileColsIn))) : cols;
  const g = grid(cols), slots: Slot[] = [];
  const k = openChild(f, cx.openOf);
  let rows = 0, squeezed = false, from = 0;
  const put = (s: Slot) => { g.take(s.x, s.y, s.w, s.h); slots.push(s); rows = Math.max(rows, s.y + s.h); };
  const kids = f.folder.items;
  for (let i = 0; i < kids.length && rows <= stopBelow; i++) {
    const node = kids[i];
    const s = Math.min(itemSpan(f, node), tileCols);
    const at = g.find(s, s, from, tileCols);
    if (i !== k) { put({ node, x: at.x, y: at.y, w: s, h: s }); from = at.idx + 1; continue; }
    const b = block(node as FolderItem, cols, fitRows, cx, px);
    const w = Math.min(b.cols, cols), h = b.rows;
    // Its place: its own square, else the first in reading order after it where it is free and ends on
    // the page. Past every row taken, a row is empty from the left, so the search ends there (Pi Zero).
    let placed: Slot | null = null;
    for (let idx = phone ? Math.ceil(at.idx / cols) * cols : at.idx; ; idx++) {
      const x = idx % cols, y = Math.floor(idx / cols);
      if (phone && x > 0) continue;
      if (y + h > fitRows || y > rows) break;
      if (g.free(x, y, w, h)) { placed = { node, x, y, w, h, open: b }; break; }
    }
    if (!placed) {
      if (slots.length > 0) {
        // No place on this page after the items before it: it starts the next page (they stay).
        put({ node, x: 0, y: Math.max(rows, fitRows), w: s, h: s });
        break;
      }
      // First on its page and taller than the page (only a page below its minimum): drawn at the top, its
      // items drawn smaller and named (block's backstop).
      placed = { node, x: 0, y: 0, w, h, open: b };
    }
    if (b.squeezed) squeezed = true;
    put(atPlace(placed, cols, fitRows, px));
    // The items after it flow on from the block's place (option B): the first free cell after it.
    from = placed.y * cols + placed.x + placed.w;
  }
  return { slots, rows: Math.max(rows, 2), squeezed, blocked: false };
}

/**
 * An open folder's block where it is placed (T1, owner try): in edit mode its room, and so its maximum and
 * the outline its handles draw from its own top-left, start at its place, not at its parent's left edge —
 * an inner folder after two tiles could otherwise be set (and outlined) wider than the folder holding it.
 * Its block and the parent's flow are unchanged (view mode's). The memoised block is never mutated.
 */
function atPlace(s: Slot, cols: number, fitRows: number, px: number): Slot {
  const b = s.open;
  if (!b?.atMax || !b.room) return s;
  if (s.x === 0 && s.y === 0) return { ...s, open: { ...b, at: { x: 0, y: 0 } } };
  const ch = NESTED_CHROME_CELLS;
  const room = {
    cols: Number.isFinite(b.room.cols) ? Math.max(1, cols - s.x - ch) : Infinity,
    rows: Number.isFinite(b.room.rows) && Number.isFinite(fitRows) ? Math.max(1, fitRows - s.y - ch) : b.room.rows
  };
  const max = maxOutline(s.node as FolderItem, maxTilesOf(s.node as FolderItem), room, px);
  return { ...s, open: { ...b, room, max: { cols: max.w, rows: max.h }, at: { x: s.x, y: s.y } } };
}

/**
 * An open folder's block in a room of `roomCols` x `roomRows` parent cells (its page; Infinity: no
 * limit). Its items keep their size (R6) and are laid out on at most its maximum (R4: maxTiles of its own
 * tiles, raised to its minimum — a row of its largest items, a folder inside at its minimum, its bar — so
 * one always fits), clamped to the room (R4: a smaller parent draws it at the parent's size). All of them
 * fit: drawn at what they take (R2: fewer contents, smaller), never narrower than its bar. More: it is its
 * whole maximum and pages its own items, by the same rule at every depth, its page arrows in its bar, the
 * page shown this browser's (cx.pageOf). A page too short or narrow for one of its items (only in a room
 * below its minimum: stored data the handles can't make) draws that item as big as the page and names it
 * (`scaled`) — never a silent clip. Each (folder, room, page) is solved once (Pi Zero).
 */
function block(n: FolderItem, roomCols: number, roomRows: number, cx: Ctx, px: number): OpenBlock {
  const ch = NESTED_CHROME_CELLS;
  const mt = maxTilesOf(n);
  const { ic, ir, capC, capR, bar, unit } = capOf(n, mt, roomCols, roomRows, px, cx.phone);
  const page = cx.pageOf(n);
  const shallow = !!cx.shallow;
  let memo = cx.blocks.get(n);
  if (!memo) cx.blocks.set(n, (memo = new Map()));
  const key = `${ic}|${ir}|${roomCols}|${roomRows}|${shallow ? 's' : page}`;
  const known = memo.get(key);
  if (known) return known;
  const kids = n.folder.items;
  // Its tile grid is at most its maximum (R4, at every screen width): its tiles (and closed folders) keep
  // to maxTiles columns and rows of its own tiles (one of its largest items at least); its minimum's
  // extra width (its title bar, a folder open inside) is room in its outline, never more tiles a row
  // (fix round 1, ruling I1). A folder open inside it may use the whole width and height.
  let big = 1;
  for (const c of kids) big = Math.max(big, itemSpan(n, c));
  // On a phone its width is the full width (Task 7: maxTiles.cols is not used there; columns are what fits).
  const tileC = cx.phone ? ic : Math.min(ic, Math.max(mt.cols * unit, big));
  const tileR = Math.min(ir, Math.max(mt.rows * unit, big));
  const ko = openChild(n, cx.openOf);
  const p = pageLayout(n, ic, tileR, ir, cx, px, shallow ? 0 : page, shallow, tileC);
  // The backstop: an item taller than the page is drawn as tall as it and named.
  const clamped: TreeItem[] = [];
  const fitSlots = (sl: Slot[]) => sl.map((x) => {
    if (x.open) {
      clamped.push(...(x.open.inner.scaled ?? []));
      return x;
    }
    const side = Math.min(x.w, ir);
    if (side < itemSpan(n, x.node)) clamped.push(x.node);
    return side < x.h ? { ...x, w: side, h: side } : x;
  });
  const scaledOf = () => (clamped.length ? { scaled: clamped } : {});
  let b: OpenBlock;
  // Smaller than its maximum because of the room, where that shows: it pages, or its items in one row
  // would be wider than the room.
  const clampedRoom = ic < capC || ir < capR;
  let rowSpan = 0;
  for (const c of kids) rowSpan += itemSpan(n, c);
  if (p.pages > 1) {
    const squeezed = clampedRoom;
    const slots = shallow ? [] : fitSlots(p.slots);
    // The same on every page: its tile grid (or, with a folder open inside, its whole room) and its bar.
    const innerCols = cx.phone || ko >= 0 ? ic : Math.min(ic, Math.max(tileC, bar - ch));
    const innerRows = ko >= 0 ? ir : tileR;
    b = {
      cols: innerCols + ch, innerCols, rows: innerRows + ch, squeezed,
      inner: { slots, rows: innerRows, squeezed: false, blocked: false, ...scaledOf() },
      paged: { pages: p.pages, page: p.page, start: p.start, end: p.end, starts: p.starts, pageBar: true }
    };
  } else {
    const slots = fitSlots(p.slots);
    let w = 0, h = 0;
    for (const x of slots) { w = Math.max(w, x.x + x.w); h = Math.max(h, x.y + x.h); }
    // Shrunk to its contents (R2), never narrower than its bar; an empty folder keeps a row for its note.
    const innerCols = cx.phone ? ic : Math.min(ic, Math.max(w, bar - ch, 1));
    const innerRows = Math.min(ir, Math.max(h, kids.length ? 1 : Math.min(2, ir)));
    const squeezed = ic < Math.min(capC, rowSpan);
    b = { cols: innerCols + ch, innerCols, rows: innerRows + ch, squeezed, inner: { slots, rows: innerRows, squeezed: false, blocked: false, ...scaledOf() } };
  }
  b.room = { cols: Number.isFinite(roomCols) ? roomCols - ch : Infinity, rows: Number.isFinite(roomRows) ? roomRows - ch : Infinity };
  // Edit mode (R3'): its maximum, clamped to its room, for its handles; its block and its parent's flow and
  // pages stay exactly as view mode draws them.
  if (cx.edit && !cx.phone) b = { ...b, atMax: true, max: { cols: ic + ch, rows: ir + ch } };
  memo.set(key, b);
  return b;
}

/**
 * One page of a folder's items: its slots (flowed from the top of the page), the page shown (the
 * asked-for page clamped to 0 .. pages - 1), its item range [start, end), and where every page starts.
 */
export interface FolderPage { slots: Slot[]; pages: number; page: number; start: number; end: number; starts: number[] }

/**
 * Pages of f's items on c x r cells of `px` (pageFolder's rule), the open child (cx.openOf) in its page's
 * flow: on the page it fits whole, else the next, else a whole page of its own (layout, `fitRows`).
 * `fitR`: the rows an open child's block may use (a one-size box's real rows; for every closed item
 * that is the same cut as r, as an item of its size can't end in the rows between).
 */
function pageLayout(f: FolderItem, cols: number, rows: number, fitR: number, cx: Ctx, px: number, page: number, firstOnly = false, tileCols = Infinity): FolderPage {
  const whole = (v: number) => (Number.isFinite(v) ? Math.max(1, Math.floor(v)) : 1);
  const c = whole(cols), r = whole(rows), fr = Math.max(r, whole(fitR));
  const kids = f.folder.items;
  // A page holds at most this many items: each covers at least the smallest square (clamped to the
  // columns), so flowing one more than that always finds the first that does not fit; the flow also
  // stops at it (Pi Zero: one page's worth of work a page, never the whole remainder).
  let smallest = c;
  for (const k of kids) smallest = Math.min(smallest, itemSpan(f, k), c);
  const chunk = Math.floor((c * fr) / (smallest * smallest)) + 1;
  const starts: number[] = [];
  const shown: Slot[][] = [];
  const ko = openChild(f, cx.openOf);
  // Only the page shown is laid out inside a folder that pages its own items; on the other pages such a
  // folder just takes its whole page (that is all their starts need — Pi Zero).
  const asked = Number.isFinite(page) ? Math.max(0, Math.floor(page)) : 0;
  const shallow = cx.shallow ? cx : { ...cx, shallow: true };
  const pageAt = (s: number, deep: boolean): Slot[] => {
    const slice = { ...f, folder: { ...f.folder, items: kids.slice(s, s + chunk) } };
    const withOpen = ko >= s && ko < s + chunk;
    const lay = layout(slice, c, deep ? cx : shallow, px, withOpen ? fr : r, withOpen ? fr : Infinity, tileCols);
    let k = lay.slots.findIndex((x) => x.y + x.h > (x.open ? fr : r));
    if (k < 0) k = lay.slots.length;
    return lay.slots.slice(0, Math.max(1, k));
  };
  for (let s = 0; s < kids.length; ) {
    const sl = pageAt(s, starts.length === asked);
    starts.push(s);
    shown.push(sl);
    s += sl.length;
    // Only whether it pages, and its first page, are wanted (a block's size, shallow): a second page
    // start stands for the rest.
    if (firstOnly && s < kids.length) { starts.push(s); shown.push([]); break; }
  }
  if (starts.length === 0) starts.push(0);
  const pages = starts.length;
  const p = Math.min(asked, pages - 1);
  const start = starts[p];
  const end = p + 1 < pages ? starts[p + 1] : kids.length;
  // Asked past the last page: the last is shown, so it is laid out in full.
  if (p !== asked && kids.length > 0) shown[p] = pageAt(start, true);
  return { slots: shown[p] ?? [], pages, page: p, start, end, starts };
}

/**
 * A box pages its own items by whole items (paging stays). On a box `cols` x `rows` cells, a page is the
 * longest run of the remaining items whose flowFolder slots, flowed from the top of that page, fit
 * within `rows`; the next page flows from the first item that did not fit. Every page holds at least one
 * item: one taller than the box gets a page of its own and is drawn whole, never dropped. For a one-size
 * folder on its perRow x rowsPerPage items this is exactly 3.1's paging (geometry.folderPaging). A
 * folder open inside (`openOf`) is in the flow: whole on the page it fits, else on the next page, else a
 * whole page of its own paging its items (`pageOf`: the page each such folder shows).
 */
export function pageFolder(
  f: FolderItem, cols: number, rows: number, openOf: OpenOf, cellPx: number, page: number, opts?: { fitRows?: number; pageOf?: PageOf; phone?: boolean }
): FolderPage {
  return pageLayout(f, cols, rows, opts?.fitRows ?? rows, ctxOf(openOf, !!opts?.phone, opts?.pageOf), cellOf(cellPx), page);
}

/**
 * THE page model of an open folder's content box (px), from the engine: its cells at `cellPx` (a
 * one-size folder: 3.1's perRow x rowsPerPage items of its contents size, so its pages and positions
 * are 3.1's exactly), paged by pageFolder; when its items do not all fit, the page bar takes PAGE_BAR_PX
 * off the height first. The box is drawn at its saved size, always (batch D, Ruling D: never taller for
 * a folder open inside it): a folder open inside is in the flow of the pages — whole on the page where
 * it fits after the items before it, else on the next page, else a whole page of its own that pages its
 * items (`pageOf`); the items after it flow on and go to later pages. An item bigger than the box (its
 * minimum counts its largest item, so only a box stored before the item came in, or narrower on this
 * screen) is drawn smaller, inside it — as wide as the box, or as tall as the page (it is alone on its
 * page) — never past its edge; `scaled` names each such item on the page (at any open depth) so the
 * folder says so. A one-size folder's box narrower or shorter than one of its items (only stored below its
 * minimum) scales the same way: it is never clipped silently (batch D2: no "too small" note instead).
 */
export function pagedFolder(
  f: FolderItem, content: { widthPx: number; heightPx: number }, cellPx: number, openOf: OpenOf, page: number, pageOf?: PageOf,
  opts?: { belowMin?: boolean; edit?: boolean; phone?: boolean }
): FolderPage & { cols: number; rows: number; pageBar: boolean; scaled: TreeItem[]; hidden: TreeItem[] } {
  const fit = (px: number) => (cellPx > 0 && Number.isFinite(px) && px > 0 ? Math.max(1, Math.floor(px / cellPx + 1e-9)) : 1);
  const cells = (heightPx: number) => {
    if (itemSizingOf(f) === 'own') return { cols: fit(content.widthPx), rows: fit(heightPx), fitRows: fit(heightPx) };
    const g = folderPage({ widthPx: content.widthPx, heightPx }, f.folder.contentSize, cellPx);
    const s = sizeSpan(f.folder.contentSize);
    // With a folder open inside, its block may use every whole cell of the width (fix round 1: the
    // minimum counts them). Its items keep 3.1's places: a row of the wider grid still holds perRow of
    // them (it is less than one item wider), so only the block sees the extra cells.
    const cols = openChild(f, openOf) >= 0 ? Math.max(g.perRow * s, fit(content.widthPx)) : g.perRow * s;
    return { cols, rows: g.rowsPerPage * s, fitRows: fit(heightPx) };
  };
  const cx = ctxOf(openOf, !!opts?.phone, pageOf, !!opts?.edit);
  const px = cellOf(cellPx);
  // Whether it pages (and so has a page bar) is found first without laying out inside a folder that
  // pages its own items; the page shown is then laid out once, at the height that leaves (Pi Zero).
  const full = cells(content.heightPx);
  let pageBar = pageLayout(f, full.cols, full.rows, full.fitRows, { ...cx, shallow: true }, px, page).pages > 1;
  // Its whole cells each way (0: not one), as drawn.
  const whole = (v: number) => (cellPx > 0 && Number.isFinite(v) && v > 0 ? Math.floor(v / cellPx + 1e-9) : 0);
  const realCols = whole(content.widthPx);
  // ONLY a box stored below its minimum (an old save; the UI can't make one) may have no room for its page
  // bar and a row of items, or for its navigator at its narrowest (‹ › at 24 px a part, which may use the
  // box's side padding): it shows its first page without the bar and names what it can't show (fix round 1,
  // ruling I2). A box at or above its minimum always keeps its page bar — every item reachable; its
  // navigator shrinks instead, down to ‹ › (fix round 2).
  if (pageBar && opts?.belowMin && (whole(content.heightPx - PAGE_BAR_PX) < 1 || content.widthPx + FOLDER_CHROME.padXPx + 0.5 < 2 * PAGE_BAR_COMPACT.slotPx)) pageBar = false;
  const at = pageBar ? cells(content.heightPx - PAGE_BAR_PX) : full;
  const realRows = whole(content.heightPx - (pageBar ? PAGE_BAR_PX : 0));
  let p = pageLayout(f, at.cols, at.rows, at.fitRows, cx, px, pageBar ? page : 0);
  const scaled: TreeItem[] = [];
  const hidden: TreeItem[] = [];
  const slots: Slot[] = [];
  for (const x of p.slots) {
    if (x.open) {
      // An open folder's block is sized by the engine, not by its own size; it names what it draws smaller.
      if (x.open.inner.scaled?.length) scaled.push(...x.open.inner.scaled);
      slots.push(x);
      continue;
    }
    // A box stored below its minimum (narrower or shorter than one item — a one-size one too): the item is
    // drawn as big as the box's whole cells there, inside it, and named; where not even one whole cell is
    // left for it, it is not drawn at all (never at or past the box's edge) and named — never a silent clip.
    const room = Math.min(x.w, realCols - x.x, realRows - x.y);
    if (room < 1) { hidden.push(x.node); continue; }
    if (room < itemSpan(f, x.node)) scaled.push(x.node);
    slots.push(room < x.h ? { ...x, w: room, h: room } : x);
  }
  // A folder never draws no item (Task 38 fix round 2, the owner's ruling): a box drawn at its stored size on a
  // grid whose cells leave it not one whole cell for any item of this page (a Small box at its minimum below
  // about 1100 px) draws the page's first item scaled down to fit the box, named as drawn smaller; the rest
  // stay named as not shown, and the page bar reaches the other pages.
  if (slots.length === 0 && hidden.length > 0) {
    const first = hidden.shift()!;
    const roomPx = Math.min(content.widthPx, content.heightPx - (pageBar ? PAGE_BAR_PX : 0));
    // Never bigger than its room (review 2, M2): it stays inside the box, above the page bar.
    slots.push({ node: first, x: 0, y: 0, w: 1, h: 1, fitPx: Math.max(1, Math.floor(roomPx + 1e-9)) });
    scaled.push(first);
  }
  if (!pageBar && p.pages > 1) {
    // No page bar to reach the others: they are named too.
    const kids = f.folder.items;
    hidden.push(...kids.slice(p.end));
    p = { ...p, pages: 1, page: 0, starts: [0] };
  }
  return { ...p, slots, cols: at.cols, rows: at.rows, pageBar, scaled, hidden };
}

/** One item's place on a phone tab (phoneTabFlow), in the phone's cells. */
export interface PhoneSlot { node: unknown; x: number; y: number; w: number; h: number }

/**
 * A tab on a phone (ruling 7; Task 7: phones keep sizes): its items, in reading order, flow first-fit on
 * `cols` cells (phoneColumns), each keeping its span — a tile its placement's, a closed folder its square
 * at its size (its minimised placement) — so a Medium is a third of a 12-cell phone and a Large two thirds;
 * nothing is wider than the phone. An open folder on the tab (a box, `openRows` its stored height in
 * cells; null when closed) takes the full width on its own row, at that height, the first full rows free
 * at or after the items before it; the items after it flow on below it. An item with no readable placement
 * (drawn as a placeholder) keeps a Medium square, never dropped. The rule a folder's own flow uses
 * (flowFolder's `phone`), for many open boxes and their stored heights. A wide note (Task 108; `wideRows`
 * its height on the phone's cells, null for any other tile) takes the full width on its own row the same way.
 * Pi Zero: one pass, each item's search starting where the last one was placed.
 */
export function phoneTabFlow(
  nodes: unknown[], colsIn: number, openRows: (f: FolderItem) => number | null,
  wideRows: (t: TileItem, cols: number) => number | null = () => null
): { slots: PhoneSlot[]; rows: number } {
  const cols = Number.isFinite(colsIn) ? Math.max(1, Math.floor(colsIn)) : 1;
  const g = grid(cols), slots: PhoneSlot[] = [];
  const side = (v: unknown, dflt: number) => (typeof v === 'number' && Number.isFinite(v) && v >= 1 ? Math.floor(v) : dflt);
  let rows = 0, from = 0;
  for (const node of nodes) {
    const n = node as { kind?: unknown; placement?: { w?: unknown; h?: unknown } } | null;
    const open =
      n?.kind === 'folder' && n.placement ? openRows(node as FolderItem)
      : n && n.kind !== 'folder' && n.placement ? wideRows(node as TileItem, cols)
      : null;
    let s: PhoneSlot;
    if (open !== null && open !== undefined) {
      const h = side(open, 1);
      // Its own row: the first full row free at or after the items before it.
      let y = Math.ceil(from / cols);
      while (!g.free(0, y, cols, h)) y++;
      s = { node, x: 0, y, w: cols, h };
      from = (y + 1) * cols;
    } else {
      // Its span: a tile its Size's square (a tile is placed by its corner only; a wide note keeps its own box: tabSpan),
      // a closed folder its square at its Size (its placement is its open box). An item with no readable
      // placement keeps a Medium square.
      const ok = !!n?.placement && typeof n.placement === 'object';
      const span = !ok ? { w: MEDIUM_SQUARE, h: MEDIUM_SQUARE }
        : n!.kind === 'folder' ? { w: sizeSpan((n as { size?: unknown }).size), h: sizeSpan((n as { size?: unknown }).size) }
        : tabSpan(n as TileItem);
      const w = Math.min(cols, side(span.w, MEDIUM_SQUARE));
      const h = ok ? side(span.h, MEDIUM_SQUARE) : Math.min(cols, MEDIUM_SQUARE);
      const at = g.find(w, h, from);
      s = { node, x: at.x, y: at.y, w, h };
      from = at.idx + 1;
    }
    g.take(s.x, s.y, s.w, s.h);
    slots.push(s);
    rows = Math.max(rows, s.y + s.h);
  }
  return { slots, rows };
}

/** A Medium's side in cells: an unreadable tab item's placeholder on a phone. */
const MEDIUM_SQUARE = sizeSpan('medium');
