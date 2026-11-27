<script lang="ts">
  /**
   * THE list of places that use an icon or a background picture (lib/usage/places.ts): one detail row
   * per place (THE report row, Task 54) with its buttons on the right, in one order:
   *   - a tile: the reports' Locate and Edit… (ReportRowActions: its tile editor, revision-checked save);
   *   - a dashboard, tab or folder: Locate, and Edit… for its background when the page opens a
   *     background picker for it (`oneditplace`, Settings › Backgrounds: PlaceBackgroundEditor);
   *   - a detector or category: Locate (its Settings page).
   * A place with nowhere to go has no buttons, never a dead one. More than PLACES_SHOWN: "Show all n".
   * UsageGroup lists its places with it, and so do Removed pictures and Check database's outside
   * pictures (Task 195).
   */
  import Button from '$lib/components/shared/Button.svelte';
  import { formatCount } from '$lib/utils/formatCount';
  import ActionButton from './ActionButton.svelte';
  import ReportRow from './ReportRow.svelte';
  import type { RowChange } from '$lib/components/admin/ReportRowActions.svelte';
  import type { BackgroundPlaceRef } from '$lib/editor/reportActions';
  import { goto } from '$app/navigation';
  import { showOnDashboard } from '$lib/utils/showIt';
  import { dashboardHref } from '$lib/stores/config';
  import { toast } from '$lib/stores/toast';
  import { errorReason } from '$lib/utils/errors';
  import { PLACES_SHOWN, type UsagePlace } from '$lib/usage/places';

  interface Props {
    places: UsagePlace[];
    /** The list's accessible name, e.g. "Where Plex is used". */
    placesLabel: string;
    /** The last usage refresh failed: what is shown is from an earlier check. */
    stale?: boolean;
    /** Indented under a group's picture (UsageGroup); false: flush with the text above it. */
    indent?: boolean;
    /** A place's Edit… or a place found gone: the page reads where things are used again. */
    onplacechanged?: (c: RowChange) => void | Promise<void>;
    /** Edit… on a dashboard's, tab's or folder's background (Settings › Backgrounds): the page opens its picker. */
    oneditplace?: (place: BackgroundPlaceRef) => void;
  }

  let { places, placesLabel, stale = false, indent = true, onplacechanged, oneditplace }: Props = $props();

  let showAll = $state(false);
  let listed = $derived(showAll ? places : places.slice(0, PLACES_SHOWN));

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

<ul class="report-rows places" class:indent class:stale-data={stale} aria-label={placesLabel}>
  {#each listed as p (p.key)}
    <!-- THE report row (Task 54): the same row as Duplicates and the other reports. -->
    <ReportRow
      detail
      name={p.name}
      path={p.path}
      tile={p.tile}
      icon={p.icon ?? ''}
      iconUrl={p.iconUrl ?? ''}
      glyph={p.kind === 'dashboard' ? 'mdi:view-dashboard-outline' : p.kind === 'tab' ? 'mdi:tab' : p.kind === 'folder' || p.kind === 'detector-category' || p.kind === 'icon-category' || p.kind === 'background-category' ? 'mdi:folder-outline' : p.kind === 'detector' || p.kind === 'discovery-result' ? 'mdi:radar' : p.kind === 'icon-library' || p.kind === 'background-list' ? 'mdi:image-outline' : 'mdi:card-outline'}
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
    >{showAll ? 'Show fewer' : `Show all ${formatCount(places.length)}`}</Button>
{/if}

<style>
  /* The places: details of the picture above (owner ruling 2026-11-19), not more pictures: THE report rows in
     their detail form (small text, a small picture, small buttons), indented under the name, with no line or
     box of their own. */
  .places {
    margin: 0.25rem 0 0;
    gap: 0.15rem;
  }
  .places.indent {
    margin-left: calc(40px + 0.75rem);
  }
  .places > :global(li + li) {
    border-top: 0;
    padding-top: 0;
  }

  :global(.usage-more) {
    margin-top: 0.5rem;
  }
</style>
