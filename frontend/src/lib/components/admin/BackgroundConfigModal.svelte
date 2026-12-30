<script lang="ts">
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  /**
   * The tab and folder background picker, nested over their edit dialogs: the
   * BackgroundSection form in its own dialog with Save / Cancel. (The dashboard's background is
   * the dashboard dialog's Background section.)
   */
  import type { Background } from '#lib/types/index.ts';
  import type { PictureEntry } from '#lib/generated/wire.ts';
  import Icon from '@iconify/svelte';
  import Modal from '#lib/components/shared/Modal.svelte';
  import BackgroundSection, { LEVEL_TEXT } from './BackgroundSection.svelte';
  import type { BackgroundContext } from '#lib/components/background/backgroundCapabilities.ts';

  interface Props {
    background?: Background;
    /** Saved: the background, and the entries of the pictures picked here (the host adds them to the draft when it applies it). */
    onSave: (background: Background | undefined, entries: PictureEntry[]) => void;
    onCancel: () => void;
    /** Which level this picker edits; what it offers comes from backgroundCapabilities. */
    level: 'dashboard' | 'tab' | 'folder';
    /** The capability table's runtime conditions, from the host. */
    runtime: BackgroundContext;
    /** Opens the dashboard's settings (the folder-animations note's link). */
    onOpenDashboardSettings?: () => void;
    /** Which place it is, under the title ("Home › Media"), where the dialog is opened from a list. */
    placeName?: string;
    /** The host's refusal of a Save (Settings › Backgrounds saves straight to the dashboard). */
    hostError?: string;
    /** The host is saving: Save shows it is busy. */
    busy?: boolean;
    /** The gallery's "Manage your backgrounds…" link (off on Settings › Backgrounds itself). */
    manageLink?: boolean;
  }

  let {
    background, onSave, onCancel, level, runtime, onOpenDashboardSettings, placeName, hostError = '',
    busy = false, manageLink = true
  }: Props = $props();

  let section = $state<BackgroundSection>();
  /** A change its picture list started is on its way (an upload, From address, a delete). */
  let working = $state(false);
  /** Pictures are uploading for it: Save waits, so it is never saved without them (as Edit icon's). */
  let uploadsPending = $state(false);
  /** A refused Save, shown by the buttons (no silent failures). */
  let saveError = $state('');

  function handleSave() {
    if (!section || busy || working || uploadsPending) return;
    const r = section.build();
    if (!r.ok) {
      saveError = r.problem;
      return;
    }
    saveError = '';
    onSave(r.value, r.entries);
  }

  // Ctrl+Enter anywhere in the picker (header, body or footer) saves. Escape, the backdrop and the
  // close button are the shared Modal's: Escape closes only this picker when it is nested.
  function onDialogKey(e: KeyboardEvent) {
    if (e.key !== 'Enter' || !(e.ctrlKey || e.metaKey) || e.defaultPrevented || e.isComposing) return;
    e.preventDefault();
    handleSave();
  }
</script>

<!-- Above the tab or folder dialog that opens it; below confirm dialogs (critical). It can't be closed while the host
     saves or its picture list changes something: closing wouldn't stop it (as Edit dashboard). -->
<Modal id="background-config" onClose={onCancel} onBeforeClose={() => !busy && !working} onKeydown={onDialogKey} size="xlarge" zIndex="var(--z-modal-overlay)">
  {#snippet header()}
    <h2 id="background-config-title" class="title"><Icon icon="mdi:image-outline" width="28" />{LEVEL_TEXT[level].title}</h2>
    {#if placeName}<p class="place-name" data-place-name>{placeName}</p>{/if}
  {/snippet}

  <BackgroundSection bind:this={section} {background} {level} {runtime} {onOpenDashboardSettings} {manageLink} bind:working bind:uploadsPending />

  {#snippet footer()}
    {#if saveError || hostError}
      <p class="field-error save-error" role="alert">{saveError || hostError}</p>
    {/if}
    <ActionButton action="cancel" onclick={onCancel} disabled={busy || working} />
    <ActionButton action="save" onclick={handleSave} busy={busy || uploadsPending} disabled={working} />
  {/snippet}
</Modal>

<style>
  .title {
    margin: 0;
    font-size: 1.5rem;
    font-weight: 600;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    color: var(--text-primary);
  }

  .place-name {
    margin: 0.25rem 0 0;
    color: var(--text-secondary);
    overflow-wrap: anywhere;
  }

  .save-error {
    margin: 0 auto 0 0;
    align-self: center;
  }
</style>
