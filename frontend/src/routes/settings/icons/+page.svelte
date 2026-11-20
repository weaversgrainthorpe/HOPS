<script lang="ts">
  import { formatCount } from '$lib/utils/formatCount';
  import { listIcons } from '@iconify/svelte';
  import IconList from '$lib/components/admin/IconList.svelte';
  import CategoryManagerDialog from '$lib/components/admin/CategoryManagerDialog.svelte';
  import { addIconCategory, loadIconLibrary, reloadIconLibrary, saveIconCategory, iconLibrary } from '$lib/icons/iconLibrary';
  import { openManageCategoriesFromAddress, clearManageCategoriesAddress } from '$lib/icons/manageCategoriesAddress';
  import { sortedCategories } from '$lib/utils/categoryOrder';
  import { errorReason } from '$lib/utils/errors';
  import { categoryCounts, userCategories } from '$lib/icons/iconManage';
  import { builtInIcons } from '$lib/icons/builtInIcons';
  import { packagedCounts } from '$lib/icons/packagedIcons';

  // Settings › Icons: THE icon list (IconList, the icon picker's too: one Search, Category and Sort by
  // over Your icons and the built-in icons, through the one icon search), with Manage categories beside
  // Upload icons and From address (THE Manage categories dialog, Task 96), then what works offline.
  // Each icon says where it is used, computed by the server from the stored dashboards; deleting one
  // that is in use lists those places first. Every failure is shown on the page; names are text only.

  let list = $state<IconList | null>(null);
  let catBusy = $state(false);

  let lib = $derived($iconLibrary);
  let built = $derived($builtInIcons);
  let loadFailed = $derived(lib.state === 'failed');
  let loaded = $derived(lib.loadedAt !== null);
  let counts = $derived(categoryCounts(lib.icons));
  let mine = $derived(userCategories(lib.categories));
  let builtIns = $derived(sortedCategories(lib.categories.filter((c) => c.isPreset)));

  // THE Manage categories dialog: the button, or ?manage=categories (&category= marks one) on load or on
  // a later visit to this page (Locate in an in-use question, while already here).
  let managing = $state<{ reveal: string } | null>(null);
  openManageCategoriesFromAddress((reveal) => (managing = { reveal }));
  // Closing it reads the icons again, so the Category filter and every icon's category show a change at
  // once; a failed read is said by the icon list's LoadError (Retry the icons).
  function closeManager() {
    managing = null;
    clearManageCategoriesAddress();
    void loadIconLibrary();
  }
  // The offline Iconify bundle, counted from what is registered in this page.
  const bundledCounts = packagedCounts(listIcons(''));
  const bundledCount = bundledCounts.total;
</script>

<header class="section-header">
  <h2 class="section-title">Icons</h2>
</header>
<p class="lede">
  Your own icons, then the icons that come with HOPS. Under each icon are the tiles, folders, tabs and dashboards that use it,
  each with Locate (and Edit… for a tile), so you can change them or delete an icon safely.
</p>

<IconList bind:this={list} bind:categoryBusy={catBusy} onmanagecategories={() => (managing = { reveal: '' })} />

{#if managing}
  <CategoryManagerDialog
    kind="icon"
    categories={mine}
    takenNames={lib.categories.map((c) => c.name)}
    {counts}
    noun={{ one: 'icon', many: 'icons' }}
    {loaded}
    {loadFailed}
    {builtIns}
    reveal={managing.reveal}
    busy={catBusy}
    create={(name) => addIconCategory(name, lib.categories)}
    reload={reloadIconLibrary}
    save={saveIconCategory}
    ondelete={(c) => list?.removeCategory(c as (typeof mine)[number])}
    onclose={closeManager}
    loadError={loadFailed ? errorReason(lib.error) : ''}
    onretry={loadIconLibrary}
  />
{/if}

<section class="block note" aria-labelledby="offline-heading">
  <h3 id="offline-heading" class="sub-title">Offline</h3>
  <p class="offline-note" data-testid="shipped-counts">
    Built-in icons:
    {#if built.info}{formatCount(built.info.dashboardCount)} Dashboard Icons (including light and dark variants of some logos), served by this HOPS server;
      {formatCount(built.info.presetRows)} in the Icon library;{:else if built.infoError}Dashboard Icons and the Icon library: couldn't be counted ({built.infoError});{:else}Dashboard Icons and the Icon library: counting…;{/if}
    {#if bundledCount > 0}{formatCount(bundledCount)} Iconify icons in the offline bundle ({formatCount(bundledCounts.mdi)} Material Design, {formatCount(bundledCounts['simple-icons'])} Simple Icons).{:else}Iconify icons in the offline bundle: couldn't be counted.{/if}
  </p>
  <p class="offline-note">
    Dashboard Icons and the offline bundle draw with no internet connection; uploaded icons are stored on this HOPS server. Any other
    Iconify name, including an icon from the Icon library that is not in the offline bundle, is fetched from the internet when first used.
  </p>
  {#if bundledCount === 0}
    <p class="field-error" role="alert">The offline icon set is not loaded in this page, so interface icons need the internet. Reload the page; if it stays, the HOPS build is incomplete.</p>
  {/if}
</section>


<style>
  .block {
    margin-bottom: 1.75rem;
  }

  .offline-note {
    margin: 0 0 0.4rem;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }
</style>
