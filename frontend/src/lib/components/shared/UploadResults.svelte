<script lang="ts">
  /**
   * THE results of an upload (UI rulebook 27): a bordered card with a bold summary, one line per
   * thing to say, an optional link onwards, and Dismiss. Two forms, one look:
   *  - files (Settings › Icons, Settings › Backgrounds): `results` + `noun`; the summary is
   *    `uploadSummary`, one line per file (a failed one in the error colour, with why). It is an alert
   *    when any file failed, so a failure is never only a quiet line;
   *  - lines (Settings › Discovery › Sites from a file, consistency audit 3 CA3-03): `summary` and
   *    `lines` in words; `warn` gives it the warning edge (and makes it an alert) when the upload needs
   *    care (nothing found, not all read or added).
   * `heading` is the summary line, bindable, for a page that moves the focus to the report.
   */
  import ActionButton from './ActionButton.svelte';
  import { uploadSummary, type UploadNoun, type UploadOutcome } from '$lib/utils/uploadResults';

  interface Props {
    results?: readonly UploadOutcome[];
    noun?: UploadNoun;
    summary?: string;
    lines?: readonly string[];
    warn?: boolean;
    link?: { href: string; label: string };
    heading?: HTMLElement | null;
    ondismiss: () => void;
    [attr: `data-${string}`]: string | boolean | undefined;
  }

  let {
    results, noun, summary, lines, warn = false, link, heading = $bindable(null), ondismiss, ...rest
  }: Props = $props();

  let failed = $derived(results?.some((r) => !r.ok) ?? false);
  let summaryText = $derived(results && noun ? uploadSummary(results, noun) : (summary ?? ''));
</script>

<div class="upload-results" class:has-failed={failed} class:needs-care={warn && !failed} role={failed || warn ? 'alert' : 'status'} data-upload-results {...rest}>
  <p class="results-summary" tabindex="-1" bind:this={heading}>{summaryText}</p>
  {#if results}
    <ul>
      {#each results as r, i (i)}
        <li class:failed={!r.ok}><span class="file">{r.file}</span>: {r.ok ? r.message : `not uploaded: ${r.message}`}</li>
      {/each}
    </ul>
  {:else if lines && lines.length > 0}
    <ul>
      {#each lines as l, i (i)}<li>{l}</li>{/each}
    </ul>
  {/if}
  <div class="results-actions">
    {#if link}<a href={link.href}>{link.label}</a>{/if}
    <ActionButton action="dismiss" small onclick={ondismiss} />
  </div>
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

  .upload-results.needs-care {
    border-color: var(--color-warning);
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

  .results-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.75rem;
    margin-top: 0.25rem;
  }

  .file {
    overflow-wrap: anywhere;
  }
</style>
