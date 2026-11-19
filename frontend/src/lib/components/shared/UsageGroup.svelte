<script lang="ts">
  import Button from '$lib/components/shared/Button.svelte';
  import { errorReason } from '$lib/utils/errors';
  /**
   * THE group for one icon or background picture on Settings › Icons and Settings › Backgrounds, laid
   * out like a Duplicates group (Task 46, "Always listed"):
   *   - the heading row: the picture, the name on one line (cut with "…"; click it, or press Enter on
   *     it, for the whole name), a small line of details ending with where it is used, and the
   *     picture's own buttons on the right;
   *   - under it, always shown, one row per place that uses it (a tile: its icon, its name in bold, its
   *     path in small text, with the reports' Locate and Edit…; a dashboard, tab or folder: Locate, and
   *     on Settings › Backgrounds Edit… for its background, which the page opens: PlaceBackgroundEditor). More than
   *     PLACES_SHOWN: "Show all n".
   * Unknown usage (`places` null) says "where used: unknown" and lists nothing, never "not used".
   */
  import type { Snippet } from 'svelte';
  import type { HTMLLiAttributes } from 'svelte/elements';
  import ActionButton from './ActionButton.svelte';
  import SourceTag from './SourceTag.svelte';
  import { goto } from '$app/navigation';
  import type { RowChange } from '$lib/components/admin/ReportRowActions.svelte';
  import ReportRow from './ReportRow.svelte';
  import type { BackgroundPlaceRef } from '$lib/editor/reportActions';
  import { showOnDashboard } from '$lib/utils/showIt';
  import { dashboardHref } from '$lib/stores/config';
  import { toast } from '$lib/stores/toast';
  import { PLACES_SHOWN, type UsagePart, type UsagePlace } from '$lib/usage/places';

  interface Props extends Omit<HTMLLiAttributes, 'children'> {
    /** The whole name (tooltip, accessible name, and what Enter or a click shows). */
    name: string;
    /** The name as shown on one line (e.g. a hash cut to 8 characters); default `name`. */
    shownName?: string;
    /** The picture, drawn in the heading's thumbnail box. */
    thumb: Snippet;
    /** 'icon' is a square box; 'picture' is wider, cropped like a background. */
    thumbShape?: 'icon' | 'picture';
    /** The details before the usage part: category, file size, a source tag. */
    parts?: UsagePart[];
    /** The usage part when known: "used by 3 tiles" or "not used". */
    usedText: string;
    /** The places using it; null = unknown (the read failed or doesn't cover it). */
    places: UsagePlace[] | null;
    /** The last usage refresh failed: what is shown is from an earlier check. */
    stale?: boolean;
    /** The list's accessible name, e.g. "Where Plex is used". */
    placesLabel: string;
    /** The heading's own buttons (Edit…, Delete, Copy name). */
    actions?: Snippet;
    /** A place's Edit… or a place found gone: the page reads where things are used again. */
    onplacechanged?: (c: RowChange) => void | Promise<void>;
    /** Edit… on a dashboard's, tab's or folder's background (Settings › Backgrounds): the page opens its picker. */
    oneditplace?: (place: BackgroundPlaceRef) => void;
    /**
     * A picker's row (choose mode of the shared icon and picture lists): the details line still says
     * where it is used, but the places are not listed under it (Locate would leave the dialog).
     */
    compact?: boolean;
  }

  let {
    name, shownName, thumb, thumbShape = 'icon', parts = [], usedText, places, stale = false, placesLabel,
    actions, onplacechanged, oneditplace, compact = false, ...rest
  }: Props = $props();

  let nameOpen = $state(false);
  let showAll = $state(false);
  let listed = $derived(places && !showAll ? places.slice(0, PLACES_SHOWN) : (places ?? []));
  let usedPart = $derived(places ? `${usedText}${stale ? ' (may be out of date)' : ''}` : 'where used: unknown');

  function locate(p: UsagePlace) {
    if (p.locate) return showOnDashboard(p.locate);
    if (p.settingsHref) {
      const href = p.settingsHref;
      return goto(href).catch((e) => toast.error(`Couldn't open "${p.name}": ${errorReason(e)}`));
    }
    if (p.dashboardPath !== undefined) {
      goto(dashboardHref(p.dashboardPath)).catch((e) =>
        toast.error(`Couldn't open "${p.dashboardName ?? p.name}": ${errorReason(e)}`)
      );
    }
  }
</script>

<li class="report-group usage-group" {...rest}>
  <div class="head">
    <div class="thumb" class:picture={thumbShape === 'picture'}>{@render thumb()}</div>
    <div class="meta">
      <!-- The name on one line, cut with "…". Click it, or press Enter on it, to show the whole name
           wrapped; it is also the tooltip. -->
      <button
        type="button"
        class="name"
        aria-expanded={nameOpen}
        aria-label={name}
        title={name}
        onclick={() => (nameOpen = !nameOpen)}
      >{nameOpen ? name : (shownName ?? name)}</button>
      <!-- Each part starts with its dot; the clip hides the dot of whichever part starts a line, so a
           wrapped line never ends (or starts) with a lone "·" (Task 42). -->
      <div class="details-clip"><div class="details">
        {#each parts as p, i (i)}
          <span class="part"><span class="sep" aria-hidden="true">·</span>{#if p.kind === 'tag'}<SourceTag text={p.text} />{:else}<span
            class:problem={p.kind === 'problem'}>{p.text}</span>{/if}</span>
        {/each}
        <span class="part"><span class="sep" aria-hidden="true">·</span><span
          class="used" class:in-use={!!places?.length} class:unknown={!places} class:stale={!!places && stale} class:stale-data={!!places && stale}
          data-used>{usedPart}</span></span>
      </div></div>
    </div>
    {#if actions}<div class="actions">{@render actions()}</div>{/if}
  </div>

  {#if places && places.length > 0 && !compact}
    <ul class="report-rows places" class:stale-data={stale} aria-label={placesLabel}>
      {#each listed as p (p.key)}
        <!-- THE report row (Task 54): the same row as Duplicates and the other reports. -->
        <ReportRow
          detail
          name={p.name}
          path={p.path}
          tile={p.tile}
          icon={p.icon ?? ''}
          iconUrl={p.iconUrl ?? ''}
          glyph={p.kind === 'dashboard' ? 'mdi:view-dashboard-outline' : p.kind === 'tab' ? 'mdi:tab' : p.kind === 'folder' || p.kind === 'detector-category' || p.kind === 'icon-category' || p.kind === 'background-category' ? 'mdi:folder-outline' : p.kind === 'detector' ? 'mdi:radar' : p.kind === 'fingerprint' ? 'mdi:fingerprint' : 'mdi:card-outline'}
          deletable={false}
          label={p.name}
          onchanged={onplacechanged}
          actions={p.tile || !(p.locate || p.dashboardPath !== undefined || p.settingsHref || p.background) ? undefined : placeButtons}
          data-place={p.key}
          data-place-kind={p.kind}
        />
        {#snippet placeButtons()}
          {#if p.locate || p.dashboardPath !== undefined || p.settingsHref}
            <ActionButton action="locate" small ariaLabel={`Locate ${p.name}`} onclick={() => locate(p)} />
          {/if}
          {#if p.background && oneditplace}
            {@const ref = p.background}
            <ActionButton action="edit" small ariaLabel={`Edit ${p.name}`} data-place-edit onclick={() => oneditplace(ref)} />
          {/if}
        {/snippet}
      {/each}
    </ul>
    {#if places.length > PLACES_SHOWN}
      <Button variant="secondary" class="usage-more" aria-expanded={showAll} onclick={() => (showAll = !showAll)}
        >{showAll ? 'Show fewer' : `Show all ${places.length}`}</Button>
    {/if}
  {/if}
</li>

<style>
  /* The card is app.css .report-group (the Duplicates group); only its list-item look is reset here. */
  .usage-group {
    list-style: none;
    margin: 0;
  }

  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 0.75rem;
    min-width: 0;
  }

  .thumb {
    flex: none;
    width: 40px;
    height: 40px;
    display: flex;
    align-items: center;
    justify-content: center;
    border-radius: 0.4rem;
    overflow: hidden;
    background: var(--bg-tertiary);
    color: var(--text-primary);
  }

  .thumb.picture {
    width: 64px;
    border-radius: 0.3rem;
  }

  .thumb :global(img) {
    max-width: 32px;
    max-height: 32px;
    object-fit: contain;
  }

  .thumb.picture :global(img) {
    max-width: none;
    max-height: none;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  .meta {
    flex: 1 1 12rem;
    min-width: 0;
  }

  .name {
    display: block;
    max-width: 100%;
    margin: 0;
    padding: 0;
    border: 0;
    background: none;
    font: inherit;
    font-weight: 600;
    text-align: left;
    color: var(--text-primary);
    cursor: pointer;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .name:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .name[aria-expanded='true'] {
    white-space: normal;
    overflow-wrap: anywhere;
  }

  .details-clip {
    overflow: hidden;
    padding: 3px;
    margin: -3px;
  }

  .details {
    --sep: 1.1em;
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    row-gap: 0.1rem;
    margin-left: calc(-1 * var(--sep));
    font-size: var(--font-small);
    color: var(--text-secondary);
  }

  .part {
    display: inline-flex;
    align-items: baseline;
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .sep {
    flex: none;
    width: var(--sep);
    text-align: center;
  }

  .problem {
    color: var(--color-error-text);
  }

  .used.in-use {
    color: var(--text-primary);
  }

  .used.unknown,
  .used.stale {
    font-style: italic;
  }

  .actions {
    display: flex;
    gap: 0.5rem;
    margin-left: auto;
    flex-wrap: wrap;
    justify-content: flex-end;
  }

  /* The places: details of the picture above (owner ruling 2026-11-19), not more pictures: THE report rows in
     their detail form (small text, a small picture, small buttons), indented under the name, with no line or
     box of their own. */
  .places {
    margin: 0.25rem 0 0 calc(40px + 0.75rem);
    gap: 0.15rem;
  }
  .places > :global(li + li) {
    border-top: 0;
    padding-top: 0;
  }

  :global(.usage-more) {
    margin-top: 0.5rem;
  }
</style>
