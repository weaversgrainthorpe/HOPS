<script lang="ts">
  /**
   * THE report row (Task 54, audit L1): one tile (or a dashboard, tab or folder) in a list, laid out
   * like a Duplicates row. Dead links, Check all links now, Duplicates, Blocked status checks and the
   * place rows of Settings › Icons and Settings › Backgrounds (UsageGroup) all use it:
   *   - `lead`, when given: what goes before the picture (Duplicates' Keep radio, Check all links'
   *     tick box or its Watched / Deleted / Not watchable badge);
   *   - the picture: the tile's own icon (given, or looked up in the dashboards by `tile`), else
   *     `glyph`, the kind's glyph;
   *   - the name in bold, the path (reportPath: "Home › Main › Media") in small text under it;
   *   - `children`: the row's own detail lines (class "detail" for small grey text, "note" for a
   *     warning-coloured "this changed" line);
   *   - on the right, the reports' row buttons (ReportRowActions) for `tile`, or the `actions`
   *     snippet. Narrow, they wrap under the path.
   * The rows sit in a `<ul class="report-rows">` (app.css), inside a `.report-group` card.
   * `detail`: a detail row of the card above it (the places that use an icon or a background, UsageGroup:
   * owner ruling 2026-11-19): one small line, its path ending in its name, a small picture, small buttons.
   */
  import type { Snippet } from 'svelte';
  import type { HTMLLiAttributes } from 'svelte/elements';
  import Icon from '@iconify/svelte';
  import { config } from '$lib/stores/config';
  import { named } from '$lib/utils/untitled';
  import { iconSrc, chosenIconOnError } from '$lib/utils/packagedIcon';
  import { themeBackdrop } from '$lib/stores/themeBackdrop';
  import { tileIconIn, type ReportTile } from '$lib/editor/reportActions';
  import ReportRowActions, { type RowChange } from '$lib/components/admin/ReportRowActions.svelte';

  interface Props extends Omit<HTMLLiAttributes, 'children'> {
    /** The name shown in bold ('' is said as "Untitled", named). */
    name: string;
    /** The path line under the name. */
    path: string;
    /** The tile: its row buttons (unless `actions` is given), and its icon when `icon`/`iconUrl` aren't. */
    tile?: ReportTile;
    /** The picture: an Iconify name, or an image address. Neither given: the tile's own, from the dashboards. */
    icon?: string;
    iconUrl?: string;
    /** The glyph when there is no picture (a dashboard, tab or folder; a tile without an icon). */
    glyph?: string;
    /** ReportRowActions' own props, for `tile`. */
    address?: string;
    gone?: string;
    onchanged?: (c: RowChange) => void | Promise<void>;
    deletable?: boolean;
    label?: string;
    /** The lead control's label: clicking anywhere on the name or path chooses it (Duplicates' Keep). */
    labelled?: boolean;
    /** A warning-coloured mark down the row's left edge (Blocked status checks: a wrong-typed setting). */
    warn?: boolean;
    /** Faded: the tile was deleted since the list was made. */
    faded?: boolean;
    /** A detail row: small text, the path and name on one line ("Weavers › Main › Home Automation"), a small picture, small buttons. */
    detail?: boolean;
    lead?: Snippet;
    children?: Snippet;
    actions?: Snippet;
  }

  let {
    name, path, tile, icon, iconUrl, glyph = 'mdi:card-outline', address, gone, onchanged, deletable, label,
    labelled = false, warn = false, faded = false, detail = false, lead, children, actions, class: cls = '', ...rest
  }: Props = $props();

  const own = $derived(
    icon !== undefined || iconUrl !== undefined || !tile ? { icon, iconUrl } : tileIconIn($config, tile.dashboardId, tile.id)
  );
</script>

{#snippet body()}
  {#if lead}{@render lead()}{/if}
  {@const px = detail ? 14 : 20}
  <span class="row-pic" aria-hidden="true">
    {#if own.iconUrl}<img use:chosenIconOnError={own.iconUrl} src={iconSrc(own.iconUrl, $themeBackdrop)} alt="" width={px} height={px} />{:else}<Icon
        icon={own.icon || glyph} width={px} height={px} />{/if}
  </span>
  <span class="text">
    {#if detail}
      <span class="detail-line">{#if path}<span class="path">{path}</span>{' › '}{/if}<span class="row-name">{named(name)}</span></span>
    {:else}
      <span class="row-name">{named(name)}</span>
      <span class="path">{path}</span>
    {/if}
    {#if children}{@render children()}{/if}
  </span>
{/snippet}

<li class="report-row {cls}" class:warn class:faded class:detail {...rest}>
  {#if labelled}
    <label class="what">{@render body()}</label>
  {:else}
    <div class="what">{@render body()}</div>
  {/if}
  {#if actions}
    <div class="btns">{@render actions()}</div>
  {:else if tile}
    <ReportRowActions {tile} {address} {gone} {onchanged} {deletable} {label} small={detail} />
  {/if}
</li>

<style>
  .report-row {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem 0.75rem;
    justify-content: space-between;
    align-items: flex-start;
    min-width: 0;
  }
  .report-row.warn {
    border-left: 3px solid var(--color-warning);
    padding-left: 0.4rem;
  }
  .report-row.faded {
    opacity: 0.85;
  }
  .what {
    display: flex;
    gap: 0.5rem;
    align-items: flex-start;
    min-width: 0;
    flex: 1 1 18rem;
  }
  label.what {
    cursor: pointer;
  }
  .what :global(input[type='radio']),
  .what :global(input[type='checkbox']) {
    margin-top: 0.25rem;
    flex: none;
  }
  .row-pic {
    flex: none;
    display: inline-flex;
    width: 20px;
    height: 20px;
    margin-top: 0.1rem;
    color: var(--text-secondary);
  }
  .row-pic img {
    object-fit: contain;
  }
  .text {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .row-name {
    font-weight: 600;
    color: var(--text-primary);
    overflow-wrap: anywhere;
  }
  .path {
    color: var(--text-secondary);
    font-size: var(--font-small);
    overflow-wrap: anywhere;
  }
  .text :global(.detail) {
    color: var(--text-secondary);
    font-size: var(--font-small);
    overflow-wrap: anywhere;
  }
  .text :global(.detail code) {
    font-size: var(--font-tiny);
  }
  .text :global(.note) {
    font-size: var(--font-small);
    color: var(--color-warning);
    overflow-wrap: anywhere;
  }
  /* A detail row: one small line, a small picture, the name in the line's own weight (not bold). */
  .report-row.detail {
    align-items: center;
    gap: 0.25rem 0.5rem;
  }
  .report-row.detail .what {
    align-items: center;
    gap: 0.4rem;
  }
  .report-row.detail .row-pic {
    width: 14px;
    height: 14px;
    margin-top: 0;
  }
  .detail-line {
    color: var(--text-secondary);
    font-size: var(--font-small);
    overflow-wrap: anywhere;
  }
  .detail-line .row-name {
    font-weight: inherit;
    color: var(--text-primary);
  }
  .btns {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
    justify-content: flex-end;
  }
</style>
