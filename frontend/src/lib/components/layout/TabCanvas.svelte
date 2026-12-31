<script lang="ts">
  import { setContext, untrack } from 'svelte';
  import type { FolderItem, TreeDashboard, TreeConfig, TreeItem, TreeTab } from '#lib/types/layout.ts';
  import { ROOT_COLUMNS, containerMetrics, phoneMetrics, planCanvas, rootBoxWidthPx } from '#lib/layout/geometry.ts';
  import { layoutDoc, layoutStale } from '#lib/stores/config.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { editMode } from '#lib/stores/editMode.ts';
  import { canvasStacked } from '#lib/editor/editorUi.ts';
  import {
    FOLDER_VIEW_CONTEXT, applyDragOut, applyFolderViews, folderViewFor, type FolderViewContext
  } from '#lib/stores/folderView.ts';
  import { dragOpenLayer, pruneOpen } from '#lib/stores/openInPlace.ts';
  import { drag } from '#lib/editor/drag/dragController.ts';
  import ContainerView from './ContainerView.svelte';
  import { SHAPE_MEASURE_CONTEXT, type ShapeMeasure } from '#lib/layout/shapeMeasure.ts';
  import { initialCanvasWidth, noteCanvasWidth } from '#lib/layout/canvasWidth.ts';
  import EmptyState from '../shared/EmptyState.svelte';
  import { isAuthenticated } from '#lib/stores/auth.ts';
  import { editTooNarrow } from '#lib/stores/phoneScreen.ts';

  interface Props {
    dashboard: TreeDashboard;
    tab: TreeTab;
    /** Edit mode: `dashboard` is the session draft; items are selectable and have a menu. */
    editing?: boolean;
  }
  let { dashboard, tab, editing = false }: Props = $props();

  /**
   * An empty tab's line (Task 5.A8c, U1): the "No … yet." look (EmptyState), saying where to start. A visitor (or the
   * admin in a window too narrow to edit, where there is no pencil) is only told the tab has no tiles yet.
   */
  const emptyText = $derived(
    editing
      ? 'No tiles yet. To add one, click Add tile in the toolbar at the bottom of the screen.'
      : $isAuthenticated && !$editTooNarrow
        ? 'No tiles yet. To add one, click the pencil in the top bar, then Add tile in the toolbar at the bottom of the screen.'
        : 'This tab has no tiles yet.'
  );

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
    const doc: Pick<TreeConfig, 'dashboards'> | null = editing ? { dashboards: [dashboard] } : $layoutDoc;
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

  // Folders opened or minimised in view mode this visit (folderView: never stored; dropped on entering edit
  // mode). Edit mode shows the saved layout.
  const viewStore = $derived(folderViewFor(dashboard.id));
  const remembered = $derived($editMode || editing ? {} : $viewStore);
  /**
   * Edit mode, while a drag holds closed folders open (Task 6, openInPlace's drag layer): each closed box on
   * the tab it opened is drawn open, and the dragged items leave the flow after a folder it opened inside a
   * folder (dragOut), so the opening can't push them along. Render-only, for the drag only: never saved.
   */
  const dragLayer = $derived(editing && $dragOpenLayer?.dashboardId === dashboard.id ? $dragOpenLayer : null);
  const drawnViews = $derived.by((): Record<string, boolean> => {
    const out: Record<string, boolean> = {};
    for (const id of dragLayer?.boxes ?? []) out[id] = true;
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
  const savedOpen = $derived.by(() => {
    const m = new Map<string, boolean>();
    const walk = (items: TreeItem[] | undefined) => {
      for (const n of Array.isArray(items) ? items : []) {
        if (n && (n as { kind?: unknown }).kind === 'folder') {
          m.set((n as FolderItem).id, (n as FolderItem).folder.open);
          walk((n as FolderItem).folder?.items);
        }
      }
    };
    walk(tab.items);
    return m;
  });
  setContext<FolderViewContext>(FOLDER_VIEW_CONTEXT, {
    get dashboardId() { return dashboard.id; },
    remembered: (id) => remembered[id],
    saved: (id) => savedOpen.get(id)
  });
  const plan = $derived(planCanvas(width));
  // The root's sizes: one source (geometry.containerMetrics), recomputed per width change only. On a phone
  // the tab is phoneColumns cells across (ruling 7; Task 7: phones keep sizes).
  const metrics = $derived(plan.kind === 'stacked' ? phoneMetrics(width) : containerMetrics(ROOT_COLUMNS, rootBoxWidthPx(plan)));
  // Editing on a phone (stacked plan, once measured): the toolbar says resizing needs more room.
  const stacked = $derived(width > 0 && plan.kind === 'stacked');
  $effect(() => {
    if (!editing) return;
    canvasStacked.set(stacked);
    return () => canvasStacked.set(false);
  });
</script>

<!-- On a phone (stacked) tile text follows the text-size buttons (TileContent reads --tile-text-scale), and every
     tile's and minimised folder's name takes up to two lines (TileContent reads data-stacked). -->
<div
  class="tab-canvas"
  class:editing
  bind:this={el}
  data-tab-id={tab.id}
  data-stacked={stacked ? '' : undefined}
  style:--tile-text-scale={stacked ? 'var(--text-size-scale, 1)' : undefined}
>
  {#if $layoutStale}
    <div role="status" class="refreshing">Refreshing layout…</div>
  {:else if width > 0}
    <ContainerView items={viewTab.items} {metrics} {plan} {dashboard} tab={viewTab} folderChain={[]} {editing} />
    {#if (tab.items ?? []).length === 0}
      <EmptyState icon="mdi:view-grid-plus-outline" text={emptyText} data-testid="empty-tab" />
    {/if}
  {/if}
</div>

<style>
  .tab-canvas {
    width: 100%;
  }
  /* On a panel: the dashboard's own layer is dark in light themes too, where these words can't be read. */
  .tab-canvas > :global(.empty-state) {
    background: var(--bg-secondary);
  }
.refreshing {
    padding: 1rem;
    border-radius: var(--radius-md);
    background: var(--bg-secondary);
    color: var(--text-secondary);
  }
</style>
