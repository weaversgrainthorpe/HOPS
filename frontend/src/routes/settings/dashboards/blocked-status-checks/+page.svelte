<script lang="ts">
  import { migrationFailure } from '#lib/stores/config.ts';
  import BlockedStatusChecks from '#lib/components/admin/BlockedStatusChecks.svelte';
  import CustomStatusRules from '#lib/components/admin/CustomStatusRules.svelte';

  // Settings → Dashboards → Blocked status checks: its own page under the Dashboards sub-menu.
</script>

{#if $migrationFailure}
  <h2 class="section-title">Blocked status checks</h2>
  <!-- Never an empty result as if all were well: the dashboards can't be read right now. -->
  <p class="error">The blocked status checks can't be shown until the problem at the top of this page is put right. What to do is said there.</p>
{:else}
  <BlockedStatusChecks />
  <CustomStatusRules />
{/if}

<style>
  .error {
    color: var(--color-error-text);
  }
</style>
