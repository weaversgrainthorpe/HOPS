<script lang="ts">
  // Settings › Discovery › Sites from a file (Task 126, owner-approved design; Task 142: only this file).
  // Pattern (tenet 12): the lede, then "What you can use" (ImportModal's Supported formats box), then ONE
  // input area copied from New scan's form (.form, .field, .actions: Upload a file or paste the text, one
  // primary Check file). Check file goes straight to Settings › Discovery, as Start scan does: the results show
  // there like a scan's, with every address of the file accounted for. The check is the latest scan (phase 3.7b:
  // HOPS keeps one, so a check replaces it). A chosen file's start is shown in the box, read-only (owner
  // 2026-12-12, phase 3.7c c8): only its first PREVIEW_BYTES are read for that, never the whole file. An upload that starts no check (nothing
  // found), or whose check HOPS couldn't show, says why here, in UploadResults (as Settings › Icons); one HOPS
  // refused (a scan or check running) says so in the page's alert. HOPS keeps no list of addresses between
  // checks: to check again, give it the file again.
  import { onMount, tick } from 'svelte';
  import { goto } from '$app/navigation';
  import Button from '$lib/components/shared/Button.svelte';
  import UploadButton from '$lib/components/shared/UploadButton.svelte';
  import Icon from '@iconify/svelte';
  import { sizeText } from '$lib/backgrounds/backgroundManage';
  import UploadResults from '$lib/components/shared/UploadResults.svelte';
  import { errorReason, withLead } from '$lib/utils/errors';
  import { isAuthenticated, waitForAuthChecked } from '$lib/stores/auth';
  import { toast } from '$lib/stores/toast';
  import {
    uploadFileCheck, type FileCheckAnswer,
  } from '$lib/utils/api';
  import { checkUploadSize, uploadLimitOf, formatMB } from '$lib/utils/uploadLimits';
  import { formatCount } from '$lib/utils/formatCount';
  import { FILE_ADDRESS_LIMIT } from '$lib/generated/limits';
  import { uploadLines, uploadNeedsCare, fileStart, LATEST_SCAN_PAGE } from '$lib/settings/fileSites';
  import { ALREADY_RULE } from '$lib/settings/onDashboards';

  let actionError = $state('');
  let pasted = $state('');
  // The file chosen with Upload a file, waiting for Check file (null: none). While one is chosen, the
  // paste box is off and shows the file's start (one rule, said under the box).
  let chosen = $state<File | null>(null);
  // The chosen file's start, as the box shows it; null: it doesn't look like text (the hint says so).
  let preview = $state<string | null>('');
  // Counts the files chosen, so a slow read of an earlier one never replaces a later choice.
  let picks = 0;
  let sending = $state(false);
  let report = $state<FileCheckAnswer | null>(null);
  // After Check file: the report takes the focus, and a live region says what it holds (a status
  // inserted already holding its words is often not read out).
  let reportHeading = $state<HTMLElement | null>(null);
  const reportLines = $derived(report ? uploadLines(report) : []);
  let errorBox = $state<HTMLElement | null>(null);
  let announce = $state('');
  // The words said when a check starts.
  const CHECK_STARTED = 'Started checking the addresses in your file';

  // The most HOPS reads: the Largest import file setting (owner 2026-12-12); undefined until read, or when it
  // can't be read (the about line then names the setting without its size).
  let fileLimit = $state<number | undefined>(undefined);

  onMount(async () => {
    await waitForAuthChecked();
    if (!$isAuthenticated) {
      goto('/settings', { replaceState: true }); // logged out: Settings asks for the password in place
      return;
    }
    fileLimit = await uploadLimitOf('fileSites');
  });

  async function send(text: File | string) {
    actionError = '';
    sending = true;
    announce = '';
    report = null;
    try {
      const r = await uploadFileCheck(text);
      if (r.scan) {
        // A check started: the latest scan's page shows its progress, then what it found (as Start scan).
        toast.success(CHECK_STARTED);
        await goto(LATEST_SCAN_PAGE);
        return;
      }
      report = r;
    } catch (e) {
      actionError = withLead("Couldn't check the addresses in your file", errorReason(e));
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

  /** Upload a file: the file fills the input area (its name and size, with × to remove it, and its start in the
   *  box); only Check file sends it (as itself). A file over the limit, or one the browser can't read, is
   *  refused here, and not kept. */
  async function onFileChosen(files: File[]) {
    const f = files[0];
    if (!f) return;
    const pick = ++picks;
    actionError = '';
    const tooBig = await checkUploadSize('fileSites', f);
    if (tooBig) {
      actionError = `Couldn't read "${f.name}": ${tooBig}`;
      await showOutcome();
      return;
    }
    let start: string | null;
    try {
      start = await fileStart(f);
    } catch (e) {
      if (pick !== picks) return;
      actionError = `Couldn't read "${f.name}": ${errorReason(e)}`;
      await showOutcome();
      return;
    }
    if (pick !== picks) return;
    chosen = f;
    preview = start;
  }

  /** Check file: the chosen file when there is one (the paste box is off meanwhile), sent as itself (its exact
   *  bytes, never read into text here: 3.7c review S2), else the text. */
  async function checkFile() {
    if (sending) return;
    const f = chosen;
    if (!f) {
      if (pasted.trim()) await send(pasted);
      return;
    }
    actionError = '';
    try {
      // A file moved, changed or deleted since it was chosen can't be read: said here, as itself, never as a lost
      // connection (one byte read, not the file).
      await f.slice(0, 1).arrayBuffer();
    } catch (e) {
      actionError = `Couldn't read "${f.name}": ${errorReason(e)}`;
      await showOutcome();
      return;
    }
    await send(f);
  }
</script>

<div class="page">
  <header class="section-header">
    <h2 class="section-title">Sites from a file</h2>
  </header>

  <p class="lede" data-testid="file-sites-lede">
    <b>Already have a list of your sites somewhere?</b> Give HOPS the file and it checks every address in it, the same
    way a scan does. A new check replaces your latest scan or check; its results show on Settings › Discovery. HOPS
    never keeps the file itself: to check again later, give it the file again.
  </p>

  <!-- What you can use: ImportModal's Supported formats box (tenet 12). Each row is read by
       backend/internal/discovery/fileaddrs.go (fileaddrs_sources_test.go has a file for each). -->
  <div class="supported-formats" data-testid="file-sources">
    <p class="formats-title">What you can use:</p>
    <ul>
      <li><strong>Browser bookmarks:</strong> Chrome, Edge or Firefox: Bookmarks › Export (an .html file), or a Windows favourite (a .url file). Only each bookmark's address is read.</li>
      <li><strong>Reverse proxy settings:</strong> Caddy (a Caddyfile or its JSON config), an nginx .conf, Traefik rules or Traefik labels in a Docker Compose file, an HAProxy or Apache config, an Nginx Proxy Manager export.</li>
      <li><strong>Local DNS or DHCP lists:</strong> a hosts file, Pi-hole or AdGuard local DNS records, Pi-hole's settings file (pihole.toml), an Unbound or dnsmasq config, your router's DHCP list (only its IP addresses are read, each tried on ports 80 and 443).</li>
      <li><strong>nmap results:</strong> the file from <code>-oX</code> or <code>-oG</code>.</li>
      <li><strong>Anything else:</strong> any text with addresses in it, e.g. a notes file or a spreadsheet saved as CSV.</li>
    </ul>
  </div>

  <p class="about" data-testid="file-sites-about">
    {#if fileLimit !== undefined}Any text file up to {formatMB(fileLimit)} (the Largest import file setting, on Settings ›
    Global settings › Uploads).{:else}Any text file up to the size set in Largest import file, on Settings › Global
    settings › Uploads.{/if} HOPS checks every web address in it, on your
    home network or on the internet: it opens each page to read its name and copies its icon into HOPS. An internet site's security certificate is checked: if it isn't valid, its row is named by its address and HOPS uses nothing from its page. It checks up to
    {formatCount(FILE_ADDRESS_LIMIT)} addresses from one file and lists the rest as not checked. Each address that answers with a page is a result of its own; addresses that open the same page share one. Behind a reverse proxy, a site's name is used, not the address it forwards to.
    {ALREADY_RULE}
  </p>

  <!-- What the last upload found (or why it failed), read out once: see showOutcome. -->
  <p class="sr-only" role="status" aria-live="polite" data-testid="upload-announce">{announce}</p>

  {#if actionError}
    <div class="alert-error notice" role="alert" tabindex="-1" bind:this={errorBox}>{actionError}</div>
  {/if}

  <!-- ONE input area, New scan's form (.form, .field, .actions): Upload a file, or paste the text into
       the box, then the one primary Check file. A chosen file's start shows in the box, read-only. -->
  <form class="form" data-testid="file-input-area" onsubmit={(e) => { e.preventDefault(); void checkFile(); }}>
    <div class="field">
      <div class="choose-row">
        <UploadButton what="a file" label="Upload a file" variant="secondary" multiple={false} inputLabel="Choose a file that lists your sites" accept={[]}
          uploading={sending} onfiles={(f) => void onFileChosen(f)} testid="file-sites-input" />
        {#if chosen}
          <!-- The chosen file: New scan's chip, with its × to remove it. -->
          <span class="chip" data-testid="chosen-file">
            <span class="chip-name">{chosen.name}</span> <span class="chip-size">({sizeText(chosen.size)})</span>
            <button type="button" class="chip-remove" onclick={() => { chosen = null; preview = ''; }} title="Remove" aria-label="Remove {chosen.name}">
              <Icon icon="mdi:close" width="14" />
            </button>
          </span>
        {/if}
        <label for="file-sites-text">or paste the text here:</label>
      </div>
      <!-- One box: the pasted text, or (while a file is chosen) the file's start, read-only. -->
      <textarea id="file-sites-text" value={chosen ? (preview ?? '') : pasted} oninput={(e) => { if (!chosen) pasted = e.currentTarget.value; }}
        rows="6" disabled={!!chosen} aria-describedby={chosen ? 'file-sites-chosen-hint' : undefined}
        placeholder={chosen ? "" : "https://nas.lan:5001\ngrafana.lan\n192.168.1.20:8080"}></textarea>
      {#if chosen}
        <div class="hint" id="file-sites-chosen-hint" data-testid="chosen-hint">{#if preview === null}HOPS can't show the start of this file: it doesn't look like text. Check file still sends it, and HOPS says what it found in it.{:else}This is the start of the file you chose. Check file reads all of it.{/if} To paste text instead, remove the file (×).</div>
      {/if}
    </div>
    <div class="actions">
      <Button type="submit" variant="primary" icon="mdi:magnify" loading={sending} disabled={(!chosen && !pasted.trim()) || sending}>
        {sending ? 'Checking…' : 'Check file'}
      </Button>
    </div>
    {#if sending}
      <!-- While HOPS reads the file (inside the upload, which may take minutes): the restore status's info line
           (Settings › Backups), saying how long it can take and what to do meanwhile. -->
      <p class="status-banner boxed tone-info" role="status" data-testid="file-reading">
        <Icon icon="mdi:information-outline" width="18" />
        <span>HOPS is reading your file. A big file can take a few minutes on a small computer, such as a Raspberry Pi:
          keep this page open until it's done.</span>
      </p>
    {/if}
  </form>

  {#if report}
    <!-- An upload that started no check (nothing found), or whose check HOPS couldn't show: what it found and
         why, here (UploadResults' lines form, as Settings › Icons). One that started a check went to its results. -->
    <UploadResults summary={reportLines[0] ?? ''} lines={reportLines.slice(1)} warn={uploadNeedsCare(report)}
      bind:heading={reportHeading} ondismiss={() => (report = null)} data-testid="upload-report" />
  {/if}
</div>

<style>
  /* Width, title and header-action layout come from the settings shell. */
  .page { color: var(--text-primary); }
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
</style>
