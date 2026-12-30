<script lang="ts">
  /**
   * In place of a page that can't be shown (owner's words, 2026-12-30): the address is no page of HOPS (404), or HOPS
   * itself failed while it drew the page (anything else). No technical words (owner, 2026-12-08): SvelteKit writes the
   * fault itself to the browser's console.
   */
  import { page } from '$app/state';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import GoHomeLink from '#lib/components/shared/GoHomeLink.svelte';
  import FailedCard from '#lib/components/FailedCard.svelte';
  import NotFound from '#lib/components/NotFound.svelte';
  import { ISSUES_ADDRESS } from '#lib/utils/reportWhere.ts';
</script>

{#if page.status === 404}
  <NotFound title="Page not found" text="There's no HOPS page at this address." />
{:else}
  <main>
    <FailedCard title="HOPS couldn't show this page">
      <p>
        A fault inside HOPS stopped this page from being shown; it isn't anything you did. Click Retry. If it keeps
        happening, please report it at <a href="https://{ISSUES_ADDRESS}">{ISSUES_ADDRESS}</a>.
      </p>
      {#snippet actions()}
        <ActionButton action="retry" onclick={() => location.reload()} />
        <GoHomeLink />
      {/snippet}
    </FailedCard>
  </main>
{/if}

<style>
  main {
    padding: 2rem 1rem;
  }

  /* As high as the Retry beside it (FailedCard). */
  main :global(.actions .btn) {
    min-height: 44px;
  }
</style>
