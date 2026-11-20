<script lang="ts">
  /**
   * Discovery's Manage categories dialog (Settings › Discovery › Detectors' Manage categories button, or
   * ?manage=categories, owner ruling Task 96): THE CategoryManagerDialog and CategoryDeleteDialog that
   * Settings › Icons and Settings › Backgrounds use (the same dialog, owner ruling Task 74: only the data
   * differs; every category can have its own icon (optional), owner rulings AI3, Task 82 and Task 87),
   * given what uses each category: detectors, icon fingerprints and scan results (and how many of those
   * are in the latest scan).
   *
   * A category in use is deleted only after choosing where its uses go (Other first); the server
   * moves every detector, fingerprint and scan result there in one go. The list is the shared
   * server-read one ($lib/settings/discoveryCategories), so every Category drop-down on the page
   * sees a change at once.
   */
  import { onMount } from 'svelte';
  import CategoryManagerDialog from '$lib/components/admin/CategoryManagerDialog.svelte';
  import CategoryDeleteDialog from '$lib/components/admin/CategoryDeleteDialog.svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { createDiscoveryCategory, updateDiscoveryCategory, deleteDiscoveryCategory, type DiscoveryCategoryInfo } from '$lib/utils/api';
  import {
    discoveryCategories, loadDiscoveryCategories, categoryOptions, DISCOVERY_FIRST_CATEGORY_IDS, OTHER_CATEGORY
  } from '$lib/settings/discoveryCategories';
  import { sortedCategories } from '$lib/utils/categoryOrder';

  interface Props {
    /** After a category is added, renamed, re-iconned or deleted (the page re-reads what shows it). */
    onchanged?: () => void;
    /** A category to mark (the address's `&category=`). */
    reveal?: string;
    /** The dialog's ×. */
    onclose: () => void;
  }

  let { onchanged, reveal = '', onclose }: Props = $props();

  let deleter = $state<CategoryDeleteDialog | null>(null);
  let busy = $state(false);

  onMount(() => {
    void loadDiscoveryCategories();
  });

  const cats = $derived($discoveryCategories);
  const asRow = (c: DiscoveryCategoryInfo) => ({ id: c.slug, name: c.name, icon: c.icon });
  const mine = $derived(sortedCategories(cats.list.filter((c) => !c.builtin).map(asRow), []));
  const builtIns = $derived(sortedCategories(cats.list.filter((c) => c.builtin).map(asRow), DISCOVERY_FIRST_CATEGORY_IDS));
  const bySlug = $derived(new Map(cats.list.map((c) => [c.slug, c])));
  // Everything a delete would have to move (results in every scan).
  const totals = $derived(new Map(cats.list.map((c) => [c.slug, c.uses.detectors + c.uses.fingerprints + c.uses.results])));

  const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
  function countText(c: { id: string }): string {
    if (cats.usesError) return 'uses unknown';
    const u = bySlug.get(c.id)?.uses;
    if (!u) return 'uses unknown';
    // The scan results a delete would move (every scan's), and how many are in the latest scan when
    // that differs, so the row never says less than the delete then asks about.
    const results = plural(u.results, 'scan result', 'scan results') + (u.results !== u.latestResults ? ` (${u.latestResults} in the latest scan)` : '');
    return `${plural(u.detectors, 'detector', 'detectors')} · ${plural(u.fingerprints, 'fingerprint', 'fingerprints')} · ${results}`;
  }

  function describeUses(c: { id: string; name: string }, count: number): string {
    const u = bySlug.get(c.id)?.uses;
    const parts: string[] = [];
    if (u && u.detectors + u.fingerprints + u.results === count) {
      if (u.detectors) parts.push(plural(u.detectors, 'detector', 'detectors'));
      if (u.fingerprints) parts.push(plural(u.fingerprints, 'icon fingerprint', 'icon fingerprints'));
      if (u.results) parts.push(plural(u.results, 'scan result', 'scan results') + ' (from every scan)');
    }
    const what = parts.length ? parts.join(', ').replace(/, ([^,]*)$/, ' and $1') : plural(count, 'detector, fingerprint or scan result', 'detectors, fingerprints and scan results');
    return `"${c.name}" is used by ${what}. They are never deleted with their category: choose where they go.`;
  }

  // Read the list again after a change; a failed read shows as the page's LoadError (the discovery categories).
  async function changed() {
    await loadDiscoveryCategories();
    onchanged?.();
  }


  // A category can have its own icon (optional, Task 87): a new one starts with none, and Edit… (opened
  // straight after Add category) can give it one. Resolves to the new category's id (its slug).
  async function create(name: string): Promise<string> {
    const made = await createDiscoveryCategory({ name, icon: '' });
    return made.slug;
  }
  // After Add category: read the list again; a failed read throws, so the form says the category was
  // added but the list couldn't be reloaded (Task 85 fix round 1).
  async function reload() {
    const problem = await loadDiscoveryCategories();
    onchanged?.();
    if (problem) throw new Error(problem);
  }
  async function save(id: string, change: { name?: string; icon?: string }) {
    await updateDiscoveryCategory(id, change);
    await changed();
  }
  const deleteCategory = (id: string, moveTo: string) => deleteDiscoveryCategory(id, moveTo ? { moveTo } : {});
</script>

<CategoryManagerDialog
  kind="detector"
  categories={mine}
  takenNames={cats.list.map((c) => c.name)}
  counts={totals}
  noun={{ one: 'detector', many: 'detectors, fingerprints and scan results' }}
  loaded={cats.loaded}
  loadFailed={!!cats.error}
  {builtIns}
  {reveal}
  {busy}
  {create}
  {reload}
  {save}
  ondelete={(c) => void deleter?.remove(c, totals.get(c.id) ?? 0, !!cats.usesError)}
  {countText}
  {onclose}
  loadError={cats.error}
  onretry={loadDiscoveryCategories}
>
  {#snippet notice()}
    <!-- What uses each category couldn't be read: said above the list, as on Fingerprints and scan results. -->
    {#if cats.usesError}
      <LoadError
        what="what uses each category"
        error={cats.usesError}
        whole
        note="The counts below are unknown; a delete still asks where the uses go."
        retryLabel="Retry what uses each category"
        onretry={loadDiscoveryCategories}
      />
    {/if}
  {/snippet}
</CategoryManagerDialog>

<CategoryDeleteDialog
  bind:this={deleter}
  bind:busy
  categories={categoryOptions(cats.list)}
  firstIds={DISCOVERY_FIRST_CATEGORY_IDS}
  noun={{ one: 'use', many: 'uses' }}
  kind="discovery category"
  defaultTarget={OTHER_CATEGORY}
  {deleteCategory}
  reload={changed}
  describe={describeUses}
  words={{ move: 'Move them and delete', field: 'Move what uses it to', empty: "This category isn't used yet.", moved: 'what used it' }}
/>

