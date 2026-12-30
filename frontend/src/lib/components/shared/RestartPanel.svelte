<script lang="ts">
  /**
   * THE "Restart HOPS" panel (consistency R1): Settings › Global settings, and Settings › Backups for a
   * restore that waits for a restart. One look and one way:
   *   - a card in the theme's banner look (app.css .status-banner.boxed): warning while something waits
   *     for the restart, information otherwise, so a theme preset colours it;
   *   - the heading "Restart HOPS", the page's status line (what waits), the Restart HOPS button (busy
   *     on the button only) and the page's extra actions beside it (Cancel the restore);
   *   - a failure as the shared .alert-error, and "Other ways to restart HOPS" under it all.
   * The restart flow itself is lib/settings/restartHops.ts; the page runs it and says how it went.
   */
  import Icon from '@iconify/svelte';
  import type { Snippet } from 'svelte';
  import Button from './Button.svelte';
  import OtherRestartWays from './OtherRestartWays.svelte';
  import type { RestartRuntime } from '#lib/settings/restartHops.ts';

  interface Props {
    /** Something waits for the restart (saved settings, a restore): the warning look, a warning button. */
    waiting: boolean;
    /** Restarting, and waiting for HOPS to answer again: the button's own spinner. */
    busy?: boolean;
    onrestart: () => void;
    /** How HOPS runs, so Other ways to restart HOPS names the real service. */
    runtime?: RestartRuntime;
    /** What waits for the restart (or that nothing does). */
    status: Snippet;
    /** More buttons after Restart HOPS. */
    actions?: Snippet;
    /** How the last restart went, when it went well or needs links (the page words it). */
    result?: Snippet;
    /** The last restart's failure, in words: shown as the shared .alert-error. */
    error?: string;
    testid?: string;
    /** The failure's data-testid (the page's status line keeps its own). */
    errorTestid?: string;
  }

  let { waiting, busy = false, onrestart, runtime = {}, status, actions, result, error = '', testid = 'restart-panel', errorTestid = 'restart-status' }: Props = $props();

  const uid = $props.id();
  const headingId = `restart-heading-${uid}`;
</script>

<section
  class="restart-panel status-banner boxed"
  class:tone-info={!waiting}
  class:waiting
  aria-labelledby={headingId}
  data-testid={testid}
>
  <Icon icon="mdi:restart" width="20" />
  <div class="restart-text">
    <strong id={headingId} class="restart-heading">Restart HOPS</strong>
    {@render status()}
    <div class="restart-actions">
      <Button variant={waiting ? 'warning' : 'secondary'} icon="mdi:restart" loading={busy} onclick={onrestart}>Restart HOPS</Button>
      {#if actions}{@render actions()}{/if}
    </div>
    {#if result}{@render result()}{/if}
    {#if error}
      <div class="alert-error" role="alert" data-testid={errorTestid}>{error}</div>
    {/if}
    <OtherRestartWays {runtime} />
  </div>
</section>

<style>
  /* The card is app.css .status-banner.boxed; only its layout is here. */
  .restart-panel {
    align-items: flex-start;
    padding: 0.85rem 1.1rem;
    margin: 0 0 1.5rem;
    font-size: inherit;
  }
  .restart-panel > :global(svg) {
    margin-top: 0.1rem;
  }
  .restart-text {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    min-width: 0;
    flex: 1;
  }
  .restart-text :global(p) {
    margin: 0;
  }
  .restart-heading {
    margin: 0;
    font-size: 1rem;
    color: var(--text-primary);
  }
  .restart-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 1rem;
  }
  /* On the card's tint the accent colour is too faint to read (settings-contrast): the page's text colour,
     underlined, as a link to another place is. */
  .restart-text :global(.other-ways summary) {
    color: var(--text-primary);
    text-decoration: underline;
  }
  .restart-text :global(a) {
    overflow-wrap: anywhere;
  }
  .alert-error {
    overflow-wrap: anywhere;
  }
</style>
