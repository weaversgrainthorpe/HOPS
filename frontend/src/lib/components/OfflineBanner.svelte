<script lang="ts">
  import { offlineSinceLabel, checkConnectionNow } from '#lib/stores/network.ts';
  import ConnectionNotice from '#lib/components/shared/ConnectionNotice.svelte';
  import { backendStatus } from '#lib/stores/backendStatus.ts';
  import { noAnswer } from '#lib/stores/noAnswer.ts';
  import { config, configReadRunning, keptAt, keptFailure, retryLoadForPage, showingKept } from '#lib/stores/config.ts';
  import { dateStyle, formatTimeOrDateTime, hopsMinute, hopsNow, isKnownTime } from '#lib/utils/dateTime.ts';
  import { pageUnsaved, session } from '#lib/stores/editSession.ts';
  import { toldWhy } from '#lib/stores/auth.ts';

  async function retry() {
    if (configReadRunning()) return;
    await retryLoadForPage();
  }

  // Retry: both look at once (network.ts's check also reads the dashboards again once HOPS answers).
  async function reach() {
    await Promise.all([checkConnectionNow(), backendStatus.check()]);
  }

  // When the copy was taken (R3), in the HOPS time zone and the Date and time style (tenet 13). Not known (a copy whose
  // answer had no time): the sentence without one, never a made-up time. "Today" moves with HOPS's minute (the shared
  // minute store), so a copy from before midnight gains its date when the day turns while the banner shows.
  const keptTitle = $derived(
    $keptAt && isKnownTime($keptAt)
      ? `This is a saved copy from ${formatTimeOrDateTime($keptAt, new Date($hopsMinute ?? hopsNow()), $dateStyle)}, and may be out of date.`
      : 'This is a saved copy, and may be out of date.'
  );

  const canRetry = $derived($keptFailure !== null && $session === null && !$pageUnsaved);
  const keptDetail = $derived(
    !$keptFailure ? 'HOPS will update it when it can.'
    : $toldWhy ? `Couldn't update it: ${$keptFailure}.`
    : `Couldn't update it.${canRetry ? ' Click Retry in a minute.' : ''}`
  );

  // Tiles are spoken of only when the page has some: a dashboard that couldn't load has none below.
  const offlineDetail = $derived(
    [$offlineSinceLabel && `Last reachable ${$offlineSinceLabel}.`, $config && "The statuses of the tiles below aren't known until HOPS answers."].filter(Boolean).join(' ')
  );
</script>

{#if $noAnswer}
  <ConnectionNotice bar role="status" title={$noAnswer === 'cant-reach' ? "Can't reach the HOPS server" : 'HOPS is slow to answer'} detail={offlineDetail} onretry={reach} />
{:else if $showingKept}
  <!-- The server answers (or hasn't failed a probe yet), but this page is still a saved copy.
       Open edits are never re-read under the person making them (see outageRecovery): no Retry then. -->
  <ConnectionNotice
    bar
    role="status"
    title={keptTitle}
    detail={keptDetail}
    onretry={canRetry ? retry : undefined}
  />
{/if}
