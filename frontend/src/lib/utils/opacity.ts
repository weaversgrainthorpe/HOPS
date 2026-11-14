/**
 * A stored opacity as drawn: a finite number clamped to 0–1, else the default `d` (missing, or a
 * wrong-typed value from a hand-edited import). The one rule for a tile's, folder's and tab's
 * background, text and icon opacity.
 */
export function clamp01(n: unknown, d: number): number {
  return typeof n === 'number' && Number.isFinite(n) ? Math.min(1, Math.max(0, n)) : d;
}
