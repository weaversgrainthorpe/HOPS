<script lang="ts">
  import { formatCount } from '$lib/utils/formatCount';
  import { listIcons } from '@iconify/svelte';
  import PictureList from '$lib/components/admin/PictureList.svelte';
  import PictureCategoryManager from '$lib/components/admin/PictureCategoryManager.svelte';
  import UploadButton from '$lib/components/shared/UploadButton.svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import ManageCategoriesButton from '$lib/components/admin/ManageCategoriesButton.svelte';
  import { ICON_UPLOAD_TYPES } from '$lib/icons/iconManage';
  import { openManageCategoriesFromAddress, clearManageCategoriesAddress } from '$lib/icons/manageCategoriesAddress';
  import type { PictureList as List } from '$lib/generated/wire';

  // Settings › Icons: THE one list of icons (PictureList, the icon picker's too: one Search, Source, Category and
  // Sort by over every built-in icon and yours, fully mixed), with Upload icons, From address and Manage
  // categories in the title row (THE Manage categories dialog, Task 96, over the icon categories table), then
  // how many are built in (every one is kept inside HOPS, so it shows with or without the internet: Task 171).
  // Each icon says where it is used, worked out by the server from the dashboard tables; deleting one that is in
  // use lists those places first. Every failure is shown on the page; names are text only.

  let list = $state<PictureList | null>(null);
  let uploading = $state(false);
  let sources = $state<List['sources']>([]);
  // Why the list couldn't be read ('' when it was): the counts below then say they couldn't be worked out.
  let loadError = $state('');

  // THE Manage categories dialog: the button, or ?manage=categories (&category= marks one) on load or on a later
  // visit to this page (Locate in an in-use question, while already here).
  let managing = $state<{ reveal: string } | null>(null);
  openManageCategoriesFromAddress((reveal) => (managing = { reveal }));
  // Closing it reads the icons again, so the Category list and every icon's category show a change at once.
  function closeManager() {
    managing = null;
    clearManageCategoriesAddress();
    void list?.reload();
  }
  // The icons this page carries itself (HOPS's own screens' symbols), counted from what is registered.
  const bundledCount = listIcons('').length;
  // Each built-in set's count, as the list's Source counts them (none until the list is read).
  const countOf = (key: string) => sources.find((s) => s.key === key)?.count;
  const shipped = $derived(
    sources.length ? { app: countOf('app'), mdi: countOf('mdi'), simple: countOf('simple-icons'), fa: countOf('font-awesome'), iconoir: countOf('iconoir') } : null
  );
  // A set the answer doesn't count (one HOPS couldn't read is left out of the list) is said by name (R3.4 review B15).
  const SET_NAMES = { app: 'app icons', mdi: 'Material Design icons', simple: 'Simple Icons', fa: 'Font Awesome icons', iconoir: 'Iconoir icons' } as const;
  const uncounted = $derived(
    shipped ? (Object.keys(SET_NAMES) as (keyof typeof SET_NAMES)[]).filter((k) => shipped[k] === undefined).map((k) => SET_NAMES[k]) : []
  );
</script>

<!-- The page's actions sit in the title row, as on every Settings page (owner ruling, CA3-08). -->
<header class="section-header">
  <h2 class="section-title">Icons</h2>
  <div class="section-actions" role="group" aria-label="Icon actions">
    <UploadButton what="icons" inputLabel="Choose icon images to upload" accept={ICON_UPLOAD_TYPES} {uploading} disabled={!sources.length} onfiles={(f) => list?.upload(f)} />
    <Button variant="secondary" icon="mdi:link-variant" onclick={() => list?.toggleFromAddress()} disabled={!sources.length}>From address</Button>
    <ManageCategoriesButton onclick={() => (managing = { reveal: '' })} />
  </div>
</header>
<p class="lede">
  Every icon HOPS has, built-in and yours, in one list. Under each icon are the tiles, folders, tabs and dashboards that use it,
  each with Locate (and Edit… for a tile), so you can change them or delete one of your icons safely.
</p>

<PictureList kind="icon" bind:this={list} bind:busyUploading={uploading} bind:sources bind:loadError actionsInTitleRow />

{#if managing}
  <PictureCategoryManager kind="icon" reveal={managing.reveal} onclose={closeManager} />
{/if}

<!-- Owner finding (2026-12-09): "Working with no internet" sounded as if something were wrong with the internet; the
     section says the icons are all inside HOPS (one wording: Help, About and the docs say the same). -->
<section class="block note" aria-labelledby="inside-heading">
  <h3 id="inside-heading" class="sub-title">All icons are inside HOPS</h3>
  <p class="offline-note" data-testid="shipped-counts">
    {#if shipped && shipped.app !== undefined && shipped.mdi !== undefined && shipped.simple !== undefined && shipped.fa !== undefined && shipped.iconoir !== undefined}
      The built-in icons ({formatCount(shipped.app)} app icons, {formatCount(shipped.mdi)} Material Design icons, {formatCount(shipped.simple)} Simple Icons, {formatCount(shipped.fa)} Font Awesome icons and {formatCount(shipped.iconoir)} Iconoir icons) and your own icons are all kept inside HOPS, so they always show, with or without the internet. Icons can only be chosen from these sets.
    {:else}
      The built-in icons and your own icons are all kept inside HOPS, so they always show, with or without the internet{#if !shipped && loadError}, but the built-in icons couldn't be counted ({loadError}){:else if !shipped} (counting the built-in icons…){:else if uncounted.length}, but the number of {uncounted.join(' and ')} couldn't be counted{/if}. Icons can only be chosen from the sets that come with HOPS.
    {/if}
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
