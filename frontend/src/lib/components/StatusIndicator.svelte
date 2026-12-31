<script lang="ts">
  import { statusStore, subscribeToStatus, isStatusStale, staleReason, hasLastKnown, now, type StatusInfo } from '#lib/stores/status.ts';
  import { noAnswer, NO_ANSWER_DOT } from '#lib/stores/noAnswer.ts';
  import { toldWhy } from '#lib/stores/auth.ts';
  import Icon from '@iconify/svelte';
  import { onMount, onDestroy, getContext } from 'svelte';
  import { FOLDER_VIEW_CONTEXT, type FolderViewContext } from '#lib/stores/folderView.ts';
  import { playStatusPulse, statusChanged } from '#lib/editor/drag/flourishes.ts';
  import { layoutDoc } from '#lib/stores/config.ts';
  import { disabledTooltip } from '#lib/editor/statusChecks.ts';
  import { statusTitle } from '#lib/components/statusTitle.ts';

  interface Props {
    entryId: string;
    /**
     * Show the "not checked" state too (the editor). In view mode a tile that is not checked
     * shows no badge at all; the indicator stays mounted (and polling) so the badge appears
     * when the gate that stops it is enabled again.
     */
    showOff?: boolean;
  }

  let { entryId, showOff = false }: Props = $props();
  let status = $state<StatusInfo>({ status: 'loading' });
  let unsubscribe: (() => void) | null = null;

  onMount(() => {
    const subscription = subscribeToStatus(entryId);
    unsubscribe = subscription.unsubscribe;
  });

  onDestroy(() => {
    if (unsubscribe) {
      unsubscribe();
    }
  });

  $effect(() => {
    const unsub = statusStore.subscribe(store => {
      const entryStatus = store.get(entryId);
      if (entryStatus) {
        status = entryStatus;
      }
    });
    return unsub;
  });

  // When the status changes (online to offline, or back) the dot pulses twice, then settles; never
  // on first load (the first result after "checking" is not a change), in view and edit mode alike.
  // The dashboard's Animations setting decides; a tile drawn outside a dashboard canvas never pulses.
  const canvas = getContext<FolderViewContext | undefined>(FOLDER_VIEW_CONTEXT);
  let badgeEl = $state<HTMLElement | null>(null);
  let lastStatus: string | undefined;
  $effect(() => {
    const next = status.status;
    const prev = lastStatus;
    if (next === 'loading') return; // still checking: keep the last real result to compare with
    lastStatus = next;
    if (statusChanged(prev, next)) playStatusPulse(canvas?.dashboardId, badgeEl);
  });

  let stale = $derived(isStatusStale(status, $now));
  let visible = $derived(showOff || status.status !== 'disabled');

  function getStatusColor(s: StatusInfo['status']) {
    switch (s) {
      case 'up': return 'var(--color-success)';
      case 'down': return 'var(--color-error)';
      case 'error': return 'var(--color-warning)';
      default: return 'var(--tile-dot-grey)';
    }
  }

  function getStatusIcon(s: StatusInfo['status']) {
    switch (s) {
      case 'up': return 'mdi:check-circle-outline';
      case 'down': return 'mdi:alert-circle-outline';
      case 'error': return 'mdi:alert-outline';
      case 'loading': return 'mdi:loading';
      case 'disabled': return 'mdi:pause-circle-outline';
      default: return 'mdi:help-circle-outline';
    }
  }

  function getStatusTitle(s: StatusInfo) {
    return statusTitle(s, disabledTooltip($layoutDoc?.dashboards ?? [], s.source, s.sourceId));
  }
</script>

<!-- While HOPS gives no answer (can't be reached, or is slow: stores/noAnswer.ts), freeze the per-tile
     indicator: show a neutral "we can't tell right now" icon instead of letting every
     tile turn red. The actual status colour returns the moment we're back. -->
{#if visible}
<div class="status-badge" bind:this={badgeEl}>
{#if $noAnswer}
  <div
    class="status-indicator offline"
    role="img"
    aria-label={NO_ANSWER_DOT[$noAnswer].label}
    title={`${NO_ANSWER_DOT[$noAnswer].lead}, so this tile's status isn't known.`}
  >
    <Icon icon="mdi:cloud-off-outline" width="75%" />
  </div>
{:else}
  <div
    class="status-indicator"
    class:loading={status.status === 'loading'}
    class:stale
    style:--status-color={getStatusColor(status.status)}
    role="img"
    aria-label={stale ? staleReason(status, $toldWhy) : getStatusTitle(status)}
    title={stale ? `${staleReason(status, $toldWhy)}${hasLastKnown(status) ? ` Last known: ${getStatusTitle(status)}` : ''}` : getStatusTitle(status)}
  >
    <Icon icon={stale ? 'mdi:clock-alert-outline' : getStatusIcon(status.status)} width="75%" />
  </div>
{/if}
</div>
{/if}

<style>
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
    color: var(--status-color);
    flex-shrink: 0;
  }

  .loading {
    animation: spin 1s linear infinite;
  }

  /* Frozen / "we don't know" look while the HOPS server gives no answer.
     Desaturated grey signals "this isn't fresh data" without competing
     visually with an actual server-down state. */
  .status-indicator.offline {
    color: var(--tile-dot-unsure);
  }

  /* Stale / fetch-failed: grey, so old data never reads as a live status. */
  .status-indicator.stale {
    color: var(--tile-dot-unsure);
  }

  @keyframes spin {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }
</style>
