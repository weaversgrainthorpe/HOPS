<script lang="ts">
  /**
   * THE folder shape: one component draws every folder's look — minimised, open and nested
   * (and the dialog's previews) — behind the folder's real content (z-index -1 in the folder's
   * stacking context). It is decoration only: aria-hidden; the name and controls are real text and
   * buttons drawn by Folder.svelte.
   *  - Rounded (and a missing or unknown shape): the plain box surface (FolderSurface), unchanged.
   *  - Tab shapes: static SVG paths from folderShapePaths.shapeParts, sized to the measured box —
   *    no filters, at most one gradient (Paper), no animation (Tenet 4). The folder's colour drives
   *    the panels (deriveFolderColours). A background of its own fills the front panel, clipped to it;
   *    the back panel and tab stay the folder colour; the opacity applies to the whole shape.
   *  - The silhouette is also the focus ring: shown while the folder's tile has keyboard focus, so the
   *    focus outline follows the shape.
   */
  import type { FolderItem } from '#lib/types/layout.ts';
  import { deriveFolderColours } from '#lib/layout/folderColours.ts';
  import { shapeParts, type ShapeState } from '#lib/layout/folderShapePaths.ts';
  import type { InsetRect } from '#lib/layout/geometry.ts';
  import FolderSurface from '../background/FolderSurface.svelte';
  import { getContext } from 'svelte';
  import { SHAPE_MEASURE_CONTEXT, type ShapeMeasure } from '#lib/layout/shapeMeasure.ts';

  /** What the shape draws: the folder's colour and opacity, and its part's shape, tab position and background. */
  type Look = Partial<Pick<FolderItem, 'color' | 'textColor' | 'opacity'> & Pick<FolderItem['folder'], 'shape' | 'tabPosition' | 'background'>>;
  interface Props {
    look: Look;
    variant: ShapeState;
    dashboardId: string;
    /** Open / nested: where the real label's tab is (Folder.svelte's folderTabRect / inPlaceTab), so both line up. */
    tabRect?: InsetRect | null;
    /** Nested with a tabRect: where its body starts (its front panel never starts below it). */
    nestedFrontMaxPx?: number;
    /** A given size (the dialog's previews); on a canvas the shape is measured instead. */
    widthPx?: number;
    heightPx?: number;
    /** Told the measured size (a minimised tile lays its name out on the front panel). */
    onSize?: (widthPx: number, heightPx: number) => void;
    /** Minimised, its name in the tab (folderShapePaths.miniTabLabel): the tab's height and the width the name asks. */
    miniTab?: { heightPx: number; wantPx: number } | null;
    /**
     * A closed folder's preview (Task 34 fix round 1): a 1 px edge along its outline in the colour around
     * it (currentColor: the closed folder's text colour, held at 4.5:1 there), so a miniature never
     * blends into the folder it sits on.
     */
    edge?: boolean;
    /** An outlined folder with no colour: its line, in the colour of its name (folderColours.outlineLook). */
    line?: string;
    /** An uncoloured line that lies on a picture: in the two tones of the focus ring, so one of them shows. */
    twoTone?: boolean;
  }
  let { look, variant, dashboardId, tabRect = null, nestedFrontMaxPx, widthPx, heightPx, onSize, miniTab = null, edge = false, line = 'currentColor', twoTone = false }: Props = $props();

  const uid = $props.id();
  /** The background's mode: a minimised tile's is still. */
  const mode = $derived(variant === 'minimised' ? 'still' : 'animated');
  let w = $state(0);
  let h = $state(0);
  const measure = getContext<ShapeMeasure | undefined>(SHAPE_MEASURE_CONTEXT);
  /** Measured by the canvas's one ResizeObserver (never an observer of its own, Tenet 4). */
  function measured(el: HTMLElement) {
    if (!measure) return;
    const stop = measure.observe(el, (mw, mh) => {
      w = mw;
      h = mh;
      onSize?.(mw, mh);
    });
    return { destroy: stop };
  }
  /** Rounded draws no path, so only its minimised tile (which lays out by its size) is measured. */
  function measuredTile(el: HTMLElement) {
    return variant === 'minimised' ? measured(el) : undefined;
  }
  // A given size wins; until a measurement arrives (jsdom, the first frame) a nominal size is drawn.
  const box = $derived({
    widthPx: widthPx ?? (w > 0 ? w : 160),
    heightPx: heightPx ?? (h > 0 ? h : 120)
  });
  const parts = $derived.by(() => {
    if (variant === 'minimised' && miniTab) return shapeParts(look.shape, look.tabPosition, variant, box, miniTab.wantPx, miniTab.heightPx);
    // Open in place (Folder.svelte's inPlaceTab): the tab is exactly where its name is, the bar's height.
    if (variant === 'nested' && tabRect) return shapeParts(look.shape, look.tabPosition, variant, box, undefined, undefined, tabRect, nestedFrontMaxPx);
    const p = shapeParts(look.shape, look.tabPosition, variant, box, undefined);
    // The real label decides an open / nested tab's width: draw the tab where it is.
    return p.tab && tabRect && variant !== 'minimised' ? shapeParts(look.shape, look.tabPosition, variant, box, tabRect.widthPx) : p;
  });
  // The Outlined look is see-through (its colour is a line with no text on it): drawn as stored.
  const colours = $derived(deriveFolderColours(look.color, look.textColor, null, look.shape === 'folder-outline'));
  // An outline is see-through already: no opacity, so a value saved under another look can't fade the line.
  const opacity = $derived(
    look.shape === 'folder-outline' ? 1 : typeof look.opacity === 'number' && Number.isFinite(look.opacity) ? look.opacity : 0.95
  );
  // The painted looks draw the rgb part of the colour; a colour with an alpha (#rrggbbaa, e.g. from a
  // Heimdall import) fades them by it, so the folder looks as a tile or tab in that colour does. Rounded
  // draws the stored colour itself (alpha included), so it needs no extra fade.
  const paintOpacity = $derived(look.shape === 'folder-outline' ? 1 : opacity * colours.alpha);
  const ownBackground = $derived(!!look.background?.kind);
  const pos = $derived(look.tabPosition === 'centre' || look.tabPosition === 'right' ? look.tabPosition : 'left');
  const strokeColour = $derived(parts.stroke === 'dark' ? '#0b1020' : parts.stroke === 'colour' ? (!colours.themed ? colours.base : twoTone ? 'var(--ring-over)' : line) : 'none');
  /** The preview's edge: the colour around it, so it shows there; over an uncoloured outline, that line's own. */
  const edgeColour = $derived(colours.themed && parts.stroke === 'colour' ? strokeColour : 'currentColor');
  /** A themed look with no line of its own can match the box around it: a nested box always shows its edge. */
  const nestedEdge = $derived(variant === 'nested' && colours.themed && parts.stroke === 'none');
  const frontFill = $derived(parts.gradient ? `url(#${uid}-g)` : parts.shape === 'simple-tab' ? colours.base : colours.front);
</script>

{#if parts.shape === 'rounded'}
  <!-- Rounded: the plain surface, its colour at the folder's opacity. -->
  <div class="folder-shape rounded" aria-hidden="true" data-item-surface data-folder-shape="rounded" data-shape-state={variant} use:measuredTile>
    <!-- The drawn colour (Auto's text rule may move it; the stored value, alpha and all, otherwise). -->
    <FolderSurface background={look.background} color={colours.themed ? look.color || 'var(--bg-secondary)' : colours.fill} colorOpacity={opacity} {mode} {dashboardId} />
    {#if edge}
      <!-- The preview's edge, ABOVE the surface (fix round 2: under it, the colour layer covered it). -->
      <span class="rounded-edge" data-mini-edge></span>
    {/if}
  </div>
{:else}
  <div
    class="folder-shape"
    aria-hidden="true"
    data-item-surface
    data-folder-shape={parts.shape}
    data-shape-state={variant}
    data-tab-position={pos}
    use:measured
  >
    <!-- The folder's opacity fades the painted shape only — never the focus ring below. -->
    <div class="shape-paint" data-shape-paint style:opacity={String(paintOpacity)}>
    <svg class="shape-svg" width="100%" height="100%" viewBox="0 0 {box.widthPx} {box.heightPx}" preserveAspectRatio="none" focusable="false">
      {#if parts.gradient}
        <defs>
          <linearGradient id="{uid}-g" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" stop-color={colours.gradient.from} />
            <stop offset="1" stop-color={colours.gradient.to} />
          </linearGradient>
        </defs>
      {/if}
      {#if parts.shape === 'simple-tab'}
        <path class="panel body" d={parts.silhouette} fill={colours.base} />
      {:else}
        {#if twoTone && colours.themed && parts.stroke === 'colour'}
          {#each [parts.back, parts.front] as d, i (i)}
            <path class="line-under" {d} stroke-width={parts.strokePx + 2} stroke-linejoin="round" />
          {/each}
        {/if}
        <path
          class="panel back"
          d={parts.back}
          fill={parts.fill ? colours.back : 'none'}
          stroke={strokeColour}
          stroke-width={parts.strokePx}
          stroke-linejoin="round"
        />
        {#if parts.paper}
          <rect
            class="paper"
            x={parts.paper.leftPx}
            y={parts.paper.topPx}
            width={parts.paper.widthPx}
            height={parts.paper.heightPx}
            rx="3"
            fill="#f8fafc"
          />
        {/if}
        <path
          class="panel front"
          d={parts.front}
          fill={parts.fill ? frontFill : 'none'}
          stroke={strokeColour}
          stroke-width={parts.strokePx}
          stroke-linejoin="round"
        />
      {/if}
      {#if nestedEdge}
        <path class="nested-edge" d={parts.silhouette} />
      {/if}
    </svg>
    {#if ownBackground}
      <!-- The picture fills the front panel, clipped to it. -->
      <div
        class="shape-front"
        data-shape-front
        style:left="{parts.frontRect.leftPx}px"
        style:top="{parts.frontRect.topPx}px"
        style:width="{parts.frontRect.widthPx}px"
        style:height="{parts.frontRect.heightPx}px"
        style:border-radius={parts.frontPolygon ? '0' : `${parts.radiusPx}px`}
        style:clip-path={parts.frontPolygon || undefined}
      >
        <FolderSurface background={look.background} color={colours.front} colorOpacity={1} {mode} {dashboardId} />
      </div>
    {/if}
    </div>
    {#if edge}
      <!-- The preview's edge along the outline, outside the faded layer (never faded with the folder). -->
      <svg class="edge-svg" width="100%" height="100%" viewBox="0 0 {box.widthPx} {box.heightPx}" preserveAspectRatio="none" focusable="false">
        <path data-mini-edge d={parts.silhouette} fill="none" stroke={edgeColour} stroke-width="1" vector-effect="non-scaling-stroke" stroke-linejoin="round" />
      </svg>
    {/if}
    <!-- The keyboard focus ring follows the shape (WCAG 2.4.7). It is OUTSIDE the faded layer, so it is
         fully opaque at every folder opacity (0 too), and two-tone — black under white, 21:1 to each
         other — so one tone is at least 3:1 against whatever surrounds it. -->
    <svg
      class="ring-svg"
      data-focus-ring
      width="100%"
      height="100%"
      viewBox="0 0 {box.widthPx} {box.heightPx}"
      preserveAspectRatio="none"
      focusable="false"
    >
      <path class="ring-outer" d={parts.silhouette} fill="none" stroke-width="5" stroke-linejoin="round" />
      <path class="ring-inner" d={parts.silhouette} fill="none" stroke-width="2" stroke-linejoin="round" />
    </svg>
  </div>
{/if}

<style>
  .folder-shape {
    position: absolute;
    inset: 0;
    z-index: -1;
    pointer-events: none;
    border-radius: inherit;
  }
  .shape-svg {
    position: absolute;
    inset: 0;
    display: block;
    overflow: visible;
  }
  /* The same line as a folder open in place's border (Folder.svelte's .folder.inplace). */
  .nested-edge {
    fill: none;
    stroke: color-mix(in srgb, currentColor 45%, transparent);
    stroke-width: 1;
    vector-effect: non-scaling-stroke;
  }
  .line-under {
    fill: none;
    stroke: var(--ring-under);
  }
  .shape-front {
    position: absolute;
    overflow: hidden;
    isolation: isolate;
  }
  .shape-paint {
    position: absolute;
    inset: 0;
  }
  .edge-svg {
    position: absolute;
    inset: 0;
    display: block;
    overflow: visible;
  }
  /* Rounded's edge: inside its box, following its corners, painted over its surface. */
  .rounded-edge {
    position: absolute;
    inset: 0;
    border-radius: inherit;
    box-shadow: inset 0 0 0 1px currentColor;
    pointer-events: none;
  }
  .ring-svg {
    position: absolute;
    inset: 0;
    display: none;
    overflow: visible;
  }
  .ring-outer {
    stroke: var(--ring-under);
  }
  .ring-inner {
    stroke: var(--ring-over);
  }
  /* The focus outline follows the shape: the folder tile's keyboard focus shows the silhouette ring. */
  :global(:focus-visible) > .folder-shape > .ring-svg {
    display: block;
  }
</style>
