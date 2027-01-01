<script lang="ts">
  /**
   * One item of a closed folder's preview, as a miniature of how it looks open in the folder
   * (layout/previewMini.ts): a tile as a mini tile (its colour, opacity, shape, icon at its icon opacity
   * and its status dot), a folder as a mini folder (its colour, shape and tab, and inside it its own icon
   * or its first items' icons). No names: the name is the miniature's accessible label and title.
   * Theme tokens only (the full tile's); the edge is the closed folder's text colour, so it keeps 3:1
   * against the folder it sits on in every preset.
   */
  import type { TreeItem } from '#lib/types/layout.ts';
  import { FOLDER_GROUND, dashboardGround, type FolderGround } from '#lib/layout/folderColours.ts';
  import { MINI_DOT_MIN_PX, miniItem, statusWords, type MiniFolder } from '#lib/layout/previewMini.ts';
  import { isStatusStale, now, statusStore } from '#lib/stores/status.ts';
  import { computerDots, dotFor } from '#lib/helper/computerDots.ts';
  import { knownComputerNames } from '#lib/helper/runs.ts';
  import { isAuthenticated } from '#lib/stores/auth.ts';
  import { getContext } from 'svelte';
  import { config } from '#lib/stores/config.ts';
  import { entryLists, iconEntriesGetter } from '#lib/icons/iconPointer.ts';
  import { SHAPE_MEASURE_CONTEXT, type ShapeMeasure } from '#lib/layout/shapeMeasure.ts';
  import { iconSrc, chosenIconOnError } from '#lib/utils/packagedIcon.ts';
  import { colourBehind, iconBackdrop, type IconSurface } from '#lib/icons/iconVariant.ts';
  import { themeBackdrop } from '#lib/stores/themeBackdrop.ts';
  import { FOLDER_ICON } from '#lib/layout/folderIcon.ts';
  import ColoredIcon from '../ColoredIcon.svelte';
  import Icon from '@iconify/svelte';
  import FolderShape from './FolderShape.svelte';
  import StatusIndicator from '../StatusIndicator.svelte';
  import ScriptComputerDot from '../ScriptComputerDot.svelte';

  interface Props {
    node: TreeItem;
    dashboardId: string;
  }
  let { node, dashboardId }: Props = $props();
  const ownIconEntries = iconEntriesGetter();
  /** What the closed folder it is drawn in lies on or is filled with. */
  const groundHere = getContext<(() => FolderGround) | undefined>(FOLDER_GROUND);
  /** The closed folder's picture is straight behind what is drawn here: an icon on it has the theme's panel (Folder's on-picture). */
  const onPicture = $derived(!!groundHere?.().picture);
  const m = $derived(miniItem(node, entryLists(ownIconEntries(), $config), groundHere?.() ?? dashboardGround($themeBackdrop)));
  /** The shape's nominal box: the SVG scales to the cell (it is square), so only the proportions count. */
  const BOX = 100;

  /**
   * Its drawn width, from the canvas's one ResizeObserver (Tenet 4). A dot is MOUNTED only when it is
   * really drawn (Pi Zero, fix round 1): at least MINI_DOT_MIN_PX wide and in a cell that shows (a cell the
   * one-row preview hides measures 0). A dot mounted is a tile polled for its status; one never drawn
   * must cost the server nothing. Outside a canvas (nothing measures it) no dot is drawn.
   */
  const measure = getContext<ShapeMeasure | undefined>(SHAPE_MEASURE_CONTEXT);
  let widthPx = $state(0);
  function sized(el: HTMLElement) {
    if (!measure) return;
    const stop = measure.observe(el, (w) => (widthPx = w));
    return { destroy: stop };
  }
  const dotShown = $derived(widthPx >= MINI_DOT_MIN_PX);

  /** What a mini folder draws behind its icons (Task 115): its colour (what shows through an outline), as the full folder. */
  const folderSurface = (f: MiniFolder) => ({ color: f.behind, opacity: f.look.shape === 'folder-outline' ? 1 : (f.look.opacity ?? 0.95) });

  /**
   * Its label: the name, and the drawn dot's state in words (fix round 1, M-2), read from the stores the
   * dot itself keeps (nothing more is asked of the server).
   */
  const dotsStore = computerDots().dots;
  const label = $derived.by(() => {
    if (m.kind !== 'tile' || !dotShown) return m.label;
    if (m.dot === 'status') {
      const info = $statusStore.get(m.id);
      const words = statusWords(info, info ? isStatusStale(info, $now) : false);
      return words ? `${m.label}, ${words}` : m.label;
    }
    if (m.dot === 'script' && dashboardId) {
      const t = node as { id: string; script?: { signedInOnly?: boolean; computer?: string } };
      const d = dotFor(t, $dotsStore[dashboardId], $isAuthenticated, { computerName: t.script?.computer ? $knownComputerNames.get(t.script.computer) : undefined });
      return d.text ? `${m.label}: ${d.text}` : m.label;
    }
    return m.label;
  });
</script>

{#snippet glyph(g: { name?: string; address?: string }, on: IconSurface, plain: string)}
  {#if g.address}
    <img use:chosenIconOnError={g.address} src={iconSrc(g.address, iconBackdrop(on, $themeBackdrop))} alt="" />
  {:else if g.name}
    <ColoredIcon icon={g.name} width="100%" behind={colourBehind(on)} {plain} />
  {/if}
{/snippet}

{#if m.kind === 'tile'}
  <!-- The dot sits beside the picture (role img), not inside it, so its state is never hidden from a screen reader. -->
  <span class="mini-wrap" data-mini-wrap>
    <span
      class="mini mini-tile"
      class:coloured={m.fill !== null}
      role="img"
      aria-label={label}
      title={label}
      data-mini="tile"
      data-mini-id={m.id}
      style:--mini-text={m.text ?? undefined}
    >
      <span class="mini-bg" data-mini-bg style:background-color={m.fill ?? undefined} style:opacity={m.bgOpacity}></span>
      {#if m.glyph}
        <span class="mini-icon" data-mini-icon class:has-bg={m.iconBgColor} style:background-color={m.iconBgColor} style:opacity={m.iconOpacity}>
          {@render glyph(m.glyph, { color: m.fill, opacity: Number(m.bgOpacity), iconBgColor: m.iconBgColor, iconBgOpacity: Number(m.iconOpacity) }, m.text ?? 'var(--text-primary)')}
        </span>
      {/if}
    </span>
    {#if m.dot}<span class="mini-sizer" aria-hidden="true" use:sized></span>{/if}
    <!-- A dot is mounted only where it is drawn (too small, or a cell the preview hides: nothing polled). -->
    {#if dotShown && m.dot === 'status'}
      <span class="mini-dot" data-mini-dot="status"><StatusIndicator entryId={m.id} /></span>
    {:else if dotShown && m.dot === 'script' && dashboardId}
      <span class="mini-dot" data-mini-dot="script"><ScriptComputerDot tile={node as { id: string }} {dashboardId} /></span>
    {/if}
  </span>
{:else}
  <span
    class="mini mini-folder"
    class:plain={m.inside.kind === 'glyph'}
    role="img"
    aria-label={`${m.label} (folder)`}
    title={m.label}
    data-mini="folder"
    data-mini-id={m.id}
    data-mini-inside={m.inside.kind}
    style:--mini-text={m.text}
  >
    {#if m.inside.kind !== 'glyph'}
      <span class="mini-shape"><FolderShape look={m.look} variant="minimised" {dashboardId} widthPx={BOX} heightPx={BOX} edge line={m.text} twoTone={m.onPicture} /></span>
      <span class="mini-inside" style:opacity={m.iconOpacity}>
        {#if m.inside.kind === 'own'}
          <span class="mini-own" class:has-bg={m.inside.iconBgColor} class:on-picture={m.onPicture && !m.inside.iconBgColor} style:background-color={m.inside.iconBgColor}>{@render glyph(m.inside.icon, { ...folderSurface(m), iconBgColor: m.inside.iconBgColor, iconBgOpacity: Number(m.iconOpacity) }, m.text)}</span>
        {:else}
          <span class="mini-items" data-mini-items={m.inside.items.length}>
            {#each m.inside.items as it (it.id)}<span class="mini-item" class:on-picture={m.onPicture}>{@render glyph(it, folderSurface(m), m.text)}</span>{/each}
          </span>
        {/if}
      </span>
    {/if}
    <!-- The plain glyph in the folder's own colour: an empty folder, and any folder in a cell too small for more. -->
    <!-- Its fill is the folder's colour (or, with none, the colour around it); its edge the colour around it. -->
    <span class="mini-glyph" class:on-picture={onPicture} data-mini-glyph style:--glyph-fill={m.glyphColour ?? 'currentColor'}><Icon icon={FOLDER_ICON} width="100%" /></span>
  </span>
{/if}

<style>
  /* A mini tile and its dot: the dot is placed on the tile's box. */
  .mini-wrap {
    position: relative;
    display: flex;
    width: 100%;
    height: 100%;
    container: miniwrap / size;
  }
  /* A size container: a folder's detail drops at the smallest sizes (previewMini's limits). */
  .mini {
    position: relative;
    isolation: isolate;
    display: flex;
    align-items: center;
    justify-content: center;
    width: 100%;
    height: 100%;
    box-sizing: border-box;
    container: mini / size;
  }
  /* A mini tile: the full tile's surface and shape. Its edge is the closed folder's text colour (the
     folder's 4.5:1 text rule), so it is never lost on the folder (3:1 for a non-text edge). */
  .mini-tile {
    border: 1px solid currentColor;
    border-radius: 18%;
    padding: 14%;
    color: inherit;
  }
  .mini-bg {
    position: absolute;
    inset: 0;
    z-index: -1;
    border-radius: inherit;
    background-color: var(--bg-secondary);
    pointer-events: none;
  }
  .mini-icon {
    display: flex;
    width: 100%;
    height: 100%;
    min-width: 0;
    min-height: 0;
    color: var(--text-primary);
  }
  /* On its own colour its icon takes the tile's text colour, as the full tile's does. */
  .mini-tile.coloured .mini-icon {
    color: var(--mini-text);
  }
  .mini-icon.has-bg,
  .mini-own.has-bg {
    padding: 8%;
    border-radius: 12%;
    box-sizing: border-box;
  }
  /* Only the miniature's own pictures fill their box (never the dot's glyph: it keeps its own size). */
  .mini-icon img,
  .mini-icon :global(svg),
  .mini-own img,
  .mini-own :global(svg),
  .mini-item img,
  .mini-item :global(svg),
  .mini-glyph :global(svg) {
    width: 100%;
    height: 100%;
    object-fit: contain;
  }
  /* The full tile's dot (StatusIndicator / ScriptComputerDot), scaled to the miniature. */
  .mini-dot {
    --dot-box: max(7px, 38cqw);
    --dot-inset: 1px;
    display: contents;
  }
  /* Measures the mini (its padding box): whether its dot is drawn. */
  .mini-sizer {
    position: absolute;
    inset: 0;
    pointer-events: none;
    visibility: hidden;
  }
  .mini-shape {
    position: absolute;
    inset: 0;
    z-index: -1;
    border-radius: 14%;
  }
  .mini-inside {
    position: absolute;
    left: 14%;
    right: 14%;
    top: 24%;
    bottom: 8%;
    display: flex;
    align-items: center;
    justify-content: center;
    color: var(--mini-text);
  }
  .mini-own {
    display: flex;
    height: 100%;
    aspect-ratio: 1;
  }
  .mini-items {
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    grid-template-rows: repeat(2, 1fr);
    gap: 8%;
    height: 100%;
    aspect-ratio: 1;
  }
  .mini-item {
    display: flex;
    min-width: 0;
    min-height: 0;
  }
  .on-picture {
    background: var(--bg-secondary);
    color: var(--text-primary);
    border-radius: 12%;
  }
  /* The plain glyph: filled with the folder's colour, edged in the colour around it (3:1, as a mini tile's edge). */
  .mini-glyph :global(path) {
    fill: var(--glyph-fill);
    stroke: currentColor;
    stroke-width: 2px; /* about 1 px shows outside the fill (fix round 2, M-A) */
    paint-order: stroke;
    vector-effect: non-scaling-stroke;
  }
  .mini-glyph {
    display: none;
    width: 100%;
    height: 100%;
  }
  .mini-folder.plain .mini-glyph {
    display: flex;
  }
  @container mini (max-width: 17.99px) {
    .mini-shape,
    .mini-inside {
      display: none;
    }
    .mini-glyph {
      display: flex;
    }
  }
</style>
