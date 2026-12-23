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
 * handleFit.tickBadgeSpot for the e2e specs, with a tile's icon (Task 5.A8c, W7) and its text (Task 5.B1b, R9): where
 * the tick box lies from its item's outer top-left (px), and the size it is drawn. `icon` is the item's icon box's
 * top-left from there (null: no icon, the corner); `handle` the item's own edit handle's left edge and bottom from
 * there; `text` each line of its text as drawn, from there (tickTextPx); `mayShrink` a Small, Small+ or
 * Medium item (by size class).
 * Self-contained, as tickInsetPx (its body is repeated inside), so a spec can pass its source into page.evaluate.
 * frontend/src/lib/editor/tickSpotPx.test.ts pins it to handleFit's.
 */
export function tickSpotPx(
  w: number, h: number, icon: { left: number; top: number } | null, handle: { left: number; bottom: number },
  text: readonly { left: number; top: number; right: number; bottom: number }[] = [], mayShrink = false
): { left: number; top: number; size: number } {
  const i = !(Number.isFinite(w) && w > 0 && Number.isFinite(h) && h > 0)
    ? 4
    : Math.min(4, Math.max(1, Math.min(Math.min(4, Math.max(2, Math.round(Math.min(w, h) * 0.04))), Math.floor(w) - 49)));
  const r2 = (v: number) => Math.round(v * 100) / 100;
  const within = (v: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, v));
  // It may end at the middle, or start 1.5 px after it (handleFit MIDDLE_AFTER_PX).
  const by = (start: number, s: number, c: number) => start < c + 1.5 - 0.01 && start + s > c + 0.01;
  const onCentre = (p: { left: number; top: number }, s: number) => by(p.left, s, w / 2) && by(p.top, s, h / 2);
  // Just left of the middle: a px clear of it, or right at it where the inset leaves no px (handleFit besideMiddle).
  const beside = (s: number) => (w / 2 - 1 - s >= i ? w / 2 - 1 - s : Math.min(i, w / 2 - s));
  // Over a corner (the icon's, or the item's own), for a badge of side s: inside, off the handle, off the centre.
  const over = (at: { left: number; top: number }, s: number) => {
    if (!(w > 0 && h > 0) || !Number.isFinite(at.left) || !Number.isFinite(at.top) || (at.left <= 0 && at.top <= 0)) return null;
    let left = within(at.left, i, w - 1 - s);
    const top = within(at.top, i, h - 1 - s);
    if (top < handle.bottom && left + s > handle.left - 1) left = Math.max(i, handle.left - 1 - s);
    let p = { left, top };
    if (onCentre(p, s)) {
      if (w / 2 - s >= 1) p = { left: beside(s), top };
      else if (h / 2 + 1.5 + s <= h - 1) p = { left, top: h / 2 + 1.5 };
    }
    return { left: r2(p.left), top: r2(p.top) };
  };
  const covers = (p: { left: number; top: number }, s: number) =>
    text.some((q) => Math.min(p.left + s, q.right) - Math.max(p.left, q.left) > 0 && Math.min(p.top + s, q.bottom) - Math.max(p.top, q.top) > 0);
  // Whether the 24 px target of a badge of side s at p has a place that holds the badge, inside, off the handle and the middle.
  const targetFits = (p: { left: number; top: number }, s: number) => {
    const fits = (vs: number[], at: number, side: number) => vs.filter((v) => v >= Math.max(0, at + s - 24) - 0.01 && v <= Math.min(at, side - 24) + 0.01);
    const half = (24 - s) / 2;
    const xs = fits([Math.max(0, Math.min(p.left - half, w - 24)), handle.left - 25, w / 2 - 25, w / 2 - 24, w / 2 + 1.5], p.left, w);
    const ys = fits([Math.max(0, Math.min(p.top - half, h - 24)), handle.bottom, h / 2 - 25, h / 2 - 24, h / 2 + 1.5], p.top, h);
    return xs.some((x) => ys.some((y) => !(y < handle.bottom && x + 24 > handle.left - 0.99) && !onCentre({ left: x, top: y }, 24)));
  };
  const first = (icon ? over(icon, 24) : null) ?? { left: i, top: i };
  if (text.length && covers(first, 24) && w > 0 && h > 0) {
    for (const withTarget of [true, false]) for (let s = 24; s >= (mayShrink ? 12 : 24); s--) {
      for (const p of [icon ? over(icon, s) : null, over({ left: i, top: i }, s), over({ left: i, top: h }, s)]) {
        if (!p) continue;
        const l = r2(beside(s));
        for (const q of l >= 1 && l < p.left ? [p, { left: l, top: p.top }] : [p]) {
          if (!covers(q, s) && !onCentre(q, s) && (!withTarget || targetFits(q, s))) return { left: q.left, top: q.top, size: s };
        }
      }
    }
  }
  return { left: first.left, top: first.top, size: 24 };
}

/**
 * TickBox's measure of an item's text for the e2e specs (Task 5.B1b): each line of a tile's (or minimised folder's)
 * name and description as drawn, cut to what the boxes that clip it show, from the item's outer top-left (px), by its
 * face's layout place (a hovered face's lift moves nothing). None for an item that keeps the corner (an open folder, a
 * note). Self-contained (runs in the page: pass its source into page.evaluate).
 */
export function tickTextPx(host: HTMLElement): { left: number; top: number; right: number; bottom: number }[] {
  const face = host.querySelector<HTMLElement>(':scope > [data-item-face], :scope > * > [data-item-face]') ?? host;
  if (face === host || face.classList.contains('entry-note')) return [];
  let x = host.clientLeft, y = host.clientTop;
  let e: HTMLElement | null = face;
  while (e && e !== host) {
    x += e.offsetLeft;
    y += e.offsetTop;
    const p = e.offsetParent as HTMLElement | null;
    if (p && p !== host) {
      x += p.clientLeft;
      y += p.clientTop;
    }
    e = p;
  }
  if (e !== host) return [];
  const fr = face.getBoundingClientRect();
  const out: { left: number; top: number; right: number; bottom: number }[] = [];
  const walk = document.createTreeWalker(face, NodeFilter.SHOW_TEXT);
  for (let n = walk.nextNode(); n; n = walk.nextNode()) {
    const el = n.parentElement;
    if (!el || !n.textContent?.trim() || el.closest('.sr-only, [data-tick-box]') || el.closest('[data-node-id]') !== host) continue;
    const cs = getComputedStyle(el);
    if (cs.visibility === 'hidden' || cs.display === 'none') continue;
    const clips: DOMRect[] = [];
    for (let a: HTMLElement | null = el; a && a !== face.parentElement; a = a.parentElement) if (getComputedStyle(a).overflow !== 'visible') clips.push(a.getBoundingClientRect());
    const range = document.createRange();
    range.selectNodeContents(n);
    for (const q of range.getClientRects()) {
      let [l, t, r, b] = [q.left, q.top, q.right, q.bottom];
      for (const c of clips) [l, t, r, b] = [Math.max(l, c.left), Math.max(t, c.top), Math.min(r, c.right), Math.min(b, c.bottom)];
      if (r - l > 0.5 && b - t > 0.5) out.push({ left: l - fr.left + x, top: t - fr.top + y, right: r - fr.left + x, bottom: b - fr.top + y });
    }
  }
  return out;
}
