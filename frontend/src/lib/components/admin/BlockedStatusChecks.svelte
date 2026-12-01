<script lang="ts">
  import { errorReason } from '$lib/utils/errors';
  import { formatCount } from '$lib/utils/formatCount';
  import EmptyState from '$lib/components/shared/EmptyState.svelte';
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
  import type { TreeDashboard } from '$lib/types/layout';
  import { isWholeDashboard } from '$lib/types/layout';
  import { findIn } from '$lib/editor/editorActions';
  import ReportRow from '$lib/components/shared/ReportRow.svelte';
  import { reportPath, type ReportTile } from '$lib/editor/reportActions';

  const dashboards = $derived<TreeDashboard[]>(($config?.dashboards ?? []).filter(isWholeDashboard));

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
      globalError = errorReason(e);
    }
  }
  void loadGlobal();

  const rows = $derived(global === true ? findBlocked(dashboards) : []);
  const groups = $derived(
    dashboards.map((d) => ({ d, rows: rows.filter((r) => r.dashboardId === d.id) })).filter((g) => g.rows.length)
  );

  const named = (s: string) => s || '(no name)';
  /** The path line every report row has (reportPath): the dashboard, tab and folders above the tile. */
  const where = (d: TreeDashboard, r: BlockedRow) => reportPath([d.name, ...r.path.slice(0, -1)]);
  function blockedByText(r: BlockedRow): string {
    const b = r.blockedBy;
    const what = b.source === 'invalid' ? `invalid setting on ${b.name}` : `${b.source} ${b.name}`;
    return b.more ? `${what} +${formatCount(b.more)} more` : what;
  }

  const reportTile = (d: TreeDashboard, r: BlockedRow): ReportTile => ({
    id: r.tileId, name: r.path[r.path.length - 1] ?? '', dashboardId: d.id, dashboardPath: d.path,
    dashboardName: d.name, tabId: r.tabId, folderIds: r.folderIds
  });
  const addressOf = (d: TreeDashboard, r: BlockedRow): string | undefined => {
    const n = findIn(d, r.tileId);
    return n && n.kind !== 'folder' && n.link?.url ? n.link.url : undefined;
  };
</script>

<section class="blocked" aria-labelledby="bsc-title" data-testid="blocked-status-checks">
  <h2 id="bsc-title" class="section-title">Blocked status checks</h2>
  <p class="lede">Tiles whose status check is On but which aren't checked, because status checks are Off for a dashboard, tab or folder above them.</p>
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
    <EmptyState data-state="global-disabled">
      Status checks are Off in Settings › Global settings, so nothing is checked.
      <a href="/settings/global#status-checks">Settings › Global settings › Status checks</a>
    </EmptyState>
  {:else}
    {#if rows.length === 0}
      <EmptyState data-state="none" text="No blocked status checks." />
    {:else}
      {#each groups as g (g.d.id)}
        <div class="report-group" data-bsc-group={g.d.id}>
          <div class="head">
            <strong>{named(g.d.name)}</strong>
            <a href={dashboardHref(g.d.path)}>Open dashboard</a>
          </div>
          <ul class="report-rows">
            {#each g.rows as r (r.key)}
              <!-- The row every report has (Dead links, Duplicates, Check all links), with its row actions. -->
              <ReportRow
                name={r.path[r.path.length - 1] ?? ''}
                path={where(g.d, r)}
                tile={reportTile(g.d, r)}
                address={addressOf(g.d, r)}
                warn={r.blockedBy.source === 'invalid'}
                data-testid="bsc-row"
                data-key={r.key}
              >
                <span class="detail by">Blocked by {blockedByText(r)}</span>
              </ReportRow>
            {/each}
          </ul>
        </div>
      {/each}
    {/if}
  {/if}
</section>

<style>
  p { margin: 0.4rem 0; line-height: 1.45; }
  .muted { color: var(--text-secondary); font-size: var(--font-small); }
  .head { display: flex; flex-wrap: wrap; gap: 0.5rem 1rem; align-items: baseline; justify-content: space-between; }
</style>
