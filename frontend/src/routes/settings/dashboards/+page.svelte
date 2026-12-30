<script lang="ts">
  import { migrationFailure } from '#lib/stores/config.ts';
  import DashboardList from '#lib/components/admin/DashboardList.svelte';

  // Settings → Dashboards: add, rename, reorder (the list itself, with one Save), delete, import and export.
</script>

{#if $migrationFailure}
  <h2 class="section-title">Dashboards</h2>
  <!-- Never an empty list as if there were no dashboards: they can't be read right now. -->
  <p class="error">Your dashboards can't be shown until the problem at the top of this page is put right. What to do is said there.</p>
{:else}
  <DashboardList />
{/if}

<style>
  .error {
    color: var(--color-error-text);
  }
</style>
