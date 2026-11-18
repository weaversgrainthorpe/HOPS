<script lang="ts">
  // An SSH script tile's dot: whether its computer is connected, in the place and look of a link
  // tile's status dot. Green: connected. Red: offline, not set up on this HOPS, or its helper too
  // old. Grey: not known yet, or HOPS couldn't say (never green). Nothing at all for a signed-in-only
  // tile while this page isn't signed in. It comes from the helper's live link, not a status check.
  import Icon from '@iconify/svelte';
  import { computerDots, dotFor, type Dot } from '$lib/helper/computerDots';
  import { knownComputerNames } from '$lib/helper/runs';
  import { isAuthenticated } from '$lib/stores/auth';
  import { isOffline } from '$lib/stores/network';
  import { config } from '$lib/stores/config';
  import { animationsAllowed } from '$lib/editor/drag/dropAnimation';
  import { playStatusPulse, statusChanged } from '$lib/editor/drag/flourishes';

  interface Props {
    tile: { id: string; signedInOnly?: boolean; computer?: string };
    dashboardId: string;
    /** Drawn in the editor: HOPS answers for the saved tile, which this one may not be yet. */
    inEditor?: boolean;
  }
  let { tile, dashboardId, inEditor = false }: Props = $props();

  const page = computerDots();
  const dotsStore = page.dots;
  // While the tile is shown, the page asks HOPS about its dashboard's computers (one ask for all). A
  // signed-in-only tile while signed out shows nothing, so it doesn't ask either.
  // (signedInOnly read once into a $derived: an edit gives a new tile object, which mustn't re-watch.)
  const signedInOnly = $derived(tile.signedInOnly !== false); // absent: signed-in only
  $effect(() => {
    if (signedInOnly && !$isAuthenticated) return;
    return page.watch(dashboardId);
  });

  const dot: Dot = $derived(
    dotFor(tile, $dotsStore[dashboardId], $isAuthenticated, { inEditor, computerName: tile.computer ? $knownComputerNames.get(tile.computer) : undefined })
  );
  const spin = $derived(dot.look === 'checking' && !!$config && animationsAllowed(dashboardId));

  // Connected ↔ not: the dot pulses twice, as a link tile's does (the Animations setting decides;
  // never on first load: the first answer after "checking" is not a change).
  let badgeEl = $state<HTMLElement | null>(null);
  let last: string | undefined;
  $effect(() => {
    const look = dot.look;
    // Not a result (none, checking, couldn't say): keep the last real one to compare with.
    if (look !== 'online' && look !== 'offline') return;
    const next = look === 'online' ? 'up' : 'down';
    const prev = last;
    last = next;
    if (statusChanged(prev, next)) playStatusPulse(dashboardId, badgeEl);
  });

  const ICONS: Record<Exclude<Dot['look'], 'none'>, string> = {
    checking: 'mdi:loading',
    online: 'mdi:check-circle',
    offline: 'mdi:alert-circle',
    unsure: 'mdi:help-circle-outline'
  };
</script>

{#if dot.look !== 'none'}
  <div class="status-badge" bind:this={badgeEl} data-testid="script-dot" data-look={$isOffline ? 'unsure' : dot.look}>
    {#if $isOffline}
      <div
        class="status-indicator unsure"
        role="img"
        aria-label="Not known: the HOPS server can't be reached"
        title="We can't reach the HOPS server right now, so whether this tile's computer is connected isn't known."
      >
        <Icon icon="mdi:cloud-off-outline" width="75%" />
      </div>
    {:else}
      <div
        class="status-indicator {dot.look}"
        class:spin
        role="img"
        aria-label={dot.text}
        title={dot.text}
      >
        <Icon icon={ICONS[dot.look]} width="75%" />
      </div>
    {/if}
  </div>
{/if}

<style>
  /* The same badge as a link tile's status dot (StatusIndicator), in theme tokens. */
  .status-badge {
    position: absolute;
    top: var(--dot-inset, 0.375rem);
    right: var(--dot-inset, 0.375rem);
    background: var(--tile-dot-backdrop);
    border-radius: 50%;
    padding: 2px;
    box-sizing: border-box;
  }

  .status-indicator {
    display: flex;
    align-items: center;
    justify-content: center;
    width: calc(var(--dot-box, 20px) - 4px);
    height: calc(var(--dot-box, 20px) - 4px);
    flex-shrink: 0;
  }
  .online {
    color: var(--color-success);
  }
  .offline {
    color: var(--color-error);
  }
  .checking,
  .unsure {
    color: var(--tile-dot-unsure);
  }

  /* Checking: it turns only while the dashboard's Animations setting allows motion. */
  .spin {
    animation: dot-spin 1s linear infinite;
  }
  @keyframes dot-spin {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }
  @media (prefers-reduced-motion: reduce) {
    .spin {
      animation: none;
    }
  }
</style>
