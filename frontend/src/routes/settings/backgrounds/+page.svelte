<script lang="ts">
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import PlaceBackgroundEditor from '$lib/components/admin/PlaceBackgroundEditor.svelte';
  import BackgroundList, { type Picture } from '$lib/components/admin/BackgroundList.svelte';
  import UploadButton from '$lib/components/shared/UploadButton.svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import ManageCategoriesButton from '$lib/components/admin/ManageCategoriesButton.svelte';
  import { BACKGROUND_UPLOAD_TYPES } from '$lib/backgrounds/backgroundManage';
  import CategoryManagerDialog from '$lib/components/admin/CategoryManagerDialog.svelte';
  import { openManageCategoriesFromAddress, clearManageCategoriesAddress } from '$lib/icons/manageCategoriesAddress';
  import CategoryDeleteDialog from '$lib/components/admin/CategoryDeleteDialog.svelte';
  import type { BackgroundPlaceRef } from '$lib/editor/reportActions';
  import { updateBackgroundCategory, deleteBackgroundCategory, type BackgroundCategory } from '$lib/utils/api';
  import { BACKGROUND_CATEGORIES } from '$lib/constants/backgrounds';
  import { addBackgroundCategory } from '$lib/backgrounds/backgroundCategories';
  import { sortedCategories } from '$lib/utils/categoryOrder';
  import {
    backgroundCategoryCounts,
    isBuiltinBackgroundCategory,
    userBackgroundCategories,
    BACKGROUND_FIRST_CATEGORY_IDS,
    UPLOADED_BACKGROUND_CATEGORY
  } from '$lib/backgrounds/backgroundManage';

  // Settings › Backgrounds, laid out and working as Settings › Icons does: THE picture list
  // (BackgroundList, the background picker's too: one Search, Category and Sort by over Your
  // backgrounds and the built-in ones, through the one picture search), with Manage categories beside
  // its upload buttons (THE Manage categories dialog, Task 96: the same dialog, list, add form, Edit
  // category dialog and delete flow as Settings › Icons). Each picture lists every
  // dashboard, tab and folder whose background shows it, each with Locate and Edit… (its background
  // picker, saved straight to its dashboard). Every failure is shown on the page; names are text only.

  let list = $state<BackgroundList | null>(null);
  let uploadingPictures = $state(false);
  let categories = $state<BackgroundCategory[]>([]);
  let mine = $state<Picture[]>([]);
  let listLoaded = $state(false);
  let listFailed = $state(false);
  let listError = $state('');

  // Edit… on a place's background: the picker is the page's (it outlives the row), and what it has to
  // say that isn't a plain success stays here until dismissed (never only a toast).
  let editingPlace = $state<{ ref: BackgroundPlaceRef; seq: number } | null>(null);
  let placeSeq = 0;
  let notices = $state<Array<{ id: number; text: string }>>([]);
  let noticeSeq = 0;
  const notice = (text: string) => (notices = [...notices, { id: ++noticeSeq, text }]);

  // Manage categories: the shared dialog and delete flow (Settings › Icons uses the same ones).
  let catDeleter = $state<CategoryDeleteDialog | null>(null);
  let catBusy = $state(false);

  let allCategories = $derived(categories.length ? categories : BACKGROUND_CATEGORIES);
  // Your categories: how many of your pictures each holds (built-in pictures are never in them).
  let myCategories = $derived(userBackgroundCategories(allCategories));
  let mineCounts = $derived(backgroundCategoryCounts(mine));
  let builtInCategories = $derived(sortedCategories(allCategories.filter((c) => isBuiltinBackgroundCategory(c.id)), BACKGROUND_FIRST_CATEGORY_IDS));

  // THE Manage categories dialog: the button, or ?manage=categories (&category= marks one).
  let managing = $state<{ reveal: string } | null>(null);
  openManageCategoriesFromAddress((reveal) => (managing = { reveal }));
  // Closing it reads the pictures again, so the Category filter and every picture's category show a
  // change at once; a failed read is said by the list's LoadError (Retry your backgrounds).
  function closeManager() {
    managing = null;
    clearManageCategoriesAddress();
    void list?.loadList();
  }

  const reloadList = async () => {
    await list?.loadList();
  };

  // Edit… (the one Edit category dialog): its name and its icon (optional: "" is No icon, Task 87).
  async function saveCategory(id: string, change: { name?: string; icon?: string }) {
    await updateBackgroundCategory(id, change);
    await reloadList();
  }

  const deleteCategory = (id: string, moveTo: string) => deleteBackgroundCategory(id, moveTo ? { moveTo } : {});

  /** A place's background Edit… saved: read where pictures are used again (a failed read is thrown, so the editor says so). */
  async function refreshAfterEdit() {
    await list?.refreshUsage();
  }
</script>

<!-- The page's actions sit in the title row, as on every Settings page (owner ruling, CA3-08). -->
<header class="section-header">
  <h2 class="section-title">Backgrounds</h2>
  <div class="section-actions" role="group" aria-label="Background actions">
    <UploadButton what="backgrounds" inputLabel="Choose backgrounds to upload" accept={BACKGROUND_UPLOAD_TYPES} uploading={uploadingPictures} disabled={!listLoaded} onfiles={(f) => list?.upload(f)} />
    <Button variant="secondary" icon="mdi:link-variant" onclick={() => list?.toggleFromAddress()} disabled={!listLoaded}>From address</Button>
    <ManageCategoriesButton onclick={() => (managing = { reveal: '' })} />
  </div>
</header>
<p class="lede">
  Your own backgrounds, then the ones that come with HOPS. Under each background are the dashboards, tabs and folders that use it,
  each with Locate and Edit…, so you can change them or delete a background safely.
</p>

{#each notices as n (n.id)}
  <div class="alert-error block page-notice" role="alert" data-page-notice>
    {n.text}
    <ActionButton action="dismiss" small onclick={() => (notices = notices.filter((x) => x.id !== n.id))} />
  </div>
{/each}

<BackgroundList
  bind:this={list}
  bind:categories
  bind:mine
  bind:loaded={listLoaded}
  bind:loadFailed={listFailed}
  bind:loadError={listError}
  bind:busyUploading={uploadingPictures}
  actionsInTitleRow
  oneditplace={(ref) => (editingPlace = { ref, seq: ++placeSeq })}
/>

{#if managing}
  <CategoryManagerDialog
    kind="background"
    categories={myCategories}
    takenNames={allCategories.map((c) => c.name)}
    counts={mineCounts}
    noun={{ one: 'background', many: 'backgrounds' }}
    loaded={listLoaded}
    loadFailed={listFailed}
    builtIns={builtInCategories}
    reveal={managing.reveal}
    busy={catBusy}
    create={addBackgroundCategory}
    reload={async () => {
      const problem = await list?.loadList();
      if (problem) throw new Error(problem);
    }}
    save={saveCategory}
    ondelete={(c) => void catDeleter?.remove(c, mineCounts.get(c.id) ?? 0)}
    onclose={closeManager}
    loadError={listError}
    onretry={() => list?.loadList()}
  />
{/if}

{#if editingPlace}
  {#key editingPlace.seq}
    {@const seq = editingPlace.seq}
    <!-- A replaced editor's late close (its open was still pending) must not close the newer picker. -->
    <PlaceBackgroundEditor
      place={editingPlace.ref}
      onchanged={refreshAfterEdit}
      onnotice={notice}
      onclose={() => {
        if (editingPlace?.seq === seq) editingPlace = null;
      }}
    />
  {/key}
{/if}

<CategoryDeleteDialog
  bind:this={catDeleter}
  bind:busy={catBusy}
  categories={allCategories}
  firstIds={BACKGROUND_FIRST_CATEGORY_IDS}
  headLabel="Your backgrounds"
  noun={{ one: 'background', many: 'backgrounds' }}
  kind="background category"
  defaultTarget={UPLOADED_BACKGROUND_CATEGORY}
  {deleteCategory}
  reload={reloadList}
  onDeleted={(c) => list?.categoryDeleted(c.id)}
/>


<style>
  .block {
    margin-bottom: 1.75rem;
  }
</style>
