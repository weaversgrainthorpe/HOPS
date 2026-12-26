<script lang="ts">
  import { migrationFailure, migrationFailureKind, migrationFailureHint, migrationFailureReport } from '$lib/stores/config';
  import { isAuthenticated, mustChangePassword } from '$lib/stores/auth';
  import { phoneScreen } from '$lib/stores/phoneScreen';
  import Icon from '@iconify/svelte';
  import Button from './shared/Button.svelte';
  import LoginDialog from './LoginDialog.svelte';
  import { REPORT_WITH_LOG_FILE } from '$lib/utils/reportWhere';

  interface Props {
    /** Signed in on Settings: link straight to the Backups page. */
    signedIn?: boolean;
    /** Shown on Settings itself (signed out): its own sign-in is on this page, so no Sign in here. */
    onSettingsPage?: boolean;
    /** Shown on Settings › Backups itself: the backups are listed below, so no link to the page it is on (review R26-6). */
    onBackupsPage?: boolean;
  }
  let { signedIn = false, onSettingsPage = false, onBackupsPage = false }: Props = $props();
  // Only the signed-in admin is told why HOPS is unavailable (owner, 2026-11-30, R2 "Who is told why": "end
  // users have no thought, care or need to know anything about why the system is unavailable - only admins
  // do"). The server sends anyone else no words, kind or hint ('unavailable'); they see only that HOPS isn't
  // available, and a Sign in.
  const seesMessage = $derived((signedIn || ($isAuthenticated && !$mustChangePassword)) && $migrationFailureKind !== 'unavailable');
  // The upgrade's own words say whether to report it; any other answer brought no words of its own, so it asks.
  const reportsHere = $derived($migrationFailureKind !== 'upgrade' || $migrationFailureReport);

  /** An answer with no words of its own: says only that, before the request for a report (with HOPS's log). */
  const NO_WORDS = "HOPS didn't send this page what went wrong.";

  /** The page's main landmark, except on Settings, whose page is one already. */
  const root = $derived(onSettingsPage ? 'div' : 'main');

  let signingIn = $state(false);
  // A dialog open when the window turns narrow closes (as ViewerNotice's does).
  $effect(() => {
    if ($phoneScreen) signingIn = false;
  });
</script>

{#if !seesMessage}
  <!-- Anyone not signed in as the admin: only that HOPS isn't available, and a Sign in (the look of
       ViewerNotice: the sentence and the button). Settings has its own sign-in on the page. -->
  <svelte:element this={root} class="migration-failed unavailable" data-testid="hops-unavailable">
    <Icon icon="mdi:cloud-off-outline" width="40" />
    <h1>HOPS isn't available right now.</h1>
    {#if !onSettingsPage && !$phoneScreen}
      <Button variant="primary" onclick={() => (signingIn = true)}>Sign in</Button>
    {/if}
  </svelte:element>
  {#if signingIn && !$phoneScreen}
    <LoginDialog
      intro="Sign in as the admin to see why HOPS isn't available."
      onSuccess={() => (signingIn = false)}
      onCancel={() => (signingIn = false)}
    />
  {/if}
{:else}
<!-- The page shown in place of HOPS to the signed-in admin while the start-up upgrade of the data failed or was
     refused, and HOPS changed nothing (the server's only kind: 'upgrade'; everyone else gets 'unavailable', above).
     The upgrade's own words say what happened, whether the safety backup holds a copy, and what to do; the
     technical words are in HOPS's log, never on the page (owner, 2026-12-08). -->
<svelte:element this={root} class="migration-failed status-banner boxed tone-error" role="alert">
  <Icon icon="mdi:database-alert-outline" width="48" />
  <h1>HOPS couldn't update your saved dashboards to this version</h1>
  <!-- What it does to the admin's things, once (wording round W9): the upgrade's own words below say what failed, that
       it changed nothing, and what to do; this line never repeats them. -->
  <p data-testid="effect-line">
    Until this is put right, your dashboards don't open for anyone: visitors see only that HOPS isn't available.
  </p>
  <p>{$migrationFailureHint || NO_WORDS}</p>
  {#if reportsHere}
  <!-- Where to report, wherever the page asks for a report (R5), in one sentence with where HOPS's log is (review R26-7:
       the upgrade's own step never asks too; plainerr.ReportOnStartPage says the same on the "can't start" page). It
       opens in this tab (R8: the owner's "no new tab"). -->
  <p data-testid="report-line">
    Please report it at
    <a href="https://github.com/weaversgrainthorpe/HOPS/issues">github.com/weaversgrainthorpe/HOPS/issues</a>, {REPORT_WITH_LOG_FILE}.
  </p>
  {/if}
  <p>
    <!-- One place, said where it is (review R26-6, R5): the link always goes to Settings › Backups itself. -->
    {#if onBackupsPage}
      Your backups are listed below.
    {:else}
      Your backups are listed in <a class="settings-link" href="/settings/backups">Settings › Backups</a>.
    {/if}
  </p>
</svelte:element>
{/if}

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

  .unavailable {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.75rem;
  }

  .unavailable :global(svg) {
    color: var(--text-secondary);
  }

  .unavailable h1 {
    color: var(--text-primary);
  }

  h1 {
    font-size: 1.4rem;
    margin: 0.75rem 0;
    color: var(--color-error-text);
  }

</style>
