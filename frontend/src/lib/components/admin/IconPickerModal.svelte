<script lang="ts">
  import { iconSrc } from '$lib/utils/packagedIcon';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Icon from '@iconify/svelte';
  import ColoredIcon from '../ColoredIcon.svelte';
  import IconManageDialogs from './IconManageDialogs.svelte';
  import CategoryRenameForm from './CategoryRenameForm.svelte';
  import IconFromAddress from './IconFromAddress.svelte';
  import { createIconCategory, deleteIcon, getIconUsage, updateIcon, uploadIcon, type Icon as IconType, type IconCategory } from '$lib/utils/api';
  import { iconLibrary, loadIconLibrary } from '$lib/icons/iconLibrary';
  import {
    categoryCounts,
    iconSourceTag,
    isUploadedIcon,
    nameFromFile,
    nameProblem,
    newCategoryId as makeCategoryId,
    ICON_UPLOAD_TYPES,
    YOUR_ICONS
  } from '$lib/icons/iconManage';
  import { toast } from '$lib/stores/toast';
  import { onDestroy, onMount } from 'svelte';
  import { focusTrap } from '$lib/utils/focusTrap';
  import { dialogContentKeydown, dialogWindowEscape } from '$lib/utils/dialogKeys';
  import { portal } from '$lib/utils/portal';
  import { orderCategories } from '$lib/utils/categoryOrder';

  interface IconSelection {
    icon: string;
    imageUrl?: string;
    /** The icon's own id (what an uploaded icon is known by). */
    id?: string;
  }

  interface Props {
    currentIcon?: string;
    currentImageUrl?: string;
    onSelect: (selection: IconSelection) => void;
    onCancel: () => void;
    /**
     * The icon the open dialog uses was deleted here (its image is gone): the dialog says so and
     * falls back to its default icon.
     */
    onCurrentDeleted?: (icon: IconType) => void;
  }

  let { currentIcon, currentImageUrl, onSelect, onCancel, onCurrentDeleted }: Props = $props();

  // The manage actions (Edit icon, Delete with where it is used, Rename category, Move icons and
  // delete) are Settings › Icons' own dialogs and form, shared: the same capability in both places.
  let manage = $state<IconManageDialogs | null>(null);
  let deletingIconId = $state<string | null>(null);
  let categoryBusy = $state(false);
  let renamingCategory = $state<IconCategory | null>(null);

  let selectedCategory = $state('my-uploads');
  let searchQuery = $state('');
  // The lists come from the shared icon library (also used by Settings › Icons), reloaded on open.
  let categories = $derived($iconLibrary.categories);
  let orderedCats = $derived(orderCategories(categories));
  let icons = $derived($iconLibrary.icons);
  let loading = $derived($iconLibrary.state === 'idle' || ($iconLibrary.state === 'loading' && !$iconLibrary.loadedAt));
  let error = $derived($iconLibrary.state === 'failed' ? `Couldn't load the icons: ${$iconLibrary.error}` : null);
  // Every chip's count: the number of icons it shows (the same counts as Settings › Icons).
  let counts = $derived(categoryCounts(icons));

  // Special virtual categories
  const SPECIAL_CATEGORIES = {
    'my-uploads': { id: 'my-uploads', name: YOUR_ICONS.name, icon: 'mdi:account-box-multiple-outline', hint: YOUR_ICONS.hint },
    'recently-used': { id: 'recently-used', name: 'Recently used', icon: 'mdi:history', hint: 'The icons you chose most recently, in this browser' }
  };

  // Recently used icons (stored in localStorage)
  let recentlyUsedIds = $state<string[]>([]);

  // Load recently used from localStorage
  function loadRecentlyUsed(): string[] {
    try {
      const stored = localStorage.getItem('hops-recently-used-icons');
      return stored ? JSON.parse(stored) : [];
    } catch {
      return [];
    }
  }

  // Save recently used to localStorage (a per-browser convenience: a failure only loses the list)
  function saveRecentlyUsed(ids: string[]) {
    try {
      localStorage.setItem('hops-recently-used-icons', JSON.stringify(ids.slice(0, 20)));
    } catch {
      // Ignore localStorage errors
    }
  }

  // Add icon to recently used
  function addToRecentlyUsed(iconId: string) {
    const updated = [iconId, ...recentlyUsedIds.filter(id => id !== iconId)].slice(0, 20);
    recentlyUsedIds = updated;
    saveRecentlyUsed(updated);
  }

  // Add icon (upload into the chosen category) / category / From address forms
  let showAddIcon = $state(false);
  let showAddCategory = $state(false);
  let showFromAddress = $state(false);
  let newIconName = $state('');
  let newIconImageUrl = $state('');
  // The library row the upload made (every upload is one of the user's icons): "Add" names and
  // files it; Cancel or "Change image" removes it again while nothing uses it.
  let newIconUploadId = $state('');
  let uploadingIcon = $state(false);
  let addIconError = $state('');
  let newCategoryName = $state('');
  let addCategoryError = $state('');
  let saving = $state(false);

  onMount(async () => {
    recentlyUsedIds = loadRecentlyUsed();
    await loadData();
  });

  async function loadData() {
    await loadIconLibrary();
  }

  // Get uploaded icons (the same rule as Settings › Icons)
  const uploadedIcons = $derived(icons.filter(isUploadedIcon));

  // Get recently used icons
  const recentIcons = $derived(
    recentlyUsedIds
      .map(id => icons.find(icon => icon.id === id))
      .filter((icon): icon is IconType => icon !== undefined)
  );

  // Get icons for current category (handles special and regular categories)
  const categoryIcons = $derived(() => {
    if (selectedCategory === 'my-uploads') {
      return uploadedIcons;
    }
    if (selectedCategory === 'recently-used') {
      return recentIcons;
    }
    return icons.filter(icon => icon.categoryId === selectedCategory);
  });

  const filteredIcons = $derived(
    searchQuery.trim()
      ? icons.filter(icon =>
          icon.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
          icon.id.toLowerCase().includes(searchQuery.toLowerCase()) ||
          (icon.imageUrl && icon.imageUrl.toLowerCase().includes(searchQuery.toLowerCase()))
        )
      : categoryIcons()
  );

  let selectedCategoryRow = $derived(categories.find((c) => c.id === selectedCategory) ?? null);

  // Helper to get category name from ID
  function getCategoryName(categoryId: string): string {
    const category = categories.find(c => c.id === categoryId);
    return category?.name || categoryId;
  }

  let dialogEl = $state<HTMLElement>();
  /** Escape closes an open form first, then the picker. */
  function handleEscape() {
    if (showAddIcon || showAddCategory || showFromAddress || renamingCategory) {
      if (showAddIcon) cancelAddIcon();
      showAddCategory = false;
      showFromAddress = false;
      renamingCategory = null;
    } else {
      onCancel();
    }
  }
  // Escape: the content element handles it (dialogKeys); window is the fallback for focus outside.
  function handleKeydown(e: KeyboardEvent) {
    dialogWindowEscape(e, dialogEl, handleEscape);
  }

  function handleSelectIcon(iconData: IconType) {
    // The pending upload itself chosen: it is kept (the tile will use it).
    if (iconData.id === newIconUploadId) newIconUploadId = '';
    // Add to recently used
    addToRecentlyUsed(iconData.id);

    onSelect({
      icon: iconData.icon,
      imageUrl: iconData.imageUrl,
      id: iconData.id
    });
  }

  async function handleFileUpload(event: Event) {
    const target = event.target as HTMLInputElement;
    const file = target.files?.[0];
    target.value = '';
    if (!file) return;
    addIconError = '';

    // Validate file type
    if (!(ICON_UPLOAD_TYPES as readonly string[]).includes(file.type)) {
      addIconError = 'That file is not a picture HOPS can use. Choose a PNG, JPG, GIF, WebP or SVG file.';
      return;
    }

    // The size limit is the admin's upload.max_bytes_icon setting; uploadIcon refuses an
    // oversize file before sending it, naming the limit and the file's size.

    try {
      uploadingIcon = true;
      // One step: the image is stored and added to this category, named as typed (else after the
      // file), so it is never a file outside the library.
      const result = await uploadIcon(file, { categoryId: selectedCategory, name: newIconName.trim() || nameFromFile(file.name) });
      await discardPendingUpload();
      newIconImageUrl = result.url;
      newIconUploadId = result.id;
      if (!newIconName.trim()) newIconName = result.name;
    } catch (err) {
      addIconError = `Couldn't upload the image: ${err instanceof Error && err.message ? err.message : 'the request failed'}`;
    } finally {
      uploadingIcon = false;
    }
  }

  /** Removes the icon an earlier upload in this form made (Cancel, "Change image"); a failure is said. */
  async function discardPendingUpload() {
    const id = newIconUploadId;
    if (!id) return;
    newIconUploadId = '';
    try {
      await deleteIcon(id);
    } catch (err) {
      toast.error(`The image uploaded first couldn't be removed, so it stays in Your icons: ${err instanceof Error ? err.message : 'the request failed'}`);
    }
    void loadData();
  }

  // The picker closed (chosen, Cancel, Escape, the close button) with an upload not added: removed
  // again, as Cancel does (a failure is a toast; the image then stays in your icons).
  onDestroy(() => {
    void discardPendingUpload();
  });

  function cancelAddIcon() {
    showAddIcon = false;
    newIconImageUrl = '';
    newIconName = '';
    addIconError = '';
    void discardPendingUpload();
  }

  async function handleAddIcon() {
    const problem = nameProblem(newIconName, 'icon');
    if (problem) {
      addIconError = problem;
      return;
    }
    if (!newIconImageUrl || !newIconUploadId) {
      addIconError = 'Choose an image to upload first.';
      return;
    }
    try {
      saving = true;
      // The upload is already an icon in this category: give it the name chosen here.
      await updateIcon(newIconUploadId, { name: newIconName.trim(), categoryId: selectedCategory });
      newIconUploadId = '';
      await loadData();
      newIconName = '';
      newIconImageUrl = '';
      addIconError = '';
      showAddIcon = false;
      toast.success('Icon added');
    } catch (err) {
      addIconError = `Couldn't add the icon: ${err instanceof Error && err.message ? err.message : 'the request failed'}`;
    } finally {
      saving = false;
    }
  }

  // The same rule as Settings › Icons' Add category: a name; HOPS makes the id and its icon.
  async function handleAddCategory(e: Event) {
    e.preventDefault();
    const problem = nameProblem(newCategoryName, 'category');
    if (problem) {
      addCategoryError = problem;
      return;
    }
    const name = newCategoryName.trim();
    if (categories.some((c) => c.name.toLowerCase() === name.toLowerCase())) {
      addCategoryError = `There is already a category called "${name}".`;
      return;
    }
    try {
      saving = true;
      const id = makeCategoryId(name);
      const order = categories.reduce((m, c) => Math.max(m, c.order), 0) + 1;
      await createIconCategory({ id, name, icon: 'mdi:folder-outline', order });
      await loadData();
      newCategoryName = '';
      addCategoryError = '';
      showAddCategory = false;
      selectedCategory = id;
      toast.success(`Added category "${name}"`);
    } catch (err) {
      addCategoryError = `Couldn't add the category: ${err instanceof Error && err.message ? err.message : 'the request failed'}`;
    } finally {
      saving = false;
    }
  }

  // After a delete: the list is already reloaded; the open dialog's icon, if it was this one, goes.
  function iconDeleted(icon: IconType) {
    if (recentlyUsedIds.includes(icon.id)) {
      recentlyUsedIds = recentlyUsedIds.filter((id) => id !== icon.id);
      saveRecentlyUsed(recentlyUsedIds);
    }
    if (icon.imageUrl && icon.imageUrl === currentImageUrl) onCurrentDeleted?.(icon);
  }

  function categoryDeleted(c: IconCategory) {
    if (selectedCategory === c.id) selectedCategory = 'my-uploads';
    if (renamingCategory?.id === c.id) renamingCategory = null;
  }

  // From address: the picture is in Your icons; the dialog uses it (HOPS's copy, never the address).
  function fromAddressAdded(saved: { id: string; url: string; name: string; created: boolean }) {
    showFromAddress = false;
    toast.success(saved.created ? `Added "${saved.name}" to Your icons (From an address)` : `That picture was already in Your icons, as "${saved.name}"; using it`);
    addToRecentlyUsed(saved.id);
    onSelect({ icon: '', imageUrl: saved.url, id: saved.id });
  }
</script>

<svelte:window onkeydown={handleKeydown} />

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div use:portal class="modal-backdrop" onclick={onCancel}>
  <div
    bind:this={dialogEl}
    class="modal-content"
    onclick={(e) => e.stopPropagation()}
    onkeydown={(e) => dialogContentKeydown(e, handleEscape)}
    role="dialog"
    aria-modal="true"
    aria-labelledby="icon-picker-title"
    tabindex="-1"
    use:focusTrap
  >
    <div class="modal-header">
      <h2 id="icon-picker-title">Choose an icon</h2>
      <button class="close-btn" onclick={onCancel} aria-label="Close icon picker">
        <Icon icon="mdi:close" width="24" />
      </button>
    </div>

    <div class="modal-body">
      {#if loading}
        <div class="loading-message">
          <Icon icon="mdi:loading" width="32" class="spin" />
          <span>Loading icons...</span>
        </div>
      {:else if error}
        <div class="error-message" role="alert">
          {error}
          <button type="button" class="btn-secondary" onclick={() => void loadData()}>Retry</button>
        </div>
      {:else}
        <!-- Search Bar -->
        <div class="search-bar">
          <Icon icon="mdi:magnify" width="20" />
          <input
            type="text"
            bind:value={searchQuery}
            placeholder="Search icons..."
            aria-label="Search icons"
            class="search-input"
          />
        </div>

        <!-- Category chips (hidden when searching); every chip shows how many icons it holds -->
        {#if !searchQuery.trim()}
          <div class="category-tabs" role="group" aria-label="Icon categories">
            {#each [SPECIAL_CATEGORIES['my-uploads'], SPECIAL_CATEGORIES['recently-used']] as special (special.id)}
              {@const n = special.id === 'my-uploads' ? uploadedIcons.length : recentIcons.length}
              <button
                class="category-tab special-tab"
                class:active={selectedCategory === special.id}
                aria-pressed={selectedCategory === special.id}
                onclick={() => { selectedCategory = special.id; renamingCategory = null; }}
                title={special.hint}
                data-chip={special.id}
              >
                <Icon icon={special.icon} width="20" />
                <span>{special.name}</span>
                <span class="badge" aria-label={`${n} icon${n === 1 ? '' : 's'}`}>{n}</span>
              </button>
            {/each}

            <div class="category-divider"></div>

            <!-- Regular Categories: Uploads, Discovered, a divider, then the rest A–Z (the order every
                 category list on Settings › Icons uses) -->
            {#snippet catChip(category: IconCategory)}
              {@const n = counts.get(category.id) ?? 0}
              <button
                class="category-tab"
                class:active={selectedCategory === category.id}
                aria-pressed={selectedCategory === category.id}
                onclick={() => { selectedCategory = category.id; renamingCategory = null; }}
                data-chip={category.id}
              >
                <Icon icon={category.icon} width="20" />
                <span>{category.name}</span>
                <span class="badge" aria-label={`${n} icon${n === 1 ? '' : 's'}`}>{n}</span>
              </button>
            {/snippet}
            {#each orderedCats.head as category (category.id)}
              {@render catChip(category)}
            {/each}
            {#if orderedCats.head.length > 0 && orderedCats.rest.length > 0}<div class="category-divider"></div>{/if}
            {#each orderedCats.rest as category (category.id)}
              {@render catChip(category)}
            {/each}
            <button
              class="category-tab add-category-tab"
              onclick={() => { showAddCategory = !showAddCategory; addCategoryError = ''; }}
              title="Add a new category"
            >
              <Icon icon="mdi:plus" width="20" />
              <span>Add category</span>
            </button>
          </div>
        {/if}

        <!-- Add category form (the same rule as Settings › Icons) -->
        {#if showAddCategory}
          <form class="add-form" onsubmit={handleAddCategory}>
            <h3>Add a category</h3>
            <div class="form-row">
              <label class="sr-only" for="picker-new-category">New category name</label>
              <input
                id="picker-new-category"
                type="text"
                bind:value={newCategoryName}
                placeholder="Name (e.g. Garden)"
                maxlength="100"
                class="form-input"
              />
            </div>
            {#if addCategoryError}<p class="form-error" role="alert">{addCategoryError}</p>{/if}
            <div class="form-actions">
              <ActionButton action="cancel" onclick={() => { showAddCategory = false; addCategoryError = ''; }} />
              <button type="submit" class="btn-primary" disabled={saving || !newCategoryName.trim()}>
                {saving ? 'Adding...' : 'Add category'}
              </button>
            </div>
          </form>
        {/if}

        <!-- Toolbar: From address (anywhere), and the chosen category's own actions -->
        {#if !searchQuery.trim() && !showAddCategory}
          <div class="toolbar">
            <button class="btn-add-icon" onclick={() => { showFromAddress = !showFromAddress; }} aria-expanded={showFromAddress}>
              <Icon icon="mdi:link-variant" width="18" />
              From address
            </button>
            {#if selectedCategoryRow}
              <button class="btn-add-icon" onclick={() => { if (showAddIcon) cancelAddIcon(); else showAddIcon = true; }} aria-expanded={showAddIcon}>
                <Icon icon="mdi:upload" width="18" />
                Upload into {selectedCategoryRow.name}
              </button>
              {#if !selectedCategoryRow.isPreset}
                {@const cat = selectedCategoryRow}
                <button type="button" class="btn-secondary tool" onclick={() => (renamingCategory = cat)} aria-label={`Rename category ${cat.name}`}>
                  <Icon icon="mdi:pencil" width="16" /> Rename category
                </button>
                <button type="button" class="btn-secondary tool danger" onclick={() => void manage?.removeCategory(cat)} disabled={categoryBusy} aria-label={`Delete category ${cat.name}`}>
                  <Icon icon={categoryBusy ? 'mdi:loading' : 'mdi:trash-can'} width="16" class={categoryBusy ? 'spin' : ''} /> Delete category
                </button>
              {/if}
            {/if}
          </div>
          {#if selectedCategoryRow?.isPreset}
            <p class="muted-note">Built-in categories can't be renamed or deleted, but your icons can go in them.</p>
          {/if}
        {/if}

        {#if renamingCategory}
          <div class="add-form" data-testid="picker-rename-category">
            <h3>Rename category</h3>
            {#key renamingCategory.id}
              <CategoryRenameForm category={renamingCategory} onDone={() => (renamingCategory = null)} />
            {/key}
          </div>
        {/if}

        {#if showFromAddress}
          <div class="add-form">
            <h3>Add an icon from a web address</h3>
            <IconFromAddress addLabel="Add and use" onAdded={fromAddressAdded} onCancel={() => (showFromAddress = false)} />
          </div>
        {/if}

        <!-- Upload into the chosen category -->
        {#if showAddIcon && selectedCategoryRow}
          <div class="add-form">
            <h3>Upload an icon into {selectedCategoryRow.name}</h3>
            <div class="form-row">
              <label class="sr-only" for="picker-new-icon-name">Icon name</label>
              <input
                id="picker-new-icon-name"
                type="text"
                bind:value={newIconName}
                placeholder="Name (e.g. My tile)"
                maxlength="100"
                class="form-input"
              />
            </div>
            <div class="upload-section">
              <input
                type="file"
                accept={ICON_UPLOAD_TYPES.join(',')}
                onchange={handleFileUpload}
                class="file-input"
                id="icon-upload"
              />
              <label for="icon-upload" class="upload-btn">
                {#if uploadingIcon}
                  <Icon icon="mdi:loading" width="20" class="spin" />
                  Uploading...
                {:else if newIconImageUrl}
                  <img src={iconSrc(newIconImageUrl)} alt="Uploaded icon" class="upload-preview" />
                  <span>Change image</span>
                {:else}
                  <Icon icon="mdi:upload" width="24" />
                  <span>Choose PNG, SVG, or JPG</span>
                {/if}
              </label>
              <small class="help-text-inline">Up to the icon size limit in Settings › Global settings › Uploads. Will be resized to 128x128.</small>
            </div>
            {#if addIconError}<p class="form-error" role="alert">{addIconError}</p>{/if}
            <div class="form-actions">
              <ActionButton action="cancel" onclick={cancelAddIcon} />
              <button
                class="btn-primary"
                onclick={handleAddIcon}
                disabled={saving || !newIconName.trim() || !newIconImageUrl}
              >
                {saving ? 'Adding...' : 'Add icon'}
              </button>
            </div>
          </div>
        {/if}

        <!-- Icon Grid -->
        <div class="icon-grid">
          {#each filteredIcons as iconData (iconData.id)}
            <div class="icon-card" class:selected={currentIcon === iconData.icon || currentImageUrl === iconData.imageUrl} data-icon-id={iconData.id}>
              <button
                type="button"
                class="icon-choose"
                onclick={() => handleSelectIcon(iconData)}
                title={searchQuery.trim() ? `${iconData.name} (${getCategoryName(iconData.categoryId)})` : iconData.name}
              >
                <div class="icon-preview">
                  {#if iconData.imageUrl}
                    <img src={iconSrc(iconData.imageUrl)} alt={iconData.name} class="icon-image" loading="lazy" decoding="async" />
                  {:else}
                    <ColoredIcon icon={iconData.icon} width="48" color={iconData.color} />
                  {/if}
                </div>
                <div class="icon-name">{iconData.name}</div>
                {#if isUploadedIcon(iconData)}
                  <span class="source-tag">{iconSourceTag(iconData)}</span>
                {/if}
              </button>
              {#if !iconData.isPreset}
                <div class="card-actions">
                  <button type="button" class="card-action" onclick={() => manage?.edit(iconData)} aria-label={`Edit ${iconData.name}`} title="Edit icon (rename, change category)">
                    <Icon icon="mdi:pencil" width="14" />
                  </button>
                  <button
                    type="button"
                    class="card-action danger"
                    onclick={() => void manage?.remove(iconData)}
                    disabled={deletingIconId !== null}
                    aria-label={`Delete ${iconData.name}`}
                    title="Delete icon"
                  >
                    <Icon icon={deletingIconId === iconData.id ? 'mdi:loading' : 'mdi:trash-can'} width="14" class={deletingIconId === iconData.id ? 'spin' : ''} />
                  </button>
                </div>
              {/if}
            </div>
          {/each}
        </div>

        {#if filteredIcons.length === 0}
          <div class="empty-message">
            {#if searchQuery.trim()}
              No icons found matching "{searchQuery}"
            {:else if selectedCategory === 'my-uploads'}
              <Icon icon="mdi:upload" width="48" />
              <p class="empty-title">No icons of your own yet</p>
              <p class="empty-hint">Upload an icon, or add one From address. Icons HOPS saves from your devices' own pages show here too.</p>
            {:else if selectedCategory === 'recently-used'}
              <Icon icon="mdi:history" width="48" />
              <p class="empty-title">No recently used icons</p>
              <p class="empty-hint">Icons you select will appear here for quick access.</p>
            {:else}
              No icons in this category
            {/if}
          </div>
        {/if}
      {/if}
    </div>

    <div class="modal-footer">
      <div class="footer-help">
        <Icon icon="mdi:information-outline" width="16" />
        <span>Click an icon to choose it. Your own icons can be edited and deleted here, as in Settings › Icons.</span>
      </div>
      <ActionButton action="cancel" onclick={onCancel} />
    </div>
  </div>
</div>

<IconManageDialogs
  bind:this={manage}
  bind:deletingId={deletingIconId}
  bind:categoryBusy
  loadUses={async () => (await getIconUsage()).icons}
  onIconDeleted={iconDeleted}
  onCategoryDeleted={categoryDeleted}
  zIndex="var(--z-modal-critical)"
/>

<style>
  .modal-backdrop {
    position: fixed;
    top: 0;
    left: 0;
    right: 0;
    bottom: 0;
    background: rgba(0, 0, 0, 0.7);
    backdrop-filter: blur(4px);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: var(--z-modal-overlay);
    padding: 1rem;
  }

  .modal-content {
    background: var(--bg-secondary);
    border-radius: 0.75rem;
    width: 100%;
    max-width: 900px;
    max-height: 90vh;
    display: flex;
    flex-direction: column;
    box-shadow: 0 20px 60px rgba(0, 0, 0, 0.5);
  }

  .modal-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    padding: 1.5rem;
    border-bottom: 1px solid var(--border);
  }

  .modal-header h2 {
    font-size: 1.5rem;
    font-weight: 600;
    color: var(--text-primary);
    margin: 0;
  }

  .close-btn {
    background: none;
    border: none;
    color: var(--text-secondary);
    cursor: pointer;
    padding: 0.5rem;
    border-radius: 0.375rem;
    transition: all 0.2s;
    display: flex;
    align-items: center;
    justify-content: center;
  }

  .close-btn:hover {
    background: var(--bg-tertiary);
    color: var(--text-primary);
  }

  .modal-body {
    flex: 1;
    overflow-y: auto;
    padding: 1.5rem;
    display: flex;
    flex-direction: column;
    gap: 1.5rem;
  }

  .search-bar {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.75rem 1rem;
    background: var(--bg-tertiary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    color: var(--text-secondary);
  }

  .search-input {
    flex: 1;
    background: none;
    border: none;
    color: var(--text-primary);
    font-size: 1rem;
    outline: none;
  }

  .search-input::placeholder {
    color: var(--text-secondary);
  }

  .category-tabs {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    padding-bottom: 0.5rem;
    border-bottom: 1px solid var(--border);
  }

  .category-tab {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.5rem 1rem;
    background: var(--bg-tertiary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    color: var(--text-secondary);
    cursor: pointer;
    transition: all 0.2s;
    font-size: 0.875rem;
    font-weight: 500;
  }

  .category-tab:hover {
    background: var(--bg-primary);
    border-color: var(--accent);
    color: var(--text-primary);
  }

  .category-tab.active {
    background: var(--accent-solid);
    border-color: var(--accent-solid);
    color: var(--on-accent);
  }

  .icon-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(120px, 1fr));
    gap: 1rem;
  }

  .icon-card {
    display: flex;
    flex-direction: column;
    align-items: stretch;
    background: var(--bg-tertiary);
    border: 2px solid var(--border);
    border-radius: 0.5rem;
    transition: all 0.2s;
    text-align: center;
    color: inherit;
  }

  .icon-choose {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.5rem;
    padding: 1rem 0.75rem 0.75rem;
    background: none;
    border: none;
    color: inherit;
    font: inherit;
    cursor: pointer;
    flex: 1;
  }

  .source-tag {
    font-size: 0.65rem;
    padding: 0.05rem 0.4rem;
    border-radius: 9999px;
    border: 1px solid var(--border);
    color: var(--text-secondary);
    background: var(--bg-secondary);
  }

  .icon-card.selected .source-tag {
    color: var(--text-primary);
  }

  .card-actions {
    display: flex;
    justify-content: center;
    gap: 0.35rem;
    padding: 0 0.5rem 0.5rem;
  }

  .card-action {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-width: 28px;
    min-height: 28px;
    padding: 0.2rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: 0.3rem;
    color: var(--text-secondary);
    cursor: pointer;
  }

  .card-action:hover,
  .card-action:focus-visible {
    color: var(--text-primary);
    border-color: var(--accent);
  }

  .card-action.danger:hover,
  .card-action.danger:focus-visible {
    background: var(--danger-solid);
    border-color: var(--color-error-text);
    color: white;
  }

  .card-action:disabled {
    opacity: 0.5;
    cursor: default;
  }

  .form-error {
    margin: 0 0 0.75rem;
    font-size: 0.875rem;
    color: var(--color-error-text);
  }

  .muted-note {
    margin: 0;
    font-size: 0.8rem;
    color: var(--text-secondary);
  }

  .tool {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }

  .icon-card:hover {
    background: var(--bg-primary);
    border-color: var(--accent);
    transform: translateY(-2px);
    box-shadow: 0 4px 12px rgba(0, 0, 0, 0.1);
  }

  .icon-card.selected {
    background: var(--accent-solid);
    border-color: var(--accent-solid);
    color: var(--on-accent);
  }

  .icon-preview {
    display: flex;
    align-items: center;
    justify-content: center;
    color: var(--accent-text);
  }

  .icon-card.selected .icon-preview {
    color: white;
    background: rgba(255, 255, 255, 0.9);
    border-radius: 0.5rem;
    padding: 0.25rem;
  }

  .icon-card.selected .icon-preview :global(svg) {
    /* Ensure SVG icons are visible on the white background */
    color: var(--accent-text);
  }

  .icon-name {
    font-size: 0.75rem;
    font-weight: 500;
    color: var(--text-secondary);
    word-break: break-word;
  }

  .icon-card.selected .icon-name {
    color: var(--on-accent);
  }

  .empty-message {
    text-align: center;
    padding: 3rem;
    color: var(--text-secondary);
    font-size: 0.875rem;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.5rem;
  }

  .empty-title {
    font-size: 1rem;
    font-weight: 600;
    color: var(--text-primary);
    margin: 0.5rem 0 0 0;
  }

  .empty-hint {
    margin: 0;
    max-width: 300px;
    line-height: 1.4;
  }

  .loading-message,
  .error-message {
    text-align: center;
    padding: 3rem;
    font-size: 0.875rem;
  }

  .loading-message {
    color: var(--text-secondary);
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 1rem;
  }

  .error-message {
    color: var(--color-error-text);
  }

  .modal-footer {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 1rem;
    padding: 1.5rem;
    border-top: 1px solid var(--border);
  }

  .footer-help {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    color: var(--text-secondary);
    font-size: 0.75rem;
  }

  /* .btn-secondary styles are defined globally in app.css */

  .add-category-tab {
    background: var(--bg-tertiary);
    border: 1px dashed var(--border);
    color: var(--text-secondary);
  }

  .add-category-tab:hover {
    background: var(--accent-solid);
    border-color: var(--accent-solid);
    color: var(--on-accent);
  }

  .special-tab {
    background: color-mix(in srgb, var(--accent-solid) 10%, var(--bg-tertiary));
    border-color: color-mix(in srgb, var(--accent-solid) 30%, var(--border));
  }

  .special-tab:hover {
    background: color-mix(in srgb, var(--accent-solid) 20%, var(--bg-primary));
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

  .category-tab.active .badge {
    background: white;
    color: var(--accent-text);
  }

  /* Clearly visible on dark and light themes (Task 58): the theme's secondary text colour, not the
     faint border colour. */
  .category-divider {
    width: 2px;
    height: 28px;
    border-radius: 1px;
    background: var(--text-secondary);
    margin: 0 0.4rem;
    align-self: center;
  }







  .toolbar {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    padding: 0.5rem 0;
  }

  .btn-add-icon {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.5rem 1rem;
    background: var(--accent-solid);
    border: none;
    border-radius: 0.5rem;
    color: var(--on-accent);
    font-weight: 500;
    font-size: 0.875rem;
    cursor: pointer;
    transition: all 0.2s;
  }

  .btn-add-icon:hover {
    opacity: 0.9;
    transform: translateY(-1px);
  }

  .add-form {
    background: var(--bg-tertiary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    padding: 1.5rem;
    margin-bottom: 1rem;
  }

  .add-form h3 {
    margin: 0 0 1rem 0;
    font-size: 1rem;
    font-weight: 600;
    color: var(--text-primary);
  }

  .form-row {
    display: flex;
    gap: 0.75rem;
    margin-bottom: 0.75rem;
  }

  .form-input {
    flex: 1;
    padding: 0.75rem;
    background: var(--bg-primary);
    border: 1px solid var(--border);
    border-radius: 0.375rem;
    color: var(--text-primary);
    font-size: 0.875rem;
    outline: none;
    transition: all 0.2s;
  }

  .form-input:focus {
    border-color: var(--accent);
  }

  .form-input::placeholder {
    color: var(--text-secondary);
  }

  .help-text-inline {
    display: block;
    margin-bottom: 0.75rem;
    color: var(--text-secondary);
    font-size: 0.75rem;
  }



  .form-actions {
    display: flex;
    justify-content: flex-end;
    gap: 0.75rem;
    margin-top: 1rem;
  }

  /* .btn-primary styles are defined globally in app.css */

  .icon-card {
    position: relative;
  }

  .icon-image {
    width: 48px;
    height: 48px;
    object-fit: contain;
    border-radius: 0.25rem;
  }

  .icon-card.selected .icon-image {
    background: rgba(255, 255, 255, 0.9);
    padding: 0.25rem;
    border-radius: 0.375rem;
  }





  .upload-section {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    margin-bottom: 0.75rem;
  }

  .file-input {
    display: none;
  }

  .upload-btn {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 0.5rem;
    padding: 1.5rem;
    background: var(--bg-primary);
    border: 2px dashed var(--border);
    border-radius: 0.5rem;
    color: var(--text-secondary);
    cursor: pointer;
    transition: all 0.2s;
    min-height: 100px;
  }

  .upload-btn:hover {
    border-color: var(--accent);
    color: var(--accent-text);
  }

  .upload-preview {
    width: 64px;
    height: 64px;
    object-fit: contain;
    border-radius: 0.375rem;
  }

  :global(.spin) {
    animation: spin 1s linear infinite;
  }

  @keyframes spin {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }
</style>
