/**
 * handleFit.tickInset for the e2e specs (Task 134): the tick box's inset from its item's left and top edges, px, for
 * corners no rounder than the badge (every HOPS corner). Self-contained (no imports, no outer names), so a spec can
 * also pass its source into page.evaluate. frontend/src/lib/tickInsetTwin.test.ts pins it to handleFit's.
 */
export function tickInsetPx(w: number, h: number): number {
  if (!(Number.isFinite(w) && w > 0 && Number.isFinite(h) && h > 0)) return 4;
  return Math.min(4, Math.max(1, Math.min(Math.min(4, Math.max(2, Math.round(Math.min(w, h) * 0.04))), Math.floor(w) - 49)));
}
