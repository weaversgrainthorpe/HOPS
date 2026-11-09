<script lang="ts">
  // The SSH script pop-up (mounted once, in the layout): a run's live output with its errors marked,
  // a running timer and Stop, then its end line; or, when this device has no usable HOPS helper, that
  // state in its own words with the link to /helper. Closing it never stops the script.
  import Icon from '@iconify/svelte';
  import Modal from './shared/Modal.svelte';
  import { scriptRuns, endText, formatClock, type Runs } from '$lib/helper/runs';
  import { BROWSER_PROMPT_HINT } from '$lib/helper/client';

  interface Props {
    /** The page's runs (tests pass their own). */
    runs?: Runs;
    now?: () => number;
  }

  let { runs = scriptRuns(), now = () => Date.now() }: Props = $props();

  // svelte-ignore state_referenced_locally
  const popupStore = runs.popup;
  // svelte-ignore state_referenced_locally
  const allRuns = runs.runs;
  const view = $derived($popupStore);
  const run = $derived(view?.kind === 'run' ? $allRuns[view.key] : undefined);
  const active = $derived(run?.phase === 'starting' || run?.phase === 'running');
  /** Which limit trimmed this window's output, in words. */
  const keepsText = $derived.by(() => {
    const by = run?.trimmedBy ?? {};
    const lines = by.lines ? `the last ${by.lines.toLocaleString('en-GB')} lines` : '';
    const size = by.bytes ? `about ${by.bytes >= 1024 * 1024 ? `${Math.round(by.bytes / (1024 * 1024))} MB` : `${Math.round(by.bytes / 1024)} KB`}` : '';
    return lines && size ? `${lines} and ${size}` : lines || size || 'only the newest output';
  });
  /** The status region's words: they change between phases only (never every second). */
  const stateText = $derived.by(() => {
    if (!run) return '';
    if (run.phase === 'starting') return run.looking ? 'Looking for the HOPS helper on this computer…' : 'Starting…';
    if (run.phase === 'running') return run.stopping ? 'Stopping…' : 'Running';
    if (run.phase === 'ended' && run.end) return endText(run.end, run);
    return '';
  });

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
    const k = view?.kind === 'run' ? view.key : null;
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

  const close = () => runs.closePopup();
</script>

{#if view?.kind === 'no-helper'}
  <Modal id="script-no-helper" title={view.name} titleIcon="mdi:script-text-play-outline" onClose={close} maxWidth="560px">
    <div class="no-helper" data-testid="script-no-helper">
      <p class="lead">{view.lead}</p>
      <p>{view.message}</p>
      {#if view.detail}<p class="muted">{view.detail}</p>{/if}
      {#if view.promptHint}<p class="note">{BROWSER_PROMPT_HINT}</p>{/if}
      <p>
        <a href="/helper" class="btn-primary helper-link" onclick={close}>
          <Icon icon="mdi:laptop" width="18" /> Open This computer's helper
        </a>
      </p>
    </div>
    {#snippet footer()}
      <button type="button" class="btn-secondary" onclick={close}>Close</button>
    {/snippet}
  </Modal>
{:else if run}
  <Modal id="script-run" title={run.name} titleIcon="mdi:script-text-play-outline" onClose={close} maxWidth="760px" contentClass="script-run-modal">
    <div class="script-run" data-testid="script-run">
      <!-- ONE status region for the whole run, there from the start: only its words change (Starting…,
           Running, Stopping…, then the end line), so screen readers read each change, and the end. The timer
           sits outside it (role=timer, never live), so it isn't read out every second. -->
      <div class="state-row">
        {#if active}<span class="spin-wrap" aria-hidden="true"><Icon icon="mdi:loading" width="18" class="script-spin" /></span>{/if}
        <p
          class="state"
          class:ok={run.phase === 'ended' && run.end?.status === 'finished'}
          class:bad={run.phase === 'ended' && run.end?.status !== 'finished' && run.end?.status !== 'stopped'}
          role="status"
          aria-live="polite"
          data-testid="run-state"
        >{stateText}</p>
        {#if run.phase === 'running'}
          <span class="timer" role="timer" aria-live="off" data-testid="run-timer">{formatClock(clock - run.startedAt)}</span>
        {/if}
      </div>
      {#if run.phase === 'starting' && run.slowStart}
        <p class="note" data-testid="run-prompt-hint">{BROWSER_PROMPT_HINT}</p>
      {/if}
      {#if run.phase === 'failed-to-start' && run.error}
        <div class="problem" role="alert">
          <p>Couldn't run it: {run.error.message}</p>
          {#if run.error.reason}<p class="muted">{run.error.reason}</p>{/if}
        </div>
      {:else if run.phase === 'lost' && run.error}
        <div class="problem" role="alert">
          <p>{run.error.message}</p>
          {#if run.error.reason}<p class="muted">{run.error.reason}</p>{/if}
        </div>
      {/if}
      {#if run.stopError}
        <div class="problem" role="alert">
          <p>Couldn't stop it: {run.stopError.message}</p>
          {#if run.stopError.reason}<p class="muted">{run.stopError.reason}</p>{/if}
        </div>
      {/if}

      {#if !run.showOutput}
        <p class="muted">Show the output is off for this tile.</p>
      {:else if run.phase !== 'failed-to-start'}
        {#if run.trimNote}<p class="note" data-testid="run-trimmed">{run.trimNote}</p>{/if}
        {#if run.hiddenLines > 0}
          <p class="note" data-testid="run-window-trimmed">
            … earlier output trimmed here: {run.hiddenLines} line{run.hiddenLines === 1 ? '' : 's'}, about {Math.max(1, Math.round(run.hiddenBytes / 1024))} KB (this window keeps {keepsText}).
          </p>
        {/if}
        {#if run.cutLines > 0}
          <p class="note" data-testid="run-line-cut">
            {run.cutLines} line{run.cutLines === 1 ? '' : 's'} longer than 64 KB {run.cutLines === 1 ? 'was' : 'were'} cut here: about {Math.max(1, Math.round(run.cutChars / 1024))} KB of {run.cutLines === 1 ? 'it' : 'them'} isn't shown.
          </p>
        {/if}
        <!-- aria-live off: a flood of lines would drown a screen reader; the state line above says the end.
             tabindex 0: a scrolling region keyboard users must be able to reach and scroll. -->
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
        <div class="log" role="log" aria-label="Output" aria-live="off" tabindex="0" bind:this={logEl} onscroll={onScroll}>
          {#each run.lines as l (l.id)}
            <div class="line" class:err={l.kind === 'err'}>{#if l.kind === 'err'}<span class="sr-only">Error output: </span>{/if}{l.text}</div>
          {:else}
            <p class="muted empty">{active ? 'No output yet.' : 'It printed nothing.'}</p>
          {/each}
        </div>
      {/if}
    </div>
    {#snippet footer()}
      <div class="actions">
        {#if active && run.runId}
          <button type="button" class="btn-danger" onclick={() => void runs.stop(run.key)} disabled={run.stopping}>
            <Icon icon="mdi:stop" width="18" /> Stop
          </button>
        {/if}
        <button type="button" class="btn-secondary" onclick={close}>Close</button>
      </div>
    {/snippet}
  </Modal>
{/if}

<style>
  .script-run {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    min-width: 0;
  }
  .state {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    margin: 0;
    font-weight: 600;
  }
  .state.ok {
    color: var(--success, #15803d);
  }
  .state.bad {
    color: var(--danger, #b91c1c);
  }
  .spin-wrap {
    display: inline-flex;
  }
  .state-row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }
  .timer {
    font-variant-numeric: tabular-nums;
    color: var(--text-secondary);
    font-weight: 500;
  }
  .problem {
    border-left: 3px solid var(--danger, #b91c1c);
    padding: 0.25rem 0.75rem;
  }
  .problem p {
    margin: 0.2rem 0;
  }
  .muted {
    color: var(--text-secondary);
  }
  .note {
    margin: 0;
    font-size: 0.875rem;
    color: var(--text-secondary);
    font-style: italic;
  }
  .log {
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
    font-size: 0.8125rem;
    line-height: 1.4;
    background: var(--bg-primary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    padding: 0.5rem 0.75rem;
    height: min(55vh, 28rem);
    overflow: auto;
    overscroll-behavior: contain;
  }
  .line {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    min-height: 1.4em;
  }
  .line.err {
    color: var(--danger, #b91c1c);
    border-left: 3px solid var(--danger, #b91c1c);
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
  .actions button,
  .helper-link {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }
  .helper-link {
    text-decoration: none;
  }
  .no-helper .lead {
    font-weight: 600;
  }
  .no-helper p {
    margin: 0.4rem 0;
  }
  :global(.script-spin) {
    animation: script-spin 1s linear infinite;
  }
  @keyframes script-spin {
    to {
      transform: rotate(360deg);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    :global(.script-spin) {
      animation: none;
    }
  }
</style>
