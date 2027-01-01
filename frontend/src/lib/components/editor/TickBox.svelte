<script lang="ts" module>
  /**
   * The badges' checks, batched (Task 120 fix round 1, review M3): every badge that asks in a frame is measured first,
   * then all of them are moved, so moving one never forces a layout before the next one's reads. One MutationObserver
   * per container (not one per badge) says when its items change.
   */
  type Check = () => (() => void) | null;
  const due = new Set<Check>();
  let frame = 0;
  function runChecks() {
    frame = 0;
    const now = [...due];
    due.clear();
    const writes = now.map((c) => c());
    for (const w of writes) w?.();
  }
  export function scheduleCheck(c: Check) {
    due.add(c);
    if (!frame) frame = requestAnimationFrame(runChecks);
  }
  export function cancelCheck(c: Check) {
    due.delete(c);
  }
  const watched = new WeakMap<Element, { mo: MutationObserver; checks: Set<Check> }>();
  /** Check `c` again whenever `container`'s own items change (a folder beside it opened in place or closed). */
  export function watchContainer(container: Element, c: Check): () => void {
    if (typeof MutationObserver === 'undefined') return () => {};
    let w = watched.get(container);
    if (!w) {
      const checks = new Set<Check>();
      const mo = new MutationObserver(() => {
        for (const x of checks) scheduleCheck(x);
      });
      mo.observe(container, { childList: true });
      w = { mo, checks };
      watched.set(container, w);
    }
    w.checks.add(c);
    const entry = w;
    return () => {
      entry.checks.delete(c);
      if (entry.checks.size === 0) {
        entry.mo.disconnect();
        watched.delete(container);
      }
    };
  }
</script>

<script lang="ts">
  /**
   * The tick box on every tile and folder in edit mode: a round 24 px checkbox (HANDLE_MIN_PX, the same size
   * everywhere). On a tile of any type and size, a note of any shape and a folder (open on a tab, minimised, or open
   * inside another folder) it sits INSIDE the item's top-left corner, a few px in from both edges (placement
   * "corner", handleFit's tickBadgeSpot: one rule, the same spot for every kind; Task 134, owner 2026-11-22, revising
   * Task 120's badge half outside the corner). It never reaches past its item, so it never touches the item above or
   * left of it. Nothing moves or shrinks for it, in view or edit mode. A tile with an icon, and a minimised folder
   * (drawn as a tile, its preview its icon), has it over its icon's top-left corner instead, so it covers no text
   * (Task 5.A8c, W7, owner 2026-12-22: "a"; R9). Where even that would cover text (a Small or Small+ tile's two-line name,
   * a tile with No icon), it goes where it covers none, and on a Small, Small+ or Medium item with no room for 24 px it is drawn
   * smaller, still a 24 px click target inside its item (Task 5.B1b, R9 firm; handleFit tickBadgeSpot and
   * tickTargetSpot). On a dashboard tab it sits in its tab (placement "inline"). Shown while the item is hovered or holds focus,
   * always on touch (coarse pointers), and on every item once multi-select is on (`ticking`). A click ticks or unticks
   * the item without clearing the rest. Its pointerdown is left alone, so a press on it still drags the item; only its
   * click (and double-click) stop here, so ticking never also selects only this item, opens a folder or edits.
   *
   * Its inset follows the item's size (measured on the host, as the edit handle is) and corner radius. Two things
   * still move it further in, so it never covers them: a neighbour's resize grip, which reaches 4 px over that
   * folder's edge onto this item's corner (it moves aside the shorter way, so the grip stays whole to grab: Task 120
   * fix round 1, review I2), and, inside a folder open in place on small cells, that folder's own badge (it goes just
   * below it, so two badges never meet).
   *
   * No transition: it appears and disappears at once, whatever the Animations setting or reduced motion.
   */
  import Icon from '@iconify/svelte';
  import { tickBadgeSpot, tickTargetSpot, TICK_BADGE_PX, type TickText } from '#lib/editor/handleFit.ts';
  import { tickNode, ticking } from '#lib/stores/nodeSelection.ts';
  import { named } from '#lib/utils/untitled.ts';

  interface Props {
    /** The item's node id. */
    id: string;
    /** The item's name, for the accessible label "Select <name>". */
    name: string;
    checked: boolean;
    /** corner: inside the host's top-left corner (the host is positioned); inline: in the flow (a tab). */
    placement?: 'corner' | 'inline';
    /**
     * What a click does (default: tick or untick item `id`). A tab's tick box ticks the tab (Task 18):
     * the same control and look, another kind of selection.
     */
    onTick?: () => void;
    /** Shown on every host (multi-select is on for its kind). Default: items are being ticked. */
    shown?: boolean;
    /** Its place in the Tab order (default: the button's own). A tab's follows its tab's roving stop. */
    tabindex?: number;
    /**
     * The item is Small, Small+ or Medium (by size class; Medium: owner, 2026-12-22): where a 24 px badge would cover
     * its text and has nowhere else to go, it is drawn smaller (handleFit tickBadgeSpot).
     */
    mayShrink?: boolean;
  }
  let { id, name, checked, placement = 'corner', onTick, shown, tabindex, mayShrink = false }: Props = $props();

  const label = $derived(`Select ${named(name)}`);

  /** The host's layout size and its drawn corner's radius (px); unknown (0) until measured. */
  let size = $state({ w: 0, h: 0, r: 0 });
  /** How far a neighbour's grip (or the badge of the folder it is in) moves the badge further in (px). */
  let move = $state({ x: 0, y: 0 });
  /** A tile's icon's box (its top-left corner from the host's outer edge), where the badge lies (Task 5.A8c); null:
   *  no icon (the corner). */
  let icon = $state<{ leftPx: number; topPx: number } | null>(null);
  /** A tile's (or minimised folder's) text lines as drawn, from the host's outer edge: the badge covers none of them. */
  let text = $state<TickText[]>([]);
  const spot = $derived(tickBadgeSpot(size.w, size.h, size.r, move.x, move.y, icon, text, mayShrink));
  /** Drawn under 24 px: its 24 px click target, from the badge's own top-left (inside its item). */
  const target = $derived(spot.sizePx < TICK_BADGE_PX ? tickTargetSpot(size.w, size.h, spot) : null);
  /**
   * The host's own border (a folder's 1 px edge): an absolutely placed child is placed from inside it, so the spot
   * is counted from the outer edge, as for every other item.
   */
  let edge = $state({ x: 0, y: 0 });

  /** Said on an item when its badge moves: the badges of the items inside it check theirs again. */
  const MOVED = 'hops-tick-moved';

  type Box = { left: number; top: number; right: number; bottom: number };
  const meets = (a: Box, b: Box) => Math.min(a.right, b.right) - Math.max(a.left, b.left) > 0 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 0;

  /** The face whose corner the badge sits in: a tile's or minimised folder's face, else the host itself. */
  function faceOf(host: HTMLElement): HTMLElement {
    return host.querySelector<HTMLElement>(':scope > [data-item-face], :scope > * > [data-item-face]') ?? host;
  }

  /**
   * A tile's (or minimised folder's) icon box (TileContent's .tc-icon), its top-left corner from the host's outer
   * edge, by layout offsets (so a hovered tile's lift or a drooping note's turn never moves it); null when the item has
   * no icon (No icon, a note without one, an open folder).
   */
  function iconCorner(host: HTMLElement, face: HTMLElement): { leftPx: number; topPx: number } | null {
    if (face === host) return null;
    const ic = face.querySelector<HTMLElement>('.tc-icon');
    if (!ic || ic.closest('[data-node-id]') !== host) return null;
    let x = host.clientLeft, y = host.clientTop;
    let e: HTMLElement | null = ic;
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
    return e === host ? { leftPx: x, topPx: y } : null;
  }

  /** An element's layout place inside the host, from the host's outer edge (offsets: a hovered face's lift is ignored). */
  function layoutCorner(host: HTMLElement, el: HTMLElement): { x: number; y: number } | null {
    let x = host.clientLeft, y = host.clientTop;
    let e: HTMLElement | null = el;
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
    return e === host ? { x, y } : null;
  }

  /**
   * A tile's (or minimised folder's) text as drawn: each line of its name and description, cut to what the boxes that
   * clip it show (a Small name's lines past its two are hidden), from the host's outer edge. Measured against its face,
   * whose layout place is added, so a hovered face's lift moves nothing. None for an item that keeps the corner (an
   * open folder, whose bar keeps the badge's room; a note).
   */
  function textLines(host: HTMLElement, face: HTMLElement): TickText[] {
    if (face === host || face.classList.contains('entry-note')) return [];
    const at = layoutCorner(host, face);
    if (!at) return [];
    const fr = face.getBoundingClientRect();
    const out: TickText[] = [];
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
        if (r - l > 0.5 && b - t > 0.5) out.push({ left: l - fr.left + at.x, top: t - fr.top + at.y, right: r - fr.left + at.x, bottom: b - fr.top + at.y });
      }
    }
    return out;
  }
  const sameText = (a: TickText[], b: TickText[]) =>
    a.length === b.length && a.every((q, i) => q.left === b[i].left && q.top === b[i].top && q.right === b[i].right && q.bottom === b[i].bottom);

  /**
   * Keep the badge where it belongs (measure only; the write is returned, batched with every other badge's):
   *  - its inset from the host's size and corner;
   *  - aside from a neighbour's resize grip reaching onto its corner (the shorter way: right past a grip to its left,
   *    down past one above it, whichever is less for a corner grip);
   *  - below the badge of the folder open in place it is in, where the two would meet.
   */
  function keepCorner(el: HTMLElement, on: string | false) {
    if (on === false) return {};
    const host0 = el.parentElement;
    const ancestor = host0?.parentElement?.closest<HTMLElement>('[data-node-id]') ?? null;
    let ro: ResizeObserver | null = null;
    const check = (): (() => void) | null => {
      const host = el.parentElement;
      if (!host || !el.isConnected) return null;
      const border = { x: host.clientLeft, y: host.clientTop };
      const r = parseFloat(getComputedStyle(faceOf(host)).borderTopLeftRadius) || 0;
      const now = { w: host.offsetWidth, h: host.offsetHeight, r };
      const nowIcon = iconCorner(host, faceOf(host));
      const nowText = textLines(host, faceOf(host));
      const base = tickBadgeSpot(now.w, now.h, now.r, 0, 0, nowIcon, nowText, mayShrink);
      const side = base.sizePx;
      const hr = host.getBoundingClientRect();
      const at = { left: hr.left + base.leftPx, top: hr.top + base.topPx };
      let x = 0, y = 0;
      const sibs = [...(host.parentElement?.children ?? [])].filter((e): e is HTMLElement => e !== host && e instanceof HTMLElement);
      const grips = sibs.flatMap((sib) => [...sib.querySelectorAll<HTMLElement>('.rh')]).map((g) => g.getBoundingClientRect()).filter((g) => g.width > 0);
      for (let round = 0; round < 3; round++) {
        let movedNow = false;
        for (const g of grips) {
          const b = { left: at.left + x, top: at.top + y, right: at.left + x + side, bottom: at.top + y + side };
          if (!meets(b, g)) continue;
          const fromLeft = g.left < hr.left, fromAbove = g.top < hr.top;
          const dx = g.right + 1 - b.left, dy = g.bottom + 1 - b.top;
          if (fromLeft && (!fromAbove || dx <= dy)) x += dx;
          else y += dy;
          movedNow = true;
        }
        if (!movedNow) break;
      }
      const outer = ancestor?.querySelector(':scope > [data-tick-box]');
      if (outer) {
        const o = outer.getBoundingClientRect();
        const left = at.left + x, top = at.top + y;
        if (o.width > 0 && Math.min(o.right, left + side) - Math.max(o.left, left) > 0 && o.bottom > top) y = o.bottom + 1 - at.top;
      }
      const r2 = (v: number) => Math.max(0, Math.round(v * 100) / 100);
      x = r2(x);
      y = r2(y);
      return () => {
        if (border.x !== edge.x || border.y !== edge.y) edge = border;
        const iconMoved = nowIcon?.leftPx !== icon?.leftPx || nowIcon?.topPx !== icon?.topPx;
        if (iconMoved) icon = nowIcon;
        const textMoved = !sameText(nowText, text);
        if (textMoved) text = nowText;
        const resized = now.w !== size.w || now.h !== size.h || now.r !== size.r || iconMoved || textMoved;
        if (resized) size = now;
        if (resized || x !== move.x || y !== move.y) {
          move = { x, y };
          // Its own items' badges are checked against it again.
          host.dispatchEvent(new CustomEvent(MOVED));
        }
      };
    };
    const again = () => scheduleCheck(check);
    ancestor?.addEventListener(MOVED, again);
    // Checked again whenever it comes into view: the item hovered or focused, or ticking turned on; and whenever the
    // item is resized (as the edit handle is: EditHandle's fitCorner).
    host0?.addEventListener('pointerenter', again);
    host0?.addEventListener('focusin', again);
    const unTicking = ticking.subscribe(() => again());
    if (host0 && typeof ResizeObserver !== 'undefined') {
      ro = new ResizeObserver(again);
      ro.observe(host0);
    }
    // A folder next to it opened or closed (its container's items change): its grips come or go.
    const unwatch = host0?.parentElement ? watchContainer(host0.parentElement, check) : () => {};
    again();
    return {
      // Its name changed (renamed while shown): its text is measured again.
      update: () => again(),
      destroy: () => {
        ro?.disconnect();
        unwatch();
        cancelCheck(check);
        ancestor?.removeEventListener(MOVED, again);
        host0?.removeEventListener('pointerenter', again);
        host0?.removeEventListener('focusin', again);
        unTicking();
      }
    };
  }

  /**
   * Real (non-delegated) listeners, so stopPropagation keeps the click and double-click from reaching
   * the item whoever listens there (Svelte's delegated handlers or native ones). A tile's cell listens
   * in the capture phase, so it skips a click from inside [data-tick-box] itself.
   */
  function ownEvents(el: HTMLElement, itemId: string) {
    let current = itemId;
    const click = (e: Event) => {
      e.preventDefault();
      e.stopPropagation();
      if (onTick) onTick();
      else tickNode(current);
    };
    const stop = (e: Event) => e.stopPropagation();
    // A checkbox toggles on Space only (the ARIA checkbox pattern); a button would also click on Enter.
    const enter = (e: KeyboardEvent) => {
      if (e.key === 'Enter') e.preventDefault();
    };
    el.addEventListener('click', click);
    el.addEventListener('dblclick', stop);
    el.addEventListener('keydown', enter);
    return {
      update(next: string) {
        current = next;
      },
      destroy() {
        el.removeEventListener('click', click);
        el.removeEventListener('dblclick', stop);
        el.removeEventListener('keydown', enter);
      }
    };
  }
</script>

<button
  type="button"
  class="tick-box {placement}"
  class:checked
  class:shown={shown ?? $ticking}
  {tabindex}
  role="checkbox"
  aria-checked={checked}
  aria-label={label}
  title={label}
  data-tick-box
  style:left={placement === 'corner' ? `${spot.leftPx - edge.x}px` : undefined}
  style:top={placement === 'corner' ? `${spot.topPx - edge.y}px` : undefined}
  class:shrunk={!!target}
  style:width={target ? `${spot.sizePx}px` : undefined}
  style:height={target ? `${spot.sizePx}px` : undefined}
  style:--tick-hit-x={target ? `${target.leftPx}px` : undefined}
  style:--tick-hit-y={target ? `${target.topPx}px` : undefined}
  use:ownEvents={id}
  use:keepCorner={placement === 'corner' ? name : false}
>
  {#if checked}<Icon icon="mdi:check-bold" width="82%" />{/if}
</button>

<style>
  .tick-box {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: 0 0 auto;
    /* One size for every tick box (a tile's, a folder's, a tab's): the smallest tap-sized handle (HANDLE_MIN_PX). */
    box-sizing: border-box;
    width: 24px;
    height: 24px;
    padding: 0;
    border: 2px solid var(--text-secondary, var(--text-primary));
    border-radius: 50%;
    background: var(--bg-primary);
    color: var(--on-accent);
    box-shadow: 0 1px 4px var(--shadow);
    cursor: pointer;
    line-height: 1;
    /* Hidden until the host is hovered or holds focus (below); never removed, so Tab reaches it. */
    opacity: 0;
    pointer-events: none;
  }
  /* Ticked: a bold tick in --on-accent (>= 4.5:1 on --accent-solid in every preset), ringed in the same
     colour so it stands out on any folder or tile colour behind it. */
  .tick-box.checked {
    background: var(--accent-solid);
    border-color: var(--on-accent);
  }
  .tick-box:hover:not(.checked) {
    border-color: var(--accent-solid);
  }
  /* The two tones of a tile's ring: one shows on any folder's colour and on the dashboard's dark layer. */
  .tick-box:focus-visible {
    outline: 2px solid var(--ring-over);
    outline-offset: 2px;
    box-shadow: 0 0 0 4px var(--ring-under);
  }
  /* Inside the item's top-left corner (left and top: tickBadgeSpot), above everything in its item. */
  .tick-box.corner {
    position: absolute;
    z-index: 7;
  }
  /* Drawn under 24 px (a Small, Small+ or Medium tile whose text leaves no room): still a 24 x 24 px target (WCAG 2.5.8, R10),
     as Folder's bar-fix is, placed by tickTargetSpot inside its item (counted from inside the badge's 2 px edge). */
  .tick-box.shrunk::before {
    content: '';
    position: absolute;
    left: calc(var(--tick-hit-x, 0px) - 2px);
    top: calc(var(--tick-hit-y, 0px) - 2px);
    width: 24px;
    height: 24px;
  }
  /* Shown on the host's hover or keyboard focus (the host is the tick box's parent) — only the
     INNERMOST item's; on every item while multi-select is on; always on touch. */
  :global(*:hover:not(:has([data-node-id]:hover))) > .tick-box,
  :global(*:focus-within:not(:has([data-node-id]:focus-within))) > .tick-box,
  .tick-box:focus,
  .tick-box.shown {
    opacity: 1;
    pointer-events: auto;
  }
  @media (pointer: coarse) {
    .tick-box {
      opacity: 1;
      pointer-events: auto;
    }
  }
  /* Out of the way while something is being dragged or resized. */
  :global(body.hops-dragging) .tick-box,
  :global(body.hops-resizing) .tick-box {
    opacity: 0 !important;
    pointer-events: none !important;
  }
</style>
