<script lang="ts">
  import type { Container, FolderNode, LayoutDashboard, LayoutNode, LayoutTab } from '$lib/types/layout';
  import type { CanvasPlan, ContainerMetrics } from '$lib/layout/geometry';
  import { clampPlacement, gridTrackStyle, hasPosition, isPlaced, isRenderable, placeholderKey, readingOrder, nodeFit, spanFit, screenGrowth } from '$lib/layout/geometry';
  import { folderNavFor } from '$lib/stores/folderView';
  import { openInPlaceFor } from '$lib/stores/openInPlace';
  import { openGrowthRows } from '$lib/layout/inPlace';
  import { noteStripsFor } from '$lib/stores/noteStrips';
  import type { Placement } from '$lib/types/layout';
  import Entry from '../Entry.svelte';
  import Folder from './Folder.svelte';
  import NodePlaceholder from './NodePlaceholder.svelte';
  import { pointToCell } from '$lib/layout/geometry';
  import { selectedNodes, toggleNode } from '$lib/stores/nodeSelection';
  import { openDialog, openMenu, menuPointFor, ownsTarget } from '$lib/editor/editorUi';
  import type { ContainerRef } from '$lib/editor/treeOps';
  import { drag, dragSource, pressMenu } from '$lib/editor/drag/dragController';
  import { displaySize } from '$lib/editor/editorActions';
  import { dropContainer } from '$lib/editor/drag/hitTest';
  import EditHandle from '../editor/EditHandle.svelte';
  import type { Slot } from '$lib/layout/inPlace';

  interface Props {
    container: Container;
    /** Every size in this container comes from these (geometry.containerMetrics). */
    metrics: ContainerMetrics;
    plan: CanvasPlan;
    dashboard: LayoutDashboard;
    tab: LayoutTab;
    /** Outermost-first chain of the folders enclosing this container. */
    folderChain: FolderNode[];
    /** Edit mode: select (click / Ctrl-click), edit (double-click), item and container menus. */
    editing?: boolean;
    /**
     * A folder's page on a tab: each item's square in the folder's cells (metrics.columns wide), in
     * the container's order, from the in-place engine (inPlace.pageFolder). Absent on a tab and a phone.
     */
    slots?: Slot[];
  }
  let { container, metrics, plan, dashboard, tab, folderChain, editing = false, slots }: Props = $props();

  const parent = $derived(folderChain[folderChain.length - 1]);
  const parentId = $derived(parent ? parent.id : tab.id);

  // ---- editing: selection uses the RENDERED boxes; every edit goes through the editor (draft).
  const ref = $derived<ContainerRef>(parent ? { tabId: tab.id, folderId: parent.id } : { tabId: tab.id });
  function onNodeClick(e: MouseEvent, id: string) {
    // The edit handle's own click edits; it must reach the handle (and not select).
    if (e.target instanceof Element && e.target.closest('[data-edit-handle]')) return;
    // Capture phase: the tile never sees the click, so it does not open its link while editing.
    e.preventDefault();
    e.stopPropagation();
    toggleNode(id, e.ctrlKey || e.metaKey);
  }
  function onNodeMenu(e: MouseEvent, id: string) {
    e.preventDefault();
    e.stopPropagation();
    const pt = menuPointFor(e, e.currentTarget as Element);
    openMenu({ ...pt, target: { kind: 'node', id } });
  }
  function containerMenuAt(el: HTMLElement, x: number, y: number, fromPointer: boolean) {
    let cell: { x: number; y: number } | undefined;
    if (fromPointer && effective === 'grid') {
      const r = el.getBoundingClientRect();
      cell = pointToCell(metrics, x - r.left, y - r.top);
    }
    openMenu({ x, y, target: { kind: 'container', ref, ...(cell ? { cell } : {}) } });
  }
  /** Touch long-press on this container's own empty space (not an item in it) opens its menu. */
  function emptyPress(el: HTMLElement | null) {
    return (x: number, y: number, t: EventTarget | null) => {
      if (editing && el && ownsTarget(el, t)) containerMenuAt(el, x, y, true);
    };
  }
  const nodeMenu = (id: string) => (x: number, y: number) => openMenu({ x, y, target: { kind: 'node', id } });
  const dragging = $derived(new Set(editing ? ($drag?.ids ?? []) : []));
  let gridEl = $state<HTMLElement | null>(null);
  let flowEl = $state<HTMLElement | null>(null);
  function onContainerMenu(e: MouseEvent) {
    e.preventDefault();
    e.stopPropagation();
    const el = e.currentTarget as HTMLElement;
    const pt = menuPointFor(e, el);
    containerMenuAt(el, pt.x, pt.y, !!(e.clientX || e.clientY));
  }

  const columns = $derived(metrics.columns);
  const kids = $derived(Array.isArray(container?.children) ? container.children : []);
  // A folder's content is an ordered list; a tab's children are drawn in reading order,
  // followed by unplaceable ones (readingOrder never throws).
  const isFolder = $derived(!!parent);
  const ordered = $derived((isFolder ? kids : readingOrder(kids)) as unknown[]);

  // A folder's page flows in order everywhere, on a phone too (the same component); a tab is its
  // grid, or stacked on a phone.
  const effective = $derived<'grid' | 'flow' | 'stacked'>(
    metrics.flow ? 'flow' : plan.kind === 'stacked' ? 'stacked' : 'grid'
  );

  const px = (v: number) => `${Math.round(v * 100) / 100}px`;
  // Column tracks round DOWN so N tracks never overflow the container by a rounding hair.
  const trackPx = (v: number) => `${Math.floor(v * 100) / 100}px`;

  // One page of a folder (Folder.svelte pages it, so only that page is here): each item at its slot,
  // its own size or the folder's one size in the tab's cells (the same box as a tab tile of that size
  // at this width), placed explicitly on tracks of `unit` cells: the largest number of cells every
  // slot's place and side is a multiple of. A one-size folder's unit is its item span, so it draws
  // 3.1's tracks (one an item, perRow a row) exactly.
  const placed = $derived(metrics.flow && !metrics.flow.phone && slots ? slots : null);
  const gcd = (a: number, b: number): number => (b === 0 ? a : gcd(b, a % b));
  const unit = $derived(placed ? placed.reduce((g, s) => [s.x, s.y, s.w, s.h].reduce(gcd, g), 0) || 1 : 1);
  const flowItemPx = $derived(placed ? unit * metrics.unitPx : metrics.flow ? metrics.flow.span * metrics.unitPx : 0);
  const flowTracks = $derived(placed ? Math.max(1, Math.floor(metrics.columns / unit)) : (metrics.flow?.perRow ?? 1));
  /** A page item's grid area: its slot on the unit tracks. */
  function slotStyle(i: number): string {
    const s = placed?.[i];
    if (!s) return '';
    return `grid-column: ${s.x / unit + 1} / span ${s.w / unit}; grid-row: ${s.y / unit + 1} / span ${s.h / unit};`;
  }
  // On a phone the items are the phone tab's tiles: its column width, its gap, unfitted (their size's
  // own height), exactly as .container-stacked draws them.
  const flowStyle = $derived(
    metrics.flow?.phone
      ? `display:grid;grid-template-columns:repeat(${metrics.flow.perRow}, ${trackPx(metrics.flow.phone.colPx)});` +
          `gap:${px(metrics.flow.phone.gapPx)};`
      : metrics.flow
        ? `display:grid;grid-template-columns:repeat(${flowTracks}, ${trackPx(flowItemPx)});` +
            `grid-auto-rows:${px(flowItemPx)};`
        : ''
  );
  // A tab's grid: each pair of its 48 columns (and rows) draws exactly 3.1's 24-column track
  // (gridTrackStyle), so a converted layout draws pixel-identically.
  const gridStyle = $derived(`display:grid;${gridTrackStyle(columns, metrics.unitPx, metrics.rowPx)}`);

  // rule 3: render-only growth on a tab grid. View mode draws it; edit mode draws the SAVED
  // boxes (drag/drop geometry stays exact) and a folder that would grow says so in place (option A).
  // A box with a folder open inside it, on the page showing, draws taller for it (inPlace.openGrowthRows),
  // read here from the same memory the box reads (its page, openInPlace), in the same render.
  const nav = $derived(folderNavFor(dashboard.id));
  const openMap = $derived(openInPlaceFor(dashboard.id));
  // A box's notes strip as drawn (measured by the box), when taller than its estimate.
  const strips = $derived(noteStripsFor(dashboard.id));
  const openGrowth = $derived((f: FolderNode, p: Placement) =>
    openGrowthRows(f, p, metrics, (x) => $openMap[x.id] ?? null, $nav.page[f.id] ?? 0, $strips[f.id] ?? 0)
  );
  /** A folder open in place inside this folder, on a phone: it takes a full row (Folder draws it so). */
  const openHere = $derived(isFolder ? ($openMap[parentId] ?? null) : null);
  const growth = $derived(!isFolder && effective === 'grid' ? screenGrowth(ordered, metrics, editing ? undefined : openGrowth) : new Map());
  const drawGrowth = $derived(!editing);
  /** The placement drawn on this screen: the stored one, or the grown one in view mode. */
  function drawnPlacement(n: LayoutNode): Placement {
    const g = drawGrowth ? growth.get(n.id) : undefined;
    return g ? g.placement : (n.placement as Placement);
  }
  function grownNode(n: LayoutNode): FolderNode {
    const g = drawGrowth ? growth.get(n.id) : undefined;
    return (g ? { ...n, placement: g.placement } : n) as FolderNode;
  }
  function cellStyle(n: LayoutNode): string {
    const p = clampPlacement(drawnPlacement(n), columns);
    return `grid-column: ${p.x + 1} / span ${p.w}; grid-row: ${p.y + 1} / span ${p.h};` +
      (p.z !== undefined ? ` z-index: ${p.z};` : '');
  }

  /** How a tile fits its box: the box is the tile's cell span, in px. `i`: its place on a folder's page. */
  function fitOf(n: LayoutNode, i: number): 'fill' | 'compact' | undefined {
    if (metrics.flow?.phone) return undefined; // a phone tab tile: unfitted, as on the phone's tab
    if (placed?.[i]) return spanFit(placed[i].w, metrics.unitPx); // its size there: its own, or the folder's one size
    if (metrics.flow) return spanFit(metrics.flow.span, metrics.unitPx); // the folder's contents size
    if (effective === 'stacked') return undefined; // phone stacking keeps the v2 tile sizes
    return nodeFit(n.placement as Placement, metrics); // Small (2 x 2) is always compact
  }
  /**
   * The tile as it is drawn here: on a tab at its own size; inside a folder at the folder's
   * contents size. Its stored size is never changed by this.
   */
  function shownEntry(n: LayoutNode): LayoutNode {
    const size = displaySize(n, isFolder ? parent : undefined);
    return n.kind === 'tile' && n.size !== size ? ({ ...n, size } as LayoutNode) : n;
  }
  /** Can this child be drawn here? On a tab it needs a placement; in a folder it has none. */
  const drawable = (n: unknown): n is LayoutNode => (isFolder ? isRenderable(n) : isPlaced(n));

  // Placeholders (unrenderable nodes, m3): one that has a position keeps it, drawn
  // above its siblings so a tile can never hide it; the rest stack after every
  // positioned item, in array order.
  const unplaced = $derived(isFolder ? [] : kids.filter((k) => !isPlaced(k) && !hasPosition(k)));
  const topZ = $derived(
    kids.reduce((m: number, k) => {
      if (!isPlaced(k)) return m;
      const z = clampPlacement(k.placement, columns).z;
      return z !== undefined && z > m ? z : m;
    }, 0) + 1
  );
  /** A placement with numeric x/y (w/h default to 1 via clampPlacement). */
  function rawPlacement(n: unknown): Placement {
    return (n as { placement: Placement }).placement;
  }
  /** `i`: its place in `ordered`, the list the growth was worked out from. */
  function placeholderStyle(n: unknown, i: number): string {
    const g = drawGrowth ? growth.get(placeholderKey(i)) : undefined;
    const p = clampPlacement(g ? g.placement : rawPlacement(n), columns);
    return `grid-column: ${p.x + 1} / span ${p.w}; grid-row: ${p.y + 1} / span ${p.h}; z-index: ${topZ};`;
  }
  function nodeId(n: unknown): string {
    const id = (n as { id?: unknown } | null)?.id;
    return typeof id === 'string' && id ? id : '(no id)';
  }
</script>

{#snippet nodes(list: unknown[], styleOf: (n: LayoutNode, i: number) => string, folderStyle: (n: LayoutNode, i: number) => string, inPlace: boolean)}
  {#each list as node, i (nodeId(node) + ':' + i)}
    {#if drawable(node)}
      {#if node.kind === 'tile'}
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div
          class="cell"
          class:selected={editing && $selectedNodes.has(node.id)}
          class:editable={editing}
          class:dragging={dragging.has(node.id)}
          data-node-id={node.id}
          style={styleOf(node, i)}
          onclickcapture={editing ? (e) => onNodeClick(e, node.id) : undefined}
          ondblclick={editing
            ? (e) => {
                e.stopPropagation();
                openDialog({ kind: 'tile', id: node.id });
              }
            : undefined}
          oncontextmenu={editing ? (e) => onNodeMenu(e, node.id) : undefined}
          use:dragSource={{ id: node.id, enabled: editing, onMenu: nodeMenu(node.id) }}
        >
          <Entry
            entry={shownEntry(node) as typeof node}
            fit={fitOf(node, i)}
            editorSelected={editing ? $selectedNodes.has(node.id) : undefined}
          />
          {#if editing}
            <EditHandle name={node.name} onEdit={() => openDialog({ kind: 'tile', id: node.id })} />
          {/if}
        </div>
      {:else}
        <!-- A sub-folder on a folder's page is an item: its minimised tile, or open in place, its block
             from the engine's slot. -->
        <Folder
          folder={grownNode(node)}
          screenExtraRows={growth.get(node.id)?.extra ?? 0}
          openExtraRows={growth.get(node.id)?.openExtra ?? 0}
          block={placed?.[i]?.open}
          style={folderStyle(node, i)}
          {plan}
          {dashboard}
          {tab}
          {folderChain}
          parent={metrics}
          item={isFolder}
          {editing}
        />
      {/if}
    {:else if !inPlace}
      <!-- On a folder's page it keeps its own slot (styleOf by place); stacked, it flows. -->
      <NodePlaceholder id={nodeId(node)} reason="missing or invalid placement/content" style={styleOf(node as LayoutNode, i)} />
    {:else if hasPosition(node)}
      <NodePlaceholder id={nodeId(node)} reason="missing or invalid placement/content" style={placeholderStyle(node, i)} />
    {/if}
  {/each}
{/snippet}

{#snippet stackedPlaceholders()}
  {#if unplaced.length > 0}
    <div class="placeholder-stack">
      {#each unplaced as node, i (nodeId(node) + ':' + i)}
        <NodePlaceholder id={nodeId(node)} reason="missing or invalid placement/content" />
      {/each}
    </div>
  {/if}
{/snippet}

{#if effective === 'grid'}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="container-grid"
    style={gridStyle}
    data-container-id={parentId}
    oncontextmenu={editing ? onContainerMenu : undefined}
    use:pressMenu={{ enabled: editing, onMenu: emptyPress(gridEl) }}
    use:dropContainer={{ ref, metrics, layout: 'grid' }}
    bind:this={gridEl}
  >
    {@render nodes(ordered, cellStyle, cellStyle, true)}
  </div>
  {@render stackedPlaceholders()}
{:else if effective === 'flow'}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="container-flow"
    class:phone={!!metrics.flow?.phone}
    style={flowStyle}
    data-container-id={parentId}
    oncontextmenu={editing ? onContainerMenu : undefined}
    use:pressMenu={{ enabled: editing, onMenu: emptyPress(flowEl) }}
    use:dropContainer={{ ref, metrics, layout: 'flow' }}
    bind:this={flowEl}
  >
    {@render nodes(ordered, (_n, i) => slotStyle(i), (n, i) => (placed ? slotStyle(i) : n.id === openHere ? 'grid-column: 1 / -1;' : ''), false)}
  </div>
{:else}
  <!-- Phone stacking: reading order, tiles wrap at today's phone sizes, expanded folders full width. -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="container-stacked"
    data-container-id={parentId}
    oncontextmenu={editing ? onContainerMenu : undefined}
    use:dropContainer={{ ref, metrics, layout: 'stacked' }}
  >
    {@render nodes(
      ordered,
      () => '',
      (n) => (n.kind === 'folder' && n.display === 'collapsed' ? '' : 'grid-column: 1 / -1;'),
      false
    )}
  </div>
{/if}

<style>
  .container-grid {
    width: 100%;
  }
  .container-flow {
    width: 100%;
  }
  .cell {
    min-width: 0;
    min-height: 0;
  }
  /* Edit-mode selection: an outline on the rendered box (a collapsed folder = its one Medium tile). */
  .cell.selected {
    outline: 3px solid var(--accent);
    outline-offset: 2px;
    border-radius: 0.75rem;
  }
  /* Edit mode: items are dragged, so no text selection or touch callout on them. */
  .cell.editable {
    /* The edit handle sits inside the corner (free cells are already absolutely positioned). The item
       is its own stacking context, so its handle paints above everything in it and stacks with it: an
       item above this one (a higher z) covers the handle exactly as it covers the item, never less. */
    position: relative;
    isolation: isolate;
    user-select: none;
    -webkit-user-select: none;
    -webkit-touch-callout: none;
  }
  /* The originals stay in place, dimmed, while they are dragged. */
  .cell.dragging {
    opacity: 0.4;
  }
  .placeholder-stack {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }
  .container-stacked {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(135px, 1fr));
    gap: 0.875rem;
    width: 100%;
  }
  .container-stacked :global(.folder-slot.collapsed),
  .container-flow.phone :global(.folder-slot.collapsed) {
    min-height: 7rem;
  }
  @media (max-width: 768px) {
    .container-stacked {
      grid-template-columns: repeat(auto-fill, minmax(120px, 1fr));
      gap: 0.75rem;
    }
  }
  @media (max-width: 480px) {
    .container-stacked {
      grid-template-columns: repeat(auto-fill, minmax(100px, 1fr));
    }
  }
</style>
