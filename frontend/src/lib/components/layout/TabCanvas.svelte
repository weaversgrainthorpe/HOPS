<script lang="ts" module>
  import { get } from 'svelte/store';
  import { editMode as editModeStore } from '$lib/stores/editMode';
  /**
   * Whether this edit session has already checked for folders this viewer draws differently from how they
   * start (VIEW_DIFFERS_NOTE): checked once, on entering edit mode; reset when edit mode ends.
   */
  let viewNoteChecked = false;
  editModeStore.subscribe((on) => {
    if (!on) viewNoteChecked = false;
  });
</script>

<script lang="ts">
  import { setContext, untrack } from 'svelte';
  import type { Container, FolderNode, LayoutDashboard, LayoutDoc, LayoutTab } from '$lib/types/layout';
  import { containerMetrics, phoneMetrics, planCanvas, rootBoxWidthPx } from '$lib/layout/geometry';
  import { layoutDoc, layoutStale } from '$lib/stores/config';
  import { toast } from '$lib/stores/toast';
  import { editMode } from '$lib/stores/editMode';
  import { canvasStacked } from '$lib/editor/editorUi';
  import {
    FOLDER_VIEW_CONTEXT, VIEW_DIFFERS_NOTE, applyDragOut, applyFolderViews, folderViewFor, tabViewsDiffer, type FolderViewContext
  } from '$lib/stores/folderView';
  import { dragOpenLayer, pruneOpen } from '$lib/stores/openInPlace';
  import { drag } from '$lib/editor/drag/dragController';
  import ContainerView from './ContainerView.svelte';
  import { SHAPE_MEASURE_CONTEXT, type ShapeMeasure } from '$lib/layout/shapeMeasure';
  import { initialCanvasWidth, noteCanvasWidth } from '$lib/layout/canvasWidth';

  interface Props {
    dashboard: LayoutDashboard;
    tab: LayoutTab;
    /** Edit mode: `dashboard` is the session draft; items are selectable and have a menu. */
    editing?: boolean;
  }
  let { dashboard, tab, editing = false }: Props = $props();

  let el = $state<HTMLElement | null>(null);
  // Edit mode on or off mounts a new canvas: it starts at the last drawn width so it draws its items
  // at once and the page never shrinks under the scroll (canvasWidth.ts says why).
  let width = $state(initialCanvasWidth());

  // One ResizeObserver per canvas; geometry is derived once per width change. The same observer
  // measures every folder shape on the canvas (FolderShape draws at its real size, Tenet 4).
  let ro: ResizeObserver | null = null;
  const shapeSizes = new Map<Element, (w: number, h: number) => void>();
  const num = (n: unknown) => (typeof n === 'number' && Number.isFinite(n) ? n : 0);
  $effect(() => {
    if (!el) return;
    const canvas = el;
    const obs = new ResizeObserver((entries) => {
      for (const e of entries) {
        if (e.target === canvas) {
          const w = e.contentRect.width;
          if (typeof w === 'number' && Number.isFinite(w)) {
            width = w;
            noteCanvasWidth(w);
          }
        } else {
          shapeSizes.get(e.target)?.(num(e.contentRect.width), num(e.contentRect.height));
        }
      }
    });
    ro = obs;
    obs.observe(canvas);
    for (const t of shapeSizes.keys()) obs.observe(t);
    return () => {
      obs.disconnect();
      ro = null;
    };
  });
  setContext<ShapeMeasure>(SHAPE_MEASURE_CONTEXT, {
    observe(target, onSize) {
      shapeSizes.set(target, onSize);
      ro?.observe(target);
      return () => {
        shapeSizes.delete(target);
        ro?.unobserve(target);
      };
    }
  });

  // A config reload (or, in edit mode, an undo or delete in the draft) may remove, move or empty a
  // folder open in place inside another: it closes (its parent draws it as its tile again), and says so.
  $effect(() => {
    const doc: LayoutDoc | null = editing ? { schemaVersion: 3, dashboards: [dashboard] } : $layoutDoc;
    const t = tab;
    // A transient reload gap (no layout held) must not close anything or toast.
    if (!doc) return;
    untrack(() => {
      const closed = pruneOpen(dashboard.id, t, dashboard);
      if (closed.length > 0) {
        toast.info(
          editing
            ? 'A folder you had open is no longer there, so it has been closed'
            : 'A folder you had open was changed elsewhere and has been closed'
        );
      }
    });
  });

  // This viewer's remembered folder views (per browser). Edit mode shows the saved layout.
  const viewStore = $derived(folderViewFor(dashboard.id));
  // Entering edit mode: folders this viewer opened or minimised go back to how they start for everyone. If any
  // on this tab do, say so once per edit session (owner ruling 2026-11-19: keep the rule, never a surprise).
  $effect(() => {
    if (!editing) return;
    const t = tab;
    const id = dashboard.id;
    untrack(() => {
      if (viewNoteChecked) return;
      viewNoteChecked = true;
      if (tabViewsDiffer(t, get(folderViewFor(id)))) toast.info(VIEW_DIFFERS_NOTE);
    });
  });
  const remembered = $derived($editMode || editing ? {} : $viewStore);
  /**
   * Edit mode, while a drag holds closed folders open (Task 6, openInPlace's drag layer): each closed box on
   * the tab it opened is drawn open, and the dragged items leave the flow after a folder it opened inside a
   * folder (dragOut), so the opening can't push them along. Render-only, for the drag only: never saved.
   */
  const dragLayer = $derived(editing && $dragOpenLayer?.dashboardId === dashboard.id ? $dragOpenLayer : null);
  const drawnViews = $derived.by((): Record<string, 'expanded'> => {
    const out: Record<string, 'expanded'> = {};
    for (const id of dragLayer?.boxes ?? []) out[id] = 'expanded';
    return out;
  });
  // A string, so the tab is not re-derived on every frame of the drag (Tenet 4): only when the ids change.
  const dragOutKey = $derived(dragLayer && $drag && !$drag.copy ? $drag.ids.join('\u0000') : '');
  // The tab as this viewer sees it; every size below derives from it (one geometry source).
  const viewTab = $derived(
    applyDragOut(
      applyFolderViews(dashboard, tab, editing ? drawnViews : remembered),
      dragLayer?.inner ?? {},
      dragOutKey ? dragOutKey.split('\u0000') : []
    )
  );
  const savedDisplay = $derived.by(() => {
    const m = new Map<string, FolderNode['display']>();
    const walk = (c: Container | undefined) => {
      for (const n of Array.isArray(c?.children) ? c!.children : []) {
        if (n && (n as { kind?: unknown }).kind === 'folder') {
          m.set((n as FolderNode).id, (n as FolderNode).display);
          walk((n as FolderNode).content);
        }
      }
    };
    walk(tab.root);
    return m;
  });
  setContext<FolderViewContext>(FOLDER_VIEW_CONTEXT, {
    get dashboardId() { return dashboard.id; },
    remembered: (id) => remembered[id],
    saved: (id) => savedDisplay.get(id)
  });
  const plan = $derived(planCanvas(width, viewTab));
  // The root's sizes: one source (geometry.containerMetrics), recomputed per width change only. On a phone
  // the tab is phoneColumns cells across (ruling 7; Task 7: phones keep sizes).
  const metrics = $derived(plan.kind === 'stacked' ? phoneMetrics(width) : containerMetrics(viewTab.root, rootBoxWidthPx(plan, viewTab)));
  // Editing on a phone (stacked plan, once measured): the toolbar says resizing needs more room.
  const stacked = $derived(width > 0 && plan.kind === 'stacked');
  $effect(() => {
    if (!editing) return;
    canvasStacked.set(stacked);
    return () => canvasStacked.set(false);
  });
</script>

<!-- On a phone (stacked) tile text follows the text-size buttons (TileContent reads --tile-text-scale). -->
<div
  class="tab-canvas"
  class:editing
  bind:this={el}
  data-tab-id={tab.id}
  style:--tile-text-scale={stacked ? 'var(--text-size-scale, 1)' : undefined}
>
  {#if $layoutStale}
    <div role="status" class="refreshing">Refreshing layout…</div>
  {:else if width > 0}
    <ContainerView container={viewTab.root} {metrics} {plan} {dashboard} tab={viewTab} folderChain={[]} {editing} />
  {/if}
</div>

<style>
  .tab-canvas {
    width: 100%;
  }
.refreshing {
    padding: 1rem;
    color: var(--text-secondary);
  }
</style>
