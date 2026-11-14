<script lang="ts">
  import { migrationFailure } from '$lib/stores/config';
  import DashboardOrder from '$lib/components/admin/DashboardOrder.svelte';

  // Settings → Dashboards → Dashboard order: the dashboards' display order, in the Tab order list.
</script>

{#if $migrationFailure}
  <h2 class="section-title">Dashboard order</h2>
  <!-- Never an empty result as if all were well: the dashboards can't be read right now. -->
  <p class="error">The dashboard order can't be shown until the configuration is restored from a backup (above).</p>
{:else}
  <DashboardOrder />
{/if}

<style>
  .error {
    color: var(--color-error, #ef4444);
  }
</style>
