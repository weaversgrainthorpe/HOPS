<script lang="ts" module>
  /**
   * Where a tile's tick box sits (placement "tile"): the middle of its left edge where the tile keeps a
   * description line along its bottom (a link tile's TileContent, --desc-room 1), else the bottom-left.
   * A note always takes the bottom-left (Task 110): a plain note's place, the same for every shape
   * (speech, thought, sticky, pinned, taped, index card), with or without an icon, square or wide, so
   * the tick never moves from note to note.
   */
  export function tileTickSpot(isNote: boolean, descRoom: boolean): 'bottom' | 'mid' {
    return !isNote && descRoom ? 'mid' : 'bottom';
  }
</script>

<script lang="ts">
  /**
   * The tick box on every tile and folder in edit mode: a round 24 px checkbox (HANDLE_MIN_PX, the same
   * size everywhere) — on a tile or minimised folder at the middle of its left edge or its bottom-left
   * (placement "tile"), on an open folder in its icon's slot at the start of its title bar or tab (Folder
   * iconSlot), on a dashboard tab in its tab. Shown while the item is hovered or
   * holds focus, always on touch (coarse pointers), and on every item once multi-select is on
   * (`ticking`). A click ticks or unticks the item without clearing the rest. Its pointerdown is left
   * alone, so a press on it still drags the item; only its click (and double-click) stop here, so
   * ticking never also selects only this item, opens a folder or edits.
   *
   * No transition: it appears and disappears at once, whatever the Animations setting or reduced motion.
   */
  import Icon from '@iconify/svelte';
  import { cornerHandleFit } from '$lib/editor/handleFit';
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
    /** A note tile (placement "tile"): always the bottom-left, whatever its shape or icon (tileTickSpot). */
    note?: boolean;
  }
  let { id, name, checked, placement = 'corner', onTick, shown, tabindex, note = false }: Props = $props();

  const label = $derived(`Select ${name?.trim() ? name : 'Untitled'}`);

  /**
   * Its inset from the host's edges, as the edit handle's (handleFit; its size is always 24 px). A tile: at the
   * middle of the left edge where the tile keeps a description line (TileContent's own rule says so: its
   * --desc-room), else the bottom-left.
   */
  function fitCorner(el: HTMLElement, on: boolean) {
    let ro: ResizeObserver | null = null;
    const apply = () => {
      const host = el.parentElement;
      if (!host) return;
      const r = host.getBoundingClientRect();
      el.style.setProperty('--tb-offset', `${cornerHandleFit(r.width, r.height).offsetPx}px`);
      // A tile that keeps a description line keeps it along the bottom: the box goes to the middle of the left
      // edge, over the icon's side. A shorter one (Small) has none: the bottom-left.
      // A note always the bottom-left (tileTickSpot).
      const tc = placement === 'tile' && !note ? host.querySelector('.tc') : null;
      const descRoom = !!tc && getComputedStyle(tc).getPropertyValue('--desc-room').trim() === '1';
      el.classList.toggle('mid', placement === 'tile' && tileTickSpot(note, descRoom) === 'mid');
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
    /* One size for every tick box (a tile's, a folder's, a tab's): the smallest tap-sized handle (HANDLE_MIN_PX).
       The one exception: a bar too thin for it (a folder open in place on phone-sized cells) sets --tick-draw by
       its own height, and the box is drawn that size; its target stays 24 x 24 px (::before, below). */
    box-sizing: border-box;
    width: var(--tick-draw, 24px);
    height: var(--tick-draw, 24px);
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
  /* Its 24 x 24 px target, whatever size it is drawn (an invisible hit area centred on it; every placement
     positions the box, so the target is placed from it). */
  .tick-box::before {
    content: '';
    position: absolute;
    left: 50%;
    /* A thin bar (a folder open in place) places it from its folder's top edge, no deeper than its first inner
       row, as its −'s (--tick-target-top / -h / -y); everywhere else it is centred on the box. */
    top: var(--tick-target-top, 50%);
    width: 24px;
    height: var(--tick-target-h, 24px);
    transform: translate(-50%, var(--tick-target-y, -50%));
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
  /* Top-left, inside the item (fitCorner sets the inset). The edit handle has the top-right. */
  .tick-box.corner {
    position: absolute;
    top: var(--tb-offset, 0.25rem);
    left: var(--tb-offset, 0.25rem);
    z-index: 4;
  }
  /* A tile: its name runs along the top and its description along the bottom, and the status dot and edit
     handle take the top corners. The tick box takes the bottom-left of a tile too short for a description
     (Small), else the middle of its left edge (.mid): over the icon's side, never its centre or any text. */
  .tick-box.tile {
    position: absolute;
    /* In from the left edge, flush with the bottom (over the tile's 1 px border): a Small tile has no height to
       spare below its two-line name. */
    bottom: 0;
    left: max(var(--tb-offset, 0.25rem), 2px);
    z-index: 4;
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
