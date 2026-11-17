<script lang="ts">
  import { iconSrc } from '$lib/utils/packagedIcon';
  import Icon from '@iconify/svelte';
  import ColoredIcon from '../ColoredIcon.svelte';
  import BackgroundConfigModal from './BackgroundConfigModal.svelte';
  import IconEditModal from './IconEditModal.svelte';
  import { iconLibrary, ensureIconLibrary } from '$lib/icons/iconLibrary';
  import { iconUrlSummary } from '$lib/icons/iconManage';
  import Modal from '../shared/Modal.svelte';
  import ActionButton from '../shared/ActionButton.svelte';
  import type { Background } from '$lib/types';
  import { editMode } from '$lib/stores/editMode';
  import { backgroundSummary } from '../background/backgroundSummary';
  import { reducedMotion } from '$lib/stores/backgroundAnimation';
  import StatusCheckSetting from '../editor/StatusCheckSetting.svelte';
  import { gateSetting, type GateSetting, type StatusContext } from '$lib/editor/statusChecks';
  import ColourBlock from '../editor/ColourBlock.svelte';
  import NoIconButton from '../editor/NoIconButton.svelte';
  import { textColourOn, type TextColorMode } from '$lib/utils/colorContrast';

  // Close modal when edit mode is turned off
  $effect(() => {
    if (!$editMode) {
      onCancel();
    }
  });

  interface Props {
    tabName: string;
    tabIcon?: string;
    tabIconUrl?: string;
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
      name: string, icon?: string, iconUrl?: string, iconBgColor?: string, color?: string, opacity?: number,
      /** A background picked in this dialog: undefined = unchanged, null = removed. */
      background?: Background | null,
      /** Status-check gate: undefined = unchanged, false = Disabled, null = Enabled (key removed). */
      statusChecksEnabled?: boolean | null,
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
    tabStatusChecks?: unknown;
    /** The dashboard, so the status-check row can say when a gate above stops this one. */
    statusContext?: StatusContext;
  }

  let { tabName, tabIcon, tabIconUrl, tabIconBgColor, tabColor, tabOpacity, tabTextColor, tabTextOpacity, tabIconOpacity, tabBackground, onSave, onCancel, onDelete, onDuplicate, onMoveCopy, tabStatusChecks, statusContext }: Props = $props();
  // Form state initialized from props (intentionally captures initial values)
  // svelte-ignore state_referenced_locally
  let name = $state(tabName);
  // svelte-ignore state_referenced_locally
  let icon = $state(tabIcon || '');
  // svelte-ignore state_referenced_locally
  let iconUrl = $state(tabIconUrl || '');
  // The summary names an image icon from the icon library ("Uploaded icon: <name>").
  $effect(() => {
    if (iconUrl) void ensureIconLibrary();
  });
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
  const initialStatus = gateSetting(tabStatusChecks);
  let statusSetting = $state<GateSetting>(initialStatus);
  let showBackgroundConfig = $state(false);

  // A picked background is staged here and saved with the dialog (one undo step);
  // Cancel discards it.
  let stagedBackground = $state<{ value: Background | undefined } | null>(null);
  const shownBackground = $derived(stagedBackground ? stagedBackground.value : tabBackground);
  let showIconEditor = $state(false);

  /** Everything the dialog can change, as one string (compared with the form as opened). */
  function formSnapshot(): string {
    return JSON.stringify([name, icon, iconUrl, iconBgColor, color, opacity, textOpacity, iconOpacity, textColor, stagedBackground, statusSetting]);
  }
  // svelte-ignore state_referenced_locally
  const baseline = formSnapshot();
  /** Unsaved changes: Duplicate copies the tab as it is in the draft, so it waits and says why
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

  function handleSave() {
    if (!name.trim()) return;
    const bg = stagedBackground ? (stagedBackground.value ?? null) : undefined;
    // Only a changed choice is written (an untouched invalid value stays as stored).
    const sc =
      statusSetting !== initialStatus && statusSetting !== 'invalid'
        ? statusSetting === 'disabled' ? false : null
        : undefined;
    onSave(name.trim(), icon || undefined, iconUrl || undefined, iconBgColor, color, opacity, bg, sc, textColor === 'auto' ? undefined : textColor, textOpacity, iconOpacity);
  }

  function handleBackgroundSave(background: Background | undefined) {
    stagedBackground = { value: background };
    showBackgroundConfig = false;
  }

  // Icon picking lives in IconEditModal; No icon (beside it, as in the tile dialog) removes it.
  function chooseNoIcon() {
    icon = '';
    iconUrl = '';
  }
</script>

<Modal
  id="tab-edit"
  title={tabName ? 'Edit tab' : 'New tab'}
  titleIcon="mdi:tab"
  onClose={onCancel}
  onBeforeClose={handleBeforeClose}
  maxWidth="520px"
>
  <form id="tab-edit-form" onsubmit={(e) => { e.preventDefault(); handleSave(); }}>
    <div class="form-group">
      <label for="name">Name *</label>
      <input
        id="name"
        type="text"
        bind:value={name}
        required
        placeholder="e.g., Home, Work, Media"
      />
    </div>

    <!-- Icon: small preview + button to open the icon sub-modal. -->
    <div class="form-group">
      <span class="label">Icon</span>
      <div class="icon-row">
      <button type="button" class="icon-summary" onclick={() => showIconEditor = true}>
        <!-- A tab with no icon shows none: the preview is empty then (never a stand-in icon). -->
        <span class="icon-preview-tile"
              class:has-bg={iconBgColor && (icon || iconUrl)}
              class:no-icon={!icon && !iconUrl}
              style:background-color={icon || iconUrl ? iconBgColor : undefined}>
          {#if iconUrl}
            <img src={iconSrc(iconUrl)} alt="" />
          {:else if icon}
            <ColoredIcon {icon} width="28" />
          {/if}
        </span>
        <span class="icon-summary-text">
          {#if iconUrl}
            {iconUrlSummary(iconUrl, $iconLibrary)}
          {:else if icon}
            <code>{icon}</code>
          {:else}
            No icon
          {/if}
        </span>
        <span class="edit-cta">
          <Icon icon="mdi:pencil" width="16" />
          {icon || iconUrl ? 'Edit icon' : 'Choose an icon'}
        </span>
      </button>
      {#if icon || iconUrl}
        <NoIconButton onclick={chooseNoIcon} />
      {/if}
      </div>
    </div>

    <ColourBlock idPrefix="tab" {color} onColor={(c) => (color = c)}
      {opacity} onOpacity={(o) => (opacity = o)}
      bind:textColor contrast={textOn.contrastWarning ? textOn.contrast : null}
      noColourNote={textOn.themed ? 'Text colour applies when the tab has a colour.' : null}
      {textOpacity} onTextOpacity={(o) => (textOpacity = o)}
      {iconOpacity} onIconOpacity={(o) => (iconOpacity = o)}
      showIconOpacity={!!icon || !!iconUrl}>
      {#if textOn.invalid}
        <p class="colour-problem" role="status" data-colour-unreadable>Its colour ({color}) can't be read, so the tab shows the theme colour. Choose a colour above.</p>
      {/if}
    </ColourBlock>


    <StatusCheckSetting level="tab" bind:value={statusSetting} context={statusContext} />

    <!-- The same Background section and Background… button as the folder dialog. -->
    <section class="dialog-section" aria-labelledby="tab-background-heading">
      <h3 id="tab-background-heading" class="part-title">Background</h3>
      <div class="background-row">
        <button type="button" class="btn-secondary background-btn" onclick={() => showBackgroundConfig = true}>
          <Icon icon="mdi:image-multiple" width="18" /> Background…
        </button>
        <small class="background-status">
          {backgroundSummary(shownBackground, 'Using the dashboard background')}{stagedBackground ? ` — applies when you ${tabName ? 'save' : 'create'} this tab` : ''}
        </small>
      </div>
    </section>

    {#if onMoveCopy && tabName}
      <!-- The same section and button as the tile and folder dialogs. -->
      <section class="dialog-section" aria-labelledby="tab-move-heading">
        <h3 id="tab-move-heading" class="part-title">Move or copy</h3>
        <button type="button" class="btn-secondary move-btn" onclick={onMoveCopy}>
          <Icon icon="mdi:folder-move" width="18" /> Move or copy to…
        </button>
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

{#if showIconEditor}
  <IconEditModal
    ownerName={name}
    {icon}
    {iconUrl}
    {iconBgColor}
    onIconChange={(v) => icon = v ?? ''}
    onIconUrlChange={(v) => iconUrl = v ?? ''}
    onIconBgColorChange={(v) => iconBgColor = v}
    onClose={() => showIconEditor = false}
  />
{/if}

<style>
  /* Modal body already pads; no extra padding here. */
  form {
    padding: 0;
  }

  /* Icon summary row — clickable button that opens the icon sub-modal. */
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
    border-color: var(--accent);
    background: var(--bg-tertiary);
  }

  .icon-preview-tile {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 2.25rem;
    height: 2.25rem;
    border-radius: 0.4rem;
    color: var(--accent-text);
    flex-shrink: 0;
  }

  .icon-preview-tile.has-bg {
    padding: 0.25rem;
  }

  .icon-preview-tile.no-icon {
    border: 1px dashed var(--border);
  }

  /* The icon summary and No icon side by side, as in the tile dialog. */
  .icon-row {
    display: flex;
    gap: 0.5rem;
    align-items: stretch;
  }

  .icon-row .icon-summary {
    flex: 1 1 auto;
    min-width: 0;
  }

  .label {
    font-weight: 500;
    font-size: 0.875rem;
    color: var(--text-primary);
  }

  .icon-preview-tile img {
    width: 100%;
    height: 100%;
    object-fit: contain;
  }

  .icon-summary-text {
    flex: 1;
    color: var(--text-secondary);
    font-size: 0.875rem;
  }

  .icon-summary-text code {
    font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
    font-size: 0.85em;
    color: var(--text-primary);
  }

  .edit-cta {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    color: var(--accent-text);
    font-size: 0.875rem;
    font-weight: 500;
  }

  .colour-problem {
    margin: 0.5rem 0 0;
    font-size: 0.875rem;
    color: var(--color-error-text);
  }

  .move-btn {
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

  label {
    font-weight: 500;
    font-size: 0.875rem;
    color: var(--text-primary);
  }

  input[type="text"] {
    padding: 0.75rem;
    border: 1px solid var(--border);
    border-radius: 0.375rem;
    background: var(--bg-secondary);
    color: var(--text-primary);
    font-size: 1rem;
  }

  input[type="text"]:focus {
    outline: none;
    border-color: var(--accent);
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
    font-size: 0.875rem;
    color: var(--text-secondary);
  }

  .actions-right {
    display: flex;
    gap: 0.75rem;
  }

  button {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.625rem 1.25rem;
    border: none;
    border-radius: 0.375rem;
    font-weight: 500;
    cursor: pointer;
    transition: all 0.2s;
  }

  /* .btn-primary, .btn-secondary, .btn-danger styles are defined globally in app.css */

  .background-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 1rem;
  }
  .background-btn {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
  }
  .background-status {
    font-size: 0.875rem;
    color: var(--text-secondary);
  }

  /* Old inline-icon CSS removed — IconEditModal owns the picker UI now. */
</style>
