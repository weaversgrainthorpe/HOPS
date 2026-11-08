<script lang="ts">
  /**
   * Resize handles for one node in the editing renderer: the right edge, the bottom edge
   * and the bottom-right corner of its RENDERED box. Dragging one is a drag of the
   * drag engine (dragController.resizeSource): snapped to whole cells, pushes grid neighbours aside
   * as previewed, Escape cancels, each resize is one undo step. The parent renders these only where
   * resizing applies: open folders on a tab — never tiles, minimised folders, items inside a
   * folder or the phone (stacked) layout.
   * Keyboard: select the item and press Shift+Arrow keys (EditToolbar).
   */
  import type { ContainerMetrics } from '$lib/layout/geometry';
  import { resizeSource } from '$lib/editor/drag/dragController';
  import type { InnerResize, ResizeEdge } from '$lib/editor/resize';

  interface Props {
    id: string;
    name: string;
    /** The rendered metrics of the container the node sits in. */
    metrics: ContainerMetrics;
    /**
     * A folder open inside a folder (batch D3): the handles on its dashed outline set its maximum in its
     * own tiles (snapped to them, between its minimum and its parent's page). Same look, 24 px targets.
     */
    inner?: InnerResize;
  }
  let { id, name, metrics, inner }: Props = $props();

  const edges = $derived<{ edge: ResizeEdge; what: string }[]>(
    inner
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
  /** A folder inside a folder: its handles' plain names (batch D3 fix round 1, M5). */
  const innerLabel = (what: string) => `Resize folder ${name || 'Untitled'}: drag to set how many tiles ${what} it shows`;
  const innerTitle = (what: string, t: InnerResize) =>
    `${innerLabel(what)} (now ${t.start.cols} × ${t.start.rows}; more go to its next page) — or select it and press Shift+Arrow keys`;
  /**
   * A folder inside a folder's handle reaches 8 px outside its edge, where it can lie over a neighbour.
   * A plain click (or double-click) there is not the handle's (a drag's click is swallowed by the drag
   * engine): it passes through to whatever is drawn under it, as a click there would act — a neighbour
   * item is selected, a neighbour's pencil opens its editor, a double-click opens that neighbour's dialog,
   * and empty space of the folder around it is a click on that folder. Inside its edge a click stays the
   * handle's and changes nothing (Task 6, D3's parked polish; fix round 1, M3/M4).
   */
  function beneath(e: MouseEvent): Element | null {
    if (e.detail === 0 || typeof document === 'undefined' || typeof document.elementsFromPoint !== 'function') return null;
    const handle = e.currentTarget as HTMLElement;
    const own = handle.parentElement?.closest('[data-node-id]');
    if (!own) return null;
    // Its edge is its maximum's outline (edit mode draws that from its top-left), else its own box.
    const r = (handle.closest('[data-max-frame]') ?? own).getBoundingClientRect();
    const x = e.clientX, y = e.clientY;
    if (x >= r.left && x < r.right && y >= r.top && y < r.bottom) return null;
    return document.elementsFromPoint(x, y).find((el) => !own.contains(el) && el.closest('[data-node-id]')) ?? null;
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
    data-resize={h.edge}
    data-resize-inner={inner ? id : undefined}
    tabindex="-1"
    aria-label={inner ? innerLabel(h.what) : `Drag to change ${h.what} of ${name || 'Untitled'}`}
    title={inner ? innerTitle(h.what, inner) : `Drag to change ${h.what} — or select it and press Shift+Arrow keys`}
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
  /* A folder inside a folder (batch D3): its handles on its dashed outline, each a 24 px target, 8 px
     outside its edge and 16 px inside (into its padding), so they reach as little as they can over its
     neighbours' and its parent's own handles; the right one below its title bar. The grips look the same.
     A folder inside a folder is drawn above its parent's handles in edit mode (Folder.svelte .at-max), so
     where a deeper folder's handle meets its parent's, the deeper one wins; the parent's stays reachable
     along the rest of its edge and outside it. */
  .rh.inner.rh-right {
    top: calc(var(--nest-cell, 16px) * 0.75 + 4px);
    bottom: 16px;
    right: -9px;
    width: 24px;
  }
  .rh.inner.rh-right::before {
    left: 14px;
  }
  .rh.inner.rh-bottom {
    left: 16px;
    right: 16px;
    bottom: -9px;
    height: 24px;
  }
  .rh.inner.rh-bottom::before {
    top: 14px;
  }
  .rh.inner.rh-corner {
    right: -9px;
    bottom: -9px;
    width: 24px;
    height: 24px;
    z-index: 6;
  }
  .rh.inner.rh-corner::before {
    right: 6px;
    bottom: 6px;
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
