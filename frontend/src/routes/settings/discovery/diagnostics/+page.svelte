<script lang="ts">
  // Settings › Discovery › Diagnostics (phase 3.7b): worked out from the latest scan, the only one HOPS keeps, in one
  // read (GET /api/discovery/scan/diagnostics). A read that fails is the page's can't-load with Retry, never an empty
  // list; no scan is said as no scan.
  import { countWords, formatCount } from '#lib/utils/formatCount.ts';
  import { formatDate, dateStyle } from '#lib/utils/dateTime.ts';
  import { onMount, tick } from 'svelte';
  import { page } from '$app/state';
  import { goto } from '$app/navigation';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import EmptyState from '#lib/components/shared/EmptyState.svelte';
  import NoScanYet from '#lib/components/settings/NoScanYet.svelte';
  import { errorReason, withLead, endSentence } from '#lib/utils/errors.ts';
  import { isAuthenticated, waitForAuthChecked } from '#lib/stores/auth.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { getDiagnostics, createDetector, type DiagnosticsAnswer, type ShownResult, type LeftOut } from '#lib/utils/api.ts';
  import DetectorEditModal from '#lib/components/admin/DetectorEditModal.svelte';
  import { detectorSeedFor, detectorCreatedText } from '#lib/settings/discoveryRowTile.ts';
  import DiscoveryRowIcon from '#lib/components/admin/DiscoveryRowIcon.svelte';
  import { LATEST_SCAN_PAGE } from '#lib/settings/fileSites.ts';
  import type { DetectorSave } from '#lib/generated/wire.ts';
  import type { DetectorSeed } from '#lib/settings/detectorPatterns.ts';

  let answer = $state<DiagnosticsAnswer | null>(null);
  const scan = $derived(answer?.scan ?? null);
  const fileCheck = $derived(scan?.source === 'file');
  // Folded until clicked; open when the page is opened at #not-listed (a scan's results page links there).
  let notListedOpen = $state(false);
  let loading = $state(true);
  let loadError = $state('');
  let bootstrapSeed = $state<DetectorSeed | null>(null);
  /** The rows whose held page icon didn't load (HOPS no longer had it when the picture was asked for). */
  let iconsNotLoaded = $state<number[]>([]);

  const summary = $derived(answer?.summary ?? []);
  const unidentified = $derived(answer?.unidentified ?? []);
  const leftOut = $derived(scan?.leftOut ?? []);
  /** The detectors that matched, and the results no detector made (each row's name says what those are; Task 7.26). */
  const matched = $derived(summary.filter((s) => !s.noDetector));
  const totalDetections = $derived(matched.reduce((sum, s) => sum + s.count, 0));
  const withoutDetector = $derived(summary.reduce((sum, s) => sum + (s.noDetector ? s.count : 0), 0));

  /** A file's site's path ("/grafana/"), shown under its address: two sites behind one proxy differ by it. */
  function leftOutPath(l: LeftOut): string {
    return l.path && l.path !== '/' ? l.path : '';
  }

  onMount(async () => {
    await waitForAuthChecked();
    if (!$isAuthenticated) {
      goto('/settings', { replace: true }); // logged out: Settings asks for the password in place
      return;
    }
    await refresh();
    // Opened from a scan's out-of-time warning (Task 119), or a check's skipped note (Task 126): that
    // part, in view.
    if (page.url.hash === '#out-of-time' || page.url.hash === '#skipped') {
      await tick();
      document.getElementById(page.url.hash.slice(1))?.scrollIntoView({ block: 'start' });
    }
    if (page.url.hash === '#not-listed' && scan) {
      notListedOpen = true;
      await tick();
      document.getElementById('not-listed')?.scrollIntoView({ block: 'start' });
    }
  });

  async function refresh() {
    loading = true;
    loadError = '';
    try {
      answer = await getDiagnostics();
      iconsNotLoaded = [];
    } catch (e) {
      answer = null;
      loadError = errorReason(e);
    } finally {
      loading = false;
    }
  }

  /**
   * Create detector: the form filled in from the row (the scan's page does the same), offering the site's own icon
   * when HOPS holds it; a site whose icon can't be offered says why in the form.
   */
  async function createFromResult(r: ShownResult) {
    bootstrapSeed = await detectorSeedFor(r);
  }

  async function handleBootstrapSave(input: DetectorSave) {
    try {
      await createDetector(input);
      bootstrapSeed = null;
      toast.success(detectorCreatedText(input.name));
      // Don't refresh the diagnostics list — the new detector won't
      // affect already-saved rows. Admin re-scans to see it in action.
    } catch (e) {
      toast.error(withLead("Couldn't create the detector", errorReason(e)));
    }
  }

  const fmtTime = (ts?: string) => formatDate(ts, 'dateTime', $dateStyle);
  /** A Listen only scan opens no web page, so nothing here says that it found none. */
  const listenOnly = $derived(scan?.intensity === 'passive');
  const scanWord = $derived(fileCheck ? 'check' : 'scan');
  /** The scan's state (review 3.7b M1): what a scan that didn't finish found is never said as all there is. */
  const running = $derived(scan?.state === 'running');
  const stopped = $derived(scan?.state === 'failed' || scan?.state === 'cancelled');
  /** Said with the counts of a scan that hasn't finished, or never did: they are only part of what is there. */
  const partway = $derived(
    !scan || scan.state === 'complete' ? ''
      : running ? `The ${scanWord} is still running, so this is only what it has found so far.`
      : scan.state === 'cancelled' ? `The ${scanWord} was cancelled before it finished, so this is only what it found before then.`
      : `The ${scanWord} didn't finish, so this is only what it found before it stopped.`
  );
  /** Which scan a section is from: its start, and what it covered; and that it is partway, when it is. */
  const fromWhat = $derived(
    (!scan ? '' : fileCheck ? `From the check of your file of ${fmtTime(scan.startedAt)}.` : `From the scan of ${fmtTime(scan.startedAt)}${scan.ranges ? ` (${scan.ranges})` : ''}.`) +
      (partway ? ` ${partway}` : '')
  );
  /** Unrecognised services, when there are none: by the scan's state and whether a detector matched any web page at all
   *  (a device that announced itself is no web page HOPS opened). */
  const noneUnrecognised = $derived(
    listenOnly ? "A Listen only scan doesn't look for web pages, so there is nothing to recognise. To find web pages, click New scan on Settings › Discovery and choose Light or Thorough."
    : running
      ? matched.length === 0 ? `The ${scanWord} hasn't found any web pages yet. Reload the page in a moment to see what it has found.`
        : `So far, every web page the ${scanWord} has found matched a detector. Reload the page in a moment to see more.`
      : stopped
        ? matched.length === 0 ? `The ${scanWord} stopped before it found any web pages, so there is nothing to recognise.`
          : `Every web page the ${scanWord} found before it stopped matched a detector. It didn't finish, so it may have missed some.`
        : matched.length === 0 ? `Your latest ${scanWord} has no web pages in its results, so there is nothing to recognise.`
          : `Every web page in your latest ${scanWord} matched a detector. If a scan finds an app HOPS doesn't recognise yet, it is listed here, where you can turn it into a new detector.`
  );
</script>

<div class="page">
  <header class="section-header">
    <h2 class="section-title">Diagnostics</h2>
  </header>

  <p class="lede">
    Everything here is from your latest scan or file check, the only one HOPS keeps. <b>Detection summary</b> shows which detectors
    matched in it — to check HOPS recognises what you expect. <b>Unrecognised services</b> lists web pages no detector
    matched; click <b>Create detector</b> on a row to start a new detector from what HOPS saw.
    <b>This computer's gateway</b> says what the scan found on it (it is usually your router). If the scan ran out of
    time on a machine, or a port stopped answering, <b>Ran out of time or stopped answering</b> names it and says
    what HOPS couldn't finish. For a check of your file, <b>Addresses from your file</b> points to where every
    address of it went. <b>Not listed</b> shows the addresses that answered a network scan but aren't web pages you
    can open, and why: click it to open it.
  </p>
  <p class="lede-aside">
    <b>A note about titles:</b> some services (Uptime Kuma is the classic)
    send you to another page when you open their address. HOPS follows
    them, so the title you see below is from the page the service lands
    on — not whatever was at the first address. So a row labelled "Dashboard" might be a service whose home page
    opens another page first.
  </p>

  {#if loading}
    <p class="muted">Loading…</p>
  {:else if loadError}
    <LoadError what="the diagnostics" error={loadError} onretry={refresh} />
  {:else if !scan}
    <NoScanYet elsewhere />
  {:else}
    {#each answer?.problems ?? [] as problem, i (i)}
      <div class="alert-error notice" role="alert" data-testid="diagnostics-problem">{problem}</div>
    {/each}
    {#if scan.state === 'failed'}
      <!-- Why the scan stopped, in the scan page's words and look (review 3.7b M1). -->
      <div class="alert-error notice" role="alert" data-testid="scan-failed">{endSentence(scan.failureWords || `Couldn't finish the ${scanWord}`)}</div>
    {/if}

    <!-- Section 1: Detection summary -->
    <section class="section">
      <h3 class="sub-title">Detection summary</h3>
      {#if summary.length === 0}
        {#if scan.state === 'cancelled'}
          <!-- The scan page's words for a cancelled scan with nothing found (review 3.7b M1). -->
          <EmptyState icon="mdi:cancel" data-testid="no-results">
            {#if fileCheck}
              Check cancelled before any site answered. To check again, give HOPS the file again on <a href="/settings/discovery/file">Settings › Discovery › Sites from a file</a>.
            {:else}
              Scan cancelled before any services were found. To scan again, click <b>New scan</b> on <a href="/settings/discovery">Settings › Discovery</a>.
            {/if}
          </EmptyState>
        {:else if scan.state === 'failed'}
          <!-- Under the red line saying why, as on the scan page. -->
          <EmptyState icon="mdi:alert-circle-outline" data-testid="no-results" text={`The ${scanWord} stopped before it found anything.`} />
        {:else}
        <EmptyState icon="mdi:radar" data-testid="no-results">
          {#if listenOnly && scan.state === 'running'}
            The scan hasn't found anything yet. Reload the page in a moment to see what it has found.
          {:else if listenOnly}
            A Listen only scan doesn't look for web pages, so no detector matched anything. To find web pages, click
            <b>New scan</b> on <a href="/settings/discovery">Settings › Discovery</a> and choose Light or Thorough.
          {:else if scan.state === 'running'}
            The {fileCheck ? 'check' : 'scan'} hasn't found any web pages yet. Reload the page in a moment to see what it has found.
          {:else}
            Your latest {fileCheck ? 'check' : 'scan'} has no web pages in its results, so no detector matched anything. If you expected
            some, see what it found on <a href={LATEST_SCAN_PAGE}>Settings › Discovery</a>.
          {/if}
        </EmptyState>
        {/if}
      {:else}
        <p class="count">
          {fromWhat}
          {#if matched.length > 0}{formatCount(totalDetections)} total detection{totalDetections === 1 ? '' : 's'} across {countWords(matched.length, 'distinct detector')}.{/if}
          {#if withoutDetector > 0}{countWords(withoutDetector, 'result')} {withoutDetector === 1 ? 'has' : 'have'} no detector.{/if}
        </p>
        <div class="table-scroll"><table class="data-table summary">
          <thead>
            <tr>
              <th>Detector</th>
              <th>Detections</th>
              <th>Devices</th>
            </tr>
          </thead>
          <tbody>
            {#each summary as s (s.detector)}
              <tr>
                <td>{s.name}</td>
                <td class="num">{formatCount(s.count)}</td>
                <td class="num">{formatCount(s.hosts)}</td>
              </tr>
            {/each}
          </tbody>
        </table></div>
      {/if}
    </section>

    <!-- Section 2: Unidentified services -->
    <section class="section">
      <h3 class="sub-title">Unrecognised services</h3>
      {#if unidentified.length === 0}
        <EmptyState icon={scan.state === 'complete' && matched.length > 0 ? 'mdi:check-circle-outline' : 'mdi:radar'}
          data-testid="none-unrecognised" text={noneUnrecognised} />
      {:else}
        <p class="count">{countWords(unidentified.length, 'unrecognised service')} in your latest {scanWord}.{partway ? ` ${partway}` : ''}</p>
        <div class="table-scroll"><table class="data-table diag">
      <thead>
        <tr>
          <th>Icon</th>
          <th>Address</th>
          <th>Port</th>
          <th>Title / suggested name</th>
          <th>Web server</th>
          <th>Answer code</th>
          <th class="actions-col"></th>
        </tr>
      </thead>
      <tbody>
        {#each unidentified as r (r.id)}
          <tr>
            <!-- The icon the scan's page shows for the row: the same cell. -->
            <DiscoveryRowIcon row={r} icons={scan?.icons ?? []} notLoaded={iconsNotLoaded.includes(r.id)}
              onNotLoaded={() => (iconsNotLoaded = [...iconsNotLoaded, r.id])} />
            <td>
              <div class="mono">{r.host}</div>
              {#if r.hostName}
                <div class="hostname mono">{r.hostName}</div>
              {/if}
            </td>
            <td class="mono">{r.port}</td>
            <td>{r.name || '—'}</td>
            <td class="mono small">{r.server || '—'}</td>
            <td class="mono small">{r.httpCode ? r.httpCode : '—'}</td>
            <td class="actions">
              <ActionButton action="create" small label="Create detector" title="Create a detector from this row" onclick={() => createFromResult(r)} />
            </td>
          </tr>
        {/each}
      </tbody>
    </table></div>
      {/if}
    </section>

    <!-- Section 3: this computer's gateway, usually the router (Task 116). A file check has none. -->
    {#if !fileCheck}
      <section class="section" id="gateway" data-testid="gateway">
        <h3 class="sub-title">This computer's gateway</h3>
        {#if (answer?.gatewayLines ?? []).length === 0}
          <EmptyState icon="mdi:radar" data-testid="gateway-missing">
            {answer?.gatewayMissing || "HOPS has no record of what this scan did with this computer's gateway."}
            {#if scan.state !== 'running'}
              To check it, click <b>New scan</b> on <a href="/settings/discovery">Settings › Discovery</a>.
            {/if}
          </EmptyState>
        {:else}
          <p class="count">{fromWhat}</p>
          {#each answer?.gatewayLines ?? [] as line, i (i)}
            <p class="gateway-line">{line}</p>
          {/each}
        {/if}
      </section>
    {/if}

    <!-- Section 3b: the machines the scan ran out of time on, or whose ports stopped answering (Task 119); shown
         only when there are any (the scan's warning links here in words). -->
    {#if !fileCheck && (answer?.slowHostLines ?? []).length > 0}
      <section class="section" id="out-of-time" data-testid="out-of-time">
        <h3 class="sub-title">Ran out of time or stopped answering</h3>
        <p class="count">{fromWhat}</p>
        {#each answer?.slowHostLines ?? [] as h (h.host)}
          <div class="slow-host" data-testid="slow-host">
            {#each h.lines as line, i (i)}
              <p class="gateway-line">{line}</p>
            {/each}
          </div>
        {/each}
      </section>
    {/if}

    <!-- A check of your file (Task 142): its results page lists every address of the file in a group
         with why, so this page only points there. -->
    {#if fileCheck}
      <section class="section" id="skipped" data-testid="skipped">
        <h3 class="sub-title">Addresses from your file</h3>
        <p class="gateway-line">
          The check's results on <a href={LATEST_SCAN_PAGE}>Settings › Discovery</a> list every address
          of your file: the ones that became results, and the rest in groups that say why.
        </p>
      </section>
    {/if}

    <!-- Section 4: answered, but not a web page (Task 114): folded, with its count. Only a network scan fills it: for a
         file check it has no count and says where that check's own addresses are, never "nothing left out" (Task 7.26). -->
    <section class="section" id="not-listed">
      <details class="not-listed" bind:open={notListedOpen} data-testid="not-listed">
        {#if fileCheck && leftOut.length === 0}
        <summary><h3 class="sub-title">Not listed</h3></summary>
        <p class="gateway-line">
          This list is only for network scans. A check of your file lists the addresses that didn't become results on
          <a href={LATEST_SCAN_PAGE}>Settings › Discovery</a>, in groups that say why.
        </p>
        {:else}
        <summary><h3 class="sub-title">Not listed ({formatCount(leftOut.length)})</h3></summary>
        <p class="count">
          {fromWhat}
          {#if leftOut.length > 0}
            {countWords(leftOut.length, 'address', 'addresses')} answered, but not with a web page you
            can open, so Discovery didn't list {leftOut.length === 1 ? 'it' : 'them'}.
          {/if}
        </p>
        {#if leftOut.length === 0}
          {#if scan.state === 'complete'}
            <EmptyState icon="mdi:check-circle-outline" data-testid="nothing-left-out">
              Nothing was left out of this scan: everything that answered was a web page you can open.
            </EmptyState>
          {:else}
            <!-- The line above says the scan is partway; this says only what is known so far. -->
            <EmptyState icon="mdi:radar" data-testid="nothing-left-out"
              text={`Nothing that answered ${running ? 'so far' : 'before it stopped'} was left out.`} />
          {/if}
        {:else}
          <div class="table-scroll"><table class="data-table diag left-out">
            <thead>
              <tr>
                <th>Address</th>
                <th>Port</th>
                <th>Why it isn't listed</th>
              </tr>
            </thead>
            <tbody>
              {#each leftOut as l, i (i)}
                <tr>
                  <td>
                    <div class="mono">{l.host}</div>
                    {#if l.hostName && l.hostName !== l.host}
                      <div class="hostname mono">{l.hostName}</div>
                    {/if}
                    {#if leftOutPath(l)}
                      <div class="hostname mono">{leftOutPath(l)}</div>
                    {/if}
                    {#if l.gatewayNote}
                      <div class="muted small" data-testid="gateway-note">{l.gatewayNote}</div>
                    {/if}
                  </td>
                  <td class="mono">{l.port}</td>
                  <td>{l.words}</td>
                </tr>
              {/each}
            </tbody>
          </table></div>
        {/if}
        {/if}
      </details>
    </section>
  {/if}
</div>

{#if bootstrapSeed}
  <DetectorEditModal
    detector={null}
    seed={bootstrapSeed}
    onSave={handleBootstrapSave}
    onCancel={() => (bootstrapSeed = null)}
  />
{/if}

<style>
  /* Width, title and header layout come from the settings shell. */
  .page { color: var(--text-primary); }
  /* .lede ships from app.css */
  .muted { color: var(--text-secondary); }
  .small { font-size: var(--font-small); }
  .mono { font-family: var(--font-mono); }
  .hostname { color: var(--text-secondary); font-size: var(--font-tiny); }
  .count { color: var(--text-secondary); margin: 0 0 0.5rem; font-size: var(--font-small); }
  .gateway-line { margin: 0 0 0.5rem; overflow-wrap: anywhere; }
  .slow-host { margin-bottom: 1rem; }


  .section { margin-bottom: 2rem; }
  /* Not listed starts folded (the shared details look: OtherRestartWays); its heading is the summary. */
  .not-listed summary { cursor: pointer; color: var(--accent-text); }
  .not-listed summary .sub-title { display: inline; }

  /* table.summary and table.diag chrome ship from .data-table in app.css.
     Only the size-specific tweaks remain. */
  table.summary th, table.summary td { padding: var(--space-2) var(--space-3); font-size: var(--font-small); }
  table.diag th, table.diag td { padding: 0.6rem var(--space-3); font-size: var(--font-small); vertical-align: middle; }
  .num { font-variant-numeric: tabular-nums; }

  .actions-col { width: 1%; white-space: nowrap; }
  .actions { display: flex; gap: 0.5rem; align-items: center; }
</style>
