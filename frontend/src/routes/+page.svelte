<script lang="ts">
  import { goto } from '$app/navigation';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Icon from '@iconify/svelte';
  import { isBackendOffline, backendStatus } from '$lib/stores/backendStatus';
  import {
    config, configLoading, configError, migrationFailure, dashboards, dashboardHref, loadConfig
  } from '$lib/stores/config';
  import MigrationFailed from '$lib/components/MigrationFailed.svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import { phoneScreen, editTooNarrow, EDIT_TOO_NARROW_TEXT } from '$lib/stores/phoneScreen';
  import ViewerNotice from '$lib/components/ViewerNotice.svelte';
  import { visibleDashboards } from '$lib/stores/viewerVisible';
  import { REPORT_WITH_LOG_FILE } from '$lib/utils/reportWhere';

  // "/" shows a dashboard: it forwards to the first one, in display order (for someone not signed in, or on a
  // narrow screen, the first that isn't Admin only: viewerVisible, Task 93). The admin
  // home is Settings (the gear). Every other state says what it is — a load that failed is never
  // shown as "no dashboards", and an old document held after a failed reload is never followed.
  let first = $derived(
    !$configLoading && !$configError && !$migrationFailure && $config ? $visibleDashboards[0] : undefined
  );
  let redirected = false;
  // A redirect that fails (an aborted navigation, a route that won't load) is shown, with a plain
  // link to the dashboard — never "Opening…" forever.
  let redirectError = $state<string | null>(null);

  $effect(() => {
    if (first && !redirected) {
      redirected = true;
      goto(dashboardHref(first.path), { replaceState: true }).catch((e: unknown) => {
        redirectError = e instanceof Error && e.message ? e.message : 'the page could not be opened';
      });
    }
  });
</script>

<div class="home">
  {#if $migrationFailure}
    <MigrationFailed />
  {:else if $configLoading}
    <p class="muted" role="status">Loading dashboards…</p>
  {:else if $configError || !$config}
    <div class="card load-failed" role="alert">
      <Icon icon={$isBackendOffline ? 'mdi:cloud-off-outline' : 'mdi:alert-circle-outline'} width="32" />
      <h1>Couldn't load your dashboards</h1>
      <p>{$configError ?? "HOPS hasn't loaded your dashboards yet."}</p>
      {#if $backendStatus.status === 'offline'}
        <p class="muted">The HOPS server can't be reached. Check that it's running and your network is up.</p>
      {:else if $backendStatus.status === 'error'}
        <!-- Settings may not open while the server answers with errors, so the report request says where HOPS's log is,
             as the can't-start page does (review R27-3). -->
        <p class="muted">
          The HOPS server was reached but answered with an error. Click Retry. If it keeps happening, please report it at
          <a href="https://github.com/weaversgrainthorpe/HOPS/issues">github.com/weaversgrainthorpe/HOPS/issues</a>, {REPORT_WITH_LOG_FILE}.
        </p>
      {/if}
      <div class="actions">
        <ActionButton action="retry" onclick={() => { backendStatus.check(); void loadConfig({ dashboard: '' }); }} />
      </div>
    </div>
  {:else if first && redirectError}
    <div class="card load-failed" role="alert">
      <Icon icon="mdi:alert-circle-outline" width="32" />
      <h1>Couldn't open {first.name}</h1>
      <p>{redirectError}</p>
      <div class="actions">
        <a class="btn btn-primary" href={dashboardHref(first.path)} data-sveltekit-reload>Open {first.name}</a>
      </div>
    </div>
  {:else if first}
    <p class="muted" role="status">Opening {first.name}…</p>
  {:else if ($config.signedOutView && $config.allAdminOnly) || ($dashboards.length > 0 && $dashboards.every((d) => d.adminOnly === true))}
    <!-- Every dashboard is Admin only (Task 93): HOPS sent none, and says why. -->
    <!-- Never a dead end (PW3-08): it says how to open them; a phone has no Sign in (Task 92). -->
    <ViewerNotice text={$phoneScreen
      ? 'Every dashboard here is for the admin only. To open them, sign in on a tablet or computer.'
      : 'Every dashboard here is for the admin only. Click Sign in to open them.'} />
  {:else}
    <div class="card empty">
      <Icon icon="mdi:view-dashboard-outline" width="40" />
      <h1>No dashboards yet</h1>
      {#if $phoneScreen}
        <!-- A narrow screen has no Settings (Task 92): no button that leads to "needs a bigger screen". -->
        <p>Create your first dashboard in Settings, on a tablet or computer.</p>
      {:else if $editTooNarrow}
        <!-- Nor has a window narrower than 720 px (Task 109). -->
        <p>Create your first dashboard in Settings.</p>
        <p class="hint">{EDIT_TOO_NARROW_TEXT}</p>
      {:else}
        <p>Create your first dashboard in Settings.</p>
        <div class="actions">
          <Button variant="primary" icon="mdi:cog" onclick={() => goto('/settings')}>Open settings</Button>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .home {
    min-height: calc(100vh - var(--navbar-bar));
    padding: 2rem 1rem;
  }

  .card {
    max-width: 440px;
    margin: 4rem auto 0;
    text-align: center;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.75rem;
  }

  .card :global(svg) {
    color: var(--text-secondary);
  }

  .load-failed :global(svg) {
    color: var(--color-error);
  }

  h1 {
    margin: 0;
    font-size: var(--font-h1);
  }

  p {
    margin: 0;
    color: var(--text-secondary);
  }

  .actions {
    margin: 0.5rem 0;
  }

  .muted {
    text-align: center;
    color: var(--text-secondary);
    margin-top: 4rem;
  }

  .card .muted {
    margin-top: 0;
  }
</style>
