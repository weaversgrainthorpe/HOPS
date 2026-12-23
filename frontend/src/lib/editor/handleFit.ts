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
 * - It keeps clear of the item's own tick box (Task 134): its left edge stays right of the badge (tickBadgeEnd). The
 *   badge sits inside the item's top-left corner, so nothing of a neighbour's reaches this corner any more. An item
 *   under 50 px has no room for both side by side: its handle keeps its size from before Task 120 (never shrunk for
 *   the badge) and the badge may lie over a few px of it; the item's menu has Edit… (Task 120 fix round 1, review I1).
 */
export const HANDLE_MIN_PX = 24;
export const HANDLE_MAX_PX = 28;
/** The smallest handle, on an item too small for a 24 px one beside its centre. */
export const HANDLE_TINY_PX = 12;
/** The space kept round the item's centre where there is room. */
export const CENTRE_CLEAR_PX = 4;

/**
 * THE tick box spot (Task 134, owner 2026-11-22, revising Task 120's corner badge): every tick box (a tile of any type
 * and size, a note of any shape, a folder open, minimised or open inside another) is a 24 px badge INSIDE its item's
 * top-left corner, a few px in from both edges: the edit handle's own inset, mirrored (2–4 px by the item's size). It
 * never reaches past its item, so it never touches a neighbour, its edit handle or the item above. Nothing moves or
 * shrinks to make room for it, in view or edit mode. A tile with an icon (and a minimised folder) has it over its
 * icon's top-left corner instead, so it covers no text (Task 5.A8c, W7, owner 2026-12-22: "a"; tickBadgeSpot's icon).
 */
export const TICK_BADGE_PX = 24;
/** The least inset from the item's edges (px): the badge never lies on the item's edge line. */
export const TICK_INSET_MIN_PX = 1;
const TICK_INSET_MAX_PX = 4;
/**
 * The room a folder's bar keeps at its left for the tick box (Task 134 part C, owner 2026-11-22: folder names make
 * room): the most the badge reaches in (its largest inset and its size) and a 2 px gap, from the folder's outer edge.
 * The bar's name and icon start after it, in view and edit mode alike, so nothing moves when edit mode turns on.
 * Twin of app.css --tick-room.
 */
export const TICK_ROOM_PX = TICK_INSET_MAX_PX + TICK_BADGE_PX + 2;

/**
 * The badge's inset from its item's left and top edges (px), the same both ways:
 *  - the edit handle's usual inset (2–4 px, about 4 % of the item's shorter side), mirrored;
 *  - on a Small item (50–51 px across) less, down to TICK_INSET_MIN_PX, so a 24 px handle in the top-right corner
 *    still keeps a px clear of it;
 *  - more where the corner is rounder than the badge (radius over 12 px), so the round badge never pokes out of it.
 */
export function tickInset(widthPx: number, heightPx: number, radiusPx = 0): number {
  const ok = (v: number) => Number.isFinite(v) && v > 0;
  let i = TICK_INSET_MAX_PX;
  if (ok(widthPx) && ok(heightPx)) {
    const usual = clamp(Math.round(Math.min(widthPx, heightPx) * 0.04), 2, TICK_INSET_MAX_PX);
    const room = Math.floor(widthPx) - 2 * HANDLE_MIN_PX - 1;
    i = clamp(Math.min(usual, room), TICK_INSET_MIN_PX, TICK_INSET_MAX_PX);
  }
  const R = TICK_BADGE_PX / 2;
  // A circle of radius R stays inside a corner of radius r > R when its centre is (r - R)(1 - 1/√2) further in.
  if (ok(radiusPx) && radiusPx > R) i = Math.max(i, Math.ceil((radiusPx - R) * (1 - Math.SQRT1_2)));
  return i;
}

/**
 * The smallest a tick box is drawn: the edit handle's smallest (HANDLE_TINY_PX). Only a Small, Small+ or Medium item's, and
 * only where a 24 px one would cover its text (tickBadgeSpot).
 */
export const TICK_BADGE_MIN_PX = HANDLE_TINY_PX;
/**
 * A tick box's click target, whatever size it is drawn: 24 x 24 px (WCAG 2.5.8, R10), as Folder's bar-fix is, and
 * inside its item (tickTargetSpot).
 */
export const TICK_TARGET_PX = 24;

/** A line of an item's text as drawn, px from the item's outer top-left. */
export type TickText = { left: number; top: number; right: number; bottom: number };

/**
 * The tick box's place from its item's top-left corner (px), and the size it is drawn: tickInset in from both edges,
 * moved further in by `moveX` / `moveY` px where TickBox finds something it must not cover (a neighbour's resize grip
 * reaching onto the corner, or the badge of the folder open in place the item is in). The one rule for every kind of
 * item.
 *
 * A tile with an icon (and a minimised folder, drawn as a tile is: its preview is its icon) passes `icon`, its icon's
 * box's top-left corner from the item's outer top-left (px). Its badge then lies over that corner of the icon
 * instead (Task 5.A8c, W7, owner 2026-12-22: "a"), so it covers no text: the name is above the icon and the
 * description below it (R9: "Text is never covered by a tick box"). It is an overlay of edit mode only: nothing in
 * the tile moves or shrinks for it, in view or edit mode. It stays wholly inside the tile, left of the tile's own edit
 * handle where the two would meet, and off the tile's centre, so a click or tap in the middle still reaches the tile
 * (left of the centre, else below it; an item too small for either, under about 50 px, can't keep it free). A tile with
 * no icon (No icon: its text centred) and a note keep the corner. A note's tick box may lie over its heading: the owner's
 * ruling (2026-12-22, "yes to all three").
 *
 * A tile or minimised folder also passes `text`, each line of its text as drawn (Task 5.B1b, R9 firm). Where the
 * badge would cover any of it, it goes to the first of these that covers none: over the icon's corner, the item's
 * top-left corner, its bottom-left corner. On a Small, Small+ or Medium item (`mayShrink`: by size class;
 * Medium: owner, 2026-12-22, "yes to all three") where none has room for 24 px, it is drawn smaller, the largest that has (down to
 * TICK_BADGE_MIN_PX), at the first of those places; its click target stays 24 px (tickTargetSpot). Where nothing has
 * room even then, it keeps the spot above at 24 px.
 */
export function tickBadgeSpot(
  widthPx: number, heightPx: number, radiusPx = 0, moveX = 0, moveY = 0, icon: { leftPx: number; topPx: number } | null = null,
  text: readonly TickText[] = [], mayShrink = false
): { leftPx: number; topPx: number; sizePx: number } {
  const c = (v: number) => (Number.isFinite(v) && v > 0 ? v : 0);
  const i = tickInset(widthPx, heightPx, radiusPx);
  const first = (icon ? tickOverIcon(widthPx, heightPx, i, icon, TICK_BADGE_PX) : null) ?? { leftPx: i, topPx: i };
  let at = { ...first, sizePx: TICK_BADGE_PX };
  if (text.length && covers(first, TICK_BADGE_PX, text)) {
    const clear = tickClearOfText(widthPx, heightPx, i, icon, text, mayShrink ? TICK_BADGE_MIN_PX : TICK_BADGE_PX);
    if (clear) at = clear;
  }
  return { leftPx: at.leftPx + c(moveX), topPx: at.topPx + c(moveY), sizePx: at.sizePx };
}

/** Whether a badge of side `s` at `at` lies over any of `text` (by more than nothing). */
function covers(at: { leftPx: number; topPx: number }, s: number, text: readonly TickText[]): boolean {
  return text.some((q) => Math.min(at.leftPx + s, q.right) - Math.max(at.leftPx, q.left) > 0 && Math.min(at.topPx + s, q.bottom) - Math.max(at.topPx, q.top) > 0);
}

/**
 * tickBadgeSpot's place clear of text: the largest side from 24 px down to `least` that has a place covering none of
 * `text`, at the first such place (over the icon's corner, the item's top-left corner, its bottom-left corner; each else
 * a little further left), each kept inside the item, off its edit handle and off its centre as tickOverIcon keeps
 * them, with a place for its 24 px target off the centre too (an item under about 50 px has none: there, without).
 * Null: none has room.
 */
function tickClearOfText(
  w: number, h: number, inset: number, icon: { leftPx: number; topPx: number } | null, text: readonly TickText[], least: number
): { leftPx: number; topPx: number; sizePx: number } | null {
  const ok = (v: number) => Number.isFinite(v) && v > 0;
  if (!ok(w) || !ok(h)) return null;
  for (const withTarget of [true, false]) for (let s = TICK_BADGE_PX; s >= least; s--) {
    const places = [
      icon ? tickOverIcon(w, h, inset, icon, s) : null,
      tickOverIcon(w, h, inset, { leftPx: inset, topPx: inset }, s),
      tickOverIcon(w, h, inset, { leftPx: inset, topPx: h }, s)
    ];
    for (const p of places) {
      if (!p) continue;
      const beside = Math.round(besideMiddle(w / 2, s, inset) * 100) / 100;
      for (const q of beside >= TICK_INSET_MIN_PX && beside < p.leftPx ? [p, { leftPx: beside, topPx: p.topPx }] : [p]) {
        if (!covers(q, s, text) && !onCentre(w, h, q, s) && (!withTarget || targetPlace(w, h, { ...q, sizePx: s }))) return { ...q, sizePx: s };
      }
    }
  }
  return null;
}

/**
 * Where a badge's 24 x 24 px target goes, from the item's top-left (px): the nearest place to centred on the badge that
 * holds the whole badge, inside the item, left of or below its edit handle and off its middle. Null: there is none.
 */
function targetPlace(w: number, h: number, at: { leftPx: number; topPx: number; sizePx: number }): { leftPx: number; topPx: number } | null {
  const T = TICK_TARGET_PX, half = (T - at.sizePx) / 2;
  const f = cornerHandleFit(w, h);
  const handleLeft = w - f.rightPx - f.sizePx, handleBottom = f.offsetPx + f.sizePx;
  const left = Math.max(0, Math.min(at.leftPx - half, w - T)), top = Math.max(0, Math.min(at.topPx - half, h - T));
  const within = (vs: number[], badge: number, item: number) => vs.filter((v) => v >= Math.max(0, badge + at.sizePx - T) - 0.01 && v <= Math.min(badge, item - T) + 0.01);
  const xs = within([left, handleLeft - 1 - T, w / 2 - 1 - T, w / 2 - T, w / 2 + MIDDLE_AFTER_PX], at.leftPx, w);
  const ys = within([top, handleBottom, h / 2 - 1 - T, h / 2 - T, h / 2 + MIDDLE_AFTER_PX], at.topPx, h);
  let best: { leftPx: number; topPx: number } | null = null, least = Infinity;
  for (const x of xs) for (const y of ys) {
    if ((y < handleBottom && x + T > handleLeft - 1 + 0.01) || onCentre(w, h, { leftPx: x, topPx: y }, T)) continue;
    const off = Math.abs(x - left) + Math.abs(y - top);
    if (off < least) [best, least] = [{ leftPx: x, topPx: y }, off];
  }
  return best;
}

/**
 * How far right of or below the item's middle a badge or its target must start (px): the browser gives a click to what
 * starts up to a px after it (measured in Chromium, A9). Left of or above the middle it may end right at it.
 */
const MIDDLE_AFTER_PX = 1.5;

/** The left of a badge of side `s` just left of the middle `cx`: a px clear of it, or right at it where the inset leaves no px. */
const besideMiddle = (cx: number, s: number, inset: number) => (cx - 1 - s >= inset ? cx - 1 - s : Math.min(inset, cx - s));

/** Whether a badge of side `s` at `at` can take a click on the item's centre (which must reach the item). */
function onCentre(w: number, h: number, at: { leftPx: number; topPx: number }, s: number): boolean {
  const over = (start: number, c: number) => start < c + MIDDLE_AFTER_PX - 0.01 && start + s > c + 0.01;
  return over(at.leftPx, w / 2) && over(at.topPx, h / 2);
}

/**
 * tickBadgeSpot's place over an icon's corner for a badge of side `s` (24 px but on a Small, Small+ or Medium item clear of
 * its text), or null when the item or the icon isn't measured (no layout yet).
 */
function tickOverIcon(w: number, h: number, inset: number, icon: { leftPx: number; topPx: number }, s: number): { leftPx: number; topPx: number } | null {
  const ok = (v: number) => Number.isFinite(v) && v > 0;
  if (!ok(w) || !ok(h) || !Number.isFinite(icon.leftPx) || !Number.isFinite(icon.topPx) || (icon.leftPx <= 0 && icon.topPx <= 0)) return null;
  const within = (v: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, v));
  // Up to TICK_INSET_MIN_PX from the bottom and right edges: a Small tile's two-line name leaves just that room.
  let left = within(icon.leftPx, inset, w - TICK_INSET_MIN_PX - s);
  const top = within(icon.topPx, inset, h - TICK_INSET_MIN_PX - s);
  // Its own edit handle, in the top-right corner (cornerHandleFit): where the badge would meet it, the badge goes left.
  const f = cornerHandleFit(w, h);
  const handleLeft = w - f.rightPx - f.sizePx;
  if (top < f.offsetPx + f.sizePx && left + s > handleLeft - 1) left = Math.max(inset, handleLeft - 1 - s);
  // Never over the item's centre, so a click or tap in its middle always reaches the item (opens a minimised folder,
  // selects a tile), as for the edit handle: it goes left of the centre, else below it.
  const cx = w / 2, cy = h / 2;
  let spot = { left, top };
  if (onCentre(w, h, { leftPx: left, topPx: top }, s)) {
    if (cx - s >= TICK_INSET_MIN_PX) spot = { left: besideMiddle(cx, s, inset), top };
    else if (cy + MIDDLE_AFTER_PX + s <= h - TICK_INSET_MIN_PX) spot = { left, top: cy + MIDDLE_AFTER_PX };
    // (An item under about 50 px has no such room: it keeps the spot over its icon, as its corner would cover the
    // centre too, and its name.)
  }
  const r2 = (v: number) => Math.round(v * 100) / 100;
  return { leftPx: r2(spot.left), topPx: r2(spot.top) };
}

/**
 * Where a tick box drawn under 24 px puts its 24 x 24 px click target (TICK_TARGET_PX), from the badge's own top-left
 * (px): centred on the badge, moved in so it stays wholly inside its item, and left of the item's edit handle where the
 * two would meet (an item under 50 px may have no room for that: the named exception, as for the badge). It is kept off
 * the item's middle, as the badge is, so a click there opens a folder or selects a tile (an item under about 50 px has no
 * room for that either). Its click never reaches a neighbour. A badge drawn at 24 px is its own target.
 */
export function tickTargetSpot(widthPx: number, heightPx: number, at: { leftPx: number; topPx: number; sizePx: number }): { leftPx: number; topPx: number } {
  const ok = (v: number) => Number.isFinite(v) && v > 0;
  if (!ok(widthPx) || !ok(heightPx) || at.sizePx >= TICK_TARGET_PX) return { leftPx: 0, topPx: 0 };
  const r2 = (v: number) => Math.round(v * 100) / 100;
  const place = targetPlace(widthPx, heightPx, at);
  if (place) return { leftPx: r2(place.leftPx - at.leftPx), topPx: r2(place.topPx - at.topPx) };
  // No room for all of that (an item under about 50 px): inside the item, and left of its edit handle.
  const half = (TICK_TARGET_PX - at.sizePx) / 2;
  let left = Math.max(0, Math.min(at.leftPx - half, widthPx - TICK_TARGET_PX));
  const top = Math.max(0, Math.min(at.topPx - half, heightPx - TICK_TARGET_PX));
  const f = cornerHandleFit(widthPx, heightPx);
  const handleLeft = widthPx - f.rightPx - f.sizePx;
  if (top < f.offsetPx + f.sizePx && left + TICK_TARGET_PX > handleLeft - 1) left = Math.max(0, Math.min(left, handleLeft - 1 - TICK_TARGET_PX));
  return { leftPx: r2(left - at.leftPx), topPx: r2(top - at.topPx) };
}

/**
 * Where the badge ends inside its item, from the item's left edge (px), before any move. Its callers (the edit
 * handle's fit, a note's pin) know no corner radius and pass none: right for every HOPS corner today (12 px or less,
 * where the radius never moves the badge). An item with a rounder corner must pass it, as TickBox does for the spot.
 */
export function tickBadgeEnd(widthPx: number, heightPx: number, radiusPx = 0): number {
  return tickInset(widthPx, heightPx, radiusPx) + TICK_BADGE_PX;
}

export interface HandleFit {
  /** The handle's side, px. */
  sizePx: number;
  /** Its distance in from the item's top edge, px (never negative: always inside). */
  offsetPx: number;
  /** Its distance in from the item's right edge, px (the same as offsetPx). */
  rightPx: number;
}

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));

/**
 * Whether a handle of side `s`, `o` px down from the top (and o px in from the right) of a w×h item, keeps
 * `m` px clear of the centre on one axis (m = 0: the centre point itself is not under it), and is clear of the
 * item's own tick box.
 */
function clear(w: number, h: number, s: number, o: number, m: number): boolean {
  const left = w - o - s;
  const bottom = o + s;
  if (left < tickBadgeEnd(w, h) + 1) return false;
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
 * The handle's fit: clear of the item's tick box where the item has room (fitBeside), and never drawn smaller than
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
    return { sizePx: HANDLE_MAX_PX, offsetPx: 4, rightPx: 4 };
  }
  const short = Math.min(w, h);
  const inset = clamp(Math.round(short * 0.04), 2, 4);
  const want = clamp(Math.round(short * 0.22), HANDLE_MIN_PX, HANDLE_MAX_PX);
  // Roomy: the wanted size (or down to 24) at the usual inset, with the margin round the centre.
  for (let s = want; s >= HANDLE_MIN_PX; s--) {
    if (clear(w, h, s, inset, CENTRE_CLEAR_PX)) return { sizePx: s, offsetPx: inset, rightPx: inset };
  }
  // Small: a 24 px handle, the inset shrinking towards the corner until the centre is free.
  for (let o = inset; o >= 0; o--) {
    if (clear(w, h, HANDLE_MIN_PX, o, 0)) return { sizePx: HANDLE_MIN_PX, offsetPx: o, rightPx: o };
  }
  // Tiny (an item under 50 px: no room for its badge and a 24 px handle side by side): the handle keeps exactly its
  // size from before Task 120 (never smaller), in the very top corner, short of the centre, as far right of the
  // badge as it can be (the very corner, as before Task 120); where they still meet, the badge lies over a few px of it (review I1, the one named exception:
  // the item's menu has Edit… at full size, and a double-click edits too).
  const s = Math.min(Math.max(HANDLE_TINY_PX, Math.ceil(Math.max(w, h) / 2) - 1), HANDLE_MIN_PX - 1, Math.floor(short));
  return { sizePx: s, offsetPx: 0, rightPx: 0 };
}
