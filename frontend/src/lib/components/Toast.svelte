<script lang="ts">
  import { toast, type Toast } from '#lib/stores/toast.ts';
  import Icon from '@iconify/svelte';

  let toasts = $state<Toast[]>([]);

  $effect(() => {
    const unsubscribe = toast.subscribe(value => {
      toasts = value;
    });
    return unsubscribe;
  });

  function getIcon(type: Toast['type']): string {
    switch (type) {
      case 'success': return 'mdi:check-circle-outline';
      case 'error': return 'mdi:alert-circle-outline';
      case 'warning': return 'mdi:alert-outline';
      case 'info': return 'mdi:information-outline';
    }
  }
</script>

{#if toasts.length > 0}
  <div class="toast-container">
    {#each toasts as t (t.id)}
      <div
        class="toast toast-{t.type}"
        role="alert"
        onmouseenter={() => toast.pause(t.id)}
        onmouseleave={() => toast.resume(t.id)}
        onfocusin={() => toast.pause(t.id)}
        onfocusout={() => toast.resume(t.id)}
      >
        <Icon icon={getIcon(t.type)} width="20" />
        <span class="toast-message">{t.message}</span>
        {#if t.action}
          {@const act = t.action}
          <button
            type="button"
            class="toast-action"
            onclick={() => {
              toast.remove(t.id);
              act.onClick();
            }}>{act.label}</button
          >
        {/if}
        <button class="toast-close" onclick={() => toast.remove(t.id)} aria-label="Dismiss" title="Dismiss">
          <Icon icon="mdi:close" width="16" />
        </button>
      </div>
    {/each}
  </div>
{/if}

<style>
  .toast-container {
    position: fixed;
    /* Keep toasts above the iOS home indicator on standalone PWA installs, and above the edit
       toolbar while it shows (EditToolbar sets --edit-toolbar-reach): never over its Save. */
    bottom: calc(max(1.5rem, env(safe-area-inset-bottom, 0px)) + var(--edit-toolbar-reach, 0px));
    right: max(1.5rem, env(safe-area-inset-right, 0));
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    z-index: var(--z-toast);
    max-width: 400px;
  }

  /* UI rulebook 34: a status fill with the text and icon that are made for it (--on-status-solid), and the
     information toast in the theme's accent (--accent-solid with --on-accent). */
  .toast {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.875rem 1rem;
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-lg);
    animation: slideIn 0.3s ease-out;
    color: var(--on-status-solid);
    font-size: var(--font-small);
  }

  @keyframes slideIn {
    from {
      transform: translateX(100%);
      opacity: 0;
    }
    to {
      transform: translateX(0);
      opacity: 1;
    }
  }

  .toast-success {
    background: var(--success-solid);
  }

  .toast-error {
    background: var(--danger-solid);
  }

  .toast-warning {
    background: var(--warning-solid);
  }

  .toast-info {
    background: var(--accent-solid);
    color: var(--on-accent);
  }

  .toast-message {
    flex: 1;
    min-width: 0;
    font-size: var(--font-small);
    font-weight: 500;
    /* A long word (an address, a file name) wraps inside the toast, never runs off the screen (3.6e). */
    overflow-wrap: anywhere;
  }

  /* The action and the x sit on the toast's own fill, faintly tinted with its text colour, so their words
     keep >= 4.5:1 (a white wash over the fill dropped "Take over editing" to 4.2:1). */
  .toast-close,
  .toast-action {
    background: color-mix(in srgb, currentColor 12%, transparent);
    color: inherit;
    cursor: pointer;
  }

  .toast-close {
    display: flex;
    align-items: center;
    justify-content: center;
    border: none;
    border-radius: var(--radius-sm);
    padding: 0.25rem;
    transition: background 0.2s;
  }

  .toast-action {
    border: 1px solid currentColor;
    border-radius: var(--radius-sm);
    padding: 0.2rem 0.6rem;
    font-size: var(--font-tiny);
    font-weight: 600;
  }

  .toast-action:hover,
  .toast-action:focus-visible,
  .toast-close:hover {
    background: color-mix(in srgb, currentColor 20%, transparent);
  }

  @media (max-width: 480px) {
    .toast-container {
      left: 1rem;
      right: 1rem;
      max-width: none;
    }
  }
</style>
