<script lang="ts">
  /**
   * A discovery Category field (the detector editor, the fingerprint dialog; the caller's own
   * <label for={id}> names it): the shared Category
   * drop-down (CategorySelect, Other first, then A–Z) filled from the server's list. When the value
   * is a category that no longer exists, Other is chosen and a note says so (saving then files it
   * under Other; nothing changes until then). A list that couldn't be read shows LoadError, never
   * an empty drop-down.
   */
  import { onMount } from 'svelte';
  import CategorySelect from '$lib/components/shared/CategorySelect.svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import ManageDiscoveryCategoriesLink from '$lib/components/admin/ManageDiscoveryCategoriesLink.svelte';
  import {
    discoveryCategories, loadDiscoveryCategories, categoryOptions, goneCategoryNote, DISCOVERY_FIRST_CATEGORY_IDS, OTHER_CATEGORY
  } from '$lib/settings/discoveryCategories';

  interface Props {
    id: string;
    value: string;
    /** Shows "Manage categories in Settings › Discovery › Detectors" under it. */
    manageLink?: boolean;
  }

  let { id, value = $bindable(), manageLink = false }: Props = $props();

  let gone = $state('');
  // The list is read afresh when the field opens (another tab may have added a category since):
  // until then nothing is shown, so a category is never called gone from an old copy of the list.
  let fresh = $state(false);

  onMount(async () => {
    const err = await loadDiscoveryCategories();
    fresh = !err;
  });

  async function retry() {
    fresh = !(await loadDiscoveryCategories());
  }

  $effect(() => {
    const cats = $discoveryCategories;
    if (fresh && cats.loaded && value && !cats.list.some((c) => c.slug === value)) {
      gone = value;
      value = OTHER_CATEGORY;
    }
  });
</script>

{#if fresh && $discoveryCategories.loaded}
  <div class="cat-field">
  <CategorySelect
    {id}
    categories={categoryOptions($discoveryCategories.list)}
    firstIds={DISCOVERY_FIRST_CATEGORY_IDS}
    bind:value
    aria-describedby={gone && value === OTHER_CATEGORY ? `${id}-gone` : undefined}
  />
  </div>
  {#if gone && value === OTHER_CATEGORY}
    <p class="hint gone" id={`${id}-gone`} data-testid="category-gone">{goneCategoryNote(gone)}</p>
  {/if}
{:else if $discoveryCategories.error}
  <LoadError what="the discovery categories" error={$discoveryCategories.error} retryLabel="Retry the discovery categories" onretry={retry} />
{:else}
  <p class="muted">Loading…</p>
{/if}
{#if manageLink}<ManageDiscoveryCategoriesLink newTab />{/if}

<style>
  .gone {
    margin: 0.25rem 0 0;
    font-size: 0.82rem;
    color: var(--text-secondary);
  }

  .cat-field :global(select) {
    width: 100%;
    box-sizing: border-box;
  }

  .muted {
    color: var(--text-secondary);
  }
</style>
