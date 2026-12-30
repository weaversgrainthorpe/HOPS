<script lang="ts">
  /**
   * Resize handles for one node in the editing renderer: the right edge, the bottom edge
   * and the bottom-right corner of its RENDERED box. Dragging one is a drag of the
   * drag engine (dragController.resizeSource): snapped to whole cells, pushes grid neighbours aside
   * as previewed, Escape cancels, each resize is one undo step. The parent renders these only where
   * resizing applies: a folder open on a tab, a folder open inside a folder (`inner`) and a note on a tab
   * (`widthOnly`); never tiles, minimised folders or the phone (stacked) layout.
   * Keyboard: select the item and press Shift+Arrow keys (EditToolbar).
   */
  import type { ContainerMetrics } from '#lib/layout/geometry.ts';
  import { resizeSource } from '#lib/editor/drag/dragController.ts';
  import type { InnerResize, ResizeEdge } from '#lib/editor/resize.ts';
  import { named } from '#lib/utils/untitled.ts';

  interface Props {
    id: string;
    name: string;
    /** The rendered metrics of the container the node sits in. */
    metrics: ContainerMetrics;
    /**
     * A folder open inside a folder: the handles on its dashed outline set its maximum in its
     * own tiles (snapped to them, between its minimum and its parent's page). Same look, 24 px targets.
     */
    inner?: InnerResize;
    /**
     * A note on a tab (Task 108): only the right edge's handle, to make it wider or narrower; its height
     * follows its text. The same grip as a folder's, kept clear of the note's edit handle.
     */
    widthOnly?: boolean;
  }
  let { id, name, metrics, inner, widthOnly = false }: Props = $props();

  const edges = $derived<{ edge: ResizeEdge; what: string }[]>(
    widthOnly
      ? [{ edge: 'right', what: 'width' }]
      : inner
      ? [
          { edge: 'right', what: 'across' },
          { edge: 'bottom', what: 'down' },
          { edge: 'corner', what: 'across and down' }
        ]
      : [
          { edge: 'right', what: 'width' },
          { edge: 'bottom', what: 'height' },
          { edge: 'corner', what: 'width and height' }
        ]
  );
  /** A folder inside a folder: its handles' plain names. */
  const innerLabel = (what: string) => `Resize folder ${named(name)}: drag to set how many tiles ${what} it shows`;
  const innerTitle = (what: string, t: InnerResize) =>
    `${innerLabel(what)} (now ${t.start.cols} × ${t.start.rows}; more go to its next page) — or select it and press Shift+Arrow keys`;
  /**
   * A folder inside a folder's handles lie inside its own drawn edge (R3'), where they can cover the edge of
   * one of its own tiles. A plain click (or double-click) on a handle is not the handle's when an item is
   * drawn under it: it passes through to that item, as a click there would act (select it; its pencil opens
   * its editor; a double-click its dialog). Over the folder's own padding a click stays the handle's and
   * changes nothing. A press that moves is a resize (the drag engine swallows its click).
   */
  function beneath(e: MouseEvent): Element | null {
    if (e.detail === 0 || typeof document === 'undefined' || typeof document.elementsFromPoint !== 'function') return null;
    const handle = e.currentTarget as HTMLElement;
    const own = handle.parentElement?.closest('[data-node-id]');
    if (!own) return null;
    const under = document.elementsFromPoint(e.clientX, e.clientY).find((el) => !handle.contains(el));
    const item = under?.closest('[data-node-id]');
    return under && item && item !== own ? under : null;
  }
  function passThrough(e: MouseEvent) {
    e.stopPropagation();
    beneath(e)?.dispatchEvent(
      new MouseEvent(e.type, {
        bubbles: true, cancelable: true, composed: true, detail: e.detail, clientX: e.clientX, clientY: e.clientY,
        ctrlKey: e.ctrlKey, metaKey: e.metaKey, shiftKey: e.shiftKey, altKey: e.altKey, button: 0
      })
    );
  }
  // Always drawn in edit mode (not only on hover): a grip on the right edge, one on the bottom edge
  // and the corner, each a >= 12 px hit area kept clear of the title bar, edit handle and page bar.
</script>

{#each edges as h (h.edge)}
  <button
    type="button"
    class="rh rh-{h.edge}"
    class:inner={!!inner}
    class:note={widthOnly}
    data-resize={h.edge}
    data-resize-inner={inner ? id : undefined}
    tabindex="-1"
    aria-label={inner ? innerLabel(h.what) : `Drag to change ${h.what} of ${named(name)}`}
    title={inner
      ? innerTitle(h.what, inner)
      : widthOnly
        ? 'Drag to make it wider or narrower (its height follows its text) — or select it and press Shift+Left or Shift+Right'
        : `Drag to change ${h.what} — or select it and press Shift+Arrow keys`}
    use:resizeSource={{ id, edge: h.edge, metrics, enabled: true, ...(inner ? { inner } : {}) }}
    ondblclick={inner ? passThrough : (e) => e.stopPropagation()}
    onclick={inner ? passThrough : undefined}
  ></button>
{/each}

<style>
  /* Hit areas straddle the box's edge: 3 px outside, 9 px inside (the folder's 8 px padding + 1 px
     border; the offsets of -4 px count from inside that border), so they never cover its items,
     page bar, title bar or edit handle. */
  .rh {
    position: absolute;
    z-index: 5;
    padding: 0;
    margin: 0;
    border: none;
    background: transparent;
    touch-action: none;
  }
  /* The visible grip: accent with a page-coloured ring, so it reads (>= 3:1) on the folder and the page. */
  .rh::before {
    content: '';
    position: absolute;
    border-radius: 2px;
    background: var(--accent-solid);
    box-shadow: 0 0 0 1px var(--bg-primary);
    opacity: 0.9;
  }
  .rh-right {
    top: 64px; /* below the title bar (and a tab shape's tab) and the edit handle */
    bottom: 44px; /* above the page bar (32 px) and the bottom padding */
    right: -4px;
    width: 12px;
    cursor: ew-resize;
  }
  .rh-right::before {
    left: 4px;
    top: 50%;
    width: 4px;
    height: 28px;
    max-height: 100%;
    transform: translateY(-50%);
  }
  .rh-bottom {
    left: 20px;
    right: 20px;
    bottom: -4px;
    height: 12px;
    cursor: ns-resize;
  }
  .rh-bottom::before {
    top: 4px;
    left: 50%;
    width: 28px;
    height: 4px;
    transform: translateX(-50%);
  }
  .rh-corner {
    right: -4px;
    bottom: -4px;
    width: 12px;
    height: 12px;
    cursor: nwse-resize;
  }
  .rh-corner::before {
    right: 2px;
    bottom: 2px;
    width: 10px;
    height: 10px;
    border-radius: 0 0 3px 0;
    background: transparent;
    border-right: 4px solid var(--accent-solid);
    border-bottom: 4px solid var(--accent-solid);
    box-sizing: border-box;
    box-shadow: none;
    filter: drop-shadow(0 0 1px var(--bg-primary));
  }
  .rh:hover::before,
  .rh:focus-visible::before,
  :global(.selected) > .rh::before {
    opacity: 1;
  }
  /* A folder inside a folder (R3'): its handles on its own dashed edge, each a 24 px target wholly inside
     its drawn area (never over another item, never cut off by the folder around it); the right one below
     its title bar. The grips look the same. A deeper folder is drawn above its parent's handles in edit mode
     (Folder.svelte .at-max), so where its handle meets its parent's, the deeper one wins. */
  /* A handle can lie over part of one of its own tiles (pencil included): a plain click on it is passed through
     to what is drawn under it (beneath(), above), so the tile is selected or its pencil opens its editor.
     The pencil's own z-index does not decide this: they are in different stacking contexts. */
  .rh.inner {
    z-index: 3;
  }
  .rh.inner.rh-right {
    top: calc(var(--nest-cell, 16px) * 0.75 + 4px);
    bottom: 16px;
    right: -1px;
    width: 24px;
  }
  .rh.inner.rh-right::before {
    left: 14px;
  }
  .rh.inner.rh-bottom {
    left: 16px;
    right: 16px;
    bottom: -1px;
    height: 24px;
  }
  .rh.inner.rh-bottom::before {
    top: 14px;
  }
  .rh.inner.rh-corner {
    right: -1px;
    bottom: -1px;
    width: 24px;
    height: 24px;
    z-index: 3;
  }
  .rh.inner.rh-corner::before {
    right: 6px;
    bottom: 6px;
  }
  /* A note's width handle (Task 108): the folder's right grip, below the note's edit handle (its top-right
     corner, --eh-size) so a short wide note keeps both. */
  .rh.note.rh-right {
    top: calc(var(--eh-offset, 0.25rem) + var(--eh-size, 1.75rem) + 2px);
    bottom: 2px;
  }
  .rh.note.rh-right::before {
    height: min(28px, 100%);
  }
  .rh-right:hover::before {
    width: 6px;
    left: 3px;
  }
  .rh-bottom:hover::before {
    height: 6px;
    top: 3px;
  }
</style>
