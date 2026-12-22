/**
 * handleFit.tickInset for the e2e specs (Task 134): the tick box's inset from its item's left and top edges, px, for
 * corners no rounder than the badge (every HOPS corner). Self-contained (no imports, no outer names), so a spec can
 * also pass its source into page.evaluate. frontend/src/lib/tickInsetTwin.test.ts pins it to handleFit's.
 */
export function tickInsetPx(w: number, h: number): number {
  if (!(Number.isFinite(w) && w > 0 && Number.isFinite(h) && h > 0)) return 4;
  return Math.min(4, Math.max(1, Math.min(Math.min(4, Math.max(2, Math.round(Math.min(w, h) * 0.04))), Math.floor(w) - 49)));
}

/**
 * handleFit.tickBadgeSpot for the e2e specs, with a tile's icon (Task 5.A8c, W7): where the tick box lies from its
 * item's outer top-left (px). `icon` is the item's icon box's top-left from there (null: no icon, the corner);
 * `handle` the item's own edit handle's left edge and bottom from there. Self-contained, as tickInsetPx (its body is
 * repeated inside), so a spec can pass its source into page.evaluate. frontend/src/lib/tickInsetTwin.test.ts pins it
 * to handleFit's.
 */
export function tickSpotPx(w: number, h: number, icon: { left: number; top: number } | null, handle: { left: number; bottom: number }): { left: number; top: number } {
  const i = !(Number.isFinite(w) && w > 0 && Number.isFinite(h) && h > 0)
    ? 4
    : Math.min(4, Math.max(1, Math.min(Math.min(4, Math.max(2, Math.round(Math.min(w, h) * 0.04))), Math.floor(w) - 49)));
  if (!icon || !(w > 0 && h > 0) || (icon.left <= 0 && icon.top <= 0)) return { left: i, top: i };
  const within = (v: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, v));
  let left = within(icon.left, i, w - 1 - 24);
  const top = within(icon.top, i, h - 1 - 24);
  if (top < handle.bottom && left + 24 > handle.left - 1) left = Math.max(i, handle.left - 1 - 24);
  const cx = w / 2, cy = h / 2;
  let s = { left, top };
  if (left < cx && cx < left + 24 && top < cy && cy < top + 24) {
    if (cx - 1 - 24 >= i) s = { left: cx - 1 - 24, top };
    else if (cy + 1 + 24 <= h - 1) s = { left, top: cy + 1 };
  }
  return { left: Math.round(s.left * 100) / 100, top: Math.round(s.top * 100) / 100 };
}
