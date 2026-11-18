<script lang="ts">
  /**
   * THE results of a batch of uploads (Settings › Icons, Settings › Backgrounds): the summary
   * (`uploadSummary`), one line per file (a failed one in the error colour, with why), and Dismiss.
   * It is an alert when any file failed, so a failure is never only a quiet line.
   */
  import ActionButton from './ActionButton.svelte';
  import { uploadSummary, type UploadNoun, type UploadOutcome } from '$lib/utils/uploadResults';

  let { results, noun, ondismiss }: { results: readonly UploadOutcome[]; noun: UploadNoun; ondismiss: () => void } = $props();

  let failed = $derived(results.some((r) => !r.ok));
</script>

<div class="upload-results" class:has-failed={failed} role={failed ? 'alert' : 'status'} data-upload-results>
  <p class="results-summary">{uploadSummary(results, noun)}</p>
  <ul>
    {#each results as r, i (i)}
      <li class:failed={!r.ok}><span class="file">{r.file}</span>: {r.ok ? r.message : `failed: ${r.message}`}</li>
    {/each}
  </ul>
  <ActionButton action="dismiss" small onclick={ondismiss} />
</div>

<style>
  .upload-results {
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    padding: 0.6rem 0.9rem;
    margin-bottom: 1rem;
    background: var(--bg-secondary);
  }

  .upload-results.has-failed {
    border-color: var(--color-error);
  }

  .upload-results ul {
    margin: 0.25rem 0 0.5rem;
    padding-left: 1.2rem;
  }

  .upload-results li.failed {
    color: var(--color-error-text);
  }

  .results-summary {
    margin: 0;
    font-weight: 600;
    color: var(--text-primary);
  }

  .file {
    overflow-wrap: anywhere;
  }
</style>
