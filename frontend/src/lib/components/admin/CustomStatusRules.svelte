<script lang="ts">
  // Settings › Dashboards › Blocked status checks, second section: every tile (any depth) with at
  // least one of its own status rules. A report only: each row opens the tile on its dashboard.
  import { config, configError, dashboardHref, loadConfig } from '$lib/stores/config';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { findCustomRules, type CustomRulesRow } from '$lib/editor/customStatusRules';
  import type { LayoutDashboard } from '$lib/types/layout';
  import { showOnDashboard } from '$lib/utils/showIt';

  const dashboards = $derived<LayoutDashboard[]>($config?.dashboards ?? []);
  const rows = $derived(findCustomRules(dashboards));
  const groups = $derived(
    dashboards.map((d) => ({ d, rows: rows.filter((r) => r.dashboardId === d.id) })).filter((g) => g.rows.length)
  );

  const named = (s: string) => s || '(no name)';
  const where = (d: LayoutDashboard, r: CustomRulesRow) => [d.name, ...r.path.slice(0, -1)].map(named).join(' › ');
  function rulesText(r: CustomRulesRow): string {
    const out: string[] = [];
    if (r.timeoutSeconds !== undefined) out.push(`Timeout ${r.timeoutSeconds} s`);
    if (r.upCodes !== undefined) out.push(`Counts as up: ${r.upCodes}`);
    if (r.mustContain !== undefined) out.push(`Must contain: "${r.mustContain}"`);
    return out.join(' · ');
  }
  function show(d: LayoutDashboard, r: CustomRulesRow) {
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
    <p class="state ok" role="status" data-state="none">No tile has its own status rules.</p>
  {:else}
    {#each groups as g (g.d.id)}
      <div class="group" data-csr-group={g.d.id}>
        <div class="head">
          <strong>{named(g.d.name)}</strong>
          <a href={dashboardHref(g.d.path)}>Open dashboard</a>
        </div>
        <ul class="rows">
          {#each g.rows as r (r.key)}
            <li class="row" data-testid="csr-row" data-key={r.key}>
              <span class="tile">
                <button type="button" class="link" onclick={() => show(g.d, r)}>{named(r.path[r.path.length - 1])}</button>
              </span>
              <span class="where muted">{where(g.d, r)}</span>
              <span class="rules">
                {rulesText(r)}
                {#if !r.checkIsOn}<span class="off">Check is off</span>{/if}
              </span>
            </li>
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
  .muted { color: var(--text-secondary); font-size: 0.9rem; }
  .state { padding: 0.6rem 0.8rem; border: 1px solid var(--border); border-left: 3px solid var(--accent); border-radius: 0.4rem; }
  .group { margin: 0.75rem 0; padding: 0.6rem 0.8rem; border: 1px solid var(--border); border-left: 3px solid var(--accent); border-radius: 0.4rem; }
  .head { display: flex; flex-wrap: wrap; gap: 0.5rem 1rem; align-items: baseline; justify-content: space-between; }
  .head a:hover { text-decoration: underline; }
  .rows { list-style: none; margin: 0.5rem 0 0; padding: 0; display: flex; flex-direction: column; gap: 0.4rem; container-type: inline-size; }
  .row { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 2fr) minmax(0, 1.5fr); gap: 0.25rem 0.75rem; align-items: baseline; }
  .tile, .where, .rules { min-width: 0; overflow-wrap: anywhere; }
  .off { margin-left: 0.4rem; padding: 0 0.4rem; border: 1px solid var(--color-warning, #f59e0b); border-radius: 0.3rem; font-size: 0.85rem; }
  .link { background: none; border: 0; padding: 0; color: var(--accent); cursor: pointer; text-align: left; font: inherit; overflow-wrap: anywhere; }
  .link:hover { text-decoration: underline; }
  @container (max-width: 34rem) {
    .row { grid-template-columns: minmax(0, 1fr); }
  }
</style>
