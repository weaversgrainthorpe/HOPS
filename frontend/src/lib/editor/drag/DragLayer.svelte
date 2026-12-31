<script lang="ts">
  /**
   * The drag's ghost and highlight, portalled to <body> above everything but toasts. It only
   * draws state.target (the one resolver's result): the target cells, the neighbours' pushed
   * positions (exactly the push map the drop will apply) and, for an invalid target, the reason.
   * Every size comes from geometry.nodeBox with the target container's rendered metrics; a pushed
   * collapsed folder is drawn as the tile of its size it renders as. The merge /
   * into-folder / tab-append cue on the item or tab under the pointer, the
   * tab-reorder marker, and the DragBreadcrumb. A resize shows the resulting box and any
   * push (no ghost); a stacked (phone) drop shows its reading-order insertion marker. A group drag
   * (several ticked items) draws two still layers behind the ghost and a count badge; nothing of it moves.
   */
  import { drag, setActiveTab, setTabSwitcher, FOLDER_OPEN_DWELL_MS, MERGE_DWELL_MS } from './dragController';
  import DragBreadcrumb from './DragBreadcrumb.svelte';
  import { cancelDropAnimations } from './dropAnimation';
  import { HOLD_TO_MAKE_FOLDER_CUE, HOLD_TO_OPEN_CUE, watchEdits } from './flourishes';

  interface Props {
    /** The editor's active tab: a change during a drag cancels it (unless the drag switched it). */
    tabId?: string | null;
    /** Show a tab (the drag's tab dwell and the breadcrumb use it to continue on another tab). */
    onSwitchTab?: (tabId: string) => boolean | void;
  }
  let { tabId = null, onSwitchTab }: Props = $props();
  $effect(() => setActiveTab(tabId));
  // The editor's canvas going away (leaving edit mode or the dashboard) stops any drop animation.
  $effect(() => () => cancelDropAnimations());
  // Every edit while the editor is open glides, pops in or fades out (decoration only).
  $effect(() => watchEdits());
  $effect(() => {
    setTabSwitcher(onSwitchTab ?? null);
    return () => setTabSwitcher(null);
  });
  import { session } from '#lib/stores/editSession.ts';
  import { minimisedPlacement, nodeBox, type NodeBox } from '#lib/layout/geometry.ts';
  import { portal } from '#lib/utils/portal.ts';
  import { findIn } from '../editorActions';
  import { named } from '#lib/utils/untitled.ts';

  const live = $derived($drag);
  /**
   * What the highlight draws: the drag, with a place in a folder's order (its marker) only once the pointer
   * has rested on it (state.shown, Task 6). The ghost, the cues and "not allowed" are always live.
   */
  const s = $derived(live?.shown ? { ...live, ...live.shown } : live);
  const px = (v: number) => `${Math.round((Number.isFinite(v) ? v : 0) * 100) / 100}px`;

  const boxes = $derived.by((): { at: NodeBox[]; push: NodeBox[] } => {
    const t = s?.target;
    const view = s?.view;
    if (!s || !view || !t || (t.kind !== 'place' && t.kind !== 'resize')) return { at: [], push: [] };
    const m = view.metrics;
    const d = $session?.draft;
    const push: NodeBox[] = [];
    for (const [id, p] of t.push) {
      const n = d ? findIn(d, id) : undefined;
      const shown = n?.kind === 'folder' && !n.folder.open ? minimisedPlacement(p, n.size) : p;
      push.push(nodeBox(shown, m));
    }
    return { at: (t.kind === 'resize' ? [t.at] : t.at).map((p) => nodeBox(p, m)), push };
  });

  const box = (b: NodeBox, left: number, top: number) =>
    `left:${px(left + b.leftPx)};top:${px(top + b.topPx)};width:${px(b.widthPx)};height:${px(b.heightPx)};`;

  const invalid = $derived(live?.target?.kind === 'invalid' ? live.target.reason : null);
  /** A resize held at a limit (the folder's minimum, the tab's width): said where the pointer is. */
  const limit = $derived(s?.target?.kind === 'resize' ? (s.target.limit ?? null) : null);
  /** A folder inside a folder's handles: its maximum in its tiles, live while it is dragged. */
  const readout = $derived(s?.target?.kind === 'resize' ? (s.target.readout ?? null) : null);
  /** A merge dwell is running (the dragged item's centre is in a tile's centre zone): show progress. */
  const holding = $derived(!!live?.dwell && live.dwell.key.startsWith('merge:') && !live.dwell.ripe && live.target?.kind === 'place');
  /** A closed folder's open dwell is running (Task 6): the drop goes into it, holding opens it. */
  const opening = $derived(!!live?.dwell && live.dwell.key.startsWith('fopen:') && !live.dwell.ripe && live.target?.kind === 'into-folder');
  const cue = $derived.by((): string | null => {
    const t = live?.target;
    const d = $session?.draft;
    if (!t || !live?.over) return null;
    if (t.kind === 'merge') return 'Make a folder';
    if (holding) return HOLD_TO_MAKE_FOLDER_CUE;
    if (t.kind === 'into-folder') return `Into "${named(d ? findIn(d, t.folderId)?.name : '')}"`;
    if (t.kind === 'tab-append') return `Add to "${named(d?.tabs.find((x) => x.id === t.tabId)?.name)}"`;
    return null;
  });
  /** How many items the drag carries (a group shows a stack and this count). */
  const group = $derived(s && !s.resize && s.tab === undefined ? s.ids.length : 0);
  const ghostStyle = $derived.by(() => {
    if (!s || !s.ghost) return '';
    const g = s.grab ?? { fx: 0, fy: 0 };
    // Over a folder's page the ghost is that folder's item size (ghostShown), held at the same point.
    const size = s.ghostShown ?? s.ghost;
    const left = s.pointer.x - g.fx * size.widthPx;
    const top = s.pointer.y - g.fy * size.heightPx;
    return `left:${px(left)};top:${px(top)};width:${px(size.widthPx)};height:${px(size.heightPx)};`;
  });
</script>

<DragBreadcrumb />

<!-- The layer below is aria-hidden (pure visuals); this always-mounted polite region announces
     why a drop is not allowed while the pointer is over such a target. -->
<div class="sr-only" role="status" aria-live="polite" data-testid="drag-announce">
  {invalid !== null ? `Not allowed: ${invalid}` : ''}
</div>

{#if s}
  <div class="drag-layer" use:portal aria-hidden="true">
    {#if s.view}
      {#each boxes.push as b, i (i)}
        <div class="push" style={box(b, s.view.left, s.view.top)}></div>
      {/each}
      {#each boxes.at as b, i (i)}
        <!-- A folder inside a folder's handle (R3'): its maximum, previewed only while dragged, dashed, above everything. -->
        <div
          class="target"
          class:copy={s.copy}
          class:max-preview={!!s.resize?.inner}
          data-max-preview={s.resize?.inner ? s.resize.id : undefined}
          style={box(b, s.view.left, s.view.top)}
        ></div>
      {/each}
    {/if}
    {#if !s.resize}
      {#if group > 1}
        <!-- A group: two layers behind the ghost, offset down and right (static: no motion at all). -->
        <div class="ghost-stack layer-2" class:invalid={invalid !== null} data-ghost-stack style={ghostStyle}></div>
        <div class="ghost-stack layer-1" class:invalid={invalid !== null} data-ghost-stack style={ghostStyle}></div>
      {/if}
      <div class="ghost" class:invalid={invalid !== null} style={ghostStyle}>
        <span class="ghost-label">{s.ghost?.label ?? ''}</span>
        {#if group > 1 || s.copy}
          <span class="badges">
            {#if s.copy}<span class="badge" title="Copy">+</span>{/if}
            {#if group > 1}<span class="count" data-ghost-count aria-hidden="true">{group}</span>{/if}
          </span>
        {/if}
      </div>
    {/if}
    <!-- After the ghost, so drawn above it: the dragged item lies over the place these speak of. -->
    {#if cue !== null && live?.over}
      <div
        class="cue"
        class:hold={holding}
        class:opening
        data-drag-cue={opening ? 'open' : holding ? 'merge' : (live.target?.kind ?? '')}
        style="left:{px(live.over.left)};top:{px(live.over.top)};width:{px(live.over.width)};height:{px(live.over.height)};"
      >
        {#if (holding || opening) && live.dwell}
          {#key live.dwell.since}
            <span class="cue-progress" style="animation-duration:{opening ? FOLDER_OPEN_DWELL_MS : MERGE_DWELL_MS}ms;"></span>
          {/key}
        {/if}
        {#if opening}<span class="cue-hint">{HOLD_TO_OPEN_CUE}</span>{/if}
        <span class="cue-label">{cue}</span>
      </div>
    {/if}
    {#if s.marker}
      {#if s.marker.width !== undefined}
        <div class="marker" style="left:{px(s.marker.left)};top:{px(s.marker.top - 2)};width:{px(s.marker.width)};height:4px;"></div>
      {:else}
        <div class="marker" style="left:{px(s.marker.left - 2)};top:{px(s.marker.top)};width:4px;height:{px(s.marker.height)};"></div>
      {/if}
    {/if}
    {#if readout !== null && s}
      <div class="reason readout" data-resize-readout style="left:{px(s.pointer.x + 16)};top:{px(s.pointer.y + 16)};">{readout}</div>
    {/if}
    {#if limit !== null && s}
      <div class="reason limit" role="status" data-resize-limit style="left:{px(s.pointer.x + 16)};top:{px(s.pointer.y + 16)};">{limit}</div>
    {/if}
    {#if invalid !== null}
      <div class="reason" style="left:{px(s.pointer.x + 16)};top:{px(s.pointer.y + 16)};">{invalid}</div>
    {/if}
  </div>
{/if}

<style>
  .drag-layer {
    position: fixed;
    inset: 0;
    pointer-events: none;
    z-index: calc(var(--z-toast) - 10);
  }
  .drag-layer > div {
    position: fixed;
    pointer-events: none;
    box-sizing: border-box;
  }
  /* These lie on the dashboard's dark layer, or on a folder in the theme's colours: each has two tones (the accent
     and the text colour on it, as a ticked tile's edge; the text colour and the page's), so one shows on both. */
  .target {
    border: 2px solid var(--accent-solid);
    box-shadow: 0 0 0 2px var(--on-accent);
    background: color-mix(in srgb, var(--accent-solid) 18%, transparent);
    border-radius: 0.75rem;
  }
  .target.max-preview {
    border-style: dashed;
    box-shadow: none; /* always on its folder's own surface */
    background: color-mix(in srgb, var(--accent-solid) 8%, transparent);
  }
  .push {
    border: 2px solid var(--bg-primary);
    outline: 2px dashed var(--text-secondary);
    outline-offset: -2px;
    border-radius: 0.75rem;
  }
  .ghost {
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 0.25rem;
    border-radius: 0.75rem;
    background: color-mix(in srgb, var(--bg-secondary) 85%, transparent);
    border: 2px solid var(--accent-solid);
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.3);
    opacity: 0.9;
    color: var(--text-primary);
  }
  .ghost.invalid {
    border-color: var(--color-error);
    cursor: not-allowed;
  }
  .ghost-label {
    font-weight: 600;
    font-size: var(--font-small);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 100%;
  }
  /* Behind the ghost: the same box, offset 4 px and 8 px down and right. Never animated. */
  .ghost-stack {
    border-radius: 0.75rem;
    background: var(--bg-secondary);
    border: 2px solid var(--accent-solid);
    opacity: 0.9;
    transition: none;
    animation: none;
  }
  .ghost-stack.invalid {
    border-color: var(--color-error);
  }
  .ghost-stack.layer-1 {
    transform: translate(4px, 4px);
  }
  .ghost-stack.layer-2 {
    transform: translate(8px, 8px);
  }
  /* The "+" (copy) and the group's count, side by side on the ghost's top-right corner. */
  .badges {
    position: absolute;
    top: -0.6rem;
    right: -0.6rem;
    display: flex;
    gap: 0.25rem;
  }
  .count {
    min-width: 1.4rem;
    height: 1.4rem;
    padding: 0 0.4rem;
    box-sizing: border-box;
    border-radius: 999px;
    display: flex;
    align-items: center;
    justify-content: center;
    background: var(--accent-solid);
    color: var(--on-accent);
    font-size: var(--font-tiny);
    font-weight: 700;
    font-variant-numeric: tabular-nums;
  }
  .badge {
    width: 1.4rem;
    height: 1.4rem;
    border-radius: 50%;
    display: flex;
    align-items: center;
    justify-content: center;
    background: var(--accent-solid);
    color: var(--on-accent);
    font-weight: 700;
  }
  .cue {
    border: 3px solid var(--accent-solid);
    box-shadow: 0 0 0 2px var(--on-accent);
    border-radius: 0.75rem;
    background: color-mix(in srgb, var(--accent-solid) 25%, transparent);
    display: flex;
    align-items: flex-end;
    justify-content: center;
  }
  .cue.hold {
    border-style: dashed;
    background: color-mix(in srgb, var(--accent-solid) 12%, transparent);
  }
  /* The merge dwell's progress: a bar filling along the tile's top edge over MERGE_DWELL_MS. */
  .cue-progress {
    position: absolute;
    left: 0;
    top: 0;
    height: 5px;
    width: 100%;
    border-radius: 0.75rem 0.75rem 0 0;
    background: var(--text-primary);
    transform-origin: left center;
    animation-name: cue-fill;
    animation-timing-function: linear;
    animation-fill-mode: both;
  }
  @keyframes cue-fill {
    from { transform: scaleX(0); }
    to { transform: scaleX(1); }
  }
  /* A closed folder's open dwell: its name below ("Into …"), "Hold to open" inside, at the top. */
  .cue.opening {
    flex-direction: column;
    justify-content: space-between;
    align-items: center;
  }
  .cue-hint {
    margin-top: 0.5rem;
    padding: 0.1rem 0.45rem;
    border-radius: 0.375rem;
    background: color-mix(in srgb, var(--bg-primary) 85%, transparent);
    color: var(--text-primary);
    font-size: var(--font-tiny);
    font-weight: 600;
    white-space: nowrap;
  }
  .cue-label {
    margin-bottom: -1.6rem;
    padding: 0.15rem 0.5rem;
    border-radius: 0.375rem;
    background: var(--accent-solid);
    color: var(--on-accent);
    font-size: var(--font-tiny);
    font-weight: 600;
    white-space: nowrap;
  }
  .marker {
    background: var(--accent-solid);
    box-shadow: 0 0 0 2px var(--on-accent);
    border-radius: 2px;
  }
  .reason {
    max-width: 280px;
    padding: 0.35rem 0.6rem;
    border-radius: 0.375rem;
    background: var(--danger-solid);
    color: white;
    font-size: var(--font-tiny);
  }
  /* The live "cols × rows" of a folder inside a folder's maximum: a plain readout, not a warning. */
  .reason.readout {
    background: var(--accent-solid);
    color: var(--on-accent);
    font-variant-numeric: tabular-nums;
  }
  /* While a resize is held, room below the tab so the page can scroll on and a folder grow past the
     bottom of the screen (dragController auto-scrolls near the window's edge). */
  :global(body.hops-resizing .tab-canvas.editing) {
    padding-bottom: 100vh;
  }
  :global(body.hops-resizing) {
    user-select: none;
    -webkit-user-select: none;
  }
  :global(body.hops-resize-corner),
  :global(body.hops-resize-corner *) {
    cursor: nwse-resize !important;
  }
  :global(body.hops-resize-right),
  :global(body.hops-resize-right *) {
    cursor: ew-resize !important;
  }
  :global(body.hops-resize-bottom),
  :global(body.hops-resize-bottom *) {
    cursor: ns-resize !important;
  }
  :global(body.hops-dragging) {
    user-select: none;
    -webkit-user-select: none;
    cursor: grabbing;
  }
</style>
