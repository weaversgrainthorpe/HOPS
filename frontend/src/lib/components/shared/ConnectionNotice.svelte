<script lang="ts">
  /**
   * The one look for "HOPS can't be reached" (and its near relations: a saved copy shown instead, the
   * sign-in that couldn't be checked): an icon, a bold line, what it means, and Retry. The same on
   * dashboards (a bar under the navbar) and in Settings (a card on the page). Colours come from the
   * theme, so every preset recolours it. The navbar's status dot says the same in its tooltip.
   */
  import Icon from '@iconify/svelte';
  import type { Snippet } from 'svelte';
  import ActionButton from './ActionButton.svelte';

  interface Props {
    /** The bold line: "Can't reach the HOPS server". */
    title: string;
    /** What it means here and what to do. */
    detail?: string;
    /** Warning (amber): can't reach it, a saved copy. Error (red): it answers, with errors. */
    tone?: 'warning' | 'error';
    /** Across the page under the navbar (dashboards), not a card in the page (Settings). */
    bar?: boolean;
    /** 'alert' where it blocks what the page is for; 'status' where the page still works. */
    role?: 'alert' | 'status';
    icon?: string;
    /** Looks again. A promise keeps the button busy until it settles. No Retry without it. */
    onretry?: () => unknown;
    /** More buttons after Retry (Sign in). */
    actions?: Snippet;
    class?: string;
  }

  let {
    title, detail, tone = 'warning', bar = false, role = 'alert', icon = 'mdi:cloud-off-outline', onretry, actions,
    class: className = ''
  }: Props = $props();

  let busy = $state(false);
  async function retry() {
    if (!onretry) return;
    busy = true;
    try {
      await onretry();
    } finally {
      busy = false;
    }
  }
</script>

<div
  class="connection-notice tone-{tone} {className}"
  class:bar
  {role}
  aria-live={role === 'status' ? 'polite' : undefined}
  data-connection-notice={tone}
>
  <Icon {icon} width="22" class="cn-icon" />
  <div class="cn-words">
    <strong>{title}</strong>
    {#if detail}<span>{detail}</span>{/if}
  </div>
  {#if onretry || actions}
    <div class="cn-actions">
      {#if onretry}<ActionButton action="retry" small {busy} class="retry" onclick={() => void retry()} />{/if}
      {@render actions?.()}
    </div>
  {/if}
</div>

<style>
  .connection-notice {
    --cn-tone: var(--color-warning);
    --cn-tone-text: var(--color-warning-text);
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.6rem 1rem;
    padding: 0.75rem 1rem;
    margin-bottom: 1rem;
    border: 1px solid var(--cn-tone);
    border-radius: var(--radius-md);
    /* Opaque: a bar sits over a dashboard's background picture. */
    background: color-mix(in srgb, var(--cn-tone) 15%, var(--bg-secondary));
    color: var(--text-primary);
    font-size: var(--font-small);
  }
  .tone-error {
    --cn-tone: var(--color-error);
    --cn-tone-text: var(--color-error-text);
  }
  .bar {
    margin: 0;
    border-width: 0 0 1px;
    border-radius: 0;
    padding: 0.55rem 1rem;
  }
  .connection-notice :global(.cn-icon) {
    flex: none;
    color: var(--cn-tone-text);
  }
  .cn-words {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    flex: 1 1 14rem;
    min-width: 0;
    line-height: 1.4;
    overflow-wrap: anywhere;
  }
  .cn-words strong {
    color: var(--cn-tone-text);
  }
  .cn-words span {
    color: var(--text-secondary);
  }
  .cn-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin-left: auto;
  }
</style>
