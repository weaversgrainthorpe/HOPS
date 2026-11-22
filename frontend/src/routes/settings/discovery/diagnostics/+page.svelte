<script lang="ts">
  import { formatCount } from '$lib/utils/formatCount';
  import { formatDate, dateStyle } from '$lib/utils/dateTime';
  import { onMount, tick } from 'svelte';
  import { page } from '$app/state';
  import { hoverCard } from '$lib/utils/hoverCard';
  import { goto } from '$app/navigation';
  import Icon from '@iconify/svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import EmptyState from '$lib/components/shared/EmptyState.svelte';
  import { errorReason, withLead } from '$lib/utils/errors';
  import { isAuthenticated, waitForAuthChecked } from '$lib/stores/auth';
  import { toast } from '$lib/stores/toast';
  import {
    getDiagnostics, createDetector, listDetectors,
    type DiscoveryResult, type DiscoveryDetector,
    type DiscoveryDetectorInput,
    type DetectionSummaryEntry,
    type DiscoveryLeftOut,
    type DiscoveryScan,
    type DiscoveryGateway,
    type DiscoverySlowHost,
    type FileSkipped,
  } from '$lib/utils/api';
  import { IGNORED_WHY, addresses } from '$lib/settings/fileSites';
  import DetectorEditModal from '$lib/components/admin/DetectorEditModal.svelte';
  import { SITE_NO_ICON, titleSignature } from '$lib/settings/discoveryRowTile';

  let unidentified = $state<DiscoveryResult[]>([]);
  let summary = $state<DetectionSummaryEntry[]>([]);
  let summaryError = $state('');
  // Addresses that answered a scan without a web page, so weren't listed (Task 114), each with why.
  let leftOut = $state<DiscoveryLeftOut[]>([]);
  let leftOutScan = $state<DiscoveryScan | null>(null);
  let leftOutError = $state('');
  // What that scan did with this computer's gateway, usually the router (Task 116).
  let gateway = $state<DiscoveryGateway | null>(null);
  let gatewayError = $state('');
  // That scan's machines it ran out of time on, or whose ports stopped answering (Task 119).
  let slowHosts = $state<DiscoverySlowHost[]>([]);
  let slowHostsError = $state('');
  // A file check's addresses it skipped, and why (Task 126).
  let fileSkipped = $state<FileSkipped | null>(null);
  let fileSkippedError = $state('');
  const skippedByName = $derived(fileSkipped ? fileSkipped.lookupFailed + fileSkipped.noAddress + fileSkipped.notLookedUp : 0);
  // Folded until clicked; open when the page is opened at #not-listed (a scan's results page links there).
  let notListedOpen = $state(false);

  /** A file's site's path ("/grafana/"), shown under its address: two sites behind one proxy differ by it. */
  function leftOutPath(l: DiscoveryLeftOut): string {
    try {
      const p = new URL(l.url ?? '').pathname;
      return p && p !== '/' ? p : '';
    } catch {
      return '';
    }
  }
  let loading = $state(true);
  let loadError = $state('');
  let bootstrapSeed = $state<DiscoveryDetector | null>(null);
  // Each detector's name by its id (the summary names detectors, never raw ids: PW3-06). If the names
  // can't be read, the ids show and a line says why.
  let detectorNames = $state<Record<string, string>>({});
  let namesError = $state('');

  const totalDetections = $derived(summary.reduce((sum, s) => sum + s.count, 0));
  const distinctDetectors = $derived(summary.length);

  onMount(async () => {
    await waitForAuthChecked();
    if (!$isAuthenticated) {
      goto('/settings', { replaceState: true }); // logged out: Settings asks for the password in place
      return;
    }
    await refresh();
    // Opened from a scan's out-of-time warning (Task 119), or a check's skipped note (Task 126): that
    // part, in view.
    if (page.url.hash === '#out-of-time' || page.url.hash === '#skipped') {
      await tick();
      document.getElementById(page.url.hash.slice(1))?.scrollIntoView({ block: 'start' });
    }
    if (page.url.hash === '#not-listed' && leftOutScan) {
      notListedOpen = true;
      await tick();
      document.getElementById('not-listed')?.scrollIntoView({ block: 'start' });
    }
  });

  async function refresh() {
    loading = true;
    loadError = '';
    try {
      const [resp, names] = await Promise.all([
        getDiagnostics(page.url.searchParams.get('scan') ?? undefined),
        listDetectors().then((d) => ({ ok: true as const, d }), (e) => ({ ok: false as const, e })),
      ]);
      unidentified = resp?.unidentified ?? [];
      summary = resp?.summary ?? [];
      summaryError = resp?.summaryError ?? '';
      leftOut = resp?.leftOut ?? [];
      leftOutScan = resp?.leftOutScan ?? null;
      leftOutError = resp?.leftOutError ?? '';
      gateway = resp?.gateway ?? null;
      gatewayError = resp?.gatewayError ?? '';
      slowHosts = resp?.slowHosts ?? [];
      slowHostsError = resp?.slowHostsError ?? '';
      fileSkipped = resp?.fileSkipped ?? null;
      fileSkippedError = resp?.fileSkippedError ?? '';
      if (names.ok) {
        detectorNames = Object.fromEntries((names.d?.detectors ?? []).map((d) => [d.id, d.name]));
        namesError = '';
      } else {
        detectorNames = {};
        namesError = errorReason(names.e);
      }
    } catch (e) {
      loadError = errorReason(e);
    } finally {
      loading = false;
    }
  }

  // Seed the detector form from a row. Same shape as the bootstrap
  // affordance on the curate UI — but here the rows come from EVERY
  // past scan, so it doubles as "things I've seen on my network but
  // HOPS doesn't recognize yet, anywhere I've scanned".
  function seedFromResult(r: DiscoveryResult): DiscoveryDetector {
    const fp = (r.rawFingerprint ?? {}) as Record<string, unknown>;
    const server = typeof fp.server === 'string' ? fp.server : '';
    const headerKeys = server ? ['server'] : [];
    const faviconUrl = typeof fp.favicon_data_url === 'string' ? fp.favicon_data_url : '';
    return {
      id: '',
      name: r.suggestedName || `Service on ${r.host}`,
      icon: faviconUrl || '',
      category: r.category ?? 'other',
      description: '',
      ports: r.port ? [r.port] : [],
      paths: [],
      urlPath: '',
      bodyContains: [],
      titleContains: titleSignature(r),
      headerKeys,
      bodyPatterns: [],
      titlePatterns: [],
      headerPatterns: [],
      certNames: [],
      certPatterns: [],
      confidence: 'high',
      enabled: true,
      source: 'user',
    };
  }

  async function handleBootstrapSave(input: DiscoveryDetectorInput) {
    try {
      await createDetector(input);
      bootstrapSeed = null;
      toast.success(`Created "${input.name}". It will be recognised on the next scan`);
      // Don't refresh the diagnostics list — the new detector won't
      // affect already-saved rows. Admin re-scans to see it in action.
    } catch (e) {
      toast.error(withLead("Couldn't create the detector", errorReason(e)));
    }
  }

  function faviconURL(r: DiscoveryResult): string {
    const fp = (r.rawFingerprint ?? {}) as Record<string, unknown>;
    return typeof fp.favicon_data_url === 'string' ? fp.favicon_data_url : '';
  }

  function serverHeader(r: DiscoveryResult): string {
    const fp = (r.rawFingerprint ?? {}) as Record<string, unknown>;
    return typeof fp.server === 'string' ? fp.server : '';
  }

  function httpStatus(r: DiscoveryResult): string {
    const fp = (r.rawFingerprint ?? {}) as Record<string, unknown>;
    const s = fp.httpStatus;
    return typeof s === 'number' ? String(s) : '';
  }

  const fmtTime = (ts?: string) => formatDate(ts, 'dateTime', $dateStyle);
</script>

<div class="page">
  <header class="section-header">
    <h2 class="section-title">Diagnostics</h2>
  </header>

  <p class="lede">
    <b>Detection summary</b> shows which detectors
    matched across all your scans — to check HOPS recognises what you
    expect. <b>Unrecognised services</b> lists web pages no detector
    matched; click <b>Create detector</b> on a row to start a new
    detector from what HOPS saw. <b>This computer's gateway</b> says, for one
    scan, what HOPS found on it (it is usually your router). If that scan ran out of time on a
    machine, or a port stopped answering, <b>Ran out of time or stopped answering</b> names it and says
    what HOPS couldn't finish. For a check of your file, <b>Skipped from your file</b> lists the addresses it
    didn't check, and why. <b>Not listed</b> shows, for
    that scan, the addresses that answered but aren't web pages you can open,
    and why: click it to open it.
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
  {:else}
    <!-- Section 1: Detection summary -->
    <section class="section">
      <h3 class="sub-title">Detection summary</h3>
      {#if summaryError}
        <LoadError what="the detection summary" error={summaryError} whole onretry={refresh} />
      {:else if summary.length === 0}
        <EmptyState icon="mdi:radar">No scan results yet. Start one with <b>New scan</b> (<a href="/settings/discovery">Settings › Discovery</a>).</EmptyState>
      {:else}
        <p class="count">
          {formatCount(totalDetections)} total detection{totalDetections === 1 ? '' : 's'}
          across {distinctDetectors} distinct detector{distinctDetectors === 1 ? '' : 's'}.
        </p>
        {#if namesError}
          <p class="hint" role="status">Couldn't load the detectors' names, so their ids are shown: {namesError}</p>
        {/if}
        <div class="table-scroll"><table class="data-table summary">
          <thead>
            <tr>
              <th>Detector</th>
              <th>Detections</th>
              <th>Devices</th>
              <th>Last seen</th>
            </tr>
          </thead>
          <tbody>
            {#each summary as s (s.detectorId)}
              <tr>
                <td title={detectorNames[s.detectorId] ? s.detectorId : undefined}>
                  {#if detectorNames[s.detectorId]}{detectorNames[s.detectorId]}{:else}<span class="mono">{s.detectorId}</span>{/if}
                </td>
                <td class="num">{formatCount(s.count)}</td>
                <td class="num">{formatCount(s.distinctHosts)}</td>
                <td class="muted small">{fmtTime(s.lastSeen)}</td>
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
        <EmptyState icon="mdi:check-circle-outline">
          Every web page in your past scans matched a detector. If a future scan finds an app HOPS doesn't
          recognise yet, it is listed here, where you can turn it into a new detector.
        </EmptyState>
      {:else}
        <p class="count">{unidentified.length} unidentified service{unidentified.length === 1 ? '' : 's'} across all scans.</p>
        <div class="table-scroll"><table class="data-table diag">
      <thead>
        <tr>
          <th>Icon</th>
          <th>Address</th>
          <th>Port</th>
          <th>Title / suggested name</th>
          <th>Web server</th>
          <th>Answer code</th>
          <th>Last seen</th>
          <th class="actions-col"></th>
        </tr>
      </thead>
      <tbody>
        {#each unidentified as r (r.id)}
          <tr>
            <td class="icon-cell">
              {#if faviconURL(r)}
                <img src={faviconURL(r)} alt="" width="22" height="22" onerror={(e) => ((e.currentTarget as HTMLImageElement).style.display = 'none')} />
              {:else}
                <span class="no-site-icon" role="img" aria-label={SITE_NO_ICON} use:hoverCard={{ name: SITE_NO_ICON }}><Icon icon="mdi:help-circle-outline" width="22" /></span>
              {/if}
            </td>
            <td>
              <div class="mono">{r.host}</div>
              {#if r.hostname}
                <div class="hostname mono">{r.hostname}</div>
              {/if}
            </td>
            <td class="mono">{r.port}</td>
            <td>{r.suggestedName || '—'}</td>
            <td class="mono small">{serverHeader(r) || '—'}</td>
            <td class="mono small">{httpStatus(r) || '—'}</td>
            <td class="muted small">{fmtTime(r.createdAt)}</td>
            <td class="actions">
              <ActionButton action="create" small label="Create detector" title="Create a detector from this row" onclick={() => (bootstrapSeed = seedFromResult(r))} />
            </td>
          </tr>
        {/each}
      </tbody>
    </table></div>
      {/if}
    </section>

    <!-- Section 3: this computer's gateway, usually the router (Task 116): the same scan as Not listed.
         A file check has none. -->
    {#if leftOutScan && leftOutScan.intensity !== 'file'}
      <section class="section" id="gateway" data-testid="gateway">
        <h3 class="sub-title">This computer's gateway</h3>
        {#if gatewayError}
          <LoadError what="what HOPS found on this computer's gateway" error={gatewayError} whole onretry={refresh} />
        {:else if !gateway}
          <EmptyState icon="mdi:radar">
            This scan didn't check this computer's gateway: scans made with older versions of HOPS didn't.
            Start a <b>New scan</b> (<a href="/settings/discovery">Settings › Discovery</a>) to check it.
          </EmptyState>
        {:else}
          <p class="count">From the scan of {fmtTime(leftOutScan.createdAt)} ({leftOutScan.label || leftOutScan.cidr}).</p>
          {#each gateway.lines as line, i (i)}
            <p class="gateway-line">{line}</p>
          {/each}
        {/if}
      </section>
    {/if}

    <!-- Section 3b: the machines that scan ran out of time on, or whose ports stopped answering
         (Task 119): the same scan as Not listed; shown only when there are any (the scan's warning
         links here in words). -->
    {#if leftOutScan && leftOutScan.intensity !== 'file' && (slowHostsError || slowHosts.length > 0)}
      <section class="section" id="out-of-time" data-testid="out-of-time">
        <h3 class="sub-title">Ran out of time or stopped answering</h3>
        {#if slowHostsError}
          <LoadError what="the machines HOPS ran out of time on" error={slowHostsError} whole onretry={refresh} />
        {:else}
          <p class="count">From the scan of {fmtTime(leftOutScan.createdAt)} ({leftOutScan.label || leftOutScan.cidr}).</p>
          {#each slowHosts as h (h.host)}
            <div class="slow-host" data-testid="slow-host">
              {#each h.lines as line, i (i)}
                <p class="gateway-line">{line}</p>
              {/each}
            </div>
          {/each}
        {/if}
      </section>
    {/if}

    <!-- A check of your file (Task 126): the addresses it skipped, and why (its results page's note links here). -->
    {#if leftOutScan && leftOutScan.intensity === 'file'}
      <section class="section" id="skipped" data-testid="skipped">
        <h3 class="sub-title">Skipped from your file</h3>
        {#if fileSkippedError}
          <LoadError what="the addresses this check skipped" error={fileSkippedError} whole onretry={refresh} />
        {:else if fileSkipped}
          <p class="count">From the check of your file of {fmtTime(leftOutScan.createdAt)}.</p>
          {#if !fileSkipped.counted}
            <p class="gateway-line">This check didn't finish, so HOPS didn't count the addresses it skipped.</p>
          {:else if fileSkipped.internet + skippedByName === 0}
            <EmptyState icon="mdi:check-circle-outline">Nothing was skipped: every address from your file is on your home network.</EmptyState>
          {:else}
            {#if fileSkipped.internet > 0}
              <p class="gateway-line">
                {addresses(fileSkipped.internet)} {fileSkipped.internet === 1 ? "is an internet site, not on your home network, so it wasn't" : "are internet sites, not on your home network, so they weren't"}
                checked. HOPS doesn't keep their addresses, so they aren't listed.
              </p>
            {/if}
            {#if skippedByName > 0}
              {#if !fileSkipped.listed}
                <p class="gateway-line">{addresses(skippedByName)} {skippedByName === 1 ? "wasn't" : "weren't"} checked because of {skippedByName === 1 ? 'its name' : 'their names'}. Only the last check from your file lists them.</p>
              {:else}
                {#if fileSkipped.addresses.length < skippedByName}
                  <p class="count">The first {formatCount(fileSkipped.addresses.length)} of {formatCount(skippedByName)} are listed.</p>
                {/if}
                <div class="table-scroll"><table class="data-table diag" aria-label="Addresses skipped because of their names">
                  <thead><tr><th>Address</th><th>Why it wasn't checked</th></tr></thead>
                  <tbody>
                    {#each fileSkipped.addresses as a (a.url)}
                      <tr><td class="mono">{a.url}</td><td>{IGNORED_WHY[a.state] ?? a.state}</td></tr>
                    {/each}
                  </tbody>
                </table></div>
              {/if}
            {/if}
          {/if}
        {/if}
      </section>
    {/if}

    <!-- Section 4: answered, but not a web page (Task 114): one scan's (?scan=, else the newest),
         folded, with its count. -->
    <section class="section" id="not-listed">
      {#if leftOutError}
        <h3 class="sub-title">Not listed</h3>
        <LoadError what="the addresses that weren't listed" error={leftOutError} whole onretry={refresh} />
      {:else if !leftOutScan}
        <h3 class="sub-title">Not listed</h3>
        <EmptyState icon="mdi:radar">No scans yet. Start one with <b>New scan</b> (<a href="/settings/discovery">Settings › Discovery</a>).</EmptyState>
      {:else}
        <details class="not-listed" bind:open={notListedOpen} data-testid="not-listed">
          <summary><h3 class="sub-title">Not listed ({formatCount(leftOut.length)})</h3></summary>
          <p class="count">
            From the {leftOutScan.intensity === 'file' ? 'check of your file' : 'scan'} of {fmtTime(leftOutScan.createdAt)}{leftOutScan.intensity === 'file' ? '' : ` (${leftOutScan.label || leftOutScan.cidr})`}.
            {#if leftOut.length > 0}
              {leftOut.length} address{leftOut.length === 1 ? '' : 'es'} answered, but not with a web page you
              can open, so Discovery didn't list {leftOut.length === 1 ? 'it' : 'them'}.
            {/if}
          </p>
          {#if leftOut.length === 0}
            <EmptyState icon="mdi:check-circle-outline">
              Nothing was left out of this scan: everything that answered was a web page you can open.
            </EmptyState>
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
                {#each leftOut as l (l.id)}
                  <tr>
                    <td>
                      <div class="mono">{l.host}</div>
                      {#if l.hostname && l.hostname !== l.host}
                        <div class="hostname mono">{l.hostname}</div>
                      {/if}
                      {#if leftOutPath(l)}
                        <div class="hostname mono">{leftOutPath(l)}</div>
                      {/if}
                      {#if l.gatewayNote}
                        <div class="muted small" data-testid="gateway-note">{l.gatewayNote}</div>
                      {/if}
                    </td>
                    <td class="mono">{l.port}</td>
                    <td>{l.reason}</td>
                  </tr>
                {/each}
              </tbody>
            </table></div>
          {/if}
        </details>
      {/if}
    </section>
  {/if}
</div>

{#if bootstrapSeed}
  <DetectorEditModal
    detector={bootstrapSeed}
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

  .icon-cell { width: 36px; text-align: center; }
  .actions-col { width: 1%; white-space: nowrap; }
  .actions { display: flex; gap: 0.5rem; align-items: center; }
</style>
