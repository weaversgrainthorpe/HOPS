<script lang="ts">
  /**
   * The tick box on every tile and folder in edit mode: a round checkbox in the item's top-left
   * corner (an open folder: in its title bar, before the name). Shown while the item is hovered or
   * holds focus, always on touch (coarse pointers), and on every item once multi-select is on
   * (`ticking`). A click ticks or unticks the item without clearing the rest. Its pointerdown is left
   * alone, so a press on it still drags the item; only its click (and double-click) stop here, so
   * ticking never also selects only this item, opens a folder or edits.
   *
   * No transition: it appears and disappears at once, whatever the Animations setting or reduced motion.
   */
  import Icon from '@iconify/svelte';
  import { cornerHandleFit, HANDLE_MIN_PX } from '$lib/editor/handleFit';
  import { tickNode, ticking } from '$lib/stores/nodeSelection';

  interface Props {
    /** The item's node id. */
    id: string;
    /** The item's name, for the accessible label "Select <name>". */
    name: string;
    checked: boolean;
    /** corner: pinned inside the host's top-left (the host is positioned); tile: for a tile, whose name runs along the top and description along the bottom: the middle of its left edge, or the bottom-left where the tile is too short for a description; inline: in the flow (a title bar). */
    placement?: 'corner' | 'tile' | 'inline';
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

  /** A tile at least this tall (px) may show a description under its icon (TileContent drops it below 90 px inside). */
  const TILE_DESC_MIN_PX = 92;

  /** Sized to its host like the edit handle (handleFit): inside the corner, never over the centre. */
  function fitCorner(el: HTMLElement, on: boolean) {
    let ro: ResizeObserver | null = null;
    const apply = () => {
      const host = el.parentElement;
      if (!host) return;
      const r = host.getBoundingClientRect();
      const f = cornerHandleFit(r.width, r.height);
      // One size for every tick box (a tile's, a folder's): the smallest tap-sized handle.
      el.style.setProperty('--tb-size', `${HANDLE_MIN_PX}px`);
      el.style.setProperty('--tb-offset', `${f.offsetPx}px`);
      // A tile with room for a description (as TileContent's) keeps it along the bottom: the box goes to the
      // middle of the left edge, over the icon's side. A shorter one (Small) has none: the bottom-left.
      el.classList.toggle('mid', placement === 'tile' && !!host.querySelector('.tc-icon') && r.height >= TILE_DESC_MIN_PX);
    };
    const start = (yes: boolean) => {
      ro?.disconnect();
      ro = null;
      if (!yes || typeof ResizeObserver === 'undefined' || !el.parentElement) return;
      ro = new ResizeObserver(apply);
      ro.observe(el.parentElement);
      apply();
    };
    start(on);
    return { update: start, destroy: () => ro?.disconnect() };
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
  use:ownEvents={id}
  use:fitCorner={placement !== 'inline'}
>
  {#if checked}<Icon icon="mdi:check-bold" width="82%" />{/if}
</button>

<style>
  .tick-box {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: 0 0 auto;
    width: 1.5rem;
    height: 1.5rem;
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
  /* Top-left, inside the item, sized to it and clear of its centre (fitCorner sets the two values).
     The edit handle has the top-right. */
  .tick-box.corner {
    position: absolute;
    top: var(--tb-offset, 0.25rem);
    left: var(--tb-offset, 0.25rem);
    z-index: 4;
    width: var(--tb-size, 1.75rem);
    height: var(--tb-size, 1.75rem);
  }
  /* A tile: its name runs along the top and its description along the bottom, and the status dot and edit
     handle take the top corners. The tick box takes the bottom-left of a tile too short for a description
     (Small), else the middle of its left edge (.mid): over the icon's side, never its centre or any text. */
  .tick-box.tile {
    position: absolute;
    /* In from the left edge, flush with the bottom: a Small tile has no height to spare below its name. */
    bottom: var(--tb-offset, 0.25rem);
    left: max(var(--tb-offset, 0.25rem), 2px);
    z-index: 4;
    width: var(--tb-size, 1.75rem);
    height: var(--tb-size, 1.75rem);
  }
  .tick-box.tile.mid {
    bottom: auto;
    top: 50%;
    transform: translateY(-50%);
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
