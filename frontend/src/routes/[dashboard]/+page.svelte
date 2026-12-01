<script lang="ts">
  import { page } from '$app/stores';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { get } from 'svelte/store';
  import {
    config, configLoading, configError, resolveDashboardRoute, loadConfig, dashboardFetches, fetchDashboard,
    hasPartialDashboards, otherDashboards, movedDashboardHref, forgetMovedAddress, dashboards, dashboardHref
  } from '$lib/stores/config';
  import type { ConfigDashboard, TreeDashboard } from '$lib/types/layout';
  import ViewerNotice from '$lib/components/ViewerNotice.svelte';
  import { goto } from '$app/navigation';
  import { toast } from '$lib/stores/toast';
  import { editEntry } from '$lib/stores/editMode';
  import { isAuthenticated, authChecked } from '$lib/stores/auth';
  import { phoneScreen } from '$lib/stores/phoneScreen';
  import { visibleDashboards } from '$lib/stores/viewerVisible';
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
  // Someone not signed in is never sent an Admin only dashboard (Task 93), so an address with none can be
  // either: one sentence says both, and nothing tells them apart.
  let viewer = $derived($config?.signedOutView === true);
  // An Admin only dashboard held while this browser isn't signed in (a sign-out whose logout call failed:
  // the cookie may still read the admin's view), or on a narrow screen (view only, as for a visitor), is not
  // shown either: the same page as for a viewer (the rule is viewerVisible's).
  let hiddenHere = $derived(resolved?.adminOnly === true && (($authChecked && !$isAuthenticated) || $phoneScreen));
  let shown = $derived(hiddenHere ? undefined : resolved);
  /** The first dashboard a viewer may open ("/" when there is none: it says why). */
  let firstHref = $derived($visibleDashboards[0] ? dashboardHref($visibleDashboards[0].path) : '/');
  // An admin who signs out (or whose session ends) on an Admin only dashboard: to the first dashboard a
  // viewer may open, as "/" does, rather than the "no dashboard at this address" page.
  let lastShown: ConfigDashboard | undefined;
  // Moving to the first visible dashboard: the old one is never shown meanwhile, nor the notice.
  let leaving = $state(false);
  // What was shown belongs to its address: going to another address (a mistyped one, say) forgets it, so
  // signing out there never jumps away.
  let lastSeg: string | undefined;
  $effect(() => {
    const seg = $page.params.dashboard;
    if (seg !== lastSeg) {
      lastSeg = seg;
      lastShown = undefined;
      leaving = false;
    }
    // Only what was really shown here counts: an address opened while hidden stays on the notice.
    const d = shown;
    if (d) {
      lastShown = d;
      return;
    }
    if (lastShown?.adminOnly !== true) return;
    // The Admin only dashboard shown here just went: signed out, the session ended, the window turned
    // narrow, or the dashboards are being read again after a sign-out. Never the notice meanwhile: while
    // the dashboards are read the skeleton shows, then straight to the first dashboard this page may show.
    if (!$config || $configLoading) {
      leaving = true;
      return;
    }
    if (!(viewer || hiddenHere)) {
      // Still the admin's view and it isn't there (deleted, say): the page says so, as before.
      lastShown = undefined;
      leaving = false;
      return;
    }
    lastShown = undefined;
    leaving = true;
    void goto(firstHref, { replaceState: true }).catch((e) => {
      leaving = false;
      console.error('Admin only dashboard after signing out: navigation failed', e);
      toast.error("This dashboard is for the admin only, and the page couldn't open another one. Open HOPS's address again.");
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
{:else if leaving}
  <DashboardSkeleton />
{:else if shown?.partial === true}
  {#if typeof fetchFailed === 'object'}
    <div class="error" role="alert">
      <h1>Couldn't load {shown.name}</h1>
      <p>{fetchFailed.error}</p>
      <!-- Index and dashboard again: the failure may be that the dashboard has gone since the index. -->
      <ActionButton action="retry" onclick={() => loadConfig({ background: true, dashboard: $page.params.dashboard ?? '' })} />
    </div>
  {:else}
    <DashboardSkeleton />
  {/if}
{:else if shown}
  <Dashboard dashboard={shown} />
{:else if viewer || hiddenHere}
  <ViewerNotice text="There's no dashboard at this address, or it's for the admin only." seeHref={firstHref} />
{:else}
  <div class="not-found">
    <h1>Dashboard not found</h1>
    <p>The dashboard "/{$page.params.dashboard}" doesn't exist.</p>
    <a class="btn btn-primary" href="/">Go home</a>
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
  }

  .error :global(.action-btn) {
    margin-top: 1rem;
    min-height: 44px;
  }
</style>
