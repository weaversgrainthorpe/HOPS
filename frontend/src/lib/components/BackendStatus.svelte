<script lang="ts">
  import { IF_IT_KEEPS_HAPPENING } from '#lib/utils/reportWhere.ts';
  import { onMount, onDestroy } from 'svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import { get } from 'svelte/store';
  import { backendStatus } from '#lib/stores/backendStatus.ts';
  import { isOffline } from '#lib/stores/network.ts';
  import { toldWhy } from '#lib/stores/auth.ts';
  import { formatDuration } from '#lib/utils/dateTime.ts';
  import { BACKEND_PROBE_TIMEOUT_MS } from '#lib/utils/api.ts';

  // A small status dot for the page header: green online, red offline (can't reach it),
  // amber degraded (reached, but it answered with an error), grey while checking. The version and
  // round-trip time live in a tooltip that hover, keyboard focus or a tap opens. Colour is never the
  // only signal (ruling 2): a glyph inside the dot (tick / ! / cross) and the button's accessible
  // name say the state. Its hover name is that tooltip (it starts with the same words as the name), never
  // a `title` too (rulebook 33): data-hover-popup marks it (utils/hoverCard.ts HOVER_POPUP_ATTR). The
  // fills are per-theme tokens, >= 3:1 on the navbar on every preset.
  // quietWhenOk: the page header shows no HOPS logo (left section hidden or custom text), so the dot
  // stays out of the way while the server is fine ('online', or 'checking' at start-up) and appears
  // the moment it is 'offline' or 'degraded' - a failure is never silent. Polling runs either way.
  let { quietWhenOk = false }: { quietWhenOk?: boolean } = $props();
  const visible = $derived(
    !quietWhenOk || $backendStatus.status === 'offline' || $backendStatus.status === 'error' || $backendStatus.status === 'slow'
  );

  onMount(() => {
    backendStatus.startPolling(30000);
  });

  onDestroy(() => {
    backendStatus.stopPolling();
  });

  // The banner and the tiles' dots go by this dot's check (stores/noAnswer.ts). This page's own check (network.ts)
  // can notice first (it gives up after 5 seconds, not 15): when it sees HOPS go or come back, look now, not at the next poll.
  let lastOffline = get(isOffline);
  $effect(() => {
    if ($isOffline === lastOffline) return;
    lastOffline = $isOffline;
    void backendStatus.check();
  });

  const tipId = `backend-status-tip-${Math.random().toString(36).slice(2, 8)}`;
  let hovered = $state(false);
  let focused = $state(false);
  let pinned = $state(false);
  let open = $derived(hovered || focused || pinned);

  const label = $derived(
    $backendStatus.status === 'checking' ? 'Checking the HOPS server…' :
    $backendStatus.status === 'online' ? 'Connected to HOPS' :
    $backendStatus.status === 'offline' ? "Can't reach HOPS" :
    $backendStatus.status === 'slow' ? 'HOPS is slow to answer' :
    'HOPS is having problems'
  );

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape' && open) {
      hovered = focused = pinned = false;
    }
  }
  // A press elsewhere un-pins a tapped tooltip.
  function onWindowPointerDown(e: PointerEvent) {
    const t = e.target as HTMLElement | null;
    if (pinned && !t?.closest?.('.backend-dot-wrap')) pinned = false;
  }
</script>

<svelte:window onpointerdown={onWindowPointerDown} />

{#if visible}
<span
  class="backend-dot-wrap"
  role="presentation"
  onmouseenter={() => (hovered = true)}
  onmouseleave={() => (hovered = false)}
>
  <button
    type="button"
    class="backend-dot-btn"
    data-status={$backendStatus.status}
    aria-label={label}
    aria-describedby={open ? tipId : undefined}
    data-hover-popup
    onfocus={() => (focused = true)}
    onblur={() => (focused = false)}
    onclick={() => (pinned = !pinned)}
    onkeydown={onKey}
  >
    <span class="backend-dot" class:pulse={$backendStatus.status === 'checking'} aria-hidden="true">
      {#if $backendStatus.status === 'online'}
        <svg viewBox="0 0 10 10" data-glyph="online"><path d="M2.2 5.3 4.2 7.2 7.8 3" /></svg>
      {:else if $backendStatus.status === 'offline'}
        <svg viewBox="0 0 10 10" data-glyph="offline"><path d="M3 3 7 7M7 3 3 7" /></svg>
      {:else if $backendStatus.status === 'error' || $backendStatus.status === 'slow'}
        <svg viewBox="0 0 10 10" data-glyph={$backendStatus.status === 'slow' ? 'slow' : 'degraded'}><path d="M5 2.2V5.6" /><circle cx="5" cy="7.7" r="0.5" /></svg>
      {/if}
    </span>
  </button>

  {#if open}
    <div class="backend-tip" role="tooltip" id={tipId}>
      <strong>{label}</strong>
      {#if $backendStatus.status === 'online'}
        {#if $backendStatus.version}<span>v{$backendStatus.version}</span>{/if}
        {#if $backendStatus.responseTime !== null}<span>{$backendStatus.responseTime} ms</span>{/if}
      {:else if $backendStatus.status === 'offline'}
        <span>{$toldWhy ? "Can't reach the HOPS server. Check that it's running, then click Retry." : 'Click Retry in a minute.'}</span>
        <ActionButton action="retry" small class="retry-btn" onclick={() => backendStatus.check()} />
      {:else if $backendStatus.status === 'slow'}
        <span>No reply in {formatDuration(BACKEND_PROBE_TIMEOUT_MS)}. Click Retry in a minute.</span>
        <ActionButton action="retry" small class="retry-btn" onclick={() => backendStatus.check()} />
      {:else if $backendStatus.status === 'error'}
        <span>{$toldWhy ? ($backendStatus.problem ?? `HOPS answered with an error. Click Retry in a minute; ${IF_IT_KEEPS_HAPPENING}.`) : "HOPS isn't working properly right now. Click Retry in a minute."}</span>
        <ActionButton action="retry" small class="retry-btn" onclick={() => backendStatus.check()} />
      {/if}
    </div>
  {/if}
</span>
{/if}

<style>
  .backend-dot-wrap {
    position: relative;
    display: inline-flex;
    align-items: center;
    flex-shrink: 0;
  }

  /* 24px target around a 12px dot. */
  .backend-dot-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 24px;
    height: 24px;
    padding: 0;
    background: none;
    border: none;
    border-radius: 50%;
    cursor: pointer;
  }

  .backend-dot-btn:focus-visible {
    outline: 2px solid var(--accent-solid);
    outline-offset: 1px;
  }

  /* 14px so the glyph inside reads; the fills are >= 3:1 on the navbar on every preset (theme.ts). */
  .backend-dot {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 14px;
    height: 14px;
    border-radius: 50%;
    background: var(--status-checking);
    color: var(--status-glyph);
  }

  [data-status='online'] .backend-dot { background: var(--status-online); }
  [data-status='offline'] .backend-dot { background: var(--status-offline); }
  [data-status='error'] .backend-dot,
  [data-status='slow'] .backend-dot { background: var(--status-degraded); }

  .backend-dot svg {
    width: 10px;
    height: 10px;
    fill: none;
    stroke: currentColor;
    stroke-width: 1.8;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  .backend-dot svg circle {
    fill: currentColor;
    stroke: none;
  }

  .pulse {
    animation: backend-pulse 1s ease-in-out infinite;
  }

  @keyframes backend-pulse {
    50% { opacity: 0.4; }
  }


  .backend-tip {
    position: absolute;
    top: calc(100% + 4px);
    left: 0;
    z-index: 60;
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    width: max-content;
    max-width: min(32rem, 80vw); /* what to do about a problem is longer than a window is wide */
    padding: 0.4rem 0.6rem;
    background: var(--bg-secondary);
    color: var(--text-primary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    box-shadow: var(--shadow-md);
    font-size: var(--font-tiny);
    font-weight: 400;
    white-space: normal;
  }

  .backend-tip :global(.retry-btn) {
    align-self: flex-start;
  }
</style>
