import type { FolderNode, LayoutNode, Placement } from '../types/layout';
import {
  NESTED_CHROME, PAGE_BAR_PX, folderPage, folderPaging, nodeBox, openFolderContentBox, sizeSpan, type ContainerMetrics
} from './geometry';
import { boxNotes, notesHeightPx } from './folderNotes';

/**
 * Folders open in place: an open folder's items flow on its parent's cells, and a folder open inside
 * it becomes a block among them, drawn where its closed square was. The prototype's Grid, wantCols,
 * flow and block (design: 2026-11-05 folders in place). Pure: positions are in the parent's cells.
 */

/** How a folder's items are sized: each its own `size`, or all at the folder's `contentSize` (3.1's one size). */
export type ItemSizing = 'own' | 'one';

/** An open block's items never draw smaller than this share of a cell; otherwise the block gains a row. */
export const MIN_SHRINK = 0.75;

/** A folder's item sizing; missing or unknown is 'one'. */
export function itemSizingOf(f: FolderNode): ItemSizing {
  return f.itemSizing === 'own' ? 'own' : 'one';
}

/** The cells an item spans each way inside `parent` (an unreadable child, drawn as a placeholder, as Medium). */
export function itemSpan(parent: FolderNode, item: LayoutNode): number {
  return sizeSpan(itemSizingOf(parent) === 'own' ? (item as { size?: unknown } | null)?.size : parent.contentSize);
}

/** An open folder's block: `cols` x `rows` parent cells, its items drawn at `frac` of a cell, laid out as `inner`. */
export interface OpenBlock { cols: number; rows: number; frac: number; inner: FlowResult }
/** One item's square (or an open folder's block) in its parent's cells. */
export interface Slot { node: LayoutNode; x: number; y: number; w: number; h: number; open?: OpenBlock }
/**
 * A folder's layout: its slots in item order, the rows used, whether an open folder (at any depth) got
 * fewer columns than it wants, and whether one (at any depth) could not open at all here — too narrow
 * for its chrome at MIN_SHRINK or for its biggest item — so it is drawn as its square and the box says so.
 */
export interface FlowResult { slots: Slot[]; rows: number; squeezed: boolean; blocked: boolean }

export type OpenOf = (f: FolderNode) => string | null;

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

/** The share of a cell the items keep across `c` cells once the block's side padding is taken off. */
function widthFrac(c: number, px: number): number {
  return px > 0 ? (c * px - NESTED_CHROME.padXPx) / (c * px) : 1;
}

/** The fewest cells an open block can be across and still draw its items at MIN_SHRINK or more. */
function chromeCols(px: number): number {
  let c = 2;
  while (widthFrac(c, px) < MIN_SHRINK) c++;
  return c;
}

/**
 * One flowFolder or wantCols call's inputs and memos. Within a call a folder's block on c cells at a
 * cell size, and its want at a cell size, never change, so each is worked out once: without this,
 * every candidate width and row re-lays out the whole open chain below (exponential in nesting depth).
 * Every open level is worked out at ITS OWN drawn cell (its parent's cell x the parent block's frac),
 * so a folder open inside an open folder fits the block it is drawn in, at every depth.
 */
interface Ctx {
  openOf: OpenOf;
  phone: boolean;
  /** The tab cell (px) the cell ladder hangs from. */
  rootPx: number;
  blocks: Map<FolderNode, Map<string, OpenBlock>>;
  wants: Map<FolderNode, Map<string, number>>;
}

const ctxOf = (openOf: OpenOf, phone: boolean, rootPx: number): Ctx => ({
  openOf, phone, rootPx: cellOf(rootPx), blocks: new Map(), wants: new Map()
});

/**
 * The cell ladder: an open level's items are drawn on cells of rootPx x CELL_STEP^k (k a whole number),
 * the largest step at or below the cell wanted. However the levels above chose their widths, a level is
 * only ever solved for cells on this ladder (a few dozen at most, between the tab cell and the smallest
 * a level can be), so the memo below bounds the work per folder: total cost is linear in depth x items,
 * never exponential in depth (Pi Zero). A step costs at most 2 % of a cell.
 */
const CELL_STEP = 0.98;
const LOG_STEP = Math.log(CELL_STEP);
/** The ladder index of the largest ladder cell at or below `q` (q > 0), and that cell. */
function ladder(rootPx: number, q: number): { k: number; px: number } {
  const k = Math.max(0, Math.ceil(Math.log(q / rootPx) / LOG_STEP - 1e-9));
  return { k, px: rootPx * CELL_STEP ** k };
}
/** The smallest ladder cell at or above `q`. */
function ladderUp(rootPx: number, q: number): number {
  const k = Math.max(0, Math.floor(Math.log(q / rootPx) / LOG_STEP + 1e-9));
  return rootPx * CELL_STEP ** k;
}

/**
 * The columns (cells) an open folder would like: at least as wide as tall, wide enough for its biggest
 * item and its chrome, and widened so a folder open inside it gets what it would like too.
 */
export function wantCols(f: FolderNode, openOf: OpenOf, cellPx: number): number {
  return want(f, ctxOf(openOf, false, cellPx), cellOf(cellPx));
}

/**
 * f's want on cells of `px`. It depends on the cell through chromeCols(px) and, for a folder open inside
 * it, through that folder's want at px x MIN_SHRINK (and so on down the open chain), so it is memoised by
 * the cell itself (rounded): a folder is asked at the cells of its own level's layouts, a bounded few.
 */
function want(f: FolderNode, cx: Ctx, px: number): number {
  let byPx = cx.wants.get(f);
  if (!byPx) cx.wants.set(f, (byPx = new Map()));
  const memoKey = px.toFixed(4);
  const known = byPx.get(memoKey);
  if (known !== undefined) return known;
  const chrome = chromeCols(px);
  // As for same-size items: rows = floor(√n), items per row = ceil(n / rows) (5 items: 3 x 2,
  // 3 items: 3 x 1), measured with the items' average size.
  const kids = f.content.children;
  const spans = kids.map((c) => itemSpan(f, c));
  const n = Math.max(1, spans.length);
  const perRow = Math.ceil(n / Math.max(1, Math.floor(Math.sqrt(n))));
  const avg = spans.length ? spans.reduce((a, s) => a + s, 0) / spans.length : sizeSpan('medium');
  const base = Math.max(...spans, 2, Math.ceil(perRow * avg), chrome);
  const k = openChild(f, cx.openOf);
  // A folder open inside it is drawn on f's cells, never smaller than MIN_SHRINK of px: asked there, its
  // want counts all the columns its own chrome can need (a smaller cell needs more), so a deep chain is
  // given room to open at every level (it may ask a column more than it needs: a roomy box has it).
  const w = k < 0 ? base : Math.max(base, layout(f, base, cx, px, true).slots[k].x + want(kids[k] as FolderNode, cx, px * MIN_SHRINK));
  byPx.set(memoKey, w);
  return w;
}

/**
 * Lay out folder f's items on `cols` cells, first-fit in item order. The open folder (openOf) starts
 * where its closed square would be, at the widest width from its want down to its biggest item that
 * is free there (otherwise the next row, from the left); items after it fill the free spaces around it.
 * `phone`: an open folder takes the full width, on the first free full row.
 * `fitRows`: the rows of the box it is drawn in (pagedFolder). The open folder's places are then its
 * square and each later row from the left (wider blocks too), and it takes the best of them: a whole
 * block (every level open, nothing squeezed) within the box, then whole with the box drawn taller, then
 * squeezed (in the box, then growing), then blocked; within a tier its own square when whole there,
 * else more levels, unsqueezed, the larger shrink, fewer rows, reading order last. So a narrow gap
 * beside the items before it never wins over a whole block below, and more height never does worse.
 */
export function flowFolder(
  f: FolderNode, cols: number, openOf: OpenOf, cellPx: number, opts?: { phone?: boolean; fitRows?: number }
): FlowResult {
  const fit = opts?.fitRows;
  return layout(f, cols, ctxOf(openOf, !!opts?.phone, cellPx), cellOf(cellPx), false, Infinity, fit !== undefined && Number.isFinite(fit) ? fit : Infinity);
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
  for (let i = 0; i < kids.length && rows <= stopBelow; i++) {
    const node = kids[i];
    const s = Math.min(itemSpan(f, node), cols);
    const at = g.find(s, s, from);
    if (i !== k) { put({ node, x: at.x, y: at.y, w: s, h: s }); from = at.idx + 1; continue; }
    const n = node as FolderNode;
    // The narrowest block that draws its chrome at MIN_SHRINK and its biggest item whole. Narrower than
    // that here, it cannot open: it stays its square (nothing is drawn smaller or clipped) and is said.
    const minW = phone ? cols : Math.max(2, ...n.content.children.map((c) => itemSpan(n, c)), chromeCols(px));
    if (minW > cols) { blocked = true; put({ node, x: at.x, y: at.y, w: s, h: s }); from = at.idx + 1; continue; }
    const wantW = phone ? cols : Math.max(minW, want(n, cx, px));
    // Every block is at least `low` rows (its bar and padding, and its biggest item at MIN_SHRINK): a
    // width already blocked within those rows is passed over without solving its block (and the open
    // chain below it), so a deep chain is solved only for the widths that can really be used.
    const biggest = Math.max(2, ...n.content.children.map((c) => itemSpan(n, c)));
    const low = px > 0 ? Math.ceil((NESTED_CHROME.titlePx + NESTED_CHROME.padYPx) / px + MIN_SHRINK * biggest - 1e-9) : biggest;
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
    if (!Number.isFinite(fitRows)) {
      // No box height (an open level inside a block, or no limit asked): the prototype's place — the
      // first free one from its own square on, then the next rows from the left. At x = 0 past every
      // taken row, a minW-wide block is free, so it ends.
      let y = at.y, x = phone ? 0 : at.x, found: Slot | null = null;
      while (!(found = widestAt(x, y))) { x = 0; y += 1; }
      placed = found;
    } else {
      // In a box (pagedFolder: `fitRows` is its rows). The places are its own square, then each later
      // row from the left down to the first row below every item before it: every row past that is the
      // same empty row, only lower, so none is ever better (the work is bounded by the items before it,
      // never by the box's height — Pi Zero). At each place: the widest block from its want down that is
      // free there and — when that one is its want (nothing cut it) — each wider block that is the
      // narrowest of its height (blocks only get shorter as they widen; each found by a binary search on
      // width). The places never depend on the box's height, only which of them fit it does.
      const places: Slot[] = [];
      for (let y = at.y; ; y++) {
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
      // Which one (batch C rulings). Whole = every level inside opens and nothing is squeezed; a whole
      // place beats everything. Tiers: whole in the box; whole with the box growing; squeezed in the
      // box; squeezed with growth; blocked in the box; the rest. So it is squeezed only when no whole
      // place exists at all, and as the places never depend on the box's height, a taller box never
      // does worse. Within a tier its own square wins when it is whole there (the prototype draws it
      // where its tile was); otherwise: more levels open, unsqueezed, the larger shrink frac (wider),
      // fewer rows, reading order last (then nearer its want).
      const fitsBox = (sl: Slot) => sl.y + sl.h <= fitRows;
      const opens = (sl: Slot) => !sl.open!.inner.blocked;
      const squeezedAt = (sl: Slot) => sl.w < wantW || sl.open!.inner.squeezed || sl.open!.frac < MIN_SHRINK;
      const whole = (sl: Slot) => opens(sl) && !squeezedAt(sl);
      const tier = (sl: Slot) => (whole(sl) ? 0 : opens(sl) ? 2 : 4) + (fitsBox(sl) ? 0 : 1);
      const ownSquare = places[0].x === at.x && places[0].y === at.y && whole(places[0]) ? places[0] : null;
      const better = (p: Slot, q: Slot): boolean => {
        const d = [
          tier(q) - tier(p),
          (p === ownSquare ? 1 : 0) - (q === ownSquare ? 1 : 0),
          openLevels(p) - openLevels(q),
          (squeezedAt(q) ? 1 : 0) - (squeezedAt(p) ? 1 : 0),
          p.open!.frac - q.open!.frac,
          q.y + q.h - (p.y + p.h),
          q.y - p.y,
          q.x - p.x,
          q.w - p.w
        ];
        for (const v of d) if (Math.abs(v) > 1e-9) return v > 0;
        return false;
      };
      placed = places.reduce((best, sl) => (better(sl, best) ? sl : best));
    }
    if (placed.w < wantW || placed.open!.inner.squeezed || placed.open!.frac < MIN_SHRINK) squeezed = true;
    if (placed.open!.inner.blocked) blocked = true;
    put(placed);
    // The items after it flow on from the block's place (option B): the first free cell after it.
    from = placed.y * cols + placed.x + placed.w;
  }
  return { slots, rows: Math.max(rows, 2), squeezed, blocked };
}

/**
 * An open folder's block on c parent cells of `px`: its own layout, worked out at the cell its items are
 * drawn at (px x frac, a cell on the ladder), and how much its cells shrink to fit the bar and padding
 * (NESTED_CHROME). Never below MIN_SHRINK of a parent cell (layout only opens a block at least
 * chromeCols wide): otherwise the block gains a row. The cell is decided BEFORE the block's own layout:
 * what the width allows and, for the innermost open level only, what the height allows for its items
 * (laid out closed, which is exact there). A level with a folder open inside keeps its width's cell
 * and gains rows, so cells do not shrink level after level down a chain, and a roomier box (wider
 * blocks) never opens fewer levels. Its items are then laid out once, at that cell, and the block takes
 * the rows they need there. So the result always fits — cols x px holds the padding and cols cells at
 * px x frac, rows x px the bar, padding and inner rows — and each (folder, c, cell) is solved once, with
 * ONE layout below it (Pi Zero).
 */
function block(n: FolderNode, c: number, cx: Ctx, px: number): OpenBlock {
  let memo = cx.blocks.get(n);
  if (!memo) cx.blocks.set(n, (memo = new Map()));
  // Cells come from the ladder; the key is rounded so one cell reached two ways is one entry.
  const key = `${c}|${px.toFixed(4)}`;
  const known = memo.get(key);
  if (known) return known;
  const chromeY = NESTED_CHROME.titlePx + NESTED_CHROME.padYPx;
  /** The ladder cell for a wanted cell: never above it (it must fit), never below MIN_SHRINK when one fits between. */
  const cellFor = (want: number): number => {
    if (!(px > 0) || !(cx.rootPx > 0)) return px;
    const down = ladder(cx.rootPx, want).px;
    if (down >= MIN_SHRINK * px - 1e-9) return down;
    const up = ladderUp(cx.rootPx, MIN_SHRINK * px);
    return up <= want + 1e-9 ? up : want; // no ladder cell between: the cell itself (rare, still bounded)
  };
  let want = px * Math.min(1, widthFrac(c, px));
  // Only the innermost open level shrinks for height (its closed layout is then exact). A level with a
  // folder open inside it keeps the cell its width allows and gains rows instead: shrinking every level
  // for height would compound down the chain, so more room (wider, shorter blocks) could open fewer levels.
  if (px > 0 && openChild(n, cx.openOf) < 0) {
    // The fewest rows holding the bar and its closed rows at MIN_SHRINK or more; the cell as large as they allow.
    const est = layout(n, c, cx, px, true).rows;
    let h0 = est;
    while ((h0 * px - chromeY) / (est * px) < MIN_SHRINK) h0 += 1;
    want = Math.min(want, (h0 * px - chromeY) / est);
  }
  const q = cellFor(want);
  const inner = layout(n, c, cx, q, false);
  // Exactly the rows the layout needs at this cell.
  const h = px > 0 ? Math.max(inner.rows, Math.ceil((inner.rows * q + chromeY) / px - 1e-9)) : inner.rows;
  const b = { cols: c, rows: h, frac: px > 0 ? q / px : 1, inner };
  memo.set(key, b);
  return b;
}

/**
 * One page of a folder's items: its slots (flowed from the top of the page), the page shown (the
 * asked-for page clamped to 0 .. pages - 1), its item range [start, end), and where every page starts.
 */
export interface FolderPage { slots: Slot[]; pages: number; page: number; start: number; end: number; starts: number[] }

/**
 * A box pages its own items by whole items (paging stays). On a box `cols` x `rows` cells, a page is the
 * longest run of the remaining items whose flowFolder slots, flowed from the top of that page, fit
 * within `rows`; the next page flows from the first item that did not fit. Every page holds at least one
 * item: one taller than the box gets a page of its own and is drawn whole, never dropped. For a one-size
 * folder on its perRow x rowsPerPage items this is exactly 3.1's paging (geometry.folderPaging).
 */
export function pageFolder(f: FolderNode, cols: number, rows: number, openOf: OpenOf, cellPx: number, page: number): FolderPage {
  const whole = (v: number) => (Number.isFinite(v) ? Math.max(1, Math.floor(v)) : 1);
  const c = whole(cols), r = whole(rows);
  const kids = f.content.children;
  const cx = ctxOf(openOf, false, cellPx);
  const px = cellOf(cellPx);
  // A page holds at most this many items: each covers at least the smallest square (clamped to the
  // columns), so flowing one more than that always finds the first that does not fit; the flow also
  // stops at it (Pi Zero: one page's worth of work a page, never the whole remainder).
  let smallest = c;
  for (const k of kids) smallest = Math.min(smallest, itemSpan(f, k), c);
  const chunk = Math.floor((c * r) / (smallest * smallest)) + 1;
  const starts: number[] = [];
  const shown: Slot[][] = [];
  for (let s = 0; s < kids.length; ) {
    const lay = layout({ ...f, content: { ...f.content, children: kids.slice(s, s + chunk) } }, c, cx, px, false, r);
    let k = lay.slots.findIndex((x) => x.y + x.h > r);
    if (k < 0) k = lay.slots.length;
    k = Math.max(1, k);
    starts.push(s);
    shown.push(lay.slots.slice(0, k));
    s += k;
  }
  if (starts.length === 0) starts.push(0);
  const pages = starts.length;
  const p = Math.min(Math.max(0, Number.isFinite(page) ? Math.floor(page) : 0), pages - 1);
  const start = starts[p];
  const end = p + 1 < pages ? starts[p + 1] : kids.length;
  return { slots: shown[p] ?? [], pages, page: p, start, end, starts };
}

/** No folder is open: how a box pages its own items (opening a folder inside never pages). */
const closed: OpenOf = () => null;

/**
 * THE page model of an open folder's content box (px), from the engine: its cells at `cellPx` (a
 * one-size folder: 3.1's perRow x rowsPerPage items of its contents size, so its pages and positions
 * are 3.1's exactly), paged by pageFolder with nothing open inside; when its items do not all fit, the
 * page bar takes PAGE_BAR_PX off the height first. A folder open inside it (`openOf`) on the page shown
 * never changes the pages: that page's items are flowed again around its block (option B) and
 * `openRows` says how many rows the page then needs (0: nothing open on this page), so the box draws
 * taller for it (screenGrowth). `cramped`: a folder open on the page (at any depth) can't open here at
 * all — too narrow for its chrome or its biggest item — so it stays its square and the box says so
 * (FlowResult.blocked). An item bigger than the box (its minimum counts its largest item, so only a box
 * stored before the item came in, or narrower on this screen) is drawn smaller, inside it — as wide as
 * the box, or as tall as the page (it is alone on its page) — never past its edge; `scaled` names each
 * such item on the page so the folder says so. A one-size folder's box always holds one item, so it
 * never scales.
 */
export function pagedFolder(
  f: FolderNode, content: { widthPx: number; heightPx: number }, cellPx: number, openOf: OpenOf, page: number
): FolderPage & { cols: number; rows: number; pageBar: boolean; scaled: LayoutNode[]; openRows: number; cramped: boolean } {
  const fit = (px: number) => (cellPx > 0 && Number.isFinite(px) && px > 0 ? Math.max(1, Math.floor(px / cellPx + 1e-9)) : 1);
  const cells = (heightPx: number) => {
    if (itemSizingOf(f) === 'own') return { cols: fit(content.widthPx), rows: fit(heightPx) };
    const g = folderPage({ widthPx: content.widthPx, heightPx }, f.contentSize, cellPx);
    const s = sizeSpan(f.contentSize);
    return { cols: g.perRow * s, rows: g.rowsPerPage * s };
  };
  let at = cells(content.heightPx);
  let p = pageFolder(f, at.cols, at.rows, closed, cellPx, page);
  const pageBar = p.pages > 1;
  if (pageBar) {
    at = cells(content.heightPx - PAGE_BAR_PX);
    p = pageFolder(f, at.cols, at.rows, closed, cellPx, page);
  }
  // A folder open inside, on this page: the page's own items flowed again around its block.
  let openRows = 0;
  let shown = p.slots;
  let blocked = false;
  const k = openChild(f, openOf);
  if (k >= p.start && k < p.end) {
    // The block goes where it fits the box's real height (whole cells of its content box, less the page
    // bar), when it can anywhere: the box then needs no growth and edit mode can draw it.
    const fitRows = cellPx > 0 ? Math.floor((content.heightPx - (pageBar ? PAGE_BAR_PX : 0)) / cellPx + 1e-9) : Infinity;
    const lay = flowFolder({ ...f, content: { ...f.content, children: f.content.children.slice(p.start, p.end) } }, at.cols, openOf, cellPx, { fitRows });
    shown = lay.slots;
    openRows = lay.rows;
    blocked = lay.blocked;
  }
  const rowsShown = Math.max(at.rows, openRows);
  const scaled: LayoutNode[] = [];
  const slots = shown.map((x) => {
    if (x.open) return x; // an open folder's block is sized by the engine, not by its own size
    const side = Math.min(x.w, rowsShown);
    if (side < itemSpan(f, x.node)) scaled.push(x.node);
    return side < x.h ? { ...x, w: side, h: side } : x;
  });
  return { ...p, slots, ...at, pageBar, scaled, openRows, cramped: blocked };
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

/**
 * The rows a box at `p` on a tab (cells of `m`) must draw taller, outside edit mode, so the page showing
 * (`page`) holds the folder open inside it (`openOf`), every item around it, and its notes' strip
 * (folderNotes: an item drawn smaller, a folder that can't open here) below them: 0 when it already fits.
 * Height only (Task 4 adds width). The box still pages at `p`'s height (pagedFolder). 0, as in 3.1, for
 * a box with nothing open inside and nothing to say, and for a box that can't show one item at all (its
 * "Too small" note replaces its contents; 3.1's growth already did what height can). `stripPx`: the
 * strip as drawn (measured), when it is taller than the estimate.
 */
export function openGrowthRows(f: FolderNode, p: Placement, m: ContainerMetrics, openOf: OpenOf, page: number, stripPx = 0): number {
  if (!(m.unitPx > 0) || !(m.rowPx > 0) || !Array.isArray(f.content?.children)) return 0;
  const content = openFolderContentBox(nodeBox(p, m), f.shape, f.tabPosition);
  if (boxTooSmall(f, content, m.unitPx, page)) return 0;
  const pg = pagedFolder(f, content, m.unitPx, openOf, page);
  const notes = boxNotes({ editing: false, tooSmall: false, scaled: pg.scaled, blocked: pg.cramped, openNoRoom: false, belowMin: null });
  if (pg.openRows === 0 && notes.length === 0) return 0;
  const strip = notes.length > 0 ? Math.max(notesHeightPx(notes, content.widthPx), stripPx) : 0;
  const used = pg.openRows > 0 ? pg.openRows : pg.slots.reduce((r, x) => Math.max(r, x.y + x.h), 0);
  const over = used * m.unitPx + (pg.pageBar ? PAGE_BAR_PX : 0) + strip - content.heightPx;
  return over > 0.5 ? Math.ceil((over - 0.5) / m.rowPx) : 0;
}
