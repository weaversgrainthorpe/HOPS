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
   * inside another folder) it is a badge on the item's top-left corner point, half outside it (placement "corner",
   * handleFit's tickBadgeSpot: one rule, the same spot for every kind; Task 120, owner 2026-11-22). Nothing moves or
   * shrinks for it, in view or edit mode; it may cover the first letter or two of a long name. On a dashboard tab it
   * sits in its tab (placement "inline"). Shown while the item is hovered or holds focus, always on touch (coarse
   * pointers), and on every item once multi-select is on (`ticking`). A click ticks or unticks the item without
   * clearing the rest. Its pointerdown is left alone, so a press on it still drags the item; only its click (and
   * double-click) stop here, so ticking never also selects only this item, opens a folder or edits.
   *
   * Never clipped or covered: where the tab's edge or a container clips the item's left or top edge (a folder open
   * in place's body: its padding is thinner than the badge's overhang), or a folder open in place drawn above the
   * item lies there, the badge moves in just enough to show in full. An unseen probe at the badge's own spot is
   * watched (IntersectionObserver, rooted at the tab's top edge) for what is cut off; the badge itself is never
   * watched, so moving it never feeds back. Inside a folder open in place on small cells, an item in its top-left
   * cell would have its badge meet the folder's: it goes just below it. Beside a neighbour's resize grip it moves
   * aside, so the grip stays whole to grab (fix round 1).
   *
   * No transition: it appears and disappears at once, whatever the Animations setting or reduced motion.
   */
  import Icon from '@iconify/svelte';
  import { tickBadgeSpot, TICK_BADGE_PX } from '$lib/editor/handleFit';
  import { tickNode, ticking } from '$lib/stores/nodeSelection';

  interface Props {
    /** The item's node id. */
    id: string;
    /** The item's name, for the accessible label "Select <name>". */
    name: string;
    checked: boolean;
    /** corner: the badge on the host's top-left corner point (the host is positioned); inline: in the flow (a tab). */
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
  }
  let { id, name, checked, placement = 'corner', onTick, shown, tabindex }: Props = $props();

  const label = $derived(`Select ${name?.trim() ? name : 'Untitled'}`);

  /** How far a clipping container (or an item drawn above this one) moves the badge in (px). */
  let clip = $state({ x: 0, y: 0 });
  const spot = $derived(tickBadgeSpot(clip.x, clip.y));
  const base = tickBadgeSpot();
  /**
   * The host's own border (a folder's 1 px edge): an absolutely placed child is placed from inside it, so the spot
   * is counted from the outer edge, as for every other item.
   */
  let edge = $state({ x: 0, y: 0 });

  /** Said on an item when its badge moves: the badges of the items inside it check theirs again. */
  const MOVED = 'hops-tick-moved';

  type Box = { left: number; top: number; right: number; bottom: number };
  const meets = (a: Box, b: Box) => Math.min(a.right, b.right) - Math.max(a.left, b.left) > 0 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 0;

  /**
   * What lies beside the item that the badge must never cover (px to move it in, right and down):
   *  - a folder open in place drawn above its siblings (raised over its parent's handles) left of or above it;
   *  - a neighbour's resize grip (an open folder's corner, bottom or right grip, a wide note's grip: Task 120 fix
   *    round 1, review I2), which reaches up to 4 px over the folder's edge, so onto this item's corner: the badge
   *    moves aside, the shorter way (right past a grip to its left, down past one above it, whichever is less for a
   *    corner grip), so the grip stays whole to grab.
   */
  function beside(host: HTMLElement, probe: DOMRect, x0: number, y0: number): { x: number; y: number } {
    let x = x0, y = y0;
    const hr = host.getBoundingClientRect();
    const sibs = [...(host.parentElement?.children ?? [])].filter((e): e is HTMLElement => e !== host && e instanceof HTMLElement);
    for (const sib of sibs) {
      if (!sib.matches('.folder.inplace.at-max')) continue;
      const r = sib.getBoundingClientRect();
      const across = Math.min(r.bottom, probe.bottom) - Math.max(r.top, probe.top) > 0;
      const down = Math.min(r.right, probe.right) - Math.max(r.left, probe.left) > 0;
      if (across && r.right <= hr.left + 0.5 && r.right > probe.left) x = Math.max(x, r.right - probe.left);
      if (down && r.bottom <= hr.top + 0.5 && r.bottom > probe.top) y = Math.max(y, r.bottom - probe.top);
    }
    const grips = sibs.flatMap((sib) => [...sib.querySelectorAll<HTMLElement>('.rh')]).map((g) => g.getBoundingClientRect()).filter((g) => g.width > 0);
    for (let round = 0; round < 3; round++) {
      let movedNow = false;
      for (const g of grips) {
        const b = { left: probe.left + x, top: probe.top + y, right: probe.left + x + TICK_BADGE_PX, bottom: probe.top + y + TICK_BADGE_PX };
        if (!meets(b, g)) continue;
        const fromLeft = g.left < hr.left, fromAbove = g.top < hr.top;
        const dx = g.right + 1 - b.left, dy = g.bottom + 1 - b.top;
        if (fromLeft && (!fromAbove || dx <= dy)) x += dx;
        else y += dy;
        movedNow = true;
      }
      if (!movedNow) break;
    }
    return { x, y };
  }

  /**
   * Watch the probe (the badge's unmoved spot) for what cuts it off on the left and top: the tab's top edge (a badge
   * kept inside the tab, clear of the tab strip and stuck bars above it) and any clipping container in it (a folder open in place's body).
   */
  function clipWatch(el: HTMLElement) {
    if (typeof IntersectionObserver === 'undefined') return {};
    const r2 = (v: number) => Math.max(0, Math.round(v * 100) / 100);
    /** What the tab or a clipping container cuts off (the last IntersectionObserver answer). */
    let cut = { x: 0, y: 0 };
    const host0 = el.parentElement;
    const ancestor = host0?.parentElement?.closest<HTMLElement>('[data-node-id]') ?? null;
    /** Measure (no writes), then return the write: batched with every other badge's (scheduleCheck). */
    const check = (): (() => void) | null => {
      const host = el.parentElement;
      if (!host || !el.isConnected) return null;
      const border = { x: host.clientLeft, y: host.clientTop };
      const probe = el.getBoundingClientRect();
      let { x, y } = host ? beside(host, probe, cut.x, cut.y) : { x: cut.x, y: cut.y };
      // The folder it is in (open in place, on small cells): where its own badge would meet that folder's, it goes
      // just below it, so two badges never meet and each stays a whole 24 px target.
      const outer = ancestor?.querySelector(':scope > [data-tick-box]');
      if (outer) {
        const o = outer.getBoundingClientRect();
        const left = probe.left + x, top = probe.top + y;
        if (o.width > 0 && Math.min(o.right, left + TICK_BADGE_PX) - Math.max(o.left, left) > 0 && o.bottom > top) y = o.bottom + 1 - probe.top;
      }
      x = r2(x);
      y = r2(y);
      return () => {
        if (border.x !== edge.x || border.y !== edge.y) edge = border;
        if (x !== clip.x || y !== clip.y) {
          clip = { x, y };
          // Its own items' badges are checked against it again.
          host.dispatchEvent(new CustomEvent(MOVED));
        }
      };
    };
    const again = () => scheduleCheck(check);
    ancestor?.addEventListener(MOVED, again);
    // Checked again whenever it comes into view: the item hovered or focused, or ticking turned on (a folder that
    // opened with a flourish settles without anything else saying so).
    host0?.addEventListener('pointerenter', again);
    host0?.addEventListener('focusin', again);
    const unTicking = ticking.subscribe(() => again());
    // Rooted at the tab, its top edge only: a badge is kept inside the tab, clear of what is above it; its
    // other edges have the page's own room round them. With no tab around it (none today), only its clipping
    // containers count: the window's edges never do (review M3).
    const root = el.closest('.tab-canvas');
    const io = new IntersectionObserver(
      (entries) => {
        const e = entries[entries.length - 1];
        // Wholly cut off (an item on a page not shown): nothing to show, keep the badge where it is.
        if (!e || !e.isIntersecting || e.intersectionRect.width <= 0) return;
        const b = e.boundingClientRect, r = e.intersectionRect;
        cut = { x: r.left - b.left, y: r.top - b.top };
        again();
      },
      { root, rootMargin: root ? '0px 100000px 100000px 100000px' : '100000px', threshold: Array.from({ length: 49 }, (_, i) => i / 48) }
    );
    io.observe(el);
    // A folder next to it opened in place or closed (its container's items change): checked again.
    const unwatch = host0?.parentElement ? watchContainer(host0.parentElement, check) : () => {};
    return {
      destroy: () => {
        io.disconnect();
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
  use:ownEvents={id}
>
  {#if checked}<Icon icon="mdi:check-bold" width="82%" />{/if}
</button>
{#if placement === 'corner'}
  <!-- The badge's unmoved spot, never seen or reached: what a container clips of it moves the badge in. -->
  <span class="tick-probe" aria-hidden="true" data-tick-probe style:left="{base.leftPx - edge.x}px" style:top="{base.topPx - edge.y}px"
    style:width="{TICK_BADGE_PX}px" style:height="{TICK_BADGE_PX}px" use:clipWatch></span>
{/if}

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
  .tick-box:focus-visible {
    outline: 2px solid var(--accent-solid);
    outline-offset: 2px;
  }
  /* The badge on the item's top-left corner point (left and top: tickBadgeSpot). Above everything in its item, and
     its item is drawn after the items left of and above it (reading order), so its half outside lies over them. */
  .tick-box.corner {
    position: absolute;
    z-index: 7;
  }
  .tick-probe {
    position: absolute;
    visibility: hidden;
    pointer-events: none;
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
