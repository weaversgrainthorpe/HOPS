<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { goto } from '$app/navigation';
  import Icon from '@iconify/svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Modal from '$lib/components/shared/Modal.svelte';
  import PlacesList, { type Place } from '$lib/components/shared/PlacesList.svelte';
  import { toast } from '$lib/stores/toast';
  import { confirm } from '$lib/stores/confirmModal';
  import { dashboardHref } from '$lib/stores/config';
  import { showOnDashboard } from '$lib/utils/showIt';
  import { presetUrl } from '$lib/utils/presetUrl';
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
    backgroundTypeProblem,
    fileText,
    locateTarget,
    matchesBackground,
    placeLabel,
    sortBackgrounds,
    uniquePresets,
    usageShort,
    usageTitle,
    BACKGROUND_UPLOAD_TYPES,
    type BackgroundSort,
    type BackgroundUsage,
    type BackgroundUse
  } from '$lib/backgrounds/backgroundManage';
  import { shownIconName } from '$lib/icons/iconManage';
  import { GLOBAL_SETTING_GROUPS } from '$lib/settings/globalGroups';

  // Settings › Backgrounds: your uploaded background pictures, then the ones that come with HOPS. Each
  // picture says where it is used (every dashboard, tab and folder whose background shows it, read by the
  // server from the saved dashboards), and Locate goes there. Deleting one that is in use names those
  // places and says what they show afterwards. Every failure is shown on the page; names are text only.

  const UPLOADS_GROUP = GLOBAL_SETTING_GROUPS.find((g) => g.id === 'uploads')!;
  const UPLOADED_CATEGORY = 'uploaded';

  type Picture = BackgroundImage & { categories?: string[] };

  let categories = $state<BackgroundCategory[]>([]);
  let mine = $state<Picture[]>([]);
  let listLoaded = $state(false);
  let listError = $state<string | null>(null);
  let usage = $state<BackgroundUsage | null>(null);
  let usageError = $state<string | null>(null);

  let chip = $state('all');
  let query = $state('');
  let sort = $state<BackgroundSort>('name');
  let uploadCategory = $state(UPLOADED_CATEGORY);
  let uploading = $state(false);
  let uploadProgress = $state('');
  let uploadResults = $state<Array<{ file: string; ok: boolean; message: string }>>([]);
  let fileInput = $state<HTMLInputElement | null>(null);
  // Rows whose name is shown whole, and rows whose places list is open, by URL.
  let openName = $state<Record<string, boolean>>({});
  let openPlaces = $state<Record<string, boolean>>({});
  // Thumbnails that didn't load, by URL.
  let thumbFailed = $state<Record<string, boolean>>({});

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

  // The chips filter both lists: All, Uploads (yours), then each category (but Uploaded, which Uploads covers).
  let everything = $derived([...mine, ...presets]);
  // Until your backgrounds have been read, a count that would include them is unknown (null, shown "–"),
  // never 0: a failed read must not look like an empty list.
  let chips = $derived([
    { id: 'all', name: 'All', n: listLoaded ? everything.length : null },
    { id: 'uploads', name: 'Uploads', n: listLoaded ? mine.length : null },
    ...allCategories
      .filter((c) => c.id !== UPLOADED_CATEGORY)
      .map((c) => ({
        id: c.id,
        name: c.name,
        n: listLoaded ? everything.filter((p) => (p.categories ?? [p.category]).includes(c.id)).length : null
      }))
  ]);
  const passes = (p: Picture) => matchesBackground(p, chip, query, categoryName);
  let shownMine = $derived(sortBackgrounds(mine.filter(passes), sort, usesOf, bytesOf));
  let shownPresets = $derived(chip === 'uploads' ? [] : sortBackgrounds(presets.filter(passes), sort, usesOf, bytesOf));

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

  async function reload() {
    await Promise.all([loadList(), loadUsage()]);
  }

  onMount(() => {
    void reload();
  });

  // ── Upload (one or several): the picker's upload, with its size limit and checks ──
  async function handleFiles(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const files = Array.from(input.files ?? []);
    input.value = '';
    if (files.length === 0) return;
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

  // ── Locate ──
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

  function locateUse(u: BackgroundUse) {
    const target = locateTarget(u);
    if (target) showOnDashboard(target);
    else openDashboard(u);
  }

  /** The row's Locate: one place goes there; several open the list of places to choose from. */
  async function locateRow(p: Picture, uses: BackgroundUse[]) {
    if (uses.length === 1) return locateUse(uses[0]);
    openPlaces[p.url] = true;
    await tick();
    document.querySelector<HTMLElement>(`[data-bg-url="${CSS.escape(p.url)}"] .places .locate`)?.focus();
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
  <li class="bg-row" data-bg-url={p.url} data-bg-id={p.id}>
    <div class="thumb">
      {#if (file && file.missing) || thumbFailed[p.url]}
        <Icon icon="mdi:image-off-outline" width={22} />
      {:else}
        <img src={presetUrl(p.url)} alt="" loading="lazy" decoding="async" onerror={() => (thumbFailed[p.url] = true)} />
      {/if}
    </div>
    <div class="meta">
      <!-- The name on one line, cut with "…" (a hash name to its first 8 characters). Click it, or press
           Enter on it, to show the whole name wrapped; it is also the tooltip. -->
      <button
        type="button"
        class="name"
        aria-expanded={!!openName[p.url]}
        aria-label={p.name}
        title={p.name}
        onclick={() => (openName[p.url] = !openName[p.url])}
      >{openName[p.url] ? p.name : shownIconName(p.name)}</button>
      <div class="details-clip"><div class="details">
        <span class="part"><span class="sep" aria-hidden="true">·</span><span class="cat">{(p.categories ?? [p.category]).map(categoryName).join(', ')}</span></span>
        {#if own}
          <span class="part"><span class="sep" aria-hidden="true">·</span><span class="file" class:problem={file?.missing}
            >{usage ? fileText(file) : 'Size unknown'}</span></span>
        {/if}
        {#if thumbFailed[p.url] && !file?.missing}
          <span class="part"><span class="sep" aria-hidden="true">·</span><span class="problem">The picture couldn't be loaded</span></span>
        {/if}
        {#if uses && uses.length > 0}
          <!-- Where used: the short line; open it (click, or Enter) for every place, each with Locate. -->
          <span class="part used-part"><span class="sep" aria-hidden="true">·</span><details
            class="used in-use" class:stale={usageStale} bind:open={openPlaces[p.url]}>
            <summary title={usageTitle(uses)}>{usageShort(uses)}{usageStale ? ' (may be out of date)' : ''}</summary>
            <PlacesList label={`Where ${p.name} is used`} places={placesOf(uses)} />
          </details></span>
        {:else}
          <span class="part"><span class="sep" aria-hidden="true">·</span><span class="used" class:unknown={!uses} class:stale={uses && usageStale}
            >{uses ? usageShort(uses) : 'Where used: unknown'}{uses && usageStale ? ' (may be out of date)' : ''}</span></span>
        {/if}
      </div></div>
    </div>
    <div class="actions">
      <button
        type="button"
        class="btn-secondary"
        disabled={!uses || uses.length === 0}
        aria-label={`Locate ${p.name}`}
        title={!uses ? 'Where it is used is unknown' : uses.length === 0 ? 'Not used, so there is nowhere to go' : uses.length === 1 ? `Show ${placeLabel(uses[0])}` : 'Choose one of the places it is used'}
        onclick={() => uses && void locateRow(p, uses)}
      >Locate</button>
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
    </div>
  </li>
{/snippet}

<header class="section-header">
  <h2 class="section-title">Backgrounds</h2>
</header>
<p class="lede">
  The pictures your dashboards, tabs and folders can use as their background: yours first, then the ones that come with HOPS.
  Each says where it is used, and Locate takes you there.
</p>

{#if listError}
  <div class="alert-error block" role="alert">
    Couldn't load your backgrounds: {listError}
    {#if listLoaded}<br />The list below was loaded earlier and may be out of date.{/if}
    <Button variant="secondary" size="small" icon="mdi:refresh" onclick={() => void loadList()}>Retry</Button>
  </div>
{/if}
{#if usageError}
  <div class="alert-error block" role="alert">
    Couldn't work out where the backgrounds are used: {endSentence(usageError)}{#if usage}{' '}What each picture shows is from an earlier check and may be out of date.{/if}{' '}Deleting checks again first.
    <Button variant="secondary" size="small" icon="mdi:refresh" onclick={() => void loadUsage()}>Retry</Button>
  </div>
{/if}
{#if usage?.filesError}
  <div class="alert-error block" role="alert">{usage.filesError}</div>
{/if}

<div class="chips" role="group" aria-label="Show backgrounds by category">
  {#each chips as c (c.id)}
    <button type="button" class="chip" class:active={chip === c.id} aria-pressed={chip === c.id} onclick={() => (chip = c.id)}>
      {c.name} {#if c.n === null}<span class="badge unknown" title={listError ? "Your backgrounds couldn't be loaded, so this count is unknown" : 'Counting…'}>–</span>{:else}<span class="badge">{c.n}</span>{/if}
    </button>
  {/each}
</div>
<div class="toolbar" role="group" aria-label="Find backgrounds">
  <label class="field grow">
    <span>Search backgrounds</span>
    <input type="search" bind:value={query} placeholder="Name or category…" autocomplete="off" />
  </label>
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
  <h3 id="mine-heading" class="sub-title">Your backgrounds</h3>
  <div class="toolbar" role="group" aria-label="Upload backgrounds">
    <label class="field">
      <span>Upload into</span>
      <select bind:value={uploadCategory} disabled={!listLoaded}>
        {#each allCategories as c (c.id)}
          <option value={c.id}>{c.name}</option>
        {/each}
      </select>
    </label>
    <Button icon="mdi:upload" onclick={() => fileInput?.click()} loading={uploading} disabled={uploading || !listLoaded}>Upload backgrounds</Button>
    <input
      bind:this={fileInput}
      class="file-input"
      type="file"
      multiple
      accept={BACKGROUND_UPLOAD_TYPES.join(',')}
      onchange={handleFiles}
      aria-label="Choose background pictures to upload"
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
          <li class:failed={!r.ok}><span class="file-name">{r.file}</span>: {r.ok ? r.message : `failed: ${r.message}`}</li>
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
        <Icon icon="mdi:image-multiple" />
        <p>No backgrounds of your own yet. Upload JPEG, PNG, GIF or WebP pictures, one or several at a time.</p>
      </div>
    {:else if shownMine.length === 0}
      <p class="muted" role="status">None of your backgrounds match.</p>
    {:else}
      <p class="muted count" role="status">
        {shownMine.length === mine.length ? `${mine.length} background${mine.length === 1 ? '' : 's'}` : `Showing ${shownMine.length} of ${mine.length}`}
      </p>
      <ul class="bg-rows" aria-label="Your backgrounds">
        {#each shownMine as p (p.url)}{@render row(p, true)}{/each}
      </ul>
    {/if}
  {/if}
  <p class="muted small">
    The largest picture you can upload is set in <a href={`/settings/global#${UPLOADS_GROUP.id}`}>Settings › Global settings › {UPLOADS_GROUP.label}</a>.
  </p>
</section>

<section class="block" aria-labelledby="builtin-heading">
  <h3 id="builtin-heading" class="sub-title">Built-in backgrounds</h3>
  <p class="muted small hint">These come with HOPS and can't be changed or deleted. Each says where it is used.</p>
  {#if chip === 'uploads'}
    <p class="muted" role="status">Uploads shows only your own backgrounds. Choose All or a category to see these.</p>
  {:else if shownPresets.length === 0}
    <p class="muted" role="status">None of the built-in backgrounds match.</p>
  {:else}
    <ul class="bg-rows preset-grid" aria-label="Built-in backgrounds">
      {#each shownPresets as p (p.url)}{@render row(p, false)}{/each}
    </ul>
  {/if}
</section>

{#if editing}
  {@const target = editing}
  <Modal id="background-edit-dialog" title="Edit background" titleIcon="mdi:pencil" onClose={() => (editing = null)} maxWidth="460px">
    <form class="dialog-form" onsubmit={(e) => { e.preventDefault(); void saveEdit(); }}>
      <div class="dialog-thumb"><img src={presetUrl(target.url)} alt="" /></div>
      <label class="field">
        <span>Name</span>
        <input type="text" bind:value={editName} maxlength="100" autocomplete="off" />
      </label>
      <label class="field">
        <span>Category</span>
        <select bind:value={editCategory} aria-describedby={editCategoryGone ? 'bg-edit-category-gone' : undefined}>
          {#each allCategories as c (c.id)}
            <option value={c.id}>{c.name}</option>
          {/each}
        </select>
      </label>
      {#if editCategoryGone}
        <p class="muted small" id="bg-edit-category-gone">Its category no longer exists, so Uploaded is chosen. Choose another if you like.</p>
      {/if}
      {#if editError}<p class="field-error" role="alert">{editError}</p>{/if}
      <div class="dialog-actions">
        <ActionButton action="cancel" onclick={() => (editing = null)} />
        <ActionButton action="save" type="submit" busy={editSaving} />
      </div>
    </form>
  </Modal>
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
  .field select {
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

  .file-input {
    display: none;
  }

  .hint {
    margin: -0.5rem 0 0.75rem;
  }

  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
    margin-bottom: 1rem;
  }

  .chip {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    padding: 0.3rem 0.7rem;
    border: 1px solid var(--border);
    border-radius: 9999px;
    background: var(--bg-tertiary);
    color: var(--text-primary);
    font: inherit;
    font-size: 0.85rem;
    cursor: pointer;
  }

  .chip.active {
    background: var(--accent-solid);
    border-color: var(--accent-solid);
    color: var(--on-accent);
  }

  .badge {
    background: var(--accent-solid);
    color: var(--on-accent);
    font-size: 0.75rem;
    padding: 0.125rem 0.4rem;
    border-radius: 9999px;
    font-weight: 600;
    min-width: 1.25rem;
    text-align: center;
  }

  .badge.unknown {
    background: var(--bg-secondary);
    color: var(--text-secondary);
    border: 1px solid var(--border);
  }

  .chip.active .badge {
    background: var(--on-accent);
    color: var(--accent-solid);
  }

  .muted {
    color: var(--text-secondary);
  }

  .small {
    font-size: 0.85rem;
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
  .field-error,
  .problem {
    color: var(--color-error-text);
  }

  .results-summary {
    margin: 0;
    font-weight: 600;
    color: var(--text-primary);
  }

  .file-name {
    overflow-wrap: anywhere;
  }

  .field-error {
    margin: 0.25rem 0 0;
    font-size: 0.875rem;
  }

  /* One bordered row per picture, like Settings › Icons: the picture cropped like a background, the
     name on one line (cut with "…", the full name in its tooltip), a small line of details, and the
     actions on the right. Narrow, the actions drop below; the name never wraps word by word. */
  .bg-rows {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  /* The built-in ones: the same rows, side by side where there is room. */
  .preset-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 24rem), 1fr));
  }

  .bg-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 0.75rem;
    padding: 0.6rem 0.8rem;
    border: 1px solid var(--border);
    border-radius: 0.4rem;
    background: var(--bg-secondary);
    min-width: 0;
  }

  .thumb {
    flex: none;
    width: 64px;
    height: 40px;
    display: flex;
    align-items: center;
    justify-content: center;
    border-radius: 0.3rem;
    overflow: hidden;
    background: var(--bg-tertiary);
    color: var(--text-secondary);
  }

  .thumb img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  .meta {
    flex: 1 1 12rem;
    min-width: 0;
  }

  .name {
    display: block;
    max-width: 100%;
    margin: 0;
    padding: 0;
    border: 0;
    background: none;
    font: inherit;
    font-weight: 600;
    text-align: left;
    color: var(--text-primary);
    cursor: pointer;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .name:focus-visible,
  .used summary:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .name[aria-expanded='true'] {
    white-space: normal;
    overflow-wrap: anywhere;
  }

  /* The parts wrap at any width; the dot of a part that starts a line is clipped (as on Settings › Icons). */
  .details-clip {
    overflow: hidden;
    padding: 3px;
    margin: -3px;
  }

  .details {
    --sep: 1.1em;
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    row-gap: 0.1rem;
    margin-left: calc(-1 * var(--sep));
    font-size: 0.85rem;
    color: var(--text-secondary);
  }

  .part {
    display: inline-flex;
    align-items: baseline;
    min-width: 0;
  }

  .sep {
    flex: none;
    width: var(--sep);
    text-align: center;
  }

  .used {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .used summary {
    cursor: pointer;
  }

  .used-part:has(.used[open]) {
    flex-basis: 100%;
  }

  .used.in-use {
    color: var(--text-primary);
  }

  /* Closed, the places list is out of the layout, so its widest line can't push the summary to a line of
     its own (Task 42's lesson). It is PlacesList's, hence :global. */
  .used:not([open]) :global(.places) {
    display: none;
  }

  .used.in-use :global(.places) {
    margin-top: 0.25rem;
  }

  .used.unknown,
  .used.stale {
    font-style: italic;
  }

  .actions {
    display: flex;
    gap: 0.5rem;
    margin-left: auto;
    flex-wrap: wrap;
    justify-content: flex-end;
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

  .dialog-thumb {
    width: 128px;
    height: 80px;
    border-radius: 0.4rem;
    overflow: hidden;
    background: var(--bg-tertiary);
  }

  .dialog-thumb img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  .dialog-actions {
    display: flex;
    justify-content: flex-end;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
</style>
