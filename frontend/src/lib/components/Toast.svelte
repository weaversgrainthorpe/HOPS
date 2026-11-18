<script lang="ts">
  import { toast, type Toast } from '$lib/stores/toast';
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
      case 'success': return 'mdi:check-circle';
      case 'error': return 'mdi:alert-circle';
      case 'warning': return 'mdi:alert';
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
        <button class="toast-close" onclick={() => toast.remove(t.id)} aria-label="Dismiss">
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

  .toast {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.875rem 1rem;
    border-radius: 0.5rem;
    box-shadow: 0 4px 12px rgba(0, 0, 0, 0.15);
    animation: slideIn 0.3s ease-out;
    color: white;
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
    background: var(--info-solid);
  }

  .toast-message {
    flex: 1;
    font-size: var(--font-small);
    font-weight: 500;
  }

  .toast-close {
    display: flex;
    align-items: center;
    justify-content: center;
    background: rgba(255, 255, 255, 0.2);
    border: none;
    border-radius: 0.25rem;
    padding: 0.25rem;
    cursor: pointer;
    transition: background 0.2s;
    color: inherit;
  }

  .toast-action {
    background: rgba(255, 255, 255, 0.25);
    border: 1px solid rgba(255, 255, 255, 0.6);
    border-radius: 0.25rem;
    padding: 0.2rem 0.6rem;
    font-size: var(--font-tiny);
    font-weight: 600;
    cursor: pointer;
    color: inherit;
  }

  .toast-action:hover,
  .toast-action:focus-visible {
    background: rgba(255, 255, 255, 0.4);
  }

  .toast-close:hover {
    background: rgba(255, 255, 255, 0.3);
  }

  @media (max-width: 480px) {
    .toast-container {
      left: 1rem;
      right: 1rem;
      max-width: none;
    }
  }
</style>
