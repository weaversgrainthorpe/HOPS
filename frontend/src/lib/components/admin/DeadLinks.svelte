<script lang="ts">
  // Settings › Dashboards: tiles whose status check has failed without a break for longer than
  // Settings › Global settings › Status checks › "Treat a link as dead after". Each row has the reports' row
  // actions (ReportRowActions): Locate, Edit… (fix the address), Open address and Delete. A deleted
  // row goes at once; an edited one is reloaded, and a changed address says it stays listed until its
  // next status check answers (the failure history is the tile's, not the address's).
  // Never a bare empty list: it says when checks are off everywhere, when nothing is checked, and how far back
  // the failure history goes. "Check all links now" (CheckAllLinks) tests every link tile once, on demand.
  import { onMount } from 'svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { getDeadLinks, type DeadLinksReport } from '$lib/utils/api';
  import { formatHours, failingFor } from '$lib/utils/hoursDays';
  import CheckAllLinks from './CheckAllLinks.svelte';
  import ReportRowActions, { type RowChange } from './ReportRowActions.svelte';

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
      loadError = e instanceof Error ? e.message : 'request failed';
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
      const was = c.before.url ?? '';
      const now = c.after.url ?? '';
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

  const fmtDate = (iso: string) => {
    const d = new Date(iso);
    return Number.isNaN(d.getTime()) ? iso : d.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
  };
  const fmtDay = (iso: string) => {
    const d = new Date(iso);
    return Number.isNaN(d.getTime()) ? iso : d.toLocaleDateString(undefined, { dateStyle: 'medium' });
  };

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
    <p class="error" role="alert">
      Couldn't load the dead-link report: {loadError}.
      <ActionButton action="retry" small onclick={() => load()} />
    </p>
  {:else if report}
    {#if !report.checksEnabled && report.checkedTiles === 0}
      <!-- Global Off is only the default: a dashboard, tab, folder or tile set to On is still
           checked, so "turned off" is said only when nothing is checked at all. -->
      <p class="state" role="status" data-state="checks-off">
        Status checks are turned off in Settings › Global settings, and no dashboard, tab, folder or tile turns
        them on, so HOPS isn't watching for dead links. Turn them on in
        <a href="/settings/global#status-checks">Settings › Global settings › Status checks</a>, or set a
        dashboard, tab, folder or tile to On.
      </p>
    {:else if report.checkedTiles === 0}
      <p class="state" role="status" data-state="none-checked">
        No tiles have status checks turned on, so there's nothing to watch. Set "Status checks" to On
        for a tile (or for a whole dashboard, tab or folder) to have it watched, or use Check all links now to test
        every link tile once.
      </p>
    {:else if report.links.length === 0}
      <p class="state ok" role="status" data-state="none-dead">
        No dead links among the {report.checkedTiles === 1 ? '1 tile' : `${report.checkedTiles} tiles`} with a status check on.
        Tiles without a status check aren't watched — use Check all links now to test them all.
      </p>
    {:else}
      <ul class="rows">
        {#each report.links as l (l.id)}
          <li class="row" data-dead-link={l.id}>
            <div class="what">
              <div class="name">{l.name || '(no name)'}</div>
              <div class="path">{l.path.join(' › ')}</div>
              <div class="url"><code>{l.url}</code></div>
              <div class="since">
                Failing since {fmtDate(l.failingSince)} — for {failingFor(l.failingSince)}
              </div>
              {#if l.lastError}<div class="err">Last error: {l.lastError}</div>{/if}
              {#if rowNote[l.id]}<div class="changed" role="status" data-row-changed>{rowNote[l.id]}</div>{/if}
            </div>
            <ReportRowActions tile={l} address={l.url} onchanged={changed} />
          </li>
        {/each}
      </ul>
    {/if}
    {#if (report.checksEnabled || report.checkedTiles > 0) && report.historyStartedAt}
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
    font-size: 0.9rem;
  }
  .error {
    color: var(--color-error, #ef4444);
  }
  .state {
    padding: 0.6rem 0.8rem;
    border: 1px solid var(--border);
    border-left: 3px solid var(--accent);
    border-radius: 0.4rem;
  }
  .rows {
    list-style: none;
    margin: 0.5rem 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
    justify-content: space-between;
    padding: 0.6rem 0.8rem;
    border: 1px solid var(--border);
    border-left: 3px solid var(--color-error, #ef4444);
    border-radius: 0.4rem;
  }
  .what {
    min-width: 0;
    flex: 1 1 18rem;
  }
  .name {
    font-weight: 600;
  }
  .path,
  .since,
  .err {
    color: var(--text-secondary);
    font-size: 0.85rem;
  }
  .url code {
    font-size: 0.8rem;
    overflow-wrap: anywhere;
  }
  .changed {
    font-size: 0.85rem;
    color: var(--color-warning);
    overflow-wrap: anywhere;
  }
</style>
