<script lang="ts">
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import EmptyState from '#lib/components/shared/EmptyState.svelte';
  import { named } from '#lib/utils/untitled.ts';
  import { bigAmount } from '#lib/settings/units.ts';
  // Settings › Dashboards › Blocked status checks, second section: every tile (any depth) with at
  // least one of its own status rules. A report only: each row opens the tile on its dashboard.
  import { config, configError, dashboardHref, loadConfig } from '#lib/stores/config.ts';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import { findCustomRules, type CustomRulesRow } from '#lib/editor/customStatusRules.ts';
  import type { TreeDashboard } from '#lib/types/layout.ts';
  import { isWholeDashboard } from '#lib/types/layout.ts';
  import { showOnDashboard } from '#lib/utils/showIt.ts';
  import ReportRow from '#lib/components/shared/ReportRow.svelte';
  import { reportPath, type ReportTile } from '#lib/editor/reportActions.ts';

  const dashboards = $derived<TreeDashboard[]>(($config?.dashboards ?? []).filter(isWholeDashboard));
  const rows = $derived(findCustomRules(dashboards));
  const groups = $derived(
    dashboards.map((d) => ({ d, rows: rows.filter((r) => r.dashboardId === d.id) })).filter((g) => g.rows.length)
  );

  const where = (d: TreeDashboard, r: CustomRulesRow) => reportPath([d.name, ...r.path.slice(0, -1)]);
  /** The tile, for its icon on the row. */
  const reportTile = (d: TreeDashboard, r: CustomRulesRow): ReportTile => ({
    id: r.tileId, name: r.path[r.path.length - 1] ?? '', dashboardId: d.id, dashboardPath: d.path,
    dashboardName: d.name, tabId: r.tabId, folderIds: r.folderIds
  });
  function rulesText(r: CustomRulesRow): string {
    const out: string[] = [];
    if (r.timeoutSeconds !== undefined) out.push(`Waits ${bigAmount('second', r.timeoutSeconds)} for an answer`);
    if (r.upCodes !== undefined) out.push(`Only these answer codes: ${r.upCodes}`);
    if (r.mustContain !== undefined) out.push(`Must contain: "${r.mustContain}"`);
    return out.join(' · ');
  }
  function show(d: TreeDashboard, r: CustomRulesRow) {
    showOnDashboard({
      kind: 'tile', id: r.tileId, dashboardId: d.id, dashboardPath: d.path,
      dashboardName: d.name, tabId: r.tabId, folderIds: r.folderIds
    });
  }
</script>

<section class="custom" aria-labelledby="csr-title" data-testid="custom-status-rules">
  <h3 id="csr-title" class="sub-title">Tiles with their own status rules</h3>
  {#if !$config}
    {#if $configError}
      <LoadError what="the dashboards" error={$configError} onretry={() => loadConfig()} />
    {:else}
      <p class="muted">Loading…</p>
    {/if}
  {:else if rows.length === 0}
    <EmptyState data-state="none" text="No tile has its own status rules." />
  {:else}
    {#each groups as g (g.d.id)}
      <div class="report-group" data-csr-group={g.d.id}>
        <div class="head">
          <strong>{named(g.d.name)}</strong>
          <a href={dashboardHref(g.d.path)}>Open dashboard</a>
        </div>
        <ul class="report-rows">
          {#each g.rows as r (r.key)}
            <!-- THE report row (Task 54). A report only: its one button is Locate, as the other rows'. -->
            <ReportRow
              name={r.path[r.path.length - 1] ?? ''}
              path={where(g.d, r)}
              tile={reportTile(g.d, r)}
              data-testid="csr-row"
              data-key={r.key}
            >
              <span class="detail rules">
                {rulesText(r)}
                {#if !r.checkIsOn}<span class="off">Check is off</span>{/if}
              </span>
              {#snippet actions()}
                <ActionButton action="locate" ariaLabel={`Locate ${named(r.path[r.path.length - 1])}`} onclick={() => show(g.d, r)} />
              {/snippet}
            </ReportRow>
          {/each}
        </ul>
      </div>
    {/each}
  {/if}
</section>

<style>
  /* A section of the Blocked status checks page, under its list. */
  .custom { margin-top: 1.75rem; }
  p { margin: 0.4rem 0; line-height: 1.45; }
  .muted { color: var(--text-secondary); font-size: var(--font-small); }
  .head { display: flex; flex-wrap: wrap; gap: 0.5rem 1rem; align-items: baseline; justify-content: space-between; }
  .off { margin-left: 0.4rem; padding: 0 0.4rem; border: 1px solid var(--color-warning); border-radius: 0.3rem; font-size: var(--font-small); }
</style>
