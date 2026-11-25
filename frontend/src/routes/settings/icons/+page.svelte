<script lang="ts">
  import { maskUrlSecrets } from '$lib/utils/urlSecrets';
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
  import { startOfLine } from '$lib/utils/startOfLine';
  import { categoryCounts, userCategories } from '$lib/icons/iconManage';
  import { builtInIcons } from '$lib/icons/builtInIcons';
  import { packagedCounts } from '$lib/icons/packagedIcons';
  import { onMount } from 'svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { copyEachIntoHops, copyIconIntoHops, getIconWebAddresses, type IconWebAddress } from '$lib/utils/api';
  import { NOT_COPIED, notCopiedText, notTriedWords, notCopiedHint, notCopiedLede } from '$lib/backgrounds/backgroundManage';
  import { usedByLine } from '$lib/icons/iconManage';
  import UsagePlaces from '$lib/components/shared/UsagePlaces.svelte';
  import { iconPlace } from '$lib/usage/places';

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
  // Not copied into HOPS yet (Task 156): HOPS copies every icon that arrives as a web address into
  // Your icons by itself (on import, and once when it was updated). Those it couldn't copy are listed
  // here, each with why and where it is used, and Retry copies them now. The admin notice after an
  // update links here. (Built-in icon sets chosen by name are not pictures at an address: never here.)
  let webIcons = $state<IconWebAddress[]>([]);
  let webError = $state('');
  let webProblem = $state('');
  let webRunning = $state(false);
  let copyingWeb = $state<string | null>(null);
  let webNotices = $state<Array<{ id: number; text: string }>>([]);
  let webNoticeSeq = 0;
  const webNotice = (text: string) => (webNotices = [...webNotices, { id: ++webNoticeSeq, text }]);
  /** Read the list; '' when read, else why not (also said on the page: webError). */
  async function loadWebIcons(): Promise<string> {
    try {
      const r = await getIconWebAddresses();
      webIcons = r.addresses;
      webProblem = r.problem ?? '';
      webRunning = r.running;
      webError = '';
      return '';
    } catch (e) {
      webError = `Couldn't read which icons are not copied into HOPS yet: ${errorReason(e).replace(/[.\s]*$/, '.')} Reload the page to try again.`;
      return errorReason(e);
    }
  }

  async function tryAgainWeb(urls: string[], which: string) {
    copyingWeb = which;
    try {
      // One address per request (each answer comes within the server's reply time), in turn, within
      // HOPS's limit of pictures a minute: at the limit the rest wait for Retry all a minute later.
      const res = await copyEachIntoHops(urls, copyIconIntoHops);
      for (const [url, why] of Object.entries(res.failed)) {
        webNotice(`Couldn't copy "${maskUrlSecrets(url)}" into HOPS: ${why.replace(/[.\s]*$/, '.')} Check that the address opens in your browser, then click Retry.`);
      }
      if (res.notTried.length) webNotice(notTriedWords(res.notTried.length, 'icon', 'Retry all'));
    } finally {
      copyingWeb = null;
    }
    await Promise.all([loadWebIcons(), loadIconLibrary()]);
  }

  /**
   * A tile's Edit… saved (or the tile was found gone): read the list again, so an address nothing uses
   * any more goes and a row shows only its remaining places; and Your icons' "used by" lines with it.
   * A failed read is said on the page (webError), and thrown so the row says the list isn't up to date.
   */
  async function refreshAfterEdit() {
    const [why] = await Promise.all([loadWebIcons(), list?.refreshUsage()]);
    if (why) throw new Error(why);
  }

  onMount(() => {
    void loadWebIcons();
  });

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

{#each webNotices as n (n.id)}
  <div class="alert-error block page-notice" role="alert" data-page-notice>
    {n.text}
    <ActionButton action="dismiss" small onclick={() => (webNotices = webNotices.filter((x) => x.id !== n.id))} />
  </div>
{/each}
{#if webError}
  <div class="alert-error block page-notice" role="alert">{webError}</div>
{/if}
{#if webProblem}
  <div class="alert-error block page-notice" role="alert" data-web-problem>{webProblem}.</div>
{/if}
{#if !webError && webIcons.length > 0}
  <section class="block not-copied" data-not-copied-list aria-labelledby="icons-not-copied-title">
    <h3 id="icons-not-copied-title" class="sub-title">{NOT_COPIED}</h3>
    <p class="muted">
      {notCopiedLede('icon', webIcons.length)}
      <span data-not-copied-hint>{notCopiedHint('icon')}</span>
    </p>
    {#if webRunning}<p class="muted small" role="status" data-web-running>HOPS is copying icons into HOPS now. Retry when it has finished.</p>{/if}
    <ul class="not-copied-rows">
      {#each webIcons as a (a.url)}
        <li data-not-copied-row>
          <div class="not-copied-head">
            <div class="not-copied-meta">
              <span class="not-copied-url">{a.shown ?? a.url}</span>
              <span class="muted small">{notCopiedText(a.reason ?? "HOPS hasn't tried to copy it yet")}</span>
              {#if a.uses.length}<span class="muted small" data-not-copied-used>{startOfLine(usedByLine(a.uses))}:</span>{/if}
            </div>
            <ActionButton action="retry" small busy={copyingWeb === a.url} disabled={copyingWeb !== null} onclick={() => void tryAgainWeb([a.url], a.url)} />
          </div>
          <!-- Each place with Locate (and Edit… for a tile), as under each icon below (THE places list). A tile
               shows HOPS's generic tile glyph, never the address that couldn't be copied (no load of it). -->
          <UsagePlaces
            indent={false}
            places={a.uses.map((u, i) => iconPlace(u, i))}
            placesLabel={`Where ${a.shown ?? a.url} is used`}
            onplacechanged={refreshAfterEdit}
          />
        </li>
      {/each}
    </ul>
    {#if webIcons.length > 1}
      <ActionButton action="retry" label="Retry all" small busy={copyingWeb === '*'} disabled={copyingWeb !== null} onclick={() => void tryAgainWeb(webIcons.map((a) => a.url), '*')} />
    {/if}
  </section>
{/if}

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

  .offline-note {
    margin: 0 0 0.4rem;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }
</style>
