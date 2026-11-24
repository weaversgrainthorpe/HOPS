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
  import { onMount } from 'svelte';
  import { copyBackgroundsIntoHops, getBackgroundWebAddresses, type BackgroundWebAddress } from '$lib/utils/api';
  import { NOT_COPIED, notCopiedText, notTriedWords, notCopiedHint, usedByLine } from '$lib/backgrounds/backgroundManage';
  import UsagePlaces from '$lib/components/shared/UsagePlaces.svelte';
  import { backgroundPlace } from '$lib/usage/places';
  import { errorReason } from '$lib/utils/errors';
  import { startOfLine } from '$lib/utils/startOfLine';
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

  // Not copied into HOPS yet (Task 155): HOPS copies every background that arrives as a web address
  // into HOPS by itself (on import, and once when it was updated). Those it couldn't copy are listed
  // here, each with why and where it is used, and Retry copies them now. The admin notice after
  // an update links here.
  let webAddresses = $state<BackgroundWebAddress[]>([]);
  let webError = $state('');
  /** From the server: why the last pass couldn't run, and whether a copy is running now. */
  let webProblem = $state('');
  let webRunning = $state(false);
  let copyingWeb = $state<string | null>(null); // the address being copied, or '*' for all

  /** Read the list; '' when read, else why not (also said on the page: webError). */
  async function loadWebAddresses(): Promise<string> {
    try {
      const r = await getBackgroundWebAddresses();
      webAddresses = r.addresses;
      webProblem = r.problem ?? '';
      webRunning = r.running;
      webError = '';
      return '';
    } catch (e) {
      webError = `Couldn't read which backgrounds are not copied into HOPS yet: ${errorReason(e).replace(/[.\s]*$/, '.')} Reload the page to try again.`;
      return errorReason(e);
    }
  }

  async function tryAgainWeb(urls: string[], which: string) {
    copyingWeb = which;
    try {
      const res = await copyBackgroundsIntoHops(urls);
      for (const [url, why] of Object.entries(res.failed)) {
        notice(`Couldn't copy "${url}" into HOPS: ${why.replace(/[.\s]*$/, '.')} Check that the address opens in your browser, then click Retry.`);
      }
      if (res.notTried?.length) notice(notTriedWords(res.notTried.length, 'background', 'Retry all'));
    } catch (e) {
      notice(`Couldn't copy into HOPS: ${errorReason(e).replace(/[.\s]*$/, '.')} Click Retry.`);
    } finally {
      copyingWeb = null;
    }
    await Promise.all([loadWebAddresses(), list?.reload()]);
  }

  /**
   * A place's background Edit… saved: read where pictures are used again, and the not-copied list with
   * it (Task 158), so an address nothing uses any more goes and a row shows only its remaining places.
   * A failed read is said on the page (webError) and thrown, so the editor says so too.
   */
  async function refreshAfterEdit() {
    const [why] = await Promise.all([loadWebAddresses(), list?.refreshUsage()]);
    if (why) throw new Error(why);
  }

  onMount(() => {
    void loadWebAddresses();
  });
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

{#if webError}
  <div class="alert-error block page-notice" role="alert">{webError}</div>
{/if}
{#if webProblem}
  <div class="alert-error block page-notice" role="alert" data-web-problem>{webProblem}.</div>
{/if}
{#if !webError && webAddresses.length > 0}
  <section class="block not-copied" data-not-copied-list aria-labelledby="not-copied-title">
    <h3 id="not-copied-title" class="sub-title">{NOT_COPIED}</h3>
    <p class="muted">
      HOPS keeps its own copy of every background, so it shows with no internet.
      {webAddresses.length === 1 ? 'This one is' : `These ${webAddresses.length} are`} still a web address on another site, so {webAddresses.length === 1 ? 'it is' : 'they are'} shown from there.
      Each says why it isn't copied yet. <span data-not-copied-hint>{notCopiedHint('background')}</span>
    </p>
    {#if webRunning}<p class="muted small" role="status" data-web-running>HOPS is copying backgrounds into HOPS now. Retry when it has finished.</p>{/if}
    <ul class="not-copied-rows">
      {#each webAddresses as a (a.url)}
        <li data-not-copied-row>
          <div class="not-copied-head">
            <div class="not-copied-meta">
              <span class="not-copied-url">{a.url}</span>
              <span class="muted small">{notCopiedText(a.reason ?? "HOPS hasn't tried to copy it yet")}</span>
              {#if a.uses.length}<span class="muted small" data-not-copied-used>{startOfLine(usedByLine(a.uses))}:</span>{/if}
            </div>
            <ActionButton action="retry" small busy={copyingWeb === a.url} disabled={copyingWeb !== null} onclick={() => void tryAgainWeb([a.url], a.url)} />
          </div>
          <!-- Each place with Locate and Edit… (its background picker), as under each background below (THE places list). -->
          <UsagePlaces
            indent={false}
            places={a.uses.map(backgroundPlace)}
            placesLabel={`Where ${a.url} is used`}
            oneditplace={(ref) => (editingPlace = { ref, seq: ++placeSeq })}
          />
        </li>
      {/each}
    </ul>
    {#if webAddresses.length > 1}
      <ActionButton action="retry" label="Retry all" small busy={copyingWeb === '*'} disabled={copyingWeb !== null} onclick={() => void tryAgainWeb(webAddresses.map((a) => a.url), '*')} />
    {/if}
  </section>
{/if}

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
  .not-copied-rows {
    list-style: none;
    margin: 0.75rem 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }
  .not-copied-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
  }
  .not-copied-meta {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .not-copied-url {
    overflow-wrap: anywhere;
  }
</style>
