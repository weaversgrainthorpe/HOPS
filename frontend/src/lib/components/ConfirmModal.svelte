<script lang="ts">
  import { confirmModalState, closeConfirmModal, type ConfirmOptions, type ConfirmChoice } from '$lib/stores/confirmModal';
  import { focusTrap } from '$lib/utils/focusTrap';
  import { portal } from '$lib/utils/portal';
  import { dialogContentKeydown, dialogWindowEscape } from '$lib/utils/dialogKeys';
  import { COLORS } from '$lib/constants/colors';
  import Icon from '@iconify/svelte';
  import { ACTIONS, actionFor } from './shared/actions';

  /** A button that names one of the shared actions (Save, Discard, Delete…) shows that action's icon. */
  const iconFor = (label: string) => { const a = actionFor(label); return a ? ACTIONS[a].icon : null; };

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

  // Escape: the content element handles it (dialogKeys); window is the fallback for focus outside.
  function handleKeydown(e: KeyboardEvent) {
    if (!state.isOpen) return;

    if (e.key === 'Escape') {
      dialogWindowEscape(e, document.querySelector('[aria-labelledby="confirm-title"]'), cancel);
    } else if (e.key === 'Enter') {
      // Enter never picks a destructive button: in a danger-style dialog it
      // does nothing, so the user has to click (or focus) that button on purpose.
      if (state.options?.confirmStyle === 'danger') return;
      closeConfirmModal(true);
    }
  }

  function getIcon(style: string | undefined) {
    switch (style) {
      case 'danger': return 'mdi:alert-circle';
      case 'warning': return 'mdi:alert';
      default: return 'mdi:help-circle-outline';
    }
  }

  function getIconColor(style: string | undefined) {
    switch (style) {
      case 'danger': return COLORS.error.DEFAULT;
      case 'warning': return COLORS.warning.DEFAULT;
      default: return 'var(--accent)';
    }
  }
</script>

<svelte:window onkeydown={handleKeydown} />

{#if state.isOpen && state.options}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div
    use:portal
    class="modal-backdrop"
    onclick={() => closeConfirmModal(false)}
  >
    <div
      class="modal-content"
      onclick={(e) => e.stopPropagation()}
      onkeydown={(e) => dialogContentKeydown(e, cancel)}
      role="dialog"
      aria-modal="true"
      aria-labelledby="confirm-title"
      tabindex="-1"
      use:focusTrap
    >
      <div class="modal-icon" style:color={getIconColor(state.options.confirmStyle)}>
        <Icon icon={getIcon(state.options.confirmStyle)} width="48" />
      </div>

      <h2 id="confirm-title">{state.options.title}</h2>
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

      <div class="modal-actions">
        <button class="btn-secondary" onclick={() => closeConfirmModal(false)} data-icon={iconFor(cancelText)}>
          {#if iconFor(cancelText)}<Icon icon={iconFor(cancelText)!} width="18" />{/if}
          {cancelText}
        </button>
        {#if state.options.alternateText}
          <button
            class="btn-confirm"
            class:btn-danger={state.options.alternateStyle === 'danger'}
            class:btn-warning={state.options.alternateStyle === 'warning'}
            class:btn-primary={state.options.alternateStyle === 'primary'}
            class:btn-secondary={!state.options.alternateStyle}
            onclick={() => closeConfirmModal('alternate')}
            data-icon={iconFor(altText)}
          >
            {#if iconFor(altText)}<Icon icon={iconFor(altText)!} width="18" />{/if}
            {altText}
          </button>
        {/if}
        <button
          class="btn-confirm"
          class:btn-danger={state.options.confirmStyle === 'danger'}
          class:btn-warning={state.options.confirmStyle === 'warning'}
          class:btn-primary={!state.options.confirmStyle || state.options.confirmStyle === 'primary'}
          onclick={() => closeConfirmModal(true)}
          data-icon={iconFor(confirmText)}
        >
          {#if iconFor(confirmText)}<Icon icon={iconFor(confirmText)!} width="18" />{/if}
          {confirmText}
        </button>
      </div>
    </div>
  </div>
{/if}

<style>
  .modal-backdrop {
    position: fixed;
    top: 0;
    left: 0;
    right: 0;
    bottom: 0;
    background: rgba(0, 0, 0, 0.7);
    backdrop-filter: blur(4px);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: var(--z-modal-critical);
    padding: 1rem;
  }

  .modal-content {
    background: var(--bg-secondary);
    border-radius: 0.75rem;
    padding: 2rem;
    width: 100%;
    max-width: 400px;
    text-align: center;
    box-shadow: 0 20px 25px -5px rgba(0, 0, 0, 0.3);
    animation: scaleIn 0.2s ease-out;
  }

  @keyframes scaleIn {
    from {
      transform: scale(0.95);
      opacity: 0;
    }
    to {
      transform: scale(1);
      opacity: 1;
    }
  }

  .modal-icon {
    margin-bottom: 1rem;
  }

  h2 {
    margin: 0 0 0.5rem 0;
    font-size: 1.25rem;
    font-weight: 600;
    color: var(--text-primary);
  }

  p {
    margin: 0 0 1.5rem 0;
    color: var(--text-secondary);
    font-size: 0.9375rem;
    line-height: 1.5;
  }

  .modal-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
    justify-content: center;
  }

  /* .btn-primary, .btn-secondary, .btn-danger styles are defined globally in app.css */

  /* Confirm dialog buttons get a min-width for visual balance */
  .btn-secondary, .btn-confirm, .btn-primary, .btn-danger, .btn-warning {
    min-width: 100px;
  }

  .confirm-list {
    text-align: left;
    margin: 0 0 0.75rem;
    padding-left: 1.25rem;
    color: var(--text-primary);
  }
  .confirm-list li { margin: 0.15rem 0; overflow-wrap: anywhere; }
  .confirm-note { font-size: 0.9rem; }
  .confirm-link { font-size: 0.85rem; }
  .confirm-link a { color: var(--accent-primary, #60a5fa); text-decoration: underline; }
</style>
