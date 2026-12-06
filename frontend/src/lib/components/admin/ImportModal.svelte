<script lang="ts">
  import UploadButton from '$lib/components/shared/UploadButton.svelte';
  import { countWords } from '$lib/utils/formatCount';
  import { errorReason } from '$lib/utils/errors';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Icon from '@iconify/svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import Modal from '$lib/components/shared/Modal.svelte';
  import { importConfig, previewImport, httpStatusOf } from '$lib/utils/api';
  import {
    importProblems, importNotes, initialChoices, choicesReady, allSkipped, summaryLines, previewReading, importingText, copyInFor, copyInLine, importFileDescription,
    type ImportChoice, type ImportPreview
  } from '$lib/utils/importResult';
  import { sizeText } from '$lib/backgrounds/backgroundManage';
  import { toast } from '$lib/stores/toast';
  import { beingEditedRefusal } from '$lib/stores/editSession';

  interface Props {
    onClose: () => void;
    onImportSuccess?: () => void;
  }

  let { onClose, onImportSuccess }: Props = $props();
  // Choosing a file reads it at once (a dry run on the server: nothing is imported or saved) and
  // shows HOPS's reading of it: what kind of file it is, what it will bring in and leave out, and
  // each name clash with a choice. Only Import imports.
  let checking = $state(false);
  let importing = $state(false);
  let error = $state<string | null>(null);
  let preview = $state<ImportPreview | null>(null);
  // HOPS read the file and refused it (it can't be imported): Import is off, and says why.
  let refused = $state<string | null>(null);
  // The preview couldn't be made (HOPS unreachable, or it failed): said, and Import stays on.
  let previewFailed = $state<string | null>(null);
  let choices = $state<(ImportChoice | null)[]>([]);
  // What the import did, shown until the dialog is closed.
  let done = $state<{ message: string; lines: string[]; notes: string[] } | null>(null);
  // Set when the import was saved but part of it failed: shown as a warning
  // that stays until the user closes the dialog.
  let partial = $state<{ message: string; lines: string[]; problems: string[]; notes: string[] } | null>(null);
  let selectedFile = $state<File | null>(null);
  let autoMatchIcons = $state(true);
  // Each choice of file is its own check; an older answer that arrives late is dropped.
  let checkSeq = 0;

  // A reading with no tiles in it is nothing to import, never "everything comes across".
  const emptyReading = $derived(!!preview?.counts && preview.counts.tiles === 0);
  const ready = $derived(preview ? !emptyReading && choicesReady(preview.dashboards, choices) : !!previewFailed && !!selectedFile);
  const nothing = $derived(allSkipped(choices));
  const reading = $derived(preview ? previewReading(preview, autoMatchIcons) : null);
  // The pictures it will copy in from other sites, for the dashboards not skipped (fix round 2, M8).
  const copyIn = $derived(preview ? copyInFor(preview, choices) : { backgrounds: 0, icons: 0 });
  const copyLine = $derived(copyInLine(copyIn));
  const copyTotal = $derived(copyIn.backgrounds + copyIn.icons);

  function clearFile() {
    checkSeq++;
    selectedFile = null;
    preview = null;
    refused = null;
    previewFailed = null;
    choices = [];
    error = null;
    checking = false;
  }

  function handleFileChange(files: File[]) {
    clearFile();
    selectedFile = files[0] || null;
    if (selectedFile) void handleCheck(selectedFile);
  }

  async function handleCheck(file: File) {
    const seq = ++checkSeq;
    checking = true;
    try {
      const p = await previewImport(file);
      if (seq !== checkSeq) return;
      preview = p;
      choices = initialChoices(p.dashboards);
    } catch (err) {
      if (seq !== checkSeq) return;
      const status = httpStatusOf(err);
      const reason = err instanceof Error && err.message ? err.message : errorReason(err);
      // HOPS answered and refused the file: it can't be imported. Anything else (no answer, or HOPS
      // failed) is a preview that couldn't be made, never "nothing to import".
      if (status !== undefined && status >= 400 && status < 500) refused = reason;
      else previewFailed = reason;
    } finally {
      if (seq === checkSeq) checking = false;
    }
  }

  /** Replacing a dashboard that has an open edit session or a parked draft is refused (nothing is sent). */
  function replaceRefusal(p: ImportPreview): string {
    for (const [i, row] of p.dashboards.entries()) {
      if (choices[i] !== 'replace' || !row.clash) continue;
      const why = beingEditedRefusal(row.clash.id, row.clash.name, 'Not imported', 'import');
      if (why) return why;
    }
    return '';
  }

  async function handleImport() {
    if (!selectedFile || !ready) return;
    if (preview) {
      const refusedEdit = replaceRefusal(preview);
      if (refusedEdit) {
        error = refusedEdit;
        return;
      }
    }
    importing = true;
    error = null;
    partial = null;
    try {
      // With no preview, HOPS checks the file again as it imports, and a dashboard whose name or
      // address is taken is added beside yours (named "… (Imported)").
      const result = await importConfig(
        selectedFile,
        preview
          ? { autoMatchIcons, choices: choices as ImportChoice[], targets: preview.dashboards.map((d) => d.clash?.id ?? '') }
          : { autoMatchIcons }
      );
      const lines = result.summary ? summaryLines(result.summary) : [];
      const message = result.message || 'Import finished.';
      const problems = importProblems(result);
      // What changed that needs nothing from the admin (a folder made bigger): shown with a success, and beside the
      // problems when there are any, under its own heading, never as a problem (review 3.6c list r5, R5-4; r6, R6-3).
      const notes = importNotes(result);
      if (problems.length > 0) {
        // Saved, but not completely: never a plain green box.
        partial = { message, lines, problems, notes };
        toast.warning('Imported with problems \u2014 see the import dialog');
      } else {
        done = { message, lines, notes };
        toast.success('Import finished');
      }
      preview = null;
      onImportSuccess?.(); // show what was saved
    } catch (err) {
      error = err instanceof Error && err.message ? err.message : `Not imported: ${errorReason(err)}`;
      toast.error('Not imported — see the message in the Import dialog.');
    } finally {
      importing = false;
    }
  }
</script>

<Modal
  id="import-config"
  title="Import dashboards"
  titleIcon="mdi:import"
  onClose={onClose}
  size="medium"
>
  {#if error}
    <div class="alert alert-error" role="alert" data-testid="import-error">
      <Icon icon="mdi:alert-circle-outline" width="24" />
      <span>{error}</span>
    </div>
  {/if}

  {#if done}
    <div class="alert alert-success" data-testid="import-success">
      <Icon icon="mdi:check-circle-outline" width="24" />
      <div>
        <p class="alert-title">{done.message}</p>
        {#if done.lines.length}
          <ul data-testid="import-summary">
            {#each done.lines as line, i (i)}
              <li>{line}</li>
            {/each}
          </ul>
        {/if}
        {#if done.notes.length}
          <!-- NoticesBanner's group for lines that need little or nothing: the same words, element and look (app.css
               .line-group; tenet 12; review 3.6c list r6, R6-3; r7, R7-6). -->
          <div class="line-group">
            <strong class="line-group-heading">You may want to look at</strong>
            <ul data-testid="import-notes">
              {#each done.notes as note, i (i)}
                <li>{note}</li>
              {/each}
            </ul>
          </div>
        {/if}
      </div>
    </div>
  {/if}

  {#if partial}
    <div class="alert alert-warning" role="alert" data-testid="import-warning">
      <Icon icon="mdi:alert-outline" width="24" />
      <div>
        <p class="alert-title">Imported, but not everything succeeded</p>
        <p>{partial.message}</p>
        {#if partial.lines.length}
          <ul data-testid="import-summary">
            {#each partial.lines as line, i (i)}
              <li>{line}</li>
            {/each}
          </ul>
        {/if}
        <!-- Each group under its own heading, in NoticesBanner's look (app.css .line-group; review 3.6c list r7, R7-6). -->
        <div class="line-group">
          <strong class="line-group-heading">Check these</strong>
          <ul data-testid="import-problems">
            {#each partial.problems as problem, i (i)}
              <li>{problem}</li>
            {/each}
          </ul>
        </div>
        {#if partial.notes.length}
          <div class="line-group">
            <strong class="line-group-heading">You may want to look at</strong>
            <ul data-testid="import-notes">
              {#each partial.notes as note, i (i)}
                <li>{note}</li>
              {/each}
            </ul>
          </div>
        {/if}
      </div>
    </div>
  {/if}

  {#if !done && !partial}
    <p class="description">Choose a file. HOPS reads it and shows what it will bring in before anything is imported.</p>

    <div class="file-input-container">
      <UploadButton
        what="file"
        label={selectedFile ? 'Choose another file' : 'Select file'}
        icon="mdi:folder-open-outline"
        variant="secondary"
        multiple={false}
        inputLabel="File to import"
        accept={['.json', '.yml', '.yaml', '.sqlite']}
        testid="import-file"
        onfiles={handleFileChange}
      />
      {#if selectedFile}
        <!-- The chosen file: Sites from a file's chip (name, size, × to remove it). -->
        <span class="chip" data-testid="import-chosen-file">
          <span class="chip-name">{selectedFile.name}</span> <span class="chip-size">({sizeText(selectedFile.size)})</span>
          <button type="button" class="chip-remove" onclick={clearFile} disabled={importing} title="Remove" aria-label="Remove {selectedFile.name}">
            <Icon icon="mdi:close" width="14" />
          </button>
        </span>
      {/if}
    </div>

    {#if checking}
      <p class="description" role="status" data-testid="import-checking">Reading the file…</p>
    {/if}

    {#if refused}
      <div class="alert alert-error" role="alert" data-testid="import-refused">
        <Icon icon="mdi:alert-circle-outline" width="24" />
        <span>{refused}</span>
      </div>
    {/if}

    {#if previewFailed}
      <div class="alert alert-warning" role="alert" data-testid="import-preview-failed">
        <Icon icon="mdi:alert-outline" width="24" />
        <div>
          <p class="alert-title">HOPS couldn't show what this file will bring in</p>
          <p>{previewFailed}</p>
          <p>You can still import it: HOPS checks the file again as it imports, and a dashboard whose name or address you already use is added beside yours, with "(Imported)" in its name.</p>
        </div>
      </div>
    {/if}

    {#if preview && emptyReading}
      <div class="alert alert-error" role="alert" data-testid="import-refused">
        <Icon icon="mdi:alert-circle-outline" width="24" />
        <span>HOPS read the file ({reading?.kind}), but there is nothing in it to import: it has no tiles.</span>
      </div>
    {:else if preview && reading}
      <div class="supported-formats" data-testid="import-preview">
        <p class="formats-title" data-testid="import-kind">{reading.kind}</p>
        <p class="preview-sub">What it will bring in:</p>
        <ul data-testid="import-bring-in">
          {#each reading.bringIn as line, i (i)}<li>{line}</li>{/each}
          {#each reading.icons as line, i (i)}<li>{line}</li>{/each}
          {#if copyLine}<li data-testid="import-copy-in">{copyLine}</li>{/if}
        </ul>
        <p class="preview-sub">What it will leave out:</p>
        {#if reading.leaveOut.length}
          <ul data-testid="import-leave-out">
            {#each reading.leaveOut as line, i (i)}<li>{line}</li>{/each}
          </ul>
        {:else}
          <p class="preview-none" data-testid="import-leave-out-none">Nothing: everything in the file comes across.</p>
        {/if}
      </div>

      <p class="description">{importFileDescription(preview.dashboards)}</p>
      <ul class="import-rows" data-testid="import-rows">
        {#each preview.dashboards as row, i (row.index)}
          <li class="import-row" data-testid="import-row" data-name={row.name}>
            <div class="row-head">
              <span class="row-name">{row.name}</span>
              <span class="row-meta">{row.path} · {countWords(row.tabs, 'tab')}</span>
            </div>
            {#if row.unknownFields}
              <p class="row-unknown" data-testid="import-row-unknown">{row.unknownFields}</p>
            {/if}
            {#if row.clash}
              <fieldset class="row-choice">
                <legend>You already have a dashboard called "{row.clash.name}" ({row.clash.path}).</legend>
                <label>
                  <input type="radio" name="choice-{i}" value="replace" bind:group={choices[i]} />
                  Replace <span class="hint">yours with the one in the file</span>
                </label>
                <label>
                  <input type="radio" name="choice-{i}" value="keep" bind:group={choices[i]} />
                  Keep both <span class="hint">the new one gets a number, like "{row.name} (2)"</span>
                </label>
                <label>
                  <input type="radio" name="choice-{i}" value="skip" bind:group={choices[i]} />
                  Skip <span class="hint">don't import this one</span>
                </label>
              </fieldset>
            {:else}
              <fieldset class="row-choice">
                <legend>New here: no dashboard has this name.</legend>
                {#if row.movesTo}
                  <p class="row-unknown" data-testid="import-row-moves">Its address {row.path} is used by {row.takenBy}, so it will be at {row.movesTo}.</p>
                {/if}
                <label>
                  <input type="radio" name="choice-{i}" value="add" bind:group={choices[i]} />
                  Add <span class="hint">import this one</span>
                </label>
                <label>
                  <input type="radio" name="choice-{i}" value="skip" bind:group={choices[i]} />
                  Skip <span class="hint">don't import this one</span>
                </label>
              </fieldset>
            {/if}
          </li>
        {/each}
      </ul>
      {#if nothing}
        <p class="hint nothing-note" role="status" data-testid="import-nothing">Nothing would be imported: every dashboard is set to Skip.</p>
      {/if}
    {/if}

    {#if !selectedFile}
      <div class="supported-formats">
        <p class="formats-title">Supported formats:</p>
        <ul>
          <li><strong>HOPS export</strong> — one dashboard, or Export all</li>
          <li><strong>Homer</strong> — its config.yml file</li>
          <li><strong>Dashy</strong> — its conf.yml file</li>
          <li><strong>Heimdall</strong> — its export (a .json file), or its app.sqlite file (any Heimdall version)</li>
        </ul>
      </div>
    {/if}

    <label class="checkbox-option">
      <input type="checkbox" bind:checked={autoMatchIcons} />
      <span class="checkbox-label">
        <Icon icon="mdi:auto-fix" width="18" />
        Auto-match icons
      </span>
      <span class="checkbox-description">Search for matching icons based on tile names</span>
    </label>

    {#if !selectedFile}
      <div class="info-box">
        <Icon icon="mdi:information-outline" width="20" />
        <div>
          <p><strong>Note:</strong> Imported dashboards are added next to yours. If one has the same name as a dashboard you have, you choose: replace it, keep both, or skip it. A backup is not imported here: restore it in Settings › Backups.</p>
        </div>
      </div>
    {/if}
  {/if}

  {#snippet footer()}
    <div class="modal-actions">
      {#if (refused || emptyReading) && !done && !partial}
        <p class="hint footer-why" data-testid="import-off-why">Import is off: HOPS can't import this file (see above).</p>
      {/if}
      <!-- Done: only the × (an information-only dialog has no footer Close). -->
      {#if importing && copyTotal > 0}
        <p class="hint footer-why" role="status" data-testid="import-copying">{importingText(copyTotal)}</p>
      {/if}
      {#if !done && !partial}
        <ActionButton action="cancel" onclick={onClose} />
        <Button data-testid="import-confirm" icon="mdi:import" loading={importing} disabled={!ready || checking || importing} onclick={handleImport}>{importing ? 'Importing…' : 'Import'}</Button>
      {/if}
    </div>
  {/snippet}
</Modal>

<style>
  .description {
    margin: 0 0 1rem 0;
    font-size: var(--font-small);
    color: var(--text-secondary);
    line-height: 1.5;
  }

  .file-input-container {
    display: flex;
    align-items: center;
    gap: 1rem;
    margin-bottom: 1rem;
  }

  /* The chosen file: Sites from a file's chip (New scan's target chip). */
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    background: var(--bg-tertiary);
    border: 1px solid var(--border);
    border-radius: 999px;
    padding: 0.2rem 0.55rem 0.2rem 0.7rem;
    font-size: var(--font-small);
    overflow-wrap: anywhere;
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

  /* HOPS's reading of the file: the Supported formats box, with a line per thing. */
  .preview-sub {
    margin: 0.5rem 0 0.25rem;
    font-size: var(--font-small);
    color: var(--text-primary);
  }
  .preview-none {
    margin: 0;
    font-size: var(--font-small);
    color: var(--text-secondary);
  }
  .supported-formats li {
    overflow-wrap: anywhere;
  }
  .footer-why {
    margin: 0 auto 0 0;
    align-self: center;
  }

  .modal-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
    justify-content: flex-end;
    width: 100%;
  }

  /* .btn-primary, .btn-secondary styles are defined globally in app.css */

  .alert {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 1rem;
    border-radius: 0.5rem;
    margin-bottom: 1rem;
  }

  .alert-error {
    background: color-mix(in srgb, var(--color-error-dark) 10%, transparent);
    color: var(--color-error-text);
    border: 1px solid color-mix(in srgb, var(--color-error-dark) 20%, transparent);
  }

  .alert-warning {
    align-items: flex-start;
    background: color-mix(in srgb, var(--color-warning) 12%, transparent);
    color: var(--text-primary);
    border: 1px solid var(--color-warning);
  }

  .alert-warning :global(svg) {
    color: var(--color-warning);
    flex-shrink: 0;
  }

  .alert-warning p {
    margin: 0 0 0.25rem;
  }

  .alert-warning .alert-title {
    font-weight: 600;
  }

  .alert-warning ul {
    padding-left: 1.25rem;
    word-break: break-word;
  }

  /* The summary's list; a group's list takes its place under its heading from app.css's .line-group. */
  .alert-warning > div > ul {
    margin: 0.25rem 0 0;
  }

  .alert-success {
    align-items: flex-start;
    background: color-mix(in srgb, var(--color-success) 10%, transparent);
    color: var(--color-success);
    border: 1px solid color-mix(in srgb, var(--color-success) 20%, transparent);
  }

  .alert-success p,
  .alert-success > div > ul {
    margin: 0 0 0.25rem;
  }

  .alert-success ul {
    padding-left: 1.25rem;
    color: var(--text-primary);
  }

  .import-rows {
    list-style: none;
    margin: 0 0 1rem;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .import-row {
    padding: 0.75rem 1rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
  }

  .row-head {
    display: flex;
    flex-direction: column;
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .row-name {
    font-weight: 600;
    color: var(--text-primary);
  }

  .row-meta,
  .hint {
    font-size: var(--font-tiny);
    color: var(--text-secondary);
  }

  /* Fields HOPS doesn't recognise: imported, but said so before the import. */
  .row-unknown {
    margin: 0.25rem 0 0;
    font-size: var(--font-tiny);
    color: var(--text-secondary);
    overflow-wrap: anywhere;
  }

  /* The look is app.css .hint (CA3-12); this only spaces it. */
  .nothing-note {
    margin: 0 0 1rem;
  }

  .row-choice {
    flex-basis: 100%;
    margin: 0;
    padding: 0;
    border: none;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }

  .row-choice legend {
    padding: 0;
    margin-bottom: 0.25rem;
  }

  .row-choice label {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.375rem;
    min-height: 2rem;
    cursor: pointer;
  }

  .row-choice input[type="radio"] {
    accent-color: var(--accent);
  }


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

  .supported-formats ul {
    margin: 0;
    padding-left: 1.5rem;
    list-style: disc;
  }

  .supported-formats li {
    font-size: var(--font-small);
    color: var(--text-secondary);
    margin-bottom: 0.25rem;
  }

  .supported-formats li:last-child {
    margin-bottom: 0;
  }

  .checkbox-option {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    padding: 1rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    margin-bottom: 1rem;
    cursor: pointer;
    transition: all 0.2s;
  }

  .checkbox-option:hover {
    border-color: var(--accent);
  }

  .checkbox-option input[type="checkbox"] {
    width: 1.125rem;
    height: 1.125rem;
    accent-color: var(--accent);
    cursor: pointer;
  }

  .checkbox-label {
    display: flex;
    align-items: center;
    gap: 0.375rem;
    font-weight: 500;
    color: var(--text-primary);
  }

  .checkbox-description {
    width: 100%;
    margin-left: 1.625rem;
    font-size: var(--font-tiny);
    color: var(--text-secondary);
  }

  :global(.spin) {
    animation: spin 1s linear infinite;
  }

  @keyframes spin {
    from {
      transform: rotate(0deg);
    }
    to {
      transform: rotate(360deg);
    }
  }
</style>
