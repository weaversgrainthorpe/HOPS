<script lang="ts">
  import { iconSrc } from '$lib/utils/packagedIcon';
  import Icon, { addIcon, iconLoaded, listIcons, loadIcon, loadIcons } from '@iconify/svelte';
  import { onDestroy, untrack } from 'svelte';
  import { loadIconNames } from '$lib/icons/iconNames';
  import Modal from '../shared/Modal.svelte';
  import ColoredIcon from '../ColoredIcon.svelte';
  import ColorPicker from './ColorPicker.svelte';
  import IconPickerModal from './IconPickerModal.svelte';
  import { getIcons, uploadIcon } from '$lib/utils/api';
  import { loadIconLibrary } from '$lib/icons/iconLibrary';
  import { iconUrlSummary, nameFromFile } from '$lib/icons/iconManage';
  import { iconLibrary, ensureIconLibrary } from '$lib/icons/iconLibrary';
  import {
    rankIconSuggestions,
    bundledSuggestions,
    dashboardSuggestions,
    type IconSuggestion,
  } from '$lib/utils/iconSuggest';
  import { SuggestionPreviewLoader } from '$lib/utils/suggestionPreview';
  import { toast } from '$lib/stores/toast';
  import { logWarn } from '$lib/utils/errors';

  // All icon-related editing lives here, opened from a small "Edit icon"
  // button in the parent (tile / group / tab) modal. Mirrors the original
  // inline icon section but in a focused sub-modal — keeps the parent
  // form concerned only with its own properties.
  //
  // Changes propagate to the parent via the per-field callbacks. A typed icon name reaches the
  // parent once it can be drawn without a per-keystroke fetch (see "Live preview" below) and
  // in any case when the field loses focus or the dialog closes, so nothing typed is dropped.
  // The parent's outer Save/Cancel still controls when the whole tile
  // / group / tab is persisted, so closing this modal with "Done" is a
  // pure UI concern.

  interface Props {
    title?: string;
    /** The tile's, folder's or tab's name: an upload's name when its file name gives none. */
    ownerName?: string;
    icon?: string;
    iconUrl?: string;
    iconBgColor?: string;
    onIconChange: (icon: string | undefined) => void;
    onIconUrlChange: (iconUrl: string | undefined) => void;
    onIconBgColorChange: (c: string | undefined) => void;
    onClose: () => void;
  }

  let {
    title = 'Edit icon',
    ownerName = '',
    icon,
    iconUrl,
    iconBgColor,
    onIconChange,
    onIconUrlChange,
    onIconBgColorChange,
    onClose,
  }: Props = $props();

  // Local copy of the iconify name so typing feels snappy.
  // svelte-ignore state_referenced_locally
  let iconSearch = $state(icon || '');
  let showIconPicker = $state(false);
  let isUploadingIcon = $state(false);
  let uploadError = $state('');
  let iconFileInput: HTMLInputElement;

  // Sync iconSearch when the parent swaps the icon out from under us
  // (e.g. picking from the library closes that modal and updates icon).
  $effect(() => {
    iconSearch = icon || '';
  });

  // The image's label names it from the icon library ("Uploaded icon: <name>").
  $effect(() => {
    if (iconUrl) void ensureIconLibrary();
  });

  // ── Type-ahead ───────────────────────────────
  // Suggestions search, with no internet: the bundled Iconify set (registered by
  // $lib/icons/offline-bundle at start-up), every name in the full mdi and simple-icons sets
  // (a names-only list in its own lazily loaded chunk, $lib/icons/iconNames) and the imported
  // dashboard-icons (served by HOPS from /api/icons). A failure to load either list, or an
  // empty list, is shown in the suggestions — never silently treated as "no icons".
  const bundled = bundledSuggestions(listIcons(''));
  let allNames = $state<IconSuggestion[]>([]);
  let knownNames = $state<Set<string> | null>(null);
  let namesState = $state<'loading' | 'ok' | 'failed'>('loading');
  let namesError = $state('');
  loadIconNames().then(
    (n) => {
      allNames = bundledSuggestions(n.suggest);
      knownNames = n.known;
      namesState = 'ok';
    },
    (err) => {
      namesError = err instanceof Error ? err.message : String(err);
      namesState = 'failed';
      logWarn(`Icon suggestions: could not load the full icon names list: ${namesError}`);
    }
  );
  let dashboard = $state<IconSuggestion[]>([]);
  let dashboardState = $state<'idle' | 'loading' | 'ok' | 'empty' | 'failed'>('idle');
  let dashboardError = $state('');
  let suggestOpen = $state(false);
  let activeIndex = $state(0);

  async function loadDashboardIcons() {
    if (dashboardState !== 'idle') return;
    dashboardState = 'loading';
    try {
      const rows = await getIcons();
      dashboard = dashboardSuggestions(rows);
      dashboardState = dashboard.length > 0 ? 'ok' : 'empty';
    } catch (err) {
      dashboardError = err instanceof Error ? err.message : String(err);
      dashboardState = 'failed';
      logWarn(`Icon suggestions: could not load the dashboard-icons list: ${dashboardError}`);
    }
  }

  const pool = $derived([...bundled, ...dashboard, ...allNames]);
  const suggestions = $derived(rankIconSuggestions(pool, iconSearch));
  const listShown = $derived(suggestOpen && iconSearch.trim() !== '');
  const hasActive = $derived(listShown && suggestions.length > 0);

  const suggestStatus = $derived.by(() => {
    const parts: string[] = [];
    if (listShown && suggestions.length === 0) parts.push('No matching icons.');
    if (bundled.length === 0) parts.push('The offline icon set is not loaded.');
    if (namesState === 'failed') parts.push(`Couldn't load the full icon names list: ${namesError}`);
    if (dashboardState === 'failed') parts.push(`Couldn't load the icon list (dashboard-icons): ${dashboardError}`);
    else if (dashboardState === 'empty') parts.push('The imported dashboard-icons list is empty.');
    else if (dashboardState === 'loading' && listShown) parts.push('Loading dashboard-icons…');
    return parts.join(' ');
  });

  const statusVisible = $derived(listShown || dashboardState === 'failed' || dashboardState === 'empty' || namesState === 'failed');

  // ── Suggestion pictures ───────────────────────────
  // Most suggestions come from the names-only list, so their pictures are not in memory. Once the
  // list has been stable for a pause in typing, the visible ones are loaded in ONE batched call
  // (loadIcons batches per prefix) — only whole names from the list, never the half-typed text,
  // nothing while typing continues. Until then a subtle loading mark shows; offline or a failed
  // load shows an "unavailable" glyph (failures are remembered for the session, so they are not
  // asked for again). iconLoaded is not reactive, so `previewTick` re-renders the list.
  let previewTick = $state(0);
  const isOnline = () => typeof navigator === 'undefined' || navigator.onLine !== false;
  const suggestionPictures = new SuggestionPreviewLoader({
    load: (names, done) =>
      loadIcons(names, (loaded, missing, pending) => {
        const full = (l: { prefix: string; name: string }[]) => l.map((i) => `${i.prefix}:${i.name}`);
        done(full(loaded), full(missing), full(pending));
      }),
    isLoaded: (name) => iconLoaded(name),
    isOnline,
    onChange: () => { previewTick++; },
  });
  onDestroy(() => suggestionPictures.dispose());

  $effect(() => {
    if (!hasActive) return;
    const names = suggestions.filter((s) => s.icon && !s.imageUrl).map((s) => s.icon as string);
    untrack(() => suggestionPictures.schedule(names));
  });

  function pictureState(name: string) {
    void previewTick;
    return suggestionPictures.state(name);
  }

  // ── Live preview ──────────────────────────────────────
  // Never a fetch per keystroke, never a fetch for a name that does not exist:
  //  - a name already in memory (the offline bundle, or fetched earlier) draws at once;
  //  - any other name is fetched only after a PREVIEW_PAUSE_MS pause in typing, and only if
  //    it is in the full names list;
  //  - offline or a failed fetch says "Preview unavailable (offline)" — never a blank.
  const PREVIEW_PAUSE_MS = 400;
  const PREVIEW_TIMEOUT_MS = 8000;
  const CHECKED_PREFIXES = ['mdi', 'simple-icons'];
  type PreviewState = 'none' | 'ready' | 'waiting' | 'loading' | 'unknown' | 'unchecked' | 'offline' | 'nolist';
  let previewState = $state<PreviewState>('none');
  let previewName = $state('');
  let previewTimer: ReturnType<typeof setTimeout> | undefined;
  let previewToken = 0;
  onDestroy(() => clearTimeout(previewTimer));

  /** Hand a typed name to the parent (its tile/folder/tab preview draws it). */
  function pushIcon(name: string) {
    if (name !== (untrack(() => icon) || '')) onIconChange(name);
  }

  function loadWithTimeout(name: string): Promise<unknown> {
    return Promise.race([
      loadIcon(name),
      new Promise((_, reject) => setTimeout(() => reject(new Error('timed out')), PREVIEW_TIMEOUT_MS)),
    ]);
  }

  $effect(() => {
    const name = iconSearch.trim();
    const names = knownNames;
    const ns = namesState;
    clearTimeout(previewTimer);
    const token = ++previewToken;
    if (name === '') {
      previewState = 'none';
      untrack(() => pushIcon(''));
      return;
    }
    if (iconLoaded(name)) {
      previewName = name;
      previewState = 'ready';
      untrack(() => pushIcon(name));
      return;
    }
    previewState = 'waiting';
    previewTimer = setTimeout(async () => {
      if (token !== previewToken) return;
      if (ns === 'loading') return; // the effect runs again when the list arrives
      if (ns === 'failed' || !names) { previewState = 'nolist'; return; }
      if (!names.has(name)) {
        previewState = CHECKED_PREFIXES.includes(name.split(':')[0]) ? 'unknown' : 'unchecked';
        return;
      }
      if (typeof navigator !== 'undefined' && navigator.onLine === false) { previewState = 'offline'; return; }
      previewState = 'loading';
      try {
        await loadWithTimeout(name);
        if (token !== previewToken) return;
        previewName = name;
        previewState = 'ready';
        pushIcon(name);
      } catch {
        if (token === previewToken) previewState = 'offline';
      }
    }, PREVIEW_PAUSE_MS);
  });

  const previewMessage = $derived(
    previewState === 'offline' ? 'Preview unavailable (offline).'
    : previewState === 'unknown' ? 'No preview: not a known icon name.'
    : previewState === 'unchecked' ? 'No preview here: only mdi and simple-icons names can be checked.'
    : previewState === 'nolist' ? "Preview unavailable: couldn't load the icon names list."
    : previewState === 'loading' ? 'Loading preview…'
    : ''
  );

  /** On leaving the field or closing the dialog, the parent gets whatever was typed. A name in
   *  a fully listed set (mdi, simple-icons) that is not in the list is marked missing first, so
   *  drawing it never asks the Iconify API for a name that does not exist. */
  function commitTyped() {
    const name = iconSearch.trim();
    if (name && knownNames && !iconLoaded(name) && !knownNames.has(name)
        && CHECKED_PREFIXES.includes(name.split(':')[0])) {
      addIcon(name, null);
    }
    pushIcon(name);
  }

  function close() {
    commitTyped();
    onClose();
  }

  function openSuggestions() {
    suggestOpen = true;
    activeIndex = 0;
    loadDashboardIcons();
  }

  function acceptSuggestion(s: IconSuggestion) {
    if (s.imageUrl) {
      onIconUrlChange(s.imageUrl);
      onIconChange('');
      iconSearch = '';
    } else if (s.icon) {
      // The live preview hands it to the parent: at once if it is in memory, otherwise after
      // the pause (or when the dialog closes).
      iconSearch = s.icon;
      onIconUrlChange(undefined);
    }
    suggestOpen = false;
  }

  function handleIconKeydown(e: KeyboardEvent) {
    if (e.isComposing) return;
    switch (e.key) {
      case 'ArrowDown':
      case 'ArrowUp': {
        e.preventDefault();
        if (!listShown) {
          if (iconSearch.trim() !== '') openSuggestions();
          return;
        }
        const n = suggestions.length;
        if (n === 0) return;
        activeIndex = (activeIndex + (e.key === 'ArrowDown' ? 1 : -1) + n) % n;
        return;
      }
      case 'Enter':
      case 'Tab':
        if (hasActive && !e.shiftKey) {
          e.preventDefault();
          acceptSuggestion(suggestions[Math.min(activeIndex, suggestions.length - 1)]);
        }
        return;
      case 'Escape':
        if (listShown) {
          // Close only the list; the dialog's own Escape handling skips a prevented event.
          e.preventDefault();
          suggestOpen = false;
        }
        return;
    }
  }

  function handleIconSelect(selection: { icon: string; imageUrl?: string }) {
    deletedNotice = '';
    onIconChange(selection.icon);
    onIconUrlChange(selection.imageUrl);
    iconSearch = selection.icon || '';
    showIconPicker = false;
  }

  // The × beside the picture: no icon (neither the picture nor a typed name).
  function clearCustomIcon() {
    deletedNotice = '';
    onIconUrlChange(undefined);
    onIconChange(undefined);
    iconSearch = '';
  }

  // The picture this dialog uses was deleted in the icon picker: said here, and the default icon is used.
  let deletedNotice = $state('');
  function currentIconDeleted(deleted: { name: string }) {
    onIconUrlChange(undefined);
    onIconChange(undefined);
    iconSearch = '';
    deletedNotice = `The icon "${deleted.name}" was deleted from your icons, so this uses its default icon now. Choose another icon if you want one.`;
  }

  async function handleIconUpload(e: Event) {
    const input = e.target as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;

    const validTypes = ['image/png', 'image/jpeg', 'image/gif', 'image/webp', 'image/svg+xml'];
    if (!validTypes.includes(file.type)) {
      uploadError = 'Invalid file type. Use PNG, JPG, GIF, WebP, or SVG.';
      return;
    }
    // The size limit is the admin's upload.max_bytes_icon setting; uploadIcon refuses an
    // oversize file before sending it, naming the limit and the file's size.

    isUploadingIcon = true;
    uploadError = '';

    try {
      // One step: the server stores the image and adds it to the built-in Uploads category (shown in
      // Settings › Icons and the picker's uploads), or refuses both, so an upload is never kept
      // half-saved.
      // Named after the file (without its extension), else after the tile, folder or tab: the same
      // rule as Settings › Icons, the picker and the server (nameFromFile).
      const iconName = nameFromFile(file.name, ownerName);
      const result = await uploadIcon(file, { categoryId: 'uploads', name: iconName || undefined });
      onIconUrlChange(result.url);
      onIconChange('');
      iconSearch = '';
      toast.success(`Uploaded "${result.name}" to the Uploads category (Settings › Icons)`);
      void loadIconLibrary();
    } catch (err) {
      uploadError = err instanceof Error ? err.message : 'Upload failed';
    } finally {
      isUploadingIcon = false;
      input.value = '';
    }
  }
</script>

<svelte:window ononline={() => previewTick++} onoffline={() => previewTick++} />

<Modal id="icon-edit" {title} titleIcon="mdi:image-edit-outline" onClose={close} maxWidth="560px">
  <div class="body">
    {#if iconUrl}
      <!-- Custom uploaded icon — preview reflects the chosen icon
           background so the user sees what the rendered tile/folder/tab
           will look like. -->
      <div class="custom-icon-display">
        <span class="custom-icon-backing"
              class:has-bg={iconBgColor}
              style:background-color={iconBgColor}>
          <img src={iconSrc(iconUrl)} alt="Custom icon" class="custom-icon-preview" />
        </span>
        <span class="custom-icon-label" data-testid="icon-edit-image-label">{iconUrlSummary(iconUrl, $iconLibrary)}</span>
        <button type="button" class="clear-icon-btn" onclick={clearCustomIcon} title="No icon" aria-label="No icon">
          <Icon icon="mdi:close" width="18" />
        </button>
      </div>
      <small>Or type an icon's name, for example mdi:server</small>
    {/if}
    {#if deletedNotice}
      <p class="deleted-notice" role="status" data-testid="icon-deleted-notice">{deletedNotice}</p>
    {/if}

    <div class="icon-input-wrapper">
      <div class="icon-input">
        <label for="icon-edit-input" class="sr-only">Iconify icon name</label>
        <input
          id="icon-edit-input"
          type="text"
          role="combobox"
          autocomplete="off"
          spellcheck="false"
          aria-autocomplete="list"
          aria-controls="icon-suggest-list"
          aria-expanded={listShown}
          aria-activedescendant={hasActive ? `icon-suggest-${activeIndex}` : undefined}
          aria-describedby="icon-suggest-status icon-preview-status"
          bind:value={iconSearch}
          oninput={() => { deletedNotice = ''; if (iconUrl) onIconUrlChange(undefined); openSuggestions(); }}
          onkeydown={handleIconKeydown}
          onblur={() => { suggestOpen = false; commitTyped(); }}
          placeholder="mdi:server"
          aria-label="Iconify icon name (e.g. mdi:server)"
          disabled={isUploadingIcon}
        />
        {#if previewState === 'ready' && previewName && !iconUrl}
          <div class="icon-preview"
               class:has-bg={iconBgColor}
               style:background-color={iconBgColor}>
            <ColoredIcon icon={previewName} width="32" />
          </div>
        {/if}
        {#if hasActive}
          <ul id="icon-suggest-list" role="listbox" aria-label="Icon suggestions" class="suggestions">
            {#each suggestions as s, i (s.label + (s.imageUrl ?? ''))}
              <!-- Mouse users click a suggestion; keyboard users use ↑/↓ and Tab/Enter on the
                   field (the combobox pattern), so the option itself takes no key events. -->
              <!-- svelte-ignore a11y_click_events_have_key_events -->
              <li
                id="icon-suggest-{i}"
                role="option"
                aria-selected={i === activeIndex}
                class:active={i === activeIndex}
                onmousedown={(e) => e.preventDefault()}
                onclick={() => acceptSuggestion(s)}
                onmousemove={() => { activeIndex = i; }}
              >
                {#if s.imageUrl}
                  <span class="suggestion-icon" aria-hidden="true">
                    <img src={iconSrc(s.imageUrl)} alt="" width="20" height="20" />
                  </span>
                {:else if s.icon}
                  {@const pic = pictureState(s.icon)}
                  {#if pic === 'ready'}
                    <span class="suggestion-icon" data-preview="ready" aria-hidden="true">
                      <Icon icon={s.icon} width="20" />
                    </span>
                  {:else if pic === 'loading'}
                    <!-- Asked for once typing pauses; a subtle mark until it arrives. -->
                    <span class="suggestion-icon" data-preview="loading" role="img" aria-label="Loading preview" title="Loading preview">
                      <span class="suggestion-loading"></span>
                    </span>
                  {:else}
                    {@const why = pic === 'offline' ? 'Preview unavailable (offline)' : 'Preview unavailable'}
                    <span class="suggestion-icon suggestion-unavailable" data-preview={pic} role="img" aria-label={why} title={why}>
                      <Icon icon="mdi:image-off-outline" width="20" />
                    </span>
                  {/if}
                {/if}
                <span class="suggestion-label">{s.label}</span>
                {#if s.source}<span class="suggestion-source">{s.source}</span>{/if}
              </li>
            {/each}
          </ul>
        {/if}
      </div>
      <button
        type="button"
        class="browse-btn"
        onclick={() => showIconPicker = true}
        title="Browse icon library"
        disabled={isUploadingIcon}
      >
        <Icon icon="mdi:apps" width="20" />
        Browse
      </button>
      <button
        type="button"
        class="upload-btn"
        onclick={() => iconFileInput?.click()}
        title="Upload custom icon"
        disabled={isUploadingIcon}
      >
        {#if isUploadingIcon}
          <Icon icon="mdi:loading" width="20" class="spin" />
        {:else}
          <Icon icon="mdi:upload" width="20" />
        {/if}
        Upload
      </button>
      <input
        type="file"
        accept="image/png,image/jpeg,image/gif,image/webp,image/svg+xml"
        onchange={handleIconUpload}
        bind:this={iconFileInput}
        style="display: none;"
        aria-label="Upload custom icon image"
      />
    </div>

    <!-- Always present so screen readers hear it change; empty while there is nothing to say. -->
    <p id="icon-suggest-status" class="suggest-status" role="status">{statusVisible ? suggestStatus : ''}</p>
    <p id="icon-preview-status" class="suggest-status" role="status">{previewMessage}</p>

    {#if uploadError}
      <small class="error-text" role="alert">{uploadError}</small>
    {/if}

    <small class="hint">Type a name for suggestions (↑/↓ to move, Tab or Enter to accept), browse the icon library, use any name from <a href="https://icon-sets.iconify.design/" target="_blank" rel="noopener">iconify.design</a>, or upload your own</small>

    <div class="icon-bg-section">
      <ColorPicker
        label="Icon background"
        selectedColor={iconBgColor}
        onSelect={onIconBgColorChange}
      />
    </div>

    <div class="footer">
      <button type="button" class="btn-primary" onclick={close}>Done</button>
    </div>
  </div>
</Modal>

{#if showIconPicker}
  <IconPickerModal
    currentIcon={icon}
    currentImageUrl={iconUrl}
    onSelect={handleIconSelect}
    onCancel={() => showIconPicker = false}
    onCurrentDeleted={currentIconDeleted}
  />
{/if}

<style>
  .deleted-notice {
    margin: 0;
    padding: 0.5rem 0.75rem;
    border: 1px solid var(--color-warning, var(--border));
    border-radius: 0.375rem;
    background: var(--bg-tertiary);
    color: var(--text-primary);
    font-size: 0.875rem;
  }

  .body {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .custom-icon-display {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.6rem 0.85rem;
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    background: var(--bg-secondary);
  }

  /* Wrapper that takes on the iconBgColor when one is set, so the
     preview in this modal looks like the rendered tile/folder/tab. */
  .custom-icon-backing {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
    border-radius: 0.4rem;
  }

  .custom-icon-backing.has-bg {
    padding: 0.35rem;
  }

  .custom-icon-preview {
    width: 32px;
    height: 32px;
    object-fit: contain;
    flex-shrink: 0;
  }

  .custom-icon-label {
    flex: 1;
    color: var(--text-primary);
    font-size: 0.9rem;
  }

  .clear-icon-btn {
    background: none;
    border: none;
    color: var(--text-secondary);
    cursor: pointer;
    padding: 0.25rem;
    display: flex;
    align-items: center;
  }

  .clear-icon-btn:hover {
    color: var(--color-error, #ef4444);
  }

  .icon-input-wrapper {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
  }

  .icon-input {
    flex: 1;
    position: relative;
    min-width: 12rem;
  }

  .icon-input input {
    width: 100%;
    padding: 0.5rem 2.5rem 0.5rem 0.75rem;
    border: 1px solid var(--border);
    border-radius: 0.4rem;
    background: var(--bg-secondary);
    color: var(--text-primary);
    font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
    font-size: 0.9rem;
  }

  /* The placeholder is readable — the theme's secondary text colour at full
     opacity (≥ 8:1 on --bg-secondary in both themes; the browser default was ~2:1). */
  .icon-input input::placeholder {
    color: var(--text-secondary);
    opacity: 1;
    font-style: italic;
  }

  .hint {
    color: var(--text-secondary);
  }

  /* The accent blue is ~3.9:1 on the dark --bg-secondary, and theme presets change that
     background; the hint's link uses the primary text colour, underlined, so it stays
     readable on every preset. */
  .hint a {
    color: var(--text-primary);
    text-decoration: underline;
  }

  .suggestions {
    position: absolute;
    top: calc(100% + 0.25rem);
    left: 0;
    right: 0;
    z-index: 5;
    list-style: none;
    margin: 0;
    padding: 0.25rem;
    border: 1px solid var(--border);
    border-radius: 0.4rem;
    background: var(--bg-primary);
    box-shadow: 0 6px 18px var(--shadow);
  }

  .suggestions li {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.35rem 0.5rem;
    border-radius: 0.3rem;
    cursor: pointer;
    color: var(--text-primary);
    font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
    font-size: 0.85rem;
  }

  .suggestions li.active {
    background: var(--bg-tertiary);
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }

  .suggestion-icon {
    display: inline-flex;
    width: 20px;
    height: 20px;
    flex-shrink: 0;
  }

  .suggestion-icon img {
    width: 20px;
    height: 20px;
    object-fit: contain;
  }

  .suggestion-loading {
    width: 16px;
    height: 16px;
    margin: 2px;
    border-radius: 3px;
    background: var(--text-secondary);
    opacity: 0.25;
    animation: suggestion-pulse 1.2s ease-in-out infinite;
  }

  @keyframes suggestion-pulse {
    50% { opacity: 0.1; }
  }

  @media (prefers-reduced-motion: reduce) {
    .suggestion-loading { animation: none; }
  }

  .suggestion-unavailable {
    color: var(--text-secondary);
  }

  .suggestion-label {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .suggestion-source {
    font-family: inherit;
    font-size: 0.75rem;
    color: var(--text-secondary);
  }

  .suggest-status {
    margin: 0;
    font-size: 0.8rem;
    color: var(--text-secondary);
  }

  /* Empty, it stays in the accessibility tree (a live region) but out of the flex flow. */
  .suggest-status:empty {
    position: absolute;
  }

  .icon-input input:focus {
    outline: none;
    border-color: var(--accent);
  }

  .icon-preview {
    position: absolute;
    right: 0.5rem;
    top: 50%;
    transform: translateY(-50%);
    color: var(--accent-text);
    border-radius: 0.4rem;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    pointer-events: none;
  }

  .icon-preview.has-bg {
    padding: 0.2rem;
    /* Override the negative-position trick — we still want a coloured box,
       not a tiny pill behind the icon. */
    right: 0.3rem;
  }

  .browse-btn,
  .upload-btn {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    padding: 0.5rem 0.85rem;
    border: 1px solid var(--border);
    border-radius: 0.4rem;
    background: var(--bg-secondary);
    color: var(--text-primary);
    cursor: pointer;
    font-size: 0.9rem;
  }

  .browse-btn:hover,
  .upload-btn:hover {
    border-color: var(--accent);
  }

  .error-text {
    color: var(--color-error, #ef4444);
  }

  .icon-bg-section {
    margin-top: 0.5rem;
    padding-top: 0.75rem;
    border-top: 1px solid var(--border);
  }

  .footer {
    display: flex;
    justify-content: flex-end;
    margin-top: 0.75rem;
  }

  .btn-primary {
    padding: 0.5rem 1.25rem;
    border: none;
    border-radius: 0.4rem;
    background: var(--accent-solid);
    color: var(--on-accent);
    font-weight: 500;
    cursor: pointer;
  }

  .btn-primary:hover {
    filter: brightness(1.1);
  }

  :global(.spin) {
    animation: spin 1s linear infinite;
  }

  @keyframes spin {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }
</style>
