<script lang="ts">
  import { formatCount } from '$lib/utils/formatCount';
  import UploadButton from '$lib/components/shared/UploadButton.svelte';
  import { downloadBlob, downloadName } from '$lib/utils/download';
  import SearchField from '$lib/components/shared/SearchField.svelte';
  import { onMount, tick } from 'svelte';
  import { markRow, pageHolding } from '$lib/utils/revealRow';
  import { goto, afterNavigate } from '$app/navigation';
  import Button from '$lib/components/shared/Button.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { errorReason } from '$lib/utils/errors';
  import FingerprintIcon from '$lib/components/FingerprintIcon.svelte';
  import SiteIconPicture from '$lib/components/admin/SiteIconPicture.svelte';
  import FingerprintModal from '$lib/components/FingerprintModal.svelte';
  import { isAuthenticated, waitForAuthChecked } from '$lib/stores/auth';
  import { toast } from '$lib/stores/toast';
  import { confirm } from '$lib/stores/confirmModal';
  import {
    listFingerprints, deleteFingerprint, setFingerprintBuiltinOff, importFingerprints, exportFingerprints,
    type Fingerprint, type ImportReport,
  } from '$lib/utils/api';
  import { discoveryCategories, loadDiscoveryCategories, categoryShown } from '$lib/settings/discoveryCategories';
  import { SIGNED_OUT_TEXT } from '$lib/utils/answerText';
  import { filterFingerprints, type FingerprintSourceFilter } from '$lib/settings/fingerprintRows';
  import Pager from '$lib/components/shared/Pager.svelte';
  import EmptyState from '$lib/components/shared/EmptyState.svelte';
  import { clearLabel, nothingMatches } from '$lib/utils/noMatch';
  import { paginate, readPageSize } from '$lib/utils/pager';

  let rows = $state<Fingerprint[]>([]);
  let limit = $state(5000);
  let loading = $state(true);
  let loadError = $state('');
  let actionError = $state('');
  let q = $state('');
  let source = $state<FingerprintSourceFilter>('all');
  // The shared pager (1-based pages, rows per page remembered in this browser per list).
  const LIST_KEY = 'settings-fingerprints';
  const REPORT_KEY = 'settings-fingerprints-report';
  let page = $state(1);
  let pageSize = $state(readPageSize(LIST_KEY));
  // Set by a "Known as" link (?hash=, an internal key): show exactly that fingerprint. The search box
  // then shows its name, never the number.
  let exactHash = $state<number | null>(null);

  let modalOpen = $state(false);
  let modalSeed = $state<Fingerprint | null>(null);

  let report = $state<ImportReport | null>(null);
  /** The chosen file while its preview shows (Task 74 D11): nothing is imported until Import is clicked. */
  let pending = $state<File | null>(null);
  let importing = $state(false);
  let reportPage = $state(1);
  let reportSize = $state(readPageSize(REPORT_KEY));
  let refusedOnly = $state(false);
  let filedOnly = $state(false);
  // A line filed under Other is never hidden by "Refused only": both are lines to look at.
  const reportLines = $derived(
    report
      ? filedOnly
        ? report.lines.filter((l) => l.filedUnderOther)
        : refusedOnly
          ? report.lines.filter((l) => l.status === 'refused' || l.filedUnderOther)
          : report.lines
      : []
  );
  // How many lines of the last import were filed under Other: said on the page until the next
  // import, also after Dismiss report (the fingerprints themselves just show Other).
  let filedNotice = $state(0);
  const filedSentence = (n: number) =>
    n === 1
      ? "1 line was added under Other: its category isn't on this HOPS (see Detail)."
      : `${n} lines were added under Other: their category isn't on this HOPS (see Detail).`;
  const reportShown = $derived(paginate(reportLines, reportPage, reportSize).items);

  const SOURCE_LABEL: Record<string, string> = { builtin: 'Built-in', added: 'Yours', imported: 'Imported' };

  const filtered = $derived(exactHash !== null ? rows.filter((r) => r.hash === exactHash) : filterFingerprints(rows, q, source, categoryLabel));
  // Each row's category, named from the server's list (one that no longer exists shows as Other, with the row's note).
  function categoryLabel(slug: string): string {
    return categoryShown($discoveryCategories.list, slug).name;
  }
  const shown = $derived(paginate(filtered, page, pageSize).items);
  const counts = $derived({
    all: rows.length,
    builtin: rows.filter((r) => r.source === 'builtin').length,
    added: rows.filter((r) => r.source === 'added').length,
    imported: rows.filter((r) => r.source === 'imported').length,
  });

  // A new filter starts from the first page.
  function setSource(s: FingerprintSourceFilter) { source = s; page = 1; }
  function onQuery() { page = 1; exactHash = null; }
  // No match: "Nothing matches …", and the button resets the search and the Show chips.
  const chosen = $derived([source !== 'all' ? (SOURCE_LABEL[source] ?? source) : '']);
  let searchBox = $state<HTMLInputElement>();
  function clearFind() { q = ''; exactHash = null; source = 'all'; page = 1; }

  onMount(async () => {
    await waitForAuthChecked();
    if (!$isAuthenticated) {
      goto('/settings', { replaceState: true });
      return;
    }
    await refresh();
  });

  // "Known as <name>" on a scan result, or "Already recognised as <name>" in Add fingerprint, links here
  // with ?hash=<n>: show that entry, named in the search box (also when already on this page).
  afterNavigate(({ to }) => {
    const h = to?.url.searchParams.get('hash');
    if (h && /^-?\d+$/.test(h)) {
      exactHash = Number(h);
      page = 1;
      nameExact();
    }
  });

  /** The search box shows the linked fingerprint's name (once the list is loaded). */
  function nameExact() {
    if (exactHash === null) return;
    const row = rows.find((r) => r.hash === exactHash);
    q = row ? row.name : '';
  }

  async function refresh() {
    loading = true;
    loadError = '';
    void loadDiscoveryCategories();
    try {
      const resp = await listFingerprints();
      rows = resp?.fingerprints ?? [];
      limit = resp?.limit ?? limit;
      nameExact();
    } catch (e) {
      // An error is never shown as an empty list: the table is replaced by the banner.
      loadError = errorReason(e);
    } finally {
      loading = false;
    }
  }

  function openAdd() { modalSeed = null; modalOpen = true; }
  function openEdit(f: Fingerprint) { modalSeed = f; modalOpen = true; }
  async function saved(f: Fingerprint) {
    modalOpen = false;
    toast.success(`Saved "${f.name}"`);
    await refresh();
    await revealFingerprint(f.hash);
  }

  /**
   * Your fingerprint was just added or changed: clear a search or chip that hides it, show the page
   * that holds it and mark it briefly ($lib/utils/revealRow), so it never lands unseen.
   */
  async function revealFingerprint(hash: number) {
    const mine = (r: Fingerprint) => r.hash === hash && r.source !== 'builtin';
    if (!filtered.some(mine) && rows.some(mine)) {
      q = '';
      exactHash = null;
      source = 'all';
      await tick();
    }
    const p = pageHolding(filtered, mine, pageSize);
    if (p) page = p;
    const row = rows.find(mine);
    if (row) await markRow(`tbody[data-fingerprint="${CSS.escape(rowKey(row))}"]`);
  }

  async function handleDelete(f: Fingerprint) {
    actionError = '';
    const ok = await confirm({
      title: `Delete "${f.name}"?`,
      message: "Scans will stop naming sites by this site icon. This can't be undone.",
      confirmText: 'Delete',
      confirmStyle: 'danger',
    });
    if (!ok) return;
    try {
      await deleteFingerprint(f.hash);
      toast.success(`Deleted "${f.name}"`);
      await refresh();
    } catch (e) {
      actionError = `Couldn't delete "${f.name}": ${errorReason(e)}`;
    }
  }

  // A switch that is refused says why on its own row (for example: your own
  // fingerprint uses this icon, so delete that one first).
  let rowError = $state<{ key: string; message: string } | null>(null);
  const rowKey = (f: Fingerprint) => `${f.source}:${f.hash}`;

  async function toggleBuiltin(f: Fingerprint) {
    actionError = '';
    rowError = null;
    const off = f.enabled;
    try {
      await setFingerprintBuiltinOff(f.hash, off);
      await refresh();
    } catch (e) {
      rowError = { key: rowKey(f), message: `Couldn't turn ${off ? 'off' : 'on'} "${f.name}": ${errorReason(e)}` };
    }
  }

  /** A file was chosen: HOPS checks it and shows what it would do (the preview); nothing is stored yet. */
  async function onFileChosen(files: File[]) {
    const file = files[0];
    if (!file) return;
    await run(file, true);
  }

  async function run(file: File, preview: boolean) {
    actionError = '';
    report = null;
    reportPage = 1;
    refusedOnly = false;
    filedOnly = false;
    filedNotice = 0;
    pending = null;
    importing = true;
    try {
      report = await importFingerprints(file, preview);
      if (preview) pending = file;
      else {
        filedNotice = report.filedUnderOther ?? 0;
        await refresh();
      }
    } catch (err) {
      // A whole-file refusal: the server's reason, including the expected header.
      actionError = err instanceof Error && err.message === 'SESSION_EXPIRED'
        ? SIGNED_OUT_TEXT
        : `Not imported: ${errorReason(err)}`;
    } finally {
      importing = false;
    }
  }

  function cancelImport() {
    pending = null;
    report = null;
  }

  /** A line's result in words: what it will do (the preview) or what it did. */
  const resultWord = (status: string) =>
    pending
      ? (status === 'added' ? 'Will be added' : status === 'skipped' ? 'Will be skipped' : 'Refused')
      : (status === 'added' ? 'Added' : status === 'skipped' ? 'Skipped' : 'Refused');

  const NOTHING_TO_EXPORT = "There are no fingerprints of your own to export. Built-in fingerprints aren't exported: they come with HOPS.";

  async function doExport() {
    actionError = '';
    // Export saves your own fingerprints only. With the list loaded and none of yours in it, say so
    // and download nothing (if the list failed to load, the server answers instead).
    if (!loading && !loadError && !rows.some((r) => r.source !== 'builtin')) {
      actionError = NOTHING_TO_EXPORT;
      return;
    }
    try {
      const blob = await exportFingerprints();
      // A file with only the heading line holds nothing: say so, never download it as a result.
      const written = (await blob.text()).split(/\r?\n/).filter((l) => l.trim() !== '').length - 1;
      if (written < 1) {
        actionError = NOTHING_TO_EXPORT;
        return;
      }
      downloadBlob(blob, downloadName('icon fingerprints', 'csv'));
      toast.success(`Exported ${written} ${written === 1 ? 'fingerprint' : 'fingerprints'}`);
    } catch (err) {
      actionError = err instanceof Error && err.message === 'SESSION_EXPIRED'
        ? SIGNED_OUT_TEXT
        : `Couldn't export: ${errorReason(err)}`;
    }
  }

  const NO_BUILTIN = 'This version ships no built-in fingerprints. Add your own, or import a list.';
</script>

<div class="page">
  <header class="section-header">
    <h2 class="section-title">Icon fingerprints</h2>
    <div class="section-actions">
      <UploadButton what="CSV" label="Import CSV" icon="mdi:import" variant="secondary" multiple={false} inputLabel="Import CSV file" accept={['.csv', 'text/csv']} uploading={importing} disabled={!!pending} onfiles={(f) => void onFileChosen(f)} />
      <ActionButton action="export" onclick={doExport} />
      <ActionButton action="add" label="Add fingerprint" onclick={openAdd} />
    </div>
  </header>

  <p class="lede">
    HOPS recognises a site by its icon (the small picture in a browser tab), even when its page says nothing useful.
    Each fingerprint matches a site's icon to a name, category and icon. Scans check this list after the detectors. Changes apply to the next scan. Export saves your own fingerprints only. You can keep up to {formatCount(limit)} fingerprints.
  </p>

  {#if actionError}
    <div class="alert-error notice" role="alert">{actionError}</div>
  {/if}

  {#if filedNotice > 0}
    <p class="alert-warning notice" role="status" data-testid="filed-under-other">
      {filedSentence(filedNotice)}{#if !report} Their fingerprints show the category Other; edit one to choose another.{/if}
    </p>
  {/if}

  {#if report}
    <section class="report" aria-label={pending ? 'What the import will do' : 'Import result'}>
      {#if pending}
        <p class="report-summary" data-testid="import-preview">
          <b>"{pending.name}" would add {report.added}, skip {report.skipped} and refuse {report.refused}.</b>
          Nothing is imported until you click Import. Fingerprints you already have are never replaced.
        </p>
      {:else}
        <p class="report-summary"><b>{report.added} added, {report.skipped} skipped, {report.refused} refused</b></p>
      {/if}
      {#if (report.storeErrors ?? 0) > 0}
        <p class="alert-error notice" role="alert">{report.storeErrors} {report.storeErrors === 1 ? 'line' : 'lines'} {pending ? "couldn't be checked" : 'could not be stored'} because of a database error; see Settings › Logs.</p>
      {/if}
      {#if report.blankLines > 0}<p class="muted small">{report.blankLines} blank {report.blankLines === 1 ? 'line' : 'lines'} ignored.</p>{/if}
      {#if report.lines.length > 0}
        {#if report.refused > 0}
          <label class="check"><input type="checkbox" bind:checked={refusedOnly} onchange={() => { filedOnly = false; reportPage = 1; }} /> Refused only ({report.refused}){#if filedNotice > 0}, with the lines filed under Other{/if}</label>
        {/if}
        {#if filedNotice > 0}
          <label class="check"><input type="checkbox" bind:checked={filedOnly} onchange={() => { refusedOnly = false; reportPage = 1; }} /> Filed under Other only ({filedNotice})</label>
        {/if}
        <div class="table-scroll">
          <table class="data-table" aria-label="Import report">
            <thead><tr><th>Line</th><th>Result</th><th>Icon code</th><th>Detail</th></tr></thead>
            <tbody>
              {#each reportShown as l (l.line)}
                <tr class:refused={l.status === 'refused'}>
                  <td>{l.line}</td>
                  <td>{resultWord(l.status)}</td>
                  <td class="mono">{l.hash ?? ''}</td>
                  <td>{l.detail ?? ''}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
        <Pager listKey={REPORT_KEY} total={reportLines.length} bind:page={reportPage} bind:size={reportSize} name="Import report lines" />
      {/if}
      {#if pending}
        <div class="preview-actions">
          <ActionButton action="cancel" onclick={cancelImport} />
          <Button variant="primary" icon="mdi:import" loading={importing} disabled={report.added === 0} onclick={() => pending && void run(pending, false)}>
            {report.added === 0 ? 'Nothing to import' : `Import ${report.added} ${report.added === 1 ? 'fingerprint' : 'fingerprints'}`}
          </Button>
        </div>
      {:else}
        <ActionButton action="dismiss" small label="Dismiss report" onclick={() => (report = null)} />
      {/if}
    </section>
  {/if}

  {#if $discoveryCategories.error}
    <!-- Without the list each category shows by its stored name, never as a guess. -->
    <LoadError what="the discovery categories" error={$discoveryCategories.error} stale={$discoveryCategories.loaded} retryLabel="Retry the discovery categories" onretry={loadDiscoveryCategories} />
  {/if}
  {#if loading}
    <p class="muted">Loading…</p>
  {:else if loadError}
    <LoadError what="the fingerprints" error={loadError} onretry={refresh} />
  {:else}
    <div class="filter-line">
      <SearchField class="filter-input" bind:value={q} bind:input={searchBox} placeholder="Name or category…" oninput={onQuery}
        found={filtered.length} total={rows.length} narrowed={source !== 'all' || exactHash !== null} />
      <div class="filter-toggles" role="group" aria-label="Show">
        <button type="button" aria-pressed={source === 'all'} onclick={() => setSource('all')}>All <span class="count" aria-label={`${counts.all} in all`}>{counts.all}</span></button>
        <button type="button" aria-pressed={source === 'builtin'} onclick={() => setSource('builtin')}>Built-in <span class="count" aria-label={`${counts.builtin} in all`}>{counts.builtin}</span></button>
        <button type="button" aria-pressed={source === 'added'} onclick={() => setSource('added')}>Yours <span class="count" aria-label={`${counts.added} in all`}>{counts.added}</span></button>
        <button type="button" aria-pressed={source === 'imported'} onclick={() => setSource('imported')}>Imported <span class="count" aria-label={`${counts.imported} in all`}>{counts.imported}</span></button>
      </div>
    </div>

    {#if filtered.length === 0}
      {#if rows.length === 0}
        <EmptyState icon="mdi:fingerprint" text={`No fingerprints yet. ${NO_BUILTIN}`} />
      {:else if source === 'builtin' && counts.builtin === 0 && !q.trim()}
        <EmptyState icon="mdi:fingerprint" text={NO_BUILTIN} />
      {:else}
        <EmptyState text={nothingMatches(q, chosen)} clear={{ label: clearLabel(chosen), onclick: clearFind, focus: () => searchBox }} />
      {/if}
    {:else}
      <div class="table-scroll"><table class="data-table fingerprints">
        <thead>
          <tr><th>Icon</th><th>Name</th><th>Category</th><th>Site icon</th><th>Source</th></tr>
        </thead>
        <!-- Each fingerprint is its own <tbody>: its fields, then a full-width line with its actions (as
             Discovery's results and Detectors), so the buttons are always inside the table. -->
        {#each shown as f (rowKey(f))}
          <tbody class="fingerprint row-group" class:off={f.source === 'builtin' && !f.enabled} data-fingerprint={rowKey(f)}>
            <tr class="fields">
              <td class="icon-cell">
                <span class="icon-name">
                  <FingerprintIcon icon={f.icon} />
                  <span class="muted small">{f.icon}</span>
                </span>
              </td>
              <td><div class="name">{f.name}</div></td>
              <td>
                {categoryLabel(String(f.category))}
                {#if f.categoryNote}<div class="muted small cat-note" data-testid="category-note">{f.categoryNote}</div>{/if}
              </td>
              <td class="site-icon-cell"><SiteIconPicture dataUrl={f.siteIcon ?? ''} fallback={f.icon} /></td>
              <td>
                <span class="badge badge--{f.source === 'builtin' ? 'info' : f.source === 'added' ? 'success' : 'neutral'}">{SOURCE_LABEL[f.source] ?? f.source}</span>
                {#if f.source === 'builtin' && !f.enabled}
                  <span class="badge badge--warning badge--pill">Off</span>
                {/if}
              </td>
            </tr>
            <tr class="actions-line">
              <td colspan="5">
                <div class="row-actions" role="group" aria-label="Actions for {f.name}">
                  {#if f.source === 'builtin'}
                    <ActionButton action={f.enabled ? 'turn-off' : 'turn-on'} small ariaLabel="{f.enabled ? 'Turn off' : 'Turn on'} {f.name}" onclick={() => toggleBuiltin(f)} />
                  {:else}
                    <ActionButton action="edit" small ariaLabel="Edit {f.name}" onclick={() => openEdit(f)} />
                    <ActionButton action="delete" small ariaLabel="Delete {f.name}" onclick={() => handleDelete(f)} />
                  {/if}
                </div>
                {#if rowError && rowError.key === rowKey(f)}
                  <p class="row-error" role="alert">{rowError.message}</p>
                {/if}
              </td>
            </tr>
          </tbody>
        {/each}
      </table></div>

      <Pager listKey={LIST_KEY} total={filtered.length} bind:page bind:size={pageSize} name="Fingerprints" />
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
  .muted.small { font-size: var(--font-small); }
  .notice { margin: 0 0 1rem; }
  .report { margin-bottom: 1rem; border: 1px solid var(--border); border-radius: var(--radius-md); padding: 0.8rem 1rem; }
  .report-summary { margin: 0 0 0.5rem; }
  .preview-actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 0.5rem; margin-top: 0.75rem; }
  tr.refused td { color: var(--color-error-text); }
  .row-error { margin: 0.25rem 0 0; color: var(--color-error-text); font-size: var(--font-small); max-width: 22rem; white-space: normal; }
  .filter-line { display: flex; flex-wrap: wrap; gap: 0.6rem; align-items: center; margin-bottom: 1rem; }
  .filter-line :global(.filter-input) { flex: 1 1 14rem; max-width: 24rem; }
  table.fingerprints th, table.fingerprints td { padding: 0.6rem var(--space-3); font-size: var(--font-small); vertical-align: middle; }
  table.fingerprints tbody.off { opacity: 0.55; }
  /* One fingerprint = one <tbody class="row-group"> (app.css), as Discovery's results and Detectors. */
  .icon-name { display: inline-flex; align-items: center; gap: 0.4rem; }
  .name { font-weight: 500; }
  .mono { font-family: var(--font-mono); }
  .badge--warning.badge--pill { margin-left: 0.3rem; }
</style>
