<script lang="ts">
  import { iconSrc } from '$lib/utils/packagedIcon';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Icon from '@iconify/svelte';
  import ColoredIcon from '../ColoredIcon.svelte';
  import { createIcon, createIconCategory, deleteIcon, deleteIconCategory, updateIcon, uploadIcon, IconInUseError, CategoryNotEmptyError, type Icon as IconType } from '$lib/utils/api';
  import { iconLibrary, loadIconLibrary } from '$lib/icons/iconLibrary';
  import { isUploadedIcon, nameFromFile } from '$lib/icons/iconManage';
  import { confirm } from '$lib/stores/confirmModal';
  import { toast } from '$lib/stores/toast';
  import { onDestroy, onMount } from 'svelte';
  import { focusTrap } from '$lib/utils/focusTrap';
  import { dialogContentKeydown, dialogWindowEscape } from '$lib/utils/dialogKeys';
  import { portal } from '$lib/utils/portal';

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
  }

  let { currentIcon, currentImageUrl, onSelect, onCancel }: Props = $props();

  let selectedCategory = $state('my-uploads');
  let searchQuery = $state('');
  // The lists come from the shared icon library (also used by Settings › Icons), reloaded on open.
  let categories = $derived($iconLibrary.categories);
  let icons = $derived($iconLibrary.icons);
  let loading = $derived($iconLibrary.state === 'idle' || ($iconLibrary.state === 'loading' && !$iconLibrary.loadedAt));
  let error = $derived($iconLibrary.state === 'failed' ? `Couldn't load the icons: ${$iconLibrary.error}` : null);

  // Special virtual categories
  const SPECIAL_CATEGORIES = {
    'my-uploads': { id: 'my-uploads', name: 'My uploads', icon: 'mdi:cloud-upload', isPreset: true },
    'recently-used': { id: 'recently-used', name: 'Recently used', icon: 'mdi:history', isPreset: true }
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

  // Save recently used to localStorage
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

  // Add icon/category forms
  let showAddIcon = $state(false);
  let showAddCategory = $state(false);
  let newIconName = $state('');
  let newIconIcon = $state('');
  let newIconColor = $state('');
  let newIconImageUrl = $state('');
  // The library row the upload made (every upload is one of the user's icons): "Add" names and
  // files it; Cancel or "Change image" removes it again while nothing uses it.
  let newIconUploadId = $state('');
  let newIconUseUpload = $state(false);
  let uploadingIcon = $state(false);
  let newCategoryId = $state('');
  let newCategoryName = $state('');
  let newCategoryIcon = $state('');
  let saving = $state(false);
  let deletingIconId = $state<string | null>(null);
  let deletingCategoryId = $state<string | null>(null);
  let fileInput = $state<HTMLInputElement | null>(null);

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

  // Helper to get category name from ID
  function getCategoryName(categoryId: string): string {
    const category = categories.find(c => c.id === categoryId);
    return category?.name || categoryId;
  }

  let dialogEl = $state<HTMLElement>();
  /** Escape closes an open add form first, then the picker. */
  function handleEscape() {
    if (showAddIcon || showAddCategory) {
      if (showAddIcon) cancelAddIcon();
      showAddCategory = false;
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
    if (!file) return;

    // Validate file type
    const validTypes = ['image/jpeg', 'image/png', 'image/gif', 'image/webp', 'image/svg+xml'];
    if (!validTypes.includes(file.type)) {
      toast.error('Invalid file type. Use PNG, JPG, GIF, WebP, or SVG.');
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
      toast.success('Image uploaded');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Upload failed');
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
      toast.error(`The image uploaded first couldn't be removed, so it stays in your icons (Settings › Icons): ${err instanceof Error ? err.message : 'the request failed'}`);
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
    newIconUseUpload = false;
    newIconImageUrl = '';
    void discardPendingUpload();
  }

  async function handleAddIcon() {
    if (!newIconName) return;

    // Must have either iconify icon or uploaded image
    if (!newIconUseUpload && !newIconIcon) {
      toast.error('Please enter an Iconify icon name');
      return;
    }
    if (newIconUseUpload && (!newIconImageUrl || !newIconUploadId)) {
      toast.error('Please upload an image');
      return;
    }

    try {
      saving = true;
      if (newIconUseUpload) {
        // The upload is already an icon in this category: give it the name and colour chosen here.
        await updateIcon(newIconUploadId, {
          name: newIconName,
          categoryId: selectedCategory,
          color: newIconColor || undefined,
        });
        newIconUploadId = '';
      } else {
        const iconId = newIconName.toLowerCase().replace(/\s+/g, '-') + '-' + Date.now();
        await createIcon({
          id: iconId,
          name: newIconName,
          icon: newIconIcon,
          categoryId: selectedCategory,
          color: newIconColor || undefined,
        });
        // An image uploaded in this form, then "use upload" switched off: not wanted, removed.
        await discardPendingUpload();
      }

      // Reload icons
      await loadData();

      // Reset form
      newIconName = '';
      newIconIcon = '';
      newIconColor = '';
      newIconImageUrl = '';
      newIconUseUpload = false;
      showAddIcon = false;
      toast.success('Icon added');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to add icon');
    } finally {
      saving = false;
    }
  }

  async function handleAddCategory() {
    if (!newCategoryId || !newCategoryName || !newCategoryIcon) return;

    try {
      saving = true;
      await createIconCategory({
        id: newCategoryId,
        name: newCategoryName,
        icon: newCategoryIcon,
        order: categories.length
      });

      // Reload categories
      await loadData();

      // Reset form
      newCategoryId = '';
      newCategoryName = '';
      newCategoryIcon = '';
      showAddCategory = false;
      selectedCategory = newCategoryId;
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to add category');
    } finally {
      saving = false;
    }
  }

  async function handleDeleteIcon(iconId: string, isPreset: boolean) {
    if (isPreset) {
      toast.warning('Cannot delete preset icons');
      return;
    }

    const confirmed = await confirm({
      title: 'Delete icon',
      message: 'Are you sure you want to delete this icon?',
      confirmText: 'Delete',
      confirmStyle: 'danger'
    });
    if (!confirmed) return;

    deletingIconId = iconId;
    try {
      await deleteIcon(iconId);
      await loadData();
    } catch (err) {
      if (err instanceof IconInUseError) {
        toast.error(`${err.message} Settings › Icons shows where it is used.`);
      } else {
        toast.error(err instanceof Error ? err.message : 'Failed to delete icon');
      }
    } finally {
      deletingIconId = null;
    }
  }

  async function handleDeleteCategory(categoryId: string, isPreset: boolean) {
    if (isPreset) {
      toast.warning('Cannot delete preset categories');
      return;
    }

    const confirmed = await confirm({
      title: 'Delete category',
      message: 'Delete this category? Its icons are never deleted with it: a category that has icons is deleted from Settings › Icons, which asks where they go.',
      confirmText: 'Delete',
      confirmStyle: 'danger'
    });
    if (!confirmed) return;

    deletingCategoryId = categoryId;
    try {
      await deleteIconCategory(categoryId);
      await loadData();
      selectedCategory = 'my-uploads';
    } catch (err) {
      if (err instanceof CategoryNotEmptyError) {
        toast.error(`${err.message} Use Settings › Icons to move them.`);
      } else {
        toast.error(err instanceof Error ? err.message : 'Failed to delete category');
      }
    } finally {
      deletingCategoryId = null;
    }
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
        <div class="error-message">
          {error}
        </div>
      {:else}
        <!-- Search Bar -->
        <div class="search-bar">
          <Icon icon="mdi:magnify" width="20" />
          <input
            type="text"
            bind:value={searchQuery}
            placeholder="Search icons..."
            class="search-input"
          />
        </div>

        <!-- Category Tabs (hidden when searching) -->
        {#if !searchQuery.trim()}
          <div class="category-tabs">
            <!-- Special Categories First -->
            <button
              class="category-tab special-tab"
              class:active={selectedCategory === 'my-uploads'}
              onclick={() => selectedCategory = 'my-uploads'}
            >
              <Icon icon={SPECIAL_CATEGORIES['my-uploads'].icon} width="20" />
              <span>{SPECIAL_CATEGORIES['my-uploads'].name}</span>
              {#if uploadedIcons.length > 0}
                <span class="badge">{uploadedIcons.length}</span>
              {/if}
            </button>
            <button
              class="category-tab special-tab"
              class:active={selectedCategory === 'recently-used'}
              onclick={() => selectedCategory = 'recently-used'}
            >
              <Icon icon={SPECIAL_CATEGORIES['recently-used'].icon} width="20" />
              <span>{SPECIAL_CATEGORIES['recently-used'].name}</span>
              {#if recentIcons.length > 0}
                <span class="badge">{recentIcons.length}</span>
              {/if}
            </button>

            <div class="category-divider"></div>

            <!-- Regular Categories -->
            {#each categories as category}
              <button
                class="category-tab"
                class:active={selectedCategory === category.id}
                onclick={() => selectedCategory = category.id}
              >
                <Icon icon={category.icon} width="20" />
                <span>{category.name}</span>
                {#if !category.isPreset}
                  <span
                    class="delete-category-btn"
                    role="button"
                    tabindex="0"
                    onclick={(e) => { e.stopPropagation(); handleDeleteCategory(category.id, category.isPreset); }}
                    onkeydown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.stopPropagation(); e.preventDefault(); handleDeleteCategory(category.id, category.isPreset); } }}
                    title="Delete category"
                  >
                    {#if deletingCategoryId === category.id}
                      <Icon icon="mdi:loading" width="14" class="spin" />
                    {:else}
                      <Icon icon="mdi:close" width="14" />
                    {/if}
                  </span>
                {/if}
              </button>
            {/each}
            <button
              class="category-tab add-category-tab"
              onclick={() => showAddCategory = !showAddCategory}
              title="Add new category"
            >
              <Icon icon="mdi:plus" width="20" />
              <span>Add category</span>
            </button>
          </div>
        {/if}

        <!-- Add category Form -->
        {#if showAddCategory}
          <div class="add-form">
            <h3>Add new category</h3>
            <div class="form-row">
              <input
                type="text"
                bind:value={newCategoryId}
                placeholder="ID (e.g., custom)"
                class="form-input"
              />
              <input
                type="text"
                bind:value={newCategoryName}
                placeholder="Name (e.g., Custom)"
                class="form-input"
              />
            </div>
            <div class="form-row">
              <input
                type="text"
                bind:value={newCategoryIcon}
                placeholder="Icon (e.g., mdi:star)"
                class="form-input"
              />
            </div>
            <div class="form-actions">
              <ActionButton action="cancel" onclick={() => showAddCategory = false} />
              <button class="btn-primary" onclick={handleAddCategory} disabled={saving || !newCategoryId || !newCategoryName || !newCategoryIcon}>
                {saving ? 'Adding...' : 'Add category'}
              </button>
            </div>
          </div>
        {/if}

        <!-- Add icon Button (only for regular categories, not special ones) -->
        {#if !searchQuery.trim() && !showAddCategory && selectedCategory !== 'my-uploads' && selectedCategory !== 'recently-used'}
          <div class="toolbar">
            <button class="btn-add-icon" onclick={() => showAddIcon = !showAddIcon}>
              <Icon icon="mdi:plus" width="18" />
              Add icon to {categories.find(c => c.id === selectedCategory)?.name || 'category'}
            </button>
          </div>
        {/if}

        <!-- Add icon Form -->
        {#if showAddIcon}
          <div class="add-form">
            <h3>Add new icon</h3>
            <div class="form-row">
              <input
                type="text"
                bind:value={newIconName}
                placeholder="Name (e.g., My tile)"
                class="form-input"
              />
            </div>

            <!-- Icon Type Toggle -->
            <div class="icon-type-toggle">
              <button
                class="toggle-btn"
                class:active={!newIconUseUpload}
                onclick={() => newIconUseUpload = false}
              >
                <Icon icon="mdi:palette" width="16" />
                Iconify
              </button>
              <button
                class="toggle-btn"
                class:active={newIconUseUpload}
                onclick={() => newIconUseUpload = true}
              >
                <Icon icon="mdi:upload" width="16" />
                Upload image
              </button>
            </div>

            {#if newIconUseUpload}
              <!-- Upload Image -->
              <div class="upload-section">
                <input
                  type="file"
                  accept="image/png,image/jpeg,image/gif,image/webp,image/svg+xml"
                  onchange={handleFileUpload}
                  bind:this={fileInput}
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
                    <Icon icon="mdi:cloud-upload" width="24" />
                    <span>Choose PNG, SVG, or JPG</span>
                  {/if}
                </label>
                <small class="help-text-inline">Up to the icon size limit in Settings → Global settings. Will be resized to 128x128.</small>
              </div>
            {:else}
              <!-- Iconify Input -->
              <div class="form-row">
                <input
                  type="text"
                  bind:value={newIconIcon}
                  placeholder="Iconify icon (e.g., mdi:server or simple-icons:docker)"
                  class="form-input"
                />
              </div>
              <div class="form-row">
                <input
                  type="text"
                  bind:value={newIconColor}
                  placeholder="Colour (optional, e.g., #FF5733)"
                  class="form-input"
                />
              </div>
              <small class="help-text-inline">
                Enter an icon name from <a href="https://icon-sets.iconify.design/" target="_blank" rel="noopener">iconify.design</a>
              </small>
            {/if}

            <div class="form-actions">
              <ActionButton action="cancel" onclick={cancelAddIcon} />
              <button
                class="btn-primary"
                onclick={handleAddIcon}
                disabled={saving || !newIconName || (newIconUseUpload ? !newIconImageUrl : !newIconIcon)}
              >
                {saving ? 'Adding...' : 'Add icon'}
              </button>
            </div>
          </div>
        {/if}

        <!-- Icon Grid -->
        <div class="icon-grid">
          {#each filteredIcons as iconData}
            <button
              class="icon-card"
              class:selected={currentIcon === iconData.icon || currentImageUrl === iconData.imageUrl}
              onclick={() => handleSelectIcon(iconData)}
              title={searchQuery.trim() ? `${iconData.name} (${getCategoryName(iconData.categoryId)})` : iconData.name}
            >
              {#if !iconData.isPreset}
                <span
                  class="delete-icon-btn"
                  role="button"
                  tabindex="0"
                  onclick={(e) => { e.stopPropagation(); handleDeleteIcon(iconData.id, iconData.isPreset); }}
                  onkeydown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.stopPropagation(); e.preventDefault(); handleDeleteIcon(iconData.id, iconData.isPreset); } }}
                  title="Delete icon"
                >
                  {#if deletingIconId === iconData.id}
                    <Icon icon="mdi:loading" width="12" class="spin" />
                  {:else}
                    <Icon icon="mdi:close" width="12" />
                  {/if}
                </span>
              {/if}
              <div class="icon-preview">
                {#if iconData.imageUrl}
                  <img src={iconSrc(iconData.imageUrl)} alt={iconData.name} class="icon-image" loading="lazy" decoding="async" />
                {:else}
                  <ColoredIcon icon={iconData.icon} width="48" color={iconData.color} />
                {/if}
              </div>
              <div class="icon-name">{iconData.name}</div>
            </button>
          {/each}
        </div>

        {#if filteredIcons.length === 0}
          <div class="empty-message">
            {#if searchQuery.trim()}
              No icons found matching "{searchQuery}"
            {:else if selectedCategory === 'my-uploads'}
              <Icon icon="mdi:cloud-upload-outline" width="48" />
              <p class="empty-title">No uploaded icons yet</p>
              <p class="empty-hint">Upload custom icons when adding tiles. They'll appear here for easy reuse!</p>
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
        <span>Click an icon to select it. Add custom icons and categories on-the-fly!</span>
      </div>
      <ActionButton action="cancel" onclick={onCancel} />
    </div>
  </div>
</div>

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
    align-items: center;
    gap: 0.5rem;
    padding: 1rem;
    background: var(--bg-tertiary);
    border: 2px solid var(--border);
    border-radius: 0.5rem;
    cursor: pointer;
    transition: all 0.2s;
    text-align: center;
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

  .category-divider {
    width: 1px;
    height: 24px;
    background: var(--border);
    margin: 0 0.25rem;
    align-self: center;
  }

  .delete-category-btn {
    margin-left: auto;
    padding: 0.25rem;
    background: transparent;
    border: none;
    color: var(--text-secondary);
    cursor: pointer;
    border-radius: 0.25rem;
    opacity: 0;
    transition: all 0.2s;
  }

  .category-tab:hover .delete-category-btn {
    opacity: 1;
  }

  .delete-category-btn:hover {
    background: color-mix(in srgb, var(--color-error) 10%, transparent);
    color: var(--color-error-text);
  }

  .delete-icon-btn {
    position: absolute;
    top: 0.25rem;
    right: 0.25rem;
    padding: 0.25rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: 0.25rem;
    color: var(--text-secondary);
    cursor: pointer;
    opacity: 0;
    transition: all 0.2s;
  }

  .icon-card:hover .delete-icon-btn {
    opacity: 1;
  }

  .delete-icon-btn:hover {
    background: var(--danger-solid);
    border-color: var(--color-error-text);
    color: white;
  }

  .toolbar {
    display: flex;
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

  .help-text-inline a {
    color: var(--accent-text);
    text-decoration: none;
  }

  .help-text-inline a:hover {
    text-decoration: underline;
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

  .icon-type-toggle {
    display: flex;
    gap: 0.5rem;
    margin-bottom: 1rem;
  }

  .toggle-btn {
    flex: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.5rem;
    padding: 0.625rem 1rem;
    background: var(--bg-primary);
    border: 1px solid var(--border);
    border-radius: 0.375rem;
    color: var(--text-secondary);
    font-size: 0.875rem;
    font-weight: 500;
    cursor: pointer;
    transition: all 0.2s;
  }

  .toggle-btn:hover {
    border-color: var(--accent);
    color: var(--text-primary);
  }

  .toggle-btn.active {
    background: var(--accent-solid);
    border-color: var(--accent-solid);
    color: var(--on-accent);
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
