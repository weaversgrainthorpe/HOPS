// an item's edit handle sits INSIDE its top-right
// corner, sized to the item, and never covers the item's centre — so a click or tap in the middle
// always reaches the item (opens a minimised folder, selects a tile), never the Edit dialog. It never
// hangs outside the item (on touch a hung handle covered a neighbour's corner and took
// its taps), with a mouse or on touch alike.
import { describe, it, expect } from 'vitest';
import { cornerHandleFit, HANDLE_MIN_PX, HANDLE_MAX_PX, TICK_BADGE_PX, TICK_INSET_MIN_PX, tickBadgeEnd, tickBadgeSpot, tickInset } from './handleFit';

/** The handle's box in the item's own px (origin top-left). */
function box(w: number, h: number) {
  const f = cornerHandleFit(w, h);
  return { ...f, left: w - f.rightPx - f.sizePx, right: w - f.rightPx, top: f.offsetPx, bottom: f.offsetPx + f.sizePx };
}
const coversCentre = (w: number, h: number) => {
  const b = box(w, h);
  return b.left <= w / 2 && w / 2 <= b.right && b.top <= h / 2 && h / 2 <= b.bottom;
};
const sizes = (from: number) => {
  const out: [number, number][] = [];
  for (let w = from; w <= 600; w += 1) for (const h of [w, Math.round(w * 0.6), Math.round(w * 1.5)]) out.push([w, h]);
  return out;
};

describe('cornerHandleFit: inside the corner, never over the centre', () => {
  it('is always inside the item: never past its top or right edge (no overhang onto a neighbour), at every size', () => {
    for (const [w, h] of sizes(12)) {
      const b = box(w, h);
      expect(b.offsetPx, `${w}×${h}: offset`).toBeGreaterThanOrEqual(0);
      expect(b.left, `${w}×${h}: left edge inside`).toBeGreaterThanOrEqual(0);
      expect(b.bottom, `${w}×${h}: bottom edge inside`).toBeLessThanOrEqual(h);
      expect(b.right).toBeLessThanOrEqual(w);
    }
  });

  it('never covers the centre (every item 26 px and up, square or not)', () => {
    for (const [w, h] of sizes(26)) expect(coversCentre(w, h), `${w}×${h}`).toBe(false);
  });

  it('keeps 4 px round the centre clear where the item has room (68 px and up: Task 120 keeps 6 px right of it for a neighbour\'s tick box)', () => {
    for (const [w, h] of sizes(68)) {
      const b = box(w, h);
      const clearX = b.left >= w / 2 + 4 || b.right <= w / 2 - 4;
      const clearY = b.top >= h / 2 + 4 || b.bottom <= h / 2 - 4;
      expect(clearX || clearY, `${w}×${h}`).toBe(true);
    }
  });

  it('a Small item (51–56 px at 1280–1416) still gets a 24 px handle inside its corner, its centre free', () => {
    for (const w of [51, 52, 53, 54, 55, 56]) {
      const b = box(w, w);
      expect(b.sizePx, `${w}`).toBe(HANDLE_MIN_PX);
      expect(b.offsetPx, `${w}`).toBeGreaterThanOrEqual(0);
      expect(coversCentre(w, w), `${w}`).toBe(false);
    }
  });

  it('at least 24×24 (a tap target) on every item 50 px and up, never more than 28', () => {
    for (let w = 50; w <= 600; w += 7) {
      const f = cornerHandleFit(w, w);
      expect(f.sizePx).toBeGreaterThanOrEqual(HANDLE_MIN_PX);
      expect(f.sizePx).toBeLessThanOrEqual(HANDLE_MAX_PX);
    }
    expect(HANDLE_MIN_PX).toBe(24);
  });

  it('a tiny item (under 50 px) gets a smaller handle rather than one over its centre or outside it', () => {
    const f = cornerHandleFit(40, 40);
    expect(f.sizePx).toBeLessThan(HANDLE_MIN_PX);
    expect(f.offsetPx).toBe(0);
    expect(coversCentre(40, 40)).toBe(false);
  });

  it('is sized to the item: a bigger item gets a bigger handle, up to the cap', () => {
    expect(cornerHandleFit(80, 80).sizePx).toBeLessThan(cornerHandleFit(300, 300).sizePx);
    expect(cornerHandleFit(300, 300).sizePx).toBe(HANDLE_MAX_PX);
  });

  it('an unmeasured item (0 or NaN) gets the plain default, inside', () => {
    expect(cornerHandleFit(0, 0)).toEqual({ sizePx: HANDLE_MAX_PX, offsetPx: 4, rightPx: 4 });
    expect(cornerHandleFit(NaN, 50)).toEqual({ sizePx: HANDLE_MAX_PX, offsetPx: 4, rightPx: 4 });
  });
});

// Task 134 (revising Task 120): the tick box sits INSIDE its item's top-left corner, a few px in from both edges, so
// it never reaches a neighbour (tiles touch: the grid has no gap). The edit handle keeps clear of it.
describe('the edit handle and the tick box', () => {
  it('the badge: 24 px, inside the corner, the handle\'s inset mirrored (2–4 px), moved further in only when asked', () => {
    expect(TICK_BADGE_PX).toBe(24);
    expect(tickBadgeSpot(100, 100)).toEqual({ leftPx: 4, topPx: 4 });
    expect(tickBadgeSpot(64, 64)).toEqual({ leftPx: 3, topPx: 3 });
    expect(tickBadgeSpot(52, 52)).toEqual({ leftPx: 2, topPx: 2 });
    // Small at 1280 px (50 px): 1 px, so a 24 px handle in the top-right corner keeps a px clear of it.
    expect(tickBadgeSpot(50, 50)).toEqual({ leftPx: 1, topPx: 1 });
    expect(tickBadgeSpot(100, 100, 0, 3, 5)).toEqual({ leftPx: 7, topPx: 9 });
    expect(tickBadgeSpot(100, 100, 0, NaN, -2)).toEqual(tickBadgeSpot(100, 100));
    expect(tickBadgeSpot(NaN, 0)).toEqual({ leftPx: 4, topPx: 4 });
  });

  // Task 5.A8c (W7, owner 2026-12-22: "a"): a tile's tick box lies over the top-left corner of its icon, so it covers
  // no text (R9: the name above the icon, the description below it), kept inside the tile and clear of its edit handle.
  it('a tile with an icon: over the icon\'s top-left corner, inside the tile, clear of its edit handle', () => {
    // Medium at 1366 px (107 px): the icon's box at (26, 26).
    expect(tickBadgeSpot(107, 107, 0, 0, 0, { leftPx: 26, topPx: 26 })).toEqual({ leftPx: 26, topPx: 26 });
    // Large: (46, 49).
    expect(tickBadgeSpot(214, 214, 0, 0, 0, { leftPx: 46, topPx: 49 })).toEqual({ leftPx: 46, topPx: 49 });
    // Small with a two-line name (54 px, the icon's box at (5, 29)): it still fits inside the tile, under the name.
    expect(tickBadgeSpot(54, 54, 0, 0, 0, { leftPx: 5, topPx: 29 })).toEqual({ leftPx: 5, topPx: 29 });
    // Small with a one-line name (the icon's box at (5, 20)): its edit handle reaches down to 26 px, so it moves left,
    // clear of the handle by a px.
    const f = cornerHandleFit(54, 54);
    const s = tickBadgeSpot(54, 54, 0, 0, 0, { leftPx: 5, topPx: 20 });
    expect(s.topPx).toBe(20);
    expect(s.leftPx + TICK_BADGE_PX).toBeLessThanOrEqual(54 - f.rightPx - f.sizePx - 1);
    // Too low for the tile (a tiny tile): kept inside it.
    expect(tickBadgeSpot(40, 40, 0, 0, 0, { leftPx: 4, topPx: 30 })).toEqual({ leftPx: 1, topPx: 40 - 1 - TICK_BADGE_PX });
    // Not measured (no layout yet), or no icon: the corner, as every other item.
    expect(tickBadgeSpot(0, 0, 0, 0, 0, { leftPx: 0, topPx: 0 })).toEqual(tickBadgeSpot(0, 0));
    expect(tickBadgeSpot(107, 107, 0, 0, 0, null)).toEqual(tickBadgeSpot(107, 107));
    // Never over the centre (a click in the middle reaches the tile): a 64 px minimised folder on small cells, its
    // preview's box at (14, 21), goes left of the centre. Only an item too small for that and for below it (under
    // about 50 px, whose corner covers its centre too) keeps the spot over its icon.
    expect(tickBadgeSpot(64, 64, 0, 0, 0, { leftPx: 14, topPx: 21 })).toEqual({ leftPx: 7, topPx: 21 });
    for (let w = 26; w <= 300; w++) for (const [l, t] of [[w / 5, w / 5], [w / 4, w / 3], [3, w / 2 - 6]]) {
      const s = tickBadgeSpot(w, w, 0, 0, 0, { leftPx: l, topPx: t });
      const over = s.leftPx < w / 2 && w / 2 < s.leftPx + TICK_BADGE_PX && s.topPx < w / 2 && w / 2 < s.topPx + TICK_BADGE_PX;
      if (over) expect(w, `${w} px: over the centre only on an item with no room to keep it free`).toBeLessThan(52);
    }
    // A neighbour's grip still moves it further in.
    expect(tickBadgeSpot(107, 107, 0, 3, 0, { leftPx: 26, topPx: 26 })).toEqual({ leftPx: 29, topPx: 26 });
  });

  it('always wholly inside the item, never on its edge line, at every size', () => {
    for (const [w, h] of sizes(26).filter(([, h]) => h >= 26)) {
      const s = tickBadgeSpot(w, h);
      expect(s.leftPx, `${w}×${h}`).toBeGreaterThanOrEqual(TICK_INSET_MIN_PX);
      expect(s.topPx, `${w}×${h}`).toBeGreaterThanOrEqual(TICK_INSET_MIN_PX);
      expect(s.leftPx + TICK_BADGE_PX, `${w}×${h}`).toBeLessThanOrEqual(w);
      expect(s.topPx + TICK_BADGE_PX, `${w}×${h}`).toBeLessThanOrEqual(h);
    }
  });

  it('follows the corner: the round badge never pokes out of a corner rounder than itself', () => {
    // HOPS's corners (8 px Rounded, 12 px link tiles) are no rounder than the badge: the usual inset holds.
    expect(tickInset(100, 100, 8)).toBe(4);
    expect(tickInset(100, 100, 12)).toBe(4);
    for (const r of [13, 16, 20, 30, 40]) {
      const i = tickInset(100, 100, r);
      const c = i + TICK_BADGE_PX / 2;
      // The badge's centre is at least its radius inside the corner's arc.
      expect(Math.SQRT2 * Math.max(0, r - c) + TICK_BADGE_PX / 2, `radius ${r}`).toBeLessThanOrEqual(r + 0.01);
    }
  });

  it('every item 50 px and up: the handle is a full 24 px or more, right of the badge with a px between', () => {
    for (const [w, h] of sizes(50).filter(([, h]) => h >= 50)) {
      const b = box(w, h);
      expect(b.sizePx, `${w}×${h}`).toBeGreaterThanOrEqual(HANDLE_MIN_PX);
      expect(b.left, `${w}×${h}: clear of its own tick box`).toBeGreaterThan(tickBadgeEnd(w, h));
    }
  });

  it('the smallest tiles at an editing width (40 px at 1024, 50 px at 1280): centre free; 50 px and up clear of the badge', () => {
    for (const w of [40, 44, 50, 52, 64]) {
      const b = box(w, w);
      if (w >= 50) expect(b.left, `${w}`).toBeGreaterThan(tickBadgeEnd(w, w));
      expect(coversCentre(w, w), `${w}`).toBe(false);
    }
  });

  it('an item under 50 px: the handle is never smaller than before Task 120 (review I1)', () => {
    // Before Task 120: max(12, ceil(longer side / 2) - 1), at most 23 and the shorter side.
    const before = (w: number, h: number) => Math.min(Math.max(12, Math.ceil(Math.max(w, h) / 2) - 1), 23, Math.floor(Math.min(w, h)));
    for (let w = 26; w < 50; w++) for (const h of [w, Math.round(w * 0.6), Math.round(w * 1.5)]) {
      const f = cornerHandleFit(w, h);
      if (f.sizePx >= HANDLE_MIN_PX) continue; // (a tall item may have room for a 24 px one)
      expect(f.sizePx, `${w}×${h}`).toBe(before(w, h));
      expect(f.rightPx, `${w}×${h}`).toBeGreaterThanOrEqual(0);
      expect(coversCentre(w, h), `${w}×${h}`).toBe(false);
    }
  });
});
