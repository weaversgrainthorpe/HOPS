<script lang="ts" module>
  export interface IconChoice {
    /** An Iconify name ('' for a picture). */
    icon: string;
    /** A picture HOPS serves (an icon library or Dashboard Icons one). */
    imageUrl?: string;
    /** The icon library row, for one of Your icons. */
    id?: string;
  }
</script>

<script lang="ts">
  import { uploadingText } from '$lib/utils/uploadResults';
  import SearchField from '$lib/components/shared/SearchField.svelte';
  import { errorReason, NO_REASON } from '$lib/utils/errors';
  import { iconSrc, chosenIconOnError } from '$lib/utils/packagedIcon';
  import { themeBackdrop } from '$lib/stores/themeBackdrop';
  import { onMount, tick, untrack, type Snippet } from 'svelte';
  import { listIcons } from '@iconify/svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import IconManageDialogs from '$lib/components/admin/IconManageDialogs.svelte';
  import IconFromAddress from '$lib/components/admin/IconFromAddress.svelte';
  import PackagedIcons from '$lib/components/admin/PackagedIcons.svelte';
  import { toast } from '$lib/stores/toast';
  import { uploadIcon, getIconUsage, type Icon as IconRow, type IconCategory } from '$lib/utils/api';
  import { iconLibrary, loadIconLibrary } from '$lib/icons/iconLibrary';
  import {
    categoryCounts,
    iconFactsText,
    isUploadedIcon,
    nameFromFile,
    uploadTypeProblem,
    shownIconName,
    shownSourceTag,
    usedByLine,
    ICON_UPLOAD_TYPES,
    ICON_UPLOAD_KINDS,
    YOUR_ICONS,
    UPLOADS_ICON_CATEGORY,
    uploadsHint,
    PICTURE_RIGHTS_HINT,
    type IconUsage,
    type IconSort,
    type IconUse
  } from '$lib/icons/iconManage';
  import { NO_CATEGORY, NO_CATEGORY_LABEL, builtInGroupOptions, categoryPhrase } from '$lib/utils/categoryOrder';
  import { noCategoryCount, searchIcons, yourIconUses } from '$lib/icons/iconSearch';
  import { builtInIcons, loadBuiltInInfo, loadBuiltInNames } from '$lib/icons/builtInIcons';
  import { GLOBAL_SETTING_GROUPS } from '$lib/settings/globalGroups';
  import UsageGroup from '$lib/components/shared/UsageGroup.svelte';
  import { iconPlace } from '$lib/usage/places';
  import { buildPackagedPool, builtInGroupCounts, packagedCategoryCounts, type PackagedIcon, type PackagedSource } from '$lib/icons/packagedIcons';
  import { dashboardHopsCategories } from '$lib/icons/dashboardHopsCategories';
  import { isSetSource, loadSetCategories, setCategories, setCategoryFilter, SET_CATEGORY_FAILED } from '$lib/icons/setCategories';
  import CategorySelect from '$lib/components/shared/CategorySelect.svelte';
  import Pager from '$lib/components/shared/Pager.svelte';
  import EmptyState from '$lib/components/shared/EmptyState.svelte';
  import SortBy from '$lib/components/shared/SortBy.svelte';
  import { clearLabel, nothingMatches } from '$lib/utils/noMatch';
  import PreviewThumb from '$lib/components/shared/PreviewThumb.svelte';
  import UploadButton from '$lib/components/shared/UploadButton.svelte';
  import UploadResults from '$lib/components/shared/UploadResults.svelte';
  import type { UploadOutcome } from '$lib/utils/uploadResults';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { paginate, readPageSize } from '$lib/utils/pager';
  import { markRow, pageHolding } from '$lib/utils/revealRow';

  /**
   * THE icon list (Task 68b), drawn by Settings › Icons and by the icon picker, so both are one list:
   * one Search, Category and Sort by at the top, filtering both sections, through the one icon search
   * ($lib/icons/iconSearch): Your icons (uploaded, or saved by HOPS from your devices' own pages), with
   * Upload icons and From address (both always into Uploads); then the built-in icons (PackagedIcons, with their
   * Source chips and the "Online only" mark). Each list pages (the shared pager). Each icon says where
   * it is used, computed by the server from the stored dashboards; Edit… and Delete (with where it is
   * used first) are the shared IconManageDialogs.
   *
   * `mode` 'manage' is Settings › Icons (each place that uses an icon is listed, with Locate). 'choose'
   * is the icon picker: each row has Choose (`onchoose`), the places are not listed (Locate would leave
   * the dialog), and the dialogs open above the picker. Every failure is shown; names are text only.
   * No upload chooses its category, here or in the picker (owner rulings Task 90 and Task 95, 2026-11-20): an
   * upload or From address always goes into Uploads, and one line says so; you move an icon to another
   * category with its Edit….
   */


  interface Props {
    mode?: 'manage' | 'choose';
    onchoose?: (c: IconChoice) => void;
    /** The icon or picture the dialog uses now (choose mode marks it Chosen). */
    current?: { icon?: string; imageUrl?: string };
    /** The picture the open dialog uses was deleted here. */
    onCurrentDeleted?: (icon: IconRow) => void;
    /** Any icon deleted here (the picker's dialog checks it against the value its field holds). */
    onAnyDeleted?: (icon: IconRow) => void;
    /**
     * Settings › Icons draws Upload, From address and Manage categories in its title row (owner ruling,
     * consistency audit 3 CA3-08): the list then draws no action row of its own, and the page calls
     * `upload` and `toggleFromAddress`. The picker keeps its row in the list.
     */
    actionsInTitleRow?: boolean;
    /** Out: an upload is running (the title row's Upload shows busy). */
    busyUploading?: boolean;
    /** Under the top toolbar (the picker's manage link). */
    belowToolbar?: Snippet;
    /** Stacking for the dialogs it opens (above the picker). */
    dialogZ?: string;
    /** Out: a category is being deleted (Settings › Icons' Manage categories dialog shows it busy). */
    categoryBusy?: boolean;
  }

  let {
    mode = 'manage', onchoose, current, onCurrentDeleted, onAnyDeleted, belowToolbar,
    dialogZ, categoryBusy = $bindable(false), actionsInTitleRow = false, busyUploading = $bindable(false)
  }: Props = $props();

  const choosing = $derived(mode === 'choose');
  const UPLOADS_GROUP = GLOBAL_SETTING_GROUPS.find((g) => g.id === 'uploads')!;

  let usage = $state<IconUsage | null>(null);
  let usageError = $state<string | null>(null);

  let query = $state('');
  let filterCategory = $state('');
  let source = $state<PackagedSource | ''>('');
  // Material Design's or Font Awesome's own category (Task 149), under Source in Built-in icons: '' = all.
  // Choosing another Source clears it (PackagedIcons).
  let setCategory = $state('');
  let uploading = $state(false);
  $effect(() => {
    busyUploading = uploading;
  });
  let uploadProgress = $state('');
  let uploadResults = $state<UploadOutcome[]>([]);
  let showFromAddress = $state(false);
  let sort = $state<IconSort>('name');
  // Your icons pages when the list shown is longer than 25 (the shared pager's one rule, rows per page remembered in this browser).
  const YOURS_KEY = 'settings-icons-yours';
  let yoursPage = $state(1);
  let yoursSize = $state(readPageSize(YOURS_KEY));

  // Edit icon, Delete (with where it is used) and Delete category: the shared dialogs.
  let manage = $state<IconManageDialogs | null>(null);
  let deletingId = $state<string | null>(null);

  let lib = $derived($iconLibrary);
  let built = $derived($builtInIcons);
  let loadFailed = $derived(lib.state === 'failed');
  let loaded = $derived(lib.loadedAt !== null);
  let uploads = $derived(lib.icons.filter(isUploadedIcon));
  let uploadCounts = $derived(categoryCounts(uploads));
  // Every built-in icon: Dashboard Icons, the Icon library, then Material Design and Simple Icons.
  const bundled = listIcons('');
  // Dashboard Icons pictures with no category of their own take one from the Dashboard Icons project's
  // own categories, where they map clearly to a HOPS category (Task 153). That list is its own chunk,
  // read when this list opens (never with the dashboard); only into categories the library has.
  let dashboardSet = $derived($setCategories.dashboard);
  let dashboardCategories = $derived(dashboardSet.data ? dashboardHopsCategories(dashboardSet.data, lib.categories.map((c) => c.id)) : null);
  let pool = $derived(
    buildPackagedPool({ dashboardNames: built.info?.dashboardNames ?? null, libraryIcons: lib.icons, bundled, allNames: built.names, dashboardCategories })
  );
  // The Category list's counts: your icons plus the built-in icons in each category (both sections).
  let packagedPerCategory = $derived(packagedCategoryCounts({ dashboardNames: built.info?.dashboardNames ?? null, libraryIcons: lib.icons, dashboardCategories }));
  let bothCounts = $derived.by(() => {
    const m = new Map(packagedPerCategory);
    for (const [id, n] of uploadCounts) m.set(id, (m.get(id) ?? 0) + n);
    for (const [id, n] of builtInGroupCounts(pool)) m.set(id, n);
    return m;
  });

  let noCategoryN = $derived(noCategoryCount(uploads, pool));
  // The counts are shown only once both your icons and the Dashboard Icons list are read: before that
  // (or when that list couldn't be read) they would be too low, so none are shown rather than wrong ones.
  // Brands, Symbols, No category and All also count the full name lists (Tasks 150, 153), so they wait for those too.
  // The Dashboard Icons categories put some pictures in HOPS categories (Task 153), so they wait for those too.
  let countsReady = $derived(loaded && !!built.info && built.namesState === 'ok' && dashboardSet.state === 'ok');
  // The main Category list's options: every category, and the built-in Brands and Symbols (filters only,
  // Tasks 150, 153), A–Z among them; "Brands (built-in)" when one of yours is called Brands too (Symbols the same).
  let filterCategories = $derived([...lib.categories, ...builtInGroupOptions(lib.categories)]);
  const categoryName = (id: string) => id === NO_CATEGORY ? NO_CATEGORY_LABEL : lib.categories.find((c) => c.id === id)?.name ?? id;
  // Unknown (null) when the usage couldn't be read or doesn't cover this icon yet (never "Not used").
  const usesOf = (id: string): IconUse[] | null => yourIconUses(usage, id);
  // The last usage refresh failed: what is shown is from an earlier check and may be out of date.
  let usageStale = $derived(!!usageError && !!usage);
  // A set's own categories load only when its Source is chosen (their own chunk).
  $effect(() => {
    const s = source;
    if (isSetSource(s)) untrack(() => void loadSetCategories(s));
  });
  let setFilter = $derived(isSetSource(source) ? setCategoryFilter($setCategories[source].data, setCategory) : null);
  // THE icon search: the same for Settings › Icons and the picker.
  let found = $derived(searchIcons({ library: lib.icons, pool, query, category: filterCategory, source, setFilter, sort, usage }));
  let yoursShown = $derived(paginate(found.yours, yoursPage, yoursSize).items);
  // No match: the button resets the Search and Category (both sections share them).
  let chosen = $derived([categoryPhrase(filterCategory, lib.categories)]);
  let searchBox = $state<HTMLInputElement>();
  const clearFind = () => {
    query = '';
    filterCategory = '';
  };
  const SORTS: { value: IconSort; label: string }[] = [
    { value: 'name', label: 'Name' },
    { value: 'most-used', label: 'Most used' },
    { value: 'unused-first', label: 'Not used first' }
  ];
  // A new search, category or order starts Your icons at its first page.
  $effect(() => {
    void query;
    void filterCategory;
    void sort;
    untrack(() => (yoursPage = 1));
  });
  const errText = (e: unknown, fallback: string) => (e instanceof Error && e.message ? e.message : fallback);
  const isCurrent = (icon: IconRow) => !!current?.imageUrl && icon.imageUrl === current.imageUrl;

  /**
   * One of Your icons was just added or changed: clear a Search or Category that hides it, show the
   * page that holds it and mark it briefly ($lib/utils/revealRow), so it never lands unseen.
   */
  async function revealIcon(id: string) {
    if (!found.yours.some((i) => i.id === id) && uploads.some((i) => i.id === id)) {
      query = '';
      filterCategory = '';
      await tick(); // the new search's "first page" has happened
    }
    const p = pageHolding(found.yours, (i) => i.id === id, yoursSize);
    if (p) yoursPage = p;
    await markRow(`[data-icon-list="${mode}"] [data-icon-id="${CSS.escape(id)}"]`);
  }

  async function loadUsage() {
    try {
      usage = await getIconUsage();
      usageError = null;
    } catch (e) {
      usageError = errorReason(e);
    }
  }

  /** After a place's Edit… (or a tile found gone): read where icons are used again; a failure throws, so the row says so. */
  async function refreshUsage() {
    await loadUsage();
    if (usageError) throw new Error(usageError);
  }

  async function reload() {
    await Promise.all([loadIconLibrary(), loadUsage()]);
  }

  onMount(() => {
    void reload();
    void loadBuiltInInfo();
    loadBuiltInNames();
    void loadSetCategories('dashboard');
  });

  /** Delete category… from Settings › Icons' Manage categories dialog (the shared flow, with where its icons go). */
  /** The title row's Upload (actionsInTitleRow). */
  export function upload(files: File[]) {
    void handleFiles(files);
  }
  /** The title row's From address (actionsInTitleRow): shows or hides the panel. */
  export function toggleFromAddress() {
    showFromAddress = !showFromAddress;
  }

  export function removeCategory(c: IconCategory) {
    void manage?.removeCategory(c);
  }

  function chooseYours(icon: IconRow) {
    onchoose?.({ icon: icon.icon ?? '', imageUrl: icon.imageUrl, id: icon.id });
  }

  function chooseBuiltIn(item: PackagedIcon) {
    // A Dashboard Icons picture is its address; any other is its Iconify name (online only or not,
    // the same as typing it in the icon editor).
    onchoose?.(item.imageUrl ? { icon: '', imageUrl: item.imageUrl } : { icon: item.icon ?? '' });
  }

  // ── Upload (one or several) ──────────────────────────────────────────
  async function handleFiles(files: File[]) {
    uploading = true;
    uploadResults = [];
    const results: UploadOutcome[] = [];
    let firstAdded: string | null = null;
    let firstUrl = '';
    try {
      for (const [i, file] of files.entries()) {
        uploadProgress = uploadingText(i, files.length);
        const bad = uploadTypeProblem(file);
        if (bad) {
          results.push({ file: file.name, ok: false, message: bad });
          continue;
        }
        try {
          const r = await uploadIcon(file, { categoryId: UPLOADS_ICON_CATEGORY, name: nameFromFile(file.name) });
          results.push({ file: file.name, ok: true, message: `Added as "${r.name}"` });
          if (!firstAdded) {
            firstAdded = r.id;
            firstUrl = r.url;
          }
        } catch (err) {
          results.push({ file: file.name, ok: false, message: errText(err, "Couldn't upload the file") });
        }
      }
    } finally {
      uploadResults = results;
      uploading = false;
      uploadProgress = '';
    }
    if (results.some((r) => r.ok)) await reload();
    if (firstAdded && choosing && !results.some((r) => !r.ok)) {
      // The picker: an upload made here is made to be used (as From address's "Add and use"). When a
      // file failed, the picker stays open so its result can be read; the upload is marked in the list.
      onchoose?.({ icon: '', imageUrl: firstUrl, id: firstAdded });
      return;
    }
    if (firstAdded) await revealIcon(firstAdded);
  }

  function fromAddressAdded(saved: { id: string; url: string; name: string; created: boolean }) {
    showFromAddress = false;
    if (choosing) {
      // The picker: the picture is in Your icons; the dialog uses it (HOPS's copy, never the address).
      toast.success(saved.created ? `Added "${saved.name}" to ${YOUR_ICONS.name} (From an address)` : `That icon was already in ${YOUR_ICONS.name}, as "${saved.name}"; using it`);
      onchoose?.({ icon: '', imageUrl: saved.url, id: saved.id });
      return;
    }
    toast.success(saved.created ? `Added "${saved.name}" to ${YOUR_ICONS.name} (From an address)` : `That icon was already in ${YOUR_ICONS.name}, as "${saved.name}"`);
    void loadUsage();
    void revealIcon(saved.id);
  }
</script>

<div class="icon-list" data-icon-list={mode}>
{#if loadFailed}
  <LoadError what="the icons" error={lib.error ?? ''} stale={loaded} retryLabel="Retry the icons" onretry={reload} />
{/if}
{#if usageError}
  <LoadError
    what="where the icons are used"
    error={`Couldn't work out where the icons are used: ${usageError}`}
    whole
    note={choosing ? 'The search matches names only; deleting still checks first.' : 'Deleting still checks first.'}
    stale={!!usage}
    staleNote="What each icon shows is from an earlier check and may be out of date."
    retryLabel="Retry where the icons are used"
    onretry={loadUsage}
  />
{/if}

<!-- One Search, Category and Sort by for both sections below. -->
<div class="toolbar top-toolbar" role="group" aria-label="Find icons">
  <SearchField class="field grow" bind:value={query} bind:input={searchBox} placeholder="Name, category or where used…"
    found={found.yours.length + found.builtIn.length} total={uploads.length + pool.length} narrowed={filterCategory !== ''}
    across="in Your icons and Built-in icons" />
  <!-- A label of its own (for=), so the list's name is "Category", not its options too. -->
  <div class="field">
    <label for={choosing ? 'picker-category' : 'icons-category'}>Category</label>
    <CategorySelect id={choosing ? 'picker-category' : 'icons-category'} categories={filterCategories} counts={countsReady ? bothCounts : null} headLabel={YOUR_ICONS.name} noCategoryLabel={NO_CATEGORY_LABEL} noCategoryCount={countsReady ? noCategoryN : undefined} allLabel="All categories" allCount={countsReady ? uploads.length + pool.length : undefined} bind:value={filterCategory} />
  </div>
  <SortBy bind:value={sort} options={SORTS} />
</div>
<!-- The Category list's counts need the full name lists (Task 150): when they failed, say why there are none. -->
{#if built.namesState === 'failed'}
  <p class="muted small counts-note" data-counts-note>Counts aren't shown: the built-in icon lists couldn't be loaded. See Built-in icons below for Retry.</p>
{:else if dashboardSet.state === 'failed' && source !== 'dashboard'}
  <!-- Task 153: the Dashboard Icons categories put some pictures in a HOPS category; when they failed, say so
       (with Dashboard Icons chosen as Source, Built-in icons says the same with its own Retry). -->
  <LoadError
    what="the Dashboard Icons categories"
    error={`${SET_CATEGORY_FAILED.dashboard} (${dashboardSet.error || NO_REASON})`}
    whole
    note="Counts aren't shown, and some app icons are under No category instead of their category."
    retryLabel="Retry the Dashboard Icons categories"
    onretry={() => loadSetCategories('dashboard')}
  />
{/if}
{#if belowToolbar}{@render belowToolbar()}{/if}

<section class="block" aria-labelledby={choosing ? 'picker-uploads-heading' : 'uploads-heading'}>
  <h3 id={choosing ? 'picker-uploads-heading' : 'uploads-heading'} class="sub-title">{YOUR_ICONS.name}{#if loaded}{' '}<span class="heading-count">({uploads.length})</span>{/if}</h3>
  <p class="muted small hint">{YOUR_ICONS.hint}.</p>
  {#if !actionsInTitleRow}
    <div class="toolbar" role="group" aria-label="Icon actions">
      <UploadButton what="icons" inputLabel="Choose icon images to upload" accept={ICON_UPLOAD_TYPES} {uploading} disabled={!loaded} onfiles={(f) => void handleFiles(f)} />
      <Button variant="secondary" icon="mdi:link-variant" onclick={() => (showFromAddress = !showFromAddress)} disabled={!loaded}>From address</Button>
    </div>
  {/if}
  <!-- Where an upload goes (always Uploads, Tasks 90 and 95), and how to move one: the same line here and in the picker. -->
  <p class="muted small limit-note uploads-note" data-testid="upload-hint">{uploadsHint(YOUR_ICONS.name)}</p>
  <p class="muted small limit-note uploads-note" data-testid="picture-rights-hint">{PICTURE_RIGHTS_HINT}</p>
  <!-- Where the upload is: the largest file it takes (one sentence, as on Settings › Backgrounds). In the picker
       (opened while editing) it is plain text, never a link that would leave the edit (Task 123). -->
  <p class="muted small limit-note" data-testid="upload-limit">
    The largest icon file you can upload is set in {#if choosing}Settings › Global settings › {UPLOADS_GROUP.label}{:else}<a class="settings-link" href={`/settings/global#${UPLOADS_GROUP.id}`}>Settings › Global settings › {UPLOADS_GROUP.label}</a>{/if}.
  </p>

  {#if showFromAddress}
    <div class="from-address-panel">
      <IconFromAddress addLabel={choosing ? 'Add and use' : 'Add'} onAdded={fromAddressAdded} onCancel={() => (showFromAddress = false)} />
    </div>
  {/if}

  {#if uploadProgress}
    <p class="muted" role="status">{uploadProgress}</p>
  {/if}
  {#if uploadResults.length > 0}
    <UploadResults results={uploadResults} noun={{ one: 'icon', many: 'icons' }} ondismiss={() => (uploadResults = [])} />
  {/if}

  {#if !loaded && !loadFailed}
    <p class="muted">Loading…</p>
  {:else if loaded}
    {#if uploads.length === 0}
      <EmptyState
        icon="mdi:image-multiple-outline"
        text={`No icons of your own yet. Upload ${ICON_UPLOAD_KINDS} images, one or several at a time, or add one From address.`}
      />
    {:else if found.yours.length === 0}
      <EmptyState text={nothingMatches(query, chosen)} clear={{ label: clearLabel(chosen), onclick: clearFind, focus: () => searchBox }} />
    {:else}
      <!-- One count: the heading's (n); the pager below says "Showing …" when it pages or a filter is on. -->
      <ul class="icon-rows" class:stale-data={loadFailed} aria-label={YOUR_ICONS.name}>
        {#each yoursShown as icon (icon.id)}
          {@const uses = usesOf(icon.id)}
          {@const catName = categoryName(icon.categoryId)}
          {@const tag = shownSourceTag(icon, catName)}
          <UsageGroup
            data-icon-id={icon.id}
            name={icon.name}
            shownName={shownIconName(icon.name)}
            parts={[
              { text: catName },
              ...(tag ? [{ text: tag, kind: 'tag' as const }] : []),
              ...(choosing && isCurrent(icon) ? [{ text: 'Chosen', kind: 'tag' as const }] : [])
            ]}
            usedText={uses ? usedByLine(uses) : ''}
            places={uses ? uses.map((u, i) => iconPlace(u, i, u.kind === 'tile' ? { iconUrl: icon.imageUrl } : {})) : null}
            stale={usageStale}
            placesLabel={`Where ${icon.name} is used`}
            onplacechanged={refreshUsage}
            compact={choosing}
          >
            {#snippet thumb()}
              {#snippet pic(px: number)}<img use:chosenIconOnError={icon.imageUrl} src={iconSrc(icon.imageUrl, $themeBackdrop)} alt="" loading="lazy" decoding="async" style:width="{px}px" style:height="{px}px" />{/snippet}
              <PreviewThumb name={icon.name} source={iconFactsText(icon, catName)} picture={pic} />
            {/snippet}
            {#snippet actions()}
              {#if choosing}
                <Button variant="secondary" size="small" icon="mdi:check" ariaLabel={`Choose ${icon.name}`} onclick={() => chooseYours(icon)}>Choose</Button>
              {/if}
              <ActionButton
                action="edit"
                small={choosing}
                onclick={() => manage?.edit(icon)}
                ariaLabel={`Edit ${icon.name}`}
                title="Rename, or move to another category"
              />
              <ActionButton
                action="delete"
                small={choosing}
                busy={deletingId === icon.id}
                disabled={deletingId !== null}
                ariaLabel={`Delete ${icon.name}`}
                onclick={() => void manage?.remove(icon)}
              />
            {/snippet}
          </UsageGroup>
        {/each}
      </ul>
      <Pager listKey={YOURS_KEY} total={found.yours.length} bind:page={yoursPage} bind:size={yoursSize} name="Your icons" />
    {/if}
  {/if}
</section>

<PackagedIcons
  {pool}
  results={found.builtIn}
  bind:source
  bind:setCategory
  infoError={built.infoError}
  infoLoaded={!!built.info}
  onRetryInfo={() => void loadBuiltInInfo()}
  namesState={built.namesState}
  namesError={built.namesError}
  onRetryNames={loadBuiltInNames}
  {usage}
  {usageStale}
  onUsageChanged={refreshUsage}
  bind:query
  bind:category={filterCategory}
  {searchBox}
  {mode}
  onchoose={chooseBuiltIn}
  {current}
/>

</div>

<IconManageDialogs
  bind:this={manage}
  bind:deletingId
  bind:categoryBusy
  {usesOf}
  onIconDeleted={(icon) => {
    void loadUsage();
    onAnyDeleted?.(icon);
    if (icon.imageUrl && icon.imageUrl === current?.imageUrl) onCurrentDeleted?.(icon);
  }}
  onIconSaved={(icon) => void revealIcon(icon.id)}
  onCategoryDeleted={(c) => {
    if (filterCategory === c.id) filterCategory = '';
  }}
  zIndex={dialogZ}
  manageLink={choosing}
  locate={!choosing}
/>

<style>
  .block {
    margin-bottom: 1.75rem;
  }

  .top-toolbar {
    margin-bottom: 1.25rem;
  }

  .toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 0.75rem 1rem;
    margin-bottom: 1rem;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: var(--font-small);
    color: var(--text-secondary);
  }

  .toolbar :global(.field.grow) {
    flex: 1 1 14rem;
  }

  .toolbar :global(.field input),
  .field :global(select) {
    min-width: 0;
    /* The search box and the lists the same height, so their labels line up. */
    box-sizing: border-box;
    min-height: 2.4rem;
  }

  .hint {
    margin: -0.5rem 0 0.75rem;
  }

  .counts-note {
    margin: -0.75rem 0 1rem;
  }

  .from-address-panel {
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    padding: 0.75rem 0.9rem;
    margin-bottom: 1rem;
    background: var(--bg-secondary);
  }

  .muted {
    color: var(--text-secondary);
  }

  .small {
    font-size: var(--font-small);
  }

  /* Your icons: one group each (shared/UsageGroup.svelte), laid out like the Duplicates groups. */
  .icon-rows {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .limit-note {
    margin: -0.5rem 0 1rem;
  }

  /* The Uploads line sits right under the Upload row, then the limit line under it. */
  .uploads-note {
    margin-bottom: 0.25rem;
  }

  .uploads-note + .limit-note {
    margin-top: 0;
  }
</style>
