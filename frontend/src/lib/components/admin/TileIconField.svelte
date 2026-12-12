<script lang="ts">
  /**
   * THE icon field: a preview with the icon's name, which opens the one icon editor (IconEditModal:
   * the icon library, an Iconify name, an upload, From address, the icon background), and No icon
   * beside it (in a Discovery result's Edit…, Use the page's own icon too, with the same shortcut look).
   * Every place that sets an icon draws it, so an icon is chosen the same way everywhere: the tile dialog,
   * Add to HOPS, the folder and tab dialogs, detectors and the categories of every kind (ruled by a grep
   * guard, oneIconWay.test.ts). No icon is always a choice.
   */
  import { iconSrc, chosenIconOnError } from '$lib/utils/packagedIcon';
  import { themeBackdrop } from '$lib/stores/themeBackdrop';
  import { iconBackdrop } from '$lib/icons/iconVariant';
  import Icon from '@iconify/svelte';
  import ColoredIcon from '../ColoredIcon.svelte';
  import IconEditModal from './IconEditModal.svelte';
  import NoIconButton from '../editor/NoIconButton.svelte';
  import IconShortcutButton from '../editor/IconShortcutButton.svelte';
  import { iconUrlSummary, DISCOVERED_PLACE } from '$lib/icons/iconManage';
  import { isOutsidePicture } from '$lib/utils/hopsPicture';
  import { iconSetIncluded } from '$lib/icons/iconSets';
  import { config } from '$lib/stores/config';
  import { NO_ICON, PAGE_ICON, drawnIcon, entryLists, iconEntriesGetter, type PageIconChoice } from '$lib/icons/iconPointer';
  import type { PictureEntry, PictureRow } from '$lib/generated/wire';

  interface Props {
    icon?: string;
    iconUrl?: string;
    iconBgColor?: string;
    /** The tile is drawn as text only (no icon). */
    noIcon?: boolean;
    /**
     * Nothing chosen means no icon (a note, a folder, a tab, a detector…): never "text only" or a
     * default icon, and No icon shows only when it has one.
     */
    emptyIsNoIcon?: boolean;
    /** The icon editor offers an icon background colour (off where the thing stores none). */
    background?: boolean;
    /** The field can't be changed now (the reason is said beside it). */
    disabled?: boolean;
    /** The tile's name: an upload's name when its file name gives none. */
    ownerName?: string;
    /** The icon picker is open (the dialog's Escape closes it first). */
    open?: boolean;
    /** The icon editor's title, saying what the icon is for (`Icon for icon category "Pets"`); "Edit icon" when not given. */
    editorTitle?: string;
    /**
     * A dashboard's tile, folder or tab (or a pictures table's category): the field holds its ONE icon pointer
     * (`pointer`, iconPointer.ts), not `icon`/`iconUrl`/`noIcon`. A pick from the icon list is kept by its row's
     * pointer, a set icon typed by its name; the icon one already has is kept as it is.
     */
    holdsPointer?: boolean;
    pointer?: string;
    /**
     * Out (pointer fields): the picked row's entry, as the server sent it, so the field draws it and its dialog adds
     * it to the draft's icons list as it is (a dashboard's) on Save. Undefined when the pick has none (a set icon).
     */
    entry?: PictureEntry;
    /** What the icon is for, in the refusal ("this tile"). */
    pointerFor?: string;
    /**
     * Pointer fields: the page's own icon an address lookup offers (a data:image address), shown while the pointer
     * is empty. It is not a pointer: the dialog saves it as one of your icons when the tile is saved.
     */
    found?: string;
    /**
     * Pointer fields of a Discovery result's Edit… only: the site's own page icon can be chosen, held as the pointer
     * "page" (PAGE_ICON). Drawn from HOPS's held copy, or its words say why no picture shows. Absent: the site has none.
     */
    page?: PageIconChoice;
    /**
     * Pointer fields of a Discovery result's Edit… only: what an icon cleared by hand in Edit icon stands for, HOPS's
     * own icon for the row (rowHopsPointer), so the field draws and names what Add gives. "": the tile's default icon.
     */
    emptyPointer?: string;
  }

  let {
    icon = $bindable(),
    iconUrl = $bindable(),
    iconBgColor = $bindable(),
    noIcon = $bindable(),
    emptyIsNoIcon = false,
    background = true,
    disabled = false,
    ownerName = '',
    open = $bindable(false),
    editorTitle,
    holdsPointer = false,
    pointer = $bindable(),
    entry = $bindable(),
    pointerFor = 'this',
    found,
    page,
    emptyPointer = ''
  }: Props = $props();

  // A dashboard's pointer, drawn (a built-in by its key, one of yours from the dashboard's entries), and as the
  // fields the picker shows. One this HOPS can't draw shows as nothing chosen, and is kept until another is picked.
  const ownIconEntries = iconEntriesGetter();
  /** A Discovery result's page icon is the one chosen (pointer "page"): drawn from `page`, never as a name. */
  const pageChosen = $derived(holdsPointer && !!page && pointer === PAGE_ICON);
  /** The held page icon didn't load (gone since the page was read): its words say so. */
  let pageNotLoaded = $state(false);
  const drawnPointer = $derived(pageChosen ? {} : holdsPointer ? drawnIcon(pointer, [entry ? [entry] : undefined, ...entryLists(ownIconEntries(), $config)]) : {});
  const curIcon = $derived(holdsPointer ? (drawnPointer.missing ? undefined : drawnPointer.name) : icon);
  /** The page's own icon is offered (pointer fields, nothing chosen): drawn as it will be used. */
  const foundShown = $derived(holdsPointer && !!found && !(pointer ?? '').trim());
  const curUrl = $derived(holdsPointer ? (pageChosen ? page?.address : foundShown ? found : drawnPointer.address) : iconUrl);
  const curNoIcon = $derived(holdsPointer ? pointer === NO_ICON && !emptyIsNoIcon : noIcon);
  /** A pointer HOPS can't draw any more (an app icon gone, a picture of yours whose file is lost): said, and kept. */
  const missing = $derived(holdsPointer && drawnPointer.missing === true);
  /** A Save the pointer can't hold (a backstop: the picker refuses such a pick at once), said in the picker. */
  let pickRefusal = $state('');

  // A pointer's picture is named from its entry ("Your icon: <name>"), as the server sent it.
  const pointerName = $derived.by(() => {
    if (!holdsPointer || !pointer) return '';
    for (const l of [entry ? [entry] : undefined, ...entryLists(ownIconEntries(), $config)]) {
      const e = l?.find((x) => x.ref === pointer);
      if (e) return e.name ?? '';
    }
    return '';
  });

  const textOnlyChosen = $derived(!emptyIsNoIcon && curNoIcon === true);
  const nothingChosen = $derived(textOnlyChosen || (emptyIsNoIcon && !curIcon && !curUrl && !drawnPointer.missing));
  // The icon dialog's draft (tenet 5: its Cancel throws away just its changes): copied when it opens, handed
  // to the field only on its Save.
  let draft = $state<{ icon?: string; iconUrl?: string; iconBgColor?: string; noIcon?: boolean; entry?: PictureEntry }>({});
  let wasOpen = false;
  // Before the dialog draws (effect.pre), so it opens with the field's values, whoever opened it.
  $effect.pre(() => {
    if (open && !wasOpen) {
      draft = { icon: curIcon, iconUrl: curUrl, iconBgColor, noIcon: curNoIcon, entry: undefined };
      pickRefusal = '';
    }
    wasOpen = open;
  });
  /**
   * The picture this field holds was deleted (in the icon picker): it never keeps pointing at it, whether the
   * icon dialog is then saved or cancelled. It is shown as missing, with what to do, until another icon (or No
   * icon) is chosen — never quietly swapped for the default.
   */
  let deletedPicture = $state('');
  function pictureDeleted(row: PictureRow) {
    const ref = row.entry.ref;
    if (draft.entry?.ref === ref) draft.entry = undefined;
    if (holdsPointer) {
      if (ref !== pointer) return;
      deletedPicture = pointerName || row.name || 'your icon';
      pointer = undefined;
      entry = undefined;
      return;
    }
    // A field that holds a picture by its address (a detector's): the same, by the deleted row's picture.
    if (!row.entry.address || row.entry.address !== iconUrl) return;
    deletedPicture = row.name || 'your icon';
    iconUrl = undefined;
  }
  $effect(() => {
    if (curIcon || curUrl || curNoIcon) deletedPicture = '';
  });

  function saveDraft() {
    iconBgColor = draft.iconBgColor;
    if (holdsPointer) {
      if (draft.noIcon) pointer = emptyIsNoIcon ? undefined : NO_ICON;
      // A pointer HOPS can't draw, and nothing picked: kept as it is (never dropped without a word).
      else if (missing && !draft.icon && !draft.iconUrl) { /* unchanged */ }
      // The page's own icon, and nothing else picked: kept (its picture may not be held, so there may be none drawn).
      else if (pageChosen && !draft.icon && (!draft.iconUrl || draft.iconUrl === curUrl)) { /* unchanged */ }
      // A row picked from the icon list: its pointer, and its entry as the server sent it. The dialog that holds
      // this field adds the entry to the draft's icons when IT is saved (never here: its Cancel leaves the draft).
      else if (draft.entry) {
        pointer = draft.entry.ref;
        entry = draft.entry;
      }
      // The picture it already has (one of yours too) is kept as it is.
      else if (draft.iconUrl && draft.iconUrl === curUrl) { /* unchanged */ }
      // A set icon typed by its name; none (cleared by hand) is what an empty icon is here.
      else if (!draft.iconUrl) pointer = draft.icon?.trim() || emptyPointer || undefined;
      // A picture with no row (never sent by the icon list): said, and nothing changes.
      else {
        pickRefusal = PICK_AGAIN;
        return;
      }
      open = false;
      return;
    }
    icon = draft.icon;
    iconUrl = draft.iconUrl;
    noIcon = draft.noIcon;
    open = false;
  }

  /** Said if a picture arrives without its row (the icon list always sends one): pick it again. */
  const PICK_AGAIN = "HOPS couldn't tell which icon that is. Click Browse and choose it again from the list.";

  // An icon at an outside address (put in the database by hand: HOPS copies them in or removes them
  // only when old data arrives, Task 195): it shows HOPS's plain icon, and a save refuses it, so the
  // field says so before the admin tries.
  const webIcon = $derived(!!curUrl && isOutsidePicture(curUrl));

  function choosePageIcon() {
    pointer = PAGE_ICON;
    entry = undefined;
    pageNotLoaded = false;
  }

  const noIconOffered = $derived(!textOnlyChosen && (!emptyIsNoIcon || !!curIcon || !!curUrl || !!drawnPointer.missing) && !disabled);
  /** A Discovery result's Edit… with another icon chosen: the site's own page icon can be chosen again. */
  const pageOffered = $derived(!!page && !pageChosen && !disabled);

  function chooseNoIcon() {
    if (holdsPointer) {
      pointer = emptyIsNoIcon ? undefined : NO_ICON;
      return;
    }
    icon = '';
    iconUrl = undefined;
    if (!emptyIsNoIcon) noIcon = true;
  }
</script>

<div class="icon-row" class:page-shortcut={pageOffered}>
  <button type="button" class="icon-summary" onclick={() => (open = true)} {disabled}>
    <span class="icon-preview-tile"
          class:has-bg={iconBgColor && !nothingChosen}
          class:no-icon={nothingChosen}
          style:background-color={nothingChosen ? undefined : iconBgColor}>
      {#if deletedPicture}
        <!-- The picture it held was deleted: the "unavailable" mark (as a background that can't be shown). -->
        <span class="missing" role="img" aria-label="Icon deleted"><Icon icon="mdi:image-off-outline" width="28" /></span>
      {:else if nothingChosen}
        <!-- nothing: no icon (a tile drawn as text only) -->
      {:else if pageChosen && curUrl}
        <img src={curUrl} alt="" data-testid="icon-summary-image" onerror={() => (pageNotLoaded = true)} />
      {:else if curUrl}
        <img use:chosenIconOnError={curUrl} src={iconSrc(curUrl, iconBackdrop({ iconBgColor }, $themeBackdrop))} alt="" data-testid="icon-summary-image" />
      {:else if curIcon}
        <ColoredIcon icon={curIcon} width="32" />
      {:else}
        <ColoredIcon icon="mdi:application-outline" width="32" />
      {/if}
    </span>
    <span class="icon-summary-text" data-testid="icon-summary-text">
      {#if deletedPicture}
        Icon deleted
      {:else if missing}
        Icon missing
      {:else if textOnlyChosen}
        No icon (name and description only)
      {:else if foundShown || pageChosen}
        The page's own icon
      {:else if curUrl}
        {iconUrlSummary(curUrl, pointerName)}
      {:else if curIcon}
        <code>{curIcon}</code>
      {:else if emptyIsNoIcon}
        No icon
      {:else}
        Default icon
      {/if}
    </span>
    <span class="edit-cta">
      <Icon icon="mdi:pencil" width="16" />
      {nothingChosen ? 'Choose an icon' : 'Edit icon'}
    </span>
  </button>
  {#if noIconOffered || pageOffered}
    <!-- The shortcuts, side by side: beside the summary, or together under it when the row has no room for them. -->
    <span class="icon-shortcuts">
      {#if noIconOffered}
        <NoIconButton onclick={chooseNoIcon} />
      {/if}
      {#if pageOffered}
        <!-- A Discovery result's Edit…: back to the site's own page icon after another was chosen. -->
        <IconShortcutButton icon="mdi:web" onclick={choosePageIcon}>Use the page's own icon</IconShortcutButton>
      {/if}
    </span>
  {/if}
</div>

{#if pageChosen && !deletedPicture && (!curUrl || pageNotLoaded)}
  <small class="found-note" data-testid="page-icon-note">{curUrl ? page?.notLoaded : page?.notShown}</small>
{/if}

{#if deletedPicture}
  <p class="alert-warning field-note" role="status" data-testid="icon-deleted-note">That icon ("{deletedPicture}") was deleted. Choose another, or No icon.</p>
{/if}

{#if missing && !deletedPicture}
  <!-- The plain icon shows on the dashboard, as it does here (the same note as a deleted picture's). -->
  <p class="alert-warning field-note" role="status" data-testid="icon-missing-note">HOPS doesn't have this icon any more, so its plain icon shows. Click Edit icon and pick another, or click No icon.</p>
{/if}

{#if webIcon && !deletedPicture && !textOnlyChosen}
  <p class="alert-warning field-note" role="status" data-testid="icon-outside-note">
    This icon is a picture at a web address on another site, so it shows HOPS's plain icon and can't be saved. Click Edit icon and pick another, or copy the picture in with From address there.
  </p>
{/if}

{#if foundShown && !deletedPicture}
  <small class="found-note" data-testid="found-icon-note">Added to {DISCOVERED_PLACE} when the tile is saved, and the tile uses it from there.</small>
{/if}

{#if curIcon && !curUrl && !deletedPicture && !textOnlyChosen && !iconSetIncluded(curIcon)}
  <!-- Never fetched (Task 166): it shows HOPS's plain icon until another is chosen. -->
  <p class="alert-warning field-note" role="status" data-testid="icon-set-not-included">"{curIcon}" is from an icon set HOPS doesn't include, so it shows HOPS's plain icon. Click Edit icon and pick another.</p>
{/if}

{#if open}
  <IconEditModal
    title={editorTitle}
    {ownerName}
    icon={draft.icon}
    iconUrl={draft.iconUrl}
    pointer={holdsPointer && !pageChosen ? pointer : undefined}
    iconBgColor={draft.iconBgColor}
    {background}
    onIconChange={(v) => { draft.icon = v ?? ''; if (v) { draft.noIcon = undefined; pickRefusal = ''; } }}
    onIconUrlChange={(v) => { draft.iconUrl = v; if (v) draft.noIcon = undefined; }}
    onEntryChange={(e) => (draft.entry = e)}
    refusal={pickRefusal}
    onIconBgColorChange={(v) => (draft.iconBgColor = v)}
    onSave={saveDraft}
    onPictureDeleted={pictureDeleted}
    onClose={() => (open = false)}
  />
{/if}

<style>
  .missing {
    display: inline-flex;
    color: var(--color-warning-text);
  }
  /* app.css .alert-warning draws it; this only spaces it (CA3-12: one look for one kind of note). */
  .field-note {
    margin: 0.35rem 0 0;
  }
  /* The global small hint look; this only places it under the field. */
  .found-note {
    display: block;
    margin-top: 0.35rem;
  }
  /* Compact "Edit icon" summary row — clickable button that opens the
     icon sub-modal. Shows a preview + the current icon name / "Custom
     uploaded" / "No icon". */
  .icon-row {
    display: flex;
    gap: 0.5rem;
    align-items: stretch;
  }
  .icon-row .icon-summary {
    flex: 1 1 auto;
    min-width: 0;
  }
  .icon-shortcuts {
    display: flex;
    flex: 0 0 auto;
    flex-wrap: wrap;
    gap: 0.5rem;
    align-items: stretch;
    max-width: 100%;
  }
  /* With Use the page's own icon too, the summary keeps room for its picture, name and "Edit icon" (16rem); the
     shortcuts go under it, together, when the row can't fit them beside it, so they never cover it. */
  .icon-row.page-shortcut {
    flex-wrap: wrap;
  }
  .icon-row.page-shortcut .icon-summary {
    flex: 1 1 0;
    min-width: min(100%, 16rem);
  }
  .icon-preview-tile.no-icon {
    border: 1px dashed var(--border);
  }
  .icon-summary {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    width: 100%;
    padding: 0.6rem 0.85rem;
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    background: var(--bg-secondary);
    color: var(--text-primary);
    cursor: pointer;
    text-align: left;
    transition: border-color 0.15s, background 0.15s;
  }

  .icon-summary:disabled {
    cursor: not-allowed;
    opacity: var(--disabled-opacity);
  }

  .icon-summary:hover:not(:disabled) {
    border-color: var(--accent);
    background: var(--bg-tertiary);
  }

  .icon-preview-tile {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 2.5rem;
    height: 2.5rem;
    border-radius: 0.4rem;
    color: var(--accent-text);
    flex-shrink: 0;
  }

  .icon-preview-tile.has-bg {
    padding: 0.25rem;
  }

  .icon-preview-tile img {
    width: 100%;
    height: 100%;
    object-fit: contain;
  }

  .icon-summary-text {
    flex: 1;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }

  .icon-summary-text code {
    font-family: var(--font-mono);
    color: var(--text-primary);
  }

  .edit-cta {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    color: var(--accent-text);
    font-size: var(--font-small);
    font-weight: 500;
  }
</style>
