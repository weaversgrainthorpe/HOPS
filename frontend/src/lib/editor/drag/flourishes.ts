/**
 * Visual flourishes. They are decoration only, like the drop animations in dropAnimation.ts,
 * and run on the same engine:
 *
 * - The same gating. The global "Animations" setting (display.animations) is On / Off / Always. On
 *   plays nothing when the device asks for reduced motion, Always plays even then, and Off never plays.
 * - The same environment (tests swap it with setAnimationEnv).
 * - The same cancel registry: cancelDropAnimations() stops every flourish too. It runs on drag start,
 *   on navigation and when the editor's canvas goes away. A flourish also stops when the setting
 *   changes so that it is no longer allowed.
 * - Transforms, opacity, corner rounding and a stroke's dashes only, run through the Web Animations API. Each one is applied to an element
 *   that is already drawn in its final state, or to a detached copy for a delete. The change it
 *   decorates is made first and is never delayed. Nothing is read back from an animation.
 * - Cheap (Pi Zero, Tenet 4). Boxes are measured once before a change is drawn and once after it,
 *   never per frame. At most MAX_ANIMATED items move at once; the rest simply snap.
 *
 * The flourishes:
 * 1. A folder opens (grows from its tile into its box) or minimises (shrinks back into its tile).
 * 2. Open in place: the folder's block zooms forward from its tile and the outer box recedes
 *    slightly. Closing reverses it.
 * 3. A folder's page slides in the direction of the change: next comes in from the right, previous
 *    from the left.
 * 4. A deleted item shrinks and fades. Undoing a delete pops the item back in.
 * 5. Every box changed by an edit (push, reflow, delete, size change, undo or redo) glides from its
 *    old box to its new one (FLIP). An item with its own animation (claimFlourish) is skipped.
 * 6. A tick on the Save control, after a successful save only.
 * 7. A new item (added or pasted) pops in at its spot.
 * 8. Duplicate is cell division: the item rounds up like a cell; the copy, whole, on it, parts from it a
 *    little along the line to its slot (one peanut-shaped body joined by a membrane in the item's own
 *    background colour, behind both); the waist pinches to a neck and snaps; both wobble, the copy
 *    travels to its slot with a small overshoot and both get their own corners back. A copy on another
 *    page: the original rounds up and pinches, then the page turns to show it.
 * 9. A tile's status dot pulses twice when its status changes. It never pulses on first load, and
 *    it pulses in view mode too.
 * 11. Extract and delete: the folder's items fly out of it as one group and land where they now are; the
 *    emptied folder (an empty shell) then shrinks and fades, quicker than a delete.
 * 12. A remote script tile shows its run: while it runs a slow ring traces the tile's edge (CSS, in the
 *    tile); when it finishes the ring closes and a tick shows over the icon, then both fade; when it
 *    fails the tile gives a short shake and its edge flashes red. Stopped by you: it just ends.
 * 13. Pages outside a dashboard (Settings › HOPS helpers): a dot pulses once softly when its computer
 *    comes online (two soft rings spread from it), and a new row slides and fades in. Never on the page's
 *    first load.
 * 15. Undo and Redo show what changed: every item the step changed (moved, resized, renamed, recoloured,
 *    back again) that is drawn on screen glows briefly (an outline layer inside it, faded in and out).
 * 16. Switching a dashboard's tabs: the new tab's content slides a short way in from the side of the
 *    change (a later tab from the right, an earlier one from the left) and fades in.
 * 14. A Copy button that copied: its icon turns into a tick with a small turn and pop (the tick itself
 *    is the state, shown with or without motion).
 *
 * Each animated element carries data-flourish="<kind>" while its animation runs. A delete's copy
 * carries data-testid="flourish-ghost", and a duplicate's membrane data-testid="flourish-bridge" (both aria-hidden
 * and inert, with no node ids; removed however the flourish ends).
 */
import { config } from '#lib/stores/config.ts';
import { globalAnimations } from '#lib/settings/globalAnimations.ts';
import { session, type EditSession } from '#lib/stores/editSession.ts';
import type { TreeDashboard, TreeItem } from '#lib/types/layout.ts';
import {
  GLOBAL_ANIMATIONS, animationEnv, animationsAllowed, claimFlourish, claimedIds, onAnimationReset, safetyNet, sayAnimationFailure, trackAnimation,
  type Box, type Ended
} from './dropAnimation';

export type FlourishKind =
  | 'folder-open' | 'folder-minimise' | 'drill-in' | 'drill-up' | 'recede' | 'page' | 'delete' | 'glide' | 'pop-in'
  | 'saved' | 'status-pulse' | 'split' | 'pinch' | 'hover-open' | 'extract' | 'script-end' | 'soft-pulse' | 'appear' | 'copied' | 'undo-glow' | 'tab-slide';

/** 1. Folder open / minimise. */
export const FOLDER_TOGGLE_MS = 1500;
/** 2. Open in place / close, and how far the outer box recedes. */
export const DRILL_MS = 1500;
export const RECEDE_SCALE = 0.97;
/** 3. A page change, and how far the new page starts from its spot (a share of its width, capped). */
export const PAGE_MS = 1500;
export const PAGE_SHIFT = 0.5;
export const PAGE_SHIFT_MAX_PX = 280;
/** 4. A deleted item shrinks to this scale as it fades out. */
export const DELETE_MS = 1500;
export const DELETE_SCALE = 0.6;
/** 5. The edit glide. */
export const GLIDE_MS = 1500;
/** 7. A new item (and an undone delete) pops in: scale 0.6 → 1.05 → 1. */
export const POP_IN_MS = 1500;
/** 8. Duplicate: the split (both halves), and the pinch alone when the copy is on another page.
 *  Slow enough to watch (Jonathan, 2026-11-08: every animation drawn out to about 1.5–2 s). */
export const SPLIT_MS = 2000;
export const PINCH_MS = 1500;
/** 8. How far past its slot the copy overshoots (a share of the distance, capped). */
const SPLIT_OVERSHOOT = 0.06;
const SPLIT_OVERSHOOT_MAX_PX = 16;
/** 6. The Save tick. */
export const SAVED_MS = 1800;
/** 9. The status dot's double pulse, and its largest scale. */
export const PULSE_MS = 1800;
export const PULSE_SCALE = 1.6;
/**
 * 11. Extract and delete: the folder's items fly out together (one timing, one easing) and land on the
 * folder's container, then the empty folder is deleted the way a delete looks, quicker. Together about
 * 0.8 s (Jonathan: "the whole animation is not too long").
 */
export const EXTRACT_MS = 450;
export const EXTRACT_DELETE_MS = 350;
/** 15. The glow on what an Undo or Redo changed: long enough to be clearly seen (Jonathan, 1.5–2 s). */
export const UNDO_GLOW_MS = 1500;
/** Tenet 4: at most this many items animate for one edit. The rest snap. */
export const MAX_ANIMATED = 40;

/**
 * 10. While dragging (Task 6), what holding still does, said on the cue over the item held: over a closed
 * folder the drop goes into it (`Into "NAME"`), and holding opens it; over a tile, holding makes a folder.
 */
export const HOLD_TO_OPEN_CUE = 'Hold to open';
export const HOLD_TO_MAKE_FOLDER_CUE = 'Hold to make a folder';
/** 10. A folder opened by a drag's hold fades in where it opened (opacity only: its place never moves). */
export const HOVER_OPEN_MS = 1500;

const EASE_OUT = 'cubic-bezier(0.2, 0.8, 0.2, 1)';
const valid = (b: Box | null | undefined): b is Box =>
  !!b && [b.left, b.top, b.width, b.height].every(Number.isFinite) && b.width > 0 && b.height > 0;
const r3 = (v: number) => (Math.round(v * 1000) / 1000).toFixed(3);

type Part = { el: HTMLElement; frames: Keyframe[]; opts: KeyframeAnimationOptions; kind: FlourishKind };

/**
 * Start `parts` as one flourish. It ends when all of them have finished, at its safety net, when
 * the setting stops allowing it, or when cancelDropAnimations() runs. Every animation is cancelled
 * at the end, so no element is left part-way, and every ghost is removed; then `onEnd` runs, exactly
 * once, however it ended (also when nothing started). Returns its stop, or null when nothing
 * started. It never throws: a failure is said once and the change is untouched.
 */
function run(dashboardId: string, parts: Part[], ghosts: HTMLElement[] = [], onEnd?: (why: Ended) => void): (() => void) | null {
  const env = animationEnv();
  const anims: Animation[] = [];
  const marked: { el: HTMLElement; kind: FlourishKind }[] = [];
  let done = false;
  let pending = 0;
  let untrack: () => void = () => {};
  let unsub: () => void = () => {};
  const stop = (why: Ended = 'finished') => {
    if (done) return;
    done = true;
    untrack();
    unsub();
    for (const a of anims) {
      try {
        a.onfinish = null;
        a.oncancel = null;
        a.cancel();
      } catch {
        /* nsf: allow The animation is already gone with its element. */
      }
    }
    for (const m of marked) if (m.el.getAttribute('data-flourish') === m.kind) m.el.removeAttribute('data-flourish');
    for (const g of ghosts) {
      g.dataset.ended = why;
      g.remove();
    }
    if (onEnd) {
      try {
        onEnd(why);
      } catch (e) {
        sayAnimationFailure(e);
      }
    }
  };
  if (parts.length === 0) {
    stop();
    return null;
  }
  untrack = trackAnimation(stop);
  const unsubs = [config, globalAnimations].map((st) =>
    st.subscribe(() => {
      if (!done && !animationsAllowed(dashboardId)) stop('setting');
    })
  );
  unsub = () => unsubs.forEach((u) => u());
  let longest = 0;
  try {
    for (const p of parts) {
      if (done) break;
      const a = env.animate(p.el, p.frames, { easing: EASE_OUT, ...p.opts });
      if (!a) continue; // no element.animate in this browser: nothing plays
      anims.push(a);
      pending++;
      longest = Math.max(longest, Number(p.opts.duration ?? 0) + Number(p.opts.delay ?? 0));
      if (!ghosts.includes(p.el)) {
        p.el.setAttribute('data-flourish', p.kind);
        marked.push({ el: p.el, kind: p.kind });
      }
      const end = () => {
        if (--pending <= 0) stop();
      };
      a.onfinish = end;
      a.oncancel = end;
    }
  } catch (e) {
    stop('failed');
    sayAnimationFailure(e);
    return null;
  }
  if (anims.length === 0) {
    stop();
    return null;
  }
  // The safety net for an end the browser never reports; it never cuts short a flourish still
  // playing on a busy device (slow frames), see safetyNet.
  const clearNet = safetyNet(anims, longest + 300, 300, () => stop('safety-net'));
  const clearTrack = untrack;
  untrack = () => {
    clearNet();
    clearTrack();
  };
  return () => stop('interrupted');
}

/** An element's box now (transforms included), or null when it can't be measured. */
function boxOf(el: Element | null | undefined): Box | null {
  if (!el) return null;
  try {
    const b = animationEnv().measure(el);
    return valid(b) ? { left: b.left, top: b.top, width: b.width, height: b.height } : null;
  } catch {
    return null;
  }
}

/** A drawn node's element and box (a folder open in place included), or null. */
function measured(id: string): { el: HTMLElement; box: Box } | null {
  const el = animationEnv().findNode(id);
  const box = boxOf(el);
  return el && box ? { el, box } : null;
}

const clampScale = (s: number) => Math.min(20, Math.max(0.05, s));

/**
 * FLIP: the transform that draws a box now at `to` at `from` instead (the default transform origin
 * is the centre). Null when the two are the same box, so there is nothing to see.
 */
export function flipFrom(from: Box, to: Box): string | null {
  const dx = from.left + from.width / 2 - (to.left + to.width / 2);
  const dy = from.top + from.height / 2 - (to.top + to.height / 2);
  const sx = clampScale(from.width / to.width);
  const sy = clampScale(from.height / to.height);
  if (Math.abs(dx) < 1 && Math.abs(dy) < 1 && Math.abs(from.width - to.width) < 1 && Math.abs(from.height - to.height) < 1) return null;
  return `translate(${r3(dx)}px, ${r3(dy)}px) scale(${r3(sx)}, ${r3(sy)})`;
}

const flipPart = (el: HTMLElement, from: Box, to: Box, kind: FlourishKind, duration: number): Part | null => {
  const t = flipFrom(from, to);
  return t ? { el, kind, frames: [{ transform: t }, { transform: 'none' }], opts: { duration, easing: EASE_OUT } } : null;
};

function allowed(dashboardId: string | undefined): dashboardId is string {
  return typeof document !== 'undefined' && !!dashboardId && animationsAllowed(dashboardId);
}

/**
 * Run on the next frame, after the change has been drawn. Never throws. The shared cancel (a drag
 * starting, navigation) also cancels a flourish still waiting for its frame: it never starts after
 * the interrupt. `onCancel` then tidies up what was prepared for it.
 */
function nextFrame(fn: () => void, onCancel?: () => void): void {
  let cancelled = false;
  const untrack = trackAnimation(() => {
    cancelled = true;
    onCancel?.();
  });
  try {
    animationEnv().raf(() => {
      untrack();
      if (cancelled) return;
      try {
        fn();
      } catch (e) {
        sayAnimationFailure(e);
      }
    });
  } catch (e) {
    untrack();
    onCancel?.();
    sayAnimationFailure(e);
  }
}

// ---- 1. Folder open / minimise ------------------------------------------------------------------

/**
 * Call BEFORE a folder is opened or minimised (in view or edit mode). Its box is measured now. Once
 * the change is drawn, the folder grows from that box into its open box, or shrinks back into its
 * tile. In edit mode the edit glide skips the folder and moves only its neighbours.
 */
export function playFolderToggle(dashboardId: string, folderId: string, to: 'open' | 'minimise'): void {
  if (!allowed(dashboardId)) return;
  let before: { el: HTMLElement; box: Box } | null;
  try {
    before = measured(folderId);
    if (!before) return;
    claimFlourish([folderId]);
  } catch (e) {
    sayAnimationFailure(e); // never stops the open or minimise itself
    return;
  }
  nextFrame(() => {
    const after = measured(folderId);
    if (!after) return;
    const part = flipPart(after.el, before.box, after.box, to === 'open' ? 'folder-open' : 'folder-minimise', FOLDER_TOGGLE_MS);
    if (part) run(dashboardId, [part]);
  });
}

// ---- 2. Open in place / close ----------------------------------------------------------------------

/**
 * Call BEFORE opening sub-folder `subId` in place (its tile is on the page of open folder `outerId`),
 * or BEFORE closing it (its block returns to its tile). Opening: the block zooms forward from the
 * tile while the outer folder recedes slightly and settles. Closing: the tile shrinks back from the
 * block, and the outer folder comes forward again. If the tile isn't drawn (it is on another page),
 * only the outer folder moves.
 */
export function playDrill(dashboardId: string, subId: string, outerId: string, dir: 'in' | 'up'): void {
  if (!allowed(dashboardId)) return;
  let before: { el: HTMLElement; box: Box } | null;
  try {
    before = measured(subId);
    claimFlourish([subId, outerId]);
  } catch (e) {
    sayAnimationFailure(e); // never stops the open or close itself
    return;
  }
  nextFrame(() => {
    const parts: Part[] = [];
    const after = before ? measured(subId) : null;
    const outer = measured(outerId);
    if (before && after) {
      const part = flipPart(after.el, before.box, after.box, dir === 'in' ? 'drill-in' : 'drill-up', DRILL_MS);
      if (part) {
        if (dir === 'up') part.frames = [{ transform: part.frames[0].transform, opacity: 0.6 }, { transform: 'none', opacity: 1 }];
        parts.push(part);
      }
    }
    if (outer && outer.el !== after?.el) {
      parts.push({
        el: outer.el, kind: 'recede', opts: { duration: DRILL_MS, easing: 'ease-in-out' },
        frames: dir === 'in'
          ? [{ transform: 'scale(1)' }, { transform: `scale(${RECEDE_SCALE})`, offset: 0.45 }, { transform: 'scale(1)' }]
          : [{ transform: `scale(${RECEDE_SCALE})` }, { transform: 'scale(1)' }]
      });
    }
    run(dashboardId, parts);
  });
}

// ---- 10. A folder a drag opened by holding over it --------------------------------------------------

/**
 * Call when a drag's hold has opened folder `folderId` (Task 6), once it is drawn: it fades in. Opacity
 * only — never a transform — so its box is where it is drawn from the first frame and the drag's hit
 * test (its drop target) is never delayed or moved by it. Decoration only, under the same gating.
 */
export function playHoverOpen(dashboardId: string, folderId: string): void {
  if (!allowed(dashboardId)) return;
  nextFrame(() => {
    const el = animationEnv().findNode(folderId);
    if (!el) return;
    run(dashboardId, [{
      el, kind: 'hover-open', opts: { duration: HOVER_OPEN_MS, easing: 'ease-out' },
      frames: [{ opacity: 0.35 }, { opacity: 1 }]
    }]);
  });
}

// ---- 3. Page change -----------------------------------------------------------------------------

/**
 * Call when folder `folderId`'s page has changed: `dir` 1 is a later page (it comes in from the
 * right, moving left) and -1 an earlier one. A jump of several pages slides once.
 */
export function playPageSlide(dashboardId: string, folderId: string, dir: 1 | -1): void {
  if (!allowed(dashboardId)) return;
  nextFrame(() => slidePage(dashboardId, folderId, dir));
}

/** The page slide itself, on a frame where the new page is drawn. */
function slidePage(dashboardId: string, folderId: string, dir: 1 | -1): void {
  if (!allowed(dashboardId)) return;
  const el = animationEnv().findPage(folderId);
  const box = boxOf(el);
  if (!el || !box) return;
  const shift = Math.min(PAGE_SHIFT_MAX_PX, box.width * PAGE_SHIFT) * dir;
  run(dashboardId, [{
    el, kind: 'page', opts: { duration: PAGE_MS, easing: EASE_OUT },
    frames: [{ transform: `translateX(${r3(shift)}px)`, opacity: 0 }, { transform: 'translateX(0px)', opacity: 1 }]
  }]);
}

// ---- 4, 5, 7. Edits: delete, glide, pop-in -------------------------------------------------------

/** Every node id in a dashboard (all its tabs, every folder's contents). */
function idsOf(d: TreeDashboard): Set<string> {
  const out = new Set<string>();
  const walk = (items: TreeItem[] | undefined) => {
    for (const n of Array.isArray(items) ? items : []) {
      if (!n || typeof (n as { id?: unknown }).id !== 'string') continue;
      out.add(n.id);
      if (n.kind === 'folder') walk(n.folder?.items);
    }
  };
  for (const t of Array.isArray(d?.tabs) ? d.tabs : []) walk(t.items);
  return out;
}

const NODE_ATTRS = ['id', 'data-node-id', 'data-folder-id', 'data-open-in-place', 'data-folder-bar', 'data-folder-page-content', 'data-flourish', 'data-drop-area', 'tabindex'];

/**
 * A detached copy of a deleted item, drawn where it was (inline styles: it lives on <body>, below
 * dialogs). It has no node ids, so nothing mistakes it for the item, and it is hidden from
 * assistive technology.
 */
function deleteGhost(el: HTMLElement, box: Box, hideItems = false): HTMLElement {
  const wrap = document.createElement('div');
  wrap.setAttribute('data-testid', 'flourish-ghost');
  wrap.setAttribute('data-kind', 'delete');
  wrap.setAttribute('aria-hidden', 'true');
  wrap.setAttribute('inert', '');
  wrap.style.cssText = [
    'position:fixed', `left:${box.left}px`, `top:${box.top}px`, `width:${box.width}px`, `height:${box.height}px`,
    'box-sizing:border-box', 'margin:0', 'display:flex', 'pointer-events:none', 'z-index:calc(var(--z-modal, 1000) - 10)',
    'transform-origin:50% 50%', 'will-change:transform,opacity'
  ].join(';');
  const copy = el.cloneNode(true) as HTMLElement;
  // An emptied folder's shell: the items drawn inside it are not part of the copy.
  if (hideItems) for (const n of Array.from(copy.querySelectorAll<HTMLElement>('[data-node-id]'))) n.style.visibility = 'hidden';
  for (const n of [copy, ...Array.from(copy.querySelectorAll<HTMLElement>('*'))]) {
    for (const a of NODE_ATTRS) n.removeAttribute(a);
  }
  copy.classList.remove('selected', 'dragging'); // the copy is the item, not its edit-mode state
  copy.style.width = '100%';
  copy.style.height = '100%';
  copy.style.flex = '1';
  copy.style.gridColumn = '';
  copy.style.gridRow = '';
  wrap.appendChild(copy);
  document.body.appendChild(wrap);
  return wrap;
}

/** Every drawn node around `el`, innermost first (not `el` itself). */
function enclosingNodeIds(el: HTMLElement): string[] {
  const out: string[] = [];
  let at = el.parentElement?.closest<HTMLElement>('[data-node-id]') ?? null;
  while (at) {
    const id = at.getAttribute('data-node-id');
    if (id) out.push(id);
    at = at.parentElement?.closest<HTMLElement>('[data-node-id]') ?? null;
  }
  return out;
}

let stopEditFlourish: (() => void) | null = null;

/** Every node by id, as its own JSON (a folder with its items' ids alone: their order is its own, a change to one is that item's). */
function shallowNodes(d: TreeDashboard): Map<string, string> {
  const out = new Map<string, string>();
  const walk = (items: TreeItem[] | undefined) => {
    for (const n of Array.isArray(items) ? items : []) {
      if (!n || typeof (n as { id?: unknown }).id !== 'string') continue;
      out.set(n.id, JSON.stringify(n.kind === 'folder' ? { ...n, folder: { ...n.folder, items: n.folder?.items?.map((x) => x?.id) } } : n));
      if (n.kind === 'folder') walk(n.folder?.items);
    }
  };
  for (const t of Array.isArray(d?.tabs) ? d.tabs : []) walk(t.items);
  return out;
}

/** 15. The items a step changed: new ones, and ones whose own fields differ. */
function changedIds(before: TreeDashboard, after: TreeDashboard): Set<string> {
  const was = shallowNodes(before);
  const out = new Set<string>();
  for (const [id, json] of shallowNodes(after)) if (was.get(id) !== json) out.add(id);
  return out;
}

/** Whether an absolutely placed layer inside `el` sits on `el` (it is positioned). */
function positioned(el: HTMLElement): boolean {
  try {
    return getComputedStyle(el).position !== 'static';
  } catch {
    return false;
  }
}

/** 15. The glow layer: an accent outline inside the item, faded in and out; aria-hidden, inert, no ids. */
function glowLayer(host: HTMLElement): HTMLElement {
  const g = document.createElement('span');
  g.setAttribute('data-testid', 'flourish-glow');
  g.setAttribute('aria-hidden', 'true');
  g.setAttribute('inert', '');
  const c = 'var(--accent-solid)';
  g.style.cssText = [
    'position:absolute', 'inset:0', 'border-radius:inherit', 'box-sizing:border-box', 'pointer-events:none',
    `border:3px solid ${c}`, `box-shadow:0 0 14px ${c}, inset 0 0 12px ${c}`, 'opacity:0', 'z-index:3'
  ].join(';');
  host.appendChild(g);
  return g;
}

/**
 * One edit, drawn next: `before` is the draft on screen now and `after` the one about to be drawn.
 * Called synchronously when the draft changes, before the page is redrawn. The boxes are measured
 * now, the deleted items are copied now, and on the next frame the boxes are measured again. Then
 * every changed box glides from its old box, every new item pops in, and every deleted copy shrinks
 * and fades.
 */
export function playEdit(dashboardId: string, before: TreeDashboard, after: TreeDashboard, opts: { glow?: boolean } = {}): void {
  if (!allowed(dashboardId)) return;
  const env = animationEnv();
  // Where everything is drawn now (mid-glide items where they are seen, so a new glide continues smoothly).
  const was = new Map<string, Box>();
  const wasEl = new Map<string, HTMLElement>();
  for (const el of env.drawnNodes()) {
    const id = el.getAttribute('data-node-id');
    if (!id || was.has(id)) continue;
    const b = boxOf(el);
    if (b) {
      was.set(id, b);
      wasEl.set(id, el);
    }
  }
  // The last edit's flourish stops now, so the boxes measured after this edit are its resting boxes.
  stopEditFlourish?.();
  stopEditFlourish = null;
  const oldIds = idsOf(before);
  const newIds = idsOf(after);
  // 4. Deleted: copied now, while they are still drawn (at most MAX_ANIMATED; the rest just go).
  const ghosts: Part[] = [];
  for (const [id, el] of wasEl) {
    if (ghosts.length >= MAX_ANIMATED) break;
    if (newIds.has(id) || !oldIds.has(id)) continue;
    if (claimedIds().has(id)) continue; // it has its own animation (the extract's emptied folder)
    // An item inside a deleted folder goes with its folder's copy.
    if (enclosingNodeIds(el).some((p) => !newIds.has(p) && wasEl.has(p))) continue;
    const box = was.get(id)!;
    ghosts.push({
      el: deleteGhost(el, box), kind: 'delete', opts: { duration: DELETE_MS, easing: 'ease-in', fill: 'forwards' },
      frames: [{ transform: 'scale(1)', opacity: 1 }, { transform: `scale(${DELETE_SCALE})`, opacity: 0 }]
    });
  }
  const ghostEls = ghosts.map((g) => g.el);
  nextFrame(() => {
    const claimed = claimedIds();
    const parts: Part[] = [...ghosts];
    const animated = new Set<string>();
    const vw = typeof window !== 'undefined' ? window.innerWidth : Infinity;
    const vh = typeof window !== 'undefined' ? window.innerHeight : Infinity;
    const offscreen = (b: Box) => b.left + b.width < 0 || b.top + b.height < 0 || b.left > vw || b.top > vh;
    for (const el of env.drawnNodes()) {
      if (parts.length >= MAX_ANIMATED) break; // Tenet 4: the rest snap
      const id = el.getAttribute('data-node-id');
      if (!id || claimed.has(id) || animated.has(id)) continue;
      // Inside an item that is itself animating: it moves with it (never two transforms at once).
      if (enclosingNodeIds(el).some((p) => animated.has(p) || claimed.has(p))) continue;
      const now = boxOf(el);
      if (!now) continue;
      const old = was.get(id);
      if (!oldIds.has(id) && newIds.has(id)) {
        // 7. New (added, pasted, duplicated), or 4. back by an undo of its delete: it pops in.
        if (offscreen(now)) continue;
        animated.add(id);
        parts.push({
          el, kind: 'pop-in', opts: { duration: POP_IN_MS, easing: 'ease-out' },
          frames: [
            { transform: 'scale(0.6)', opacity: 0 },
            { transform: 'scale(1.05)', opacity: 1, offset: 0.6 },
            { transform: 'scale(1)', opacity: 1 }
          ]
        });
        continue;
      }
      // 5. Its box changed: it glides from the old box to the new one.
      if (!old || (offscreen(old) && offscreen(now))) continue;
      const part = flipPart(el, old, now, 'glide', GLIDE_MS);
      if (!part) continue;
      animated.add(id);
      parts.push(part);
    }
    // 15. Undo / Redo: what the step changed glows briefly, where it is drawn on screen (an item on
    // another tab, or scrolled out of view, shows nothing).
    const glows: HTMLElement[] = [];
    if (opts.glow) {
      const changed = changedIds(before, after);
      const done = new Set<string>();
      for (const el of env.drawnNodes()) {
        if (glows.length >= MAX_ANIMATED) break;
        const id = el.getAttribute('data-node-id');
        if (!id || !changed.has(id) || done.has(id) || claimed.has(id)) continue;
        const now = boxOf(el);
        if (!now || offscreen(now)) continue;
        const host = faceOf(el) ?? el;
        if (!positioned(host)) continue;
        done.add(id);
        const g = glowLayer(host);
        glows.push(g);
        parts.push({
          el: g, kind: 'undo-glow', opts: { duration: UNDO_GLOW_MS, easing: 'ease-out' },
          frames: [{ opacity: 0 }, { opacity: 1, offset: 0.15 }, { opacity: 1, offset: 0.65 }, { opacity: 0 }]
        });
      }
    }
    stopEditFlourish = run(dashboardId, parts, [...ghostEls, ...glows]);
  }, () => ghostEls.forEach((g) => g.remove()));
}

// ---- 8. Duplicate: a cell splitting ----------------------------------------------------------------

const fx = (v: number) => `${r3(v)}px`;
/** Cell division's easing (the approved prototype's). */
const CELL_EASE = 'cubic-bezier(0.45, 0, 0.25, 1)';
/** A cell's round shape, and the shape it relaxes through on the way back to its own corners. */
const ROUND = '50%';
const RELAXED = '30%';

/** The first element in `el` (itself excluded) matching `sel` that is `el`'s own, never a nested item's. */
function ownPart(el: HTMLElement, sel: string): HTMLElement | null {
  for (const x of Array.from(el.querySelectorAll<HTMLElement>(sel))) if (x.closest('[data-node-id]') === el) return x;
  return null;
}

/**
 * What rounds up like a cell: a tile's face or a minimised folder's tile (data-item-face). An open folder
 * has none: it keeps its own corners (an ellipse would leave its items sticking out of it).
 */
function faceOf(el: HTMLElement): HTMLElement | null {
  return ownPart(el, '[data-item-face]');
}

/** An element's own corners now, as a border-radius value. */
function cornersOf(el: HTMLElement): string {
  try {
    const cs = getComputedStyle(el);
    if (cs.borderRadius) return cs.borderRadius;
    const c = [cs.borderTopLeftRadius, cs.borderTopRightRadius, cs.borderBottomRightRadius, cs.borderBottomLeftRadius];
    return c.every((v) => v && !v.includes(' ')) ? c.join(' ') : '0px';
  } catch {
    return '0px';
  }
}

/** Its corners round up (50 %) by `up`, stay round until `hold`, relax at `relax` and are its own again at the end. */
function roundPart(el: HTMLElement, kind: FlourishKind, duration: number, up: number, hold: number, relax: number): Part | null {
  const face = faceOf(el);
  if (!face) return null;
  const own = cornersOf(face);
  return {
    el: face, kind, opts: { duration, easing: 'linear' },
    frames: [
      { borderRadius: own, easing: CELL_EASE },
      { borderRadius: ROUND, offset: up, easing: CELL_EASE },
      { borderRadius: ROUND, offset: hold, easing: CELL_EASE },
      { borderRadius: RELAXED, offset: relax, easing: CELL_EASE },
      { borderRadius: own }
    ]
  };
}

/**
 * An item with a face (a tile's cell, a minimised folder's slot): the item's own corners (its selection outline) round
 * with the face: border-radius added to its transform frames, so no extra animation runs.
 */
function withCorners(el: HTMLElement, frames: Keyframe[], round: number[], relax: number): void {
  if (!faceOf(el)) return;
  const own = cornersOf(el);
  for (const f of frames) {
    const o = f.offset;
    f.borderRadius = o === undefined || o === null ? own : round.includes(o as number) ? ROUND : o === relax ? RELAXED : undefined;
    if (f.borderRadius === undefined) delete f.borderRadius;
  }
}

/** 8. The membrane's colour when the item's own background can't be matched (a picture, a gradient). */
export const MEMBRANE_NEUTRAL = 'var(--bg-tertiary, #8a94a6)';
const TRANSPARENT = /^(transparent|rgba\(.*,\s*0(\.0+)?\)|.*\/\s*0(\.0+)?%?\))$/;
const isColour = (c: string | null | undefined): c is string => !!c && c !== 'none' && !c.includes('url(') && !TRANSPARENT.test(c.trim());
const SHAPES = new Set(['path', 'rect', 'circle', 'ellipse', 'polygon']);

/**
 * The membrane between the two halves is the item's own drawn background: the colour (and fade) of its
 * surface (data-item-surface: a tile's background, a folder's shape). A picture or gradient there, or
 * no surface found, gives the theme's neutral membrane instead, never a block that doesn't match.
 */
export function membraneOf(el: HTMLElement): { colour: string; opacity: number; own: boolean } {
  const neutral = { colour: MEMBRANE_NEUTRAL, opacity: 1, own: false };
  try {
    const root = ownPart(el, '[data-item-surface]');
    if (!root) return neutral;
    // Its resting colour, when the surface says it (a tile's: hover recolours it, so never read it drawn).
    const rest = root.getAttribute('data-item-surface')?.trim() ?? '';
    let at: Element | null = null;
    let colour = '';
    let svgAt: Element | null = null;
    let fill = '';
    for (const x of [root, ...Array.from(root.querySelectorAll('*'))].slice(0, 80)) {
      const cs = getComputedStyle(x);
      if (x.namespaceURI === 'http://www.w3.org/2000/svg') {
        if (!SHAPES.has(x.localName)) continue;
        const f = cs.fill || x.getAttribute('fill') || '';
        if (!f || f === 'none') continue;
        if (f.includes('url(')) return neutral; // a gradient
        if (isColour(f)) [svgAt, fill] = [x, f]; // the last painted wins (the front panel)
        continue;
      }
      if (/^(IMG|VIDEO|CANVAS|IFRAME|PICTURE)$/.test(x.tagName)) return neutral;
      if (cs.backgroundImage && cs.backgroundImage !== 'none') return neutral;
      if (!at && isColour(cs.backgroundColor)) [at, colour] = [x, cs.backgroundColor];
    }
    const from = rest ? root : at ?? svgAt;
    if (!from) return neutral;
    let opacity = 1;
    for (let n: Element | null = from; n; n = n === root ? null : n.parentElement) {
      const o = parseFloat(getComputedStyle(n).opacity);
      if (Number.isFinite(o)) opacity *= Math.min(1, Math.max(0, o));
    }
    // A see-through surface: the neutral membrane, faint, so the division still reads.
    if (opacity < 0.15) return { colour: MEMBRANE_NEUTRAL, opacity: 0.5, own: false };
    return { colour: rest || (at ? colour : fill), opacity, own: true };
  } catch {
    return neutral;
  }
}

/** 8. The membrane: how far its holes (the two cells) reach past a cell's own edge, so it never covers one. */
const MEMBRANE_HOLE = 1.04;

/**
 * The membrane joining the two halves, in an overlay of its own on <body> (fixed, pointer-events none,
 * aria-hidden and inert: never in the dashboard's own elements). An overlay draws above the items, so the
 * membrane fills only the waist between the two cells, never over them: it is two halves meeting at the
 * middle of the line between the cells, each with a hole a little larger than its own cell cut out
 * (equal cells: whatever of the other cell reaches into a half is inside its own cell too, so one hole
 * each is exact). `w` is its length (between the cells' centres) and `thick` the cells' size across the
 * line; it is centred on the original and turned along the line. The overlay is the flourish's ghost:
 * removed however the flourish ends (finished, a drag, Off, navigation).
 */
function bridgeOf(orig: HTMLElement, now: Box, w: number, along: number, thick: number, deg: number): { el: HTMLElement; peak: number } {
  const m = membraneOf(orig);
  const b = document.createElement('div');
  b.setAttribute('data-testid', 'flourish-bridge');
  b.setAttribute('data-membrane', m.own ? 'own' : 'neutral');
  b.setAttribute('aria-hidden', 'true');
  b.setAttribute('inert', '');
  b.style.cssText = [
    'position:fixed', `left:${fx(now.left + now.width / 2 - w / 2)}`, `top:${fx(now.top + now.height / 2 - thick / 2)}`,
    `width:${fx(w)}`, `height:${fx(thick)}`, 'margin:0', 'padding:0', 'border:0', 'box-sizing:border-box', 'pointer-events:none',
    'z-index:calc(var(--z-modal, 1000) - 20)', 'opacity:0', 'transform-origin:50% 50%', `transform:rotate(${r3(deg)}deg)`,
    'will-change:transform,opacity'
  ].join(';');
  const rx = fx((along / 2) * MEMBRANE_HOLE);
  const ry = fx((thick / 2) * MEMBRANE_HOLE);
  for (const side of ['left', 'right'] as const) {
    const h = document.createElement('div');
    const hole = `radial-gradient(${rx} ${ry} at ${side === 'left' ? '0%' : '100%'} 50%, transparent 99%, #000 100%)`;
    h.setAttribute('data-membrane-half', side);
    h.style.cssText = [
      'position:absolute', 'top:0', `${side}:0`, 'width:50%', 'height:100%', `background-color:${m.colour}`,
      `-webkit-mask-image:${hole}`, `mask-image:${hole}`, '-webkit-mask-repeat:no-repeat', 'mask-repeat:no-repeat'
    ].join(';');
    b.appendChild(h);
  }
  document.body.appendChild(b);
  return { el: b, peak: m.opacity };
}

/**
 * Cell division, for the original (at `now`) and the copy (at `copy`). Both round up like a cell; the
 * copy, whole from the start, lies on the original; the two part a little along the line to the copy's
 * slot (one peanut-shaped body), the membrane between them narrows to a thin neck and snaps; both
 * wobble, the copy travels on to its slot (a small overshoot) and both get their own corners back.
 * Returns the parts and the membrane (the flourish's ghost).
 */
function splitParts(orig: HTMLElement, now: Box, copyEl: HTMLElement, copy: Box, movedFrom: Box | null): { parts: Part[]; ghosts: HTMLElement[] } {
  const dx = copy.left + copy.width / 2 - (now.left + now.width / 2);
  const dy = copy.top + copy.height / 2 - (now.top + now.height / 2);
  const dist = Math.hypot(dx, dy);
  const ux = dist > 0.5 ? dx / dist : 1;
  const uy = dist > 0.5 ? dy / dist : 0;
  const along = Math.abs(dx) >= Math.abs(dy);
  /** A scale `a` along the line to the copy and `c` across it (times `rx`, `ry`). */
  const sc = (a: number, c: number, rx = 1, ry = 1) => `scale(${r3((along ? a : c) * rx)}, ${r3((along ? c : a) * ry)})`;
  /** `k` px along the line to the copy, from `base` (a share of the way back from the copy to the original). */
  const go = (k: number, base = 0) => `translate(${fx(dx * base + ux * k)}, ${fx(dy * base + uy * k)})`;
  // The original's size along the line and across it, as a cell (an ellipse in its box).
  const len = Math.hypot(now.width * ux, now.height * uy);
  const thick = Math.hypot(now.width * uy, now.height * ux);
  const half = len * 0.32; // how far the halves part while still one body
  const first = (movedFrom && flipFrom(movedFrom, now)) ?? 'none';
  const origFrames: Keyframe[] = [
    { transform: first, easing: CELL_EASE },
    { transform: `${go(0)} scale(1.04)`, offset: 0.18, easing: CELL_EASE }, // rounds up like a cell
    { transform: `${go(-half * 0.25)} ${sc(1.02, 0.98)}`, offset: 0.42, easing: CELL_EASE }, // one lobe of the peanut
    { transform: `${go(-half * 0.3)} ${sc(0.96, 1)}`, offset: 0.58, easing: CELL_EASE }, // the waist pinched
    { transform: `${go(-half * 0.1)} ${sc(1.03, 0.97)}`, offset: 0.66, easing: CELL_EASE }, // snaps: wobbles
    { transform: `${go(0)} ${sc(0.99, 1.01)}`, offset: 0.82, easing: CELL_EASE },
    { transform: 'none' }
  ];
  // The copy, whole from the first frame, exactly on the original (at the original's size).
  const rx = clampScale(now.width / copy.width);
  const ry = clampScale(now.height / copy.height);
  const over = (v: number) => Math.max(-SPLIT_OVERSHOOT_MAX_PX, Math.min(SPLIT_OVERSHOOT_MAX_PX, v * SPLIT_OVERSHOOT));
  const copyFrames: Keyframe[] = [
    { transform: `${go(0, -1)} ${sc(1, 1, rx, ry)}`, easing: CELL_EASE },
    { transform: `${go(0, -1)} ${sc(1.04, 1.04, rx, ry)}`, offset: 0.18, easing: CELL_EASE },
    { transform: `${go(half * 1.25, -1)} ${sc(1.02, 0.98, rx, ry)}`, offset: 0.42, easing: CELL_EASE }, // the other lobe
    { transform: `${go(half * 1.45, -1)} ${sc(0.96, 1, rx, ry)}`, offset: 0.58, easing: CELL_EASE },
    { transform: `${go(half * 1.7, -1)} ${sc(1.03, 0.97, rx, ry)}`, offset: 0.66, easing: CELL_EASE }, // snaps
    { transform: `translate(${fx(over(dx))}, ${fx(over(dy))}) ${sc(0.99, 1.01)}`, offset: 0.86, easing: CELL_EASE }, // overshoots
    { transform: 'none' }
  ];
  // The item's own outline (the selection ring on a tile's cell) rounds with its face, in the same animation.
  withCorners(orig, origFrames, [0.18, 0.66], 0.82);
  withCorners(copyEl, copyFrames, [0.18, 0.66], 0.86);
  const parts: Part[] = [
    { el: orig, kind: 'split', frames: origFrames, opts: { duration: SPLIT_MS, easing: 'linear' } },
    { el: copyEl, kind: 'split', frames: copyFrames, opts: { duration: SPLIT_MS, easing: 'linear' } }
  ];
  const faces = [roundPart(orig, 'split', SPLIT_MS, 0.18, 0.66, 0.82), roundPart(copyEl, 'split', SPLIT_MS, 0.18, 0.66, 0.86)];
  for (const f of faces) if (f) parts.push(f);
  // The membrane, only between two cells (an open folder keeps its corners: there is no waist to fill).
  // While joined (42–58 %) the cells' centres are 1.5–1.75 halves apart: it spans 1.625, centred between
  // them. It fills the waist as they part, thins away as the waist pinches, and is gone when it snaps.
  if (!faces[0] || !faces[1]) return { parts, ghosts: [] };
  const deg = (Math.atan2(uy, ux) * 180) / Math.PI;
  const bridge = bridgeOf(orig, now, half * 1.625, len, thick, deg);
  const at = (k: number) => `${go(k)} rotate(${r3(deg)}deg)`;
  const peak = bridge.peak;
  parts.push({
    el: bridge.el, kind: 'split', opts: { duration: SPLIT_MS, easing: 'linear' },
    frames: [
      { transform: at(half * 0.45), opacity: 0 },
      { transform: at(half * 0.45), opacity: 0, offset: 0.36, easing: CELL_EASE },
      { transform: at(half * 0.5), opacity: peak, offset: 0.42, easing: CELL_EASE }, // joins the two cells: one body
      { transform: at(half * 0.54), opacity: peak, offset: 0.48, easing: CELL_EASE },
      { transform: at(half * 0.575), opacity: 0, offset: 0.58 }, // the waist pinched to its neck: snaps
      { transform: at(half * 0.575), opacity: 0 }
    ]
  });
  return { parts, ghosts: [bridge.el] };
}

/** The original alone (its copy is not in view): it rounds up like a cell, swells, pinches at the waist and settles. */
function pinchParts(el: HTMLElement): Part[] {
  const frames: Keyframe[] = [
    { transform: 'none', easing: CELL_EASE },
    { transform: 'scale(1.06)', offset: 0.3, easing: CELL_EASE },
    { transform: 'scale(1.12, 0.86)', offset: 0.6, easing: CELL_EASE },
    { transform: 'scale(0.97, 1.03)', offset: 0.85, easing: CELL_EASE },
    { transform: 'none' }
  ];
  withCorners(el, frames, [0.3, 0.6], 0.85);
  const face = roundPart(el, 'pinch', PINCH_MS, 0.25, 0.7, 0.85);
  return face ? [{ el, kind: 'pinch', opts: { duration: PINCH_MS, easing: 'linear' }, frames }, face] : [{ el, kind: 'pinch', opts: { duration: PINCH_MS, easing: 'linear' }, frames }];
}

/**
 * Call right AFTER a duplicate is applied to the draft (it is not drawn yet): `originalId` was copied
 * to `copyId`. `reveal` shows the copy's page (the editor's showItsPage); it always runs exactly once:
 * at once when nothing plays; on the next frame when the copy is drawn (in view: the split plays;
 * scrolled out of view: the original only pinches); or when the original's pinch ends when the copy
 * is on another page. Then, only if the page of folder `folderId` really changed (`pageOf` read before
 * and after the reveal), that page turns in the direction it went. A drag (the shared cancel) during
 * the pinch reveals at once, with no page turn. The edit's glide moves what made room; its pop-in
 * skips the two (claimed). Decoration only: the duplicate is already made.
 */
export function playDuplicate(
  dashboardId: string | undefined, originalId: string, copyId: string,
  opts: { reveal: () => void; folderId?: string; pageOf?: () => number }
): void {
  let revealed = false;
  const reveal = () => {
    if (revealed) return;
    revealed = true;
    try {
      opts.reveal();
    } catch (e) {
      sayAnimationFailure(e);
    }
  };
  if (!allowed(dashboardId)) return reveal();
  let before: Box | null;
  try {
    before = boxOf(animationEnv().findNode(originalId)); // still the drawing before the duplicate
    if (!before) return reveal();
    claimFlourish([originalId, copyId]);
  } catch (e) {
    sayAnimationFailure(e);
    return reveal();
  }
  nextFrame(() => {
    const orig = measured(originalId);
    if (!orig) return reveal();
    const copy = measured(copyId);
    if (copy) {
      // Drawn: on this page. In view, the split; scrolled out of view, the original pinches.
      reveal();
      const vw = typeof window !== 'undefined' ? window.innerWidth : Infinity;
      const vh = typeof window !== 'undefined' ? window.innerHeight : Infinity;
      const b = copy.box;
      const inView = !(b.left + b.width < 0 || b.top + b.height < 0 || b.left > vw || b.top > vh);
      if (inView) {
        const moved = flipFrom(before!, orig.box) ? before : null;
        const split = splitParts(orig.el, orig.box, copy.el, copy.box, moved);
        run(dashboardId, split.parts, split.ghosts);
      } else {
        run(dashboardId, pinchParts(orig.el));
      }
      return;
    }
    // On another page: the original pinches, then its page turns to the copy.
    run(dashboardId, pinchParts(orig.el), [], (why) => {
      if (why !== 'finished' && why !== 'safety-net') return reveal(); // a drag (or Off): at once, no turn
      const from = readPage(opts.pageOf);
      reveal();
      if (opts.folderId && from !== null) slideIfTurned(dashboardId!, opts.folderId, from, opts.pageOf!);
    });
  }, reveal);
}

function readPage(pageOf: (() => number) | undefined): number | null {
  if (!pageOf) return null;
  try {
    const p = pageOf();
    return Number.isFinite(p) ? p : null;
  } catch (e) {
    sayAnimationFailure(e);
    return null;
  }
}

/** Once the reveal is drawn: the folder's page slides in only if it changed, from the side it went. */
function slideIfTurned(dashboardId: string, folderId: string, from: number, pageOf: () => number): void {
  nextFrame(() => {
    const to = readPage(pageOf);
    if (to === null || to === from) return;
    slidePage(dashboardId, folderId, to > from ? 1 : -1);
  });
}

// ---- 11. Extract and delete ---------------------------------------------------------------------------

/** What startExtract measured and prepared before the change was drawn. */
export interface ExtractStart {
  dashboardId: string;
  shell: HTMLElement | null;
  /** The items drawn inside the folder: a copy of each (detached) and the box it was in. */
  flyers: { id: string; copy: HTMLElement; from: Box }[];
}

/**
 * Call BEFORE the extract is applied to the draft (the page is still drawn as it was). It measures the
 * folder and its items, copies them, and claims them so the edit's glide and delete leave them alone.
 * Null when animations are not allowed or nothing is drawn: the result then just appears. Never throws.
 */
export function startExtract(dashboardId: string | undefined, folderId: string, itemIds: string[]): ExtractStart | null {
  if (!allowed(dashboardId)) return null;
  try {
    const folder = measured(folderId);
    if (!folder) return null;
    claimFlourish([folderId, ...itemIds]);
    const flyers: ExtractStart['flyers'] = [];
    for (const id of itemIds) {
      if (flyers.length >= MAX_ANIMATED) break;
      const it = measured(id);
      if (it) flyers.push({ id, copy: deleteGhost(it.el, it.box), from: it.box });
    }
    for (const f of flyers) f.copy.remove(); // appended again, at the right moment
    return { dashboardId, shell: deleteGhost(folder.el, folder.box, true), flyers };
  } catch (e) {
    sayAnimationFailure(e);
    return null;
  }
}

/**
 * The extract was refused (or never applied): take back what startExtract put on the page, so a refusal
 * leaves nothing behind. Safe to call twice, or with null.
 */
export function abortExtract(start: ExtractStart | null): void {
  if (!start) return;
  start.shell?.remove();
  start.flyers.forEach((f) => f.copy.remove());
}

/**
 * Call right AFTER the extract is applied (not drawn yet), with what startExtract gave. On the next frame:
 * the items' copies fly together from their old boxes to where the real items now are (the real ones wait,
 * hidden, until they land), while the emptied folder's shell stays where it was; then the shell shrinks and
 * fades. Decoration only: the change is already made. Does nothing for a null start.
 */
export function playExtract(start: ExtractStart | null): void {
  if (!start) return;
  const shell = start.shell;
  const onCancel = () => {
    shell?.remove();
    start.flyers.forEach((f) => f.copy.remove());
  };
  nextFrame(() => {
    const parts: Part[] = [];
    const ghosts: HTMLElement[] = [];
    if (shell) {
      ghosts.push(shell);
      parts.push({
        el: shell, kind: 'delete', opts: { duration: EXTRACT_DELETE_MS, delay: EXTRACT_MS, easing: 'ease-in', fill: 'both' },
        frames: [{ transform: 'scale(1)', opacity: 1 }, { transform: `scale(${DELETE_SCALE})`, opacity: 0 }]
      });
    }
    for (const f of start.flyers) {
      const real = measured(f.id);
      if (!real) continue;
      const t = flipFrom(real.box, f.from); // the copy sits at its old box; this draws it at the new one
      if (!t) continue;
      document.body.appendChild(f.copy);
      ghosts.push(f.copy);
      parts.push({ el: f.copy, kind: 'extract', opts: { duration: EXTRACT_MS, easing: EASE_OUT, fill: 'forwards' }, frames: [{ transform: 'none' }, { transform: t }] });
      // The real item waits, hidden, for its copy to land.
      parts.push({ el: real.el, kind: 'extract', opts: { duration: EXTRACT_MS, easing: 'linear' }, frames: [{ opacity: 0 }, { opacity: 0 }] });
    }
    run(start.dashboardId, parts, ghosts);
    if (parts.length === 0) onCancel();
  }, onCancel);
}

/** What decides where everything is drawn: each node's id, container, placement, sizes and view. */
function layoutKey(d: TreeDashboard): string {
  const out: unknown[] = [];
  const walk = (items: TreeItem[] | undefined, at: string) => {
    for (const n of Array.isArray(items) ? items : []) {
      if (!n) continue;
      const x = n as unknown as Record<string, unknown>;
      const f = n.kind === 'folder' ? n.folder : undefined;
      out.push([at, x.id, x.kind, x.placement, x.size, f?.open, f?.contentSize, f?.shape, f?.tabPosition, (x.note as { shape?: unknown } | undefined)?.shape]);
      if (n.kind === 'folder') walk(n.folder?.items, String(x.id));
    }
  };
  for (const t of Array.isArray(d?.tabs) ? d.tabs : []) walk(t.items, `tab:${t.id}`);
  return JSON.stringify(out);
}

/**
 * Watch the edit session: every change of the draft (an edit, Undo, Redo, Discard) is drawn with
 * playEdit. Starting a session or switching dashboards is not an edit. Returns the unsubscribe.
 */
export function watchEdits(): () => void {
  let prev: EditSession | null = null;
  return session.subscribe((s) => {
    const p = prev;
    prev = s;
    if (!s || !p || p.dashboardId !== s.dashboardId || p.draft === s.draft) return;
    // A save that took the server's copy of the draft: when its layout is the one on screen, nothing
    // moved, so no pass runs (it would only snap the glides still playing).
    if (s.saved !== p.saved && s.draft === s.saved && layoutKey(p.draft) === layoutKey(s.draft)) return;
    // 15. An Undo or Redo: one step back or forward through the history (what it changed glows).
    const top = <T,>(a: T[]) => a[a.length - 1];
    const stepped =
      (s.draft === top(p.undo) && top(s.redo) === p.draft) || (s.draft === top(p.redo) && top(s.undo) === p.draft);
    try {
      playEdit(s.dashboardId, p.draft, s.draft, { glow: stepped });
    } catch (e) {
      sayAnimationFailure(e); // the edit itself is already made
    }
  });
}

// ---- 6. Saved -----------------------------------------------------------------------------------

/** After a successful save only: the tick by the Save control appears, settles and fades. */
export function playSavedTick(dashboardId: string | undefined, el: HTMLElement | null): boolean {
  if (!el || !allowed(dashboardId)) return false;
  return !!run(dashboardId, [{
    el, kind: 'saved', opts: { duration: SAVED_MS, easing: 'ease-out' },
    frames: [
      { transform: 'scale(0.5)', opacity: 0 },
      { transform: 'scale(1.15)', opacity: 1, offset: 0.25 },
      { transform: 'scale(1)', opacity: 1, offset: 0.45 },
      { transform: 'scale(1)', opacity: 1, offset: 0.75 },
      { transform: 'scale(1)', opacity: 0 }
    ]
  }]);
}

// ---- 9. Status change ---------------------------------------------------------------------------

/** The statuses a pulse is for: a real result, never "checking" or "checks are off". */
const REAL = new Set(['up', 'down', 'error']); // 'unknown' (a failed or first-ever fetch) is no result

/**
 * True when a status change deserves a pulse: from one real result to a different one. The first
 * result after loading is not a change.
 */
export function statusChanged(prev: string | undefined, next: string | undefined): boolean {
  return !!prev && !!next && prev !== next && REAL.has(prev) && REAL.has(next);
}

/** A status dot pulses twice, then settles. */
export function playStatusPulse(dashboardId: string | undefined, el: HTMLElement | null): boolean {
  if (!el || !allowed(dashboardId)) return false;
  const s = `scale(${PULSE_SCALE})`;
  return !!run(dashboardId, [{
    el, kind: 'status-pulse', opts: { duration: PULSE_MS, easing: 'ease-in-out' },
    frames: [
      { transform: 'scale(1)' }, { transform: s, offset: 0.25 }, { transform: 'scale(1)', offset: 0.5 },
      { transform: s, offset: 0.75 }, { transform: 'scale(1)' }
    ]
  }]);
}

// ---- 12. A remote script tile's run ends --------------------------------------------------------------

/** 12. A finished run: the ring over the icon closes, the tick shows and both fade (Jonathan: 1.5–2 s, clearly seen). */
export const SCRIPT_DONE_MS = 1500;
/** 12. A failed run: the shake, and the red ring's flash over the icon. */
export const SCRIPT_SHAKE_MS = 600;
export const SCRIPT_FLASH_MS = 1500;
/** 12. How far the shake moves the tile, at most. */
export const SCRIPT_SHAKE_PX = 8;

/** What a tile's run looks like as it ends: 'quiet' (stopped by you, or simply gone) shows nothing. */
export type ScriptOutcome = 'finished' | 'failed' | 'quiet';

/**
 * Call when a remote script tile's run has just ended (never on first load: only a run the tile saw
 * running). `tile` is the tile, `ring` its edge ring and `tick` its tick, all drawn already. `onEnd`
 * runs exactly once, however it ends (at once when nothing plays). True when something plays.
 */
export function playScriptEnd(
  dashboardId: string | undefined,
  els: { tile: HTMLElement | null; ring: HTMLElement | SVGElement | null; tick: HTMLElement | null },
  outcome: ScriptOutcome,
  onEnd?: () => void
): boolean {
  const done = () => {
    try {
      onEnd?.();
    } catch (e) {
      sayAnimationFailure(e);
    }
  };
  if (outcome === 'quiet' || !allowed(dashboardId)) {
    done();
    return false;
  }
  const parts: Part[] = [];
  const ring = els.ring as HTMLElement | null; // an SVG element animates the same way
  if (outcome === 'finished') {
    if (ring) parts.push({
      el: ring, kind: 'script-end', opts: { duration: SCRIPT_DONE_MS, easing: 'ease-out', fill: 'forwards' },
      frames: [
        { strokeDasharray: '30 70', opacity: 1 },
        { strokeDasharray: '100 0', opacity: 1, offset: 0.3 },
        { strokeDasharray: '100 0', opacity: 1, offset: 0.7 },
        { strokeDasharray: '100 0', opacity: 0 }
      ]
    });
    if (els.tick) parts.push({
      el: els.tick, kind: 'script-end', opts: { duration: SCRIPT_DONE_MS, easing: 'ease-out', fill: 'forwards' },
      frames: [
        { transform: 'scale(0.5)', opacity: 0, offset: 0 },
        { transform: 'scale(0.5)', opacity: 0, offset: 0.2 },
        { transform: 'scale(1.1)', opacity: 1, offset: 0.4 },
        { transform: 'scale(1)', opacity: 1, offset: 0.5 },
        { transform: 'scale(1)', opacity: 1, offset: 0.8 },
        { transform: 'scale(1)', opacity: 0 }
      ]
    });
  } else {
    const d = SCRIPT_SHAKE_PX;
    if (els.tile) parts.push({
      el: els.tile, kind: 'script-end', opts: { duration: SCRIPT_SHAKE_MS, easing: 'ease-out' },
      frames: [0, -d, d, -d, d, -d * 0.5, d * 0.5, 0].map((x) => ({ transform: `translateX(${x}px)` }))
    });
    if (ring) parts.push({
      el: ring, kind: 'script-end', opts: { duration: SCRIPT_FLASH_MS, easing: 'ease-out', fill: 'forwards' },
      frames: [{ opacity: 0 }, { opacity: 1, offset: 0.15 }, { opacity: 1, offset: 0.65 }, { opacity: 0 }]
    });
  }
  return !!run(dashboardId, parts, [], () => done());
}

// ---- 13. Pages outside a dashboard -----------------------------------------------------------------

/**
 * 13. A computer came online: its dot swells and two soft rings spread out from it, one after the
 * other (1.5 s in all). A new row slides up and fades in. Long enough to be clearly seen (Jonathan).
 */
export const SOFT_PULSE_MS = 1500;
export const SOFT_PULSE_SCALE = 1.6;
/** Each ring spreads to this many times the dot's size as it fades; the second starts this late. */
export const PULSE_RING_SCALE = 3.2;
export const PULSE_RING_MS = 1000;
export const PULSE_RING_GAP_MS = 500;
export const APPEAR_MS = 600;
export const APPEAR_SHIFT_PX = 24;

/**
 * The scope for a page outside a dashboard (a settings page): the global "Animations" setting itself
 * (lib/settings/globalAnimations; load it with loadGlobalAnimations). Not known yet: no motion.
 */
export function globalAnimationScope(): string {
  return GLOBAL_ANIMATIONS;
}

/** A soft ring over a dot, in the dot's own colour (aria-hidden, inert; removed when its flourish ends). */
function pulseRing(dot: HTMLElement): HTMLElement {
  const g = document.createElement('span');
  g.setAttribute('data-testid', 'flourish-pulse-ring');
  g.setAttribute('aria-hidden', 'true');
  g.setAttribute('inert', '');
  g.style.cssText = [
    'position:absolute', 'inset:0', 'border-radius:50%', 'box-sizing:border-box', 'pointer-events:none',
    'border:2px solid currentColor', 'background:transparent', 'opacity:0'
  ].join(';');
  dot.appendChild(g);
  return g;
}

/** A dot swells softly and two rings spread out from it (a computer came online). */
export function playSoftPulse(scope: string | undefined, el: HTMLElement | null): boolean {
  if (!el || !allowed(scope)) return false;
  // The rings sit on the dot: it must place them (positioned) and give them its colour.
  try {
    if (getComputedStyle(el).position === 'static') el.style.position = 'relative';
    el.style.color = getComputedStyle(el).backgroundColor || '';
  } catch {
    /* nsf: allow The rings may land elsewhere, but the dot's own pulse still shows. */
  }
  const rings = [pulseRing(el), pulseRing(el)];
  const ring = (g: HTMLElement, delay: number): Part => ({
    el: g, kind: 'soft-pulse', opts: { duration: PULSE_RING_MS, delay, easing: 'ease-out' },
    frames: [{ transform: 'scale(1)', opacity: 0.9 }, { transform: `scale(${PULSE_RING_SCALE})`, opacity: 0 }]
  });
  const s = `scale(${SOFT_PULSE_SCALE})`;
  return !!run(scope, [
    {
      el, kind: 'soft-pulse', opts: { duration: SOFT_PULSE_MS, easing: 'ease-in-out' },
      frames: [{ transform: 'scale(1)' }, { transform: s, offset: 0.2 }, { transform: 'scale(1)', offset: 0.45 }, { transform: s, offset: 0.6 }, { transform: 'scale(1)' }]
    },
    ring(rings[0], 0),
    ring(rings[1], PULSE_RING_GAP_MS)
  ], rings);
}

/** A new row slides up and fades in, where it already is. */
export function playAppear(scope: string | undefined, el: HTMLElement | null): boolean {
  if (!el || !allowed(scope)) return false;
  return !!run(scope, [{
    el, kind: 'appear', opts: { duration: APPEAR_MS, easing: EASE_OUT },
    frames: [{ transform: `translateY(${APPEAR_SHIFT_PX}px)`, opacity: 0 }, { transform: 'translateY(0px)', opacity: 1 }]
  }]);
}

// ---- 14. Copied ------------------------------------------------------------------------------------

/** 14. How long a Copy button shows its tick, and the tick's turn-and-pop in. */
export const COPIED_SHOW_MS = 1200;
export const COPIED_MORPH_MS = 220;

/** A Copy button's icon, just turned into a tick: it turns and pops in. */
export function playCopied(scope: string | undefined, el: Element | null): boolean {
  if (!el || !allowed(scope)) return false;
  return !!run(scope, [{
    el: el as HTMLElement, kind: 'copied', opts: { duration: COPIED_MORPH_MS, easing: EASE_OUT },
    frames: [{ transform: 'rotate(-45deg) scale(0.4)', opacity: 0 }, { transform: 'rotate(0deg) scale(1)', opacity: 1 }]
  }]);
}

// ---- 16. Switching tabs ----------------------------------------------------------------------------

/** 16. A tab switch: how long, and how far the new tab's content starts from its spot. */
export const TAB_SLIDE_MS = 1500;
export const TAB_SLIDE_PX = 120;

/**
 * Call when the user switches the dashboard's tab (never on first load): `dir` 1 is a later tab (its
 * content comes in from the right) and -1 an earlier one. `content` finds the tab's content once the
 * new tab is drawn (the next frame).
 */
export function playTabSlide(
  dashboardId: string | undefined,
  content: () => HTMLElement | null | undefined,
  dir: 1 | -1,
  clip?: () => HTMLElement | null | undefined
): void {
  if (!allowed(dashboardId)) return;
  nextFrame(() => {
    if (!allowed(dashboardId)) return;
    const el = content();
    if (!el || !boxOf(el)) return;
    // The travel is wider than the panel's padding: the panel clips sideways while the slide plays (no
    // page scrollbar flashes), and gets its own overflow back as it ends.
    const panel = clip?.() ?? null;
    const was = panel ? panel.style.overflowX : '';
    if (panel) panel.style.overflowX = 'clip';
    const restore = () => {
      if (panel && panel.style.overflowX === 'clip') panel.style.overflowX = was;
    };
    // A transform makes the content a containing block for anything position:fixed inside it, so it is
    // there only while the slide plays: no fill and no will-change, and run() cancels the animation as
    // it ends, which leaves the content with no transform at all.
    run(dashboardId, [{
      el, kind: 'tab-slide', opts: { duration: TAB_SLIDE_MS, easing: EASE_OUT },
      frames: [{ transform: `translateX(${r3(TAB_SLIDE_PX * dir)}px)`, opacity: 0 }, { transform: 'translateX(0px)', opacity: 1 }]
    }], [], restore);
  });
}

onAnimationReset(() => {
  stopEditFlourish = null;
});
