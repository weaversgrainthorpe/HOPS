<script lang="ts">
  /**
   * The one edit handle: a small pencil button on every editable item — tile,
   * folder (expanded or collapsed), tab and the dashboard. It is a real button ("Edit <name>"),
   * reachable by keyboard; hosts show it on hover or keyboard focus and it is always shown on
   * touch (hover: none). Its pointerdown is left alone so a press on it still drags the item;
   * only its click (and double-click) stop here, so editing never also selects or switches.
   *
   * `options` (a phone's editing canvas, Task 91): the same button in the same spot, as ⋯ ("Options for
   * <name>"): its click opens the item's menu at the button (the menu has Edit… and the rest).
   */
  import Icon from '@iconify/svelte';
  import { cornerHandleFit } from '$lib/editor/handleFit';

  interface Props {
    /** The item's name, for the accessible label "Edit <name>". */
    name: string;
    /** Its click; the button is passed (a ⋯ opens the item's menu at it). */
    onEdit: (button: HTMLElement) => void;
    /** Draw it as ⋯ "Options for <name>" (a phone's editing canvas) in place of the pencil. */
    options?: boolean;
    /** Optional visible text beside the pencil (the "Dashboard" handle). */
    label?: string;
    /**
     * corner: pinned inside the host's top-right (the host is positioned); inline: in the flow
     * (an open folder's title bar, which every open folder has —).
     */
    placement?: 'corner' | 'inline';
    /** Tab order: 0 (default) is a Tab stop; -1 for a roving group's other members. */
    tabindex?: 0 | -1;
  }
  let { name, onEdit, label, placement = 'corner', tabindex = 0, options = false }: Props = $props();

  /**
   * A corner handle is sized to its host, inside its top-right corner and never over the host's
   * centre (handleFit): a click or tap in an item's middle always reaches the
   * item, and the handle never overhangs a neighbour (on touch it is always shown, so a hung handle
   * took the neighbour's taps). Measured on the host (the handle's parent) whenever it resizes.
   * Without ResizeObserver (test DOMs) the CSS default holds.
   */
  function fitCorner(el: HTMLElement, on: boolean) {
    let ro: ResizeObserver | null = null;
    const apply = () => {
      const host = el.parentElement;
      if (!host) return;
      const r = host.getBoundingClientRect();
      const f = cornerHandleFit(r.width, r.height);
      el.style.setProperty('--eh-size', `${f.sizePx}px`);
      el.style.setProperty('--eh-offset', `${f.offsetPx}px`);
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
    return {
      update: start,
      destroy: () => ro?.disconnect()
    };
  }
  const aria = $derived(`${options ? 'Options for' : 'Edit'} ${name?.trim() ? name : 'Untitled'}`);

  /**
   * Real (non-delegated) listeners, so stopPropagation keeps the click and double-click from
   * reaching the item whoever listens there (Svelte's delegated handlers or native ones).
   * pointerdown is deliberately NOT stopped (a press on the handle still drags its item), nor is
   * a right-click (it opens the item's menu).
   */
  function ownEvents(el: HTMLElement) {
    const click = (e: Event) => {
      e.preventDefault();
      e.stopPropagation();
      onEdit(el);
    };
    const stop = (e: Event) => e.stopPropagation();
    el.addEventListener('click', click);
    el.addEventListener('dblclick', stop);
    return {
      destroy() {
        el.removeEventListener('click', click);
        el.removeEventListener('dblclick', stop);
      }
    };
  }
</script>

<button
  type="button"
  class="edit-handle {placement}"
  class:labelled={!!label}
  class:options
  data-edit-handle
  data-options-handle={options ? '' : undefined}
  aria-haspopup={options ? 'menu' : undefined}
  {tabindex}
  aria-label={aria}
  title={aria}
  use:ownEvents
  use:fitCorner={placement === 'corner' && !label}
>
  <Icon icon={options ? 'mdi:dots-horizontal' : 'mdi:pencil'} width="16" />
  {#if label}<span class="text">{label}</span>{/if}
</button>

<style>
  .edit-handle {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 0.35rem;
    min-width: 1.75rem;
    height: 1.75rem;
    padding: 0 0.35rem;
    border: 1px solid var(--border);
    border-radius: 0.375rem;
    background: var(--bg-primary);
    color: var(--text-primary);
    box-shadow: 0 2px 6px var(--shadow);
    cursor: pointer;
    /* Hidden until the host is hovered or holds focus (below); never removed, so Tab reaches it. */
    opacity: 0;
    /* Hidden, it never takes a click meant for the item (a tile's corner, a short tab). */
    pointer-events: none;
    transition: opacity 0.15s;
    font-size: var(--font-small);
    line-height: 1;
  }
  /* Top-right, inside the item, sized to it and clear of its centre (fitCorner sets the two values).
     It paints above everything in its own item (the host is its own stacking context, below). */
  .edit-handle.corner {
    position: absolute;
    top: var(--eh-offset, 0.25rem);
    right: var(--eh-offset, 0.25rem);
    z-index: 4;
    min-width: var(--eh-size, 1.75rem);
    width: var(--eh-size, 1.75rem);
    height: var(--eh-size, 1.75rem);
    padding: 0;
  }
  .edit-handle.labelled {
    padding: 0 0.6rem;
  }
  .edit-handle:hover {
    background: var(--accent-solid);
    color: var(--on-accent);
    border-color: var(--accent-solid);
  }
  .edit-handle:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  /* Shown on the host's hover or keyboard focus (the host is the handle's parent) — only the
     INNERMOST item's: a folder hides its handle while an item inside it is hovered / focused. */
  :global(*:hover:not(:has([data-node-id]:hover))) > .edit-handle,
  :global(*:focus-within:not(:has([data-node-id]:focus-within))) > .edit-handle,
  .edit-handle:focus,
  .edit-handle.labelled {
    opacity: 1;
    pointer-events: auto;
  }
  /* ⋯ on a phone's editing canvas: always shown (it is the item's only control there, Task 91). */
  .edit-handle.options {
    opacity: 1;
    pointer-events: auto;
  }
  /* Touch: always visible. */
  @media (hover: none) {
    .edit-handle {
      opacity: 1;
      pointer-events: auto;
    }
  }
  /* Out of the way while something is being dragged or resized. */
  :global(body.hops-dragging) .edit-handle,
  :global(body.hops-resizing) .edit-handle {
    /* beats the hover / focus-within reveal while the pointer is over an item mid-drag */
    opacity: 0 !important;
    pointer-events: none !important;
  }
</style>
