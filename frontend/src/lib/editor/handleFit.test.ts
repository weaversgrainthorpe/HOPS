// an item's edit handle sits INSIDE its top-right
// corner, sized to the item, and never covers the item's centre — so a click or tap in the middle
// always reaches the item (opens a minimised folder, selects a tile), never the Edit dialog. It never
// hangs outside the item (on touch a hung handle covered a neighbour's corner and took
// its taps), with a mouse or on touch alike.
import { describe, it, expect } from 'vitest';
import { cornerHandleFit, HANDLE_MIN_PX, HANDLE_MAX_PX, TICK_BADGE_MIN_PX, TICK_BADGE_PX, TICK_INSET_MIN_PX, TICK_TARGET_PX, tickBadgeEnd, tickBadgeSpot, tickInset, tickTargetSpot, type TickText } from './handleFit';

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
    expect(tickBadgeSpot(100, 100)).toEqual({ leftPx: 4, topPx: 4, sizePx: 24 });
    expect(tickBadgeSpot(64, 64)).toEqual({ leftPx: 3, topPx: 3, sizePx: 24 });
    expect(tickBadgeSpot(52, 52)).toEqual({ leftPx: 2, topPx: 2, sizePx: 24 });
    // Small at 1280 px (50 px): 1 px, so a 24 px handle in the top-right corner keeps a px clear of it.
    expect(tickBadgeSpot(50, 50)).toEqual({ leftPx: 1, topPx: 1, sizePx: 24 });
    expect(tickBadgeSpot(100, 100, 0, 3, 5)).toEqual({ leftPx: 7, topPx: 9, sizePx: 24 });
    expect(tickBadgeSpot(100, 100, 0, NaN, -2)).toEqual(tickBadgeSpot(100, 100));
    expect(tickBadgeSpot(NaN, 0)).toEqual({ leftPx: 4, topPx: 4, sizePx: 24 });
  });

  // Task 5.A8c (W7, owner 2026-12-22: "a"): a tile's tick box lies over the top-left corner of its icon, so it covers
  // no text (R9: the name above the icon, the description below it), kept inside the tile and clear of its edit handle.
  it('a tile with an icon: over the icon\'s top-left corner, inside the tile, clear of its edit handle', () => {
    // Medium at 1366 px (107 px): the icon's box at (26, 26).
    expect(tickBadgeSpot(107, 107, 0, 0, 0, { leftPx: 26, topPx: 26 })).toEqual({ leftPx: 26, topPx: 26, sizePx: 24 });
    // Large: (46, 49).
    expect(tickBadgeSpot(214, 214, 0, 0, 0, { leftPx: 46, topPx: 49 })).toEqual({ leftPx: 46, topPx: 49, sizePx: 24 });
    // Small with a two-line name (54 px, the icon's box at (5, 29)): it still fits inside the tile, under the name.
    expect(tickBadgeSpot(54, 54, 0, 0, 0, { leftPx: 5, topPx: 29 })).toEqual({ leftPx: 5, topPx: 29, sizePx: 24 });
    // Small with a one-line name (the icon's box at (5, 20)): its edit handle reaches down to 26 px, so it moves left,
    // clear of the handle by a px.
    const f = cornerHandleFit(54, 54);
    const s = tickBadgeSpot(54, 54, 0, 0, 0, { leftPx: 5, topPx: 20 });
    expect(s.topPx).toBe(20);
    expect(s.leftPx + TICK_BADGE_PX).toBeLessThanOrEqual(54 - f.rightPx - f.sizePx - 1);
    // Too low for the tile (a tiny tile): kept inside it.
    expect(tickBadgeSpot(40, 40, 0, 0, 0, { leftPx: 4, topPx: 30 })).toEqual({ leftPx: 1, topPx: 40 - 1 - TICK_BADGE_PX, sizePx: 24 });
    // Not measured (no layout yet), or no icon: the corner, as every other item.
    expect(tickBadgeSpot(0, 0, 0, 0, 0, { leftPx: 0, topPx: 0 })).toEqual(tickBadgeSpot(0, 0));
    expect(tickBadgeSpot(107, 107, 0, 0, 0, null)).toEqual(tickBadgeSpot(107, 107));
    // Never over the centre (a click in the middle reaches the tile): a 64 px minimised folder on small cells, its
    // preview's box at (14, 21), goes left of the centre. Only an item too small for that and for below it (under
    // about 50 px, whose corner covers its centre too) keeps the spot over its icon.
    expect(tickBadgeSpot(64, 64, 0, 0, 0, { leftPx: 14, topPx: 21 })).toEqual({ leftPx: 7, topPx: 21, sizePx: 24 });
    for (let w = 26; w <= 300; w++) for (const [l, t] of [[w / 5, w / 5], [w / 4, w / 3], [3, w / 2 - 6]]) {
      const s = tickBadgeSpot(w, w, 0, 0, 0, { leftPx: l, topPx: t });
      const over = s.leftPx < w / 2 && w / 2 < s.leftPx + TICK_BADGE_PX && s.topPx < w / 2 && w / 2 < s.topPx + TICK_BADGE_PX;
      if (over) expect(w, `${w} px: over the centre only on an item with no room to keep it free`).toBeLessThan(52);
    }
    // A neighbour's grip still moves it further in.
    expect(tickBadgeSpot(107, 107, 0, 3, 0, { leftPx: 26, topPx: 26 })).toEqual({ leftPx: 29, topPx: 26, sizePx: 24 });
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

// Task 5.B1b part 0 (controller, 2026-12-22: R9 is firm): a tile's tick box never covers its text. Where the 24 px badge
// would, it goes where it covers none (over the icon's corner, the top-left corner, the bottom-left corner); on a Small,
// Small+ or Medium item with no room for 24 px it is drawn smaller (down to 12 px, the edit handle's smallest), and its click
// target stays 24 px inside the item. The boxes below are those measured on HOPS's pages (tick-covers-no-text.spec.ts).
describe('the tick box covers no text (R9)', () => {
  const line = (left: number, top: number, right: number, bottom: number): TickText => ({ left, top, right, bottom });
  const under = (at: { leftPx: number; topPx: number; sizePx: number }, text: TickText[]) =>
    text.filter((q) => Math.min(at.leftPx + at.sizePx, q.right) - Math.max(at.leftPx, q.left) > 0 && Math.min(at.topPx + at.sizePx, q.bottom) - Math.max(at.topPx, q.top) > 0);

  it('the smallest drawn size is the edit handle\'s smallest; the target is 24 px', () => {
    expect(TICK_BADGE_MIN_PX).toBe(12);
    expect(TICK_TARGET_PX).toBe(24);
  });

  it('a Small tile whose name takes two lines (1366 px: 54 px, "Pi-hole admin"): smaller, under the name, over the icon', () => {
    const text = [line(6.8, 5.1, 46.8, 18.1), line(9.1, 17.3, 44.5, 31.3)];
    const icon = { leftPx: 5.1, topPx: 33.5 };
    // Before: the 24 px badge reached 2 px up into the name.
    expect(under({ ...tickBadgeSpot(53.6, 53.6, 0, 0, 0, icon), sizePx: 24 }, text)).not.toEqual([]);
    const s = tickBadgeSpot(53.6, 53.6, 0, 0, 0, icon, text, true);
    expect(under(s, text)).toEqual([]);
    expect(s.sizePx).toBeGreaterThanOrEqual(TICK_BADGE_MIN_PX);
    expect(s.sizePx).toBeLessThan(24);
    expect(s.leftPx).toBeCloseTo(5.1, 1);
    expect(s.topPx).toBeGreaterThanOrEqual(31.3);
    expect(s.topPx + s.sizePx).toBeLessThanOrEqual(53.6 - TICK_INSET_MIN_PX);
    // The largest that fits: one more px would reach the name or past the item's edge.
    expect(53.6 - TICK_INSET_MIN_PX - (s.sizePx + 1)).toBeLessThan(31.3);
  });

  it('a text-only Small tile (1366 px, "Text only tile"): smaller, in the corner, clear of its first line', () => {
    const text = [line(14.9, 13.6, 38.7, 26.6), line(4.1, 25.8, 49.5, 39.8)];
    const s = tickBadgeSpot(53.6, 53.6, 0, 0, 0, null, text, true);
    expect(under(s, text)).toEqual([]);
    expect(s.sizePx).toBeGreaterThanOrEqual(TICK_BADGE_MIN_PX);
    expect([s.leftPx, s.topPx]).toEqual([2, 2]);
  });

  it('at 1024 px a Small tile is 39 px: under its one-line name, off the centre', () => {
    const text = [line(4, 4, 35.4, 15)];
    const s = tickBadgeSpot(39.4, 39.4, 0, 0, 0, { leftPx: 4, topPx: 18 }, text, true);
    expect(under(s, text)).toEqual([]);
    const c = 39.4 / 2;
    expect(s.leftPx < c && c < s.leftPx + s.sizePx && s.topPx < c && c < s.topPx + s.sizePx, 'over the centre').toBe(false);
    expect(s.sizePx).toBeGreaterThanOrEqual(TICK_BADGE_MIN_PX);
  });

  it('a bigger item keeps 24 px: it goes where a 24 px badge covers no text, or, with no such place, stays', () => {
    // A text-only Medium+ tile at 1024 px (118 px) with a three-line name: the corner covers it, the bottom-left doesn't.
    const text = [line(25.9, 27.3, 92.1, 46.3), line(24.5, 49.1, 93.5, 68.1), line(28.7, 71, 89.3, 90)];
    const s = tickBadgeSpot(118.1, 118.1, 0, 0, 0, null, text, false);
    expect(s.sizePx).toBe(24);
    expect(under(s, text)).toEqual([]);
    expect([s.leftPx, s.topPx]).toEqual([4, 118.1 - TICK_INSET_MIN_PX - 24]);
    // No 24 px place free of its text, and above Medium: it is never drawn smaller, and keeps the corner.
    const full = [line(5, 5, 74, 74)];
    expect(tickBadgeSpot(78.7, 78.7, 0, 0, 0, null, full, false)).toEqual(tickBadgeSpot(78.7, 78.7));
  });

  // Owner, 2026-12-22 ("yes to all three"): Medium by the same rule. Measured at 1024 px.
  it('a text-only Medium tile (1024 px: 79 px, "Pi-hole admin"): smaller, in its bottom-left corner, under its last line', () => {
    const text = [line(11, 19, 67, 38), line(18, 40, 60, 59)];
    const s = tickBadgeSpot(78.7, 78.7, 0, 0, 0, null, text, true);
    expect(under(s, text)).toEqual([]);
    expect([s.leftPx, s.sizePx]).toEqual([3, 18]); // (the top-left corner holds only 16 px)
    expect(s.topPx).toBeCloseTo(59.7, 1);
  });

  it('a Small item with text everywhere keeps its 24 px spot (no place clear of text, even at 12 px)', () => {
    const full = [line(4, 4, 35.4, 35.4)];
    expect(tickBadgeSpot(39.4, 39.4, 0, 0, 0, null, full, true)).toEqual(tickBadgeSpot(39.4, 39.4));
  });

  it('no text given, or none under the badge: exactly the spot before', () => {
    for (let w = 60; w <= 300; w += 7) {
      const icon = { leftPx: w / 5, topPx: w / 4 };
      expect(tickBadgeSpot(w, w, 0, 0, 0, icon, [], true)).toEqual(tickBadgeSpot(w, w, 0, 0, 0, icon));
      expect(tickBadgeSpot(w, w, 0, 0, 0, icon, [line(w - 3, w - 3, w - 1, w - 1)], true)).toEqual(tickBadgeSpot(w, w, 0, 0, 0, icon));
    }
  });

  it('its 24 px target: around the smaller badge, inside the item, clear of the edit handle', () => {
    for (const w of [39.4, 50, 53.6, 59, 64.1, 75, 76.7, 80.4]) for (const at of [
      { leftPx: 2, topPx: 2, sizePx: 12 }, { leftPx: 5, topPx: w - 1 - 19, sizePx: 19 }, { leftPx: 1, topPx: w / 2 + 1, sizePx: 14 },
      // Close to the middle on one side: left of it, below it, above it.
      ...(w < 50 ? [] : [{ leftPx: w / 2 - 1 - 18, topPx: w / 2 - 9, sizePx: 18 }, { leftPx: 4, topPx: w / 2 - 1 - 13, sizePx: 13 }])
    ]) {
      const t = tickTargetSpot(w, w, at);
      const left = at.leftPx + t.leftPx, top = at.topPx + t.topPx;
      expect(left, `${w}: inside`).toBeGreaterThanOrEqual(-0.01);
      expect(top, `${w}: inside`).toBeGreaterThanOrEqual(-0.01);
      expect(left + TICK_TARGET_PX, `${w}: inside`).toBeLessThanOrEqual(w + 0.01);
      expect(top + TICK_TARGET_PX, `${w}: inside`).toBeLessThanOrEqual(w + 0.01);
      // It holds the whole badge.
      expect(left).toBeLessThanOrEqual(at.leftPx + 0.01);
      expect(top).toBeLessThanOrEqual(at.topPx + 0.01);
      expect(left + TICK_TARGET_PX).toBeGreaterThanOrEqual(at.leftPx + at.sizePx - 0.01);
      expect(top + TICK_TARGET_PX).toBeGreaterThanOrEqual(at.topPx + at.sizePx - 0.01);
      if (w >= 50) {
        const f = cornerHandleFit(w, w);
        const meets = left + TICK_TARGET_PX > w - f.rightPx - f.sizePx - 1 && top < f.offsetPx + f.sizePx;
        expect(meets, `${w}: clear of the edit handle`).toBe(false);
      }
    }
    // A 24 px badge is its own target.
    expect(tickTargetSpot(100, 100, { leftPx: 4, topPx: 4, sizePx: 24 })).toEqual({ leftPx: 0, topPx: 0 });
  });

  // A9 (2026-12-23): a 50 px minimised folder at half a pixel: its tick box's target began 1 px below its middle, and the
  // browser gave it a click in the middle, which ticked the folder instead of opening it.
  it('the badge and its target keep off the item\'s middle, wherever its icon and text are, from 50 px', () => {
    let n = 0;
    const onMiddle: string[] = [], lost: string[] = [], onHandle: string[] = [];
    for (let w = 50; w <= 110; w += 0.7) for (let il = 2; il < w - 12; il += 5) for (let top = 10; top < w - 8; top += 4) for (const lines of [1, 2]) for (const tw of [0.5, 0.75, 0.98]) {
      const text = Array.from({ length: lines }, (_, k) => line(w / 2 - (w * tw) / 2, 3 + k * 13, w / 2 + (w * tw) / 2, 15 + k * 13));
      const b = tickBadgeSpot(w, w, 8, 0, 0, { leftPx: il, topPx: top }, text, true);
      const t = tickTargetSpot(w, w, b), x = b.leftPx + t.leftPx, y = b.topPx + t.topPx, c = w / 2, f = cornerHandleFit(w, w);
      const what = `${w.toFixed(1)} px, icon (${il}, ${top}), ${lines} line(s) ${tw}: ${JSON.stringify(b)} target (${x}, ${y})`;
      if (x < c + 1.48 && x + 24 > c + 0.02 && y < c + 1.48 && y + 24 > c + 0.02) onMiddle.push(what);
      if (x > b.leftPx + 0.02 || y > b.topPx + 0.02 || x + 24 < b.leftPx + b.sizePx - 0.02 || y + 24 < b.topPx + b.sizePx - 0.02) lost.push(what);
      if (b.sizePx < 24 && y < f.offsetPx + f.sizePx - 0.02 && x + 24 > w - f.rightPx - f.sizePx) onHandle.push(what);
      n++;
    }
    expect({ onMiddle: onMiddle.slice(0, 5), lost: lost.slice(0, 5), onHandle: onHandle.slice(0, 5) }).toEqual({ onMiddle: [], lost: [], onHandle: [] });
    expect(n).toBeGreaterThan(20_000);
  });
});
