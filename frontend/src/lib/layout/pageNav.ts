/**
 * A folder's page navigator (Jonathan, 2026-11-07): « ‹ … x y z … › », one rule for a folder on the tab
 * (its page bar), a folder open in place (in its title bar) and a phone's folder.
 * - At most 3 page numbers: a window of 3 around the current page (the current one in the middle when
 *   possible; 1 2 3 at the start, n-2 n-1 n at the end); fewer pages, only those that exist.
 * - « (first) and ‹ (previous) only when there is a page before the current; the left … only when pages
 *   exist left of the window. The same on the right (› next, » last, the right …).
 * - In a narrow bar it drops parts until it fits: the …s, then « », then the non-current numbers;
 *   ‹ current › always stays (`fitNav`).
 * Pages are 0-based here; the bar shows them 1-based.
 */
export type NavPart =
  | { kind: 'first' | 'prev' | 'next' | 'last'; to: number }
  | { kind: 'gap'; side: 'left' | 'right' }
  | { kind: 'page'; to: number; current: boolean };

/** How wide each part is drawn: every button is at least a `slotPx` target; a … is `gapPx`; numbers grow with their digits. */
export interface NavMetrics {
  slotPx: number;
  fontPx: number;
  gapPx: number;
  /** What a number's button adds to its digits (padding, border, spacing); 6 when not given. */
  padPx?: number;
}

/** The narrowest level: ‹ current ›. */
export const NAV_LEVELS = 4;

/** The first and last page numbers shown (inclusive, 0-based). */
export function pageWindow(page: number, pages: number): [number, number] {
  if (pages <= 0) return [0, -1];
  const p = Math.min(Math.max(0, page), pages - 1);
  if (pages <= 3) return [0, pages - 1];
  const lo = Math.min(Math.max(0, p - 1), pages - 3);
  return [lo, lo + 2];
}

/**
 * The parts at `level`: 0 all of them, 1 without the …s, 2 also without « », 3 ‹ current › only.
 */
export function navParts(page: number, pages: number, level = 0): NavPart[] {
  if (pages <= 0) return [];
  const p = Math.min(Math.max(0, page), pages - 1);
  const [lo, hi] = pageWindow(p, pages);
  const parts: NavPart[] = [];
  const before = p > 0;
  const after = p < pages - 1;
  if (before && level < 2) parts.push({ kind: 'first', to: 0 });
  if (before) parts.push({ kind: 'prev', to: p - 1 });
  if (lo > 0 && level < 1) parts.push({ kind: 'gap', side: 'left' });
  for (let n = lo; n <= hi; n++) if (level < 3 || n === p) parts.push({ kind: 'page', to: n, current: n === p });
  if (hi < pages - 1 && level < 1) parts.push({ kind: 'gap', side: 'right' });
  if (after) parts.push({ kind: 'next', to: p + 1 });
  if (after && level < 2) parts.push({ kind: 'last', to: pages - 1 });
  return parts;
}

/** A page number's width: its slot, or its digits (about 0.62 em each) and a little padding when wider. */
function numberPx(n: number, m: NavMetrics): number {
  const digits = String(n + 1).length;
  return Math.max(m.slotPx, Math.ceil(digits * 0.62 * m.fontPx) + (m.padPx ?? 6));
}

/** The width the parts take, drawn side by side (each target its own, never overlapping). */
export function navWidthPx(parts: NavPart[], m: NavMetrics): number {
  let w = 0;
  for (const p of parts) w += p.kind === 'gap' ? m.gapPx : p.kind === 'page' ? numberPx(p.to, m) : m.slotPx;
  return w;
}

/** The widest level that fits `budgetPx` (null: no limit); never less than ‹ current ›. */
export function fitNav(page: number, pages: number, budgetPx: number | null, m: NavMetrics): NavPart[] {
  for (let level = 0; level < NAV_LEVELS - 1; level++) {
    const parts = navParts(page, pages, level);
    if (budgetPx === null || navWidthPx(parts, m) <= budgetPx + 0.5) return parts;
  }
  return navParts(page, pages, NAV_LEVELS - 1);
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
 * padding, its icon, its close and the name's readable minimum (the name shrinks before the navigator, but
 * only down to that: `NAME_MIN_PX`, or the name's own width when shorter).
 */
export function innerNavBudgetPx(o: { widthPx: number; cellPx: number; icon: boolean; iconBacked: boolean; name: string; notesPx?: number }): number {
  const c = o.cellPx;
  const m = innerBarMetrics(c);
  const pad = c * 0.5 - 1 + c * 0.25;
  const icon = o.icon ? Math.min(18, c * 0.5) + c * 0.2 + (o.iconBacked ? 4.8 : 0) : 0;
  const close = m.ctlPx + m.ctlMarginPx + Math.max(0, m.ctlMarginPx - c * 0.25);
  const nameMin = Math.min(NAME_MIN_PX, Math.ceil(o.name.length * 0.6 * m.fontPx));
  return o.widthPx - 2 - pad - icon - close - nameMin - (o.notesPx ?? 0);
}

/**
 * The width edit mode's notes take in an inner bar (a look that can't be drawn, a failed background): each
 * its text at 11 px bold (about 0.62 em a letter) and a little room. Counted in the navigator's room
 * (innerNavBudgetPx), so the navigator drops parts before a note shrinks; a note only ellipses (and, in the
 * smallest bar, gives way entirely) when even ‹ current › leaves it no room — the bar never overflows.
 */
export function barNotesPx(texts: string[]): number {
  return texts.reduce((w, t) => w + Math.ceil(t.length * 0.62 * 11) + 4, 0);
}

/** The navigator's part widths in an inner bar (each button a 24 px box; a … one em). */
export function innerNavMetrics(cellPx: number): NavMetrics {
  const f = innerBarMetrics(cellPx).fontPx;
  return { slotPx: 24, fontPx: f, gapPx: Math.ceil(f), padPx: 6 };
}

/** The navigator's part widths in a page bar (28 px buttons, 4 px apart, at 16 px text). */
export const PAGE_BAR_NAV: NavMetrics = { slotPx: 32, fontPx: 16, gapPx: 20, padPx: 18 };
