<script lang="ts">
  // Settings › Dashboards › Blocked status checks: every tile whose own status check is On but
  // which is not checked because a dashboard, tab or folder above it is Disabled (or holds a
  // wrong-typed value). Each row has the reports' row actions (ReportRowActions: Locate, Edit…, Open
  // address, Delete); the list is worked out from the dashboards, so an edited or deleted tile's row
  // follows at once (Edit… turning its check Off removes it). When the global
  // setting is Disabled nothing is checked anywhere, and the page says only that. An unknown
  // global value is never guessed.
  import { config, configError, dashboardHref } from '$lib/stores/config';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { listSettings } from '$lib/utils/api';
  import { findBlocked, type BlockedRow } from '$lib/editor/blockedStatusChecks';
  import type { LayoutDashboard } from '$lib/types/layout';
  import { findIn } from '$lib/editor/editorActions';
  import ReportRowActions from './ReportRowActions.svelte';
  import type { ReportTile } from '$lib/editor/reportActions';

  const dashboards = $derived<LayoutDashboard[]>($config?.dashboards ?? []);

  // ---- the global setting: known, or null with a visible error and Retry
  let global = $state<boolean | null>(null);
  let globalError = $state('');
  async function loadGlobal() {
    globalError = '';
    global = null;
    try {
      const { settings } = await listSettings();
      const s = settings?.find((x) => x.key === 'status.checks_enabled');
      if (!s || (s.value !== 'true' && s.value !== 'false')) throw new Error('the server did not list the setting');
      global = s.value === 'true';
    } catch (e) {
      globalError = e instanceof Error && e.message ? e.message : 'the request failed';
    }
  }
  void loadGlobal();

  const rows = $derived(global === true ? findBlocked(dashboards) : []);
  const groups = $derived(
    dashboards.map((d) => ({ d, rows: rows.filter((r) => r.dashboardId === d.id) })).filter((g) => g.rows.length)
  );

  const named = (s: string) => s || '(no name)';
  const where = (d: LayoutDashboard, r: BlockedRow) => [d.name, ...r.path.slice(0, -1)].map(named).join(' › ');
  function blockedByText(r: BlockedRow): string {
    const b = r.blockedBy;
    const what = b.source === 'invalid' ? `invalid setting on ${b.name}` : `${b.source} ${b.name}`;
    return b.more ? `${what} +${b.more} more` : what;
  }

  const reportTile = (d: LayoutDashboard, r: BlockedRow): ReportTile => ({
    id: r.tileId, name: r.path[r.path.length - 1] ?? '', dashboardId: d.id, dashboardPath: d.path,
    dashboardName: d.name, tabId: r.tabId, folderIds: r.folderIds
  });
  const addressOf = (d: LayoutDashboard, r: BlockedRow): string | undefined => {
    const n = findIn(d, r.tileId) as { url?: unknown } | undefined;
    return typeof n?.url === 'string' && n.url ? n.url : undefined;
  };
</script>

<section class="blocked" aria-labelledby="bsc-title" data-testid="blocked-status-checks">
  <h2 id="bsc-title" class="section-title">Blocked status checks</h2>
  <p class="lede">Tiles whose status check is On but which aren't checked, because a dashboard, tab or folder above them is Disabled.</p>
  {#if !$config}
    {#if $configError}
      <!-- Never "Loading…" forever: the error and its Retry are just below (Tiles with their own status rules). -->
      <p class="muted" role="status" data-state="config-failed">Can't be shown: the dashboards didn't load (see below).</p>
    {:else}
      <p class="muted">Loading…</p>
    {/if}
  {:else if global === null}
    {#if globalError}
      <LoadError what="the global setting for status checks" error={globalError} retryLabel="Retry global setting" onretry={loadGlobal} />
    {:else}
      <p class="muted" role="status">Checking…</p>
    {/if}
  {:else if global === false}
    <p class="state" role="status" data-state="global-disabled">
      Status checks are Off in Settings › Global settings, so nothing is checked.
      <a href="/settings/global#status-checks">Settings › Global settings › Status checks</a>
    </p>
  {:else}
    {#if rows.length === 0}
      <p class="state ok" role="status" data-state="none">No blocked status checks.</p>
    {:else}
      {#each groups as g (g.d.id)}
        <div class="group" data-bsc-group={g.d.id}>
          <div class="head">
            <strong>{named(g.d.name)}</strong>
            <a href={dashboardHref(g.d.path)}>Open dashboard</a>
          </div>
          <ul class="rows">
            {#each g.rows as r (r.key)}
              <li class="row" class:warn={r.blockedBy.source === 'invalid'} data-testid="bsc-row" data-key={r.key}>
                <span class="tile">{named(r.path[r.path.length - 1])}</span>
                <span class="where muted">{where(g.d, r)}</span>
                <span class="by">Blocked by {blockedByText(r)}</span>
                <!-- The row actions every report row has (Dead links, Duplicates, Check all links). -->
                <span class="acts"><ReportRowActions tile={reportTile(g.d, r)} address={addressOf(g.d, r)} /></span>
              </li>
            {/each}
          </ul>
        </div>
      {/each}
    {/if}
  {/if}
</section>

<style>
  p { margin: 0.4rem 0; line-height: 1.45; }
  .muted { color: var(--text-secondary); font-size: 0.9rem; }
  .state { padding: 0.6rem 0.8rem; border: 1px solid var(--border); border-left: 3px solid var(--accent); border-radius: 0.4rem; }
  .group { margin: 0.75rem 0; padding: 0.6rem 0.8rem; border: 1px solid var(--border); border-left: 3px solid var(--accent); border-radius: 0.4rem; }
  .head { display: flex; flex-wrap: wrap; gap: 0.5rem 1rem; align-items: baseline; justify-content: space-between; }
  .head a:hover { text-decoration: underline; }
  /* The list is its own size container: the rows lay out by the width they actually get. */
  .rows { list-style: none; margin: 0.5rem 0 0; padding: 0; display: flex; flex-direction: column; gap: 0.4rem; container-type: inline-size; }
  .row { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 2fr) minmax(0, 1.5fr); gap: 0.25rem 0.75rem; align-items: center; }
  /* The actions take their own line under the row's facts, so four buttons never squeeze them. */
  .acts { grid-column: 1 / -1; min-width: 0; }
  .row + .row { border-top: 1px solid var(--border); padding-top: 0.4rem; }
  .row.warn { border-left: 3px solid var(--color-warning, #f59e0b); padding-left: 0.4rem; }
  .tile, .where, .by { min-width: 0; overflow-wrap: anywhere; }
  .tile { font-weight: 500; }
  @container (max-width: 34rem) {
    .row { grid-template-columns: minmax(0, 1fr); }
  }
</style>
