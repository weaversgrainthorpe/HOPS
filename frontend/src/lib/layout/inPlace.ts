import type { FolderNode, LayoutNode, Placement } from '../types/layout';
import {
  NESTED_CHROME, PAGE_BAR_PX, folderPage, nodeBox, openFolderContentBox, sizeSpan, type ContainerMetrics
} from './geometry';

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
/** A folder's layout: its slots in item order, the rows used, and whether an open folder (at any depth) got fewer columns than it wants. */
export interface FlowResult { slots: Slot[]; rows: number; squeezed: boolean }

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
  blocks: Map<FolderNode, Map<string, OpenBlock>>;
  wants: Map<FolderNode, Map<number, number>>;
}

const ctxOf = (openOf: OpenOf, phone: boolean): Ctx => ({ openOf, phone, blocks: new Map(), wants: new Map() });

/**
 * The columns (cells) an open folder would like: at least as wide as tall, wide enough for its biggest
 * item and its chrome, and widened so a folder open inside it gets what it would like too.
 */
export function wantCols(f: FolderNode, openOf: OpenOf, cellPx: number): number {
  return want(f, ctxOf(openOf, false), cellOf(cellPx));
}

/** f's want on cells of `px` (a folder open inside it is asked at the same cell: near enough to want by). */
function want(f: FolderNode, cx: Ctx, px: number): number {
  let byPx = cx.wants.get(f);
  if (!byPx) cx.wants.set(f, (byPx = new Map()));
  const known = byPx.get(px);
  if (known !== undefined) return known;
  // As for same-size items: rows = floor(√n), items per row = ceil(n / rows) (5 items: 3 x 2,
  // 3 items: 3 x 1), measured with the items' average size.
  const kids = f.content.children;
  const spans = kids.map((c) => itemSpan(f, c));
  const n = Math.max(1, spans.length);
  const perRow = Math.ceil(n / Math.max(1, Math.floor(Math.sqrt(n))));
  const avg = spans.length ? spans.reduce((a, s) => a + s, 0) / spans.length : sizeSpan('medium');
  const base = Math.max(...spans, 2, Math.ceil(perRow * avg), chromeCols(px));
  const k = openChild(f, cx.openOf);
  const w = k < 0 ? base : Math.max(base, layout(f, base, cx, px, true).slots[k].x + want(kids[k] as FolderNode, cx, px));
  byPx.set(px, w);
  return w;
}

/**
 * Lay out folder f's items on `cols` cells, first-fit in item order. The open folder (openOf) starts
 * where its closed square would be, at the widest width from its want down to its biggest item that
 * is free there (otherwise the next row, from the left); items after it fill the free spaces around it.
 * `phone`: an open folder takes the full width, on the first free full row.
 */
export function flowFolder(f: FolderNode, cols: number, openOf: OpenOf, cellPx: number, opts?: { phone?: boolean }): FlowResult {
  return layout(f, cols, ctxOf(openOf, !!opts?.phone), cellOf(cellPx), false);
}

/**
 * flowFolder on cells of `px`; closedOnly lays f out as if nothing in it were open. `stopBelow`
 * (pageFolder): stop after the first item that ends below that many rows (the items after it are on a
 * later page).
 */
function layout(f: FolderNode, colsIn: number, cx: Ctx, px: number, closedOnly: boolean, stopBelow = Infinity): FlowResult {
  const { phone } = cx;
  const cols = Number.isFinite(colsIn) ? Math.max(1, Math.floor(colsIn)) : 1;
  const g = grid(cols), slots: Slot[] = [];
  const k = closedOnly ? -1 : openChild(f, cx.openOf);
  let rows = 0, squeezed = false, from = 0;
  const put = (s: Slot) => { g.take(s.x, s.y, s.w, s.h); slots.push(s); rows = Math.max(rows, s.y + s.h); };
  const kids = f.content.children;
  for (let i = 0; i < kids.length && rows <= stopBelow; i++) {
    const node = kids[i];
    const s = Math.min(itemSpan(f, node), cols);
    const at = g.find(s, s, from);
    if (i !== k) { put({ node, x: at.x, y: at.y, w: s, h: s }); from = at.idx + 1; continue; }
    const n = node as FolderNode;
    const minW = phone ? cols : Math.min(cols, Math.max(2, ...n.content.children.map((c) => Math.min(itemSpan(n, c), cols)), chromeCols(px)));
    const wantW = phone ? cols : Math.max(minW, want(n, cx, px));
    let y = at.y, x = phone ? 0 : at.x, placed: Slot | null = null;
    // Ends: at x = 0 past every taken row, a minW-wide block is free.
    while (!placed) {
      for (let c = Math.min(wantW, cols - x); c >= minW; c--) {
        const b = block(n, c, cx, px);
        if (g.free(x, y, c, b.rows)) { placed = { node, x, y, w: c, h: b.rows, open: b }; break; }
      }
      if (!placed) { x = 0; y += 1; }
    }
    if (placed.w < wantW || placed.open!.inner.squeezed || placed.open!.frac < MIN_SHRINK) squeezed = true;
    put(placed);
    from = y * cols + at.x + 1;
  }
  return { slots, rows: Math.max(rows, 2), squeezed };
}

/**
 * An open folder's block on c parent cells of `px`: its own layout, worked out at the cell its items are
 * drawn at (px x frac), and how much its cells shrink to fit the bar and padding (NESTED_CHROME). Never
 * below MIN_SHRINK of a parent cell: otherwise the block gains a row. Only a block narrower than
 * chromeCols (a parent too narrow) draws below it, and its parent is squeezed.
 * frac starts at what the width allows; when the height would shrink it further (to no less than
 * MIN_SHRINK), the inner items are laid out again at that smaller cell — a folder open inside them is
 * then relatively bigger — and the block takes the rows that layout needs at that frac exactly. Two
 * layouts at most: the result always fits (cols x px holds the padding and cols cells at px x frac; rows
 * x px holds the bar, padding and inner rows at px x frac).
 */
function block(n: FolderNode, c: number, cx: Ctx, px: number): OpenBlock {
  let memo = cx.blocks.get(n);
  if (!memo) cx.blocks.set(n, (memo = new Map()));
  const key = `${c}|${px}`;
  const known = memo.get(key);
  if (known) return known;
  const chromeY = NESTED_CHROME.titlePx + NESTED_CHROME.padYPx;
  const wf = Math.min(1, widthFrac(c, px));
  let inner = layout(n, c, cx, px * wf, false);
  let frac = wf;
  let h = inner.rows;
  if (px > 0) {
    // The fewest rows holding the bar and the inner rows at MIN_SHRINK or more; frac as large as they allow.
    const heightFrac = (rows: number, r: number) => (rows * px - chromeY) / (r * px);
    while (heightFrac(h, inner.rows) < MIN_SHRINK) h += 1;
    const hf = Math.min(1, heightFrac(h, inner.rows));
    if (hf < frac) {
      frac = hf;
      inner = layout(n, c, cx, px * frac, false);
      // Exactly the rows that layout needs at this frac (never fewer than it had).
      h = Math.max(h, Math.ceil((inner.rows * px * frac + chromeY) / px - 1e-9));
    }
  }
  const b = { cols: c, rows: h, frac, inner };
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
  const cx = ctxOf(openOf, false);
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
 * True when an open folder in `slots` (at any depth) cannot draw its items at their size: its block
 * squeezed narrower than its chrome allows (frac below MIN_SHRINK), or an item in it narrower than its
 * own span. Only a box that genuinely can't hold it does this; growing taller cannot help, so the box
 * says so (never silent).
 */
export function openCramped(slots: Slot[]): boolean {
  for (const s of slots) {
    if (!s.open) continue;
    if (s.open.frac < MIN_SHRINK - 1e-9) return true;
    const n = s.node as FolderNode;
    for (const t of s.open.inner.slots) if (!t.open && t.w < itemSpan(n, t.node)) return true;
    if (openCramped(s.open.inner.slots)) return true;
  }
  return false;
}

/**
 * THE page model of an open folder's content box (px), from the engine: its cells at `cellPx` (a
 * one-size folder: 3.1's perRow x rowsPerPage items of its contents size, so its pages and positions
 * are 3.1's exactly), paged by pageFolder with nothing open inside; when its items do not all fit, the
 * page bar takes PAGE_BAR_PX off the height first. A folder open inside it (`openOf`) on the page shown
 * never changes the pages: that page's items are flowed again around its block (option B) and
 * `openRows` says how many rows the page then needs (0: nothing open on this page), so the box draws
 * taller for it (screenGrowth). `cramped`: an open folder on the page can't draw its items at their
 * size (openCramped). An item bigger than the box (its minimum counts its largest item, so only a box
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
  const k = openChild(f, openOf);
  if (k >= p.start && k < p.end) {
    const lay = flowFolder({ ...f, content: { ...f.content, children: f.content.children.slice(p.start, p.end) } }, at.cols, openOf, cellPx);
    shown = lay.slots;
    openRows = lay.rows;
  }
  const rowsShown = Math.max(at.rows, openRows);
  const scaled: LayoutNode[] = [];
  const slots = shown.map((x) => {
    if (x.open) return x; // an open folder's block is sized by the engine, not by its own size
    const side = Math.min(x.w, rowsShown);
    if (side < itemSpan(f, x.node)) scaled.push(x.node);
    return side < x.h ? { ...x, w: side, h: side } : x;
  });
  return { ...p, slots, ...at, pageBar, scaled, openRows, cramped: openRows > 0 && openCramped(slots) };
}

/**
 * The rows a box at `p` on a tab (cells of `m`) must draw taller so the page showing (`page`) holds the
 * folder open inside it (`openOf`) and every item around it: 0 when nothing is open on that page, or it
 * already fits. Height only (Task 4 adds width). The box still pages at `p`'s height (pagedFolder).
 */
export function openGrowthRows(f: FolderNode, p: Placement, m: ContainerMetrics, openOf: OpenOf, page: number): number {
  if (!(m.unitPx > 0) || !(m.rowPx > 0) || !Array.isArray(f.content?.children)) return 0;
  const content = openFolderContentBox(nodeBox(p, m), f.shape, f.tabPosition);
  const pg = pagedFolder(f, content, m.unitPx, openOf, page);
  if (pg.openRows === 0) return 0;
  const over = pg.openRows * m.unitPx + (pg.pageBar ? PAGE_BAR_PX : 0) - content.heightPx;
  return over > 0.5 ? Math.ceil((over - 0.5) / m.rowPx) : 0;
}
