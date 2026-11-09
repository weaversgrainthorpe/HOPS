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
      <div class="state-row">
        {#if run.phase === 'starting'}
          <p class="state" role="status"><Icon icon="mdi:loading" width="18" class="script-spin" /> Starting…</p>
        {:else if run.phase === 'running'}
          <p class="state" role="status">
            <Icon icon="mdi:loading" width="18" class="script-spin" />
            {run.stopping ? 'Stopping…' : 'Running'}
            <span class="timer" data-testid="run-timer">{formatClock(clock - run.startedAt)}</span>
          </p>
        {:else if run.phase === 'ended' && run.end}
          <p
            class="state end"
            class:ok={run.end.status === 'finished'}
            class:bad={run.end.status !== 'finished' && run.end.status !== 'stopped'}
            role="status"
            data-testid="run-end"
          >{endText(run.end, run)}</p>
        {:else if run.phase === 'failed-to-start' && run.error}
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
      </div>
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
          <p class="note">{run.hiddenLines} earlier line{run.hiddenLines === 1 ? '' : 's'} {run.hiddenLines === 1 ? "isn't" : "aren't"} shown here.</p>
        {/if}
        <!-- aria-live off: a flood of lines would drown a screen reader; the state line above says the end.
             tabindex 0: a scrolling region keyboard users must be able to reach and scroll. -->
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
        <div class="log" role="log" aria-label="Output" aria-live="off" tabindex="0" bind:this={logEl} onscroll={onScroll}>
          {#each run.lines as l, i (i)}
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
