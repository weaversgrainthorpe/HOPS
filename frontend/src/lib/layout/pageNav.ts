/**
 * A folder's page navigator (Jonathan, 2026-11-07): « ‹ … x y z … › », one rule for a folder on the tab
 * (its page bar), a folder open in place (in its title bar) and a phone's folder.
 * - At most 3 page numbers: a window of 3 around the current page (the current one in the middle when
 *   possible; 1 2 3 at the start, n-2 n-1 n at the end); fewer pages, only those that exist.
 * - « (first) and ‹ (previous) only when there is a page before the current; the left … only when pages
 *   exist left of the window. The same on the right (› next, » last, the right …).
 * - In a narrow bar it drops parts until it fits: the …s, then « », then the non-current numbers;
 *   ‹ current › always stays (`fitNav`).
 * - Its parts never move between pages (review fix round 1: a drag held over › must stay over it): an
 *   absent « ‹ / › » or … keeps its slot as a hidden spacer (`hidden`), every number's slot is as wide
 *   as the widest page number, and the level that fits is chosen from that full width — so it is the
 *   same on every page of the folder.
 * Pages are 0-based here; the bar shows them 1-based.
 */
export type NavPart =
  | { kind: 'first' | 'prev' | 'next' | 'last'; to: number; hidden?: boolean }
  | { kind: 'gap'; side: 'left' | 'right'; hidden?: boolean }
  | { kind: 'page'; to: number; current: boolean; hidden?: boolean };

/** How wide each part is drawn: every button is at least a `slotPx` target; a … is `gapPx`; numbers grow with their digits. */
export interface NavMetrics {
  slotPx: number;
  fontPx: number;
  gapPx: number;
  /** What a number's button adds to its digits (padding, border, spacing); 6 when not given. */
  padPx?: number;
}

/** The narrowest level a budget picks: ‹ current ›. */
export const NAV_LEVELS = 4;
/**
 * Below that, only when even ‹ current › doesn't fit the room the bar really has (a tab folder at its
 * minimum on the narrowest desktop cell — batch D2 fix round 2): ‹ › alone. Never dropped.
 */
export const NAV_ARROWS_ONLY = 4;

/** The first and last page numbers shown (inclusive, 0-based). */
export function pageWindow(page: number, pages: number): [number, number] {
  if (pages <= 0) return [0, -1];
  const p = Math.min(Math.max(0, page), pages - 1);
  if (pages <= 3) return [0, pages - 1];
  const lo = Math.min(Math.max(0, p - 1), pages - 3);
  return [lo, lo + 2];
}

/**
 * The parts at `level`: 0 all of them, 1 without the …s, 2 also without « », 3 ‹ current › only. A part
 * with nothing that way is `hidden`: its slot is kept (a spacer), so nothing moves between pages.
 */
export function navParts(page: number, pages: number, level = 0): NavPart[] {
  if (pages <= 0) return [];
  const p = Math.min(Math.max(0, page), pages - 1);
  const [lo, hi] = pageWindow(p, pages);
  const parts: NavPart[] = [];
  const before = p > 0;
  const after = p < pages - 1;
  // The …s can only show with more than 3 pages; with 3 or fewer they take no slot.
  const gaps = level < 1 && pages > 3;
  if (level < 2) parts.push({ kind: 'first', to: 0, hidden: !before });
  parts.push({ kind: 'prev', to: Math.max(0, p - 1), hidden: !before });
  if (gaps) parts.push({ kind: 'gap', side: 'left', hidden: lo === 0 });
  if (level < NAV_ARROWS_ONLY) for (let n = lo; n <= hi; n++) if (level < 3 || n === p) parts.push({ kind: 'page', to: n, current: n === p });
  if (gaps) parts.push({ kind: 'gap', side: 'right', hidden: hi === pages - 1 });
  parts.push({ kind: 'next', to: Math.min(pages - 1, p + 1), hidden: !after });
  if (level < 2) parts.push({ kind: 'last', to: pages - 1, hidden: !after });
  // One page: nothing to go to, so no arrow slots at all (and its number, even at ‹ › only).
  return pages === 1 ? (level >= NAV_ARROWS_ONLY ? [{ kind: 'page', to: 0, current: true }] : parts.filter((x) => x.kind === 'page')) : parts;
}

/** A page number's slot: its slot width, or the widest page number's digits (about 0.62 em each) and a
 *  little padding when wider — the same for every number of the folder, so none moves between pages. */
export function numberSlotPx(pages: number, m: NavMetrics): number {
  const digits = String(Math.max(1, pages)).length;
  return Math.max(m.slotPx, Math.ceil(digits * 0.62 * m.fontPx) + (m.padPx ?? 6));
}

/** The width the parts take (hidden ones too: their slots are kept), drawn side by side, never overlapping. */
export function navWidthPx(parts: NavPart[], m: NavMetrics, pages?: number): number {
  const most = pages ?? Math.max(1, ...parts.map((p) => (p.kind === 'gap' ? 0 : p.to + 1)));
  let w = 0;
  for (const p of parts) w += p.kind === 'gap' ? m.gapPx : p.kind === 'page' ? numberSlotPx(most, m) : m.slotPx;
  return w;
}

/**
 * The widest level that fits `budgetPx` (null: no limit); never less than ‹ current › — unless `roomPx`, the
 * width the bar can really draw in, can't hold even that: then ‹ › alone (every page still reachable).
 */
export function fitNav(page: number, pages: number, budgetPx: number | null, m: NavMetrics, roomPx: number | null = null): NavPart[] {
  for (let level = 0; level < NAV_LEVELS - 1; level++) {
    const parts = navParts(page, pages, level);
    if (budgetPx === null || navWidthPx(parts, m, pages) <= budgetPx + 0.5) return parts;
  }
  const narrow = navParts(page, pages, NAV_LEVELS - 1);
  if (roomPx !== null && pages > 1 && navWidthPx(narrow, m, pages) > roomPx + 0.5) return navParts(page, pages, NAV_ARROWS_ONLY);
  return narrow;
}

/**
 * Whether an open inner folder's bar can draw its ‹ › arrows: the narrowest navigator (‹ › alone) in its
 * navigator's room with the name given way (`budgetPx` + NAME_MIN_PX). On a phone every level open inside
 * another is a cell narrower, so on the narrowest phone a folder open 8 or more levels deep can't (Task 8
 * concern 1): its bar shows the more-pages note instead (MORE_PAGES_NOTE), never nothing.
 */
export function innerArrowsFit(budgetPx: number | null, pages: number, m: NavMetrics): boolean {
	if (budgetPx === null || pages <= 1) return true;
	return navWidthPx(navParts(0, pages, NAV_ARROWS_ONLY), m, pages) <= budgetPx + NAME_MIN_PX + 0.5;
}

/**
 * A clear gap (px) between an open inner folder's last navigator part and its close (minimise) button, on top
 * of the close's margin: the close's 24 px target then never reaches into the last part's 24 px box, even
 * after the browser snaps their fractional edges to whole pixels (Task 38 fix round 2). Twin of Folder.svelte's
 * `.inplace-header .folder-controls` left margin.
 */
export const CTL_GAP_PX = 1;

/**
 * The room an open inner folder's bar has for its name or the more-pages note (px), at its width `widthPx`
 * on cells of `cellPx`: its width less its border, the bar's padding and its close (Jonathan's I1 ruling,
 * 2026-11-09: the geometry the note is drawn by).
 */
export function innerBarFreePx(widthPx: number, cellPx: number): number {
	const c = cellPx;
	const m = innerBarMetrics(c);
	const pad = c * 0.5 - 1 + c * 0.25;
	const close = m.ctlPx + m.ctlMarginPx + CTL_GAP_PX + Math.max(0, m.ctlMarginPx - c * 0.25);
	return widthPx - 2 - pad - close;
}

/** The least room an open inner folder's bar needs: one 24 px target, for its note (or its name). */
export const INNER_FOLDER_MIN_FREE_PX = 24;

/**
 * Whether a folder opened in place at `widthPx` (on cells of `cellPx`) can be drawn: its bar has room for
 * at least its note. On a phone each level open inside another is a cell narrower, so below this a folder
 * is not opened there (TOO_DEEP_TEXT) — never drawn with nothing to show.
 */
export function innerFolderDrawable(widthPx: number, cellPx: number): boolean {
	return innerBarFreePx(widthPx, cellPx) >= INNER_FOLDER_MIN_FREE_PX;
}

/** Said when a folder is tapped (or found open) where it is too narrow to draw (innerFolderDrawable). */
export const TOO_DEEP_TEXT = 'Too many folders open to show this one here. Minimise one above it.';

/** The note in an inner folder's bar when its ‹ › arrows can't be drawn (a tap on it shows the next page). */
export const MORE_PAGES_NOTE = 'More tiles: minimise a folder above to page this one';

/** The note's full words for a screen reader and on hover: where it is, and the two ways on. */
export function morePagesLabel(name: string, page: number, pages: number): string {
	const next = (page + 1) % Math.max(1, pages);
	return `${name}: more tiles, page ${page + 1} of ${pages}. Minimise a folder above to page this one with its arrows, or tap here for page ${next + 1}.`;
}

/** The narrowest an inner bar's name draws: about three letters and an ellipsis at 11 px. */
export const NAME_MIN_PX = 24;

/**
 * An open inner folder's bar on a tab's cells (Folder.svelte `.folder.inplace.cells`), its parts in px at
 * cell `cellPx`: the bar's height, its text size, and a control's drawn size and margin (its box is the
 * 24 px target).
 */
export function innerBarMetrics(cellPx: number) {
  const barPx = cellPx * 0.75 - 1;
  const ctlPx = Math.min(24, barPx - 1);
  const ctlMarginPx = Math.max(2, (24 - ctlPx) / 2);
  const fontPx = Math.min(15, Math.max(11, cellPx * 0.4));
  return { barPx, ctlPx, ctlMarginPx, fontPx };
}

/**
 * The room an open inner folder's navigator has in its bar: the folder's width less its border, the bar's
 * padding, its icon, its close, edit mode's note icons and the name's readable minimum (the name shrinks before
 * the navigator, but only down to that: `NAME_MIN_PX`, or "…" when a note needs the room).
 */
export function innerNavBudgetPx(o: { widthPx: number; cellPx: number; icon: boolean; iconBacked: boolean; name: string; notes?: number; tickRoomPx?: number }): number {
  const c = o.cellPx;
  const m = innerBarMetrics(c);
  const pad = c * 0.5 - 1 + c * 0.25;
  const icon = o.icon ? Math.min(18, c * 0.5) + c * 0.2 + (o.iconBacked ? 4.8 : 0) : 0;
  const close = m.ctlPx + m.ctlMarginPx + CTL_GAP_PX + Math.max(0, m.ctlMarginPx - c * 0.25);
  // The name gives way first when a note needs the room: down to "…".
  const notes = o.notes ?? 0;
  const nameMin = Math.min(notes ? NAME_ELLIPSIS_PX : NAME_MIN_PX, Math.ceil(o.name.length * 0.6 * m.fontPx));
  // tickRoomPx: what edit mode's tick box takes before the name beyond view mode (Folder: a folder with no icon's
  // 24 px slot and its gap, and a move right of its parent's box). The name gives up its own least room to it
  // first; only what that leaves short is kept in view mode too, so the navigator and the − never move when edit
  // mode turns on (the one room kept: unavoidable, owner 2026-11-19).
  const tickExtra = Math.max(0, (o.tickRoomPx ?? 0) - nameMin);
  return o.widthPx - 2 - pad - icon - close - nameMin - notes * INNER_NOTE_PX - tickExtra;
}

/**
 * Edit mode's notes in an inner bar (a look that can't be drawn, a failed background) are each an icon, a
 * 24 px target (its text on hover and focus): counted in the navigator's room, so they always show.
 */
export const INNER_NOTE_PX = 24;
/** The name at its narrowest when a note needs the room: just "…" (11 px text). */
export const NAME_ELLIPSIS_PX = 12;

/**
 * The narrowest an open inner folder's bar can be at cell `cellPx` (px, its whole width): its border and
 * padding, an icon (with a backing), its close, one edit-mode note, the navigator at its narrowest
 * (‹ current ›, a two-digit page) and the name's readable minimum (NAME_MIN_PX) — so the name never falls
 * to "…" and the bar never overflows (batch D2: rulings H1 and J). The same parts innerNavBudgetPx takes off.
 */
export function innerBarMinPx(cellPx: number): number {
  const c = cellPx;
  const m = innerBarMetrics(c);
  const pad = c * 0.5 - 1 + c * 0.25;
  const icon = Math.min(18, c * 0.5) + c * 0.2 + 4.8;
  const close = m.ctlPx + m.ctlMarginPx + CTL_GAP_PX + Math.max(0, m.ctlMarginPx - c * 0.25);
  const nav = navWidthPx(navParts(1, 99, NAV_LEVELS - 1), innerNavMetrics(c), 99);
  return 2 + pad + icon + close + INNER_NOTE_PX + nav + NAME_MIN_PX;
}

/** The navigator's part widths in an inner bar (each button a 24 px box; a … one em). */
export function innerNavMetrics(cellPx: number): NavMetrics {
  const f = innerBarMetrics(cellPx).fontPx;
  return { slotPx: 24, fontPx: f, gapPx: Math.ceil(f), padPx: 6 };
}

/** The navigator's part widths in a page bar (28 px buttons, 4 px apart, at 16 px text). */
export const PAGE_BAR_NAV: NavMetrics = { slotPx: 32, fontPx: 16, gapPx: 20, padPx: 18 };

/** A page bar too narrow for ‹ current › at PAGE_BAR_NAV: 24 px buttons touching (each its own 24 px target). */
export const PAGE_BAR_COMPACT: NavMetrics = { slotPx: 24, fontPx: 14, gapPx: 12, padPx: 6 };

/**
 * Where an open inner folder's tab and navigator go (multi-select Task 1, fix round 1; Task 40).
 *
 * - A tab shape keeps its tab when ‹ › fit in its room (`viewBudgetPx`), and `tab` is given that room.
 * - Otherwise it draws its bar; when ‹ › don't fit, the more-pages note takes the bar's place.
 *
 * The same in view and edit mode: edit mode's tick box is an overlay on the bar's
 * (or the tab's) left padding and takes no room, so nothing in the bar moves when edit mode turns on or off.
 */
export function innerBarLayout<T>(o: {
  viewBudgetPx: number | null;
  pages: number | null;
  metrics: NavMetrics;
  /** Its tab for that room, or null (no tab shape, or no room for one); not called when ‹ › can't fit. */
  tab: (viewBudgetPx: number | null) => T | null;
}): { inTab: T | null; barBudgetPx: number | null; arrowsCantFit: boolean } {
  const paged = o.pages !== null && o.pages > 1;
  const fitsInView = !paged || innerArrowsFit(o.viewBudgetPx, o.pages!, o.metrics);
  const inTab = fitsInView ? o.tab(o.viewBudgetPx) : null;
  const barBudgetPx = o.viewBudgetPx;
  const arrowsCantFit = inTab === null && paged && !innerArrowsFit(barBudgetPx, o.pages!, o.metrics);
  return { inTab, barBudgetPx, arrowsCantFit };
}
