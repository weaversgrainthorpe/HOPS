<script lang="ts">
  // Settings › Discovery › Sites from a file. Pattern (tenet 12): UploadButton in the title row, the
  // upload's report in UploadResults (as Settings › Icons), LoadError and EmptyState. The running
  // check's progress copies the scan page's ([id]/+page.svelte): one getScan every second while it runs
  // (backing off on failures), one ProgressBar whose words hold the count and the server's phase. The
  // remembered list is open, as Detectors and scan results are: a heading with its count, SearchField
  // (searched on the server: the list pages), the table, then the Pager.
  import { formatDate, formatTimeOrDateTime, dateStyle } from '$lib/utils/dateTime';
  import { formatCount } from '$lib/utils/formatCount';
  import { onMount, onDestroy, tick } from 'svelte';
  import { goto } from '$app/navigation';
  import Button from '$lib/components/shared/Button.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import UploadButton from '$lib/components/shared/UploadButton.svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import EmptyState from '$lib/components/shared/EmptyState.svelte';
  import ProgressBar from '$lib/components/shared/ProgressBar.svelte';
  import Pager from '$lib/components/shared/Pager.svelte';
  import SearchField from '$lib/components/shared/SearchField.svelte';
  import UploadResults from '$lib/components/shared/UploadResults.svelte';
  import { nothingMatches } from '$lib/utils/noMatch';
  import { readPageSize } from '$lib/utils/pager';
  import { errorReason } from '$lib/utils/errors';
  import { isAuthenticated, waitForAuthChecked } from '$lib/stores/auth';
  import { toast } from '$lib/stores/toast';
  import { confirm } from '$lib/stores/confirmModal';
  import {
    uploadFileSites, getFileSites, checkFileSites, forgetFileSites, getScan,
    FILE_SITES_MAX_BYTES, FILE_SITES_TOO_BIG,
    type FileSitesUpload, type FileSitesView, type DiscoveryScan,
  } from '$lib/utils/api';
  import {
    addresses, uploadLines, uploadNeedsCare, yoursLines, answerLines, answerWords, answerTone, answerDetail, IGNORED_WHY,
    rememberedIgnored, NOTHING_CHECKED, progressText,
  } from '$lib/settings/fileSites';

  const LIST_KEY = 'settings-file-sites';

  let view = $state<FileSitesView | null>(null);
  let loading = $state(true);
  let loadError = $state('');
  let actionError = $state('');
  let page = $state(1);
  let pageSize = $state(readPageSize(LIST_KEY));
  // The search over the remembered addresses (rulebook 28), sent to the server: the list pages.
  let query = $state('');
  let searchBox = $state<HTMLInputElement>();
  // Only the newest read is shown (a slower answer to an older search never replaces it).
  let readSeq = 0;

  let pasted = $state('');
  let sending = $state(false);
  let report = $state<FileSitesUpload | null>(null);
  let checking = $state(false);
  let forgetting = $state(false);

  // The running check, read from its scan (as the scan page shows it).
  let running = $state<DiscoveryScan | null>(null);
  let phase = $state('');
  let progressOf = $state('');
  let pollTimer: ReturnType<typeof setTimeout> | null = null;
  // The check being followed ('' when none): one follower per check.
  let pollingFor = '';
  let pollFailCount = 0;
  let pollError = $state('');
  let stopped = false;
  let resultsSince = '';

  const checkRunning = $derived(view?.check.state === 'running');
  // The check button reads Check now until the remembered addresses have had a check, then Check again
  // (plain-words audit 3 PW3-11; the server names it the same way, fileCheckButton).
  const checkWord = $derived(view?.check.state === 'none' ? 'Check now' : 'Check again');
  const summary = $derived(view?.check.state === 'done' ? (view.upload?.lastCheck ?? null) : null);
  // Ignored addresses still remembered by name (couldn't be looked up, no address, not looked up). Those
  // not on your home network are forgotten once checked: only their count is kept (the summary says it).
  const ignoredKept = $derived(view ? rememberedIgnored(view.ignored) : 0);
  // After Find sites or Upload a file: the report takes the focus, and a live region says what it holds
  // (a status inserted already holding its words is often not read out).
  let reportHeading = $state<HTMLElement | null>(null);
  const reportLines = $derived(report ? uploadLines(report) : []);
  let errorBox = $state<HTMLElement | null>(null);
  let announce = $state('');
  const fmtTime = (ts?: string | null) => formatDate(ts ?? undefined, 'dateTime', $dateStyle);
  const LOAD_FAILED_REASON = "The remembered addresses couldn't be loaded; click Retry.";
  const checkOffReason = $derived(
    !view && loadError ? LOAD_FAILED_REASON : !view || view.count === 0 ? 'Nothing to check yet: upload a file or paste its text first.' : checkRunning ? 'A check is running.' : ''
  );
  const forgetOffReason = $derived(
    !view && loadError ? LOAD_FAILED_REASON : !view || view.count === 0 ? 'Nothing is remembered.' : checkRunning ? 'Wait for the check to finish, or cancel it, then try again.' : ''
  );

  onMount(async () => {
    await waitForAuthChecked();
    if (!$isAuthenticated) {
      goto('/settings', { replaceState: true }); // logged out: Settings asks for the password in place
      return;
    }
    await refresh();
  });

  onDestroy(() => {
    stopped = true;
    stopPolling();
  });

  function stopPolling() {
    if (pollTimer) clearTimeout(pollTimer);
    pollTimer = null;
  }

  async function refresh() {
    const seq = ++readSeq;
    try {
      const v = await getFileSites({ offset: (page - 1) * pageSize, limit: pageSize, q: query });
      if (stopped || seq !== readSeq) return;
      view = v;
      loadError = '';
      if (v.check.state === 'running' && v.check.scanId) {
        if (pollingFor !== v.check.scanId) {
          stopPolling();
          pollingFor = v.check.scanId;
          running = null;
          resultsSince = '';
          pollFailCount = 0;
          void poll(v.check.scanId);
        }
      } else {
        stopPolling();
        pollingFor = '';
        running = null;
      }
    } catch (e) {
      if (seq !== readSeq) return;
      loadError = errorReason(e);
    } finally {
      if (seq === readSeq) loading = false;
    }
  }

  // The scan page's progress pattern: read the check's scan every second while it runs; on a failure
  // keep what is shown and try again later (1s, 2s, 4s… 15s); when it ends, read the list again.
  async function poll(scanId: string) {
    pollTimer = null;
    try {
      const data = await getScan(scanId, resultsSince);
      if (stopped || pollingFor !== scanId) return;
      running = data.scan;
      phase = data.phase ?? '';
      progressOf = data.progressOf ?? '';
      for (const r of data.results) if (r.createdAt && r.createdAt > resultsSince) resultsSince = r.createdAt;
      pollFailCount = 0;
      pollError = '';
      if (data.scan.state === 'running' || data.scan.state === 'pending') {
        pollTimer = setTimeout(() => void poll(scanId), 1000);
      } else {
        pollingFor = '';
        running = null;
        await refresh();
      }
    } catch (e) {
      if (stopped || pollingFor !== scanId) return;
      pollFailCount++;
      if (pollFailCount > 1) pollError = errorReason(e);
      pollTimer = setTimeout(() => void poll(scanId), Math.min(15000, 1000 * Math.pow(2, pollFailCount - 1)));
    }
  }

  /** Retry on the progress's load error: read it now, instead of waiting for the next try. */
  function retryProgress() {
    if (!pollingFor) return;
    stopPolling();
    void poll(pollingFor);
  }

  async function send(text: string) {
    actionError = '';
    sending = true;
    announce = '';
    try {
      const r = await uploadFileSites(text);
      report = r;
      if (r.found > 0) pasted = '';
      page = 1;
      await refresh();
    } catch (e) {
      actionError = `Couldn't read the addresses: ${errorReason(e)}`;
    } finally {
      sending = false;
    }
    await showOutcome();
  }

  /** Focus the report (or the problem) and have its words read out. */
  async function showOutcome() {
    await tick();
    if (actionError) {
      announce = actionError;
      errorBox?.focus();
    } else if (report) {
      announce = uploadLines(report).join(' ');
      reportHeading?.focus();
    }
  }

  async function onFileChosen(files: File[]) {
    const f = files[0];
    if (!f) return;
    actionError = '';
    if (f.size > FILE_SITES_MAX_BYTES) {
      actionError = `Couldn't read "${f.name}": ${FILE_SITES_TOO_BIG}`;
      await showOutcome();
      return;
    }
    let text: string;
    try {
      text = await f.text();
    } catch (e) {
      actionError = `Couldn't read "${f.name}": ${errorReason(e)}`;
      await showOutcome();
      return;
    }
    await send(text);
  }

  async function checkAgain() {
    actionError = '';
    checking = true;
    try {
      await checkFileSites();
      report = null;
      await refresh();
    } catch (e) {
      actionError = `Couldn't start the check: ${errorReason(e)}`;
    } finally {
      checking = false;
    }
  }

  async function forget() {
    if (!view) return;
    const ok = await confirm({
      title: 'Forget the remembered addresses?',
      message: `HOPS forgets all ${addresses(view.count)} it remembers from your files, and the last check's counts. The checks listed in Discovery, and tiles you added from them, stay. This can't be undone.`,
      confirmText: 'Forget these',
      confirmStyle: 'danger',
    });
    if (!ok) return;
    actionError = '';
    forgetting = true;
    try {
      const warning = (await forgetFileSites())?.warning;
      report = null;
      page = 1;
      if (warning) toast.warning(warning);
      else toast.success('Forgot the remembered addresses');
      await refresh();
    } catch (e) {
      actionError = `Couldn't forget the addresses: ${errorReason(e)}`;
    } finally {
      forgetting = false;
    }
  }

  // The Pager's page or size changed: read that page of addresses.
  let shownPage = '';
  $effect(() => {
    const key = `${page}/${pageSize}`;
    if (shownPage === '') { shownPage = key; return; }
    if (key === shownPage) return;
    shownPage = key;
    void refresh();
  });

  // The search changed: read the first page of what matches, a moment after typing stops.
  let shownQuery = '';
  let searchTimer: ReturnType<typeof setTimeout> | null = null;
  $effect(() => {
    const q = query.trim();
    if (q === shownQuery) return;
    if (searchTimer) clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      shownQuery = q;
      if (page !== 1) page = 1; // the page effect reads it
      else void refresh();
    }, 250);
    return () => { if (searchTimer) clearTimeout(searchTimer); };
  });
</script>

<div class="page">
  <header class="section-header">
    <h2 class="section-title">Sites from a file</h2>
    <div class="section-actions">
      <!-- The destructive action at the left, as on a scan's page. -->
      <span title={forgetOffReason || undefined}>
        <ActionButton action="delete" label="Forget these" busy={forgetting} disabled={!!forgetOffReason} onclick={() => void forget()} />
      </span>
      <span title={checkOffReason || undefined}>
        <Button variant="secondary" icon="mdi:radar" loading={checking} disabled={!!checkOffReason} onclick={() => void checkAgain()}>
          {checking ? 'Starting…' : checkWord}
        </Button>
      </span>
      <UploadButton what="a file" label="Upload a file" multiple={false} inputLabel="Choose a file that lists your sites" accept={[]}
        uploading={sending} onfiles={(f) => void onFileChosen(f)} testid="file-sites-input" />
    </div>
  </header>

  <p class="lede">
    Find your sites in a file you already have, such as a bookmarks export or your reverse proxy's settings.
    HOPS keeps only the addresses on your home network, never the file, checks which answer, and lists them under
    Settings › Discovery as "From your file", ready to add as tiles.
  </p>

  <!-- What the last upload found (or why it failed), read out once: see showOutcome. -->
  <p class="sr-only" role="status" aria-live="polite" data-testid="upload-announce">{announce}</p>

  {#if actionError}
    <div class="alert-error notice" role="alert" tabindex="-1" bind:this={errorBox}>{actionError}</div>
  {/if}

  <section class="paste" aria-label="Paste text">
    <label for="file-sites-text">Or paste the text</label>
    <textarea id="file-sites-text" bind:value={pasted} rows="6" aria-describedby="file-sites-text-hint"
      placeholder="https://nas.home.arpa:5001&#10;grafana.lan&#10;10.0.0.5:8080"></textarea>
    <p class="hint" id="file-sites-text-hint">Any text with addresses in it, up to 5 MB. Only the addresses are read.</p>
    <div class="paste-actions">
      <Button variant="secondary" icon="mdi:magnify" loading={sending} disabled={!pasted.trim()} onclick={() => void send(pasted)}>
        {sending ? 'Reading…' : 'Find sites'}
      </Button>
    </div>
  </section>

  {#if report}
    <!-- What the upload found: the summary, then the rest (UploadResults' lines form, as Settings › Icons). -->
    <UploadResults summary={reportLines[0] ?? ''} lines={reportLines.slice(1)} warn={uploadNeedsCare(report)}
      link={report.scanId ? { href: `/settings/discovery/${report.scanId}`, label: 'See what was found' } : undefined}
      bind:heading={reportHeading} ondismiss={() => (report = null)} data-testid="upload-report" />
  {/if}

  {#if loading}
    <p class="muted">Loading…</p>
  {:else if loadError && !view}
    <LoadError what="the remembered addresses" error={loadError} onretry={refresh} />
  {:else if view}
    {#if loadError}
      <LoadError what="the remembered addresses" error={loadError} stale onretry={refresh} />
    {/if}
    <div class:stale-data={!!loadError}>
      <h3 class="sub-title">Last check</h3>
      {#if view.check.state === 'running'}
        <div class="progress" data-testid="check-progress">
          {#if pollError}
            <LoadError what="the check's progress" error={pollError} stale staleNote="The progress below was read earlier and may be out of date." note="HOPS keeps trying by itself (reconnecting…)." onretry={retryProgress} />
          {/if}
          <!-- One count for both steps (names looked up, then addresses checked), then the phase. The
               live text is announced politely when it changes. -->
          <ProgressBar value={running?.progressDone ?? 0} max={running?.progressTotal ?? 0} label="Progress of the check"
            text={running ? progressText(running, phase, progressOf) : 'Starting the check…'} />
          <p class="muted small">
            {#if view.check.since}Checking since {formatTimeOrDateTime(view.check.since)}.{/if}
            {#if view.check.scanId}<a href="/settings/discovery/{view.check.scanId}">See the check's results so far</a>{/if}
          </p>
        </div>
      {:else if view.check.state === 'incomplete'}
        <div class="alert-warning" role="alert" data-testid="check-problem">{view.check.problem || `The last check didn't finish. Click ${checkWord}.`}</div>
      {:else if summary}
        <div class="summary" data-testid="check-summary">
          <p>Checked {fmtTime(view.upload?.checkedAt)}.</p>
          {#if summary.stopped}
            <p class="alert-warning" role="alert">The check stopped before it finished: {summary.stopped}</p>
          {/if}
          {#if summary.kept === 0}
            <p class="alert-warning" role="status" data-testid="nothing-checked">{NOTHING_CHECKED}</p>
          {/if}
          <ul class="counts" aria-label="Which addresses are yours">
            {#each yoursLines(summary) as l}<li><b>{formatCount(l.n)}</b> {l.what}</li>{/each}
          </ul>
          {#if summary.kept > 0}
            <p class="of-kept">Of the {addresses(summary.kept)} checked:</p>
            <ul class="counts" aria-label="What they answered">
              {#each answerLines(summary) as l}<li><b>{formatCount(l.n)}</b> {l.what}</li>{/each}
            </ul>
          {/if}
          {#if summary.pathsFound > 0}
            <p>{formatCount(summary.pathsFound)} more {summary.pathsFound === 1 ? 'site was' : 'sites were'} found by trying the paths in the file (like /grafana), and {summary.pathsFound === 1 ? 'is' : 'are'} now remembered too.</p>
          {/if}
          {#if (summary.pathsNotKept ?? 0) > 0}
            <p class="alert-warning" role="status">{formatCount(summary.pathsNotKept ?? 0)} {summary.pathsNotKept === 1 ? 'path that answered wasn\'t' : 'paths that answered weren\'t'} remembered: HOPS remembers at most {formatCount(view.max)} addresses.</p>
          {/if}
          {#if summary.scanId}
            <p><a href="/settings/discovery/{summary.scanId}">See what was found</a> (the sites that answered, ready to add as tiles).</p>
          {/if}
        </div>
      {:else if view.count > 0}
        <p class="muted" data-testid="never-checked">Not checked yet. Click <b>{checkWord}</b> at the top of this page.</p>
      {:else}
        <p class="muted">Nothing checked yet.</p>
      {/if}

      {#if view.pending > 0 && !checkRunning}
        <p class="alert-warning" role="status" data-testid="pending-note">
          {addresses(view.pending)} {view.pending === 1 ? 'is' : 'are'} saved but not checked yet. Names wait here, marked Not checked yet, until HOPS looks them up; any that lead outside your home network are then deleted. A backup holds only the addresses HOPS has checked and kept. Click <b>{checkWord}</b> at the top of this page to check them.
        </p>
      {/if}

      <h3 class="sub-title">Remembered addresses <span class="heading-count">({formatCount(view.count)})</span></h3>
      {#if view.count === 0 && summary}
        <!-- The last check found none of the file's addresses on your home network, and forgot them. -->
        <EmptyState icon="mdi:file-search-outline" text="No addresses are remembered: none from the last file was on your home network, so HOPS forgot them after the check. Upload another file or paste its text above." />
      {:else if view.count === 0}
        <EmptyState icon="mdi:file-search-outline" text="No remembered addresses yet. Upload a file or paste its text above to find your sites." />
      {:else}
        <p data-testid="remembered">
          Last uploaded {view.uploadedAt ? fmtTime(view.uploadedAt) : 'at an unknown time'}. HOPS remembers at most {formatCount(view.max)}.
        </p>
        {#if view.listedTotal > 0}
          <div data-testid="kept-list">
            <div class="list-toolbar">
              <SearchField bind:value={query} bind:input={searchBox} placeholder="Address…"
                found={view.matched ?? view.listedTotal} total={view.listedTotal} />
            </div>
            {#if (view.matched ?? view.listedTotal) === 0 && query.trim()}
              <EmptyState text={nothingMatches(query)} clear={{ label: 'Clear search', onclick: () => (query = ''), focus: () => searchBox }} />
            {:else}
              <div class="table-scroll"><table class="data-table" aria-label="Remembered addresses">
                <thead><tr><th>Address</th><th>Last answer</th><th>Added</th></tr></thead>
                <tbody>
                  {#each view.addresses as a (a.url)}
                    {@const detail = answerDetail(a)}
                    <tr data-address={a.url}>
                      <td class="address">{a.url}</td>
                      <td>
                        <span class="badge {answerTone(a)}">{answerWords(a, checkRunning)}</span>
                        {#if detail}<div class="muted small">{detail}</div>{/if}
                      </td>
                      <td>{fmtTime(a.addedAt)}</td>
                    </tr>
                  {/each}
                </tbody>
              </table></div>
              <Pager listKey={LIST_KEY} total={view.matched ?? view.listedTotal} bind:page bind:size={pageSize} name="Remembered addresses" />
            {/if}
          </div>
        {/if}
        <!-- Only the ignored addresses HOPS still remembers are listed by name: the ones not on your
             home network are forgotten after the check, and only counted (in the summary above). -->
        {#if ignoredKept > 0 && view.ignoredSample.length > 0}
          <div data-testid="ignored-list">
            <h3 class="sub-title">Not checked because of {ignoredKept === 1 ? 'its name' : 'their names'} <span class="heading-count">({formatCount(ignoredKept)})</span></h3>
            {#if view.ignoredSample.length < ignoredKept}
              <p class="hint">The first {formatCount(view.ignoredSample.length)} are listed.</p>
            {/if}
            <div class="table-scroll"><table class="data-table" aria-label="Addresses not checked">
              <thead><tr><th>Address</th><th>Why it wasn't checked</th></tr></thead>
              <tbody>
                {#each view.ignoredSample as s (s.url)}
                  <tr><td class="address">{s.url}</td><td>{IGNORED_WHY[s.state] ?? s.state}</td></tr>
                {/each}
              </tbody>
            </table></div>
          </div>
        {/if}
      {/if}
    </div>
  {/if}
</div>

<style>
  /* Width, title and header-action layout come from the settings shell. */
  .page { color: var(--text-primary); }
  .muted { color: var(--text-secondary); }
  .small { font-size: var(--font-small); }
  .notice { margin-bottom: 1rem; }
  /* The paste box: DetectorEditModal's textarea (full width, monospace, grows downwards). */
  .paste { display: flex; flex-direction: column; gap: 0.35rem; margin-bottom: 1.25rem; }
  .paste textarea { width: 100%; box-sizing: border-box; resize: vertical; font-family: var(--font-mono); }
  .paste .hint { margin: 0.1rem 0 0; }
  .paste-actions { display: flex; justify-content: flex-end; }
  .counts { margin: 0; padding-left: 1.25rem; }
  .counts li + li { margin-top: 0.2rem; }
  .summary p { margin: 0.5rem 0; }
  .of-kept { margin-top: 0.75rem; }
  .progress { display: flex; flex-direction: column; gap: 0.4rem; margin-bottom: 1rem; }
  .list-toolbar { display: flex; flex-wrap: wrap; gap: 0.75rem; margin: 0.5rem 0 0.75rem; }
  /* A web address in the normal font (rulebook decision 14); a long one wraps. */
  .address { overflow-wrap: anywhere; }
</style>
