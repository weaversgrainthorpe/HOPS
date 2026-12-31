<script lang="ts">
  /**
   * Discovery's Manage categories dialog (Settings › Discovery › Detectors' Manage categories button, or
   * ?manage=categories, owner ruling Task 96): THE CategoryManagerDialog and CategoryDeleteDialog that
   * Settings › Icons and Settings › Backgrounds use (the same dialog, owner ruling Task 74: only the data
   * differs; every category can have its own icon (optional), owner rulings AI3, Task 82 and Task 87),
   * given what uses each category: detectors and scan results (and how many of those
   * are in the latest scan).
   *
   * Each category's icon is a pointer with its entry (the Discovery categories are on the tables since phase 3.7b
   * b13), drawn and edited as the Icons and Backgrounds categories' are.
   *
   * A category in use is deleted only after choosing where its uses go (Other first); the server
   * moves every detector and scan result there in one go. The list is the shared
   * server-read one (#lib/settings/discoveryCategories), so every Category drop-down on the page
   * sees a change at once.
   */
  import { onMount } from 'svelte';
  import CategoryManagerDialog from '#lib/components/admin/CategoryManagerDialog.svelte';
  import CategoryDeleteDialog from '#lib/components/admin/CategoryDeleteDialog.svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import { createDiscoveryCategory, updateDiscoveryCategory, deleteDiscoveryCategory, type ListedDiscoveryCategory } from '#lib/utils/api.ts';
  import {
    discoveryCategories, loadDiscoveryCategories, categoryOptions, categoryUsesText, DISCOVERY_FIRST_CATEGORY_IDS, OTHER_CATEGORY
  } from '#lib/settings/discoveryCategories.ts';
  import { sortedCategories } from '#lib/utils/categoryOrder.ts';
  import { countWords } from '#lib/utils/formatCount.ts';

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
  // A category as the list draws it: its ref, its name, and its icon as the draft entry it is.
  const asRow = (c: ListedDiscoveryCategory) => ({ id: c.ref, name: c.name, entry: c.icon });
  const mine = $derived(sortedCategories(cats.list.filter((c) => !c.builtIn).map(asRow), []));
  const builtIns = $derived(sortedCategories(cats.list.filter((c) => c.builtIn).map(asRow), DISCOVERY_FIRST_CATEGORY_IDS));
  const byRef = $derived(new Map(cats.list.map((c) => [c.ref, c])));
  // Everything a delete would have to move (its detectors and the latest scan's results); 0 when not known (the
  // delete is then told the count is unknown).
  const totals = $derived(new Map(cats.list.map((c) => [c.ref, c.uses ? c.uses.detectors + c.uses.results : 0])));

  function countText(c: { id: string }): string {
    return categoryUsesText(byRef.get(c.id)?.uses);
  }

  function describeUses(c: { id: string; name: string }, count: number): string {
    const u = byRef.get(c.id)?.uses;
    const parts: string[] = [];
    if (u && u.detectors + u.results === count) {
      if (u.detectors) parts.push(countWords(u.detectors, 'detector', 'detectors'));
      if (u.results) parts.push(countWords(u.results, 'scan result', 'scan results') + ' (in the latest scan)');
    }
    const what = parts.length ? parts.join(', ').replace(/, ([^,]*)$/, ' and $1') : countWords(count, 'detector or scan result', 'detectors and scan results');
    return `"${c.name}" is used by ${what}. They are never deleted with their category: choose where they go.`;
  }

  // Read the list again after a delete; a failed read shows as the page's LoadError (the discovery categories).
  async function changed() {
    await loadDiscoveryCategories();
    onchanged?.();
  }


  // A category can have its own icon (optional, Task 87): a new one starts with none, and Edit… (opened
  // straight after Add category) can give it one. Resolves to the new category's id (its ref).
  const create = (name: string): Promise<string> => createDiscoveryCategory({ name });
  // After Add category or Edit…'s Save: read the list again; a failed read throws, so the form or the dialog says the
  // category was added or saved but the list couldn't be reloaded (Task 85 fix round 1).
  async function reload() {
    const problem = await loadDiscoveryCategories();
    onchanged?.();
    if (problem) throw new Error(problem);
  }
  async function save(id: string, change: { name?: string; icon?: string }) {
    await updateDiscoveryCategory(id, change);
  }
  const deleteCategory = async (id: string, moveTo: string) => {
    await deleteDiscoveryCategory(id, moveTo ? { moveTo } : {});
  };
</script>

<CategoryManagerDialog
  kind="detector"
  categories={mine}
  takenNames={cats.list.map((c) => c.name)}
  counts={totals}
  noun={{ one: 'use', many: 'uses' }}
  loaded={cats.loaded}
  loadFailed={!!cats.error}
  {builtIns}
  {reveal}
  {busy}
  {create}
  {reload}
  {save}
  ondelete={(c) => void deleter?.remove(c, totals.get(c.id) ?? 0, !byRef.get(c.id)?.uses)}
  {countText}
  {onclose}
  loadError={cats.error}
  onretry={loadDiscoveryCategories}
>
  {#snippet notice()}
    <!-- What uses each category couldn't be read: said above the list, as on scan results. -->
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

