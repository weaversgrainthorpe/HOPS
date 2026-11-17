<script lang="ts">
  import { page } from '$app/stores';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { get } from 'svelte/store';
  import {
    config, configLoading, configError, resolveDashboardRoute, loadConfig, dashboardFetches, fetchDashboard,
    hasPartialDashboards, otherDashboards, movedDashboardHref, forgetMovedAddress
  } from '$lib/stores/config';
  import { goto } from '$app/navigation';
  import { toast } from '$lib/stores/toast';
  import { editEntry } from '$lib/stores/editMode';
  import Dashboard from '$lib/components/Dashboard.svelte';
  import DashboardSkeleton from '$lib/components/DashboardSkeleton.svelte';
  import OtherDashboardsStatus from '$lib/components/OtherDashboardsStatus.svelte';

  // Path first, then id.
  let resolved = $derived(
    $config && $page.params.dashboard ? resolveDashboardRoute($page.params.dashboard, $config) : undefined
  );
  // Held only as an index entry (opened before the other dashboards arrived): fetch it on its own.
  // Never rendered meanwhile; a failure shows here, with Retry.
  let fetchFailed = $derived(resolved?.partial === true ? $dashboardFetches[resolved.id] : undefined);
  $effect(() => {
    const d = resolved;
    if (d?.partial === true && !$configLoading && get(dashboardFetches)[d.id] === undefined) void fetchDashboard(d.id);
  });
  // This dashboard's address changed (the Edit dashboard dialog's Save, here or elsewhere): go to
  // the new address in place of the old one, so nothing is left on an address that no longer exists.
  $effect(() => {
    const d = resolved;
    const seg = $page.params.dashboard;
    if (!d || !seg || d.partial === true) return;
    const href = movedDashboardHref(seg, d);
    if (!href) return;
    // One use: once the browser is at the new address, the old one is forgotten.
    void goto(href + $page.url.search + $page.url.hash, { replaceState: true, keepFocus: true, noScroll: true })
      .then(() => forgetMovedAddress(seg))
      .catch((e) => {
        console.error('Moved dashboard: navigation failed', e);
        toast.error(`This dashboard's address changed to ${d.path}, but the page couldn't open it. Open it from Settings › Dashboards.`);
      });
  });
  // A failed background load never vanishes: a small bar, the open dashboard stays usable. Not
  // while a whole-page error says more, nor when the pencil's own status (+layout) already shows it.
  let backgroundFailed = $derived(
    typeof $otherDashboards === 'object' && hasPartialDashboards($config) && !$configError &&
      !($editEntry && $editEntry.dashboardId === resolved?.id)
  );
</script>

{#if backgroundFailed}
  <div class="background-failure"><OtherDashboardsStatus /></div>
{/if}

{#if $configLoading}
  <DashboardSkeleton />
{:else if $configError}
  <div class="error" role="alert">
    <h1>Error</h1>
    <p>{$configError}</p>
    <ActionButton action="retry" onclick={() => loadConfig({ dashboard: $page.params.dashboard ?? '' })} />
  </div>
{:else if resolved?.partial === true}
  {#if typeof fetchFailed === 'object'}
    <div class="error" role="alert">
      <h1>Couldn't load {resolved.name}</h1>
      <p>{fetchFailed.error}</p>
      <!-- Index and dashboard again: the failure may be that the dashboard has gone since the index. -->
      <ActionButton action="retry" onclick={() => loadConfig({ background: true, dashboard: $page.params.dashboard ?? '' })} />
    </div>
  {:else}
    <DashboardSkeleton />
  {/if}
{:else if resolved}
  <Dashboard dashboard={resolved} />
{:else}
  <div class="not-found">
    <h1>Dashboard not found</h1>
    <p>The dashboard "/{$page.params.dashboard}" doesn't exist.</p>
    <a href="/">Go home</a>
  </div>
{/if}

<style>
  .background-failure {
    background: var(--bg-secondary);
    border-bottom: 1px solid var(--border);
  }

  .error,
  .not-found {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    min-height: 100vh;
    text-align: center;
    padding: 2rem;
  }

  .error {
    color: var(--color-error-text);
  }

  .not-found a {
    margin-top: 1rem;
    padding: 0.75rem 1.5rem;
    background: var(--accent-solid);
    color: var(--on-accent);
    border-radius: 0.5rem;
    text-decoration: none;
  }

  .error :global(.action-btn) {
    margin-top: 1rem;
    min-height: 44px;
  }

  .not-found a:hover {
    background: var(--accent-solid-hover);
  }
</style>
