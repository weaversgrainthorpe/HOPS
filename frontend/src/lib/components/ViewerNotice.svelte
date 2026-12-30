<script lang="ts">
  /**
   * What someone who isn't signed in sees in place of a dashboard they can't open (Task 93): an address
   * with no dashboard, or one marked Admin only (HOPS never sends those to them, so the page can't tell
   * the two apart and says both in one sentence), and "/" when every dashboard is Admin only.
   *
   * The look is the "No dashboards yet" card on "/" (routes/+page.svelte), as NeedsBiggerScreen: a
   * picture, the sentence and the buttons. **Sign in** opens the existing sign-in dialog; a narrow
   * screen (Task 92) has no Sign in, as it has no sign-in anywhere.
   */
  import Icon from '@iconify/svelte';
  import { goto } from '$app/navigation';
  import Button from './shared/Button.svelte';
  import LoginDialog from './LoginDialog.svelte';
  import { phoneScreen } from '#lib/stores/phoneScreen.ts';

  interface Props {
    text: string;
    /** Where **See the dashboards you can open** goes; absent: no such button. */
    seeHref?: string;
  }
  let { text, seeHref }: Props = $props();

  let signingIn = $state(false);
  // A dialog open when the window turns narrow closes (as the top bar's does).
  $effect(() => {
    if ($phoneScreen) signingIn = false;
  });
</script>

<div class="viewer-notice" data-testid="viewer-notice">
  <div class="card">
    <Icon icon="mdi:view-dashboard-outline" width="40" />
    <p>{text}</p>
    <div class="actions">
      {#if seeHref !== undefined}
        <Button variant="primary" onclick={() => goto(seeHref)}>See the dashboards you can open</Button>
      {/if}
      {#if !$phoneScreen}
        <Button variant={seeHref !== undefined ? 'secondary' : 'primary'} onclick={() => (signingIn = true)}>Sign in</Button>
      {/if}
    </div>
  </div>
</div>

{#if signingIn && !$phoneScreen}
  <LoginDialog
    intro="Sign in to open the dashboards that are for the admin only."
    onSuccess={() => (signingIn = false)}
    onCancel={() => (signingIn = false)}
  />
{/if}

<style>
  .viewer-notice {
    padding: 2rem 1rem;
  }

  .card {
    max-width: 440px;
    margin: 4rem auto 0;
    text-align: center;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.75rem;
  }

  .card :global(svg) {
    color: var(--text-secondary);
  }

  p {
    margin: 0;
    color: var(--text-secondary);
  }

  .actions {
    margin: 0.5rem 0;
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 0.5rem;
  }
</style>
