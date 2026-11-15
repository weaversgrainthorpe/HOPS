<script lang="ts">
  /**
   * One item of a closed folder's preview, as a miniature of how it looks open in the folder
   * (layout/previewMini.ts): a tile as a mini tile (its colour, opacity, shape, icon at its icon opacity
   * and its status dot), a folder as a mini folder (its colour, shape and tab, and inside it its own icon
   * or its first items' icons). No names: the name is the miniature's accessible label and title.
   * Theme tokens only (the full tile's); the edge is the closed folder's text colour, so it keeps 3:1
   * against the folder it sits on in every preset.
   */
  import type { LayoutNode } from '$lib/types/layout';
  import { miniItem } from '$lib/layout/previewMini';
  import { iconSrc } from '$lib/utils/packagedIcon';
  import { FOLDER_ICON } from '$lib/layout/folderIcon';
  import ColoredIcon from '../ColoredIcon.svelte';
  import FolderShape from './FolderShape.svelte';
  import StatusIndicator from '../StatusIndicator.svelte';
  import ScriptComputerDot from '../ScriptComputerDot.svelte';

  interface Props {
    node: LayoutNode;
    dashboardId: string;
  }
  let { node, dashboardId }: Props = $props();
  const m = $derived(miniItem(node));
  /** The shape's nominal box: the SVG scales to the cell (it is square), so only the proportions count. */
  const BOX = 100;
</script>

{#snippet glyph(g: { icon?: string; iconUrl?: string }, colour?: string)}
  {#if g.iconUrl}
    <img src={iconSrc(g.iconUrl)} alt="" />
  {:else if g.icon}
    <ColoredIcon icon={g.icon} width="100%" color={colour} />
  {/if}
{/snippet}

{#if m.kind === 'tile'}
  <span
    class="mini mini-tile"
    class:coloured={m.fill !== null}
    role="img"
    aria-label={m.label}
    title={m.label}
    data-mini="tile"
    data-mini-id={m.id}
    style:--mini-text={m.text ?? undefined}
  >
    <span class="mini-bg" data-mini-bg style:background-color={m.fill ?? undefined} style:opacity={m.bgOpacity}></span>
    {#if m.glyph}
      <span class="mini-icon" data-mini-icon class:has-bg={m.iconBgColor} style:background-color={m.iconBgColor} style:opacity={m.iconOpacity}>
        {@render glyph(m.glyph)}
      </span>
    {/if}
    {#if m.dot === 'status'}
      <span class="mini-dot" data-mini-dot="status"><StatusIndicator entryId={m.id} /></span>
    {:else if m.dot === 'script' && dashboardId}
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
      <span class="mini-shape"><FolderShape look={m.look} variant="minimised" {dashboardId} widthPx={BOX} heightPx={BOX} /></span>
      <span class="mini-inside" style:opacity={m.iconOpacity}>
        {#if m.inside.kind === 'own'}
          <span class="mini-own" class:has-bg={m.inside.iconBgColor} style:background-color={m.inside.iconBgColor}>{@render glyph(m.inside.icon)}</span>
        {:else}
          <span class="mini-items" data-mini-items={m.inside.items.length}>
            {#each m.inside.items as it (it.id)}<span class="mini-item">{@render glyph(it)}</span>{/each}
          </span>
        {/if}
      </span>
    {/if}
    <!-- The plain glyph in the folder's own colour: an empty folder, and any folder in a cell too small for more. -->
    <span class="mini-glyph" data-mini-glyph><ColoredIcon icon={FOLDER_ICON} width="100%" color={m.glyphColour} /></span>
  </span>
{/if}

<style>
  /* A size container: the dot and a folder's detail drop at the smallest sizes (previewMini's limits). */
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
  .mini img,
  .mini :global(svg) {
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
  @container mini (max-width: 15.99px) {
    .mini-dot {
      display: none;
    }
  }
  .mini-shape {
    position: absolute;
    inset: 0;
    z-index: -1;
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
