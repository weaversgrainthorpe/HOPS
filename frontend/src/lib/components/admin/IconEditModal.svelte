<script lang="ts">
  import { IF_IT_KEEPS_HAPPENING } from '#lib/utils/reportWhere.ts';
  import { iconSrc, chosenIconOnError } from '#lib/utils/packagedIcon.ts';
  import { themeBackdrop } from '#lib/stores/themeBackdrop.ts';
  import { colourBehind, iconBackdrop } from '#lib/icons/iconVariant.ts';
  import NoIconButton from '../editor/NoIconButton.svelte';
  import Icon, { addIcon, iconLoaded, listIcons, loadIcon, loadIcons } from '@iconify/svelte';
  import { iconSetIncluded } from '#lib/icons/iconSets.ts';
  import { onDestroy, untrack } from 'svelte';
  import { loadIconNames } from '#lib/icons/iconNames.ts';
  import Modal from '../shared/Modal.svelte';
  import Button from '../shared/Button.svelte';
  import ActionButton from '../shared/ActionButton.svelte';
  import UploadButton from '../shared/UploadButton.svelte';
  import ColoredIcon from '../ColoredIcon.svelte';
  import ColorPicker from './ColorPicker.svelte';
  import IconPickerModal from './IconPickerModal.svelte';
  import { getPictureList, uploadPicture } from '#lib/utils/api.ts';
  import type { ListSource, PictureEntry, PictureRow } from '#lib/generated/wire.ts';
  import { iconUrlSummary, uploadTypeProblem, uploadsHint, ICON_UPLOAD_TYPES, UPLOADS_PLACE, PICTURE_RIGHTS_HINT } from '#lib/icons/iconManage.ts';
  import { drawnIcon } from '#lib/icons/iconPointer.ts';
  import { addedText, originTag, setNameOf, PICTURE_WORDS } from '#lib/pictures/pictureList.ts';
  import { errorReason } from '#lib/utils/errors.ts';
  import { HOPS_ICON_PREFIXES } from '#lib/icons/hopsIcons.ts';
  import SourceTag from '../shared/SourceTag.svelte';
  import { SuggestionPreviewLoader } from '#lib/utils/suggestionPreview.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { logWarn } from '#lib/utils/errors.ts';

  // All icon-related editing lives here, opened from a small "Edit icon"
  // button in the parent (tile / group / tab) modal. Mirrors the original
  // inline icon section but in a focused sub-modal — keeps the parent
  // form concerned only with its own properties.
  //
  // Changes go to the per-field callbacks as they are made, but the caller (TileIconField) holds them
  // as this dialog's draft: Save hands the draft over (a typed name included), and Cancel, × and
  // Escape throw away just this dialog's changes (tenet 5). The parent's own Save/Cancel still
  // controls when the whole tile / folder / tab is kept. An upload is kept in Uploads
  // either way (the server stores it at once), as the hint under Upload says.

  interface Props {
    title?: string;
    /** The tile's, folder's or tab's name: an upload's name when its file name gives none. */
    ownerName?: string;
    icon?: string;
    iconUrl?: string;
    /** The pointer the field held when this dialog opened ("yours:<id>" or a built-in's key): marked Chosen in the
     *  picker, and a delete of that picture there is said here. */
    pointer?: string;
    iconBgColor?: string;
    /** Offer the icon background colour (off where the thing stores one icon and no colour: detectors, Discovery categories). */
    background?: boolean;
    /** Nothing chosen means no icon (as TileIconField's), not a tile's default icon: what a deleted icon leaves. */
    emptyIsNoIcon?: boolean;
    /** The icon that takes a deleted one's place, in words ("the page's own icon"); '' when it is the default icon, or none. */
    fallback?: string;
    onIconChange: (icon: string | undefined) => void;
    onIconUrlChange: (iconUrl: string | undefined) => void;
    onIconBgColorChange: (c: string | undefined) => void;
    /** Save: the caller keeps this dialog's changes (after the typed name is handed over). */
    onSave: () => void;
    /**
     * A row was picked (from the suggestions, Browse or an upload): its entry, as the server sent it, which the
     * caller keeps as the pointer it holds; undefined once something else is typed or the icon is cleared.
     */
    onEntryChange?: (entry: PictureEntry | undefined) => void;
    /**
     * One of your icons was deleted in the icon picker (whatever this dialog then does): the caller checks its row
     * against the pointer or picture its field holds, which must never keep pointing at a deleted picture (Cancel too).
     */
    onPictureDeleted?: (row: PictureRow) => void;
    /** No icon was clicked, which is a choice (a tile drawn as text only), not only an icon cleared. */
    onNoIcon?: () => void;
    /** Cancel, × or Escape: the caller throws this dialog's changes away. */
    onClose: () => void;
  }

  let {
    title = 'Edit icon',
    ownerName = '',
    icon,
    iconUrl,
    pointer,
    iconBgColor,
    background = true,
    emptyIsNoIcon = false,
    fallback = '',
    onIconChange,
    onIconUrlChange,
    onIconBgColorChange,
    onSave,
    onEntryChange,
    onPictureDeleted,
    onNoIcon,
    onClose,
  }: Props = $props();

  /** The picked picture's name (its label: "Your icon: <name>"). */
  let pickedName = $state('');
  /** The ref picked last, at first the one the dialog was opened with, '' once a name is typed instead (the picker marks
   *  it Chosen, and a delete there is checked against it). */
  // svelte-ignore state_referenced_locally
  let pickedRef = $state(pointer ?? '');
  /** A row was picked: the picture (or set icon) it draws, and its entry for the caller. */
  function pickRow(row: PictureRow) {
    const d = drawnIcon(row.entry.ref, [[row.entry]]);
    pickedName = row.name;
    pickedRef = row.entry.ref;
    if (d.address) {
      onIconUrlChange(d.address);
      onIconChange('');
      iconSearch = '';
    } else {
      onIconUrlChange(undefined);
      iconSearch = d.name ?? row.entry.ref;
    }
    onEntryChange?.(row.entry);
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

  // ── Type-ahead ───────────────────────────────
  // THE icon search (Task 68b fix round 1, UI1): the name box offers the first few icons of the one
  // list Settings › Icons and the picker draw (the server's, yours and every built-in), in the type-ahead's
  // own order (the exact name or set name first, then names that start with what was typed, then the rest),
  // each with its mark. A list that couldn't be read is said under the box, never silently treated as
  // "no icons". The full names list also tells the live preview whether a typed name exists (knownNames).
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
  // THE icon list's search (the server's one list: yours and every built-in, Settings › Icons' and the picker's),
  // its first rows; a read that fails is said under the box, never shown as "no icons".
  // Each answer is kept with the text it answers: rows or a failure of an older text never stand for the text typed
  // now (R3.4 review B6): while a newer read waits there are no rows, and Enter picks nothing.
  let suggestAnswer = $state<{ q: string; rows: PictureRow[]; sources: ListSource[]; error: string } | null>(null);
  $effect(() => {
    const q = iconSearch.trim();
    if (!suggestOpen || !q) return;
    const t = setTimeout(async () => {
      try {
        // The type-ahead's own order (sort best): the exact name or set name first, then names that start with it.
        const l = await getPictureList('icon', { q, size: 8, sort: 'best' });
        if (iconSearch.trim() === q) suggestAnswer = { q, rows: l.rows, sources: l.sources, error: '' };
      } catch (e) {
        if (iconSearch.trim() === q) suggestAnswer = { q, rows: [], sources: [], error: errorReason(e) };
      }
    }, 150);
    return () => clearTimeout(t);
  });
  const currentAnswer = $derived(suggestAnswer && suggestAnswer.q === iconSearch.trim() ? suggestAnswer : null);
  const suggestError = $derived(currentAnswer?.error ?? '');
  const suggestions = $derived(
    (currentAnswer?.rows ?? []).map((r) => {
      const d = drawnIcon(r.entry.ref, [[r.entry]]);
      return { key: r.entry.ref, icon: d.name, imageUrl: d.address, label: r.name, source: originTag(r, setNameOf(r, currentAnswer?.sources)), row: r };
    })
  );
  type Suggestion = (typeof suggestions)[number];
  // A typed name that is a suggestion's own name (one of your uploads, "router"; case ignored): that icon, never
  // refused (Task 5.A8b, W4). Several of that name: one of yours if only one is, else none (the words say pick one).
  const sameNamed = $derived.by(() => {
    const typed = iconSearch.trim().toLowerCase();
    return typed === '' ? [] : suggestions.filter((s) => s.label.trim().toLowerCase() === typed);
  });
  const namedPick = $derived.by((): Suggestion | null => {
    if (sameNamed.length === 1) return sameNamed[0];
    const yours = sameNamed.filter((s) => s.row.entry.ref.startsWith('yours:'));
    return yours.length === 1 ? yours[0] : null;
  });
  const listShown = $derived(suggestOpen && iconSearch.trim() !== '');
  const hasActive = $derived(listShown && suggestions.length > 0);

  const suggestStatus = $derived.by(() => {
    const parts: string[] = [];
    if (listShown && !currentAnswer) parts.push('Loading…');
    else if (listShown && suggestions.length === 0 && !suggestError) parts.push('No matching icons.');
    if (bundled.length === 0) parts.push("The built-in icons couldn't be loaded. Reload the page.");
    if (suggestError) parts.push(`Couldn't look up the icons: ${suggestError}`);
    // The names list tells the live preview whether a typed name exists: its failure is said, not only logged.
    if (namesState === 'failed') parts.push(`Couldn't load the full icon names list: ${namesError}`);
    return parts.join(' ');
  });
  const statusVisible = $derived(listShown || !!suggestError || namesState === 'failed');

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
    previewState === 'failed' ? `Preview unavailable: HOPS couldn't send this icon. Reload the page; ${IF_IT_KEEPS_HAPPENING}.`
    : previewState === 'unknown' ? 'No preview: not a known icon name.'
    : previewState === 'nolist' ? "No preview: the list of icon names couldn't be loaded. Reload the page."
    : previewState === 'notIncluded' ? notIncludedWords(iconSearch.trim())
    : previewState === 'loading' ? 'Loading preview…'
    : ''
  );

  /** Why a typed name can't be used, and where to pick one; for a web address, how to use a picture from one. A
   *  name several of the suggestions have says to pick one of them, in the list a click on the name opens again; one only one of them has is never refused. */
  function notIncludedWords(name: string): string {
    if (namedPick) return '';
    if (sameNamed.length > 1) return `Several icons are called "${name}": click the name you typed, then the one you want in the list below it.`;
    const web = /^https?:\/\//i.test(name)
      ? ' To use a picture from a web address, click Browse, then From address, and paste the web address there.'
      : '';
    return `"${name}" isn't the name of one of your icons or of an icon that comes with HOPS. Type part of a name to see the icons that have it, or click Browse to pick one.${web}`;
  }

  /** On leaving the field or closing the dialog, the parent gets whatever was typed. A name in
   *  a fully listed set (mdi, simple-icons) that is not in the list is marked missing first, so
   *  drawing it never asks the Iconify API for a name that does not exist. */
  function commitTyped() {
    const name = iconSearch.trim();
    // A name from a set HOPS doesn't include is never handed on (the message under the box says why), but the name
    // of a suggestion (one of your icons) is that icon.
    if (!iconSetIncluded(name)) {
      if (namedPick) {
        pickRow(namedPick.row);
        return;
      }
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
  let bgPicker = $state<ColorPicker>();
  function save() {
    commitTyped();
    // Refused in the dialog, which stays open with the reason under the name box (Task 166).
    if (!iconUrl && !iconSetIncluded(iconSearch.trim())) return;
    if (bgPicker?.refusal()) return; // shown under the colour code
    onSave();
  }

  // A press anywhere takes the focus from the name box on the way DOWN, before its click. Leaving the box closes the
  // suggestions, and with them the "Loading…" or "No matching icons." line under it, which moved the dialog's buttons
  // up under the pointer: the release then landed beside the button pressed (below Save, which did nothing, or outside
  // the dialog, whose backdrop closed it keeping nothing), with no word (Task R3.7c c13). So while a press is held,
  // leaving the box waits until the press has ended and its click has run: nothing moves under the pointer.
  let iconInput = $state<HTMLInputElement>();
  let pressHeld = false;
  let leaveWaiting = false;
  let leaveTimer: ReturnType<typeof setTimeout> | undefined;
  function leaveField() {
    suggestOpen = false;
    commitTyped();
  }
  function fieldBlurred() {
    if (pressHeld) leaveWaiting = true;
    else leaveField();
  }
  $effect(() => {
    const down = () => { pressHeld = true; };
    const up = () => {
      pressHeld = false;
      if (!leaveWaiting) return;
      leaveWaiting = false;
      // After this release's click, which runs in the same task; not if the press gave the box its focus back.
      leaveTimer = setTimeout(() => { if (document.activeElement !== iconInput) leaveField(); }, 0);
    };
    window.addEventListener('pointerdown', down, true);
    window.addEventListener('pointerup', up, true);
    window.addEventListener('pointercancel', up, true);
    return () => {
      window.removeEventListener('pointerdown', down, true);
      window.removeEventListener('pointerup', up, true);
      window.removeEventListener('pointercancel', up, true);
      clearTimeout(leaveTimer);
    };
  });

  function openSuggestions() {
    suggestOpen = true;
    activeIndex = 0;
  }
  // A set icon's name goes to the parent through the live preview (at once if it is in memory, otherwise after
  // the pause, or when the dialog closes); a picture at once.
  function acceptSuggestion(s: Suggestion) {
    pickRow(s.row);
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

  function handleIconSelect(row: PictureRow) {
    deletedNotice = '';
    pickRow(row);
    showIconPicker = false;
  }

  // No icon beside the picture: no icon (neither the picture nor a typed name).
  function clearCustomIcon() {
    deletedNotice = '';
    onIconUrlChange(undefined);
    onIconChange(undefined);
    onEntryChange?.(undefined);
    onNoIcon?.();
    pickedRef = '';
    iconSearch = '';
  }

  // The picture this dialog uses (picked here, or the one it was opened with: by its pointer or its picture) was
  // deleted in the icon picker: said here, nothing is marked Chosen, and the default icon (or none) is used.
  let deletedNotice = $state('');
  function pictureDeleted(row: PictureRow) {
    onPictureDeleted?.(row);
    const ours = (!!pickedRef && row.entry.ref === pickedRef) || (!!row.entry.address && row.entry.address === iconUrl);
    if (!ours) return;
    pickedName = row.name;
    onIconUrlChange(undefined);
    onIconChange(undefined);
    onEntryChange?.(undefined);
    pickedRef = '';
    iconSearch = '';
    deletedNotice = `The icon "${pickedName}" was deleted from your icons, so this ${fallback ? `now gets ${fallback}` : emptyIsNoIcon ? 'has no icon now' : 'uses its default icon now'}. Choose another icon if you want one.`;
  }

  async function handleIconUpload(files: File[]) {
    const file = files[0];
    if (!file) return;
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
      // Named by the server (its one name rule): after the file (without its extension), else after the tile,
      // folder or tab.
      // The same picture already there is used, not stored again: the message names the one HOPS used.
      const a = await uploadPicture('icon', file, { tileName: ownerName });
      onIconUrlChange(a.entry.address);
      onIconChange('');
      onEntryChange?.(a.entry);
      pickedName = a.entry.name ?? '';
      pickedRef = a.entry.ref;
      iconSearch = '';
      deletedNotice = '';
      toast.success(addedText(a, `Uploaded "${pickedName}" to ${UPLOADS_PLACE}`));
    } catch (err) {
      uploadError = err instanceof Error ? err.message : "Couldn't upload the file";
    } finally {
      isUploadingIcon = false;
    }
  }
</script>


<Modal id="icon-edit" {title} titleIcon="mdi:image-edit-outline" {onClose} onBeforeClose={() => !isUploadingIcon} size="medium">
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
        <span class="custom-icon-label" data-testid="icon-edit-image-label">{iconUrlSummary(iconUrl, pickedName)}</span>
        <!-- THE No icon button (as TileIconField): the × means close only (CA3-11). -->
        <NoIconButton onclick={clearCustomIcon} disabled={isUploadingIcon} />
      </div>
      <small>Or type an icon's name, such as server</small>
    {/if}
    {#if deletedNotice}
      <p class="alert-warning deleted-notice" role="status" data-testid="icon-deleted-notice">{deletedNotice}</p>
    {/if}

    <div class="icon-input-wrapper">
      <div class="icon-input">
        <label for="icon-edit-input" class="sr-only">Icon name</label>
        <input
          bind:this={iconInput}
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
          oninput={() => { deletedNotice = ''; pickedRef = ''; if (iconUrl) onIconUrlChange(undefined); onEntryChange?.(undefined); openSuggestions(); }}
          onkeydown={handleIconKeydown}
          onblur={fieldBlurred}
          onclick={() => { if (sameNamed.length > 1 && !listShown) openSuggestions(); }}
          placeholder="server"
          aria-label="Icon name, such as server"
          disabled={isUploadingIcon}
        />
        {#if previewState === 'ready' && previewName && !iconUrl}
          <div class="icon-preview"
               class:has-bg={iconBgColor}
               style:background-color={iconBgColor}>
            <ColoredIcon icon={previewName} width="32" behind={colourBehind({ iconBgColor })} />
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
                <span class="suggestion-tags" title={s.source}><SourceTag text={s.source} /></span>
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
    <!-- THE upload line (tenet 12: the same words as the icon and background lists and pickers). -->
    <p class="hint upload-hint" data-testid="icon-upload-hint">{uploadsHint(PICTURE_WORDS.icon.list)}</p>
    <p class="hint upload-hint" data-testid="picture-rights-hint">{PICTURE_RIGHTS_HINT}</p>

    {#if uploadError}
      <small class="error-text" role="alert">{uploadError}</small>
    {/if}

    <small class="hint">Type a name for suggestions (↑/↓ to move, Tab or Enter to accept), click Browse to pick one of the icons that come with HOPS, or click Upload to add your own.</small>

    {#if background}
      <div class="icon-bg-section">
        <ColorPicker
          bind:this={bgPicker}
          label="Icon background"
          selectedColor={iconBgColor}
          onSelect={onIconBgColorChange}
        />
      </div>
    {/if}

  </div>
  {#snippet footer()}
    <!-- Both held while an upload runs (as is No icon, which the upload's end would undo), so the uploaded picture always reaches the field (never a Save that drops it),
         and Cancel never closes the dialog on an upload it doesn't stop. -->
    <ActionButton action="cancel" onclick={onClose} disabled={isUploadingIcon} />
    <ActionButton action="save" onclick={save} busy={isUploadingIcon} />
  {/snippet}
</Modal>

{#if showIconPicker}
  <IconPickerModal
    current={pickedRef || icon || ''}
    {ownerName}
    onSelect={handleIconSelect}
    onCancel={() => showIconPicker = false}
    onDeleted={pictureDeleted}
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


  /* At least the field's width, and wider (to the dialog's content width) when the names and badges need it, so a
     name like "Router Wireless Off" shows whole (Task 5.A8c, U6). */
  .suggestions {
    position: absolute;
    top: calc(100% + 0.25rem);
    left: 0;
    min-width: 100%;
    width: max-content;
    max-width: min(32rem, calc(100vw - 4rem));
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
    outline: 2px solid var(--text-primary); /* the accent is under 3:1 on this fill in some themes */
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

  /* The name always shows (Task 5.A8c, U6): it takes the room first and keeps at least about half the row; a long
     badge ("Built-in · Dashboard Icons") is cut with an ellipsis instead, its whole words on hover. */
  .suggestion-label {
    flex: 1 1 50%;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .suggestion-tags {
    display: inline-flex;
    gap: 0.25rem;
    flex: 0 1 auto;
    min-width: 0;
    max-width: 50%;
  }

  .suggestion-tags :global([data-source-tag]) {
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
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
