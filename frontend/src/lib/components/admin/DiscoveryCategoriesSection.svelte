<script lang="ts">
  /**
   * Discovery's "Your categories" section (at the bottom of Settings › Discovery › Detectors): the
   * shared YourCategories section and CategoryDeleteDialog that Settings › Icons and Settings ›
   * Backgrounds use, given icons (the one icon editor) and what uses each category: detectors,
   * icon fingerprints and scan results (and how many of those are in the latest scan).
   *
   * A category in use is deleted only after choosing where its uses go (Other first); the server
   * moves every detector, fingerprint and scan result there in one go. The list is the shared
   * server-read one ($lib/settings/discoveryCategories), so every Category drop-down on the page
   * sees a change at once.
   */
  import { onMount } from 'svelte';
  import YourCategories from '$lib/components/admin/YourCategories.svelte';
  import CategoryDeleteDialog from '$lib/components/admin/CategoryDeleteDialog.svelte';
  import IconEditModal from '$lib/components/admin/IconEditModal.svelte';
  import { joinOneIcon, splitOneIcon } from '$lib/icons/oneIcon';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { createDiscoveryCategory, updateDiscoveryCategory, deleteDiscoveryCategory, type DiscoveryCategoryInfo } from '$lib/utils/api';
  import {
    discoveryCategories, loadDiscoveryCategories, categoryOptions, DISCOVERY_FIRST_CATEGORY_IDS, OTHER_CATEGORY
  } from '$lib/settings/discoveryCategories';
  import { sortedCategories } from '$lib/utils/categoryOrder';

  interface Props {
    /** After a category is added, renamed, re-iconned or deleted (the page re-reads what shows it). */
    onchanged?: () => void;
  }

  let { onchanged }: Props = $props();

  let deleter = $state<CategoryDeleteDialog | null>(null);
  let busy = $state(false);
  // Change icon…: the one icon editor, open on the category's icon; closing it gives the icon chosen.
  let picking = $state<{ icon: string; iconUrl: string; done: (icon: string | null) => void } | null>(null);

  onMount(() => {
    void loadDiscoveryCategories();
  });

  const cats = $derived($discoveryCategories);
  const asRow = (c: DiscoveryCategoryInfo) => ({ id: c.slug, name: c.name, icon: c.icon });
  const mine = $derived(sortedCategories(cats.list.filter((c) => !c.builtin).map(asRow), []));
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

  // Read the list again after a change; a failed read shows as LoadError above the section.
  async function changed() {
    await loadDiscoveryCategories();
    onchanged?.();
  }

  const pickIcon = (current: string) =>
    new Promise<string | null>((resolve) => {
      picking = { ...splitOneIcon(current), done: resolve };
    });

  /** The editor closed: its icon. A category always has one: an emptied box keeps the one it had (the editor says so). */
  function finishPick() {
    if (!picking) return;
    picking.done(joinOneIcon(picking.icon, picking.iconUrl) || null);
    picking = null;
  }

  async function create(name: string, icon: string) {
    await createDiscoveryCategory({ name, icon });
    await changed();
  }
  async function rename(id: string, name: string) {
    await updateDiscoveryCategory(id, { name });
    await changed();
  }
  async function changeIcon(id: string, icon: string) {
    await updateDiscoveryCategory(id, { icon });
    await changed();
  }
  const deleteCategory = (id: string, moveTo: string) => deleteDiscoveryCategory(id, moveTo ? { moveTo } : {});
</script>

<div id="your-categories">
  <!-- A list that couldn't be read is said above the detectors table (the page's), as on Fingerprints and scan results. -->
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
  <YourCategories
    categories={mine}
    takenNames={cats.list.map((c) => c.name)}
    counts={totals}
    noun={{ one: 'detector', many: 'detectors, fingerprints and scan results' }}
    loaded={cats.loaded}
    loadFailed={!!cats.error}
    hasBuiltIns={true}
    {busy}
    {create}
    {rename}
    ondelete={(c) => void deleter?.remove(c, totals.get(c.id) ?? 0, !!cats.usesError)}
    {pickIcon}
    defaultIcon="mdi:folder"
    {changeIcon}
    {countText}
    builtInWhere="Every category, built-in ones too, is in the Category list of each detector, icon fingerprint and scan result."
  />
</div>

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

{#if picking}
  {@const p = picking}
  <IconEditModal
    icon={p.icon}
    iconUrl={p.iconUrl}
    background={false}
    allowNone={false}
    onIconChange={(v) => (p.icon = v ?? '')}
    onIconUrlChange={(v) => (p.iconUrl = v ?? '')}
    onIconBgColorChange={() => {}}
    onClose={finishPick}
  />
{/if}
