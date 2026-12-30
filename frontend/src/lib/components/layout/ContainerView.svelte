<script lang="ts">
  import type { FolderItem, TreeDashboard, TreeItem, TreeTab } from '#lib/types/layout.ts';
  import type { CanvasPlan, ContainerMetrics } from '#lib/layout/geometry.ts';
  import { boxOf as boxOnTab, clampPlacement, gridTrackStyle, hasPosition, isPlaced, isRenderable, isWideNote, readingOrder, nodeFit, spanFit } from '#lib/layout/geometry.ts';
  import { noteFitRows } from '#lib/layout/noteFit.ts';
  import { textSize, textSizeConfigs } from '#lib/stores/textSize.ts';
  import ResizeHandles from '../editor/ResizeHandles.svelte';
  import type { PlacedItem, GridBox } from '#lib/types/layout.ts';
  import Entry from '../Entry.svelte';
  import Folder from './Folder.svelte';
  import NodePlaceholder from './NodePlaceholder.svelte';
  import { pointToCell } from '#lib/layout/geometry.ts';
  import { coveredNodes, selectedNodes, toggleNode } from '#lib/stores/nodeSelection.ts';
  import { cutIds } from '#lib/stores/nodeClipboard.ts';
  import { openDialog, openMenu, menuPointFor, ownsTarget } from '#lib/editor/editorUi.ts';
  import type { ContainerRef } from '#lib/editor/treeOps.ts';
  import { drag, dragSource, pressMenu } from '#lib/editor/drag/dragController.ts';
  import { displaySize } from '#lib/editor/editorActions.ts';
  import { dropContainer } from '#lib/editor/drag/hitTest.ts';
  import EditHandle from '../editor/EditHandle.svelte';
  import TickBox from '../editor/TickBox.svelte';
  import { phoneTabFlow, type Slot } from '#lib/layout/inPlace.ts';

  interface Props {
    /** The tiles and folders drawn here, in order: a tab's items, or the folder page's. */
    items: TreeItem[];
    /** Every size in this container comes from these (geometry.containerMetrics). */
    metrics: ContainerMetrics;
    plan: CanvasPlan;
    dashboard: TreeDashboard;
    tab: TreeTab;
    /** Outermost-first chain of the folders enclosing this container. */
    folderChain: FolderItem[];
    /** Edit mode: select (click / Ctrl-click), edit (double-click), item and container menus. */
    editing?: boolean;
    /**
     * A folder's page on a tab: each item's square in the folder's cells (metrics.columns wide), in
     * the container's order, from the in-place engine (inPlace.pagedFolder). Absent on a tab.
     */
    slots?: Slot[];
  }
  let { items, metrics, plan, dashboard, tab, folderChain, editing = false, slots }: Props = $props();

  const parent = $derived(folderChain[folderChain.length - 1]);
  const parentId = $derived(parent ? parent.id : tab.id);

  // ---- editing: selection uses the RENDERED boxes; every edit goes through the editor (draft).
  const ref = $derived<ContainerRef>(parent ? { tabId: tab.id, folderId: parent.id } : { tabId: tab.id });
  function onNodeClick(e: MouseEvent, id: string) {
    // The edit handle's own click edits; it must reach the handle (and not select).
    // So does a tick box's: it ticks the item without clearing the rest. And a note's More… (Task 194): it shows the
    // note's whole text, as in view mode.
    if (e.target instanceof Element && e.target.closest('[data-edit-handle], [data-tick-box], [data-note-more]')) return;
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
  const kids = $derived(Array.isArray(items) ? items : []);
  // A folder's content is an ordered list; a tab's children are drawn in reading order,
  // followed by unplaceable ones (readingOrder never throws).
  const isFolder = $derived(!!parent);
  const ordered = $derived((isFolder ? kids : readingOrder(kids)) as unknown[]);

  // A folder's page flows in order everywhere, on a phone too (the same component); a tab is its
  // grid, or on a phone its items in reading order on the phone's cells (phoneTabFlow).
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
  const placed = $derived(metrics.flow && slots ? slots : null);
  const gcd = (a: number, b: number): number => (b === 0 ? a : gcd(b, a % b));
  const unit = $derived(placed ? placed.reduce((g, s) => [s.x, s.y, s.w, s.h].reduce(gcd, g), 0) || 1 : 1);
  const flowItemPx = $derived(placed ? unit * metrics.unitPx : metrics.flow ? metrics.flow.span * metrics.unitPx : 0);
  const flowTracks = $derived(placed ? Math.max(1, Math.floor(metrics.columns / unit)) : (metrics.flow?.perRow ?? 1));
  /** A page item's grid area: its slot on the unit tracks. */
  function slotStyle(i: number): string {
    const s = placed?.[i];
    if (!s) return '';
    const area = `grid-column: ${s.x / unit + 1} / span ${s.w / unit}; grid-row: ${s.y / unit + 1} / span ${s.h / unit};`;
    // The one item of a page whose box has no whole cell for it: drawn smaller, to fit the box (pagedFolder).
    return s.fitPx ? `grid-column: 1 / span 1; grid-row: 1 / span 1; width: ${s.fitPx}px; height: ${s.fitPx}px;` : area;
  }
  // A page whose box has no whole cell for any item draws its one stand-in at its fitted size: its track too,
  // so the page is no taller than that item and the page bar below keeps its place (pagedFolder fitPx).
  const fitPx = $derived(placed?.find((s) => s.fitPx !== undefined)?.fitPx);
  const flowStyle = $derived(
    metrics.flow && fitPx !== undefined
      ? `display:grid;grid-template-columns:${px(fitPx)};grid-auto-rows:${px(fitPx)};`
      : metrics.flow
      ? `display:grid;grid-template-columns:repeat(${flowTracks}, ${trackPx(flowItemPx)});` +
          `grid-auto-rows:${px(flowItemPx)};`
      : ''
  );
  // A tab's grid: each pair of its 48 columns (and rows) draws exactly 3.1's 24-column track
  // (gridTrackStyle), so a converted layout draws pixel-identically.
  const gridStyle = $derived(`display:grid;${gridTrackStyle(columns, metrics.unitPx, metrics.rowPx)}`);

  // A box on a tab is drawn at its STORED size, in view and edit mode alike, on every screen (the owner's
  // ruling, Task 38: the same folder is the same size, with the same items on the same pages, whether
  // editing or not). 3.1's render-only growth of a box too short at this screen's cell is gone: what does
  // not fit pages (inPlace.pagedFolder), and what can't be drawn at its size is drawn smaller and named
  // (folderNotes). Nothing open inside a box, and none of its notes, draws it bigger either (Ruling D).
  /**
   * A phone (Task 7, ruling 7): the tab's items in reading order on the phone's cells (metrics: phoneColumns
   * across), each at its span; an open folder the full width on its own row at its stored height
   * (inPlace.phoneTabFlow). Its place by its index in `ordered`.
   */
  const phoneAt = $derived.by((): (GridBox | null)[] => {
    if (isFolder || effective !== 'stacked') return [];
    // A wide note (Task 108) is the full width too, as tall as its text needs at the phone's width and text size.
    const flow = phoneTabFlow(
      ordered, columns, (f) => (!f.folder.open ? null : (f.placement?.h ?? null)),
      (t, cols) => (isWideNote(t) ? noteFitRows(t, cols, metrics.unitPx, true, textSizeConfigs[$textSize]?.scale ?? 1) : null)
    );
    return flow.slots.map((x) => ({ x: x.x, y: x.y, w: x.w, h: x.h }));
  });
  function phoneStyle(_n: unknown, i: number): string {
    const p = phoneAt[i];
    return p ? `grid-column: ${p.x + 1} / span ${p.w}; grid-row: ${p.y + 1} / span ${p.h};` : '';
  }
  function cellStyle(n: TreeItem): string {
    const p = clampPlacement(boxOnTab(n as PlacedItem), columns);
    return `grid-column: ${p.x + 1} / span ${p.w}; grid-row: ${p.y + 1} / span ${p.h};`;
  }

  /** How a tile fits its box: the box is the tile's cell span, in px. `i`: its place on a folder's page. */
  function fitOf(n: TreeItem, i: number): 'fill' | 'compact' | undefined {
    if (placed?.[i]) return spanFit(placed[i].w, metrics.unitPx); // its size there: its own, or the folder's one size
    if (metrics.flow) return spanFit(metrics.flow.span, metrics.unitPx); // the folder's contents size
    if (phoneAt[i]) return nodeFit(phoneAt[i]!, metrics); // a phone: its span of the phone's cells
    return nodeFit(boxOnTab(n as PlacedItem), metrics); // Small (2 x 2) is always compact
  }
  /**
   * The tile as it is drawn here: on a tab at its own size; inside a folder at the folder's
   * contents size. Its stored size is never changed by this.
   */
  function shownEntry(n: TreeItem): TreeItem {
    const size = displaySize(n, isFolder ? parent : undefined);
    return n.kind !== 'folder' && n.size !== size ? ({ ...n, size } as TreeItem) : n;
  }
  /** Drawn Small, Small+ or Medium (its size class): its tick box may be drawn smaller, clear of its text. */
  function tickMayShrink(n: TreeItem): boolean {
    const size = displaySize(n, isFolder ? parent : undefined);
    return size === 'small' || size === 'smallplus' || size === 'medium';
  }
  /**
   * A wide note (Task 108) on this tab: drawn across its box (on a phone across the phone's width). Inside a
   * folder a note is a normal square tile.
   */
  const wideHere = (n: TreeItem): boolean => !isFolder && isWideNote(n);
  /** The box a tile is drawn in, px: its slot on a folder's page, its phone place, or its placement. */
  function boxOf(n: TreeItem, i: number): { widthPx: number; heightPx: number } | undefined {
    const s = placed?.[i];
    if (s) return s.fitPx ? { widthPx: s.fitPx, heightPx: s.fitPx } : { widthPx: s.w * metrics.unitPx, heightPx: s.h * metrics.unitPx };
    if (metrics.flow) return { widthPx: metrics.flow.span * metrics.unitPx, heightPx: metrics.flow.span * metrics.unitPx };
    const p = phoneAt[i] ?? (isPlaced(n) ? clampPlacement(boxOnTab(n), columns) : null);
    return p ? { widthPx: p.w * metrics.unitPx, heightPx: p.h * metrics.rowPx } : undefined;
  }
  /** Can this child be drawn here? On a tab it needs a placement; in a folder it has none. */
  const drawable = (n: unknown): n is TreeItem => (isFolder ? isRenderable(n) : isPlaced(n));

  // Placeholders (unrenderable nodes, m3): one that has a position keeps it, drawn
  // above its siblings so a tile can never hide it; the rest stack after every
  // positioned item, in array order.
  const unplaced = $derived(isFolder ? [] : kids.filter((k) => !isPlaced(k) && !hasPosition(k)));
  // Above every positioned item (they draw in order, with no z-index of their own).
  const topZ = 1;
  /** A placement with numeric x/y (w/h default to 1 via clampPlacement). */
  function rawPlacement(n: unknown): GridBox {
    return (n as { placement: GridBox }).placement;
  }
  function placeholderStyle(n: unknown): string {
    const p = clampPlacement(rawPlacement(n), columns);
    return `grid-column: ${p.x + 1} / span ${p.w}; grid-row: ${p.y + 1} / span ${p.h}; z-index: ${topZ};`;
  }
  function nodeName(n: unknown): string {
    const name = (n as { name?: unknown } | null)?.name;
    return typeof name === 'string' ? name : '';
  }
  function nodeId(n: unknown): string {
    const id = (n as { id?: unknown } | null)?.id;
    return typeof id === 'string' && id ? id : '(no id)';
  }
</script>

{#snippet nodes(list: unknown[], styleOf: (n: TreeItem, i: number) => string, folderStyle: (n: TreeItem, i: number) => string, inPlace: boolean)}
  {#each list as node, i (nodeId(node) + ':' + i)}
    {#if drawable(node)}
      {#if node.kind !== 'folder'}
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div
          class="cell"
          class:selected={editing && $selectedNodes.has(node.id)}
          class:editable={editing}
          class:dragging={dragging.has(node.id)}
          data-node-id={node.id}
          data-cut={editing && $cutIds.has(node.id) ? '' : undefined}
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
            dashboardId={dashboard.id}
            wide={wideHere(node)}
            boxPx={boxOf(node, i)}
          />
          {#if editing}
            <!-- Inside a ticked folder: no tick box of its own (the folder's highlight covers it: Task 130). -->
            {#if !$coveredNodes.has(node.id)}<TickBox id={node.id} name={node.name} checked={$selectedNodes.has(node.id)} mayShrink={tickMayShrink(node)} />{/if}
            <EditHandle name={node.name} onEdit={() => openDialog({ kind: 'tile', id: node.id })} />
            {#if !isFolder && effective === 'grid' && node.kind === 'note'}
              <!-- A note on a tab is made wide by its right edge (Task 108): the folder's width handle. -->
              <ResizeHandles id={node.id} name={node.name} {metrics} widthOnly />
            {/if}
          {/if}
        </div>
      {:else}
        <!-- A sub-folder on a folder's page is an item: its minimised tile, or open in place, its block
             from the engine's slot. -->
        <Folder
          folder={node}
          block={placed?.[i]?.open}
          at={phoneAt[i] ?? undefined}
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
      <NodePlaceholder id={nodeId(node)} name={nodeName(node)} reason="missing or invalid placement/content" style={styleOf(node as TreeItem, i)} />
    {:else if hasPosition(node)}
      <NodePlaceholder id={nodeId(node)} name={nodeName(node)} reason="missing or invalid placement/content" style={placeholderStyle(node)} />
    {/if}
  {/each}
{/snippet}

{#snippet stackedPlaceholders()}
  {#if unplaced.length > 0}
    <div class="placeholder-stack">
      {#each unplaced as node, i (nodeId(node) + ':' + i)}
        <NodePlaceholder id={nodeId(node)} name={nodeName(node)} reason="missing or invalid placement/content" />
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
    style={flowStyle}
    data-container-id={parentId}
    oncontextmenu={editing ? onContainerMenu : undefined}
    use:pressMenu={{ enabled: editing, onMenu: emptyPress(flowEl) }}
    use:dropContainer={{ ref, metrics, layout: 'flow' }}
    bind:this={flowEl}
  >
    {@render nodes(ordered, (_n, i) => slotStyle(i), (_n, i) => slotStyle(i), false)}
  </div>
{:else}
  <!-- A phone (Task 7): the tab's items in reading order on the phone's cells, each at its span; an open
       folder the full width on its own row. Edits there keep the reading order (layout 'stacked'). -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="container-stacked"
    style={gridStyle}
    data-container-id={parentId}
    oncontextmenu={editing ? onContainerMenu : undefined}
    use:dropContainer={{ ref, metrics, layout: 'stacked' }}
  >
    {@render nodes(ordered, phoneStyle, phoneStyle, false)}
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
  /* Edit-mode selection: a ring ON the rendered box's edge, drawn by a layer above the tile (the cell
     is positioned in edit mode). Theme token only, never a gradient. It leaves the cell's own outline
     free, so Locate's arrival mark (an outline 3 px outside, Dashboard [data-search-hit]) shows round it,
     a gap away: both visible, never one. */
  .cell.selected::after {
    content: '';
    position: absolute;
    inset: 0;
    z-index: 3;
    border: 3px solid var(--accent-solid);
    border-radius: 0.75rem;
    box-shadow: inset 0 0 0 1px var(--on-accent);
    pointer-events: none;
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
    width: 100%;
  }
</style>
