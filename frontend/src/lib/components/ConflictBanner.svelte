<script lang="ts">
  import { saveConflict, loadConfig } from '$lib/stores/config';
  import {
    sessionConflict, sessionGone, leaseLost, keepEditingAfterConflict, reloadAfterConflict, saveDraftAsNewDashboard, leaveAfterGone, dirty, MaybeSavedError
  } from '$lib/stores/editSession';
  import { dashboardHref } from '$lib/stores/config';
  import { goto } from '$app/navigation';
  import Icon from '@iconify/svelte';

  let reloading = $state(false);
  let savingNew = $state(false);
  /** Why Save as a new dashboard failed (the draft is kept). */
  let newProblem = $state('');

  // Keep the changes as a new dashboard (the stored one is left alone), then edit that one.
  async function saveAsNew() {
    savingNew = true;
    newProblem = '';
    try {
      const made = await saveDraftAsNewDashboard();
      // null: saved, but it can't be opened here; a message that stays says so and edit mode is left.
      if (made) await goto(dashboardHref(made.path));
    } catch (e) {
      const why = e instanceof Error && e.message ? e.message.replace(/\.+$/, '') : 'the request failed';
      newProblem = e instanceof MaybeSavedError
        ? `${why}. Your changes are still here.`
        : `Not saved as a new dashboard: ${why}. Your changes are still here.`;
    } finally {
      savingNew = false;
    }
  }

  // Reload re-reads the server's config. loadConfig() clears saveConflict
  // only when the reload succeeds, so a failed reload keeps the banner up.
  async function reload() {
    reloading = true;
    try {
      await loadConfig();
    } finally {
      reloading = false;
    }
  }

  // An edit session's save was refused: the draft is still held. Reload ends
  // the session (the draft is lost) and reloads; Keep editing hides this
  // message and leaves the draft and session exactly as they are.
  async function reloadSession() {
    reloading = true;
    try {
      await reloadAfterConflict();
    } finally {
      reloading = false;
    }
  }
</script>

<!-- A save was rejected because the dashboard changed elsewhere. Deliberately
     NOT dismissible: the only way out is Reload, so an unsaved change can
     never be mistaken for a saved one. -->
{#if $sessionGone}
  <!-- The dashboard was deleted somewhere else: the draft has nowhere to go. Never goes away by itself. -->
  <div class="conflict-banner" role="alert" data-testid="session-gone">
    <Icon icon="mdi:alert-outline" width="20" />
    <span class="text">
      {#if $sessionGone.when === 'save'}
        <strong>Not saved:</strong> '{$sessionGone.name}' was deleted somewhere else, so these changes have nowhere to go.
      {:else if $dirty}
        '{$sessionGone.name}' was deleted somewhere else, so your unsaved changes have nowhere to go.
      {:else}
        '{$sessionGone.name}' was deleted somewhere else, so there is nothing left to edit here.
      {/if}
      {#if newProblem}<br />{newProblem}{/if}
    </span>
    {#if $dirty}
      <button type="button" class="reload" onclick={saveAsNew} disabled={savingNew}>
        {savingNew ? 'Saving…' : 'Save as a new dashboard'}
      </button>
    {/if}
    <button type="button" class="keep" onclick={leaveAfterGone} disabled={savingNew}>
      {$dirty ? 'Leave edit mode (lose my changes)' : 'Leave edit mode'}
    </button>
  </div>
{:else if $leaseLost}
  <!-- Another browser holds this dashboard's edit lease now: the draft is kept, and can't be saved
       over its edit. Goes away once this browser holds the lease again (HOPS keeps trying). -->
  <div class="conflict-banner" role="alert" data-testid="lease-lost">
    <Icon icon="mdi:alert-outline" width="20" />
    <span class="text">
      {$leaseLost.message} Your changes here are kept, but they can't be saved over that edit. HOPS checks again every minute.
      {#if newProblem}<br />{newProblem}{/if}
    </span>
    {#if $dirty}
      <button type="button" class="reload" onclick={saveAsNew} disabled={savingNew}>
        {savingNew ? 'Saving…' : 'Save my version as a new dashboard'}
      </button>
    {/if}
    <button type="button" class="keep" onclick={leaveAfterGone} disabled={savingNew}>
      {$dirty ? 'Leave edit mode (lose my changes)' : 'Leave edit mode'}
    </button>
  </div>
{:else if $sessionConflict}
  <div class="conflict-banner" role="alert">
    <Icon icon="mdi:alert-outline" width="20" />
    <span class="text">
      This dashboard was changed somewhere else, so your changes were <strong>not</strong> saved.
      {#if newProblem}<br />{newProblem}{/if}
    </span>
    <button type="button" class="reload" onclick={saveAsNew} disabled={reloading || savingNew}>
      {savingNew ? 'Saving…' : 'Save my version as a new dashboard'}
    </button>
    <button type="button" class="reload" onclick={reloadSession} disabled={reloading || savingNew}>
      {reloading ? 'Reloading…' : 'Reload (lose my draft)'}
    </button>
    <button type="button" class="keep" onclick={keepEditingAfterConflict} disabled={reloading || savingNew}>
      Keep editing
    </button>
  </div>
{:else if $saveConflict}
  <div class="conflict-banner" role="alert">
    <Icon icon="mdi:alert-outline" width="20" />
    <span class="text">
      This dashboard was changed somewhere else, so your last change was <strong>not</strong> saved.
    </span>
    <button type="button" class="reload" onclick={reload} disabled={reloading}>
      {reloading ? 'Reloading…' : 'Reload'}
    </button>
  </div>
{/if}

<style>
  .conflict-banner {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    padding: 0.55rem 1rem;
    background: linear-gradient(180deg, #7f1d1d 0%, #991b1b 100%);
    color: #fee2e2;
    font-size: 0.9rem;
    border-bottom: 1px solid #b91c1c;
    box-shadow: 0 1px 3px rgba(0, 0, 0, 0.25);
  }

  .text {
    line-height: 1.4;
    flex: 1;
  }

  .reload {
    padding: 0.25rem 0.8rem;
    border-radius: 0.25rem;
    border: 1px solid #fecaca;
    background: #fee2e2;
    color: #7f1d1d;
    font-weight: 600;
    cursor: pointer;
  }

  .keep {
    padding: 0.25rem 0.8rem;
    border-radius: 0.25rem;
    border: 1px solid #fecaca;
    background: transparent;
    color: #fee2e2;
    font-weight: 600;
    cursor: pointer;
  }

  .reload:disabled,
  .keep:disabled {
    opacity: var(--disabled-opacity);
    cursor: wait;
  }

  @media (max-width: 600px) {
    .conflict-banner {
      flex-wrap: wrap;
      font-size: 0.85rem;
      padding: 0.45rem 0.75rem;
    }
  }
</style>
