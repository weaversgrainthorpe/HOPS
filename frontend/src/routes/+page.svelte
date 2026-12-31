<script lang="ts">
  import { goto } from '$app/navigation';
  import Icon from '@iconify/svelte';
  import {
    config, configLoading, configError, migrationFailure, dashboards, dashboardHref, loadConfig
  } from '#lib/stores/config.ts';
  import MigrationFailed from '#lib/components/MigrationFailed.svelte';
  import DashboardLoadFailed from '#lib/components/DashboardLoadFailed.svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import { phoneScreen, editTooNarrow, EDIT_TOO_NARROW_TEXT } from '#lib/stores/phoneScreen.ts';
  import ViewerNotice from '#lib/components/ViewerNotice.svelte';
  import { visibleDashboards } from '#lib/stores/viewerVisible.ts';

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
  let redirectFailed = $state(false);
  const OPEN_FAILED = "HOPS couldn't open its page. Open it with the button below.";

  $effect(() => {
    if (first && !redirected) {
      redirected = true;
      goto(dashboardHref(first.path), { replace: true }).catch((e: unknown) => {
        console.error('The first dashboard could not be opened', e);
        redirectFailed = true;
      });
    }
  });
</script>

<!-- The page's main landmark; while the upgrade failed, MigrationFailed brings its own. -->
<svelte:element this={$migrationFailure ? 'div' : 'main'} class="home">
  {#if $migrationFailure}
    <MigrationFailed />
  {:else if $configLoading}
    <p class="muted" role="status">Loading dashboards…</p>
  {:else if $configError || !$config}
    <DashboardLoadFailed
      what="your dashboards"
      reason={$configError ?? "HOPS hasn't loaded your dashboards yet"}
      onretry={() => loadConfig({ dashboard: '' })}
    />
  {:else if first && redirectFailed}
    {@const to = first}
    <DashboardLoadFailed what={`"${to.name}"`} title={`Couldn't open "${to.name}"`} reason={OPEN_FAILED} onretry={() => {}}>
      {#snippet actions()}
        <a class="btn btn-primary" href={dashboardHref(to.path)} data-sveltekit-reload>Open {to.name}</a>
      {/snippet}
    </DashboardLoadFailed>
  {:else if first}
    <p class="muted" role="status">Opening "{first.name}"…</p>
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
</svelte:element>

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
</style>
