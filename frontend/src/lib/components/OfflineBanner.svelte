<script lang="ts">
  import { isOffline, offlineSinceLabel, checkConnectionNow } from '$lib/stores/network';
  import ConnectionNotice from '$lib/components/shared/ConnectionNotice.svelte';
  import { backendStatus } from '$lib/stores/backendStatus';
  import { configReadRunning, keptFailure, retryLoadForPage, showingKept } from '$lib/stores/config';
  import { pageUnsaved, session } from '$lib/stores/editSession';

  async function retry() {
    if (configReadRunning()) return;
    await retryLoadForPage();
  }

  // The banner and the navbar dot look at once, so they never disagree after a Retry.
  async function reach() {
    await Promise.all([checkConnectionNow(), backendStatus.check()]);
  }

  const offlineDetail = $derived(
    `${$offlineSinceLabel ? `Last reachable ${$offlineSinceLabel}. ` : ''}Tiles below show their last known status.`
  );
</script>

{#if $isOffline}
  <ConnectionNotice bar role="status" title="Can't reach the HOPS server" detail={offlineDetail} onretry={reach} />
{:else if $showingKept}
  <!-- The server answers (or hasn't failed a probe yet), but this page is still a saved copy.
       Open edits are never re-read under the person making them (see outageRecovery): no Retry then. -->
  <ConnectionNotice
    bar
    role="status"
    title="This is a saved copy, and may be out of date."
    detail={$keptFailure ? `Couldn't update it: ${$keptFailure}.` : 'HOPS will update it when it can.'}
    onretry={$keptFailure && $session === null && !$pageUnsaved ? retry : undefined}
  />
{/if}
