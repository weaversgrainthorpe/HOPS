<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import Icon from '@iconify/svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Modal from '$lib/components/shared/Modal.svelte';
  import PlacesList, { type Place } from '$lib/components/shared/PlacesList.svelte';
  import UsageGroup from '$lib/components/shared/UsageGroup.svelte';
  import CategorySelect from '$lib/components/shared/CategorySelect.svelte';
  import Pager from '$lib/components/shared/Pager.svelte';
  import PreviewThumb from '$lib/components/shared/PreviewThumb.svelte';
  import UploadButton from '$lib/components/shared/UploadButton.svelte';
  import PlaceBackgroundEditor from '$lib/components/admin/PlaceBackgroundEditor.svelte';
  import type { BackgroundPlaceRef } from '$lib/editor/reportActions';
  import { goto } from '$app/navigation';
  import { toast } from '$lib/stores/toast';
  import { confirm } from '$lib/stores/confirmModal';
  import { dashboardHref } from '$lib/stores/config';
  import { presetUrl } from '$lib/utils/presetUrl';
  import { paginate, readPageSize, DEFAULT_PAGE_SIZE } from '$lib/utils/pager';
  import {
    getBackgrounds,
    getBackgroundUsage,
    uploadBackground,
    updateBackground,
    deleteBackground,
    type BackgroundImage,
    type BackgroundCategory
  } from '$lib/utils/api';
  import { BACKGROUND_PRESETS, BACKGROUND_CATEGORIES } from '$lib/constants/backgrounds';
  import {
    afterDeleteText,
    backgroundCategoryCounts,
    backgroundTypeProblem,
    fileText,
    locateTarget,
    matchesBackground,
    pictureFactsText,
    placeLabel,
    sortBackgrounds,
    uniquePresets,
    usedByLine,
    BACKGROUND_FIRST_CATEGORY_IDS,
    BACKGROUND_UPLOAD_TYPES,
    type BackgroundSort,
    type BackgroundUsage,
    type BackgroundUse
  } from '$lib/backgrounds/backgroundManage';
  import { shownIconName } from '$lib/icons/iconManage';
  import { GLOBAL_SETTING_GROUPS } from '$lib/settings/globalGroups';
  import { backgroundPlace } from '$lib/usage/places';

  // Settings › Backgrounds, laid out and working as Settings › Icons does (Task 48): one Search,
  // Category and Sort by at the top, filtering both sections: Your backgrounds (uploaded), then the
  // built-in ones (read-only), each paged by the shared pager. Each picture is a group
  // (shared/UsageGroup.svelte) listing every dashboard, tab and folder whose background shows it (read
  // by the server from the saved dashboards), each with Locate and Edit… (its background picker, saved
  // straight to its dashboard). Deleting one that is in use names those places and says what they
  // show afterwards. Every failure is shown on the page; names are text only.

  const UPLOADS_GROUP = GLOBAL_SETTING_GROUPS.find((g) => g.id === 'uploads')!;
  const UPLOADED_CATEGORY = 'uploaded';
  const YOURS_KEY = 'settings-backgrounds-yours';
  const BUILTIN_KEY = 'settings-backgrounds-builtin';
  /** The bigger picture's width, as the brief asks (about 320 px, its own proportions). */
  const LARGE = 320;

  type Picture = BackgroundImage & { categories?: string[] };

  let categories = $state<BackgroundCategory[]>([]);
  let mine = $state<Picture[]>([]);
  let listLoaded = $state(false);
  let listError = $state<string | null>(null);
  let usage = $state<BackgroundUsage | null>(null);
  let usageError = $state<string | null>(null);

  let query = $state('');
  let filterCategory = $state('');
  let sort = $state<BackgroundSort>('name');
  let uploadCategory = $state(UPLOADED_CATEGORY);
  let uploading = $state(false);
  let uploadProgress = $state('');
  let uploadResults = $state<Array<{ file: string; ok: boolean; message: string }>>([]);
  // Thumbnails that didn't load, by URL; the pixel size of those that did (read from the picture itself).
  let thumbFailed = $state<Record<string, boolean>>({});
  let natural = $state<Record<string, { width: number; height: number }>>({});
  // A built-in picture's file size, asked of the server when its bigger picture first opens: the size,
  // 'unknown' (answered, but didn't say), or why it couldn't be checked ("HTTP 404", "no connection").
  let presetBytes = $state<Record<string, number | 'loading' | 'unknown' | { failed: string }>>({});
  // Edit… on a place's background: the picker is the page's (it outlives the row), and what it has to
  // say that isn't a plain success stays here until dismissed (never only a toast).
  let editingPlace = $state<{ ref: BackgroundPlaceRef; seq: number } | null>(null);
  let placeSeq = 0;
  let notices = $state<Array<{ id: number; text: string }>>([]);
  let noticeSeq = 0;
  const notice = (text: string) => (notices = [...notices, { id: ++noticeSeq, text }]);
  let yoursPage = $state(1);
  let yoursSize = $state(readPageSize(YOURS_KEY));
  let builtinPage = $state(1);
  let builtinSize = $state(readPageSize(BUILTIN_KEY));

  // Edit… and Delete.
  let editing = $state<Picture | null>(null);
  let editName = $state('');
  let editCategory = $state('');
  let editError = $state('');
  let editCategoryGone = $state(false);
  let editSaving = $state(false);
  let inUse = $state<{ picture: Picture; uses: BackgroundUse[] } | null>(null);
  let inUseError = $state('');
  let deletingId = $state<string | null>(null);

  const presets: Picture[] = uniquePresets(
    BACKGROUND_PRESETS.map((p) => ({ id: p.id, name: p.name, url: p.url, category: p.category, source: 'preset' as const }))
  );
  /** A message as one sentence: a full stop added only when it doesn't already end with one. */
  const endSentence = (s: string) => (/[.!?]$/.test(s.trim()) ? s.trim() : `${s.trim()}.`);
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
  let bothCounts = $derived(listLoaded ? backgroundCategoryCounts([...mine, ...presets]) : null);
  // The search also finds a picture by the name of a place that uses it.
  const passes = (p: Picture) => matchesBackground(p, filterCategory, query, categoryName, usesOf(p.url));
  let shownMine = $derived(sortBackgrounds(mine.filter(passes), sort, usesOf, bytesOf));
  let shownPresets = $derived(sortBackgrounds(presets.filter(passes), sort, usesOf, bytesOf));
  // Your backgrounds pages only when you have more than 50 (as Your icons); the built-in ones always.
  let yoursPaged = $derived(mine.length > DEFAULT_PAGE_SIZE);
  let yoursShown = $derived(yoursPaged ? paginate(shownMine, yoursPage, yoursSize).items : shownMine);
  let builtinShown = $derived(paginate(shownPresets, builtinPage, builtinSize).items);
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

  /** "None of your backgrounds match "x" in Network." */
  const noMatch = (lead: string) =>
    `${lead}${query.trim() ? ` "${query.trim()}"` : ''}${filterCategory ? ` in ${categoryName(filterCategory)}` : ''}.`;

  async function loadList() {
    try {
      const data = await getBackgrounds();
      categories = data.categories ?? [];
      mine = (data.images ?? []).filter((i) => i.source === 'uploaded');
      listError = null;
      listLoaded = true;
    } catch (e) {
      listError = errText(e, 'the request failed');
    }
  }

  async function loadUsage(): Promise<BackgroundUsage | null> {
    try {
      usage = await getBackgroundUsage();
      usageError = null;
      return usage;
    } catch (e) {
      usageError = errText(e, 'the request failed');
      return null;
    }
  }

  /** After a place's Edit… (or a place found gone): read where pictures are used again; a failure throws, so the row says so. */
  async function refreshUsage() {
    await loadUsage();
    if (usageError) throw new Error(usageError);
  }

  async function reload() {
    await Promise.all([loadList(), loadUsage()]);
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

  // ── Upload (one or several): the picker's upload, with its size limit and checks ──
  async function handleFiles(files: File[]) {
    uploading = true;
    uploadResults = [];
    const results: typeof uploadResults = [];
    try {
      for (const [i, file] of files.entries()) {
        uploadProgress = files.length > 1 ? `Uploading ${i + 1} of ${files.length}…` : 'Uploading…';
        const bad = backgroundTypeProblem(file);
        if (bad) {
          results.push({ file: file.name, ok: false, message: bad });
          continue;
        }
        try {
          const r = await uploadBackground(file, uploadCategory);
          results.push({ file: file.name, ok: true, message: `Added as "${r.name}"` });
        } catch (err) {
          results.push({ file: file.name, ok: false, message: errText(err, 'Upload failed') });
        }
      }
    } finally {
      uploadResults = results;
      uploading = false;
      uploadProgress = '';
    }
    if (results.some((r) => r.ok)) await reload();
  }

  function uploadSummary(rs: typeof uploadResults): string {
    const ok = rs.filter((r) => r.ok).length;
    const bad = rs.length - ok;
    if (bad === 0) return ok === 1 ? 'Added 1 background.' : `Added ${ok} backgrounds.`;
    if (ok === 0) return rs.length === 1 ? "The background wasn't added." : `None of the ${rs.length} backgrounds were added.`;
    return `Added ${ok} of ${rs.length} backgrounds; ${bad} failed.`;
  }

  // ── Delete's list of places: Locate ──
  function placesOf(uses: readonly BackgroundUse[]): Place[] {
    return uses.map((u, i) => {
      const target = locateTarget(u);
      const label = placeLabel(u);
      return target
        ? { key: String(i), label, locate: target }
        : { key: String(i), label, open: () => openDashboard(u) };
    });
  }

  function openDashboard(u: BackgroundUse) {
    goto(dashboardHref(u.dashboardPath)).catch((e) => toast.error(`Couldn't open "${u.dashboard}": ${errText(e, 'navigation failed')}`));
  }

  // ── Edit… (name and category) ──
  function startEdit(p: Picture) {
    editing = p;
    editName = p.name;
    // A category deleted since: the list would show its first entry while the old id is still bound (and
    // the server refuses it). Start on Uploaded instead, and say why.
    const known = allCategories.some((c) => c.id === p.category);
    editCategory = known ? p.category : UPLOADED_CATEGORY;
    editCategoryGone = !!p.category && !known;
    editError = '';
  }

  async function saveEdit() {
    if (!editing) return;
    const name = editName.trim();
    if (!name) {
      editError = 'Give the picture a name.';
      return;
    }
    if (name.length > 100) {
      editError = 'The name is too long (at most 100 characters).';
      return;
    }
    editSaving = true;
    try {
      await updateBackground(editing.id, { name, category: editCategory });
      toast.success(`Saved "${name}"`);
      editing = null;
      await loadList();
    } catch (e) {
      editError = `Couldn't save it: ${errText(e, 'the request failed')}`;
    } finally {
      editSaving = false;
    }
  }

  // ── Delete: where it is used is read again first, so the question is never from an old list ──
  async function remove(p: Picture) {
    const fresh = await loadUsage();
    const uses = fresh ? (fresh.uses[p.url] ?? []) : null;
    if (uses && uses.length > 0) {
      inUse = { picture: p, uses };
      inUseError = '';
      return;
    }
    const ok = await confirm({
      title: 'Delete background',
      message: uses
        ? `Delete "${p.name}"? No dashboard, tab or folder uses it.`
        : `Delete "${p.name}"? Where it is used couldn't be checked (${usageError ?? 'the request failed'}). Any dashboard, tab or folder that uses it will show no picture there, and is marked "Background image couldn't be loaded" in edit mode.`,
      confirmText: 'Delete',
      confirmStyle: 'danger'
    });
    if (!ok) return;
    await doDelete(p);
  }

  async function doDelete(p: Picture) {
    deletingId = p.id;
    try {
      await deleteBackground(p.id);
      inUse = null;
      toast.success(`Deleted "${p.name}"`);
      await reload();
    } catch (e) {
      if (inUse) inUseError = `Couldn't delete it: ${errText(e, 'the request failed')}`;
      else toast.error(`Couldn't delete "${p.name}": ${errText(e, 'the request failed')}`);
    } finally {
      deletingId = null;
    }
  }
</script>

{#snippet row(p: Picture, own: boolean)}
  {@const uses = usesOf(p.url)}
  {@const file = own ? usage?.files[p.url] : undefined}
  {@const broken = (file && file.missing) || thumbFailed[p.url]}
  {@const dims = dimsOf(p)}
  <UsageGroup
    data-bg-url={p.url}
    data-bg-id={p.id}
    name={p.name}
    shownName={shownIconName(p.name)}
    thumbShape="picture"
    parts={[
      { text: (p.categories ?? [p.category]).map(categoryName).join(', ') },
      ...(own ? [{ text: usage ? fileText(file) : 'Size unknown', ...(file?.missing ? { kind: 'problem' as const } : {}) }] : []),
      ...(thumbFailed[p.url] && !file?.missing ? [{ text: "The picture couldn't be loaded", kind: 'problem' as const }] : [])
    ]}
    usedText={uses ? usedByLine(uses) : ''}
    places={uses ? uses.map(backgroundPlace) : null}
    stale={usageStale}
    placesLabel={`Where ${p.name} is used`}
    onplacechanged={refreshUsage}
    oneditplace={(ref) => (editingPlace = { ref, seq: ++placeSeq })}
  >
    {#snippet thumb()}
      {#snippet pic(px: number)}
        {#if broken}
          <span class="unavailable" role="img" aria-label="Picture unavailable" title="Picture unavailable"><Icon icon="mdi:image-off-outline" width={px > 100 ? 48 : 22} /></span>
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
        largeSize={LARGE}
        aspect={dims ? dims.width / dims.height : null}
        onopen={own ? undefined : () => void lookUpPresetBytes(p)}
      />
    {/snippet}
    {#snippet actions()}
      {#if own}
        <button
          type="button"
          class="btn-secondary"
          onclick={() => startEdit(p)}
          aria-label={`Edit ${p.name}`}
          title="Rename, or move to another category"
        ><Icon icon="mdi:pencil" width={18} />Edit…</button>
        <ActionButton
          action="delete"
          busy={deletingId === p.id}
          disabled={deletingId !== null}
          ariaLabel={`Delete ${p.name}`}
          onclick={() => void remove(p)}
        />
      {/if}
    {/snippet}
  </UsageGroup>
{/snippet}

<header class="section-header">
  <h2 class="section-title">Backgrounds</h2>
</header>
<p class="lede">
  Your own backgrounds, then the ones that come with HOPS. Under each picture are the dashboards, tabs and folders that use it,
  each with Locate and Edit…, so you can change them or delete a picture safely.
</p>

{#if listError}
  <div class="alert-error block" role="alert">
    Couldn't load your backgrounds: {listError}
    {#if listLoaded}<br />The backgrounds below were loaded earlier and may be out of date.{/if}
    <Button variant="secondary" size="small" icon="mdi:refresh" onclick={() => void reload()}>Retry</Button>
  </div>
{/if}
{#if usageError}
  <div class="alert-error block" role="alert">
    Couldn't work out where the backgrounds are used: {endSentence(usageError)}{#if usage}{' '}What each picture shows is from an earlier check and may be out of date.{/if}{' '}Deleting still checks first.
    <Button variant="secondary" size="small" icon="mdi:refresh" onclick={() => void loadUsage()}>Retry</Button>
  </div>
{/if}
{#if usage?.filesError}
  <div class="alert-error block" role="alert">{usage.filesError}</div>
{/if}

{#each notices as n (n.id)}
  <div class="alert-error block page-notice" role="alert" data-page-notice>
    {n.text}
    <Button variant="secondary" size="small" onclick={() => (notices = notices.filter((x) => x.id !== n.id))}>Dismiss</Button>
  </div>
{/each}

<!-- One Search, Category and Sort by for both sections below (as Settings › Icons). -->
<div class="toolbar top-toolbar" role="group" aria-label="Find backgrounds">
  <label class="field grow">
    <span>Search backgrounds</span>
    <input type="search" bind:value={query} placeholder="Name, category, or where it is used…" autocomplete="off" />
  </label>
  <!-- A label of its own (for=), so the list's name is "Category", not its options too. -->
  <div class="field">
    <label for="backgrounds-category">Category</label>
    <CategorySelect
      id="backgrounds-category"
      categories={allCategories}
      counts={bothCounts}
      allLabel="All categories"
      firstIds={BACKGROUND_FIRST_CATEGORY_IDS}
      bind:value={filterCategory}
    />
  </div>
  <label class="field">
    <span>Sort by</span>
    <select bind:value={sort}>
      <option value="name">Name</option>
      <option value="most-used">Most used</option>
      <option value="unused-first">Not used first</option>
      <option value="largest">Largest file first</option>
    </select>
  </label>
</div>

<section class="block" aria-labelledby="mine-heading">
  <h3 id="mine-heading" class="sub-title">Your backgrounds{#if listLoaded}{' '}<span class="heading-count">({shownMine.length})</span>{/if}</h3>
  <p class="muted small hint">Pictures you uploaded, for your dashboards, tabs and folders.</p>
  <div class="toolbar" role="group" aria-label="Add backgrounds">
    <div class="field">
      <label for="backgrounds-upload-into">Upload into</label>
      <CategorySelect
        id="backgrounds-upload-into"
        categories={allCategories}
        firstIds={BACKGROUND_FIRST_CATEGORY_IDS}
        bind:value={uploadCategory}
        disabled={!listLoaded}
      />
    </div>
    <UploadButton
      what="backgrounds"
      inputLabel="Choose background pictures to upload"
      accept={BACKGROUND_UPLOAD_TYPES}
      {uploading}
      disabled={!listLoaded}
      onfiles={(f) => void handleFiles(f)}
    />
  </div>
  {#if uploadProgress}
    <p class="muted" role="status">{uploadProgress}</p>
  {/if}
  {#if uploadResults.length > 0}
    {@const failed = uploadResults.filter((r) => !r.ok)}
    <div class="upload-results" class:has-failed={failed.length > 0} role={failed.length ? 'alert' : 'status'}>
      <p class="results-summary">{uploadSummary(uploadResults)}</p>
      <ul>
        {#each uploadResults as r, i (i)}
          <li class:failed={!r.ok}><span class="file">{r.file}</span>: {r.ok ? r.message : `failed: ${r.message}`}</li>
        {/each}
      </ul>
      <Button variant="ghost" size="small" onclick={() => (uploadResults = [])}>Dismiss</Button>
    </div>
  {/if}

  {#if !listLoaded && !listError}
    <p class="muted">Loading…</p>
  {:else if listLoaded}
    {#if mine.length === 0}
      <div class="empty-state">
        <Icon icon="mdi:image-multiple-outline" />
        <p>No backgrounds of your own yet. Upload JPEG, PNG, GIF or WebP pictures, one or several at a time.</p>
      </div>
    {:else if shownMine.length === 0}
      <p class="muted" role="status">{noMatch('None of your backgrounds match')}</p>
    {:else}
      <!-- One count: this line, or the pager's "Showing x–y of n" once Your backgrounds pages. -->
      {#if !yoursPaged}
        <p class="muted count" role="status">
          {shownMine.length === mine.length ? `${mine.length} background${mine.length === 1 ? '' : 's'}` : `Showing ${shownMine.length} of ${mine.length}`}
        </p>
      {/if}
      <ul class="bg-rows" aria-label="Your backgrounds">
        {#each yoursShown as p (p.url)}{@render row(p, true)}{/each}
      </ul>
      {#if yoursPaged}
        <Pager listKey={YOURS_KEY} total={shownMine.length} bind:page={yoursPage} bind:size={yoursSize} name="Your backgrounds" />
      {/if}
    {/if}
  {/if}
  <p class="muted small limit-note">
    The largest picture you can upload is set in <a href={`/settings/global#${UPLOADS_GROUP.id}`}>Settings › Global settings › {UPLOADS_GROUP.label}</a>.
  </p>
</section>

<section class="block" aria-labelledby="builtin-heading">
  <h3 id="builtin-heading" class="sub-title">Built-in backgrounds <span class="heading-count">({shownPresets.length})</span></h3>
  <p class="muted small hint">
    Pictures that come with HOPS. They can't be changed or deleted here. The search at the top of the page matches their names,
    categories and the places that use them.
  </p>
  {#if shownPresets.length === 0}
    <p class="muted" role="status">{noMatch('No built-in backgrounds match')}</p>
  {:else}
    <ul class="bg-rows" aria-label="Built-in backgrounds">
      {#each builtinShown as p (p.url)}{@render row(p, false)}{/each}
    </ul>
    <Pager listKey={BUILTIN_KEY} total={shownPresets.length} bind:page={builtinPage} bind:size={builtinSize} name="Built-in backgrounds" />
  {/if}
</section>

{#if editing}
  {@const target = editing}
  {@const dims = dimsOf(target)}
  <Modal id="background-edit-dialog" title="Edit background" titleIcon="mdi:pencil" onClose={() => (editing = null)} maxWidth="460px">
    <form class="dialog-form" onsubmit={(e) => { e.preventDefault(); void saveEdit(); }}>
      <!-- The picture large (about 320 px wide, its own proportions), as Edit… on Settings › Icons shows the icon. -->
      <div class="dialog-preview" style:aspect-ratio={dims ? `${dims.width} / ${dims.height}` : '16 / 9'}>
        {#if thumbFailed[target.url] || usage?.files[target.url]?.missing}
          <span class="unavailable" role="img" aria-label="Picture unavailable"><Icon icon="mdi:image-off-outline" width={48} /></span>
        {:else}
          <img src={presetUrl(target.url)} alt={`Preview of ${target.name}`} />
        {/if}
      </div>
      <p class="muted small preview-facts">{factsOf(target, true)}</p>
      <label class="field">
        <span>Name</span>
        <input type="text" bind:value={editName} maxlength="100" autocomplete="off" />
      </label>
      <div class="field">
        <label for="bg-edit-category">Category</label>
        <CategorySelect
          id="bg-edit-category"
          categories={allCategories}
          firstIds={BACKGROUND_FIRST_CATEGORY_IDS}
          bind:value={editCategory}
          aria-describedby={editCategoryGone ? 'bg-edit-category-gone' : undefined}
        />
      </div>
      {#if editCategoryGone}
        <p class="muted small" id="bg-edit-category-gone">Its category no longer exists, so Uploads is chosen. Choose another if you like.</p>
      {/if}
      {#if editError}<p class="field-error" role="alert">{editError}</p>{/if}
      <div class="dialog-actions">
        <ActionButton action="cancel" onclick={() => (editing = null)} />
        <ActionButton action="save" type="submit" busy={editSaving} />
      </div>
    </form>
  </Modal>
{/if}

{#if editingPlace}
  {#key editingPlace.seq}
    {@const seq = editingPlace.seq}
    <!-- A replaced editor's late close (its open was still pending) must not close the newer picker. -->
    <PlaceBackgroundEditor
      place={editingPlace.ref}
      onchanged={refreshUsage}
      onnotice={notice}
      onclose={() => {
        if (editingPlace?.seq === seq) editingPlace = null;
      }}
    />
  {/key}
{/if}

{#if inUse}
  {@const target = inUse}
  <Modal id="background-in-use" title="Delete background" titleIcon="mdi:alert-outline" onClose={() => (inUse = null)} maxWidth="560px">
    <div class="dialog-form">
      <p>"{target.picture.name}" is used by {target.uses.length === 1 ? 'this place' : `these ${target.uses.length} places`}:</p>
      <PlacesList label="Where it is used" places={placesOf(target.uses)} />
      <p>If you delete it: {afterDeleteText(target.uses)}</p>
      {#if inUseError}<p class="field-error" role="alert">{inUseError}</p>{/if}
      <div class="dialog-actions">
        <!-- A "don't do it" choice: a plain secondary button, no icon (like Keep editing). -->
        <button type="button" class="btn-secondary" onclick={() => (inUse = null)}>Keep picture</button>
        <ActionButton action="delete" label="Delete anyway" busy={deletingId === target.picture.id} onclick={() => void doDelete(target.picture)} />
      </div>
    </div>
  </Modal>
{/if}

<style>
  .block {
    margin-bottom: 1.75rem;
  }

  .sub-title {
    font-size: 1.05rem;
    margin: 0 0 0.75rem;
    color: var(--text-primary);
  }

  .heading-count {
    font-weight: 400;
    color: var(--text-secondary);
  }

  .top-toolbar {
    margin-bottom: 1.25rem;
  }

  .alert-error :global(button) {
    margin-left: 0.5rem;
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
    font-size: 0.85rem;
    color: var(--text-secondary);
  }

  .field.grow {
    flex: 1 1 14rem;
  }

  .field input,
  .field :global(select) {
    padding: 0.45rem 0.6rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-secondary);
    color: var(--text-primary);
    font: inherit;
    font-size: 0.9rem;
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
    font-size: 0.85rem;
  }

  .limit-note {
    margin: 0.75rem 0 0;
  }

  .small a {
    color: var(--text-primary);
    text-decoration: underline;
  }

  .count {
    margin: 0 0 0.5rem;
    font-size: 0.85rem;
  }

  .upload-results {
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    padding: 0.6rem 0.9rem;
    margin-bottom: 1rem;
    background: var(--bg-secondary);
  }

  .upload-results.has-failed {
    border-color: var(--color-error);
  }

  .upload-results ul {
    margin: 0.25rem 0 0.5rem;
    padding-left: 1.2rem;
  }

  .upload-results li.failed,
  .field-error {
    color: var(--color-error-text);
  }

  .results-summary {
    margin: 0;
    font-weight: 600;
    color: var(--text-primary);
  }

  .file {
    overflow-wrap: anywhere;
  }

  .field-error {
    margin: 0.25rem 0 0;
    font-size: 0.875rem;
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

  .dialog-form {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .dialog-form p {
    margin: 0;
    color: var(--text-primary);
    overflow-wrap: anywhere;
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

  .dialog-form .preview-facts {
    margin: -0.25rem 0 0;
    text-align: center;
    color: var(--text-secondary);
  }

  .unavailable {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-secondary);
  }

  .dialog-actions {
    display: flex;
    justify-content: flex-end;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
</style>
