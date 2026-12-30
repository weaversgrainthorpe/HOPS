<script lang="ts">
  /**
   * THE confirm question (UI rulebook 32): `confirm()` / `confirmChoice()` open it. A normal dialog, the
   * shared Modal at the small size: the title icon (a problem for a step that destroys something, a warning
   * for a warning, a question otherwise), the question as the title, the × at the top right, and Cancel then
   * the action in the footer. Enter never picks a danger button.
   */
  import { confirmModalState, closeConfirmModal, type ConfirmOptions, type ConfirmChoice } from '#lib/stores/confirmModal.ts';
  import Modal from './shared/Modal.svelte';
  import Button from './shared/Button.svelte';
  import { ACTIONS, actionFor } from './shared/actions';

  /** A button that names one of the shared actions (Save, Discard, Delete…) shows that action's icon. */
  const iconFor = (label: string) => { const a = actionFor(label); return a ? ACTIONS[a].icon : undefined; };

  interface ConfirmState {
    isOpen: boolean;
    options: ConfirmOptions | null;
    resolve: ((value: ConfirmChoice) => void) | null;
  }

  let state = $state<ConfirmState>({ isOpen: false, options: null, resolve: null });

  $effect(() => {
    const unsubscribe = confirmModalState.subscribe(value => {
      state = value;
    });
    return unsubscribe;
  });

  const cancel = () => closeConfirmModal(false);
  const cancelText = $derived(state.options?.cancelText || 'Cancel');
  const altText = $derived(state.options?.alternateText ?? '');
  const confirmText = $derived(state.options?.confirmText || 'Confirm');
  const style = $derived(state.options?.confirmStyle ?? 'primary');
  // A step that destroys something, or a warning (Restore, Restart HOPS: everyone is signed out), opens with
  // Cancel focused; a plain question opens on its main button.
  const opensOnCancel = $derived(style === 'danger' || style === 'warning');

  // The outline status icons (rulebook 58): a problem for a step that destroys, a warning, or a question.
  const TITLE_ICON = { danger: 'mdi:alert-circle-outline', warning: 'mdi:alert-outline', primary: 'mdi:help-circle-outline' } as const;

  // Enter picks the main button wherever focus is, except a danger one: that has to be clicked (or
  // focused) on purpose.
  function onKeydown(e: KeyboardEvent) {
    if (!state.isOpen || e.key !== 'Enter' || e.defaultPrevented || style === 'danger') return;
    // A focused Cancel or alternate button does its own job on Enter, never the main action; so does a focused
    // link in the question (it is followed).
    const focused = document.activeElement;
    if (focused instanceof HTMLAnchorElement && focused.closest('[role="dialog"]')) return;
    if (focused instanceof HTMLButtonElement && focused.closest('[role="dialog"]') && !focused.hasAttribute('data-confirm-main')) return;
    e.preventDefault();
    closeConfirmModal(true);
  }
</script>

<svelte:window onkeydown={onKeydown} />

{#if state.isOpen && state.options}
  <Modal
    id="confirm"
    title={state.options.title}
    titleIcon={TITLE_ICON[style]}
    size="small"
    zIndex="var(--z-modal-critical)"
    onClose={cancel}
    initialFocus={opensOnCancel ? '.modal-footer button' : '.modal-footer [data-confirm-main]'}
    contentClass="confirm-dialog confirm-{style}"
  >
    <div class="dialog-form">
      {#if state.options.message}<p>{state.options.message}</p>{/if}
      {#if state.options.list?.length}
        <ul class="confirm-list">
          {#each state.options.list as item, i (i)}<li>{item}</li>{/each}
        </ul>
      {/if}
      {#each state.options.notes ?? [] as note, i (i)}<p class="confirm-note">{note}</p>{/each}
      {#if state.options.link}
        <p class="confirm-link"><a href={state.options.link.href} onclick={() => closeConfirmModal(false)}>{state.options.link.text}</a></p>
      {/if}
    </div>

    {#snippet footer()}
      <Button variant="secondary" icon={iconFor(cancelText)} data-icon={iconFor(cancelText)} onclick={cancel}>{cancelText}</Button>
      {#if state.options?.alternateText}
        <Button
          variant={state.options.alternateStyle ?? 'secondary'}
          icon={iconFor(altText)}
          data-icon={iconFor(altText)}
          onclick={() => closeConfirmModal('alternate')}
        >{altText}</Button>
      {/if}
      <Button variant={style} icon={iconFor(confirmText)} data-icon={iconFor(confirmText)} data-confirm-main="" onclick={() => closeConfirmModal(true)}>{confirmText}</Button>
    {/snippet}
  </Modal>
{/if}

<style>
  /* The title icon in its meaning's colour (rulebook 2): a problem, a warning, or a question (the accent). */
  :global(.confirm-danger .modal-header h2 > svg) { color: var(--color-error-text); }
  :global(.confirm-warning .modal-header h2 > svg) { color: var(--color-warning-text); }
  :global(.confirm-primary .modal-header h2 > svg) { color: var(--accent-text); }
  .confirm-list {
    margin: 0;
    padding-left: 1.25rem;
    color: var(--text-primary);
  }
  .confirm-list li { margin: 0.15rem 0; overflow-wrap: anywhere; }
</style>
