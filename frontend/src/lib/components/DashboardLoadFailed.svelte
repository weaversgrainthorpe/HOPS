<script lang="ts">
  /**
   * What stands in place of a dashboard that couldn't be loaded: the one card, on "/" and on a dashboard's own address
   * (tenet 12). The signed-in admin is told why and what to do; anyone else only that it can't be shown right now
   * (R2, "Who is told why"). A list inside a page that didn't load is LoadError's.
   */
  import type { Snippet } from 'svelte';
  import Icon from '@iconify/svelte';
  import ActionButton from './shared/ActionButton.svelte';
  import { backendStatus, isBackendOffline } from '$lib/stores/backendStatus';
  import { isAuthenticated, mustChangePassword } from '$lib/stores/auth';
  import { HOPS_UNREACHABLE, endSentence } from '$lib/utils/errors';
  import { REPORT_WITH_LOG_FILE } from '$lib/utils/reportWhere';

  interface Props {
    /** What didn't load, as it finishes "Couldn't load …": "your dashboards", "this dashboard", its name. */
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
  let { what, reason, onretry, title, actions }: Props = $props();

  const toldWhy = $derived($isAuthenticated && !$mustChangePassword);

  function retry() {
    backendStatus.check();
    void onretry();
  }
</script>

<div class="card load-failed" role="alert" data-testid="load-failed">
  <Icon icon={$isBackendOffline ? 'mdi:cloud-off-outline' : 'mdi:alert-circle-outline'} width="32" />
  <h1>{title ?? `Couldn't load ${what}`}</h1>
  {#if !toldWhy}
    <p>{actions ? "It can't be opened right now. Try again in a minute." : 'HOPS can\'t show this right now. Click Retry in a minute.'}</p>
  {:else}
    <p>{endSentence(reason)}</p>
    {#if $backendStatus.status === 'offline'}
      {#if reason !== HOPS_UNREACHABLE}<p>{HOPS_UNREACHABLE}</p>{/if}
    {:else if $backendStatus.status === 'error'}
      <!-- Settings may not open while the server answers with errors, so the report request says where HOPS's log is,
           as the can't-start page does (review R27-3). -->
      <p>
        The HOPS server was reached but answered with an error. Click Retry. If it keeps happening, please report it at
        <a href="https://github.com/weaversgrainthorpe/HOPS/issues">github.com/weaversgrainthorpe/HOPS/issues</a>, {REPORT_WITH_LOG_FILE}.
      </p>
    {/if}
  {/if}
  <div class="actions">
    {#if actions}{@render actions()}{:else}<ActionButton action="retry" onclick={retry} />{/if}
  </div>
</div>

<style>
  .card {
    max-width: 440px;
    margin: 4rem auto 0;
    text-align: center;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.75rem;
  }

  /* The picture alone: the button's own icon keeps the button's colour. */
  .card > :global(svg) {
    color: var(--color-error);
  }

  h1 {
    margin: 0;
    font-size: var(--font-h1);
  }

  p {
    margin: 0;
    color: var(--text-secondary);
    overflow-wrap: anywhere;
  }

  .actions {
    margin: 0.5rem 0;
  }

  .actions :global(.action-btn) {
    min-height: 44px;
  }
</style>
