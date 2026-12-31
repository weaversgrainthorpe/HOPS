<script lang="ts">
  import Button from '#lib/components/shared/Button.svelte';
  // The remote script pop-up (mounted once, in the layout): where it runs, one coloured status bar that
  // starts with a bold word (Running · m:ss with Stop, Finished, Failed, Stopped, Ended early, or why it
  // couldn't run in that refusal's own words), the live output with its errors marked, then Run again.
  // Closing it never stops the script.
  import Icon from '@iconify/svelte';
  import Modal from './shared/Modal.svelte';
  import { scriptRuns, runStatus, type Runs } from '#lib/helper/runs.ts';
  import { formatElapsed, hopsNow } from '#lib/utils/dateTime.ts';
  import { countWords, formatCount } from '#lib/utils/formatCount.ts';

  interface Props {
    /** The page's runs (tests pass their own). */
    runs?: Runs;
    now?: () => number;
  }

  let { runs = scriptRuns(), now = () => hopsNow() }: Props = $props();

  // svelte-ignore state_referenced_locally
  const popupStore = runs.popup;
  // svelte-ignore state_referenced_locally
  const allRuns = runs.runs;
  const view = $derived($popupStore);
  const run = $derived(view ? $allRuns[view.key] : undefined);
  const active = $derived(run?.phase === 'starting' || run?.phase === 'running');
  /** Which limit trimmed this window's output, in words. */
  const keepsText = $derived.by(() => {
    const by = run?.trimmedBy ?? {};
    const lines = by.lines ? `the last ${formatCount(by.lines)} lines` : '';
    const size = by.bytes ? `about ${by.bytes >= 1024 * 1024 ? `${Math.round(by.bytes / (1024 * 1024))} MB` : `${Math.round(by.bytes / 1024)} KB`}` : '';
    return lines && size ? `${lines} and ${size}` : lines || size || 'only the newest output';
  });
  /** The status bar: a bold first word, then the rest. Its words change between phases only (never every second). */
  const status = $derived(run ? runStatus(run) : null);
  /**
   * With no lines here, what the script printed isn't known: this page lost its output, or HOPS itself lost the
   * computer (or its Stop got no answer) and never saw the end. Never told as "It printed nothing."
   */
  const outputUnknown = $derived(!!run && (run.phase === 'lost' || !!run.outputMissed || ['offline', 'lost', 'no-answer'].includes(run.end?.status ?? '')));
  /**
   * The script never started, or was stopped before it printed anything: there is no output to speak of, and the bar
   * says why. (The helper stops a script it can't keep a record of, which may have printed a line by then: that stays.)
   */
  const noOutput = $derived(run?.phase === 'failed-to-start' || (['could-not-start', 'missing-action'].includes(run?.end?.status ?? '') && run?.lines.length === 0));
  /** Run again: once the run is over (not while this page lost touch with one that may still be going). */
  const canAgain = $derived(!!run && !active && run.phase !== 'lost' && runs.canRunAgain(run.key));

  // The timer: ticks only while the run is going.
  // svelte-ignore state_referenced_locally
  let clock = $state(now());
  $effect(() => {
    if (!active) return;
    clock = now();
    const id = setInterval(() => (clock = now()), 250);
    return () => clearInterval(id);
  });

  // The output follows the newest line unless the person has scrolled up to read.
  let logEl = $state<HTMLElement>();
  let pinned = true;
  // Each run (or a reopened pop-up) starts following its newest line again.
  let pinnedFor: string | null = null;
  $effect(() => {
    const k = view ? view.key : null;
    if (k !== pinnedFor) {
      pinnedFor = k;
      pinned = true;
    }
  });
  function onScroll() {
    if (!logEl) return;
    pinned = logEl.scrollHeight - logEl.scrollTop - logEl.clientHeight < 24;
  }
  $effect(() => {
    void run?.lines;
    if (logEl && pinned) logEl.scrollTop = logEl.scrollHeight;
  });
  // The box gives way when the window shrinks or Run again appears: still at the newest line then.
  $effect(() => {
    const el = logEl;
    if (!el || typeof ResizeObserver === 'undefined') return;
    const sized = new ResizeObserver(() => {
      if (pinned) el.scrollTop = el.scrollHeight;
    });
    sized.observe(el);
    return () => sized.disconnect();
  });

  const close = () => runs.closePopup();
</script>

{#if run}
  {@const shown = run}
  <!-- The × closes it (as every dialog); the footer has only Run again, once the run has ended. -->
  {#snippet againFooter()}
    <div class="actions">
      <Button variant="secondary" onclick={() => runs.runAgain(shown.key)}><Icon icon="mdi:replay" width="18" /> Run again</Button>
    </div>
  {/snippet}
  <Modal id="script-run" title={run.name} titleIcon="mdi:script-text-play-outline" onClose={close} size="large" contentClass="script-run-modal" footer={!active && canAgain ? againFooter : undefined}>
    <div class="script-run" data-testid="script-run">
      {#if run.computer}<p class="where" data-testid="run-where">on {run.computer}</p>{/if}
      <!-- ONE status region for the whole run, there from the start: only its words change (Starting…,
           Running, Stopping…, then the end), so screen readers read each change, and the end. The timer
           sits outside it (role=timer, never live), so it isn't read out every second. -->
      <div class="status tone-{status?.tone ?? 'run'}" data-testid="run-status">
        {#if active}<span class="spin-wrap" aria-hidden="true"><Icon icon="mdi:loading" width="18" class="spin" /></span>{/if}
        <p class="state" role="status" aria-live="polite" data-testid="run-state">{#if status?.word}<b>{status.word}</b>{/if}{#if status?.rest}{' '}{status.rest}{/if}</p>
        {#if run.phase === 'running'}
          <span class="timer" role="timer" aria-live="off" data-testid="run-timer">· {formatElapsed(clock - run.startedAt)}</span>
        {/if}
        {#if active && run.runId}
          <Button variant="danger" class="stop" onclick={() => void runs.stop(run.key)} disabled={run.stopping}>
            <Icon icon="mdi:stop" width="18" /> Stop
          </Button>
        {/if}
      </div>
      {#if (run.phase === 'failed-to-start' || run.phase === 'lost') && run.error && (run.error.reason || run.error.link)}
        <div class="alert-error refused" role="alert" data-testid="run-refused">
          {#if run.error.reason}<p>{run.error.reason}</p>{/if}
          {#if run.error.link}
            <p><a href={run.error.link.href} class="settings-link" onclick={close}>{run.error.link.text}</a></p>
          {/if}
        </div>
      {/if}
      {#if run.stopError}
        <div class="problem" role="alert">
          <p>Couldn't stop it: {run.stopError.message}</p>
          {#if run.stopError.reason}<p class="muted">{run.stopError.reason}</p>{/if}
        </div>
      {/if}

      {#if !run.showOutput}
        <p class="muted">This tile is set not to show what the script prints. You get a message when it starts and when it ends.</p>
      {:else if !noOutput}
        {#if run.trimNote}<p class="note" data-testid="run-trimmed">{run.trimNote}</p>{/if}
        {#if run.hiddenLines > 0}
          <p class="note" data-testid="run-window-trimmed">
            … earlier output trimmed here: {countWords(run.hiddenLines, 'line')}, about {formatCount(Math.max(1, Math.round(run.hiddenBytes / 1024)))} KB (this window keeps {keepsText}).
          </p>
        {/if}
        {#if run.cutLines > 0}
          <p class="note" data-testid="run-line-cut">
            {countWords(run.cutLines, 'line')} longer than 64 KB {run.cutLines === 1 ? 'was' : 'were'} cut here: about {formatCount(Math.max(1, Math.round(run.cutChars / 1024)))} KB of {run.cutLines === 1 ? 'it' : 'them'} isn't shown.
          </p>
        {/if}
        <!-- aria-live off: a flood of lines would drown a screen reader; the status bar above says the end.
             tabindex 0: a scrolling region keyboard users must be able to reach and scroll. -->
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
        <div class="log" role="log" aria-label="Output" aria-live="off" tabindex="0" bind:this={logEl} onscroll={onScroll}>
          {#each run.lines as l (l.id)}
            <div class="line" class:err={l.kind === 'err'}>{#if l.kind === 'err'}<span class="sr-only">Error output: </span>{/if}{l.text}</div>
          {:else}
            <p class="muted empty">{active ? 'Nothing printed yet.' : outputUnknown ? "This page didn't get what it printed." : 'It printed nothing.'}</p>
          {/each}
        </div>
        {#if run.outputMissed && run.lines.length > 0}
          <p class="note" data-testid="run-output-missed">This page lost contact before the end, so it didn't get anything printed after the last line above.</p>
        {/if}
      {/if}
      {#if active}<p class="muted keeps-running" data-testid="run-keeps-running">Closing this leaves the script running.</p>{/if}
    </div>
  </Modal>
{/if}

<style>
  /* The output takes the room the window has and scrolls by itself: the window scrolls too only when it is too
     short for even the output's least height. */
  :global(.script-run-modal .modal-body) {
    display: flex;
    flex-direction: column;
  }
  .script-run {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    min-width: 0;
    min-height: 0;
  }
  .where {
    margin: -0.35rem 0 0;
    font-size: var(--font-small);
    color: var(--text-secondary);
  }
  /* One coloured bar: its tone says how it's going or how it ended (theme tokens only). */
  .status {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem 0.6rem;
    padding: 0.55rem 0.75rem;
    border-radius: var(--radius-md, 0.375rem);
    border: 1px solid var(--border);
    background: var(--bg-secondary);
  }
  .status.tone-ok {
    color: var(--color-success-text);
    border-color: color-mix(in srgb, var(--color-success) 45%, transparent);
    background: color-mix(in srgb, var(--color-success) 14%, transparent);
  }
  .status.tone-bad {
    color: var(--color-error-text);
    border-color: color-mix(in srgb, var(--color-error) 45%, transparent);
    background: color-mix(in srgb, var(--color-error) 14%, transparent);
  }
  .status.tone-warn {
    color: var(--color-warning-text);
    border-color: color-mix(in srgb, var(--color-warning) 45%, transparent);
    background: color-mix(in srgb, var(--color-warning) 14%, transparent);
  }
  .state {
    margin: 0;
    flex: 0 1 auto;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .state b {
    font-weight: 700;
  }
  .status :global(.stop) {
    margin-left: auto;
  }
  .spin-wrap {
    display: inline-flex;
  }
  .timer {
    font-variant-numeric: tabular-nums;
    color: var(--text-secondary);
    font-weight: 500;
  }
  .refused p {
    margin: 0.2rem 0;
  }
  .muted {
    color: var(--text-secondary);
  }
  .note {
    margin: 0;
    font-size: var(--font-small);
    color: var(--text-secondary);
    font-style: italic;
  }
  .log {
    font-family: var(--font-mono);
    font-size: var(--font-tiny);
    line-height: 1.4;
    background: var(--bg-primary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    padding: 0.5rem 0.75rem;
    height: 28rem;
    min-height: 8rem;
    overflow: auto;
    overscroll-behavior: contain;
  }
  .line {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    min-height: 1.4em;
  }
  .line.err {
    color: var(--color-error-text);
    border-left: 3px solid var(--color-error);
    padding-left: 0.4rem;
    margin-left: -0.55rem;
  }
  .empty {
    margin: 0;
    font-family: inherit;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    justify-content: flex-end;
    width: 100%;
  }
  .actions :global(button) {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }
</style>
