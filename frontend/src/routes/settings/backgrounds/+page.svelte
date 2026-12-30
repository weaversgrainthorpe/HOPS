<script lang="ts">
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import PlaceBackgroundEditor from '#lib/components/admin/PlaceBackgroundEditor.svelte';
  import PictureList from '#lib/components/admin/PictureList.svelte';
  import PictureCategoryManager from '#lib/components/admin/PictureCategoryManager.svelte';
  import UploadButton from '#lib/components/shared/UploadButton.svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import ManageCategoriesButton from '#lib/components/admin/ManageCategoriesButton.svelte';
  import { BACKGROUND_UPLOAD_TYPES } from '#lib/backgrounds/backgroundManage.ts';
  import { openManageCategoriesFromAddress, clearManageCategoriesAddress } from '#lib/icons/manageCategoriesAddress.ts';
  import type { BackgroundPlaceRef } from '#lib/editor/reportActions.ts';
  import type { PictureList as List } from '#lib/generated/wire.ts';

  // Settings › Backgrounds, laid out and working as Settings › Icons does: THE one list of backgrounds
  // (PictureList, the background picker's too: one Search, Source, Category and Sort by over the built-in
  // backgrounds and yours, fully mixed), with Manage categories beside its upload buttons (THE Manage categories
  // dialog, Task 96: the same dialog, list, add form, Edit category dialog and delete flow as Settings › Icons).
  // Each background lists every dashboard, tab and folder whose background shows it, each with Locate and Edit…
  // (its background picker, saved straight to its dashboard). Every failure is shown on the page.

  let list = $state<PictureList | null>(null);
  let uploading = $state(false);
  let sources = $state<List['sources']>([]);

  // Edit… on a place's background: the picker is the page's (it outlives the row), and what it has to
  // say that isn't a plain success stays here until dismissed (never only a toast).
  let editingPlace = $state<{ ref: BackgroundPlaceRef; seq: number } | null>(null);
  let placeSeq = 0;
  let notices = $state<Array<{ id: number; text: string }>>([]);
  let noticeSeq = 0;
  const notice = (text: string) => (notices = [...notices, { id: ++noticeSeq, text }]);

  // THE Manage categories dialog: the button, or ?manage=categories (&category= marks one).
  let managing = $state<{ reveal: string } | null>(null);
  openManageCategoriesFromAddress((reveal) => (managing = { reveal }));
  // Closing it reads the backgrounds again, so the Category list and every background's category show a change.
  function closeManager() {
    managing = null;
    clearManageCategoriesAddress();
    void list?.reload();
  }

  /** A place's background Edit… saved: read where backgrounds are used again (a failed read throws, so the editor says so). */
  async function refreshAfterEdit() {
    await list?.refreshUsage();
  }
</script>

<!-- The page's actions sit in the title row, as on every Settings page (owner ruling, CA3-08). -->
<header class="section-header">
  <h2 class="section-title">Backgrounds</h2>
  <div class="section-actions" role="group" aria-label="Background actions">
    <UploadButton what="backgrounds" inputLabel="Choose backgrounds to upload" accept={BACKGROUND_UPLOAD_TYPES} {uploading} disabled={!sources.length} onfiles={(f) => list?.upload(f)} />
    <Button variant="secondary" icon="mdi:link-variant" onclick={() => list?.toggleFromAddress()} disabled={!sources.length}>From address</Button>
    <ManageCategoriesButton onclick={() => (managing = { reveal: '' })} />
  </div>
</header>
<p class="lede">
  Every background HOPS has, built-in and yours, in one list. Under each background are the dashboards, tabs and folders that use it,
  each with Locate and Edit…, so you can change them or delete one of your backgrounds safely.
</p>

{#each notices as n (n.id)}
  <div class="alert-error block page-notice" role="alert" data-page-notice>
    {n.text}
    <ActionButton action="dismiss" small onclick={() => (notices = notices.filter((x) => x.id !== n.id))} />
  </div>
{/each}

<PictureList
  kind="background"
  bind:this={list}
  bind:busyUploading={uploading}
  bind:sources
  actionsInTitleRow
  oneditplace={(ref) => (editingPlace = { ref, seq: ++placeSeq })}
/>

{#if managing}
  <PictureCategoryManager kind="background" reveal={managing.reveal} onclose={closeManager} />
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


<style>
  .block {
    margin-bottom: 1.75rem;
  }
</style>
