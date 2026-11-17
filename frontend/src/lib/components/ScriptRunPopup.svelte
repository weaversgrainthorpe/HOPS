<script lang="ts">
  // The SSH script pop-up (mounted once, in the layout): where it runs, one coloured status bar that
  // starts with a bold word (Running · m:ss with Stop, Finished, Failed, Stopped, Ended early, or why it
  // couldn't run in that refusal's own words), the live output with its errors marked, then Run again.
  // Closing it never stops the script.
  import Icon from '@iconify/svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Modal from './shared/Modal.svelte';
  import { scriptRuns, runStatus, formatClock, type Runs } from '$lib/helper/runs';
  import { globalAnimations } from '$lib/settings/globalAnimations';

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
  const run = $derived(view ? $allRuns[view.key] : undefined);
  const active = $derived(run?.phase === 'starting' || run?.phase === 'running');
  /** Which limit trimmed this window's output, in words. */
  const keepsText = $derived.by(() => {
    const by = run?.trimmedBy ?? {};
    const lines = by.lines ? `the last ${by.lines.toLocaleString('en-GB')} lines` : '';
    const size = by.bytes ? `about ${by.bytes >= 1024 * 1024 ? `${Math.round(by.bytes / (1024 * 1024))} MB` : `${Math.round(by.bytes / 1024)} KB`}` : '';
    return lines && size ? `${lines} and ${size}` : lines || size || 'only the newest output';
  });
  /** The status bar: a bold first word, then the rest. Its words change between phases only (never every second). */
  const status = $derived(run ? runStatus(run) : null);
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

  const close = () => runs.closePopup();
</script>

{#if run}
  <Modal id="script-run" title={run.name} titleIcon="mdi:script-text-play-outline" onClose={close} maxWidth="760px" contentClass="script-run-modal">
    <div class="script-run" data-testid="script-run">
      {#if run.computer}<p class="where" data-testid="run-where">on {run.computer}</p>{/if}
      <!-- ONE status region for the whole run, there from the start: only its words change (Starting…,
           Running, Stopping…, then the end), so screen readers read each change, and the end. The timer
           sits outside it (role=timer, never live), so it isn't read out every second. -->
      <div class="status tone-{status?.tone ?? 'run'}" data-testid="run-status">
        {#if active}<span class="spin-wrap" class:spin-off={$globalAnimations === 'off'} class:spin-always={$globalAnimations === 'always'} aria-hidden="true"><Icon icon="mdi:loading" width="18" class="script-spin" /></span>{/if}
        <p class="state" role="status" aria-live="polite" data-testid="run-state">{#if status?.word}<b>{status.word}</b>{/if}{#if status?.rest}{' '}{status.rest}{/if}</p>
        {#if run.phase === 'running'}
          <span class="timer" role="timer" aria-live="off" data-testid="run-timer">· {formatClock(clock - run.startedAt)}</span>
        {/if}
        {#if active && run.runId}
          <button type="button" class="btn-danger stop" onclick={() => void runs.stop(run.key)} disabled={run.stopping}>
            <Icon icon="mdi:stop" width="18" /> Stop
          </button>
        {/if}
      </div>
      {#if (run.phase === 'failed-to-start' || run.phase === 'lost') && run.error && (run.error.reason || run.error.link)}
        <div class="problem" role="alert" data-testid="run-refused">
          {#if run.error.reason}<p class="muted">{run.error.reason}</p>{/if}
          {#if run.error.link}
            <p><a href={run.error.link.href} class="btn-primary helper-link" onclick={close}><Icon icon="mdi:cog-outline" width="18" /> {run.error.link.text}</a></p>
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
        <!-- aria-live off: a flood of lines would drown a screen reader; the status bar above says the end.
             tabindex 0: a scrolling region keyboard users must be able to reach and scroll. -->
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
        <div class="log" role="log" aria-label="Output" aria-live="off" tabindex="0" bind:this={logEl} onscroll={onScroll}>
          {#each run.lines as l (l.id)}
            <div class="line" class:err={l.kind === 'err'}>{#if l.kind === 'err'}<span class="sr-only">Error output: </span>{/if}{l.text}</div>
          {:else}
            <p class="muted empty">{active ? 'Nothing printed yet.' : 'It printed nothing.'}</p>
          {/each}
        </div>
      {/if}
    </div>
    {#snippet footer()}
      <div class="actions">
        {#if active}
          <ActionButton action="close" label="Close (it keeps running)" onclick={close} />
        {:else}
          {#if canAgain}
            <button type="button" class="btn-secondary" onclick={() => runs.runAgain(run.key)}><Icon icon="mdi:replay" width="18" /> Run again</button>
          {/if}
          <ActionButton action="close" onclick={close} />
        {/if}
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
  .where {
    margin: -0.35rem 0 0;
    font-size: 0.9rem;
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
  .status .stop {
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
  .problem {
    border-left: 3px solid var(--color-error);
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
  .actions button,
  .helper-link {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }
  .helper-link {
    text-decoration: none;
  }
  :global(.script-spin) {
    animation: script-spin 1s linear infinite;
  }
  @keyframes script-spin {
    to {
      transform: rotate(360deg);
    }
  }
  /* The Animations setting: Off never spins; On follows the device's reduced motion; Always spins. */
  .spin-wrap.spin-off :global(.script-spin) {
    animation: none;
  }
  @media (prefers-reduced-motion: reduce) {
    .spin-wrap:not(.spin-always) :global(.script-spin) {
      animation: none;
    }
  }
</style>
