<script lang="ts">
  import Button from '#lib/components/shared/Button.svelte';
  import Icon from '@iconify/svelte';
  import BackgroundConfigModal from './BackgroundConfigModal.svelte';
  import TileIconField from './TileIconField.svelte';
  import { hasIcon } from '#lib/icons/iconPointer.ts';
  import Modal from '../shared/Modal.svelte';
  import ActionButton from '../shared/ActionButton.svelte';
  import type { Background } from '#lib/types/index.ts';
  import type { PictureEntry } from '#lib/generated/wire.ts';
  import { addPictureEntry } from '#lib/stores/editSession.ts';
  import { editMode } from '#lib/stores/editMode.ts';
  import { backgroundSummary } from '../background/backgroundSummary';
  import { reducedMotion } from '#lib/stores/backgroundAnimation.ts';
  import StatusCheckSetting from '../editor/StatusCheckSetting.svelte';
  import { type GateSetting, type StatusContext } from '#lib/editor/statusChecks.ts';
  import ColourBlock from '../editor/ColourBlock.svelte';
  import { textColourOn, type TextColorMode } from '#lib/utils/colorContrast.ts';
  import { editTitle } from '#lib/utils/editTitle.ts';

  // Close modal when edit mode is turned off
  $effect(() => {
    if (!$editMode) {
      onCancel();
    }
  });

  interface Props {
    tabName: string;
    /** Its icon pointer, as held (iconPointer.ts). */
    tabIcon?: string;
    tabIconBgColor?: string;
    tabColor?: string;
    tabOpacity?: number;
    /** Auto (missing), Light or Dark: the one text rule, as tiles and folders. */
    tabTextColor?: string;
    /** 0–1 opacity of its name and of its icon (missing = 1), as a tile's. */
    tabTextOpacity?: number;
    tabIconOpacity?: number;
    tabBackground?: Background;
    onSave: (
      name: string, icon?: string, iconBgColor?: string, color?: string, opacity?: number,
      /** A background picked in this dialog: undefined = unchanged, null = removed. */
      background?: Background | null,
      /** Stops the status checks of every tile on the tab: undefined = unchanged. */
      stopsStatusChecks?: boolean,
      /** Undefined = Auto (the key removed). */
      textColor?: 'light' | 'dark',
      /** Undefined = the default, 1 (the key removed). */
      textOpacity?: number,
      iconOpacity?: number
    ) => void;
    onCancel: () => void;
    onDelete?: () => void;
    onDuplicate?: () => void;
    /** Move or copy this tab to another dashboard (the one Move or copy dialog: Task 18). */
    onMoveCopy?: () => void;
    /** The tab's stored status-check gate (missing = Enabled). */
    tabStopsStatusChecks?: boolean;
    /** The dashboard, so the status-check row can say when a gate above stops this one. */
    statusContext?: StatusContext;
  }

  let { tabName, tabIcon, tabIconBgColor, tabColor, tabOpacity, tabTextColor, tabTextOpacity, tabIconOpacity, tabBackground, onSave, onCancel, onDelete, onDuplicate, onMoveCopy, tabStopsStatusChecks = false, statusContext }: Props = $props();
  // Form state initialized from props (intentionally captures initial values)
  // svelte-ignore state_referenced_locally
  let name = $state(tabName);
  // The title names the tab as the dialog opened (Task 124); a new tab has no name yet.
  const heading = $derived(editTitle('tab', tabName, !tabName));
  // svelte-ignore state_referenced_locally
  let icon = $state<string | undefined>(tabIcon);
  // svelte-ignore state_referenced_locally
  let iconBgColor = $state<string | undefined>(tabIconBgColor);
  // svelte-ignore state_referenced_locally
  let color = $state(tabColor);
  // svelte-ignore state_referenced_locally
  let opacity = $state(tabOpacity);
  // svelte-ignore state_referenced_locally
  let textOpacity = $state<number | undefined>(tabTextOpacity);
  // svelte-ignore state_referenced_locally
  let iconOpacity = $state<number | undefined>(tabIconOpacity);
  // svelte-ignore state_referenced_locally
  let textColor = $state<TextColorMode>(tabTextColor === 'light' || tabTextColor === 'dark' ? tabTextColor : 'auto');
  const textOn = $derived(textColourOn(color, textColor));
  // svelte-ignore state_referenced_locally
  const initialStatus: GateSetting = tabStopsStatusChecks ? 'disabled' : 'enabled';
  let statusSetting = $state<GateSetting>(initialStatus);
  let showBackgroundConfig = $state(false);

  // A picked background is staged here and saved with the dialog (one undo step);
  // Cancel discards it.
  let stagedBackground = $state<{ value: Background | undefined; entries?: PictureEntry[] } | null>(null);
  /** The entry of the icon picked for it: added to the draft's icons on Save (never at the pick). */
  let iconEntry = $state<PictureEntry | undefined>(undefined);
  const shownBackground = $derived(stagedBackground ? stagedBackground.value : tabBackground);
  let showIconEditor = $state(false);

  /** Everything the dialog can change, as one string (compared with the form as opened). */
  function formSnapshot(): string {
    return JSON.stringify([name, icon, iconBgColor, color, opacity, textOpacity, iconOpacity, textColor, stagedBackground, statusSetting]);
  }
  // svelte-ignore state_referenced_locally
  const baseline = formSnapshot();
  /** Unsaved changes: Duplicate and Move or copy to… take the tab as it is in the draft, so they wait and say why
   *  (the same rule as the tile and folder dialogs). */
  const dirty = $derived(formSnapshot() !== baseline);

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

  /** The name left empty: said under it (Task 5.A8c, S5; the folder dialog's words), never a silent refusal. */
  let problem = $state('');
  let colours = $state<ColourBlock>();
  function handleSave() {
    problem = name.trim() ? '' : 'A tab needs a name.';
    if (problem) return;
    if (colours?.refusal()) return; // shown under the colour code
    const bg = stagedBackground ? (stagedBackground.value ?? null) : undefined;
    // Only a changed choice is written.
    const sc = statusSetting !== initialStatus ? statusSetting === 'disabled' : undefined;
    // The pictures picked for its background go into the draft now, with the background (never at the pick).
    for (const e of stagedBackground?.entries ?? []) addPictureEntry('backgrounds', e);
    // The icon picked for it likewise (never at the pick).
    if (iconEntry && iconEntry.ref === icon) addPictureEntry('icons', iconEntry);
    // A tab draws an icon only with one chosen, so with none it keeps no icon look (the server's dropIconLook, Task
    // 5.A3c): its icon background and icon opacity are not saved.
    const drawn = hasIcon(icon);
    onSave(name.trim(), icon || undefined, drawn ? iconBgColor : undefined, color, opacity, bg, sc, textColor === 'auto' ? undefined : textColor,
      textOpacity, drawn ? iconOpacity : undefined);
  }

  function handleBackgroundSave(background: Background | undefined, entries: PictureEntry[]) {
    stagedBackground = { value: background, entries };
    showBackgroundConfig = false;
  }

</script>

<Modal
  id="tab-edit"
  title={heading.title}
  titleName={heading.titleName}
  titleIcon="mdi:tab"
  onClose={onCancel}
  onBeforeClose={handleBeforeClose}
  size="medium"
>
  <form id="tab-edit-form" onsubmit={(e) => { e.preventDefault(); handleSave(); }} novalidate>
    <div class="form-group">
      <label for="name">Name *</label>
      <input
        id="name"
        type="text"
        bind:value={name}
        required
        placeholder="e.g., Home, Work, Media"
      />
      {#if problem}<p class="problem" role="alert">{problem}</p>{/if}
    </div>

    <!-- Icon: THE icon field (the tile dialog's): Edit icon opens the one icon editor; No icon beside it. -->
    <div class="form-group">
      <span class="label">Icon</span>
      <TileIconField bind:pointer={icon} bind:entry={iconEntry} pointerFor="this tab" bind:iconBgColor bind:open={showIconEditor} emptyIsNoIcon ownerName={name} />
    </div>

    <ColourBlock bind:this={colours} idPrefix="tab" {color} onColor={(c) => (color = c)}
      {opacity} onOpacity={(o) => (opacity = o)}
      bind:textColor contrast={textOn.contrastWarning ? textOn.contrast : null}
      noColourNote={textOn.themed ? 'Text colour applies when the tab has a colour.' : null}
      {textOpacity} onTextOpacity={(o) => (textOpacity = o)}
      {iconOpacity} onIconOpacity={(o) => (iconOpacity = o)}
      showIconOpacity={hasIcon(icon)}>
      {#if textOn.invalid}
        <p class="colour-problem" role="status" data-colour-unreadable>Its colour can't be read, so the theme colour shows. Pick a colour above.</p>
      {/if}
    </ColourBlock>


    <StatusCheckSetting level="tab" bind:value={statusSetting} context={statusContext} />

    <!-- The same Background section and Background… button as the folder dialog. -->
    <section class="dialog-section" aria-labelledby="tab-background-heading">
      <h3 id="tab-background-heading" class="part-title">Background</h3>
      <div class="background-row">
        <Button variant="secondary" class="background-btn" onclick={() => showBackgroundConfig = true}>
          <Icon icon="mdi:image-multiple" width="18" /> Background…
        </Button>
        <small class="background-status">
          {backgroundSummary(shownBackground, 'Using the dashboard background')}{stagedBackground ? ` — applies when you ${tabName ? 'save' : 'create'} this tab` : ''}
        </small>
      </div>
    </section>

    {#if onMoveCopy && tabName}
      <!-- The same section and button as the tile and folder dialogs. -->
      <section class="dialog-section" aria-labelledby="tab-move-heading">
        <h3 id="tab-move-heading" class="part-title">Move or copy</h3>
        <Button variant="secondary" class="move-btn" onclick={onMoveCopy} disabled={dirty}
          aria-describedby={dirty ? 'tab-move-hint' : undefined}>
          <Icon icon="mdi:folder-move" width="18" /> Move or copy to…
        </Button>
        {#if dirty}<p class="hint move-hint" id="tab-move-hint" role="status">Save your changes before moving or copying.</p>{/if}
      </section>
    {/if}

  </form>

  {#snippet footer()}
    <div class="modal-actions">
      <div class="actions-left">
        {#if tabName && onDelete}
          <ActionButton action="delete" onclick={onDelete} />
        {/if}
        {#if tabName && onDuplicate}
          <ActionButton action="duplicate" onclick={onDuplicate} disabled={dirty}
            aria-describedby={dirty ? 'tab-dup-hint' : undefined} />
        {/if}
      </div>
      {#if tabName && onDuplicate && dirty}
        <p class="dup-hint" id="tab-dup-hint" role="status">Save your changes before duplicating.</p>
      {/if}
      <div class="actions-right">
        <ActionButton action="cancel" onclick={onCancel} />
        <ActionButton action={tabName ? 'save' : 'create'} type="submit" form="tab-edit-form" />
      </div>
    </div>
  {/snippet}
</Modal>

{#if showBackgroundConfig}
  <BackgroundConfigModal
    background={shownBackground}
    level="tab"
    runtime={{ reducedMotion: $reducedMotion }}
    onSave={handleBackgroundSave}
    onCancel={() => showBackgroundConfig = false}
  />
{/if}


<style>
  /* Modal body already pads; no extra padding here. */
  form {
    padding: 0;
  }

  /* As the folder dialog's (FolderEditModal .problem): 4.5:1 on every preset. */
  .problem {
    margin: 0;
    color: var(--color-error-text);
    font-size: var(--font-small);
  }
  .colour-problem {
    margin: 0.5rem 0 0;
    font-size: var(--font-small);
    color: var(--color-error-text);
  }

  /* Why Move or copy to… waits: under its button (the look is app.css .hint). */
  .move-hint {
    margin: 0.35rem 0 0;
  }
  :global(.move-btn) {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
  }
  .dialog-section {
    margin: 1.5rem 0;
    padding-top: 1.25rem;
    border-top: 1px solid var(--border);
  }

  .part-title {
    margin: 0 0 0.85rem;
    font-size: 1rem;
    font-weight: 600;
    color: var(--text-primary);
  }

  .form-group {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    margin-bottom: 1.5rem;
  }

  .modal-actions {
    display: flex;
    gap: 0.75rem;
    justify-content: space-between;
    align-items: center;
    width: 100%;
  }

  .actions-left {
    display: flex;
    gap: 0.75rem;
  }
  /* Duplicate copies the tab as it is in the draft, so with unsaved changes it waits and says why
     (a line of its own, under the buttons). */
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

  .actions-right {
    display: flex;
    gap: 0.75rem;
  }


  /* .btn-primary, .btn-secondary, .btn-danger styles are defined globally in app.css */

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
    color: var(--text-secondary);
  }
</style>
