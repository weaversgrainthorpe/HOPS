<script lang="ts">
  import { iconSrc, chosenIconOnError } from '$lib/utils/packagedIcon';
  import { themeBackdrop } from '$lib/stores/themeBackdrop';
  import { iconBackdrop } from '$lib/icons/iconVariant';
  import NoIconButton from '../editor/NoIconButton.svelte';
  import Icon, { addIcon, iconLoaded, listIcons, loadIcon, loadIcons } from '@iconify/svelte';
  import { ICON_SETS_WORDS, iconSetIncluded } from '$lib/icons/iconSets';
  import { onDestroy, untrack } from 'svelte';
  import { loadIconNames } from '$lib/icons/iconNames';
  import Modal from '../shared/Modal.svelte';
  import Button from '../shared/Button.svelte';
  import ActionButton from '../shared/ActionButton.svelte';
  import UploadButton from '../shared/UploadButton.svelte';
  import ColoredIcon from '../ColoredIcon.svelte';
  import ColorPicker from './ColorPicker.svelte';
  import IconPickerModal from './IconPickerModal.svelte';
  import { uploadIcon } from '$lib/utils/api';
  import { loadIconLibrary } from '$lib/icons/iconLibrary';
  import { iconUrlSummary, nameFromFile, uploadTypeProblem, ICON_UPLOAD_TYPES, UPLOADS_PLACE, PICTURE_RIGHTS_HINT } from '$lib/icons/iconManage';
  import { iconLibrary, ensureIconLibrary } from '$lib/icons/iconLibrary';
  import { topIcons, type IconHit } from '$lib/icons/iconSearch';
  import { buildPackagedPool } from '$lib/icons/packagedIcons';
  import { HOPS_ICON_PREFIXES } from '$lib/icons/hopsIcons';
  import { builtInIcons, ensureBuiltInIcons } from '$lib/icons/builtInIcons';
  import SourceTag from '../shared/SourceTag.svelte';
  import { SuggestionPreviewLoader } from '$lib/utils/suggestionPreview';
  import { toast } from '$lib/stores/toast';
  import { logWarn } from '$lib/utils/errors';

  // All icon-related editing lives here, opened from a small "Edit icon"
  // button in the parent (tile / group / tab) modal. Mirrors the original
  // inline icon section but in a focused sub-modal — keeps the parent
  // form concerned only with its own properties.
  //
  // Changes go to the per-field callbacks as they are made, but the caller (TileIconField) holds them
  // as this dialog's draft: Save hands the draft over (a typed name included), and Cancel, × and
  // Escape throw away just this dialog's changes (tenet 5). The parent's own Save/Cancel still
  // controls when the whole tile / folder / tab is kept. An upload is kept in Your icons › Uploads
  // either way (the server stores it at once), as the hint under Upload says.

  interface Props {
    title?: string;
    /** The tile's, folder's or tab's name: an upload's name when its file name gives none. */
    ownerName?: string;
    icon?: string;
    iconUrl?: string;
    iconBgColor?: string;
    /** Offer the icon background colour (off where the thing stores one icon and no colour: detectors, Discovery categories). */
    background?: boolean;
    onIconChange: (icon: string | undefined) => void;
    onIconUrlChange: (iconUrl: string | undefined) => void;
    onIconBgColorChange: (c: string | undefined) => void;
    /** Save: the caller keeps this dialog's changes (after the typed name is handed over). */
    onSave: () => void;
    /**
     * A picture was deleted in the icon picker (whatever this dialog then does): the caller checks it
     * against the value its field holds, which must never keep pointing at a deleted picture (Cancel too).
     */
    onPictureDeleted?: (picture: { name: string; imageUrl?: string }) => void;
    /** Cancel, × or Escape: the caller throws this dialog's changes away. */
    onClose: () => void;
    /** Why the caller refused to save (said at the top, as a pick's refusal is). */
    refusal?: string;
    /**
     * A picture the caller can't hold yet (a dashboard's icon pointer, until phase 3.4): given a picked picture's
     * address (undefined for an upload, before it is made), the reason it is refused, or '' when it is taken. A
     * refused pick changes nothing and the reason is said at once.
     */
    refusePicture?: (imageUrl: string | undefined) => string;
  }

  let {
    title = 'Edit icon',
    ownerName = '',
    icon,
    iconUrl,
    iconBgColor,
    background = true,
    onIconChange,
    onIconUrlChange,
    onIconBgColorChange,
    onSave,
    onPictureDeleted,
    onClose,
    refusal = '',
    refusePicture,
  }: Props = $props();

  /** Why the last pick was refused (refusePicture), said at once. */
  let pickRefusal = $state('');
  /** True (and the reason said) when the caller can't hold this picture; nothing is changed then. */
  function pictureRefused(imageUrl: string | undefined): boolean {
    pickRefusal = refusePicture ? refusePicture(imageUrl) : '';
    return pickRefusal !== '';
  }

  // Local copy of the iconify name so typing feels snappy.
  // svelte-ignore state_referenced_locally
  let iconSearch = $state(icon || '');
  let showIconPicker = $state(false);
  let isUploadingIcon = $state(false);
  let uploadError = $state('');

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
  // THE icon search (Task 68b fix round 1, UI1): the name box offers the first few icons of the one
  // search Settings › Icons and the picker use ($lib/icons/iconSearch topIcons): Your icons, then every
  // built-in icon (Dashboard Icons, the Icon library, Material Design, Simple Icons, Font Awesome), in
  // that order, each with its set. A list that couldn't be read is said under the
  // box, never silently treated as "no icons". The full names list also tells the live preview
  // whether a typed name exists (knownNames).
  const bundled = listIcons('');
  let knownNames = $state<Set<string> | null>(null);
  let namesState = $state<'loading' | 'ok' | 'failed'>('loading');
  let namesError = $state('');
  loadIconNames().then(
    (n) => {
      knownNames = n.known;
      namesState = 'ok';
    },
    (err) => {
      namesError = err instanceof Error ? err.message : String(err);
      namesState = 'failed';
      logWarn(`Icon suggestions: could not load the full icon names list: ${namesError}`);
    }
  );
  let suggestOpen = $state(false);
  let activeIndex = $state(0);
  let built = $derived($builtInIcons);
  let lib = $derived($iconLibrary);

  /** The lists the search needs: read once when the box is first used. */
  function loadSearchLists() {
    void ensureIconLibrary();
    void ensureBuiltInIcons();
  }

  const pool = $derived(
    buildPackagedPool({ dashboardNames: built.info?.dashboardNames ?? null, libraryIcons: lib.icons, bundled, allNames: built.names })
  );
  const suggestions = $derived(
    topIcons({ library: lib.icons, pool, query: iconSearch, category: '', source: '', sort: 'name', usage: null })
  );
  const listShown = $derived(suggestOpen && iconSearch.trim() !== '');
  const hasActive = $derived(listShown && suggestions.length > 0);

  const suggestStatus = $derived.by(() => {
    const parts: string[] = [];
    if (listShown && suggestions.length === 0) parts.push('No matching icons.');
    if (bundled.length === 0) parts.push("The built-in icons couldn't be loaded. Reload the page.");
    if (built.namesState === 'failed') parts.push(`Couldn't load the full icon names list: ${built.namesError}`);
    if (built.infoError) parts.push(`Couldn't load the Dashboard Icons: ${built.infoError}`);
    if (lib.state === 'failed') parts.push(`Couldn't load your icons: ${lib.error ?? ''}`);
    return parts.join(' ');
  });

  const statusVisible = $derived(listShown || !!built.infoError || built.namesState === 'failed' || lib.state === 'failed');

  // ── Suggestion pictures ───────────────────────────
  // Most suggestions come from the names-only list, so their pictures are not in memory. Once the
  // list has been stable for a pause in typing, the visible ones are loaded in ONE batched call
  // (loadIcons batches per prefix) — only whole names from the list, never the half-typed text,
  // nothing while typing continues. Every one is asked of HOPS (Task 171: never the internet). Until
  // then a subtle loading mark shows; a failed load shows an "unavailable" glyph (failures are
  // remembered for the session, so they are not asked for again). iconLoaded is not reactive, so
  // `previewTick` re-renders the list.
  let previewTick = $state(0);
  const suggestionPictures = new SuggestionPreviewLoader({
    load: (names, done) =>
      loadIcons(names, (loaded, missing, pending) => {
        const full = (l: { prefix: string; name: string }[]) => l.map((i) => `${i.prefix}:${i.name}`);
        done(full(loaded), full(missing), full(pending));
      }),
    isLoaded: (name) => iconLoaded(name),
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
  //  - a name already in memory (the page's own icons, or sent by HOPS earlier) draws at once;
  //  - any other name is asked of HOPS only after a PREVIEW_PAUSE_MS pause in typing, and only if
  //    it is in the full names list (never the internet, Task 171: with no internet it still draws);
  //  - a failed fetch says why ("Preview unavailable: HOPS couldn't send this icon…") — never a blank.
  const PREVIEW_PAUSE_MS = 400;
  const PREVIEW_TIMEOUT_MS = 8000;
  const CHECKED_PREFIXES: string[] = [...HOPS_ICON_PREFIXES];
  type PreviewState = 'none' | 'ready' | 'waiting' | 'loading' | 'unknown' | 'failed' | 'nolist' | 'notIncluded';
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
    // A set HOPS doesn't include is never handed on, even one still in this browser's icon memory from
    // before (Task 166): said once typing pauses.
    if (!iconSetIncluded(name)) {
      previewState = 'waiting';
      previewTimer = setTimeout(() => {
        if (token === previewToken) previewState = 'notIncluded';
      }, PREVIEW_PAUSE_MS);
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
        previewState = 'unknown'; // every included set is fully listed (CHECKED_PREFIXES)
        return;
      }
      // Every built-in icon comes from HOPS itself, so it previews with no internet (Task 171).
      previewState = 'loading';
      try {
        await loadWithTimeout(name);
        if (token !== previewToken) return;
        previewName = name;
        previewState = 'ready';
        pushIcon(name);
      } catch {
        if (token === previewToken) previewState = 'failed';
      }
    }, PREVIEW_PAUSE_MS);
  });

  const previewMessage = $derived(
    previewState === 'failed' ? "Preview unavailable: HOPS couldn't send this icon. Reload the page; if it stays, see Settings › Logs."
    : previewState === 'unknown' ? 'No preview: not a known icon name.'
    : previewState === 'nolist' ? "No preview: the list of icon names couldn't be loaded. Reload the page."
    : previewState === 'notIncluded' ? notIncludedWords(iconSearch.trim())
    : previewState === 'loading' ? 'Loading preview…'
    : ''
  );

  /** Why a typed name can't be used: which sets can, and, for a web address, how to use a picture from one. */
  function notIncludedWords(name: string): string {
    // While the caller refuses a new picture (a dashboard's pointer, until 3.4), Upload isn't offered.
    const web = !refusePicture && /^https?:\/\//i.test(name)
      ? ' To use a picture from a web address, click Upload, or use From address on Settings › Icons.'
      : '';
    return `"${name}" can't be used. ${ICON_SETS_WORDS} Click Browse to pick one.${web}`;
  }

  /** On leaving the field or closing the dialog, the parent gets whatever was typed. A name in
   *  a fully listed set (mdi, simple-icons) that is not in the list is marked missing first, so
   *  drawing it never asks the Iconify API for a name that does not exist. */
  function commitTyped() {
    const name = iconSearch.trim();
    // A name from a set HOPS doesn't include is never handed on (the message under the box says why).
    if (!iconSetIncluded(name)) {
      previewState = 'notIncluded';
      return;
    }
    if (name && knownNames && !iconLoaded(name) && !knownNames.has(name)
        && CHECKED_PREFIXES.includes(name.split(':')[0])) {
      addIcon(name, null);
    }
    pushIcon(name);
  }

  /** Save: the typed name is handed over, then the caller keeps the changes. */
  function save() {
    commitTyped();
    // Refused in the dialog, which stays open with the reason under the name box (Task 166).
    if (!iconUrl && !iconSetIncluded(iconSearch.trim())) return;
    onSave();
  }

  function openSuggestions() {
    suggestOpen = true;
    activeIndex = 0;
    loadSearchLists();
  }

  function acceptSuggestion(s: IconHit) {
    if (s.imageUrl) {
      if (pictureRefused(s.imageUrl)) return;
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
    // A picture the caller can't hold: the picker closes and the reason is said here, at once; nothing changes.
    if (selection.imageUrl && pictureRefused(selection.imageUrl)) {
      showIconPicker = false;
      return;
    }
    pickRefusal = '';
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

  async function handleIconUpload(files: File[]) {
    const file = files[0];
    if (!file) return;
    // Refused before anything is uploaded when the caller can't hold a new picture of yours.
    if (pictureRefused(undefined)) return;

    const typeProblem = uploadTypeProblem(file);
    if (typeProblem) {
      uploadError = typeProblem;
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
      toast.success(`Uploaded "${result.name}" to ${UPLOADS_PLACE}`);
      void loadIconLibrary();
    } catch (err) {
      uploadError = err instanceof Error ? err.message : "Couldn't upload the file";
    } finally {
      isUploadingIcon = false;
    }
  }
</script>


<Modal id="icon-edit" {title} titleIcon="mdi:image-edit-outline" {onClose} size="medium">
  <div class="body">
    {#if iconUrl}
      <!-- Custom uploaded icon — preview reflects the chosen icon
           background so the user sees what the rendered tile/folder/tab
           will look like. -->
      <div class="custom-icon-display">
        <span class="custom-icon-backing"
              class:has-bg={iconBgColor}
              style:background-color={iconBgColor}>
          <img use:chosenIconOnError={iconUrl} src={iconSrc(iconUrl, iconBackdrop({ iconBgColor }, $themeBackdrop))} alt="Custom icon" class="custom-icon-preview" />
        </span>
        <span class="custom-icon-label" data-testid="icon-edit-image-label">{iconUrlSummary(iconUrl, $iconLibrary)}</span>
        <!-- THE No icon button (as TileIconField): the × means close only (CA3-11). -->
        <NoIconButton onclick={clearCustomIcon} />
      </div>
      <small>Or type an icon's name, for example mdi:server</small>
    {/if}
    {#if pickRefusal || refusal}
      <p class="field-error pick-refusal" role="alert" data-testid="icon-pick-refusal">{pickRefusal || refusal}</p>
    {/if}
    {#if deletedNotice}
      <p class="alert-warning deleted-notice" role="status" data-testid="icon-deleted-notice">{deletedNotice}</p>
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
            {#each suggestions as s, i (s.key)}
              <!-- Mouse users click a suggestion; keyboard users use ↑/↓ and Tab/Enter on the
                   field (the combobox pattern), so the option itself takes no key events. -->
              <!-- svelte-ignore a11y_click_events_have_key_events -->
              <li
                id="icon-suggest-{i}"
                data-icon={s.icon ?? ''}
                role="option"
                aria-selected={i === activeIndex}
                class:active={i === activeIndex}
                onmousedown={(e) => e.preventDefault()}
                onclick={() => acceptSuggestion(s)}
                onmousemove={() => { activeIndex = i; }}
              >
                {#if s.imageUrl}
                  <span class="suggestion-icon" aria-hidden="true">
                    <img use:chosenIconOnError={s.imageUrl} src={iconSrc(s.imageUrl, $themeBackdrop)} alt="" width="20" height="20" />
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
                    <span class="suggestion-icon suggestion-unavailable" data-preview={pic} role="img" aria-label="Preview unavailable" title="Preview unavailable">
                      <Icon icon="mdi:image-off-outline" width="20" />
                    </span>
                  {/if}
                {/if}
                <span class="suggestion-label">{s.label}</span>
                <!-- Its set: the same tag as Settings › Icons and the picker. -->
                <span class="suggestion-tags"><SourceTag text={s.source} /></span>
              </li>
            {/each}
          </ul>
        {/if}
      </div>
      <Button variant="secondary" icon="mdi:apps" onclick={() => (showIconPicker = true)} disabled={isUploadingIcon}>Browse</Button>
      <UploadButton
        what="an icon"
        label="Upload"
        multiple={false}
        variant="secondary"
        inputLabel="Upload custom icon image"
        accept={ICON_UPLOAD_TYPES}
        uploading={isUploadingIcon}
        onfiles={(f) => void handleIconUpload(f)}
      />
    </div>

    <!-- Always present so screen readers hear it change; empty while there is nothing to say. -->
    <p id="icon-suggest-status" class="suggest-status" role="status">{statusVisible ? suggestStatus : ''}</p>
    <p id="icon-preview-status" class="suggest-status" role="status">{previewMessage}</p>

    <!-- Where an upload goes, said where it is made (not on hover only): plain text, so touch users see it too.
         Where they are sorted is plain text too, never a link that would leave the edit (Task 123). -->
    <p class="hint upload-hint" data-testid="icon-upload-hint">Uploads go into Your icons › Uploads. Sort them in Settings › Icons.</p>
    <p class="hint upload-hint" data-testid="picture-rights-hint">{PICTURE_RIGHTS_HINT}</p>

    {#if uploadError}
      <small class="error-text" role="alert">{uploadError}</small>
    {/if}

    <small class="hint">Type a name for suggestions (↑/↓ to move, Tab or Enter to accept), click Browse to pick one of the icons that come with HOPS, or click Upload to add your own.</small>

    {#if background}
      <div class="icon-bg-section">
        <ColorPicker
          label="Icon background"
          selectedColor={iconBgColor}
          onSelect={onIconBgColorChange}
        />
      </div>
    {/if}

  </div>
  {#snippet footer()}
    <ActionButton action="cancel" onclick={onClose} />
    <!-- Held while an upload runs, so the uploaded picture always reaches the field (never a Save that drops it). -->
    <ActionButton action="save" onclick={save} busy={isUploadingIcon} />
  {/snippet}
</Modal>

{#if showIconPicker}
  <IconPickerModal
    currentIcon={icon}
    currentImageUrl={iconUrl}
    onSelect={handleIconSelect}
    onCancel={() => showIconPicker = false}
    onCurrentDeleted={currentIconDeleted}
    onAnyDeleted={(i) => onPictureDeleted?.({ name: i.name, imageUrl: i.imageUrl })}
  />
{/if}

<style>
  /* app.css .alert-warning draws it (CA3-12). */
  .deleted-notice {
    margin: 0;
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
    font-size: var(--font-small);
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
    font-family: var(--font-mono);
  }

  /* The placeholder is readable — the theme's secondary text colour at full
     opacity (≥ 8:1 on --bg-secondary in both themes; the browser default was ~2:1). */
  .icon-input input::placeholder {
    color: var(--text-secondary);
    opacity: 1;
    font-style: italic;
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
    font-family: var(--font-mono);
    font-size: var(--font-small);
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


  .suggestion-unavailable {
    color: var(--text-secondary);
  }

  .suggestion-label {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .suggestion-tags {
    display: inline-flex;
    gap: 0.25rem;
    flex-shrink: 0;
  }

  .suggest-status {
    margin: 0;
    font-size: var(--font-tiny);
    color: var(--text-secondary);
  }

  /* Empty, it stays in the accessibility tree (a live region) but out of the flex flow. */
  .suggest-status:empty {
    position: absolute;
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

  .error-text {
    color: var(--color-error-text);
  }

  .icon-bg-section {
    margin-top: 0.5rem;
    padding-top: 0.75rem;
    border-top: 1px solid var(--border);
  }

  :global(.spin) {
    animation: spin 1s linear infinite;
  }

  @keyframes spin {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }
</style>
