<script lang="ts">
  import { formatDate, dateStyle, durationSince, isKnownTime } from '#lib/utils/dateTime.ts';
  import EmptyState from '#lib/components/shared/EmptyState.svelte';
  import { errorReason } from '#lib/utils/errors.ts';
  // Settings › Dashboards: tiles whose status check has failed without a break for longer than
  // Settings › Global settings › Status checks › "Treat a link as dead after". Each row has the reports' row
  // actions (ReportRowActions): Locate, Edit… (fix the address), Open address and Delete. A deleted
  // row goes at once; an edited one is reloaded, and a changed address says it stays listed until its
  // next status check answers (the failure history is the tile's, not the address's).
  // Never a bare empty list: it says when checks are off everywhere, when nothing is checked, and how far back the failure history goes. "Check all links now"
  // (CheckAllLinks) tests every link tile once, on demand.
  import { onMount } from 'svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import { getDeadLinks, type DeadLinksReport } from '#lib/utils/api.ts';
  import { formatHours } from '#lib/utils/hoursDays.ts';
  import CheckAllLinks from './CheckAllLinks.svelte';
  import type { RowChange } from './ReportRowActions.svelte';
  import ReportRow from '#lib/components/shared/ReportRow.svelte';
  import { reportPath } from '#lib/editor/reportActions.ts';
  import { config } from '#lib/stores/config.ts';
  import { findBlocked } from '#lib/editor/blockedStatusChecks.ts';
  import { formatCount } from '#lib/utils/formatCount.ts';

  /** Tiles set to On that a dashboard, tab or folder set to Off stops: "nothing is checked" is then not for want of a tile that is On. */
  const blocked = $derived(findBlocked(($config?.dashboards ?? []).filter((d) => d.partial !== true)).length);

  let report = $state<DeadLinksReport | null>(null);
  let loadError = $state('');
  let loading = $state(true);

  /** `quiet`: after a row's Edit… or Delete, the list stays up while it reloads (a failure is said, never a stale list kept silently). */
  async function load(quiet = false) {
    if (!quiet) loading = true;
    loadError = '';
    try {
      report = await getDeadLinks();
    } catch (e) {
      report = null;
      loadError = errorReason(e);
    } finally {
      loading = false;
    }
  }

  /** Per row: what changed and what it means (an address fixed here is checked again later, not now). */
  let rowNote = $state<Record<string, string>>({});
  /** A row's change: the row follows at once, then the list is reloaded from the server (a failure is said). */
  async function changed(c: RowChange) {
    if (report && c.kind === 'deleted') report = { ...report, links: report.links.filter((l) => l.id !== c.id) };
    if (c.kind === 'edited') {
      const was = c.before.link?.url ?? '';
      const now = c.after.link?.url ?? '';
      rowNote = {
        ...rowNote,
        [c.id]: now !== was ? `Address changed to ${now || '(none)'}. It stays listed until its next status check answers.` : ''
      };
    }
    // 'gone' and 'conflict' too: the dashboards changed elsewhere, so the server's list is read again.
    await load(true);
    // A failed read must not be reported as an up-to-date list (the row says so instead).
    if (loadError) throw new Error(loadError);
  }
  onMount(() => void load());

  const fmtDate = (iso: string) => formatDate(iso, 'dateTime', $dateStyle);
  const fmtDay = (iso: string) => formatDate(iso, 'date', $dateStyle);

</script>

<section class="dead" aria-labelledby="dead-links-title" data-testid="dead-links">
  <h2 id="dead-links-title" class="section-title">Dead links</h2>
  <!-- The time is the report's own; until it has loaded, where it is set. -->
  <p class="lede">
    Tiles whose status check has failed without a break for more than
    {#if report}<strong>{formatHours(report.thresholdHours)}</strong>{:else}the time set in Global settings{/if}
    (<a href="/settings/global#status-checks">change</a>). Locate shows a tile on its dashboard, Edit… fixes its
    address or turns its status check off, and Delete removes it.
  </p>
  <!-- Watch these changes how many tiles are watched: the report below is reloaded, never left stale. -->
  <CheckAllLinks onwatched={load} />
  {#if loading}
    <p class="muted">Loading…</p>
  {:else if loadError}
    <LoadError what="the dead-link report" error={loadError} onretry={() => load()} />
  {:else if report}
    {#if !report.checksEnabled}
      <!-- The gate rule (store.decideCheck): Off in Global settings stops every tile, whatever a dashboard, tab,
           folder or tile says, so turning it on there is the only way. -->
      <EmptyState data-state="checks-off">
        Status checks are turned off, so HOPS isn't watching any tile for dead links. To turn them on, set Check
        whether tiles are up to On in <a href="/settings/global#status-checks">Settings › Global settings › Status checks</a>.
      </EmptyState>
    {:else if report.checkedTiles === 0}
      <!-- A dashboard, tab or folder is only a gate: On watches nothing unless the tile is On, Off stops its tiles. -->
      <EmptyState data-state="none-checked">
        {#if blocked > 0}
          No tile is being checked, so HOPS isn't watching any tile for dead links. {blocked === 1
            ? '1 tile has its status check on, but its dashboard, tab or folder is set to Off, which stops it'
            : `${formatCount(blocked)} tiles have their status check on, but their dashboard, tab or folder is set to Off, which stops them`}.
          To see and change {blocked === 1 ? 'it' : 'them'}, open
          <a href="/settings/dashboards/blocked-status-checks">Settings › Dashboards › Blocked status checks</a>.
        {:else}
          No tile has its status check on, so HOPS isn't watching any tile for dead links. To watch one, edit the tile
          and set Status check to On; a dashboard, tab or folder set to Off stops the tiles in it.
        {/if}
        Check all links now tests every link tile once.
      </EmptyState>
    {:else if report.links.length === 0}
      <EmptyState data-state="none-dead">
        No dead links among the {report.checkedTiles === 1 ? '1 tile' : `${report.checkedTiles} tiles`} with a status check on.
        Tiles without a status check aren't watched — use Check all links now to test them all.
      </EmptyState>
    {:else}
      <div class="report-group">
        <ul class="report-rows" aria-label="Dead links">
          {#each report.links as l (l.id)}
            <ReportRow name={l.name} path={reportPath(l.path)} tile={l} address={l.url} onchanged={changed} data-dead-link={l.id}>
              <span class="detail"><code>{l.url}</code></span>
              {#if isKnownTime(l.failingSince)}
                <span class="detail since">Failing since {fmtDate(l.failingSince)} — for {durationSince(l.failingSince)}</span>
              {:else}
                <span class="detail since">Failing since: unknown (HOPS couldn't read when it started failing)</span>
              {/if}
              {#if l.lastError}<span class="detail">Last error: {l.lastError}</span>{/if}
              {#if rowNote[l.id]}<span class="note" role="status" data-row-changed>{rowNote[l.id]}</span>{/if}
            </ReportRow>
          {/each}
        </ul>
      </div>
    {/if}
    {#if report.checksEnabled && isKnownTime(report.historyStartedAt)}
      <!-- An unknown start is left out: "started on an unknown time" says nothing useful. -->
      <p class="muted" data-state="history">
        Failure history started on {fmtDay(report.historyStartedAt)}, so a failure older than that may be longer than shown.
      </p>
    {/if}
  {/if}
</section>

<style>
  p {
    margin: 0.4rem 0;
    line-height: 1.45;
  }
  .muted {
    color: var(--text-secondary);
    font-size: var(--font-small);
  }
</style>
