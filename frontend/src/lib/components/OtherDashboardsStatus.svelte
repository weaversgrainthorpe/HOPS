<script lang="ts">
  // Where the background load of the other dashboards stands, for anything that needs every
  // dashboard (search across them, Settings): "Loading…", or "Couldn't load…" with Retry. Shows
  // nothing once they have arrived. Used only while the store holds index entries.
  import { otherDashboards, retryOtherDashboards } from '#lib/stores/config.ts';
  import { toldWhy } from '#lib/stores/auth.ts';
  import LoadError from '#lib/components/shared/LoadError.svelte';

  let { onRetry = retryOtherDashboards }: { onRetry?: () => unknown } = $props();
</script>

{#if $otherDashboards === 'loading'}
  <p class="other-dashboards" role="status">Loading the other dashboards…</p>
{:else if typeof $otherDashboards === 'object'}
  <div class="other-dashboards failed">
    <LoadError what="the other dashboards" error={$toldWhy ? $otherDashboards.error : null} onretry={onRetry} />
  </div>
{/if}

<style>
  .other-dashboards {
    margin: 0;
    padding: 0.6rem 1.1rem;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }
  .failed :global(.load-error) {
    margin: 0;
  }
  .failed :global(button) {
    min-height: 44px;
  }
</style>
