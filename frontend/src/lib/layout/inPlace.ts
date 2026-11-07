import type { FolderNode, LayoutNode, Placement } from '../types/layout';
import { NESTED_CHROME_CELLS, PAGE_BAR_PX, folderPage, folderPaging, sizeSpan } from './geometry';

/**
 * Folders open in place: an open folder's items flow on its parent's cells, and a folder open inside
 * it becomes a block among them, drawn where its closed square was. The prototype's Grid, wantCols,
 * flow and block (design: 2026-11-05 folders in place). Pure: positions are in the parent's cells.
 */

/** How a folder's items are sized: each its own `size`, or all at the folder's `contentSize` (3.1's one size). */
export type ItemSizing = 'own' | 'one';

/** A folder's item sizing; missing or unknown is 'one'. */
export function itemSizingOf(f: FolderNode): ItemSizing {
  return f.itemSizing === 'own' ? 'own' : 'one';
}

/** The cells an item spans each way inside `parent` (an unreadable child, drawn as a placeholder, as Medium). */
export function itemSpan(parent: FolderNode, item: LayoutNode): number {
  return sizeSpan(itemSizingOf(parent) === 'own' ? (item as { size?: unknown } | null)?.size : parent.contentSize);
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
export interface OpenBlock { cols: number; innerCols: number; rows: number; inner: FlowResult; paged?: BlockPaging }
/** One item's square (or an open folder's block) in its parent's cells. */
export interface Slot { node: LayoutNode; x: number; y: number; w: number; h: number; open?: OpenBlock }
/**
 * A folder's layout: its slots in item order, the rows used, whether an open folder (at any depth) got
 * fewer columns than it wants, and whether one (at any depth) could not open whole here — too narrow
 * for its padding and its biggest item (then a page takes it: layout's `fitRows`).
 */
export interface FlowResult {
  slots: Slot[]; rows: number; squeezed: boolean; blocked: boolean;
  /** A paged open level's items wider than its page, drawn as wide as it and named by the box. */
  scaled?: LayoutNode[];
}

export type OpenOf = (f: FolderNode) => string | null;
/** The page an open folder that pages its own items shows (openInPlace: this browser's view; 0 = the first). */
export type PageOf = (f: FolderNode) => number;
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
    find(w: number, h: number, from: number) {
      for (let idx = Math.max(0, from); ; idx++) {
        const x = idx % cols, y = Math.floor(idx / cols);
        if (free(x, y, w, h)) return { x, y, idx };
      }
    }
  };
}

/** How many levels are open from this slot down (0: not an open block). */
function openLevels(sl: Slot): number {
  let n = 0;
  for (let cur: Slot | undefined = sl; cur?.open; cur = cur.open.inner.slots.find((x) => x.open)) n++;
  return n;
}

/** The index of f's open child folder, or -1. */
function openChild(f: FolderNode, openOf: OpenOf): number {
  const id = openOf(f);
  return id === null ? -1 : f.content.children.findIndex((c) => c?.kind === 'folder' && c.id === id);
}

/** A positive cell size, or 0 (unmeasurable: no chrome is counted). */
const cellOf = (px: number) => (Number.isFinite(px) && px > 0 ? px : 0);

// An open block's chrome is whole cells (ruling E: it scales with the cells), so every one of these is
// the same at every screen width; `_px` is kept for the call sites' symmetry only.
/** The cells of its own an open block of `c` parent cells holds across: its width less its chrome. */
function innerColsOf(c: number, _px: number): number {
  return Math.max(0, c - NESTED_CHROME_CELLS);
}
/** The parent cells across that hold `inner` cells of its own and its chrome. */
function blockColsFor(inner: number, _px: number): number {
  return inner + NESTED_CHROME_CELLS;
}
/** The parent rows a block takes for `inner` rows of its own: its bar and padding (one cell) and those rows. */
function blockRowsFor(inner: number, _px: number): number {
  return inner + NESTED_CHROME_CELLS;
}

/**
 * One flowFolder or wantCols call's inputs and memos. Within a call a folder's block on c cells, and its
 * want, never change, so each is worked out once: without this, every candidate width and row re-lays out
 * the whole open chain below (exponential in nesting depth). Every level is on the same cells (R6), so a
 * folder's work is bounded by its widths, never by its depth (Pi Zero).
 */
interface Ctx {
  openOf: OpenOf;
  pageOf: PageOf;
  phone: boolean;
  blocks: Map<FolderNode, Map<string, OpenBlock>>;
  wants: Map<FolderNode, number>;
  mins: Map<FolderNode, number>;
  /** Only the pages are wanted (pagedFolder's page bar test): a block that pages its items is not laid out inside. */
  shallow?: boolean;
}

const ctxOf = (openOf: OpenOf, phone: boolean, pageOf: PageOf = firstPage): Ctx => ({
  openOf, pageOf, phone, blocks: new Map(), wants: new Map(), mins: new Map()
});

/**
 * The narrowest block (parent cells) that opens n whole: its padding around its biggest item, and around
 * the narrowest block of the folder open inside it (so a level is never placed too narrow for the levels
 * inside it to open).
 */
function minCols(n: FolderNode, cx: Ctx, px: number): number {
  const known = cx.mins.get(n);
  if (known !== undefined) return known;
  cx.mins.set(n, Infinity); // a cycle (never in a tree) can't recurse
  const k = openChild(n, cx.openOf);
  const inner = Math.max(2, ...n.content.children.map((c) => itemSpan(n, c)), k < 0 ? 0 : minCols(n.content.children[k] as FolderNode, cx, px));
  const w = blockColsFor(inner, px);
  cx.mins.set(n, w);
  return w;
}

/**
 * The columns (cells) an open folder would like: its items at least as wide as tall, wide enough for its
 * biggest item, widened so a folder open inside it gets what it would like too, plus its side padding.
 */
export function wantCols(f: FolderNode, openOf: OpenOf, cellPx: number): number {
  return want(f, ctxOf(openOf, false), cellOf(cellPx));
}

/** f's want on cells of `px` (memoised: every level is on the same cells). */
function want(f: FolderNode, cx: Ctx, px: number): number {
  const known = cx.wants.get(f);
  if (known !== undefined) return known;
  // As for same-size items: rows = floor(√n), items per row = ceil(n / rows) (5 items: 3 x 2,
  // 3 items: 3 x 1), measured with the items' average size.
  const kids = f.content.children;
  const spans = kids.map((c) => itemSpan(f, c));
  const n = Math.max(1, spans.length);
  const perRow = Math.ceil(n / Math.max(1, Math.floor(Math.sqrt(n))));
  const avg = spans.length ? spans.reduce((a, s) => a + s, 0) / spans.length : sizeSpan('medium');
  const base = Math.max(...spans, 2, Math.ceil(perRow * avg));
  const k = openChild(f, cx.openOf);
  const inner = k < 0 ? base : Math.max(base, layout(f, base, cx, px, true).slots[k].x + want(kids[k] as FolderNode, cx, px));
  const w = blockColsFor(inner, px);
  cx.wants.set(f, w);
  return w;
}

/**
 * Lay out folder f's items on `cols` cells, first-fit in item order. The open folder (openOf) starts
 * where its closed square would be, at the widest width from its want down to its biggest item that
 * is free there (otherwise the next row, from the left); items after it fill the free spaces around it.
 * `phone`: an open folder takes the full width, on the first free full row.
 * `fitRows`: the rows of the page it is drawn on (a box's page, or the page of an open folder that pages
 * its own items). The open folder is then drawn whole only where it fits that page (batch D, Ruling D:
 * a box is never drawn bigger, nothing is squeezed to fit): its places are its square and each later row
 * from the left (wider blocks too), and of those that fit the page with every level open at its want
 * (or the room there), its own square wins, else the first in reading order. No such
 * place after the items before it: it starts the next page (its slot is put below the page, and
 * pageFolder cuts there). The first item on its page and still too big: it takes the whole page (full
 * width, the page's rows) and pages its own items (OpenBlock.paged), by the same rule at every depth.
 */
export function flowFolder(
  f: FolderNode, cols: number, openOf: OpenOf, cellPx: number, opts?: { phone?: boolean; fitRows?: number; pageOf?: PageOf }
): FlowResult {
  const fit = opts?.fitRows;
  return layout(f, cols, ctxOf(openOf, !!opts?.phone, opts?.pageOf), cellOf(cellPx), false, Infinity, fit !== undefined && Number.isFinite(fit) ? Math.max(1, Math.floor(fit)) : Infinity);
}

/**
 * flowFolder on cells of `px`; closedOnly lays f out as if nothing in it were open. `stopBelow`
 * (pageFolder): stop after the first item that ends below that many rows (the items after it are on a
 * later page).
 */
function layout(
  f: FolderNode, colsIn: number, cx: Ctx, px: number, closedOnly: boolean, stopBelow = Infinity, fitRows = Infinity
): FlowResult {
  const { phone } = cx;
  const cols = Number.isFinite(colsIn) ? Math.max(1, Math.floor(colsIn)) : 1;
  const g = grid(cols), slots: Slot[] = [];
  const k = closedOnly ? -1 : openChild(f, cx.openOf);
  let rows = 0, squeezed = false, blocked = false, from = 0;
  const put = (s: Slot) => { g.take(s.x, s.y, s.w, s.h); slots.push(s); rows = Math.max(rows, s.y + s.h); };
  const kids = f.content.children;
  const inBox = Number.isFinite(fitRows);
  for (let i = 0; i < kids.length && rows <= stopBelow; i++) {
    const node = kids[i];
    const s = Math.min(itemSpan(f, node), cols);
    const at = g.find(s, s, from);
    if (i !== k) { put({ node, x: at.x, y: at.y, w: s, h: s }); from = at.idx + 1; continue; }
    const n = node as FolderNode;
    // The narrowest block that holds its padding and its biggest item at its size, and the levels open inside it.
    const biggest = Math.max(2, ...n.content.children.map((c) => itemSpan(n, c)));
    const minW = phone ? cols : minCols(n, cx, px);
    if (minW > cols) {
      if (!inBox) {
        // Too narrow here to open whole (an inner level drawn whole): its square, and the level above
        // knows (blocked), so that place is never taken where a page can do better.
        blocked = true; put({ node, x: at.x, y: at.y, w: s, h: s }); from = at.idx + 1; continue;
      }
      // On a page narrower than its biggest item: the first on its page takes the whole page (its items
      // too big for it are drawn smaller and named, as a box's are); otherwise it starts the next page.
      if (slots.length > 0) { put({ node, x: 0, y: Math.max(rows, fitRows), w: s, h: s }); break; }
      put({ node, x: 0, y: 0, w: cols, h: fitRows, open: pagedBlock(n, cols, fitRows, cx, px) });
      from = cols;
      continue;
    }
    const wantW = phone ? cols : Math.max(minW, want(n, cx, px));
    // Every block is at least `low` rows (its bar and padding, and its biggest item): a width already
    // blocked within those rows is passed over without solving its block (and the open chain below it).
    const low = blockRowsFor(biggest, px);
    /**
     * At (x, y): the widest width from wantW down that is free with the rows its block needs. A block
     * narrower than c is never shorter, so when c's block meets something `run` cells in, every width
     * above `run` would too: the search jumps straight to `run` (each width is solved once, memoised).
     */
    const widestAt = (x: number, y: number): Slot | null => {
      let c = Math.min(wantW, cols - x);
      while (c >= minW) {
        const pre = g.run(x, y, c, low);
        if (pre < c) { c = pre; continue; }
        const b = block(n, c, cx, px);
        const run = g.run(x, y, c, b.rows);
        if (run >= c) return { node, x, y, w: c, h: b.rows, open: b };
        c = run;
      }
      return null;
    };
    let placed: Slot;
    if (!inBox) {
      // No page height (an open level drawn whole inside a block, or no limit asked): the prototype's
      // place — the first free one from its own square on, then the next rows from the left. At x = 0
      // past every taken row, a minW-wide block is free, so it ends.
      let y = at.y, x = phone ? 0 : at.x, found: Slot | null = null;
      while (!(found = widestAt(x, y))) { x = 0; y += 1; }
      placed = found;
    } else {
      // On a page (`fitRows` is its rows). The places are its own square, then each later row from the
      // left down to the first row below every item before it: every row past that is the same empty
      // row, only lower, so none is ever better (the work is bounded by the items before it, never by
      // the page's height — Pi Zero). At each place: the widest block from its want down that is free
      // there and — when that one is its want (nothing cut it) — each wider block that is the narrowest
      // of its height (blocks only get shorter as they widen; each found by a binary search on width).
      const places: Slot[] = [];
      // Blocks only get shorter as they widen: when even the page's full width, from its top, is
      // taller than the page, no place on it can hold the block whole, and none is searched (each level
      // of a deep chain bigger than its page is then solved at one width — Pi Zero).
      const room = phone || block(n, cols, cx, px).rows <= fitRows;
      for (let y = at.y; room; y++) {
        const x = phone || y > at.y ? 0 : at.x;
        const sl = widestAt(x, y);
        if (sl) {
          places.push(sl);
          if (!phone && sl.w === Math.min(wantW, cols - x)) {
            const free = g.run(x, y, cols - x, low);
            let w0 = sl.w, h0 = sl.h;
            while (w0 < free) {
              // The narrowest width past w0 whose block is shorter than h0 (none: done).
              let lo = w0 + 1, hi = free, found = 0;
              while (lo <= hi) {
                const mid = (lo + hi) >> 1;
                if (block(n, mid, cx, px).rows < h0) { found = mid; hi = mid - 1; } else lo = mid + 1;
              }
              if (!found) break;
              const bw = block(n, found, cx, px);
              if (g.run(x, y, found, bw.rows) >= found) places.push({ node, x, y, w: found, h: bw.rows, open: bw });
              w0 = found;
              h0 = bw.rows;
            }
          }
        }
        if (y >= rows) break;
      }
      // Which one (batch D). Whole = it fits the page at its want or the page's full width (never
      // narrowed to squeeze in beside the items before it) and every level inside opens. Of the whole
      // places its own square wins (the prototype draws it where its tile was); otherwise the first in
      // reading order (then nearer its want).
      const wantHere = Math.min(wantW, cols);
      const whole = (sl: Slot) => sl.y + sl.h <= fitRows && sl.w >= wantHere && !sl.open!.inner.blocked;
      const fits = places.filter(whole);
      if (fits.length > 0) {
        const ownSquare = fits[0] === places[0] && places[0].x === at.x && places[0].y === at.y ? places[0] : null;
        const better = (p: Slot, q: Slot): boolean => {
          const d = [
            (p === ownSquare ? 1 : 0) - (q === ownSquare ? 1 : 0),
            q.y - p.y,
            q.x - p.x,
            q.w - p.w
          ];
          for (const v of d) if (Math.abs(v) > 1e-9) return v > 0;
          return false;
        };
        placed = fits.reduce((best, sl) => (better(sl, best) ? sl : best));
      } else if (slots.length > 0) {
        // It does not fit whole after the items before it: it starts the next page (they stay).
        put({ node, x: 0, y: Math.max(rows, fitRows), w: s, h: s });
        break;
      } else {
        // First on its page and bigger than the page: the whole page, paging its own items.
        placed = { node, x: 0, y: 0, w: cols, h: fitRows, open: pagedBlock(n, cols, fitRows, cx, px) };
      }
    }
    if (placed.w < wantW || placed.open!.inner.squeezed) squeezed = true;
    if (placed.open!.inner.blocked) blocked = true;
    put(placed);
    // The items after it flow on from the block's place (option B): the first free cell after it.
    from = placed.y * cols + placed.x + placed.w;
  }
  return { slots, rows: Math.max(rows, 2), squeezed, blocked };
}

/**
 * An open folder's block on c parent cells of `px`: its items at their size (R6) on its inner cells,
 * and the rows its bar, padding and items take. Each (folder, c) is solved once (Pi Zero).
 */
function block(n: FolderNode, c: number, cx: Ctx, px: number): OpenBlock {
  let memo = cx.blocks.get(n);
  if (!memo) cx.blocks.set(n, (memo = new Map()));
  const key = `${c}`;
  const known = memo.get(key);
  if (known) return known;
  const ic = innerColsOf(c, px);
  const inner = layout(n, ic, cx, px, false);
  const b = { cols: c, innerCols: ic, rows: blockRowsFor(inner.rows, px), inner };
  memo.set(key, b);
  return b;
}

/**
 * An open folder bigger than a whole page of its parent (batch D): it takes that page — c x rows parent
 * cells — and pages its own items, as a box does, its items at their size (R6), its page arrows in its
 * own bar when there is more than one page, and the page shown this browser's (cx.pageOf, clamped). A
 * folder open inside it follows the same rule on its page. In a page too short or narrow for one of its
 * items (only in a box below its minimum: old data, never reachable by the handles), that item is drawn as
 * big as the page and named — never clipped silently; its bar always shows.
 */
function pagedBlock(n: FolderNode, c: number, rows: number, cx: Ctx, px: number): OpenBlock {
  const ic = innerColsOf(c, px);
  if (cx.shallow) {
    return { cols: c, innerCols: ic, rows, inner: { slots: [], rows: 1, squeezed: false, blocked: false }, paged: { pages: 1, page: 0, start: 0, end: 0, starts: [0], pageBar: false } };
  }
  let memo = cx.blocks.get(n);
  if (!memo) cx.blocks.set(n, (memo = new Map()));
  const page = cx.pageOf(n);
  const key = `paged|${c}|${rows}|${page}`;
  const known = memo.get(key);
  if (known) return known;
  const r = Math.max(1, rows - NESTED_CHROME_CELLS);
  const p = pageLayout(n, Math.max(1, ic), r, r, cx, px, page);
  // Backstop (never reached in a box at or above its minimum, which screenGrowth keeps so on every
  // screen — ruling F): a page narrower or shorter than an item draws it as wide / tall as the page, and
  // names it, as a box's own are (FlowResult.scaled) — never a silent clip. A folder open inside names its own.
  const clamped: LayoutNode[] = [];
  const slots = p.slots.map((x) => {
    if (x.open) {
      clamped.push(...(x.open.inner.scaled ?? []));
      return x;
    }
    const side = Math.min(x.w, r);
    if (side < itemSpan(n, x.node)) clamped.push(x.node);
    return side < x.h ? { ...x, w: side, h: side } : x;
  });
  const b: OpenBlock = {
    cols: c, innerCols: ic, rows,
    inner: { slots, rows: r, squeezed: false, blocked: false, ...(clamped.length ? { scaled: clamped } : {}) },
    paged: { pages: p.pages, page: p.page, start: p.start, end: p.end, starts: p.starts, pageBar: p.pages > 1 }
  };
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
function pageLayout(f: FolderNode, cols: number, rows: number, fitR: number, cx: Ctx, px: number, page: number): FolderPage {
  const whole = (v: number) => (Number.isFinite(v) ? Math.max(1, Math.floor(v)) : 1);
  const c = whole(cols), r = whole(rows), fr = Math.max(r, whole(fitR));
  const kids = f.content.children;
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
    const slice = { ...f, content: { ...f.content, children: kids.slice(s, s + chunk) } };
    const withOpen = ko >= s && ko < s + chunk;
    const lay = layout(slice, c, deep ? cx : shallow, px, false, withOpen ? fr : r, withOpen ? fr : Infinity);
    let k = lay.slots.findIndex((x) => x.y + x.h > (x.open ? fr : r));
    if (k < 0) k = lay.slots.length;
    return lay.slots.slice(0, Math.max(1, k));
  };
  for (let s = 0; s < kids.length; ) {
    const sl = pageAt(s, starts.length === asked);
    starts.push(s);
    shown.push(sl);
    s += sl.length;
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
  f: FolderNode, cols: number, rows: number, openOf: OpenOf, cellPx: number, page: number, opts?: { fitRows?: number; pageOf?: PageOf }
): FolderPage {
  return pageLayout(f, cols, rows, opts?.fitRows ?? rows, ctxOf(openOf, false, opts?.pageOf), cellOf(cellPx), page);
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
 * folder says so. A one-size folder's box always holds one item, so it never scales.
 */
export function pagedFolder(
  f: FolderNode, content: { widthPx: number; heightPx: number }, cellPx: number, openOf: OpenOf, page: number, pageOf?: PageOf
): FolderPage & { cols: number; rows: number; pageBar: boolean; scaled: LayoutNode[] } {
  const fit = (px: number) => (cellPx > 0 && Number.isFinite(px) && px > 0 ? Math.max(1, Math.floor(px / cellPx + 1e-9)) : 1);
  const cells = (heightPx: number) => {
    if (itemSizingOf(f) === 'own') return { cols: fit(content.widthPx), rows: fit(heightPx), fitRows: fit(heightPx) };
    const g = folderPage({ widthPx: content.widthPx, heightPx }, f.contentSize, cellPx);
    const s = sizeSpan(f.contentSize);
    // With a folder open inside, its block may use every whole cell of the width (fix round 1: the
    // minimum counts them). Its items keep 3.1's places: a row of the wider grid still holds perRow of
    // them (it is less than one item wider), so only the block sees the extra cells.
    const cols = openChild(f, openOf) >= 0 ? Math.max(g.perRow * s, fit(content.widthPx)) : g.perRow * s;
    return { cols, rows: g.rowsPerPage * s, fitRows: fit(heightPx) };
  };
  const cx = ctxOf(openOf, false, pageOf);
  const px = cellOf(cellPx);
  // Whether it pages (and so has a page bar) is found first without laying out inside a folder that
  // pages its own items; the page shown is then laid out once, at the height that leaves (Pi Zero).
  const full = cells(content.heightPx);
  const pageBar = pageLayout(f, full.cols, full.rows, full.fitRows, { ...cx, shallow: true }, px, page).pages > 1;
  const at = pageBar ? cells(content.heightPx - PAGE_BAR_PX) : full;
  const p = pageLayout(f, at.cols, at.rows, at.fitRows, cx, px, page);
  const scaled: LayoutNode[] = [];
  const slots = p.slots.map((x) => {
    if (x.open) {
      // An open folder's block is sized by the engine, not by its own size; it names what it draws smaller.
      if (x.open.inner.scaled?.length) scaled.push(...x.open.inner.scaled);
      return x;
    }
    const side = Math.min(x.w, at.rows);
    if (side < itemSpan(f, x.node)) scaled.push(x.node);
    return side < x.h ? { ...x, w: side, h: side } : x;
  });
  return { ...p, slots, cols: at.cols, rows: at.rows, pageBar, scaled };
}

/**
 * True when a box's content (px) can't show one of its items at all (Folder's "Too small to show its
 * contents" note replaces its page): a one-size folder by 3.1's folderPaging rule, an own-size one below
 * one cell.
 */
export function boxTooSmall(f: FolderNode, content: { widthPx: number; heightPx: number }, cellPx: number, page: number): boolean {
  const n = Array.isArray(f.content?.children) ? f.content.children.length : 0;
  if (itemSizingOf(f) !== 'own') return folderPaging(content, f.contentSize, cellPx, n, page).tooSmall;
  return content.widthPx + 0.5 < cellPx || content.heightPx + 0.5 < cellPx;
}
