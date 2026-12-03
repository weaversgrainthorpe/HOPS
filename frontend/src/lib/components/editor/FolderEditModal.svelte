<script lang="ts" module>
  import type { FolderEdit } from '$lib/editor/editorActions';
  import type { FolderMinimisedIcon, TextColorMode } from '$lib/generated/lists';
  import type { FolderItem } from '$lib/types/layout';
  import type { Background } from '$lib/types';
  import type { PictureEntry } from '$lib/generated/wire';
  /**
   * What the dialog saves (editorActions.FolderEdit): the folder's own fields and its part's settings (never id,
   * kind, placement or its items). `background` is present only when one was picked: a Background, or null =
   * removed.
   */
  export type FolderFields = FolderEdit;
</script>

<script lang="ts">
  import Button from '$lib/components/shared/Button.svelte';
  import Icon from '@iconify/svelte';
  import TileIconField from '../admin/TileIconField.svelte';
  import { hasIcon } from '$lib/icons/iconPointer';
  import BackgroundConfigModal from '../admin/BackgroundConfigModal.svelte';
  import { editedAnimatedFolderBackgrounds, addPictureEntry } from '$lib/stores/editSession';
  import { reducedMotion } from '$lib/stores/backgroundAnimation';
  import { backgroundSummary } from '../background/backgroundSummary';
  import { folderColourFromBackground, isLegacyFolderColour } from '../background/legacyFolderColour';
  import Modal from '../shared/Modal.svelte';
  import ActionButton from '../shared/ActionButton.svelte';
  import StatusCheckSetting from './StatusCheckSetting.svelte';
  import { type GateSetting, type StatusContext } from '$lib/editor/statusChecks';
  import { FOLDER_SHAPES, TAB_POSITIONS, hasTab, isFolderShape, sizeOf } from '$lib/layout/geometry';
  import { deriveFolderColours } from '$lib/layout/folderColours';
  import { NO_OWN_ICON_NOTE } from '$lib/layout/folderIcon';
  import LookPreview from './LookPreview.svelte';
  import ColourBlock from './ColourBlock.svelte';
  import SizeSlider from '$lib/components/shared/SizeSlider.svelte';
  import type { FolderShape, ItemSize, TabPosition } from '$lib/types/layout';
  import { itemSizingOf, type ItemSizing } from '$lib/layout/inPlace';
  import { editTitle } from '$lib/utils/editTitle';

  interface Props {
    folder: FolderItem;
    /** True for a folder that does not exist yet (Create instead of Save, no Delete/Duplicate). */
    isNew?: boolean;
    onSave: (fields: FolderFields) => void;
    onCancel: () => void;
    onDelete?: () => void;
    onDuplicate?: () => void;
    onMoveCopy?: () => void;
    /** The levels above the folder, so the status-check row can say when a gate above stops this one. */
    statusContext?: StatusContext;
    /** Why this contents size can't be used here (no room for its smallest open box), or null. */
    checkContentSize?: (size: ItemSize) => string | null;
    /** Why this look can't be used here (an unknown one, or no room for its box to grow), or null. */
    checkShape?: (shape: string, tabPosition: TabPosition) => string | null;
    /**
     * The dashboard the folder is on: its "Animated folder backgrounds" decides what the background
     * picker offers.
     */
    dashboardId?: string;
    /** Opens the one Dashboard dialog at its Settings (the picker's folder-animations note). */
    onOpenDashboardSettings?: () => void;
    /**
     * Fit to contents (Task 34): resizes the open folder on the tab to the smallest size that shows all its
     * items, at once in the draft (one undo step). `fitOff`: why it can't change it now, or null.
     */
    onFit?: () => void;
    fitOff?: string | null;
  }
  let {
    folder, isNew = false, onSave, onCancel, onDelete, onDuplicate, onMoveCopy, statusContext, checkContentSize, checkShape,
    dashboardId, onOpenDashboardSettings, onFit, fitOff = null
  }: Props = $props();
  let showBackgroundConfig = $state(false);
  // The dashboard's effective setting, as the folder surface reads it (unknown = off: a still first
  // image, which is what the picker then says). Live: changing it in Edit dashboard › Settings (into
  // the draft) updates the picker at once.
  // svelte-ignore state_referenced_locally
  const folderAnimations = editedAnimatedFolderBackgrounds(dashboardId ?? '');
  // A picked background is staged here and saved with the dialog (one undo step);
  // Cancel discards it.
  let stagedBackground = $state<{ value: Background | undefined; entries?: PictureEntry[] } | null>(null);
  /** The entry of the icon picked for it: added to the draft's icons on Save (never at the pick). */
  let iconEntry = $state<PictureEntry | undefined>(undefined);
  const shownBackground = $derived(stagedBackground ? stagedBackground.value : folder.folder.background);
  // A colour background stored before folders took their colour from this dialog. It keeps
  // rendering and is shown here with a one-click "Use as folder colour" — never dropped silently.
  const legacyColour = $derived(isLegacyFolderColour(shownBackground));
  const legacyColourUse = $derived(legacyColour ? folderColourFromBackground(shownBackground, 'here') : null);
  /** What "Use as folder colour" did (shown until Save or Cancel). */
  let colourNote = $state('');

  // Form state starts from the folder (intentionally captures the initial values).
  // svelte-ignore state_referenced_locally
  let name = $state(folder.name ?? '');
  // The title names the folder as the dialog opened (Task 124).
  const heading = $derived(editTitle('folder', folder.name, isNew));
  // Optional; a blank one is removed (missing = none).
  // svelte-ignore state_referenced_locally
  let description = $state(typeof folder.description === 'string' ? folder.description : '');
  // svelte-ignore state_referenced_locally
  // Its icon pointer, held as the server sent it (iconPointer.ts).
  let icon = $state<string | undefined>(folder.icon);
  // svelte-ignore state_referenced_locally
  let iconBgColor = $state<string | undefined>(folder.iconBgColor);
  // svelte-ignore state_referenced_locally
  let color = $state<string | undefined>(folder.color);
  // svelte-ignore state_referenced_locally
  let opacity = $state<number | undefined>(folder.opacity);
  // svelte-ignore state_referenced_locally
  let textOpacity = $state<number | undefined>(folder.textOpacity);
  // svelte-ignore state_referenced_locally
  let iconOpacity = $state<number | undefined>(folder.iconOpacity);
  // svelte-ignore state_referenced_locally
  let textColor = $state<TextColorMode>(folder.textColor ?? 'auto');
  // svelte-ignore state_referenced_locally
  let open = $state(folder.folder.open);
  // svelte-ignore state_referenced_locally
  let showTitle = $state(folder.folder.showTitle !== false);
  // What a closed folder shows: its items' icons 2 × 2 (the default, key absent) or 3 × 3, or a folder icon
  // (its own icon, or a plain folder icon when none is set).
  // svelte-ignore state_referenced_locally
  let minimisedIcon = $state<FolderMinimisedIcon>(
    folder.folder.minimisedIcon === 'own' || folder.folder.minimisedIcon === 'contents9' ? folder.folder.minimisedIcon : 'contents'
  );
  const CLOSED_SHOWS: { value: FolderMinimisedIcon; label: string }[] = [
    { value: 'own', label: 'A folder icon' },
    { value: 'contents', label: "Icons of what's inside, 2 × 2" },
    { value: 'contents9', label: "Icons of what's inside, 3 × 3" }
  ];
  // How its items are sized when open: each at its own size, or all at the contents size (missing = one).
  // svelte-ignore state_referenced_locally
  let itemSizing = $state<ItemSizing>(itemSizingOf(folder));
  // The one size every item inside shows at when they are all the same size. Staged here; saved with
  // the dialog as one undo step.
  // svelte-ignore state_referenced_locally
  let contentSize = $state<ItemSize>(sizeOf(folder.folder.contentSize));
  // svelte-ignore state_referenced_locally
  let size = $state<ItemSize>(sizeOf(folder.size));
  // svelte-ignore state_referenced_locally
  // An unknown stored look (e.g. the retired folder-tab) is kept, shown as unknown and refused on Save
  // with the reason (editFolder) — never silently swapped for another look.
  let shape = $state<string>(folder.folder.shape ?? 'rounded');
  // svelte-ignore state_referenced_locally
  let tabPosition = $state<TabPosition>(folder.folder.tabPosition === 'centre' || folder.folder.tabPosition === 'right' ? folder.folder.tabPosition : 'left');
  const TAB_POSITION_LABELS: Record<TabPosition, string> = { left: 'Left', centre: 'Centre', right: 'Right' };
  /**
   * The theme's folder fill where this dialog is drawn (the live --bg-secondary, so it follows the
   * light or dark theme), for a folder with no colour of its own; null when it can't be read (then
   * nothing is measured or warned about).
   */
  let themeSurface = $state<string | null>(null);
  $effect(() => {
    if (nameEl) themeSurface = getComputedStyle(nameEl).getPropertyValue('--bg-secondary').trim() || null;
  });
  /** The look's colours as drawn: an explicit text colour that fails is warned about here. */
  const colours = $derived(deriveFolderColours(color, textColor, themeSurface));
  /** An outlined folder is see-through: no opacity, and no fill to measure its text against. */
  const outlined = $derived(shape === 'folder-outline');
  /** A look refused here (shown under the picker; Save is refused while it stands). */
  const shapeError = $derived(checkShape ? checkShape(shape, tabPosition) : null);
  const SHAPE_LABELS: Record<FolderShape, string> = {
    rounded: 'Rounded', 'simple-tab': 'Simple tab', 'folder-flat': 'Folder (flat)', 'folder-paper': 'Folder with paper',
    'folder-outline': 'Folder (outlined)', 'folder-cartoon': 'Folder (cartoon)', 'folder-open': 'Folder (open flap)'
  };
  // svelte-ignore state_referenced_locally
  const initialStatus: GateSetting = folder.folder.stopsStatusChecks === true ? 'disabled' : 'enabled';
  let statusSetting = $state<GateSetting>(initialStatus);
  let showIconEditor = $state(false);
  let problem = $state('');
  /** A contents size refused here (shown in the dialog; Save is refused while it stands). */
  const contentSizeError = $derived(checkContentSize ? checkContentSize(contentSize) : null);
  let nameEl = $state<HTMLInputElement | null>(null);
  /**
   * Fit works on the folder as saved in the draft: a staged change to how its items are sized would be
   * left out, so it waits until that change is saved (said, never a fit to the old sizes).
   */
  const fitBlocked = $derived(
    itemSizing !== itemSizingOf(folder) || contentSize !== sizeOf(folder.folder.contentSize)
      ? 'Save your change to the size of what\'s inside first, then fit it.'
      : fitOff
  );

  /** Everything the dialog can change, as one string (compared with the form as opened). */
  function formSnapshot(): string {
    return JSON.stringify([
      name, description, icon, iconBgColor, color, opacity, textOpacity, iconOpacity, textColor, open, showTitle, minimisedIcon,
      itemSizing, contentSize, size, shape, tabPosition, stagedBackground, statusSetting
    ]);
  }
  // svelte-ignore state_referenced_locally
  const baseline = formSnapshot();
  /** Unsaved changes: Duplicate copies the SAVED folder, so it waits and says why. */
  const dirty = $derived(formSnapshot() !== baseline);

  // A merge creates "New folder" and opens this dialog with the name selected for editing.
  $effect(() => {
    if (nameEl) {
      nameEl.focus();
      nameEl.select();
    }
  });

  function handleBeforeClose(): boolean {
    if (showBackgroundConfig) {
      showBackgroundConfig = false;
      return false;
    }
    if (showIconEditor) {
      showIconEditor = false;
      return false;
    }
    return true;
  }

  /** "Use as folder colour": the colour background becomes the folder colour, and is removed (staged). */
  function useAsFolderColour() {
    const r = folderColourFromBackground(shownBackground, 'here');
    showBackgroundConfig = false;
    if (!r.ok) {
      colourNote = r.problem;
      return;
    }
    color = r.color;
    if (r.opacity !== undefined) opacity = r.opacity;
    stagedBackground = { value: undefined };
    // Never the colour's code or name (owner ruling, Task 74 fix round 1): the swatch under Colour shows it.
    colourNote = `Folder colour set from its colour background${r.opacity !== undefined ? `, at ${Math.round(r.opacity * 100)}% opacity` : ''}, which is removed — applies when you ${isNew ? 'create' : 'save'} this folder.`;
  }

  function handleSave() {
    if (!name.trim()) {
      problem = 'A folder needs a name.';
      return;
    }
    problem = '';
    if (contentSizeError) return; // shown under Contents size
    if (shapeError) return; // shown under the look picker
    // The pictures picked for its background go into the draft now, with the background (never at the pick).
    for (const e of stagedBackground?.entries ?? []) addPictureEntry('backgrounds', e);
    // The icon picked for it likewise (never at the pick).
    if (iconEntry && iconEntry.ref === icon) addPictureEntry('icons', iconEntry);
    onSave({
      name: name.trim(),
      description: description.trim() || undefined,
      icon: icon || undefined,
      iconBgColor,
      color,
      opacity,
      textOpacity,
      iconOpacity,
      // Auto is the default: stored absent (decision 5).
      textColor: textColor === 'auto' ? undefined : textColor,
      size,
      // Its folder part: every value at its default is written absent (decision 5): 2 × 2, "All the same size",
      // Rounded, Left and Medium contents. An unset key is cleared by editFolder.
      folder: {
        open,
        showTitle,
        minimisedIcon: minimisedIcon === 'contents' ? undefined : minimisedIcon,
        itemSizing: itemSizing === 'own' ? 'own' : undefined,
        shape: shape === 'rounded' ? undefined : (shape as FolderShape),
        tabPosition: tabPosition === 'left' ? undefined : tabPosition,
        contentSize: contentSize === 'medium' ? undefined : contentSize
      },
      ...(stagedBackground ? { background: stagedBackground.value ?? null } : {}),
      // Only a changed choice is written.
      ...(statusSetting !== initialStatus ? { stopsStatusChecks: statusSetting === 'disabled' } : {})
    });
  }
</script>

<Modal
  id="folder-edit"
  title={heading.title}
  titleName={heading.titleName}
  titleIcon="mdi:folder-edit-outline"
  onClose={onCancel}
  onBeforeClose={handleBeforeClose}
  size="medium"
>
  <form id="folder-edit-form" onsubmit={(e) => { e.preventDefault(); handleSave(); }}>
    <div class="form-group">
      <label for="folder-name">Name *</label>
      <input id="folder-name" type="text" bind:value={name} bind:this={nameEl} placeholder="e.g. Media, Tools" />
      {#if problem}<p class="problem" role="alert">{problem}</p>{/if}
    </div>

    <div class="form-group">
      <label for="folder-description">Description</label>
      <input id="folder-description" type="text" bind:value={description} placeholder="Optional" />
    </div>

    <div class="form-group">
      <span class="label">Icon</span>
      <!-- THE icon field (the tile dialog's): Edit icon opens the one icon editor; No icon beside it. -->
      <div class="icon-field">
        <TileIconField holdsPointer bind:pointer={icon} bind:entry={iconEntry} pointerFor="this folder" bind:iconBgColor bind:open={showIconEditor} emptyIsNoIcon ownerName={name} />
      </div>
      <div class="choice-row" role="radiogroup" aria-labelledby="folder-min-icon-legend">
        <span id="folder-min-icon-legend" class="label">When minimised, show</span>
        {#each CLOSED_SHOWS as c (c.value)}
          <label class="choice">
            <input type="radio" name="folder-minimised-icon" value={c.value} bind:group={minimisedIcon} />
            {c.label}
          </label>
        {/each}
      </div>
      {#if minimisedIcon === 'own' && !hasIcon(icon)}
        <p class="hint" role="status" data-own-icon-hint>{NO_OWN_ICON_NOTE}</p>
      {/if}
    </div>

    <!-- The look sits right under the icon, before the colour and the background. -->
    <section class="dialog-section" aria-labelledby="folder-look-heading">
      <h3 id="folder-look-heading" class="part-title">Look</h3>
      {#if !isFolderShape(shape)}
        <p class="problem" role="status">This folder's look isn't one this HOPS knows, so it shows as Rounded. Pick a look below.</p>
      {/if}
      <!-- Live previews of every look in this folder's colour and tab position, each on a light card.
           The previews are decoration; each radio is named by its label. -->
      <div class="shape-picker" role="radiogroup" aria-labelledby="folder-look-heading">
        {#each FOLDER_SHAPES as s (s)}
          <label class="shape-choice" class:chosen={shape === s}>
            <input type="radio" name="folder-shape" value={s} bind:group={shape} />
            <LookPreview shape={s} {tabPosition} {color} {textColor} />
            <span class="shape-label">{SHAPE_LABELS[s]}</span>
          </label>
        {/each}
      </div>
      {#if shapeError}<p class="problem" role="alert">{shapeError}</p>{/if}

      {#if hasTab(shape)}
        <fieldset class="form-group tab-position">
          <legend id="folder-tab-legend">Tab position</legend>
          <div class="choice-row" role="radiogroup" aria-labelledby="folder-tab-legend">
            {#each TAB_POSITIONS as p (p)}
              <label class="choice">
                <input type="radio" name="folder-tab-position" value={p} bind:group={tabPosition} />
                {TAB_POSITION_LABELS[p]}
              </label>
            {/each}
          </div>
        </fieldset>
      {/if}
    </section>

    <!-- An outline has no fill to measure against, so no contrast is shown for it; Auto is the theme's text.
         Light and Dark apply with or without a colour; with none, Auto is the theme's text. -->
    <ColourBlock idPrefix="folder" {color} onColor={(c) => { color = c; colourNote = ''; }}
      {opacity} onOpacity={(o) => (opacity = o)}
      noBackgroundOpacity={outlined ? 'An outlined folder is see-through, so its colour draws the outline only and it has no background opacity.' : null}
      bind:textColor contrast={!outlined && colours.contrastWarning ? colours.contrast : null}
      {textOpacity} onTextOpacity={(o) => (textOpacity = o)}
      {iconOpacity} onIconOpacity={(o) => (iconOpacity = o)}
      showIconOpacity={hasIcon(icon) || minimisedIcon === 'own'} />

    <section class="dialog-section" aria-labelledby="folder-display-heading">
      <h3 id="folder-display-heading" class="part-title">Display</h3>
      <fieldset class="form-group">
        <legend>Starts</legend>
        <div class="choice-row">
          <label class="choice">
            <input type="radio" name="folder-starts" value={true} bind:group={open} /> Open
          </label>
          <label class="choice">
            <input type="radio" name="folder-starts" value={false} bind:group={open} /> Minimised
          </label>
        </div>
        <small>How the folder looks to anyone who hasn't opened or minimised it themselves.</small>
      </fieldset>

      <div class="form-group">
        <SizeSlider id="folder-size" label="Size when minimised" value={size} onchange={(v) => (size = v)}
          hint="The size of the folder's square when it's minimised, like a tile's size." />
      </div>

      <fieldset class="form-group">
        <legend id="folder-item-sizing-legend">When open, its tiles are</legend>
        <div class="choice-row" role="radiogroup" aria-labelledby="folder-item-sizing-legend">
          <label class="choice">
            <input type="radio" name="folder-item-sizing" value="own" bind:group={itemSizing} /> Each at its own size
          </label>
          <label class="choice">
            <input type="radio" name="folder-item-sizing" value="one" bind:group={itemSizing} /> All the same size
          </label>
        </div>
        <div class="one-size" class:off={itemSizing === 'own'}>
          <SizeSlider id="folder-content-size" label="Contents size" value={contentSize} onchange={(v) => (contentSize = v)}
            disabled={itemSizing === 'own'} invalid={!!contentSizeError}
            hint={itemSizing === 'own' ? 'Used when everything inside is the same size.' : 'Every tile and folder inside is shown at this size.'} />
          {#if contentSizeError}<p class="problem" role="alert">{contentSizeError}</p>{/if}
        </div>
      </fieldset>

      <!-- A tick box with its On / Off word (rulebook 23). -->
      <div class="check">
        <span id="folder-title-bar">Title bar</span>
        <label class="on-off"><input type="checkbox" bind:checked={showTitle} aria-labelledby="folder-title-bar" /> {showTitle ? 'On' : 'Off'}</label>
      </div>

      {#if onFit && !isNew}
        <div class="form-group fit-row">
          <Button variant="secondary" class="fit-btn" data-fit-contents disabled={!!fitBlocked} aria-describedby="folder-fit-hint" onclick={onFit}>
            <Icon icon="mdi:arrow-collapse-all" width="18" /> Fit to contents
          </Button>
          <small id="folder-fit-hint">
            {fitBlocked ?? 'Makes the open folder on the tab the smallest size that shows everything in it, straight away. Undo (Ctrl+Z) puts it back.'}
          </small>
        </div>
      {/if}
    </section>

    <!-- Each part its own section, so the status-check text never sits against the Background button. -->
    <section class="dialog-section status-section">
      <StatusCheckSetting level="folder" bind:value={statusSetting} context={statusContext} />
    </section>

    <section class="dialog-section" aria-labelledby="folder-background-heading">
      <h3 id="folder-background-heading" class="part-title">Background</h3>
      {#if legacyColour}
        <div class="legacy-colour" data-legacy-colour>
          <span class="legacy-swatch" style:background-color={legacyColourUse?.ok ? legacyColourUse.color : undefined} aria-hidden="true"></span>
          <p class="legacy-text">
            Colour background (set the folder colour instead)
          </p>
          {#if legacyColourUse?.ok}
            <Button variant="secondary" onclick={useAsFolderColour}>Use as folder colour</Button>
          {:else if legacyColourUse}
            <p class="legacy-text">{legacyColourUse.problem}</p>
          {/if}
        </div>
      {/if}
      <div class="background-row">
        <Button variant="secondary" class="background-btn" onclick={() => (showBackgroundConfig = true)}>
          <Icon icon="mdi:image-multiple" width="18" /> Background…
        </Button>
        {#if !legacyColour}
          <small class="background-status">
            {backgroundSummary(shownBackground, "No background of its own — shows what's behind")}{stagedBackground ? ` — applies when you ${isNew ? 'create' : 'save'} this folder` : ''}
          </small>
        {/if}
      </div>
      {#if colourNote}<p class="hint colour-note" role="status">{colourNote}</p>{/if}
    </section>

    {#if onMoveCopy && !isNew}
      <section class="dialog-section" aria-labelledby="folder-move-heading">
        <h3 id="folder-move-heading" class="part-title">Move or copy</h3>
        <Button variant="secondary" class="move-btn" onclick={onMoveCopy}>
          <Icon icon="mdi:folder-move" width="18" /> Move or copy to…
        </Button>
      </section>
    {/if}
  </form>

  {#snippet footer()}
    <div class="modal-actions">
      <div class="actions-left">
        {#if !isNew && onDelete}
          <ActionButton action="delete" onclick={onDelete} />
        {/if}
        {#if !isNew && onDuplicate}
          <ActionButton action="duplicate" onclick={onDuplicate} disabled={dirty}
            aria-describedby={dirty ? 'folder-dup-hint' : undefined} />
        {/if}
      </div>
      {#if !isNew && onDuplicate && dirty}
        <p class="dup-hint" id="folder-dup-hint" role="status">Save your changes before duplicating.</p>
      {/if}
      <div class="actions-right">
        <ActionButton action="cancel" onclick={onCancel} />
        <ActionButton action={isNew ? 'create' : 'save'} type="submit" form="folder-edit-form" />
      </div>
    </div>
  {/snippet}
</Modal>

{#if showBackgroundConfig}
  <BackgroundConfigModal
    background={shownBackground}
    level="folder"
    runtime={{ folderAnimationsOn: $folderAnimations, reducedMotion: $reducedMotion }}
    {onOpenDashboardSettings}
    onUseAsFolderColour={useAsFolderColour}
    onSave={(bg, entries) => {
      stagedBackground = { value: bg, entries };
      showBackgroundConfig = false;
    }}
    onCancel={() => (showBackgroundConfig = false)}
  />
{/if}


<style>
  .form-group {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    margin: 0 0 1.25rem;
    border: none;
    padding: 0;
    min-width: 0;
  }
  /* The one-size slider belongs to "All the same size": it sits under the choice and waits while
     "Each at its own size" is chosen. */
  .one-size {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    margin-top: 0.25rem;
  }
  .one-size.off :global([data-range-field] label) {
    color: var(--text-secondary);
  }
  /* Text in this dialog reaches 4.5:1 on every preset, light and dark (theme tokens; the plain error and accent colours don't). */
  .problem {
    margin: 0;
    color: var(--color-error-text);
    font-size: var(--font-small);
  }
  .hint {
    margin: 0.25rem 0 0;
  }
  /* Room between the icon field (TileIconField) and "When minimised, show". */
  .icon-field {
    margin-bottom: 0.75rem;
  }
  .choice-row {
    display: flex;
    flex-wrap: wrap;
    gap: 1rem;
  }
  .choice,
  .check {
    display: inline-flex;
    align-items: center;
    gap: 0.75rem;
    font-weight: 400;
  }
  .check .on-off {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
  }
  .check {
    margin-bottom: 0.25rem;
  }
  .shape-picker {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(96px, 1fr));
    gap: 0.5rem;
  }
  .shape-choice {
    position: relative;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.35rem;
    padding: 0.5rem 0.25rem;
    border: 2px solid var(--border);
    border-radius: 0.5rem;
    cursor: pointer;
    font-weight: 400;
    font-size: var(--font-tiny);
    text-align: center;
  }
  .shape-choice.chosen {
    border-color: var(--accent);
    background: color-mix(in srgb, var(--accent-solid) 12%, transparent);
  }
  .shape-choice:focus-within {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  /* The radio is the real control (keyboard, screen readers); the preview shows the choice. */
  .shape-choice input {
    position: absolute;
    opacity: 0;
    width: 1px;
    height: 1px;
    margin: 0;
  }
  /* Each part of the dialog is its own section, with a heading and room around it. */
  .dialog-section {
    margin: 1.5rem 0 0;
    padding-top: 1.25rem;
    border-top: 1px solid var(--border);
  }
  .part-title,
  .status-section :global(.status-checks legend) {
    margin: 0 0 0.85rem;
    font-size: 1rem;
    font-weight: 600;
    color: var(--text-primary);
  }
  .shape-picker {
    margin-bottom: 0.25rem;
  }
  .tab-position {
    margin: 1rem 0 0;
  }
  .background-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 1rem;
  }
  :global(.background-btn) {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
  }
  .background-status {
    font-size: var(--font-small);
  }
  .legacy-colour {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 0.75rem;
    margin-bottom: 0.85rem;
  }
  .legacy-swatch {
    width: 1.5rem;
    height: 1.5rem;
    border-radius: 0.25rem;
    border: 1px solid var(--text-secondary);
    flex-shrink: 0;
  }
  .legacy-text {
    margin: 0;
    flex: 1 1 14rem;
    font-size: var(--font-small);
    color: var(--text-secondary);
  }
  /* The look is app.css .hint (CA3-12); this only spaces it. */
  .colour-note {
    margin: 0.75rem 0 0;
  }
  .fit-row {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.35rem;
    margin-top: 0.85rem;
  }
  :global(.move-btn),
  :global(.fit-btn) {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
  }
  .modal-actions {
    display: flex;
    gap: 0.75rem;
    justify-content: space-between;
    align-items: center;
    width: 100%;
  }
  .actions-left,
  .actions-right {
    display: flex;
    gap: 0.75rem;
  }
  /* Duplicate copies the saved folder, so with unsaved changes it waits and says why (a line of its
     own, under the buttons). */
  .modal-actions {
    flex-wrap: wrap;
  }
  .dup-hint {
    order: 1;
    flex-basis: 100%;
    margin: 0;
    font-size: var(--font-small);
    color: var(--text-secondary);
  }
  /* Placeholders readable (>= 4.5:1 on every preset); the browser default grey is 3.2–4.2:1. */
  input::placeholder {
    color: var(--text-secondary);
    opacity: 1;
  }
</style>
