<script lang="ts" module>
  import { uploadingText } from '$lib/utils/uploadResults';
  import { formatCount } from '$lib/utils/formatCount';
  import SearchField from '$lib/components/shared/SearchField.svelte';
  import type { BackgroundImage } from '$lib/utils/api';
  /** A picture in the list: one of yours, or a built-in one (which can be in two categories). */
  export type Picture = BackgroundImage & { categories?: string[] };
</script>

<script lang="ts">
  import { errorReason, NO_REASON } from '$lib/utils/errors';
  import { onMount, tick, untrack, type Snippet } from 'svelte';
  import { markRow, pageHolding } from '$lib/utils/revealRow';
  import Icon from '@iconify/svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import UsageGroup from '$lib/components/shared/UsageGroup.svelte';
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
  import BackgroundDeleteDialogs from '$lib/components/admin/BackgroundDeleteDialogs.svelte';
  import EditPictureDialog from '$lib/components/admin/EditPictureDialog.svelte';
  import IconFromAddress from '$lib/components/admin/IconFromAddress.svelte';
  import type { BackgroundPlaceRef } from '$lib/editor/reportActions';
  import { toast } from '$lib/stores/toast';
  import { presetUrl } from '$lib/utils/presetUrl';
  import { paginate, readPageSize } from '$lib/utils/pager';
  import { getBackgrounds, getBackgroundUsage, uploadBackground, updateBackground, type BackgroundCategory } from '$lib/utils/api';
  import { BACKGROUND_PRESETS, BACKGROUND_CATEGORIES } from '$lib/constants/backgrounds';
  import {
    backgroundCategoryCounts,
    backgroundTypeProblem,
    fileText,
    pictureFactsText,
    searchBackgrounds,
    uniquePresets,
    usedByLine,
    BACKGROUND_FIRST_CATEGORY_IDS,
    BACKGROUND_UPLOAD_TYPES,
    UPLOADED_BACKGROUND_CATEGORY,
    BACKGROUND_PREVIEW_SIZE,
    type BackgroundSort,
    type BackgroundUsage,
    type BackgroundUse
  } from '$lib/backgrounds/backgroundManage';
  import { shownIconName, uploadsHint, PICTURE_RIGHTS_HINT } from '$lib/icons/iconManage';
  import { GLOBAL_SETTING_GROUPS } from '$lib/settings/globalGroups';
  import { backgroundPlace } from '$lib/usage/places';

  /**
   * THE picture list (Task 68b), drawn by Settings › Backgrounds and by the background picker
   * (BackgroundSection), so both are one list: one Search, Category and Sort by at the top, filtering
   * both sections through the one picture search (searchBackgrounds): Your backgrounds (uploaded, or
   * copied in From address), with Upload backgrounds and From address (both always into Uploads); then the built-in
   * ones. Each list pages (the shared pager); each picture has PreviewThumb (its bigger picture, by
   * hover, focus or a tap) and says where it is used, read by the server from the saved dashboards.
   * Edit… is the shared Edit picture dialog; Delete is the shared flow (where it is used first).
   * Every upload failure is listed (UploadResults), never only the last.
   *
   * `mode` 'manage' is Settings › Backgrounds (each place that uses a picture is listed, with Locate and
   * Edit… for its background). 'choose' is the background picker: each row has Choose (one picture) or
   * Add to slideshow / Remove from slideshow (`multiple`), the places are not listed (Locate would leave
   * the dialog), and the dialogs open above the picker. Every failure is shown; names are text only.
   * No upload chooses its category, here or in the picker (owner rulings Task 90 and Task 95, 2026-11-20): an
   * upload or From address always goes into the built-in Uploads category (id "uploaded"), and one line
   * says so; you move a picture to another category with its Edit….
   */

  interface Props {
    mode?: 'manage' | 'choose';
    /** Choose mode: the pictures chosen now (one, or the slideshow's). */
    selected?: readonly string[];
    /** Choose mode: a slideshow (add and remove) rather than one picture. */
    multiple?: boolean;
    /** Choose mode: Choose (or Add to / Remove from slideshow) on a picture. */
    onchoose?: (p: Picture) => void;
    /** After one of yours is deleted (the picker drops it from what it chose). */
    ondeleted?: (p: { id: string; url: string }) => void;
    /** Edit… on a place's background (Settings › Backgrounds opens its picker). */
    oneditplace?: (place: BackgroundPlaceRef) => void;
    /**
     * Settings › Backgrounds draws Upload, From address and Manage categories in its title row (owner
     * ruling, CA3-08): the list then draws no action row, and the page calls `upload` and
     * `toggleFromAddress`. The picker keeps its row in the list.
     */
    actionsInTitleRow?: boolean;
    /** Out: an upload is running (the title row's Upload shows busy). */
    busyUploading?: boolean;
    /** Under the top toolbar (the picker's manage link). */
    belowToolbar?: Snippet;
    /** Stacking for the dialogs it opens (above the picker). */
    dialogZ?: string;
    /** Out: every category (built-in and yours), as listed. */
    categories?: BackgroundCategory[];
    /** Out: your pictures, as listed. */
    mine?: Picture[];
    /** Out: the list was read (once). */
    loaded?: boolean;
    /** Out: the last read failed. */
    loadFailed?: boolean;
    /** Out: why the last read failed ('' when it didn't): Manage categories says it too. */
    loadError?: string;
  }

  let {
    mode = 'manage', selected = [], multiple = false, onchoose, ondeleted, oneditplace, belowToolbar, dialogZ,
    categories = $bindable([]), mine = $bindable([]), loaded = $bindable(false), loadFailed = $bindable(false),
    loadError = $bindable(''), actionsInTitleRow = false, busyUploading = $bindable(false)
  }: Props = $props();

  const choosing = $derived(mode === 'choose');
  // Element ids: the page's own, and the picker's (both can be on screen: Edit… on a place opens the picker).
  const ids = $derived(
    choosing
      ? { category: 'bg-picker-category', mine: 'bg-picker-mine-heading', builtIn: 'bg-picker-builtin-heading' }
      : { category: 'backgrounds-category', mine: 'mine-heading', builtIn: 'builtin-heading' }
  );
  const UPLOADS_GROUP = GLOBAL_SETTING_GROUPS.find((g) => g.id === 'uploads')!;
  const YOURS_KEY = 'settings-backgrounds-yours';
  const BUILTIN_KEY = 'settings-backgrounds-builtin';

  let listError = $state<string | null>(null);
  let usage = $state<BackgroundUsage | null>(null);
  let usageError = $state<string | null>(null);

  let query = $state('');
  let filterCategory = $state('');
  let sort = $state<BackgroundSort>('name');
  let uploading = $state(false);
  $effect(() => {
    busyUploading = uploading;
  });
  let uploadProgress = $state('');
  let uploadResults = $state<UploadOutcome[]>([]);
  let showFromAddress = $state(false);
  // Thumbnails that didn't load, by URL; the pixel size of those that did (read from the picture itself).
  let thumbFailed = $state<Record<string, boolean>>({});
  let natural = $state<Record<string, { width: number; height: number }>>({});
  // A built-in picture's file size, asked of the server when its bigger picture first opens: the size,
  // 'unknown' (answered, but didn't say), or why it couldn't be checked ("HTTP 404", "no connection").
  let presetBytes = $state<Record<string, number | 'loading' | 'unknown' | { failed: string }>>({});
  let yoursPage = $state(1);
  let yoursSize = $state(readPageSize(YOURS_KEY));
  let builtinPage = $state(1);
  let builtinSize = $state(readPageSize(BUILTIN_KEY));

  // Edit… and Delete.
  let editing = $state<Picture | null>(null);
  let deletingId = $state<string | null>(null);
  let deleter = $state<BackgroundDeleteDialogs>();

  const presets: Picture[] = uniquePresets(
    BACKGROUND_PRESETS.map((p) => ({ id: p.id, name: p.name, url: p.url, category: p.category, source: 'preset' as const }))
  );
  const errText = (e: unknown, fallback: string) => (e instanceof Error && e.message ? e.message : fallback);

  let allCategories = $derived(categories.length ? categories : BACKGROUND_CATEGORIES);
  const categoryName = (id: string) =>
    allCategories.find((c) => c.id === id)?.name ?? BACKGROUND_CATEGORIES.find((c) => c.id === id)?.name ?? id;
  // Unknown (null) while the usage couldn't be read (never "Not used"); the whole layout was read, so a
  // picture that isn't a key is not used.
  const usesOf = (url: string): BackgroundUse[] | null => (usage ? (usage.uses[url] ?? []) : null);
  const bytesOf = (url: string): number | null => {
    const f = usage?.files[url];
    return f && !f.missing ? f.bytes : null;
  };
  let usageStale = $derived(!!usageError && !!usage);

  // The Category list counts both sections. Until your backgrounds have been read the counts are not
  // shown at all (a failed read must not look like an empty category).
  let bothCounts = $derived(loaded ? backgroundCategoryCounts([...mine, ...presets]) : null);
  // THE picture search: the same for Settings › Backgrounds and the picker.
  let found = $derived(searchBackgrounds({ mine, presets, query, category: filterCategory, sort, categoryName, usesOf, bytesOf }));
  // Each list pages when what it shows is longer than 25 (the shared pager's one rule).
  let yoursShown = $derived(paginate(found.yours, yoursPage, yoursSize).items);
  let builtinShown = $derived(paginate(found.builtIn, builtinPage, builtinSize).items);
  // A new search, category or order starts both lists at their first page.
  $effect(() => {
    void query;
    void filterCategory;
    void sort;
    untrack(() => {
      yoursPage = 1;
      builtinPage = 1;
    });
  });

  // No match: "Nothing matches "x" in Network.", and the button resets the Search and Category.
  let chosen = $derived([filterCategory ? categoryName(filterCategory) : '']);
  let searchBox = $state<HTMLInputElement>();
  const clearFind = () => {
    query = '';
    filterCategory = '';
  };
  const SORTS: { value: BackgroundSort; label: string }[] = [
    { value: 'name', label: 'Name' },
    { value: 'most-used', label: 'Most used' },
    { value: 'unused-first', label: 'Not used first' },
    { value: 'largest', label: 'Largest file first' }
  ];

  /**
   * One of Your backgrounds was just added or changed: clear a Search or Category that hides it, show
   * the page that holds it and mark it briefly ($lib/utils/revealRow), so it never lands unseen.
   */
  async function revealBackground(url: string) {
    if (!found.yours.some((p) => p.url === url) && mine.some((p) => p.url === url)) {
      query = '';
      filterCategory = '';
      await tick(); // the new search's "first page" has happened
    }
    const p = pageHolding(found.yours, (x) => x.url === url, yoursSize);
    if (p) yoursPage = p;
    await markRow(`[data-bg-list="${mode}"] ul[aria-label="Your backgrounds"] > [data-bg-url="${CSS.escape(url)}"]`);
  }

  /** Reads Your backgrounds and the categories again (after a category change, say). */
  /** Reads the lists again; resolves to '' or, when the read failed (also shown on the list), its reason. */
  export async function loadList(): Promise<string> {
    try {
      const data = await getBackgrounds();
      categories = data.categories ?? [];
      mine = (data.images ?? []).filter((i) => i.source === 'uploaded');
      listError = null;
      loadError = '';
      loaded = true;
      loadFailed = false;
      return '';
    } catch (e) {
      listError = errorReason(e);
      loadError = listError;
      loadFailed = true;
      return listError;
    }
  }

  async function loadUsage(): Promise<BackgroundUsage | null> {
    try {
      usage = await getBackgroundUsage();
      usageError = null;
      return usage;
    } catch (e) {
      usageError = errorReason(e);
      return null;
    }
  }

  /** After a place's Edit… (or a place found gone): read where pictures are used again; a failure throws, so the row says so. */
  export async function refreshUsage() {
    await loadUsage();
    if (usageError) throw new Error(usageError);
  }

  /** Reads the list and where pictures are used again. */
  export async function reload() {
    await Promise.all([loadList(), loadUsage()]);
  }

  /** A category was deleted (Settings › Backgrounds' Manage categories dialog): the drop-downs leave it. */
  export function categoryDeleted(id: string) {
    if (filterCategory === id) filterCategory = '';
  }

  /** A picture was just added elsewhere (the picker's Try again copied a web address into HOPS): read the list and show it. */
  export async function added(url: string) {
    await reload();
    await revealBackground(url);
  }

  onMount(() => {
    void reload();
  });

  // ── The bigger picture: pixel size from the picture itself (or the server, for yours), file size ──
  function dimsOf(p: Picture): { width: number; height: number } | null {
    const f = usage?.files[p.url];
    if (f && f.width && f.height) return { width: f.width, height: f.height };
    return natural[p.url] ?? null;
  }

  function factsOf(p: Picture, own: boolean): string {
    if (own) {
      const f = usage?.files[p.url];
      if (f?.missing) return 'File missing';
      return pictureFactsText(dimsOf(p), f ? f.bytes : 'unknown');
    }
    const b = presetBytes[p.url] ?? 'loading';
    if (typeof b === 'object') return `${pictureFactsText(dimsOf(p), 'unknown').replace(/ · file size unknown$/, '')} · file size: couldn't check (${b.failed})`;
    return pictureFactsText(dimsOf(p), b);
  }

  /** A built-in picture's file size: asked once (HEAD), "file size unknown" when the server doesn't say. */
  async function lookUpPresetBytes(p: Picture) {
    if (presetBytes[p.url] !== undefined) return;
    presetBytes[p.url] = 'loading';
    try {
      const r = await fetch(presetUrl(p.url), { method: 'HEAD', credentials: 'same-origin' });
      if (!r.ok) {
        // A built-in picture the server doesn't have is a real fault: say so, never "unknown".
        presetBytes[p.url] = { failed: `HTTP ${r.status}` };
        return;
      }
      const len = r.headers.get('content-length');
      const n = Number(len);
      presetBytes[p.url] = len !== null && Number.isFinite(n) && n > 0 ? n : 'unknown';
    } catch {
      presetBytes[p.url] = { failed: 'no connection' };
    }
  }

  function thumbLoaded(url: string, e: Event) {
    const img = e.currentTarget as HTMLImageElement;
    if (img.naturalWidth > 0 && img.naturalHeight > 0 && !natural[url]) natural[url] = { width: img.naturalWidth, height: img.naturalHeight };
  }

  // ── Upload (one or several): every result listed, the first added shown ──
  /** The title row's Upload (actionsInTitleRow). */
  export function upload(files: File[]) {
    void handleFiles(files);
  }
  /** The title row's From address (actionsInTitleRow): shows or hides the panel. */
  export function toggleFromAddress() {
    showFromAddress = !showFromAddress;
  }

  async function handleFiles(files: File[]) {
    uploading = true;
    uploadResults = [];
    const results: UploadOutcome[] = [];
    let firstAdded: string | null = null;
    const added: string[] = [];
    try {
      for (const [i, file] of files.entries()) {
        uploadProgress = uploadingText(i, files.length);
        const bad = backgroundTypeProblem(file);
        if (bad) {
          results.push({ file: file.name, ok: false, message: bad });
          continue;
        }
        try {
          const r = await uploadBackground(file, UPLOADED_BACKGROUND_CATEGORY);
          results.push({ file: file.name, ok: true, message: `Added as "${r.name}"` });
          firstAdded ??= r.url;
          added.push(r.url);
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
    if (firstAdded) await revealBackground(firstAdded);
    if (choosing) {
      // The picker: an upload made here is made to be used (as From address's "Add and use"): the
      // picture is chosen, or every uploaded picture joins the slideshow.
      for (const url of multiple ? added : added.slice(0, 1)) {
        const p = mine.find((x) => x.url === url);
        if (p && !selected.includes(p.url)) onchoose?.(p);
      }
    }
  }

  async function fromAddressAdded(saved: { id: string; url: string; name: string; created: boolean }) {
    showFromAddress = false;
    toast.success(saved.created ? `Added "${saved.name}" to Your backgrounds (From an address)` : `That background was already in Your backgrounds, as "${saved.name}"`);
    await reload();
    await revealBackground(saved.url);
    if (choosing) {
      // The picker: the dialog uses it (HOPS's copy, never the address).
      const p = mine.find((x) => x.url === saved.url);
      if (p && !selected.includes(p.url)) onchoose?.(p);
    }
  }

  // ── Edit… (name and category): the shared Edit picture dialog (Edit icon is the same one) ──
  async function savePicture(p: Picture, changes: { name?: string; category?: string }) {
    await updateBackground(p.id, changes);
  }

  async function afterSave(p: Picture) {
    await loadList();
    await revealBackground(p.url);
  }

  // ── Delete: the one shared flow. Where it is used is read again first, through this list's own read. ──
  async function usageNow(): Promise<BackgroundUsage> {
    const u = await loadUsage();
    if (!u) throw new Error(usageError ?? NO_REASON);
    return u;
  }
</script>

{#snippet row(p: Picture, own: boolean)}
  {@const uses = usesOf(p.url)}
  {@const file = own ? usage?.files[p.url] : undefined}
  {@const broken = (file && file.missing) || thumbFailed[p.url]}
  {@const dims = dimsOf(p)}
  {@const isChosen = choosing && selected.includes(p.url)}
  <UsageGroup
    data-bg-url={p.url}
    data-bg-id={p.id}
    data-chosen={isChosen ? '' : undefined}
    name={p.name}
    shownName={shownIconName(p.name)}
    thumbShape="picture"
    parts={[
      { text: (p.categories ?? [p.category]).map(categoryName).join(', ') },
      ...(own ? [{ text: usage ? fileText(file) : 'Size unknown', ...(file?.missing ? { kind: 'problem' as const } : {}) }] : []),
      ...(thumbFailed[p.url] && !file?.missing ? [{ text: "The background couldn't be loaded", kind: 'problem' as const }] : []),
      ...(isChosen ? [{ text: multiple ? 'In the slideshow' : 'Chosen', kind: 'tag' as const }] : [])
    ]}
    usedText={uses ? usedByLine(uses) : ''}
    places={uses ? uses.map(backgroundPlace) : null}
    stale={usageStale}
    placesLabel={`Where ${p.name} is used`}
    onplacechanged={refreshUsage}
    {oneditplace}
    compact={choosing}
  >
    {#snippet thumb()}
      {#snippet pic(px: number)}
        {#if broken}
          <span class="unavailable" role="img" aria-label="Background unavailable" title="Background unavailable"><Icon icon="mdi:image-off-outline" width={px > 100 ? 48 : 22} /></span>
        {:else if px > 100}
          <img src={presetUrl(p.url)} alt="" decoding="async" />
        {:else}
          <img src={presetUrl(p.url)} alt="" loading="lazy" decoding="async" onload={(e) => thumbLoaded(p.url, e)} onerror={() => (thumbFailed[p.url] = true)} />
        {/if}
      {/snippet}
      <PreviewThumb
        name={p.name}
        source={factsOf(p, own)}
        picture={pic}
        shape="picture"
        largeSize={BACKGROUND_PREVIEW_SIZE}
        aspect={dims ? dims.width / dims.height : null}
        onopen={own ? undefined : () => void lookUpPresetBytes(p)}
      />
    {/snippet}
    {#snippet actions()}
      {#if choosing}
        {#if multiple}
          <Button variant="secondary" size="small" icon={isChosen ? 'mdi:minus' : 'mdi:plus'} ariaLabel={`${isChosen ? 'Remove' : 'Add'} ${p.name} ${isChosen ? 'from' : 'to'} the slideshow`} onclick={() => onchoose?.(p)}>{isChosen ? 'Remove from slideshow' : 'Add to slideshow'}</Button>
        {:else}
          <Button variant="secondary" size="small" icon="mdi:check" ariaLabel={`Choose ${p.name}`} onclick={() => onchoose?.(p)}>Choose</Button>
        {/if}
      {/if}
      {#if own}
        <ActionButton
          action="edit"
          small={choosing}
          onclick={() => (editing = p)}
          ariaLabel={`Edit ${p.name}`}
          title="Rename, or move to another category"
        />
        <ActionButton
          action="delete"
          small={choosing}
          busy={deletingId === p.id}
          disabled={deletingId !== null}
          ariaLabel={`Delete ${p.name}`}
          onclick={() => void deleter?.remove(p)}
        />
      {/if}
    {/snippet}
  </UsageGroup>
{/snippet}

<div class="bg-list" data-bg-list={mode}>
  {#if listError}
    <LoadError what="your backgrounds" error={listError} stale={loaded} note={choosing && !loaded ? 'Only the built-in backgrounds are shown.' : undefined} retryLabel="Retry your backgrounds" onretry={reload} />
  {/if}
  {#if usageError}
    <LoadError
      what="where the backgrounds are used"
      error={`Couldn't work out where the backgrounds are used: ${usageError}`}
      whole
      note={choosing ? 'The search matches names and categories only; deleting still checks first.' : 'Deleting still checks first.'}
      stale={!!usage}
      staleNote="What each background shows is from an earlier check and may be out of date."
      retryLabel="Retry where the backgrounds are used"
      onretry={loadUsage}
    />
  {/if}
  {#if usage?.filesError}
    <LoadError what="the background files" error={usage.filesError} whole retryLabel="Retry the background files" onretry={loadUsage} />
  {/if}

  <!-- One Search, Category and Sort by for both sections below (as Settings › Icons). -->
  <div class="toolbar top-toolbar" role="group" aria-label="Find backgrounds">
    <SearchField class="field grow" bind:value={query} bind:input={searchBox} placeholder="Name, category or where used…"
      found={found.yours.length + found.builtIn.length} total={mine.length + presets.length} narrowed={filterCategory !== ''}
      across="in Your backgrounds and Built-in backgrounds" />
    <!-- A label of its own (for=), so the list's name is "Category", not its options too. -->
    <div class="field">
      <label for={ids.category}>Category</label>
      <CategorySelect
        id={ids.category}
        categories={allCategories}
        counts={bothCounts}
        allLabel="All categories"
        allCount={loaded ? mine.length + presets.length : undefined}
        firstIds={BACKGROUND_FIRST_CATEGORY_IDS}
        headLabel="Your backgrounds"
        bind:value={filterCategory}
      />
    </div>
    <SortBy bind:value={sort} options={SORTS} />
  </div>
  {#if belowToolbar}{@render belowToolbar()}{/if}

  <section class="block" aria-labelledby={ids.mine}>
    <h3 id={ids.mine} class="sub-title">Your backgrounds{#if loaded}{' '}<span class="heading-count">({formatCount(mine.length)})</span>{/if}</h3>
    <p class="muted small hint">Backgrounds you uploaded or added From address, for your dashboards, tabs and folders. HOPS keeps them, so they show with no internet.</p>
    {#if !actionsInTitleRow}
      <div class="toolbar" role="group" aria-label="Background actions">
        <UploadButton
          what="backgrounds"
          inputLabel="Choose backgrounds to upload"
          accept={BACKGROUND_UPLOAD_TYPES}
          {uploading}
          disabled={!loaded}
          onfiles={(f) => void handleFiles(f)}
        />
        <Button variant="secondary" icon="mdi:link-variant" onclick={() => (showFromAddress = !showFromAddress)} disabled={!loaded}>From address</Button>
      </div>
    {/if}
    <!-- Where an upload goes (always Uploads, Tasks 90 and 95), and how to move one: the same line here and in the picker. -->
    <p class="muted small limit-note uploads-note" data-testid="upload-hint">{uploadsHint('Backgrounds')}</p>
    <p class="muted small limit-note uploads-note" data-testid="picture-rights-hint">{PICTURE_RIGHTS_HINT}</p>
    <!-- Where the upload is: the largest file it takes (one sentence, as on Settings › Icons). In the picker
         (opened while editing) it is plain text, never a link that would leave the edit (Task 123). -->
    <p class="muted small limit-note" data-testid="upload-limit">
      The largest background you can upload is set in {#if choosing}Settings › Global settings › {UPLOADS_GROUP.label}{:else}<a class="settings-link" href={`/settings/global#${UPLOADS_GROUP.id}`}>Settings › Global settings › {UPLOADS_GROUP.label}</a>{/if}.
    </p>

    {#if showFromAddress}
      <div class="from-address-panel">
        <IconFromAddress kind="background" addLabel={choosing ? 'Add and use' : 'Add'} onAdded={(s) => void fromAddressAdded(s)} onCancel={() => (showFromAddress = false)} />
      </div>
    {/if}

    {#if uploadProgress}
      <p class="muted" role="status">{uploadProgress}</p>
    {/if}
    {#if uploadResults.length > 0}
      <UploadResults results={uploadResults} noun={{ one: 'background', many: 'backgrounds' }} ondismiss={() => (uploadResults = [])} />
    {/if}

    {#if !loaded && !listError}
      <p class="muted">Loading…</p>
    {:else if loaded}
      {#if mine.length === 0}
        <EmptyState icon="mdi:image-multiple-outline" text="No backgrounds of your own yet. Upload JPEG, PNG, GIF or WebP backgrounds, one or several at a time, or add one From address." />
      {:else if found.yours.length === 0}
        <EmptyState text={nothingMatches(query, chosen)} clear={{ label: clearLabel(chosen), onclick: clearFind, focus: () => searchBox }} />
      {:else}
        <!-- One count: the heading's (n); the pager below says "Showing …" when it pages or a filter is on. -->
        <ul class="bg-rows" class:stale-data={!!listError} aria-label="Your backgrounds">
          {#each yoursShown as p (p.url)}{@render row(p, true)}{/each}
        </ul>
        <Pager listKey={YOURS_KEY} total={found.yours.length} bind:page={yoursPage} bind:size={yoursSize} name="Your backgrounds" />
      {/if}
    {/if}
  </section>

  <section class="block" aria-labelledby={ids.builtIn}>
    <h3 id={ids.builtIn} class="sub-title">Built-in backgrounds <span class="heading-count">({formatCount(presets.length)})</span></h3>
    <p class="muted small hint">
      Backgrounds that come with HOPS. They can't be changed or deleted here. The search above matches their names,
      categories and the places that use them.
    </p>
    {#if found.builtIn.length === 0}
      <EmptyState text={nothingMatches(query, chosen)} clear={{ label: clearLabel(chosen), onclick: clearFind, focus: () => searchBox }} />
    {:else}
      <ul class="bg-rows" aria-label="Built-in backgrounds">
        {#each builtinShown as p (p.url)}{@render row(p, false)}{/each}
      </ul>
      <Pager listKey={BUILTIN_KEY} total={found.builtIn.length} bind:page={builtinPage} bind:size={builtinSize} name="Built-in backgrounds" />
    {/if}
  </section>
</div>

{#if editing}
  {@const target = editing}
  {@const dims = dimsOf(target)}
  <!-- A category deleted since: the list would show its first entry while the old id is still bound (and
       the server refuses it). It starts on Uploads instead, and says why. -->
  {@const known = allCategories.some((c) => c.id === target.category)}
  <EditPictureDialog
    id="background-edit-dialog"
    noun="background"
    name={target.name}
    category={target.category}
    startCategory={known ? target.category : UPLOADED_BACKGROUND_CATEGORY}
    categoryNote={target.category && !known ? 'Its category no longer exists, so it is in Uploads. Choose another to keep it.' : ''}
    categories={allCategories}
    firstIds={BACKGROUND_FIRST_CATEGORY_IDS}
    facts={factsOf(target, true)}
    manage={choosing ? 'backgrounds' : undefined}
    save={(changes) => savePicture(target, changes)}
    onsaved={() => afterSave(target)}
    onclose={() => (editing = null)}
    zIndex={dialogZ}
  >
    {#snippet preview()}
      <!-- The picture large (about 320 px wide, its own proportions). -->
      <div class="dialog-preview" style:aspect-ratio={dims ? `${dims.width} / ${dims.height}` : '16 / 9'}>
        {#if thumbFailed[target.url] || usage?.files[target.url]?.missing}
          <span class="unavailable" role="img" aria-label="Background unavailable"><Icon icon="mdi:image-off-outline" width={48} /></span>
        {:else}
          <img src={presetUrl(target.url)} alt={`Preview of ${target.name}`} />
        {/if}
      </div>
    {/snippet}
  </EditPictureDialog>
{/if}

<BackgroundDeleteDialogs
  bind:this={deleter}
  bind:deletingId
  loadUses={usageNow}
  onDeleted={(p) => {
    ondeleted?.(p);
    return reload();
  }}
  zIndex={dialogZ}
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
    box-sizing: border-box;
    min-height: 2.4rem;
  }

  .hint {
    margin: -0.5rem 0 0.75rem;
  }

  .muted {
    color: var(--text-secondary);
  }

  .small {
    font-size: var(--font-small);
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

  .from-address-panel {
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    padding: 0.75rem 0.9rem;
    margin-bottom: 1rem;
    background: var(--bg-secondary);
  }

  /* One group per picture (shared/UsageGroup.svelte), laid out like the Duplicates groups and Settings › Icons. */
  .bg-rows {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  /* Edit…'s picture: about 320 px wide at its own proportions, never wider than the dialog. */
  .dialog-preview {
    width: 320px;
    max-width: 100%;
    max-height: 50vh;
    align-self: center;
    display: flex;
    align-items: center;
    justify-content: center;
    border-radius: 0.4rem;
    overflow: hidden;
    background: var(--bg-tertiary);
    color: var(--text-secondary);
  }

  .dialog-preview img {
    width: 100%;
    height: 100%;
    object-fit: contain;
  }

  .unavailable {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-secondary);
  }
</style>
