<script lang="ts">
  import { migrationFailure, migrationFailureKind, migrationFailureHint } from '$lib/stores/config';
  import { isAuthenticated, mustChangePassword } from '$lib/stores/auth';
  import Icon from '@iconify/svelte';

  interface Props {
    /** Signed in on Settings: link straight to the Backups page. */
    signedIn?: boolean;
    /** Shown on Settings itself (signed out): say to sign in here, not link to this same page. */
    onSettingsPage?: boolean;
  }
  let { signedIn = false, onSettingsPage = false }: Props = $props();
  // Only a signed-in admin is sent the message (Task 113, F5); a visitor is told to sign in, so
  // the words never point at a message they can't see.
  const seesMessage = $derived(signedIn || ($isAuthenticated && !$mustChangePassword));
  const fixCause = $derived(seesMessage
    ? 'Fix the cause in the message above (often disk space, or HOPS not being allowed to write to its backups folder)'
    : 'Sign in to see the message that says why; the cause is often disk space, or HOPS not being allowed to write to its backups folder. Fix it');
</script>

<!-- Full-page notice shown instead of the app while the stored config could
     not be migrated to v3. The server refuses config requests in this state;
     restoring the backup before the upgrade in v3 would only be migrated again, so the remedy is
     HOPS 2.2.1 (with that backup) and a report. A stored config that can't be read at all is
     not known to be HOPS 2 data, so no pre-v3 copy exists: a recent backup is the remedy. A 3.0/3.1
     layout that could not be converted is untouched, with its backup before the upgrade; if that copy
     could not be taken, nothing was converted and no copy is claimed. -->
<main class="migration-failed status-banner boxed tone-error" role="alert">
  <Icon icon="mdi:database-alert-outline" width="48" />
  <h1>HOPS couldn't update your saved dashboards to this version</h1>
  <p>
    Your saved dashboards and settings couldn't be updated, so HOPS stopped rather than
    risk losing them. Nothing has been changed.
  </p>
  {#if $migrationFailureKind === 'upgrade'}
    <!-- The start-up upgrade to the new tables (data rework): its own words say what happened, whether the
         safety backup holds a copy, and what to do; the technical words are behind Details, for the admin. -->
    <p>{$migrationFailureHint || 'HOPS stopped before changing your data.'}</p>
    {#if seesMessage && $migrationFailure}
      <details class="problem-details"><summary>Details</summary><pre class="detail">{$migrationFailure}</pre></details>
    {:else if !seesMessage}
      <p>Sign in to see the details.</p>
    {/if}
  {:else if $migrationFailure}
    <pre class="detail">{$migrationFailure}</pre>
  {/if}
  {#if $migrationFailureKind === 'upgrade'}
    <!-- said above -->
  {:else if $migrationFailureKind === 'backup'}
    <p>
      HOPS could not save a copy of your HOPS 2 data first, so it converted nothing. Your data is
      untouched, and HOPS 2.2.1 opens it as before. {fixCause}, then start HOPS 3 again.
    </p>
  {:else if $migrationFailureKind === 'corrupt'}
    <p>
      Your saved dashboards and settings can't be read. Restore a recent backup (Settings › Backups); HOPS
      takes one before every change, in its backups folder. HOPS has not converted or replaced
      anything.
    </p>
  {:else if $migrationFailureKind === 'layout-upgrade'}
    <p>HOPS could not convert your dashboards to the new layout. Nothing was changed; a copy was saved first (Settings › Backups, the one named Before the upgrade to {__APP_VERSION__}).</p>
    <p>HOPS 3.1 still opens your data as before, so you can go back to it until this is fixed.</p>
  {:else if $migrationFailureKind === 'layout-upgrade-backup'}
    <p>
      HOPS could not save a copy of your data first, so it converted nothing. Your data is
      untouched, and HOPS 3.1 opens it as before. {fixCause}, then start HOPS again.
    </p>
  {:else if $migrationFailureKind === 'layout'}
    <p>
      This data is from a pre-release build of HOPS 3, which has no update path. {seesMessage
        ? 'The message above says what to do.'
        : 'Sign in to see the message that says what to do.'}
    </p>
  {:else}
    <p>
      To keep using HOPS meanwhile, go back to HOPS 2.2.1. Before upgrading, HOPS saved a
      complete copy of your HOPS 2 data (Settings › Backups, the one named Before the upgrade to {__APP_VERSION__}),
      and HOPS 2.2.1 can restore it: the Installation & Deployment Guide, Rolling back from 3.x to 2.2.1, says how.
    </p>
  {/if}
  {#if $migrationFailureKind !== 'upgrade'}
  <p>
    {seesMessage ? 'Please report the problem, with the message above, at' : 'Sign in to see the message, then please report the problem, with that message, at'}
    <a href="https://github.com/weaversgrainthorpe/HOPS/issues" rel="noopener noreferrer" target="_blank">github.com/weaversgrainthorpe/HOPS/issues</a>.
  </p>
  {/if}
  <p>
    {#if signedIn}
      Your backups are also listed in <a class="settings-link" href="/settings/backups">Settings › Backups</a>.
    {:else if onSettingsPage}
      Signed in, your backups are listed under Backups on this page.
    {:else}
      Signed in, your backups are listed in <a class="settings-link" href="/settings">Settings › Backups</a>.
    {/if}
  </p>
</main>

<style>
  /* The look is app.css .status-banner (boxed, error tone), as a page of its own: the theme's colours, never
     fixed ones. */
  .migration-failed {
    display: block;
    max-width: 40rem;
    margin: 4rem auto;
    padding: 2rem;
    text-align: center;
    font-size: 1rem;
  }

  h1 {
    font-size: 1.4rem;
    margin: 0.75rem 0;
    color: var(--color-error-text);
  }

  .detail {
    text-align: left;
    white-space: pre-wrap;
    word-break: break-word;
    background: var(--bg-primary);
    border: 1px solid var(--border);
    padding: 0.75rem;
    border-radius: 0.25rem;
    font-size: var(--font-small);
  }

</style>
