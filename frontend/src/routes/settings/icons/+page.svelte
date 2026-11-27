<script lang="ts">
  import { formatCount } from '$lib/utils/formatCount';
  import { listIcons } from '@iconify/svelte';
  import IconList from '$lib/components/admin/IconList.svelte';
  import UploadButton from '$lib/components/shared/UploadButton.svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import ManageCategoriesButton from '$lib/components/admin/ManageCategoriesButton.svelte';
  import { ICON_UPLOAD_TYPES } from '$lib/icons/iconManage';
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
  // Upload icons and From address (THE Manage categories dialog, Task 96), then how many are built in
  // (every one works with no internet: HOPS keeps them all, Task 171).
  // Each icon says where it is used, computed by the server from the stored dashboards; deleting one
  // that is in use lists those places first. Every failure is shown on the page; names are text only.

  let list = $state<IconList | null>(null);
  let uploadingIcons = $state(false);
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
  // The icons this page carries itself (HOPS's own screens' symbols), counted from what is registered.
  const bundledCount = packagedCounts(listIcons('')).total;
  // Every built-in Material Design and Simple Icons name, counted from the full name lists (as the
  // Source buttons count them); null until they are read.
  let setCounts = $derived(built.names ? packagedCounts(built.names) : null);
</script>

<!-- The page's actions sit in the title row, as on every Settings page (owner ruling, CA3-08). -->
<header class="section-header">
  <h2 class="section-title">Icons</h2>
  <div class="section-actions" role="group" aria-label="Icon actions">
    <UploadButton what="icons" inputLabel="Choose icon images to upload" accept={ICON_UPLOAD_TYPES} uploading={uploadingIcons} disabled={!loaded} onfiles={(f) => list?.upload(f)} />
    <Button variant="secondary" icon="mdi:link-variant" onclick={() => list?.toggleFromAddress()} disabled={!loaded}>From address</Button>
    <ManageCategoriesButton onclick={() => (managing = { reveal: '' })} />
  </div>
</header>
<p class="lede">
  Your own icons, then the icons that come with HOPS. Under each icon are the tiles, folders, tabs and dashboards that use it,
  each with Locate (and Edit… for a tile), so you can change them or delete an icon safely.
</p>

<IconList bind:this={list} bind:categoryBusy={catBusy} bind:busyUploading={uploadingIcons} actionsInTitleRow />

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
  <h3 id="offline-heading" class="sub-title">Working with no internet</h3>
  <p class="offline-note" data-testid="shipped-counts">
    {#if built.info && setCounts}
      The built-in icons ({formatCount(built.info.dashboardCount)} app icons, {formatCount(setCounts.mdi)} Material Design icons, {formatCount(setCounts['simple-icons'])} Simple Icons and {formatCount(built.info.fontAwesomeCount)} Font Awesome icons) all work with no internet.
    {:else}
      Every built-in icon works with no internet{#if built.infoError}, but the app icons couldn't be counted ({built.infoError}){:else if !built.info} (counting the app icons…){/if}{#if built.namesState === 'failed'}; the Material Design and Simple Icons couldn't be counted ({built.namesError}){:else if !setCounts} (counting the Material Design and Simple Icons…){/if}.
    {/if}
    Your own icons are kept in HOPS too. Names from other icon sets can't be used.
  </p>
  {#if bundledCount === 0}
    <p class="field-error" role="alert">HOPS's own symbols didn't load with this page, so each is fetched from HOPS as it shows and may appear slowly. Reload the page. If this stays, reinstall HOPS the way you installed it.</p>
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
