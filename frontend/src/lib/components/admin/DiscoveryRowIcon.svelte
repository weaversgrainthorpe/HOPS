<script lang="ts">
  // A Discovery row's icon cell, the one way both pages draw it (a scan's results and Diagnostics; tenet 12): exactly
  // the icon the tile gets (the server's rule, rowIcon: Edit…'s choice, else the one HOPS found, else the site's own,
  // which only ever comes from HOPS itself, never the site's address, R1), at one size. No icon chosen is a dash; a
  // row with no picture to show draws HOPS's placeholder, muted, with the words saying why (rowIconWords) in its hover
  // card and for a screen reader. The page keeps which held pictures didn't load (notLoaded), as a new read resets it.
  import Icon from '@iconify/svelte';
  import OneIcon from '#lib/components/shared/OneIcon.svelte';
  import { hoverCard } from '#lib/utils/hoverCard.ts';
  import { heldPageIconAddress, type ShownResult } from '#lib/utils/api.ts';
  import type { PictureEntry } from '#lib/generated/wire.ts';
  import { rowIcon, rowIconWords, ROW_PLACEHOLDER_ICON } from '#lib/settings/discoveryRowTile.ts';

  /** The size of every row's icon, in pixels. */
  const SIZE = 24;

  let { row, icons, notLoaded, onNotLoaded }: {
    row: Pick<ShownResult, 'id' | 'icon' | 'pageIconUrl' | 'pageIconHeld' | 'edits'>;
    icons: readonly PictureEntry[];
    notLoaded: boolean;
    onNotLoaded: () => void;
  } = $props();

  const shown = $derived(rowIcon(row, icons));
  const words = $derived(rowIconWords(shown, notLoaded));
</script>

<td class="icon-cell" data-testid="row-icon" data-icon={shown.kind === 'pointer' ? shown.entry.ref : ''}>
  {#if words}
    {#if shown.kind === 'none'}
      <span class="no-icon" role="img" aria-label={words} use:hoverCard={{ name: words }}>—</span>
    {:else}
      <span class="placeholder" role="img" aria-label={words} use:hoverCard={{ name: words }}><Icon icon={ROW_PLACEHOLDER_ICON} width={SIZE} class="muted-icon" /></span>
    {/if}
  {:else if shown.kind === 'page'}
    <img src={heldPageIconAddress(row.id)} alt="" width={SIZE} height={SIZE} class="row-icon" data-testid="held-page-icon"
      onerror={onNotLoaded} />
  {:else if shown.kind === 'pointer'}
    <OneIcon icon={shown.entry} size={SIZE} />
  {/if}
</td>

<style>
  .icon-cell { width: 1%; padding: 0.4rem 0.5rem; vertical-align: middle; text-align: center; }
  .row-icon { width: 24px; height: 24px; object-fit: contain; display: block; margin: 0 auto; }
  .placeholder, .no-icon { display: inline-flex; color: var(--text-secondary); }
  /* Muted by the secondary text colour alone, no extra fading: it reads >= 3:1 in every theme preset (R10). */
  .icon-cell :global(.muted-icon) { color: var(--text-secondary); }
</style>
