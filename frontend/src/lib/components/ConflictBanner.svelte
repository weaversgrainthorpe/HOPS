<script lang="ts">
  import { errorReasonInline } from '#lib/utils/errors.ts';
  import { config, saveConflict, loadConfig } from '#lib/stores/config.ts';
  import {
    sessionConflict, sessionGone, leaseLost, keepEditingAfterConflict, reloadAfterConflict, saveDraftAsNewDashboard, leaveAfterGone, dirty, MaybeSavedError
  } from '#lib/stores/editSession.ts';
  import { dashboardHref } from '#lib/stores/config.ts';
  import { named } from '#lib/utils/untitled.ts';
  import { goto } from '$app/navigation';
  import Icon from '@iconify/svelte';
  import Button from '#lib/components/shared/Button.svelte';

  // A refused change comes from Settings › Dashboards, where every dashboard is listed: which one it was.
  const conflicted = $derived($config?.dashboards.find((d) => d.id === $saveConflict?.dashboardId));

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
      const why = errorReasonInline(e);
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
  <div class="conflict-banner status-banner tone-error" role="alert" data-testid="session-gone">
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
    <div class="buttons">
      {#if $dirty}
        <Button variant="secondary" size="small" loading={savingNew} onclick={saveAsNew}>Save as a new dashboard</Button>
      {/if}
      <Button variant="secondary" size="small" onclick={leaveAfterGone} disabled={savingNew}>
        {$dirty ? 'Leave edit mode (lose my changes)' : 'Leave edit mode'}
      </Button>
    </div>
  </div>
{:else if $leaseLost}
  <!-- Another browser holds this dashboard's edit lease now: the draft is kept, and can't be saved
       over its edit. Goes away once this browser holds the lease again (HOPS keeps trying). -->
  <div class="conflict-banner status-banner tone-error" role="alert" data-testid="lease-lost">
    <Icon icon="mdi:alert-outline" width="20" />
    <span class="text">
      {$leaseLost.message} Your changes here are kept, but they can't be saved over that edit. HOPS checks again every minute.
      {#if newProblem}<br />{newProblem}{/if}
    </span>
    <div class="buttons">
      {#if $dirty}
        <Button variant="secondary" size="small" loading={savingNew} onclick={saveAsNew}>Save my version as a new dashboard</Button>
      {/if}
      <Button variant="secondary" size="small" onclick={leaveAfterGone} disabled={savingNew}>
        {$dirty ? 'Leave edit mode (lose my changes)' : 'Leave edit mode'}
      </Button>
    </div>
  </div>
{:else if $sessionConflict}
  <div class="conflict-banner status-banner tone-error" role="alert">
    <Icon icon="mdi:alert-outline" width="20" />
    <span class="text">
      This dashboard was changed somewhere else, so your changes were <strong>not</strong> saved.
      {#if newProblem}<br />{newProblem}{/if}
    </span>
    <div class="buttons">
      <Button variant="secondary" size="small" loading={savingNew} disabled={reloading} onclick={saveAsNew}>Save my version as a new dashboard</Button>
      <Button variant="secondary" size="small" onclick={reloadSession} loading={reloading} disabled={savingNew}>
        {reloading ? 'Reloading…' : 'Reload (lose my changes)'}
      </Button>
      <Button variant="secondary" size="small" onclick={keepEditingAfterConflict} disabled={reloading || savingNew}>
        Keep editing
      </Button>
    </div>
  </div>
{:else if $saveConflict}
  <div class="conflict-banner status-banner tone-error" role="alert">
    <Icon icon="mdi:alert-outline" width="20" />
    <span class="text">
      {conflicted ? `"${named(conflicted.name)}"` : 'A dashboard'} was changed somewhere else, so your last change to it was <strong>not</strong> saved.
    </span>
    <div class="buttons">
      <Button variant="secondary" size="small" onclick={reload} loading={reloading}>
        {reloading ? 'Reloading…' : 'Reload'}
      </Button>
    </div>
  </div>
{/if}

<style>
  /* The look is app.css .status-banner (error tone) and its buttons the shared .btn-secondary: the theme's
     colours, never fixed ones. */
  .conflict-banner {
    flex-wrap: wrap;
  }
  /* When the words and the buttons don't fit on one line, the buttons go under the words. */
  .text {
    line-height: 1.4;
    flex: 1 1 calc(24rem - 28px);
  }
  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
</style>
