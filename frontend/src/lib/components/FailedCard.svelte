<script lang="ts">
  /**
   * The one card that stands in place of a page: a dashboard that couldn't be loaded (DashboardLoadFailed), or a page
   * HOPS couldn't show (routes/+error.svelte). It holds the look; whoever uses it writes the words and gives the buttons.
   */
  import type { Snippet } from 'svelte';
  import Icon from '@iconify/svelte';

  interface Props {
    title: string;
    icon?: string;
    /** The words: paragraphs. */
    children: Snippet;
    /** The buttons. */
    actions: Snippet;
  }
  let { title, icon = 'mdi:alert-circle-outline', children, actions }: Props = $props();
</script>

<div class="card load-failed" role="alert" data-testid="load-failed">
  <Icon {icon} width="32" />
  <h1>{title}</h1>
  {@render children()}
  <div class="actions">{@render actions()}</div>
</div>

<style>
  .card {
    max-width: 440px;
    margin: 4rem auto 0;
    text-align: center;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.75rem;
  }

  /* The picture alone: the button's own icon keeps the button's colour. */
  .card > :global(svg) {
    color: var(--color-error);
  }

  h1 {
    margin: 0;
    font-size: var(--font-h1);
  }

  .card > :global(p) {
    margin: 0;
    color: var(--text-secondary);
    overflow-wrap: anywhere;
  }

  .actions {
    margin: 0.5rem 0;
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 0.5rem;
  }

  .actions :global(.action-btn) {
    min-height: 44px;
  }
</style>
