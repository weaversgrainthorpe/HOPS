<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import Icon from '@iconify/svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import FingerprintIcon from '$lib/components/FingerprintIcon.svelte';
  import FingerprintModal from '$lib/components/FingerprintModal.svelte';
  import { isAuthenticated, waitForAuthChecked } from '$lib/stores/auth';
  import { toast } from '$lib/stores/toast';
  import { confirm } from '$lib/stores/confirmModal';
  import {
    listFingerprints, deleteFingerprint, setFingerprintBuiltinOff, importFingerprints, exportFingerprints,
    categoryLabel, type Fingerprint, type ImportReport,
  } from '$lib/utils/api';
  import { SIGNED_OUT_TEXT } from '$lib/utils/answerText';
  import { filterFingerprints, pageOf, pageCount, type FingerprintSourceFilter } from '$lib/settings/fingerprintRows';

  let rows = $state<Fingerprint[]>([]);
  let limit = $state(5000);
  let loading = $state(true);
  let loadError = $state('');
  let actionError = $state('');
  let q = $state('');
  let source = $state<FingerprintSourceFilter>('all');
  let page = $state(0);
  // Set by a "Known as" link: show exactly that hash (not every hash containing the digits).
  let exactHash = $state<number | null>(null);

  let modalOpen = $state(false);
  let modalSeed = $state<Fingerprint | null>(null);

  let report = $state<ImportReport | null>(null);
  let importing = $state(false);
  let reportPage = $state(0);
  let refusedOnly = $state(false);
  const reportLines = $derived(report ? (refusedOnly ? report.lines.filter((l) => l.status === 'refused') : report.lines) : []);
  const reportPages = $derived(pageCount(reportLines.length));
  const reportShown = $derived(pageOf(reportLines, Math.min(reportPage, reportPages - 1)));
  let fileInput = $state<HTMLInputElement>();

  const SOURCE_LABEL: Record<string, string> = { builtin: 'Built-in', added: 'Added', imported: 'Imported' };

  const filtered = $derived(exactHash !== null ? rows.filter((r) => r.hash === exactHash) : filterFingerprints(rows, q, source));
  const pages = $derived(pageCount(filtered.length));
  const shown = $derived(pageOf(filtered, Math.min(page, pages - 1)));
  const counts = $derived({
    all: rows.length,
    builtin: rows.filter((r) => r.source === 'builtin').length,
    added: rows.filter((r) => r.source === 'added').length,
    imported: rows.filter((r) => r.source === 'imported').length,
  });

  // A new filter starts from the first page.
  function setSource(s: FingerprintSourceFilter) { source = s; page = 0; }
  function onQuery() { page = 0; exactHash = null; }

  onMount(async () => {
    await waitForAuthChecked();
    if (!$isAuthenticated) {
      goto('/settings', { replaceState: true });
      return;
    }
    // "Known as <name>" on a scan result links here with ?hash=<n>: start filtered to that entry.
    const h = new URLSearchParams(window.location.search).get('hash');
    if (h && /^-?\d+$/.test(h)) { q = h; exactHash = Number(h); }
    await refresh();
  });

  async function refresh() {
    loading = true;
    loadError = '';
    try {
      const resp = await listFingerprints();
      rows = resp?.fingerprints ?? [];
      limit = resp?.limit ?? limit;
    } catch (e) {
      // An error is never shown as an empty list: the table is replaced by the banner.
      loadError = e instanceof Error ? e.message : 'The fingerprints could not be loaded';
    } finally {
      loading = false;
    }
  }

  function openAdd() { modalSeed = null; modalOpen = true; }
  function openEdit(f: Fingerprint) { modalSeed = f; modalOpen = true; }
  async function saved() {
    modalOpen = false;
    toast.success('Fingerprint saved');
    await refresh();
  }

  async function handleDelete(f: Fingerprint) {
    actionError = '';
    const ok = await confirm({
      title: 'Delete fingerprint',
      message: `Delete the fingerprint for "${f.name}"? Scans will stop naming that favicon.`,
      confirmText: 'Delete',
      confirmStyle: 'danger',
    });
    if (!ok) return;
    try {
      await deleteFingerprint(f.hash);
      toast.success('Fingerprint deleted');
      await refresh();
    } catch (e) {
      actionError = `Couldn't delete "${f.name}": ${e instanceof Error ? e.message : 'delete failed'}`;
    }
  }

  async function toggleBuiltin(f: Fingerprint) {
    actionError = '';
    const off = f.enabled;
    try {
      await setFingerprintBuiltinOff(f.hash, off);
      await refresh();
    } catch (e) {
      actionError = `Couldn't switch ${off ? 'off' : 'on'} "${f.name}": ${e instanceof Error ? e.message : 'request failed'}`;
    }
  }

  async function onFileChosen(e: Event) {
    const el = e.currentTarget as HTMLInputElement;
    const file = el.files?.[0];
    if (!file) return;
    actionError = '';
    report = null;
    reportPage = 0;
    refusedOnly = false;
    importing = true;
    try {
      report = await importFingerprints(file);
      await refresh();
    } catch (err) {
      // A whole-file refusal: the server's reason, including the expected header.
      actionError = err instanceof Error && err.message === 'SESSION_EXPIRED'
        ? SIGNED_OUT_TEXT
        : `Not imported: ${err instanceof Error && err.message ? err.message : 'HOPS gave no reason'}`;
    } finally {
      importing = false;
      try { el.value = ''; } catch { /* some test environments forbid it */ }
    }
  }

  async function doExport() {
    actionError = '';
    try {
      const blob = await exportFingerprints();
      const url = window.URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = 'hops-icon-fingerprints.csv';
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      setTimeout(() => window.URL.revokeObjectURL(url), 1000);
    } catch (err) {
      actionError = err instanceof Error && err.message === 'SESSION_EXPIRED'
        ? SIGNED_OUT_TEXT
        : `Export failed: ${err instanceof Error && err.message ? err.message : 'HOPS gave no reason'}`;
    }
  }

  const NO_BUILTIN = 'This version ships no built-in fingerprints. Add your own, or import a list.';
</script>

<svelte:head>
  <title>Icon fingerprints — HOPS</title>
</svelte:head>

<div class="page">
  <a class="back-link" href="/settings/discovery"><span class="chevron" aria-hidden="true">‹</span> Discovery</a>
  <header class="section-header">
    <h2 class="section-title">Icon fingerprints</h2>
    <div class="section-actions">
      <Button variant="secondary" icon="mdi:upload" onclick={() => fileInput?.click()} disabled={importing}>Import CSV</Button>
      <Button variant="secondary" icon="mdi:download" onclick={doExport}>Export</Button>
      <Button variant="primary" icon="mdi:plus" onclick={openAdd}>Add fingerprint</Button>
    </div>
  </header>
  <input bind:this={fileInput} class="visually-hidden" type="file" accept=".csv,text/csv" aria-label="Import CSV file" onchange={onFileChosen} />

  <p class="lede">
    A website's small icon (favicon) can identify the service behind it, even when its page says nothing useful.
    Each fingerprint maps a favicon hash to a name, category and icon, and scans use the list after the detectors'
    own favicon hashes. Changes apply to the next scan. You can keep up to {limit.toLocaleString('en-GB')} fingerprints.
  </p>

  {#if actionError}
    <div class="error" role="alert">{actionError}</div>
  {/if}

  {#if report}
    <section class="report" aria-label="Import result">
      <p class="report-summary"><b>{report.added} added, {report.skipped} skipped, {report.refused} refused</b></p>
      {#if (report.storeErrors ?? 0) > 0}
        <p class="error" role="alert">{report.storeErrors} {report.storeErrors === 1 ? 'line' : 'lines'} could not be stored because of a database error; see Logs.</p>
      {/if}
      {#if report.blankLines > 0}<p class="muted small">{report.blankLines} blank {report.blankLines === 1 ? 'line' : 'lines'} ignored.</p>{/if}
      {#if report.lines.length > 0}
        {#if report.refused > 0}
          <label class="check"><input type="checkbox" bind:checked={refusedOnly} onchange={() => (reportPage = 0)} /> Refused only ({report.refused})</label>
        {/if}
        <div class="table-scroll">
          <table class="data-table" aria-label="Import report">
            <thead><tr><th>Line</th><th>Result</th><th>Hash</th><th>Detail</th></tr></thead>
            <tbody>
              {#each reportShown as l (l.line)}
                <tr class:refused={l.status === 'refused'}>
                  <td>{l.line}</td>
                  <td>{l.status}</td>
                  <td class="mono">{l.hash ?? ''}</td>
                  <td>{l.detail ?? ''}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
        {#if reportPages > 1}
          <nav class="pager" aria-label="Report pages">
            <button type="button" class="action" aria-label="Previous report page" disabled={reportPage <= 0} onclick={() => (reportPage = Math.max(0, reportPage - 1))}>‹ Previous</button>
            <span>Report page {Math.min(reportPage, reportPages - 1) + 1} of {reportPages}</span>
            <button type="button" class="action" aria-label="Next report page" disabled={reportPage >= reportPages - 1} onclick={() => (reportPage = Math.min(reportPages - 1, reportPage + 1))}>Next ›</button>
          </nav>
        {/if}
      {/if}
      <Button variant="secondary" onclick={() => (report = null)}>Dismiss report</Button>
    </section>
  {/if}

  {#if loading}
    <p class="muted">Loading…</p>
  {:else if loadError}
    <div class="error" role="alert">
      <p><b>The fingerprints could not be loaded.</b> {loadError}</p>
      <Button variant="secondary" icon="mdi:refresh" onclick={refresh}>Retry</Button>
    </div>
  {:else}
    <div class="filter-line">
      <input type="search" class="filter-input" aria-label="Filter fingerprints" placeholder="Filter by name, hash or category" bind:value={q} oninput={onQuery} />
      <div class="filter-toggles" role="group" aria-label="Show">
        <button type="button" aria-pressed={source === 'all'} onclick={() => setSource('all')}>All ({counts.all})</button>
        <button type="button" aria-pressed={source === 'builtin'} onclick={() => setSource('builtin')}>Built-in ({counts.builtin})</button>
        <button type="button" aria-pressed={source === 'added'} onclick={() => setSource('added')}>Added ({counts.added})</button>
        <button type="button" aria-pressed={source === 'imported'} onclick={() => setSource('imported')}>Imported ({counts.imported})</button>
      </div>
    </div>

    {#if filtered.length === 0}
      <div class="empty-state">
        <Icon icon="mdi:fingerprint" width="48" />
        {#if source === 'builtin' && counts.builtin === 0}
          <p>{NO_BUILTIN}</p>
        {:else if rows.length === 0}
          <p>No fingerprints yet. {NO_BUILTIN}</p>
        {:else}
          <p>No fingerprints match.</p>
        {/if}
      </div>
    {:else}
      <div class="table-scroll"><table class="data-table fingerprints">
        <thead>
          <tr><th>Icon</th><th>Name</th><th>Category</th><th>Hash</th><th>Source</th><th class="actions-col">Actions</th></tr>
        </thead>
        <tbody>
          {#each shown as f (f.hash)}
            <tr class:off={f.source === 'builtin' && !f.enabled}>
              <td class="icon-cell">
                <span class="icon-name">
                  <FingerprintIcon icon={f.icon} />
                  <span class="muted small">{f.icon}</span>
                </span>
              </td>
              <td><div class="name">{f.name}</div></td>
              <td>{categoryLabel(String(f.category))}</td>
              <td class="mono">{f.hash}</td>
              <td>
                <span class="badge badge--{f.source === 'builtin' ? 'info' : f.source === 'added' ? 'success' : 'neutral'}">{SOURCE_LABEL[f.source] ?? f.source}</span>
                {#if f.source === 'builtin' && !f.enabled}
                  <span class="badge badge--warning badge--pill">Switched off</span>
                {/if}
              </td>
              <td>
                <div class="actions">
                  {#if f.source === 'builtin'}
                    <Button variant="secondary" onclick={() => toggleBuiltin(f)}>{f.enabled ? 'Switch off' : 'Switch on'}</Button>
                  {:else}
                    <button type="button" class="action" aria-label="Edit {f.name}" onclick={() => openEdit(f)}><Icon icon="mdi:pencil" width="16" /> Edit</button>
                    <button type="button" class="action danger" aria-label="Delete {f.name}" onclick={() => handleDelete(f)}><Icon icon="mdi:trash-can" width="16" /> Delete</button>
                  {/if}
                </div>
              </td>
            </tr>
          {/each}
        </tbody>
      </table></div>

      {#if pages > 1}
        <nav class="pager" aria-label="Fingerprint pages">
          <button type="button" class="action" aria-label="Previous page" disabled={page <= 0} onclick={() => (page = Math.max(0, page - 1))}>‹ Previous</button>
          <span>Page {Math.min(page, pages - 1) + 1} of {pages}</span>
          <button type="button" class="action" aria-label="Next page" disabled={page >= pages - 1} onclick={() => (page = Math.min(pages - 1, page + 1))}>Next ›</button>
        </nav>
      {/if}
    {/if}
  {/if}
</div>

<!-- Mounted per opening so its fields start from the seed each time. -->
{#if modalOpen}
  <FingerprintModal open={modalOpen} seed={modalSeed} editing={modalSeed !== null} onSaved={saved} onClose={() => (modalOpen = false)} />
{/if}

<style>
  .page { color: var(--text-primary); }
  .muted { color: var(--text-secondary); }
  .muted.small { font-size: 0.82rem; }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
  .error { margin-bottom: 1rem; background: var(--bg-tertiary); border: 1px solid var(--color-error, #b00); border-radius: var(--radius-md); padding: 0.8rem 1rem; }
  .error p { margin: 0 0 0.5rem; }
  .report { margin-bottom: 1rem; border: 1px solid var(--border); border-radius: var(--radius-md); padding: 0.8rem 1rem; }
  .report-summary { margin: 0 0 0.5rem; }
  tr.refused td { color: var(--color-error, #b00); }
  .filter-line { display: flex; flex-wrap: wrap; gap: 0.6rem; align-items: center; margin-bottom: 1rem; }
  .filter-input { flex: 1 1 14rem; max-width: 24rem; padding: 0.45rem 0.6rem; background: var(--bg-tertiary); color: var(--text-primary); border: 1px solid var(--border); border-radius: 0.4rem; font: inherit; }
  table.fingerprints th, table.fingerprints td { padding: 0.6rem var(--space-3); font-size: 0.92rem; vertical-align: middle; }
  table.fingerprints tbody tr.off { opacity: 0.55; }
  .icon-name { display: inline-flex; align-items: center; gap: 0.4rem; }
  .name { font-weight: 500; }
  .mono { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
  .badge { text-transform: uppercase; letter-spacing: 0.04em; }
  .badge--warning.badge--pill { margin-left: 0.3rem; }
  .actions-col { width: 1%; white-space: nowrap; }
  .actions { display: flex; gap: 0.3rem; align-items: center; }
  .action {
    background: transparent; border: 1px solid var(--border); border-radius: var(--radius-md); padding: 0.3rem 0.5rem;
    color: var(--text-primary); cursor: pointer; display: inline-flex; align-items: center; gap: 0.25rem; font: inherit; font-size: 0.85rem;
  }
  .action:hover:not(:disabled) { background: var(--bg-tertiary); }
  .action:disabled { opacity: var(--disabled-opacity); cursor: not-allowed; }
  .action.danger { background: var(--danger-solid); border-color: var(--danger-solid); color: #fff; }
  .action.danger:hover { background: var(--danger-solid-hover); border-color: var(--danger-solid-hover); }
  .pager { display: flex; gap: 0.8rem; align-items: center; justify-content: center; margin-top: 1rem; }
</style>
