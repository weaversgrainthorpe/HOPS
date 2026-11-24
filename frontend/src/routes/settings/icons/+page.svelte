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
  import { onMount } from 'svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { copyIconIntoHops, getIconWebAddresses, type IconWebAddress } from '$lib/utils/api';
  import { NOT_COPIED, notCopiedText } from '$lib/backgrounds/backgroundManage';
  import type { IconUse } from '$lib/icons/iconManage';

  // Settings › Icons: THE icon list (IconList, the icon picker's too: one Search, Category and Sort by
  // over Your icons and the built-in icons, through the one icon search), with Manage categories beside
  // Upload icons and From address (THE Manage categories dialog, Task 96), then what works offline.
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
  // here, each with why and where it is used, and Try again copies them now. The admin notice after an
  // update links here. (Built-in icon sets chosen by name are not pictures at an address: never here.)
  let webIcons = $state<IconWebAddress[]>([]);
  let webError = $state('');
  let webProblem = $state('');
  let webRunning = $state(false);
  let copyingWeb = $state<string | null>(null);
  let webNotices = $state<Array<{ id: number; text: string }>>([]);
  let webNoticeSeq = 0;
  const webNotice = (text: string) => (webNotices = [...webNotices, { id: ++webNoticeSeq, text }]);
  const named = (s: string | undefined) => (s && s.trim() ? s : '(no name)');
  function iconPlace(u: IconUse): string {
    const parts = [named(u.dashboard)];
    if (u.kind !== 'dashboard' && u.tab !== undefined) parts.push(named(u.tab));
    if (u.folders?.length) parts.push(...u.folders.map(named));
    if (u.kind === 'tile' || u.kind === 'folder') parts.push(named(u.name));
    return parts.join(' › ');
  }

  async function loadWebIcons() {
    try {
      const r = await getIconWebAddresses();
      webIcons = r.addresses;
      webProblem = r.problem ?? '';
      webRunning = r.running;
      webError = '';
    } catch (e) {
      webError = `Couldn't read which icons are not copied into HOPS yet: ${errorReason(e).replace(/[.\s]*$/, '.')} Reload the page to try again.`;
    }
  }

  async function tryAgainWeb(urls: string[], which: string) {
    copyingWeb = which;
    try {
      // One address per request (each answer comes within the server's reply time), in turn.
      for (const url of urls) {
        let why = '';
        try {
          why = (await copyIconIntoHops(url)).failed[url] ?? '';
        } catch (e) {
          why = errorReason(e);
        }
        if (why) webNotice(`Couldn't copy "${url}" into HOPS: ${why.replace(/[.\s]*$/, '.')} Check that the address opens in your browser, then click Try again.`);
      }
    } finally {
      copyingWeb = null;
    }
    await Promise.all([loadWebIcons(), loadIconLibrary()]);
  }

  onMount(() => {
    void loadWebIcons();
  });

  // The offline Iconify bundle, counted from what is registered in this page.
  const bundledCounts = packagedCounts(listIcons(''));
  const bundledCount = bundledCounts.total;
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
      HOPS keeps its own copy of every icon you add, so it shows with no internet.
      {webIcons.length === 1 ? 'This one is' : `These ${webIcons.length} are`} still a web address on another site, so {webIcons.length === 1 ? 'it is' : 'they are'} shown from there.
      Each says why it isn't copied yet. Check that the address opens in your browser, then click Try again.
    </p>
    {#if webRunning}<p class="muted small" role="status" data-web-running>HOPS is copying icons into HOPS now. Try again when it has finished.</p>{/if}
    <ul class="not-copied-rows">
      {#each webIcons as a (a.url)}
        <li data-not-copied-row>
          <div class="not-copied-meta">
            <span class="not-copied-url">{a.url}</span>
            <span class="muted small">{notCopiedText(a.reason ?? "HOPS hasn't tried to copy it yet")}</span>
            <span class="muted small">Used by {a.uses.map(iconPlace).join(', ')}</span>
          </div>
          <ActionButton action="retry" label="Try again" small busy={copyingWeb === a.url} disabled={copyingWeb !== null} onclick={() => void tryAgainWeb([a.url], a.url)} />
        </li>
      {/each}
    </ul>
    {#if webIcons.length > 1}
      <ActionButton action="retry" label="Try again for all" small busy={copyingWeb === '*'} disabled={copyingWeb !== null} onclick={() => void tryAgainWeb(webIcons.map((a) => a.url), '*')} />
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
    {#if built.info && bundledCount > 0}
      The built-in icons ({formatCount(built.info.dashboardCount)} app icons, {formatCount(built.info.fontAwesomeCount)} Font Awesome icons and {formatCount(bundledCount)} symbols) show with no internet.
    {:else}
      The built-in icons show with no internet{#if built.infoError}, but the app icons couldn't be counted ({built.infoError}){:else if !built.info} (counting the app icons…){/if}{#if bundledCount === 0}; the symbols couldn't be counted{/if}.
    {/if}
    Your own icons are kept in HOPS. Any other icon name you type needs the internet the first time it shows.
  </p>
  {#if bundledCount === 0}
    <p class="field-error" role="alert">HOPS's own symbols didn't load, so icons need the internet. Reload the page. If this stays, reinstall HOPS the way you installed it.</p>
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
  .not-copied-rows li {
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
