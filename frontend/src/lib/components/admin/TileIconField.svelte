<script lang="ts">
  /**
   * THE icon field: a preview with the icon's name, which opens the one icon editor (IconEditModal:
   * the icon library, an Iconify name, an upload, From address, the icon background), and No icon
   * beside it (in a Discovery result's Edit…, Use the page's own icon too, with the same shortcut look).
   * Every place that sets an icon draws it, so an icon is chosen the same way everywhere: the tile dialog,
   * Add to HOPS, the folder and tab dialogs, detectors and the categories of every kind (ruled by a grep
   * guard, oneIconWay.test.ts). No icon is always a choice.
   */
  import { iconSrc, chosenIconOnError } from '#lib/utils/packagedIcon.ts';
  import { themeBackdrop } from '#lib/stores/themeBackdrop.ts';
  import { colourBehind, iconBackdrop } from '#lib/icons/iconVariant.ts';
  import Icon from '@iconify/svelte';
  import ColoredIcon from '../ColoredIcon.svelte';
  import IconEditModal from './IconEditModal.svelte';
  import NoIconButton from '../editor/NoIconButton.svelte';
  import IconShortcutButton from '../editor/IconShortcutButton.svelte';
  import { iconUrlSummary, DISCOVERED_PLACE } from '#lib/icons/iconManage.ts';
  import { iconSetIncluded } from '#lib/icons/iconSets.ts';
  import { config } from '#lib/stores/config.ts';
  import { NO_ICON, PAGE_ICON, drawnIcon, entryLists, iconEntriesGetter, type PageIconChoice } from '#lib/icons/iconPointer.ts';
  import type { PictureEntry, PictureRow } from '#lib/generated/wire.ts';

  interface Props {
    iconBgColor?: string;
    /**
     * Nothing chosen means no icon (a note, a folder, a tab, a detector…): never "text only" or a
     * default icon, and No icon shows only when it has one.
     */
    emptyIsNoIcon?: boolean;
    /** The icon editor offers an icon background colour (off where the thing stores none). */
    background?: boolean;
    /** The tile's name: an upload's name when its file name gives none. */
    ownerName?: string;
    /** The icon picker is open (the dialog's Escape closes it first). */
    open?: boolean;
    /** The icon editor's title, saying what the icon is for (`Icon for icon category "Pets"`); "Edit icon" when not given. */
    editorTitle?: string;
    /**
     * The field holds the thing's ONE icon pointer (iconPointer.ts). A pick from the icon list is kept by its row's
     * pointer, a set icon typed by its name; the icon one already has is kept as it is.
     */
    pointer?: string;
    /**
     * Out: the picked row's entry, as the server sent it, so the field draws it and its dialog adds
     * it to the draft's icons list as it is (a dashboard's) on Save. Undefined when the pick has none (a set icon).
     */
    entry?: PictureEntry;
    /** What the icon is for ("this tile", "this detector"): named in the found and the deleted icon's notes. */
    pointerFor?: string;
    /**
     * The page's own icon an address lookup offers (a data:image address), shown while the pointer
     * is empty. It is not a pointer: the dialog saves it as one of your icons when the thing it is for (`pointerFor`) is saved.
     * Out: '' once No icon is chosen where an empty pointer is no icon (a detector), which turns the offer down.
     */
    found?: string;
    /**
     * A Discovery result's Edit… only: the site's own page icon can be chosen, held as the pointer
     * "page" (PAGE_ICON). Drawn from HOPS's held copy, or its words say why no picture shows. Absent: the site has none.
     */
    page?: PageIconChoice;
    /**
     * A Discovery result's Edit… only: what an icon cleared by hand in Edit icon stands for, HOPS's
     * own icon for the row (rowHopsPointer), so the field draws and names what Add gives. "": the tile's default icon.
     */
    emptyPointer?: string;
  }

  let {
    iconBgColor = $bindable(),
    emptyIsNoIcon = false,
    background = true,
    ownerName = '',
    open = $bindable(false),
    editorTitle,
    pointer = $bindable(),
    entry = $bindable(),
    pointerFor = 'this',
    found = $bindable(),
    page,
    emptyPointer = ''
  }: Props = $props();

  /** "the tile", "the detector": as the found icon's note names it. */
  const owner = $derived(pointerFor.replace(/^this /, 'the '));

  /** The icon HOPS found for a Discovery result can be one of yours (its detector's): deleted here, it is gone too. */
  let foundIconDeleted = $state(false);
  /** The pointer an empty icon stands for now: `emptyPointer`, or once that is deleted the page's own icon, if it has one. */
  const emptyNow = $derived(!foundIconDeleted ? emptyPointer : page ? PAGE_ICON : '');
  /**
   * The icon that takes the place of a deleted (or cleared) one, in the notes' words: a Discovery result's own icon
   * from HOPS, or the page's own. "": none, so the default icon shows, or no icon.
   */
  const fallback = $derived(emptyNow && emptyNow !== PAGE_ICON ? 'the icon HOPS found for it' : emptyNow || found ? "the page's own icon" : '');

  // A dashboard's pointer, drawn (a built-in by its key, one of yours from the dashboard's entries), and as the
  // fields the picker shows. One this HOPS can't draw shows as nothing chosen, and is kept until another is picked.
  const ownIconEntries = iconEntriesGetter();
  /** A Discovery result's page icon is the one chosen (pointer "page"): drawn from `page`, never as a name. */
  const pageChosen = $derived(!!page && pointer === PAGE_ICON);
  /** The held page icon didn't load (gone since the page was read): its words say so. */
  let pageNotLoaded = $state(false);
  const drawnPointer = $derived(pageChosen ? {} : drawnIcon(pointer, [entry ? [entry] : undefined, ...entryLists(ownIconEntries(), $config)]));
  const curIcon = $derived(drawnPointer.missing ? undefined : drawnPointer.name);
  /** The page's own icon is offered (nothing chosen): drawn as it will be used. */
  const foundShown = $derived(!!found && !(pointer ?? '').trim());
  const curUrl = $derived(pageChosen ? page?.address : foundShown ? found : drawnPointer.address);
  const curNoIcon = $derived(pointer === NO_ICON && !emptyIsNoIcon);
  /** A pointer HOPS can't draw any more (an app icon gone, a picture of yours whose file is lost): said, and kept. */
  const missing = $derived(drawnPointer.missing === true);

  // A pointer's picture is named from its entry ("Your icon: <name>"), as the server sent it.
  const pointerName = $derived.by(() => {
    if (!pointer) return '';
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
  /** The icon the draft opened with: Save with none changed leaves the field's alone (a lookup may have found another meanwhile). */
  let opened: { icon?: string; iconUrl?: string; noIcon?: boolean } = {};
  let wasOpen = false;
  // Before the dialog draws (effect.pre), so it opens with the field's values, whoever opened it.
  $effect.pre(() => {
    if (open && !wasOpen) {
      draft = { icon: curIcon, iconUrl: curUrl, iconBgColor, noIcon: curNoIcon, entry: undefined };
      opened = { icon: curIcon, iconUrl: curUrl, noIcon: curNoIcon };
    }
    wasOpen = open;
  });
  /**
   * The picture this field holds was deleted (in the icon picker): it never keeps pointing at it, whether the
   * icon dialog is then saved or cancelled. It is shown as missing (or, where another icon takes its place, that one
   * is drawn), with what to do, until an icon (or No icon) is chosen: never quietly swapped.
   */
  let deletedPicture = $state('');
  const deletedToNothing = $derived(!!deletedPicture && !fallback);
  function pictureDeleted(row: PictureRow) {
    const ref = row.entry.ref;
    if (draft.entry?.ref === ref) draft.entry = undefined;
    if (ref === emptyPointer) foundIconDeleted = true;
    if (ref !== pointer) return;
    deletedPicture = pointerName || row.name || 'your icon';
    pointer = emptyNow || undefined;
    entry = undefined;
  }
  // Another icon was given to the field from outside, such as by a lookup. (A choice made here clears it itself: it may
  // be the very icon that took the deleted one's place.)
  $effect(() => {
    if ((pointer ?? '').trim() && pointer !== emptyNow) deletedPicture = '';
  });

  function saveDraft() {
    iconBgColor = draft.iconBgColor;
    open = false;
    // No icon changed here: the field's is kept as it is now (one HOPS can't draw too, never dropped without a word).
    if (!draft.entry && !draft.noIcon === !opened.noIcon && (draft.icon || '') === (opened.icon || '') && draft.iconUrl === opened.iconUrl) return;
    if (draft.noIcon) chooseNoIcon();
    // A row picked from the icon list: its pointer, and its entry as the server sent it. The dialog that holds
    // this field adds the entry to the draft's icons when IT is saved (never here: its Cancel leaves the draft).
    else if (draft.entry) {
      pointer = draft.entry.ref;
      entry = draft.entry;
      deletedPicture = '';
    }
    // A set icon typed by its name; none (cleared by hand) is what an empty icon is here.
    else {
      if (draft.icon?.trim()) deletedPicture = '';
      pointer = draft.icon?.trim() || emptyNow || undefined;
    }
  }

  function choosePageIcon() {
    pointer = PAGE_ICON;
    entry = undefined;
    deletedPicture = '';
    pageNotLoaded = false;
  }

  const noIconOffered = $derived(!textOnlyChosen && (!emptyIsNoIcon || !!curIcon || !!curUrl || !!drawnPointer.missing));
  /** A Discovery result's Edit… with another icon chosen: the site's own page icon can be chosen again. */
  const pageOffered = $derived(!!page && !pageChosen);

  function chooseNoIcon() {
    deletedPicture = '';
    pointer = emptyIsNoIcon ? undefined : NO_ICON;
    if (emptyIsNoIcon && found) found = '';
  }
</script>

<div class="icon-row" class:page-shortcut={pageOffered}>
  <button type="button" class="icon-summary" onclick={() => (open = true)}>
    <span class="icon-preview-tile"
          class:has-bg={iconBgColor && !nothingChosen}
          class:no-icon={nothingChosen}
          style:background-color={nothingChosen ? undefined : iconBgColor}>
      {#if deletedToNothing}
        <!-- The picture it held was deleted: the "unavailable" mark (as a background that can't be shown). -->
        <span class="missing" role="img" aria-label="Icon deleted"><Icon icon="mdi:image-off-outline" width="28" /></span>
      {:else if nothingChosen}
        <!-- nothing: no icon (a tile drawn as text only) -->
      {:else if pageChosen && curUrl}
        <img src={curUrl} alt="" data-testid="icon-summary-image" onerror={() => (pageNotLoaded = true)} />
      {:else if curUrl}
        <img use:chosenIconOnError={curUrl} src={iconSrc(curUrl, iconBackdrop({ iconBgColor }, $themeBackdrop))} alt="" data-testid="icon-summary-image" />
      {:else if curIcon}
        <ColoredIcon icon={curIcon} width="32" behind={colourBehind({ iconBgColor })} />
      {:else}
        <ColoredIcon icon="mdi:application-outline" width="32" />
      {/if}
    </span>
    <span class="icon-summary-text" data-testid="icon-summary-text">
      {#if deletedToNothing}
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

{#if pageChosen && (!curUrl || pageNotLoaded)}
  <small class="found-note" data-testid="page-icon-note">{curUrl ? page?.notLoaded : page?.notShown}</small>
{/if}

{#if deletedPicture}
  <p class="alert-warning field-note" role="status" data-testid="icon-deleted-note">That icon ("{deletedPicture}") was deleted, so {fallback
      ? `${pointerFor} gets ${fallback}. To change that, click Edit icon and pick another, or click No icon.`
      : emptyIsNoIcon
      ? `${pointerFor} has no icon now. To give it one, click Choose an icon.`
      : `${pointerFor} shows its default icon. Click Edit icon and pick another, or click No icon.`}</p>
{/if}

{#if missing && !deletedPicture}
  <!-- The plain icon shows on the dashboard, as it does here (the same note as a deleted picture's). -->
  <p class="alert-warning field-note" role="status" data-testid="icon-missing-note">HOPS doesn't have this icon any more, so its plain icon shows. Click Edit icon and pick another, or click No icon.</p>
{/if}

{#if foundShown}
  <small class="found-note" data-testid="found-icon-note">Added to {DISCOVERED_PLACE} when {owner} is saved, and {owner} uses it from there.</small>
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
    pointer={!pageChosen ? pointer : undefined}
    iconBgColor={draft.iconBgColor}
    {background}
    {emptyIsNoIcon}
    {fallback}
    onIconChange={(v) => { draft.icon = v ?? ''; if (v) draft.noIcon = undefined; }}
    onIconUrlChange={(v) => { draft.iconUrl = v; if (v) draft.noIcon = undefined; }}
    onEntryChange={(e) => (draft.entry = e)}
    onNoIcon={() => (draft.noIcon = true)}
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

  .icon-summary:hover {
    border-color: var(--accent-solid);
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
