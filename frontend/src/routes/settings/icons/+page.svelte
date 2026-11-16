<script lang="ts">
  import { iconSrc } from '$lib/utils/packagedIcon';
  import { onMount } from 'svelte';
  import Icon, { listIcons } from '@iconify/svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import IconManageDialogs from '$lib/components/admin/IconManageDialogs.svelte';
  import CategoryRenameForm from '$lib/components/admin/CategoryRenameForm.svelte';
  import IconFromAddress from '$lib/components/admin/IconFromAddress.svelte';
  import { toast } from '$lib/stores/toast';
  import { uploadIcon, getIconUsage, getPackagedIcons, createIconCategory } from '$lib/utils/api';
  import { iconLibrary, loadIconLibrary } from '$lib/icons/iconLibrary';
  import {
    categoryCounts,
    filterIcons,
    iconSourceTag,
    isUploadedIcon,
    nameFromFile,
    nameProblem,
    newCategoryId,
    uploadSummary,
    uploadTypeProblem,
    shownIconName,
    sortIcons,
    usageShort,
    usageTitle,
    usePlace,
    userCategories,
    ICON_UPLOAD_TYPES,
    YOUR_ICONS,
    type IconUsage,
    type IconSort,
    type IconUse,
    type UploadOutcome
  } from '$lib/icons/iconManage';
  import { GLOBAL_SETTING_GROUPS } from '$lib/settings/globalGroups';
  import PackagedIcons from '$lib/components/admin/PackagedIcons.svelte';
  import { packagedCounts, type PackagedInfo } from '$lib/icons/packagedIcons';

  // Settings › Icons: Your icons (uploaded, or saved by HOPS from your devices' own pages; the
  // picker's "Your icons", read from the same shared library) and their own categories, then the
  // packaged icons (read-only, searchable). Each icon says where it is used, computed by the server
  // from the stored dashboards; deleting one that is in use lists those places first. The manage
  // dialogs and From address are shared with the icon picker, so both offer the same actions.
  // Every failure is shown on the page; names are text only.

  const DEFAULT_CATEGORY = 'uploads'; // the built-in Uploads category; the icon editor uses it too
  const FOUND_CATEGORY = 'found'; // the built-in Found on your network category (pages' own icons, From address)
  const UPLOADS_GROUP = GLOBAL_SETTING_GROUPS.find((g) => g.id === 'uploads')!;

  let usage = $state<IconUsage | null>(null);
  let usageError = $state<string | null>(null);
  // What ships with HOPS, counted by the server (the Dashboard Icons files, the preset rows).
  let packaged = $state<PackagedInfo | null>(null);
  let packagedError = $state<string | null>(null);

  let query = $state('');
  let filterCategory = $state('');
  let uploadCategory = $state(DEFAULT_CATEGORY);
  let uploading = $state(false);
  let uploadProgress = $state('');
  let uploadResults = $state<UploadOutcome[]>([]);
  let fileInput = $state<HTMLInputElement | null>(null);
  let showFromAddress = $state(false);
  let sort = $state<IconSort>('name');
  // The rows whose name is shown whole (clicked open).
  let openName = $state<Record<string, boolean>>({});

  // Edit icon, Delete (with where it is used) and Delete category: the shared dialogs.
  let manage = $state<IconManageDialogs | null>(null);
  let deletingId = $state<string | null>(null);

  // Categories.
  let newCategoryName = $state('');
  let categoryError = $state('');
  let addingCategory = $state(false);
  let renamingId = $state<string | null>(null);
  let catBusy = $state(false);

  let lib = $derived($iconLibrary);
  let loadFailed = $derived(lib.state === 'failed');
  let loaded = $derived(lib.loadedAt !== null);
  let categories = $derived([...lib.categories].sort((a, b) => a.order - b.order));
  let uploads = $derived(lib.icons.filter(isUploadedIcon));
  let shown = $derived(filterIcons(lib.icons, query, filterCategory));
  let counts = $derived(categoryCounts(lib.icons));
  let uploadCounts = $derived(categoryCounts(uploads));
  let mine = $derived(userCategories(lib.categories));
  let builtIns = $derived(categories.filter((c) => c.isPreset));
  // The category chips above Your icons: the categories that hold your icons (Uploads, Found on your
  // network and your own), each counting the icons it shows below.
  let chipCategories = $derived(categories.filter((c) => !c.isPreset || c.id === DEFAULT_CATEGORY || c.id === FOUND_CATEGORY));
  // The offline Iconify bundle, counted from what is registered in this page.
  const bundledCounts = packagedCounts(listIcons(''));
  const bundledCount = bundledCounts.total;
  const fmt = (n: number) => n.toLocaleString('en-GB');

  const categoryName = (id: string) => lib.categories.find((c) => c.id === id)?.name ?? id;
  // Unknown (null) when the usage couldn't be read or doesn't cover this icon yet (never "Not used").
  const usesOf = (id: string): IconUse[] | null => (usage && Object.hasOwn(usage.icons, id) ? usage.icons[id] : null);
  // The last usage refresh failed: what is shown is from an earlier check and may be out of date.
  let usageStale = $derived(!!usageError && !!usage);
  let sorted = $derived(sortIcons(shown, sort, usesOf));
  const errText = (e: unknown, fallback: string) => (e instanceof Error && e.message ? e.message : fallback);

  async function loadUsage() {
    try {
      usage = await getIconUsage();
      usageError = null;
    } catch (e) {
      usageError = errText(e, 'the request failed');
    }
  }

  async function loadPackaged() {
    try {
      packaged = await getPackagedIcons();
      packagedError = null;
    } catch (e) {
      packagedError = errText(e, 'the request failed');
    }
  }

  async function reload() {
    await Promise.all([loadIconLibrary(), loadUsage()]);
  }

  onMount(() => {
    void reload();
    void loadPackaged();
  });

  // ── Upload (one or several) ──────────────────────────────────────────
  async function handleFiles(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const files = Array.from(input.files ?? []);
    input.value = '';
    if (files.length === 0) return;
    uploading = true;
    uploadResults = [];
    const results: UploadOutcome[] = [];
    try {
      for (const [i, file] of files.entries()) {
        uploadProgress = files.length > 1 ? `Uploading ${i + 1} of ${files.length}…` : 'Uploading…';
        const bad = uploadTypeProblem(file);
        if (bad) {
          results.push({ file: file.name, ok: false, message: bad });
          continue;
        }
        try {
          const r = await uploadIcon(file, { categoryId: uploadCategory, name: nameFromFile(file.name) });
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


  // ── Categories ───────────────────────────────────────────────────────
  async function addCategory(e: Event) {
    e.preventDefault();
    const problem = nameProblem(newCategoryName, 'category');
    if (problem) {
      categoryError = problem;
      return;
    }
    const name = newCategoryName.trim();
    if (lib.categories.some((c) => c.name.toLowerCase() === name.toLowerCase())) {
      categoryError = `There is already a category called "${name}".`;
      return;
    }
    addingCategory = true;
    try {
      const order = lib.categories.reduce((m, c) => Math.max(m, c.order), 0) + 1;
      await createIconCategory({ id: newCategoryId(name), name, icon: 'mdi:folder-outline', order });
      newCategoryName = '';
      categoryError = '';
      toast.success(`Added category "${name}"`);
      await loadIconLibrary();
    } catch (err) {
      categoryError = `Couldn't add the category: ${errText(err, 'the request failed')}`;
    } finally {
      addingCategory = false;
    }
  }

</script>

<header class="section-header">
  <h2 class="section-title">Icons</h2>
</header>
<p class="lede">
  Your own icons, then the icons that come with HOPS. Each of yours says where it is used, so you can delete one safely.
</p>

{#if loadFailed}
  <div class="alert-error block" role="alert">
    Couldn't load the icons: {lib.error}
    {#if loaded}<br />The icons below were loaded earlier and may be out of date.{/if}
    <Button variant="secondary" size="small" icon="mdi:refresh" onclick={() => void reload()}>Retry</Button>
  </div>
{/if}
{#if usageError}
  <div class="alert-error block" role="alert">
    Couldn't work out where the icons are used: {usageError}.{#if usage}{' '}What each icon shows is from an earlier check and may be out of date.{/if}{' '}Deleting still checks first.
    <Button variant="secondary" size="small" icon="mdi:refresh" onclick={() => void loadUsage()}>Retry</Button>
  </div>
{/if}

<section class="block" aria-labelledby="uploads-heading">
  <h3 id="uploads-heading" class="sub-title">{YOUR_ICONS.name}</h3>
  <p class="muted small hint">{YOUR_ICONS.hint}.</p>
  {#if loaded}
    <div class="chips" role="group" aria-label="Show your icons by category">
      <button type="button" class="chip" class:active={filterCategory === ''} aria-pressed={filterCategory === ''} onclick={() => (filterCategory = '')}>
        All {YOUR_ICONS.name.toLowerCase()} <span class="badge">{uploads.length}</span>
      </button>
      {#each chipCategories as c (c.id)}
        <button type="button" class="chip" class:active={filterCategory === c.id} aria-pressed={filterCategory === c.id} onclick={() => (filterCategory = c.id)}>
          {c.name} <span class="badge">{uploadCounts.get(c.id) ?? 0}</span>
        </button>
      {/each}
    </div>
  {/if}
  <div class="toolbar" role="group" aria-label="Find your icons">
    <label class="field grow">
      <span>Search icons</span>
      <input type="search" bind:value={query} placeholder="Name…" autocomplete="off" />
    </label>
    <label class="field">
      <span>Show category</span>
      <select bind:value={filterCategory}>
        <option value="">All categories</option>
        {#each categories as c (c.id)}
          <option value={c.id}>{c.name} ({uploadCounts.get(c.id) ?? 0})</option>
        {/each}
      </select>
    </label>
    <label class="field">
      <span>Sort by</span>
      <select bind:value={sort}>
        <option value="name">Name</option>
        <option value="most-used">Most used</option>
        <option value="unused-first">Not used first</option>
      </select>
    </label>
  </div>
  <div class="toolbar" role="group" aria-label="Add icons">
    <label class="field">
      <span>Upload into</span>
      <select bind:value={uploadCategory} disabled={!loaded}>
        {#each categories as c (c.id)}
          <option value={c.id}>{c.name}</option>
        {/each}
      </select>
    </label>
    <Button icon="mdi:upload" onclick={() => fileInput?.click()} loading={uploading} disabled={uploading || !loaded}>Upload icons</Button>
    <Button variant="secondary" icon="mdi:link-variant" onclick={() => (showFromAddress = !showFromAddress)} disabled={!loaded}>From address</Button>
    <input
      bind:this={fileInput}
      class="file-input"
      type="file"
      multiple
      accept={ICON_UPLOAD_TYPES.join(',')}
      onchange={handleFiles}
      aria-label="Choose icon images to upload"
    />
  </div>

  {#if showFromAddress}
    <div class="from-address-panel">
      <IconFromAddress
        onAdded={(saved) => {
          showFromAddress = false;
          toast.success(saved.created ? `Added "${saved.name}" to ${YOUR_ICONS.name} (From an address)` : `That picture was already in ${YOUR_ICONS.name}, as "${saved.name}"`);
          void loadUsage();
        }}
        onCancel={() => (showFromAddress = false)}
      />
    </div>
  {/if}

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

  {#if !loaded && !loadFailed}
    <p class="muted">Loading…</p>
  {:else if loaded}
    {#if uploads.length === 0}
      <div class="empty-state">
        <Icon icon="mdi:image-multiple-outline" />
        <p>No icons of your own yet. Upload PNG, JPG, GIF, WebP or SVG images, one or several at a time, or add one From address.</p>
      </div>
    {:else if shown.length === 0}
      <p class="muted" role="status">None of your icons match{query.trim() ? ` "${query.trim()}"` : ''}{filterCategory ? ` in ${categoryName(filterCategory)}` : ''}.</p>
    {:else}
      <p class="muted count" role="status">
        {shown.length === uploads.length ? `${uploads.length} icon${uploads.length === 1 ? '' : 's'}` : `Showing ${shown.length} of ${uploads.length}`}
      </p>
      <ul class="icon-rows" aria-label={YOUR_ICONS.name}>
        {#each sorted as icon (icon.id)}
          {@const uses = usesOf(icon.id)}
          <li class="icon-row" data-icon-id={icon.id}>
            <div class="thumb"><img src={iconSrc(icon.imageUrl)} alt="" loading="lazy" decoding="async" /></div>
            <div class="meta">
              <!-- The name on one line, cut with "…" (a hash name to its first 8 characters). Click it, or
                   press Enter on it, to show the whole name wrapped; it is also the tooltip. -->
              <button
                type="button"
                class="name"
                aria-expanded={!!openName[icon.id]}
                aria-label={icon.name}
                title={icon.name}
                onclick={() => (openName[icon.id] = !openName[icon.id])}
              >{openName[icon.id] ? icon.name : shownIconName(icon.name)}</button>
              <!-- Each part starts with its dot; the clip hides the dot of whichever part starts a line, so a
                   wrapped line never ends (or starts) with a lone "·". -->
              <div class="details-clip"><div class="details">
                <span class="part"><span class="sep" aria-hidden="true">·</span><span class="cat">{categoryName(icon.categoryId)}</span></span>
                <span class="part"><span class="sep" aria-hidden="true">·</span><span class="source-tag">{iconSourceTag(icon)}</span></span>
                {#if uses && uses.length > 0}
                  <!-- Where used: the short line; open it (click, or Enter) for every place. -->
                  <span class="part used-part"><span class="sep" aria-hidden="true">·</span><details class="used in-use" class:stale={usageStale}>
                    <summary title={usageTitle(uses)}>{usageShort(uses)}{usageStale ? ' (may be out of date)' : ''}</summary>
                    <ul class="places" aria-label={`Where ${icon.name} is used`}>
                      {#each uses as u, i (i)}<li>{usePlace(u)}</li>{/each}
                    </ul>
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
                onclick={() => manage?.edit(icon)}
                aria-label={`Edit ${icon.name}`}
                title="Rename, or move to another category"
              ><Icon icon="mdi:pencil" width={18} />Edit…</button>
              <ActionButton
                action="delete"
                busy={deletingId === icon.id}
                disabled={deletingId !== null}
                ariaLabel={`Delete ${icon.name}`}
                onclick={() => void manage?.remove(icon)}
              />
            </div>
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</section>

<section class="block" aria-labelledby="categories-heading">
  <h3 id="categories-heading" class="sub-title">Your categories</h3>
  {#if loaded}
    {#if mine.length === 0}
      <p class="muted">You haven't added any categories yet.</p>
    {:else}
      <ul class="cat-list" aria-label="Your categories">
        {#each mine as c (c.id)}
          {@const n = counts.get(c.id) ?? 0}
          <li class="cat-row">
            {#if renamingId === c.id}
              <CategoryRenameForm category={c} onDone={() => (renamingId = null)} />
            {:else}
              <span class="cat-name">{c.name}</span>
              <span class="cat-count">{n} icon{n === 1 ? '' : 's'}</span>
              <span class="cat-actions">
                <Button variant="secondary" size="small" icon="mdi:pencil" onclick={() => (renamingId = c.id)} ariaLabel={`Rename category ${c.name}`} />
                <Button variant="danger" size="small" icon="mdi:trash-can" onclick={() => void manage?.removeCategory(c)} disabled={catBusy} ariaLabel={`Delete category ${c.name}`} />
              </span>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
    <form class="add-cat" onsubmit={addCategory}>
      <label class="field grow">
        <span>New category name</span>
        <input type="text" bind:value={newCategoryName} maxlength="100" autocomplete="off" />
      </label>
      <div class="field">
        <span aria-hidden="true">&nbsp;</span>
        <Button type="submit" icon="mdi:plus" loading={addingCategory}>Add category</Button>
      </div>
    </form>
    {#if categoryError}<p class="field-error" role="alert">{categoryError}</p>{/if}
    {#if builtIns.length > 0}
      <p class="muted small">
        Built-in categories can't be renamed or deleted, but your icons can go in them. They are listed under Packaged icons.
      </p>
    {/if}
  {:else if !loadFailed}
    <p class="muted">Loading…</p>
  {/if}
</section>

<PackagedIcons info={packaged} infoError={packagedError} onRetryInfo={() => void loadPackaged()} {usage} {usageStale} />

<section class="block note" aria-labelledby="offline-heading">
  <h3 id="offline-heading" class="sub-title">Offline and limits</h3>
  <p class="offline-note" data-testid="shipped-counts">
    Shipped with HOPS:
    {#if packaged}{fmt(packaged.dashboardCount)} Dashboard Icons (including light and dark variants of some logos), served by this HOPS server;
      {fmt(packaged.presetRows)} preset library icons;{:else if packagedError}Dashboard Icons and preset library icons: couldn't be counted ({packagedError});{:else}Dashboard Icons and preset library icons: counting…;{/if}
    {#if bundledCount > 0}{fmt(bundledCount)} Iconify icons in the offline bundle ({fmt(bundledCounts.mdi)} Material Design, {fmt(bundledCounts['simple-icons'])} Simple Icons).{:else}Iconify icons in the offline bundle: couldn't be counted.{/if}
  </p>
  <p class="offline-note">
    Dashboard Icons and the offline bundle draw with no internet connection; uploaded icons are stored on this HOPS server. Any other
    Iconify name, including a preset library icon that is not in the offline bundle, is fetched from the internet when first used.
  </p>
  {#if bundledCount === 0}
    <p class="field-error" role="alert">The offline icon set is not loaded in this page, so interface icons need the internet. Reload the page; if it stays, the HOPS build is incomplete.</p>
  {/if}
  <p class="offline-note">
    The largest icon file you can upload is set in <a href={`/settings/global#${UPLOADS_GROUP.id}`}>Settings › Global settings › {UPLOADS_GROUP.label}</a>.
  </p>
</section>

<IconManageDialogs
  bind:this={manage}
  bind:deletingId
  bind:categoryBusy={catBusy}
  {usesOf}
  onIconDeleted={() => void loadUsage()}
  onCategoryDeleted={(c) => {
    if (filterCategory === c.id) filterCategory = '';
    if (uploadCategory === c.id) uploadCategory = DEFAULT_CATEGORY;
  }}
/>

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

  .toolbar,
  .add-cat {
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
    /* The search box and the lists the same height, so their labels line up. */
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

  /* On the chosen chip: the chip's own two colours swapped, so the count reads as well as the chip's
     text on every preset (white with the light accent text was 1.42:1 in the dark mode). */
  .chip.active .badge {
    background: var(--on-accent);
    color: var(--accent-solid);
  }

  .source-tag {
    display: inline-block;
    font-size: 0.75rem;
    padding: 0 0.35rem;
    border: 1px solid var(--border);
    border-radius: 9999px;
    font-style: normal;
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
    font-size: 0.85rem;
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

  /* Your icons: one bordered row each, like the Settings › Dashboards reports (Duplicates, Dead
     links): the picture, the name on one line (cut with "…", the full name in its tooltip), a small
     line of details, and the actions on the right. Narrow, the actions drop below; the name never
     wraps word by word. */
  .icon-rows {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .icon-row {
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
    width: 40px;
    height: 40px;
    display: flex;
    align-items: center;
    justify-content: center;
    border-radius: 0.4rem;
    background: var(--bg-tertiary);
  }

  .thumb img {
    max-width: 32px;
    max-height: 32px;
    object-fit: contain;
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

  /* Opened: the whole name, wrapped. */
  .name[aria-expanded='true'] {
    white-space: normal;
    overflow-wrap: anywhere;
  }

  /* The parts wrap at any width (1024 px, large text). Every part starts with its dot, and the row is
     pulled left by one dot's width inside a clip, so the dot of a part that starts a line is cut off:
     no line ends or starts with a lone "·" (Task 42 re-review). The 3 px padding keeps focus outlines. */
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

  /* Opened, the list of places takes its own line under the others (its dot starts that line, so it is cut off).
     Closed, the list is out of the layout, so its widest line can't push the summary to a line of its own. */
  .used-part:has(.used[open]) {
    flex-basis: 100%;
  }

  .used:not([open]) .places {
    display: none;
  }

  .places {
    margin: 0.25rem 0 0;
    padding-left: 1.2rem;
  }

  .used.in-use {
    color: var(--text-primary);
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

  .cat-actions {
    display: flex;
    gap: 0.35rem;
  }

  .cat-list {
    list-style: none;
    margin: 0 0 1rem;
    padding: 0;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
  }

  .cat-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 1rem;
    padding: 0.5rem 0.75rem;
    border-bottom: 1px solid var(--border);
  }

  .cat-row:last-child {
    border-bottom: none;
  }

  .cat-name {
    flex: 1 1 10rem;
    color: var(--text-primary);
    overflow-wrap: anywhere;
  }

  .cat-count {
    color: var(--text-secondary);
    font-size: 0.85rem;
  }

  .offline-note {
    margin: 0 0 0.4rem;
    color: var(--text-secondary);
    font-size: 0.9rem;
  }

  .offline-note a {
    color: var(--text-primary);
    text-decoration: underline;
  }

</style>
