/**
 * A tab-shape folder open in place inside a folder keeps its tab (Jonathan, 2026-11-09: "the open one
 * should be the same title style"): its name is on its tab, in the row its title bar had, and the rest of
 * that row beside the tab is its parent showing through, as with a folder open on a tab. Its controls
 * (minimise, edit handle, notes, page arrows) sit in the rest of that row.
 *
 * Drawing only: the folder's chrome is unchanged (geometry.NESTED_CHROME_CELLS; the tab is exactly as
 * high as the bar, innerBarMetrics.barPx). This works out where the tab goes and how wide it is, so the
 * controls keep the room the bar gave them: the page arrows first (as in the bar, where the name gives
 * way to them), then the tab its name's width, down to a small tab.
 *
 * All px are in the folder's padding box (inside its 1px border), where its header and FolderShape are.
 */
import { tabPositionOf, TAB_EDGE_PX, TAB_MAX_SHARE, TAB_MIN_PX, hasTab, type InsetRect } from './geometry';
import { fitNav, innerBarMetrics, innerNavMetrics, navParts, navWidthPx, INNER_NOTE_PX, NAME_MIN_PX, NAV_ARROWS_ONLY } from './pageNav';

export interface InPlaceTabInput {
  shape: unknown;
  tabPosition: unknown;
  /** The folder's whole width (its block: its cells × the cell), its border included. */
  widthPx: number;
  cellPx: number;
  /** What its name (and icon) asks for on an open folder's tab at 14 px (tabWantPx); 0 for an untitled one. */
  wantPx: number;
  /** Edit mode's note icons in its bar. */
  notes: number;
  /** Its page arrows when it pages its items: the page shown, how many, and the budget the flat bar gives them. */
  nav: { page: number; pages: number; budgetPx: number | null } | null;
}

/**
 * The room the row keeps, in both modes, for the edit handle and the tick box that hang leftwards from the
 * bar's slots (Folder.svelte --handle-hang: the handle's 33.2 px reach, a 4 px gap and the 24 px tick box):
 * it lies between the tab and the row's first part, so neither ever covers the tab's name.
 */
export const EDIT_HANG_PX = 33.2 + 4 + 24;

export interface InPlaceTab {
  /** The tab: top 0, the bar's height. */
  tab: InsetRect;
  /** Where its body starts (the bar, then the body's top padding: Folder.svelte .cells): its front panel starts at or above it. */
  bodyTopPx: number;
  /** The bar's text size (the tab's name is drawn at it). */
  fontPx: number;
  /** The header's padding: its controls are in the row beside the tab. */
  padLeftPx: number;
  padRightPx: number;
  /** The room the page arrows have beside the tab (null: it doesn't page). */
  navBudgetPx: number | null;
}

/**
 * Where the tab of a tab-shape folder open in place goes, or null when it draws its title bar instead: its
 * shape has no tab, or the row is too narrow for even its ‹ › beside the smallest tab (the bar's own
 * fallbacks then apply, as before).
 * - left: TAB_EDGE_PX in from the left; its controls at the right end of the row.
 * - right: TAB_EDGE_PX in from the right; its controls just left of it.
 * - centre: centred, moved left only as far as its controls need; its controls at the right end.
 */
export function inPlaceTab(o: InPlaceTabInput): InPlaceTab | null {
  if (!hasTab(o.shape)) return null;
  const c = o.cellPx;
  const m = innerBarMetrics(c);
  const f = m.fontPx;
  const scale = f / 14;
  const W = Math.max(0, o.widthPx - 2);
  const leftPad = c * 0.5 - 1;
  const rightPad = c * 0.25;
  const gap = c * 0.25;
  const edge = Math.min(TAB_EDGE_PX, c * 0.5);
  const close = m.ctlPx + m.ctlMarginPx + Math.max(0, m.ctlMarginPx - c * 0.25);
  const metrics = innerNavMetrics(c);
  const paged = o.nav && o.nav.pages > 1 ? o.nav : null;
  // The arrows as the bar draws them (the name there gives way to them, down to its minimum).
  const navW = paged
    ? navWidthPx(fitNav(paged.page, paged.pages, paged.budgetPx, metrics, paged.budgetPx === null ? null : paged.budgetPx + NAME_MIN_PX), metrics, paged.pages)
    : 0;
  const rest = navW + o.notes * INNER_NOTE_PX + close;
  const pos = tabPositionOf(o.tabPosition);
  const minT = TAB_MIN_PX * scale;
  const target = Math.max(o.wantPx > 0 ? o.wantPx * scale : 0, minT);
  const most = Math.min(TAB_MAX_SHARE * W, Math.max(0, W - 2 * edge));
  const cap = pos === 'right' ? W - edge - gap - leftPad - rest - EDIT_HANG_PX : W - edge - gap - rightPad - rest - EDIT_HANG_PX;
  const t = Math.max(0, Math.max(Math.min(target, minT, most), Math.min(target, most, cap)));
  let left: number;
  if (pos === 'left') left = edge;
  else if (pos === 'right') left = W - edge - t;
  else left = Math.max(edge, Math.min((W - t) / 2, W - t - gap - rightPad - rest - EDIT_HANG_PX));
  const padLeftPx = (pos === 'right' ? leftPad : left + t + gap) + EDIT_HANG_PX;
  const padRightPx = pos === 'right' ? W - left + gap : rightPad;
  const region = W - padLeftPx - padRightPx;
  const navBudgetPx = paged ? region - o.notes * INNER_NOTE_PX - close : null;
  // Not even ‹ › beside the smallest tab: the bar (and its more-pages note) instead.
  if (paged && navBudgetPx! + 0.5 < navWidthPx(navParts(0, paged.pages, NAV_ARROWS_ONLY), metrics, paged.pages)) return null;
  if (region + 0.5 < o.notes * INNER_NOTE_PX + close) return null;
  const bodyTopPx = m.barPx + Math.max(0, c * 0.125 - 0.5);
  return { tab: { leftPx: left, topPx: 0, widthPx: t, heightPx: m.barPx }, bodyTopPx, fontPx: f, padLeftPx, padRightPx, navBudgetPx };
}
