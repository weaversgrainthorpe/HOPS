<script lang="ts">
  /**
   * What stands in place of a dashboard that couldn't be loaded: the one card, on "/" and on a dashboard's own address
   * (tenet 12). The signed-in admin is told why and what to do; anyone else only that it can't be shown right now
   * (R2, "Who is told why"). A list inside a page that didn't load is LoadError's.
   */
  import type { Snippet } from 'svelte';
  import ActionButton from './shared/ActionButton.svelte';
  import FailedCard from './FailedCard.svelte';
  import { backendStatus, isBackendOffline } from '#lib/stores/backendStatus.ts';
  import { toldWhy } from '#lib/stores/auth.ts';
  import { HOPS_UNREACHABLE, endSentence } from '#lib/utils/errors.ts';
  import { ISSUES_ADDRESS, REPORT_WITH_LOG_FILE } from '#lib/utils/reportWhere.ts';

  interface Props {
    /** What didn't load, as it finishes "Couldn't load …": "your dashboards", "this dashboard", its name in quotes. */
    what: string;
    /** Why, as HOPS said it: shown to the signed-in admin only. */
    reason: string;
    /** Reads it again. */
    onretry: () => unknown;
    /** In place of "Couldn't load <what>", for a page that loaded but couldn't be opened. */
    title?: string;
    /** In place of Retry. */
    actions?: Snippet;
  }
  let { what, reason, onretry, title, actions: given }: Props = $props();

  function retry() {
    backendStatus.check();
    void onretry();
  }
</script>

<FailedCard title={title ?? `Couldn't load ${what}`} icon={$isBackendOffline ? 'mdi:cloud-off-outline' : undefined}>
  {#if !$toldWhy}
    <p>{given ? "It can't be opened right now. Try again in a minute." : 'HOPS can\'t show this right now. Click Retry in a minute.'}</p>
  {:else}
    <p>{endSentence(reason)}</p>
    {#if $backendStatus.status === 'offline'}
      {#if reason !== HOPS_UNREACHABLE}<p>{HOPS_UNREACHABLE}</p>{/if}
    {:else if $backendStatus.status === 'error'}
      <!-- Settings may not open while the server answers with errors, so the report request says where HOPS's log is,
           as the can't-start page does (review R27-3). -->
      <p>
        The HOPS server was reached but answered with an error. Click Retry. If it keeps happening, please report it at
        <a href="https://{ISSUES_ADDRESS}">{ISSUES_ADDRESS}</a>, {REPORT_WITH_LOG_FILE}.
      </p>
    {/if}
  {/if}
  {#snippet actions()}
    {#if given}{@render given()}{:else}<ActionButton action="retry" onclick={retry} />{/if}
  {/snippet}
</FailedCard>
