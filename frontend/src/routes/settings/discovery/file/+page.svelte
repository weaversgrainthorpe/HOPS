<script lang="ts">
  // Settings › Discovery › Sites from a file (Task 126, owner-approved design). Pattern (tenet 12): the
  // lede, then "What you can use" (ImportModal's Supported formats box), then ONE input area copied from
  // New scan's form (.form, .field, .actions: Upload a file or paste the text, one primary Find sites).
  // Find sites, Upload a file and Check again go straight to the check's results page, as Start scan
  // does: the results are the normal scan results page. An upload that starts no check (nothing found,
  // a scan running) says why here, in UploadResults (as Settings › Icons). A running check's progress
  // copies the scan page's ([id]/+page.svelte): one getScan every second while it runs (backing off on
  // failures), one ProgressBar. The remembered list is folded (Diagnostics' Not listed: details with the
  // heading and its count as the summary): SearchField (searched on the server: the list pages), Forget
  // these and Check again beside it, the table, then the Pager. With nothing remembered it isn't shown.
  import { formatDate, formatTimeOrDateTime, dateStyle } from '$lib/utils/dateTime';
  import { formatCount } from '$lib/utils/formatCount';
  import { onMount, onDestroy, tick } from 'svelte';
  import { goto } from '$app/navigation';
  import Button from '$lib/components/shared/Button.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import UploadButton from '$lib/components/shared/UploadButton.svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import EmptyState from '$lib/components/shared/EmptyState.svelte';
  import Icon from '@iconify/svelte';
  import { sizeText } from '$lib/backgrounds/backgroundManage';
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
    FILE_SITES_MAX_BYTES, FILE_SITES_TOO_BIG, FILE_SITES_MAX_WORDS,
    type FileSitesUpload, type FileSitesView, type DiscoveryScan,
  } from '$lib/utils/api';
  import {
    addresses, uploadLines, uploadNeedsCare, answerWords, answerTone, answerDetail, IGNORED_WHY,
    rememberedIgnored, progressText,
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
  // The file chosen with Upload a file, waiting for Find sites (null: none). While one is chosen, the
  // paste box is off: HOPS reads the file (one rule, said under the box).
  let chosen = $state<File | null>(null);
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
  // The remembered list's fold: closed until clicked.
  let rememberedOpen = $state(false);
  // Opened by itself when something there comes to need doing (addresses waiting to be checked, a check
  // that didn't finish): the words above point at its buttons. Only when that starts, so it can be closed.
  let foldNeeded = false;
  $effect(() => {
    const need = !!view && view.count > 0 && (view.pending > 0 || view.check.state === 'incomplete');
    if (need && !foldNeeded) rememberedOpen = true;
    foldNeeded = need;
  });
  // Ignored addresses still remembered by name (couldn't be looked up, no address, not looked up). Those
  // not on your home network are forgotten once checked: only their count is kept (the check's results
  // page and Diagnostics say it).
  const ignoredKept = $derived(view ? rememberedIgnored(view.ignored) : 0);
  // After Find sites or Upload a file: the report takes the focus, and a live region says what it holds
  // (a status inserted already holding its words is often not read out).
  let reportHeading = $state<HTMLElement | null>(null);
  const reportLines = $derived(report ? uploadLines(report) : []);
  let errorBox = $state<HTMLElement | null>(null);
  let announce = $state('');
  const fmtTime = (ts?: string | null) => formatDate(ts ?? undefined, 'dateTime', $dateStyle);
  // The words said when a check starts (the results page's Check again says the same).
  const CHECK_STARTED = 'Started checking the addresses from your file';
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
      if (r.scanId) {
        // A check started: its results page shows its progress, then what it found (as Start scan).
        stopped = true;
        stopPolling();
        toast.success(CHECK_STARTED);
        await goto(`/settings/discovery/${r.scanId}`);
        return;
      }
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

  /** Upload a file: the file fills the input area (its name and size, with × to remove it); only
   *  Find sites reads and sends it. A file over the limit is refused here, and not kept. */
  async function onFileChosen(files: File[]) {
    const f = files[0];
    if (!f) return;
    actionError = '';
    if (f.size > FILE_SITES_MAX_BYTES) {
      actionError = `Couldn't read "${f.name}": ${FILE_SITES_TOO_BIG}`;
      await showOutcome();
      return;
    }
    chosen = f;
  }

  /** Find sites: the chosen file when there is one (the paste box is off meanwhile), else the text. */
  async function findSites() {
    if (sending) return;
    const f = chosen;
    if (!f) {
      if (pasted.trim()) await send(pasted);
      return;
    }
    actionError = '';
    let text: string;
    try {
      text = await f.text();
    } catch (e) {
      actionError = `Couldn't read "${f.name}": ${errorReason(e)}`;
      await showOutcome();
      return;
    }
    await send(text);
    if (!actionError) chosen = null;
  }

  async function checkAgain() {
    actionError = '';
    checking = true;
    try {
      const { scanId } = await checkFileSites();
      stopped = true;
      stopPolling();
      toast.success(CHECK_STARTED);
      await goto(`/settings/discovery/${scanId}`);
      return;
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
  </header>

  <p class="lede">
    <b>Already have a list of your sites somewhere?</b> HOPS can read it and find the ones that answer, the same way a
    scan does, but only for the addresses you give it.
  </p>

  <!-- What you can use: ImportModal's Supported formats box (tenet 12). Each row is read by
       backend/internal/discovery/fileaddrs.go (fileaddrs_sources_test.go has a file for each). -->
  <div class="supported-formats" data-testid="file-sources">
    <p class="formats-title">What you can use:</p>
    <ul>
      <li><strong>Browser bookmarks:</strong> Chrome, Edge or Firefox: Bookmarks › Export (an .html file).</li>
      <li><strong>Reverse proxy settings:</strong> a Caddyfile, an nginx .conf, Traefik rules, an Nginx Proxy Manager export.</li>
      <li><strong>Local DNS or DHCP lists:</strong> Pi-hole or AdGuard local DNS records, an Unbound or dnsmasq config, your router's DHCP list (only its IP addresses are read, each tried on ports 80 and 443).</li>
      <li><strong>nmap results:</strong> the file from <code>-oX</code> or <code>-oG</code>.</li>
      <li><strong>Anything else:</strong> any text with addresses in it, e.g. a notes file or a spreadsheet saved as CSV.</li>
    </ul>
  </div>

  <p class="about" data-testid="file-sites-about">
    Any text file up to {FILE_SITES_MAX_WORDS}. HOPS picks out the web addresses in it and skips internet sites like
    google.com: it only checks addresses inside your own network, such as <code>nas.lan</code> or
    <code>192.168.1.20:8080</code>. It saves just that list of addresses, never your file or anything else in it.
  </p>

  <!-- What the last upload found (or why it failed), read out once: see showOutcome. -->
  <p class="sr-only" role="status" aria-live="polite" data-testid="upload-announce">{announce}</p>

  {#if actionError}
    <div class="alert-error notice" role="alert" tabindex="-1" bind:this={errorBox}>{actionError}</div>
  {/if}

  <!-- ONE input area, New scan's form (.form, .field, .actions): Upload a file, or paste the text into
       the box, then the one primary Find sites. -->
  <form class="form" data-testid="file-input-area" onsubmit={(e) => { e.preventDefault(); void findSites(); }}>
    <div class="field">
      <div class="choose-row">
        <UploadButton what="a file" label="Upload a file" variant="secondary" multiple={false} inputLabel="Choose a file that lists your sites" accept={[]}
          uploading={sending} onfiles={(f) => void onFileChosen(f)} testid="file-sites-input" />
        {#if chosen}
          <!-- The chosen file: New scan's chip, with its × to remove it. -->
          <span class="chip" data-testid="chosen-file">
            <span class="chip-name">{chosen.name}</span> <span class="chip-size">({sizeText(chosen.size)})</span>
            <button type="button" class="chip-remove" onclick={() => (chosen = null)} title="Remove" aria-label="Remove {chosen.name}">
              <Icon icon="mdi:close" width="14" />
            </button>
          </span>
        {/if}
        <label for="file-sites-text">or paste the text here:</label>
      </div>
      <textarea id="file-sites-text" bind:value={pasted} rows="6" disabled={!!chosen} aria-describedby={chosen ? 'file-sites-chosen-hint' : undefined}
        placeholder={chosen ? "" : "https://nas.lan:5001\ngrafana.lan\n192.168.1.20:8080"}></textarea>
      {#if chosen}
        <div class="hint" id="file-sites-chosen-hint" data-testid="chosen-hint">Find sites reads the file you chose. To paste text instead, remove the file (×).</div>
      {/if}
    </div>
    <div class="actions">
      <Button type="submit" variant="primary" icon="mdi:magnify" loading={sending} disabled={(!chosen && !pasted.trim()) || sending}>
        {sending ? 'Reading…' : 'Find sites'}
      </Button>
    </div>
  </form>

  {#if report}
    <!-- An upload that started no check (nothing found, a scan running): what it found and why, here
         (UploadResults' lines form, as Settings › Icons). One that started a check went to its results. -->
    <UploadResults summary={reportLines[0] ?? ''} lines={reportLines.slice(1)} warn={uploadNeedsCare(report)}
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
    <div class="remembered-area" class:stale-data={!!loadError}>
      {#if view.check.state === 'running'}
        <!-- A check is running (opened again while it runs): its progress, and the way to its results. -->
        <div class="progress" data-testid="check-progress">
          {#if pollError}
            <LoadError what="the check's progress" error={pollError} stale staleNote="The progress below was read earlier and may be out of date." note="HOPS keeps trying by itself (reconnecting…)." onretry={retryProgress} />
          {/if}
          <ProgressBar value={running?.progressDone ?? 0} max={running?.progressTotal ?? 0} label="Progress of the check"
            text={running ? progressText(running, phase, progressOf) : 'Starting the check…'} />
          <p class="muted small">
            {#if view.check.since}Checking since {formatTimeOrDateTime(view.check.since)}.{/if}
            {#if view.check.scanId}<a href="/settings/discovery/{view.check.scanId}">See the check's results so far</a>{/if}
          </p>
        </div>
      {:else if view.check.state === 'incomplete'}
        <div class="alert-warning notice" role="alert" data-testid="check-problem">{view.check.problem || `The last check didn't finish. Open Addresses HOPS remembers from your file, below, and click ${checkWord}.`}</div>
      {/if}

      {#if view.pending > 0 && !checkRunning}
        <p class="alert-warning notice" role="status" data-testid="pending-note">
          {addresses(view.pending)} {view.pending === 1 ? 'is' : 'are'} saved but not checked yet. Names wait here, marked Not checked yet, until HOPS looks them up; any that lead outside your home network are then deleted. A backup holds only the addresses HOPS has checked and kept. Open <b>Addresses HOPS remembers from your file</b>, below, and click <b>{checkWord}</b> to check them.
        </p>
      {/if}

      {#if view.count > 0}
        <!-- Folded (Diagnostics' Not listed, the shared details look): the heading and its count. -->
        <details class="remembered" bind:open={rememberedOpen} data-testid="remembered">
          <summary><h3 class="sub-title">Addresses HOPS remembers from your file <span class="heading-count">({formatCount(view.count)})</span></h3></summary>
          <p class="muted small" data-testid="remembered-note">
            Last uploaded {view.uploadedAt ? fmtTime(view.uploadedAt) : 'at an unknown time'}. HOPS remembers at most {formatCount(view.max)}.
          </p>
          <div class="list-toolbar">
            {#if view.listedTotal > 0}
              <SearchField bind:value={query} bind:input={searchBox} placeholder="Address…"
                found={view.matched ?? view.listedTotal} total={view.listedTotal} />
            {/if}
            <div class="list-actions">
              <!-- The destructive action at the left, as on a scan's page. -->
              <span title={forgetOffReason || undefined}>
                <ActionButton action="delete" label="Forget these" busy={forgetting} disabled={!!forgetOffReason} onclick={() => void forget()} />
              </span>
              <span title={checkOffReason || undefined}>
                <Button variant="secondary" icon="mdi:radar" loading={checking} disabled={!!checkOffReason} onclick={() => void checkAgain()}>
                  {checking ? 'Starting…' : checkWord}
                </Button>
              </span>
            </div>
          </div>
          {#if view.listedTotal > 0}
            <div data-testid="kept-list">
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
               home network are forgotten after the check, and only counted (the check's results page). -->
          {#if ignoredKept > 0 && view.ignoredSample.length > 0}
            <div class="ignored" data-testid="ignored-list">
              <h4 class="sub-title">Not checked because of {ignoredKept === 1 ? 'its name' : 'their names'} <span class="heading-count">({formatCount(ignoredKept)})</span></h4>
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
        </details>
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
  /* What you can use: ImportModal's .supported-formats box. */
  .supported-formats {
    margin: 0 0 1rem 0;
    padding: 1rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
  }
  .formats-title {
    margin: 0 0 0.5rem 0;
    font-size: var(--font-small);
    font-weight: 600;
    color: var(--text-primary);
  }
  .supported-formats ul { margin: 0; padding-left: 1.5rem; list-style: disc; }
  .supported-formats li { font-size: var(--font-small); color: var(--text-secondary); margin-bottom: 0.25rem; }
  .supported-formats li:last-child { margin-bottom: 0; }
  .supported-formats strong { color: var(--text-primary); }
  .about { color: var(--text-secondary); margin: 0 0 1.25rem; }
  /* New scan's code look (its hint). */
  code {
    background: var(--bg-tertiary);
    padding: 0.05rem 0.3rem;
    border-radius: var(--radius-sm);
    font-size: var(--font-small);
  }
  /* The input area: New scan's form. */
  .form { display: flex; flex-direction: column; gap: 1.2rem; margin-bottom: 1.5rem; }
  .field { display: flex; flex-direction: column; gap: 0.4rem; }
  .choose-row { display: flex; flex-wrap: wrap; align-items: center; gap: 0.6rem; }
  /* The chosen file: New scan's target chip. */
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    background: var(--bg-tertiary);
    border: 1px solid var(--border);
    border-radius: 999px;
    padding: 0.2rem 0.55rem 0.2rem 0.7rem;
    font-size: var(--font-small);
  }
  .chip-size { color: var(--text-secondary); }
  .chip-remove {
    background: transparent;
    border: none;
    color: var(--text-secondary);
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    border-radius: 50%;
    padding: 0.05rem;
  }
  .chip-remove:hover {
    background: color-mix(in srgb, var(--color-error) 15%, transparent);
    color: var(--color-error);
  }
  .field textarea { width: 100%; box-sizing: border-box; resize: vertical; font-family: var(--font-mono); }
  .actions { display: flex; gap: 0.6rem; justify-content: flex-end; }
  .progress { display: flex; flex-direction: column; gap: 0.4rem; margin-bottom: 1rem; }
  /* The fold: Diagnostics' Not listed (the shared details look: OtherRestartWays). */
  .remembered summary { cursor: pointer; color: var(--accent-text); }
  .remembered summary .sub-title { display: inline; }
  .list-toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: 0.75rem; margin: 0.5rem 0 0.75rem; }
  .list-actions { display: flex; flex-wrap: wrap; gap: 0.5rem; margin-left: auto; }
  .ignored { margin-top: 1.25rem; }
  /* A web address in the normal font (rulebook decision 14); a long one wraps. */
  .address { overflow-wrap: anywhere; }
</style>
