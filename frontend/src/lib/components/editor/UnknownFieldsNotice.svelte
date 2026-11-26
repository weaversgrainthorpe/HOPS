<script lang="ts">
  import Button from '$lib/components/shared/Button.svelte';
  import { countWords } from '$lib/utils/formatCount';
  // Edit mode: says once when the dashboard stores settings HOPS doesn't recognise (kept from an
  // older import) and offers to remove them in one save. A failed check or removal is shown with
  // its reason, never swallowed.
  import { getUnknownFields, removeUnknownFields } from '$lib/utils/api';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { loadConfig } from '$lib/stores/config';
  import { dirty, expectExternalSave, editLeaseToken } from '$lib/stores/editSession';

  let { dashboardId, revision }: { dashboardId: string; revision: number } = $props();

  let fields = $state<string[]>([]);
  let checkError = $state<string | null>(null);
  let removeError = $state<string | null>(null);
  let removing = $state(false);
  let dismissed = $state(false);
  let seq = 0;

  const key = (id: string, rev: number) => `hops.unknownFieldsDismissed.${id}.${rev}`;
  function wasDismissed(id: string, rev: number): boolean {
    try {
      return sessionStorage.getItem(key(id, rev)) === '1';
    } catch {
      return false;
    }
  }
  function reason(e: unknown): string {
    return e instanceof Error && e.message ? e.message : String(e);
  }

  async function check(id: string, rev: number) {
    const mine = ++seq;
    checkError = null;
    try {
      const list = await getUnknownFields(id);
      if (mine !== seq) return;
      fields = list;
      dismissed = wasDismissed(id, rev);
    } catch (e) {
      if (mine !== seq) return;
      fields = [];
      checkError = reason(e);
    }
  }

  $effect(() => {
    removeError = null;
    void check(dashboardId, revision);
  });

  function dismiss() {
    dismissed = true;
    try {
      sessionStorage.setItem(key(dashboardId, revision), '1');
    } catch {
      // nsf: allow The dismissal is remembered for this view only.
    }
  }

  async function remove() {
    removing = true;
    removeError = null;
    try {
      // Part of the edit session: its lease token, so its own lease never refuses it.
      const leaseToken = editLeaseToken(dashboardId);
      const res = leaseToken ? await removeUnknownFields(dashboardId, revision, leaseToken) : await removeUnknownFields(dashboardId, revision);
      if (res.removed > 0) {
        expectExternalSave(dashboardId, res.revision, 'Unrecognised settings removed; you are now editing the latest version.');
        await loadConfig();
      }
      // Ask again rather than assume the list is empty: anything left is shown.
      await check(dashboardId, res.revision);
      if (fields.length > 0 && checkError === null) {
        removeError = 'Some settings are still there after the removal.';
      }
    } catch (e) {
      removeError = reason(e);
    } finally {
      removing = false;
    }
  }
</script>

{#if checkError !== null}
  <div class="alert-warning unknown-notice" role="alert">
    <span>Couldn't check for unrecognised settings ({checkError})</span>
    <ActionButton action="retry" small onclick={() => check(dashboardId, revision)} />
  </div>
{:else if fields.length > 0 && !dismissed}
  <div class="alert-warning unknown-notice" role="status">
    <span>
      This dashboard has {countWords(fields.length, 'setting')} HOPS doesn't recognise (kept from an older import).
    </span>
    <span class="actions">
      <Button variant="secondary" size="small" onclick={remove} disabled={removing || $dirty}>Remove them</Button>
      <ActionButton action="dismiss" small onclick={dismiss} disabled={removing} />
    </span>
    <details class="list">
      <summary>Show which</summary>
      <ul>
        {#each fields as f, i (i)}
          <li>{f}</li>
        {/each}
      </ul>
    </details>
    {#if $dirty}
      <span class="why">Save or discard your changes first, then remove them.</span>
    {/if}
    {#if removeError}
      <span class="why error" role="alert">Couldn't remove them: {removeError}</span>
    {/if}
  </div>
{/if}

<style>
  /* The look is app.css .alert-warning (CA3-12). Only its tint is mixed into the page colour, not
     transparency: it sits over the dashboard's picture and must stay readable there. */
  .unknown-notice {
    margin: 0.75rem 1rem 0;
    background: color-mix(in srgb, var(--color-warning) 15%, var(--bg-primary));
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 1rem;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
  }
  .list {
    flex-basis: 100%;
    font-size: var(--font-small);
  }
  .list ul {
    margin: 0.4rem 0 0;
    padding-left: 1.2rem;
    max-height: 12rem;
    overflow-y: auto;
    overflow-wrap: anywhere;
  }
  .why {
    flex-basis: 100%;
    font-size: var(--font-small);
  }
  .why.error {
    color: var(--color-error-text);
  }
</style>
