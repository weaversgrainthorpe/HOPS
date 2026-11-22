/**
 * Where an item's corner edit handle goes: INSIDE the item's
 * top-right corner, sized to the item, and NEVER over its centre, so a click or tap in the middle
 * always reaches the item (opens a minimised folder, selects a tile) and never opens the Edit dialog
 * by accident. It never hangs outside the item: there it covered a neighbour's corner, and on touch
 * (where the handle is always shown) a tap on the neighbour opened the wrong item's dialog. The same
 * rule holds with a mouse.
 *
 * - The handle is a square of HANDLE_MIN_PX … HANDLE_MAX_PX (a 24 px tap target), about a fifth of
 *   the item's shorter side, inset from the corner by 2–4 px.
 * - Where it can, it keeps CENTRE_CLEAR_PX clear round the centre on one axis (left of / right of, or
 *   above / below it). A Small item (51–56 px) has no room for that margin: the inset shrinks (down to
 *   the corner itself) until the centre is just free — a 24 px handle still fits.
 * - Only an item under about 50 px, too small for even that, gets a smaller handle (down to
 *   HANDLE_TINY_PX), in the very corner, so its centre stays free.
 * - It keeps clear of the tick boxes (Task 120): on every item 50 px and up its right inset is at least
 *   HANDLE_RIGHT_MIN_PX, so the badge of a tile right next to it (which reaches TICK_OUT_X_PX over its edge) never
 *   meets it, and its left edge stays right of the item's own badge (TICK_BADGE_END_PX). An item under 50 px has no
 *   room for both badges and a handle: its handle keeps its size from before (never shrunk for the badges) and a
 *   badge may lie over a few px of it; the item's menu has Edit… (fix round 1, review I1).
 */
export const HANDLE_MIN_PX = 24;
export const HANDLE_MAX_PX = 28;
/** The smallest handle, on an item too small for a 24 px one beside its centre. */
export const HANDLE_TINY_PX = 12;
/** The space kept round the item's centre where there is room. */
export const CENTRE_CLEAR_PX = 4;

/**
 * THE tick box spot (Task 120, owner 2026-11-22: the corner badge): every tick box (a tile of any type and size, a
 * note of any shape, a folder open, minimised or open inside another) is a 24 px badge on its item's top-left
 * corner point, roughly half on the item and half outside it: TICK_OUT_X_PX left of the item's left edge and
 * TICK_OUT_Y_PX above its top edge. Nothing moves or shrinks to make room for it, in view or edit mode; it may cover
 * the first letter or two of a long name (accepted). Where a container clips at that edge (a folder open in place's
 * body), it is moved in just enough to show in full (TickBox).
 */
export const TICK_BADGE_PX = 24;
export const TICK_OUT_X_PX = 5;
export const TICK_OUT_Y_PX = 8;
/** Where the badge ends inside its item, from the item's left edge (px). */
export const TICK_BADGE_END_PX = TICK_BADGE_PX - TICK_OUT_X_PX;
/** The edit handle's least right inset: 1 px clear of the badge of a tile right next to the item. */
export const HANDLE_RIGHT_MIN_PX = TICK_OUT_X_PX + 1;

/**
 * The tick box's place from its item's top-left corner (px), moved in by `clipX` / `clipY` px where a container
 * clips the item's left or top edge (or, down, below the badge of the folder it is in). The one rule for every kind
 * of item.
 */
export function tickBadgeSpot(clipX = 0, clipY = 0): { leftPx: number; topPx: number } {
  const c = (v: number) => (Number.isFinite(v) && v > 0 ? v : 0);
  return { leftPx: c(clipX) - TICK_OUT_X_PX, topPx: c(clipY) - TICK_OUT_Y_PX };
}

export interface HandleFit {
  /** The handle's side, px. */
  sizePx: number;
  /** Its distance in from the item's top edge, px (never negative: always inside). */
  offsetPx: number;
  /** Its distance in from the item's right edge, px: at least HANDLE_RIGHT_MIN_PX (clear of a neighbour's badge). */
  rightPx: number;
}

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));

const rightOf = (o: number) => Math.max(o, HANDLE_RIGHT_MIN_PX);

/**
 * Whether a handle of side `s`, `o` px down from the top (and rightOf(o) px in from the right) of a w×h item, keeps
 * `m` px clear of the centre on one axis (m = 0: the centre point itself is not under it), and is clear of the
 * item's own tick box.
 */
function clear(w: number, h: number, s: number, o: number, m: number): boolean {
  const left = w - rightOf(o) - s;
  const bottom = o + s;
  if (left < TICK_BADGE_END_PX + 1) return false;
  return m > 0 ? left >= w / 2 + m || bottom <= h / 2 - m : left > w / 2 || bottom < h / 2;
}

/** The fit before Task 120 (no room kept for the tick boxes): its size is the least a handle is ever drawn at. */
function fitBefore(w: number, h: number): HandleFit {
  const oldClear = (s: number, o: number, m: number) => {
    const left = w - o - s, bottom = o + s;
    return m > 0 ? left >= w / 2 + m || bottom <= h / 2 - m : left > w / 2 || bottom < h / 2;
  };
  const short = Math.min(w, h);
  const inset = clamp(Math.round(short * 0.04), 2, 4);
  const want = clamp(Math.round(short * 0.22), HANDLE_MIN_PX, HANDLE_MAX_PX);
  for (let s = want; s >= HANDLE_MIN_PX; s--) if (oldClear(s, inset, CENTRE_CLEAR_PX)) return { sizePx: s, offsetPx: inset, rightPx: inset };
  for (let o = inset; o >= 0; o--) if (oldClear(HANDLE_MIN_PX, o, 0)) return { sizePx: HANDLE_MIN_PX, offsetPx: o, rightPx: o };
  const s = Math.max(HANDLE_TINY_PX, Math.ceil(Math.max(w, h) / 2) - 1);
  return { sizePx: Math.min(s, HANDLE_MIN_PX - 1, Math.floor(short)), offsetPx: 0, rightPx: 0 };
}

/**
 * The handle's fit: clear of both tick boxes where the item has room (fitBeside), and never drawn smaller than
 * before Task 120 (review I1): where keeping clear would shrink it, it keeps its old place and size, and a badge may
 * lie over a few px of it (the one named exception: items under 50 px across or down; the item's menu has Edit…).
 */
export function cornerHandleFit(widthPx: number, heightPx: number): HandleFit {
  const fresh = fitBeside(widthPx, heightPx);
  if (!(Number.isFinite(widthPx) && widthPx > 0 && Number.isFinite(heightPx) && heightPx > 0)) return fresh;
  const before = fitBefore(widthPx, heightPx);
  return fresh.sizePx < before.sizePx ? before : fresh;
}

function fitBeside(widthPx: number, heightPx: number): HandleFit {
  const w = widthPx, h = heightPx;
  if (!(Number.isFinite(w) && w > 0 && Number.isFinite(h) && h > 0)) {
    return { sizePx: HANDLE_MAX_PX, offsetPx: 4, rightPx: HANDLE_RIGHT_MIN_PX };
  }
  const short = Math.min(w, h);
  const inset = clamp(Math.round(short * 0.04), 2, 4);
  const want = clamp(Math.round(short * 0.22), HANDLE_MIN_PX, HANDLE_MAX_PX);
  // Roomy: the wanted size (or down to 24) at the usual inset, with the margin round the centre.
  for (let s = want; s >= HANDLE_MIN_PX; s--) {
    if (clear(w, h, s, inset, CENTRE_CLEAR_PX)) return { sizePx: s, offsetPx: inset, rightPx: rightOf(inset) };
  }
  // Small: a 24 px handle, the inset shrinking towards the corner until the centre is free.
  for (let o = inset; o >= 0; o--) {
    if (clear(w, h, HANDLE_MIN_PX, o, 0)) return { sizePx: HANDLE_MIN_PX, offsetPx: o, rightPx: rightOf(o) };
  }
  // Tiny (an item under 50 px: no room for its own badge, a 24 px handle and the next tile's badge side by side):
  // the handle keeps exactly its size from before Task 120 (never smaller), in the very top corner, short of the
  // centre. It sits as far right of the item's own badge as it can, then as clear of the next tile's badge as the
  // room allows; where they still meet, the badge lies over a few px of it (review I1, the one named exception: the
  // item's menu has Edit… at full size, and a double-click edits too).
  const s = Math.min(Math.max(HANDLE_TINY_PX, Math.ceil(Math.max(w, h) / 2) - 1), HANDLE_MIN_PX - 1, Math.floor(short));
  let r = clamp(w - s - (TICK_BADGE_END_PX + 1), 0, HANDLE_RIGHT_MIN_PX);
  // The centre stays free: right of it (left edge past w/2) unless the handle is already above it.
  if (!(s < h / 2)) r = Math.max(0, Math.min(r, Math.ceil(w / 2 - s) - 1));
  return { sizePx: s, offsetPx: 0, rightPx: r };
}
