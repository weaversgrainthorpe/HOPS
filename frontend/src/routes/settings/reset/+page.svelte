<script lang="ts" module>
  /** From the confirmed question until the starting dashboards are read (a safety backup can take a while). Kept outside the
   *  page, so one left and opened again meanwhile still shows it. */
  let resetting = $state(false);
</script>

<script lang="ts">
  import Icon from '@iconify/svelte';
  import { errorReasonInline, errorReasonShort, endSentence, isSignedOut } from '#lib/utils/errors.ts';
  import { get } from 'svelte/store';
  import { toast } from '#lib/stores/toast.ts';
  import { anyBeingEditedRefusal } from '#lib/stores/editSession.ts';
  import { isBackendOffline } from '#lib/stores/backendStatus.ts';
  import { resetConfig, EditLeaseError } from '#lib/utils/api.ts';
  import { loadConfig, configError, refreshServerNotices, saidOutcomeUnknown } from '#lib/stores/config.ts';
  import { confirmWithAlsoAffected } from '#lib/settings/alsoAffected.ts';

  // Settings → Factory reset: on its own page, never next to everyday settings.
  // The button is an emergency stop — a round red mushroom cap on a yellow housing, drawn
  // with CSS and inline SVG only. The look never makes a reset easier: pressing it only opens the
  // same confirmation as before.

  // Shown pressed in while a key holds it (the mouse uses :active).
  let pressing = $state(false);
  function onKeyDown(e: KeyboardEvent) {
    if (e.key === 'Enter' || e.key === ' ') pressing = true;
  }
  const release = () => (pressing = false);

  /** Refused (before and after the question) while any dashboard has an open edit session or draft. */
  function resetRefused(): boolean {
    const why = anyBeingEditedRefusal('Not reset', 'reset');
    if (why) toast.error(why, 0);
    return !!why;
  }

  async function handleFactoryReset() {
    if (resetting || resetRefused()) return;
    const confirmed = await confirmWithAlsoAffected({
      title: 'Reset all dashboards to the starting ones?',
      message: "Every dashboard, tab, folder and tile is deleted, and HOPS's starting dashboards, Sample 3.2 and Admin tools 3.2, take their place. Your settings, icons, backgrounds, detectors and scans stay as they are. A safety backup is taken first; if that fails, nothing is reset. You can get your dashboards back only by restoring that safety backup from Settings › Backups. If HOPS's database is damaged, HOPS keeps a copy of it instead of a safety backup, and that copy can't be restored.",
      confirmText: 'Reset all dashboards',
      confirmStyle: 'danger',
    });
    if (!confirmed || resetRefused()) return;
    resetting = true;
    try {
      await reset();
    } finally {
      resetting = false;
    }
  }

  async function reset() {
    let warning = '';
    try {
      ({ warning = '' } = await resetConfig());
    } catch (e) {
      const msg = errorReasonInline(e);
      // Being edited in another browser: already said, with Take over editing (editLease.ts).
      if (e instanceof EditLeaseError) return;
      if (isSignedOut(e)) {
        toast.error('You were signed out, so nothing was reset. Sign in, then click Factory reset again.', 0);
        return;
      }
      // No clear answer: HOPS may have done it, or still be at it, so how to find out is said (this page shows no
      // dashboards); the dashboards (and notices) are read again, as after a delete.
      if (saidOutcomeUnknown(e, 'the factory reset was done',
        'To find out, wait a minute, reload the page and open Settings › Dashboards: if only Sample 3.2 and Admin tools 3.2 are there, it was done, and what you had before is listed on Settings › Backups.')) return;
      // The server's sentence may already say nothing was changed ("…so nothing was reset: …").
      toast.error(/nothing was (reset|changed)/i.test(msg) ? endSentence(msg) : `Couldn't do the factory reset: ${msg}. Nothing was changed.`, 0);
      // A failed safety backup is also a Settings notice until a backup works.
      void refreshServerNotices();
      return;
    }
    // The reset signed everyone out (the old database was damaged, Task 169): said first and kept on
    // screen, before the reload and the sign-in it leads to.
    if (warning) toast.warning(warning, 0);
    // The reset itself is done; re-reading the dashboards is a separate step that can fail on
    // its own — say exactly that, never "reset failed" and never a success over stale data.
    await loadConfig();
    const reloadError = get(configError);
    if (reloadError) {
      toast.error(`The factory reset was done, but the dashboards couldn't be reloaded: ${errorReasonShort(reloadError)}. Reload the page.`);
      return;
    }
    if (!warning) toast.success('Reset the dashboards to Sample 3.2 and Admin tools 3.2');
  }
</script>

<h2 class="section-title">Factory reset</h2>
<p class="lede">Delete every dashboard, tab, folder and tile and start again with HOPS's starting dashboards, Sample 3.2 and Admin tools 3.2. Your settings, icons, backgrounds, detectors and scans stay as they are. A safety backup is taken first; to get your dashboards back, restore it from <a href="/settings/backups">Settings › Backups</a>. You'll be asked to confirm before anything is deleted.</p>
<button
  type="button"
  class="estop"
  class:pressing
  onclick={handleFactoryReset}
  onkeydown={onKeyDown}
  onkeyup={release}
  onblur={release}
  disabled={$isBackendOffline || resetting}
  aria-busy={resetting || undefined}
>
  <span class="estop-housing" aria-hidden="true">
    <span class="estop-collar"></span>
    <span class="estop-cap">
      <svg class="estop-symbol" viewBox="0 0 24 24" focusable="false">
        <path d="M12 3v8" />
        <path d="M7.05 6.05a7.5 7.5 0 1 0 9.9 0" />
      </svg>
    </span>
  </span>
  <span class="estop-label">Factory reset</span>
</button>
{#if resetting}
  <p class="resetting" role="status"><Icon icon="mdi:loading" width="18" class="spin" /> Resetting…</p>
{/if}

<style>
  /* The emergency stop. Colours (WCAG AA, non-text ≥ 3:1):
       red cap #dc2626 on yellow housing #facc15 ≈ 3.2:1
       yellow housing on the dark page, and its #1f2937 rim on a light page, ≫ 3:1
       white symbol on the red cap ≈ 4.8:1 */
  .estop {
    display: inline-flex;
    flex-direction: column;
    align-items: center;
    gap: 0.6rem;
    margin-top: 0.5rem;
    padding: 0.5rem;
    border: none;
    border-radius: 1.25rem;
    background: transparent;
    color: var(--text-primary);
    font: inherit;
    cursor: pointer;
  }

  .estop:focus-visible {
    outline: 3px solid var(--accent-solid);
    outline-offset: 4px;
  }

  .estop-housing {
    position: relative;
    display: grid;
    place-items: center;
    width: 152px;
    height: 152px;
    border-radius: 1.5rem;
    border: 2px solid #1f2937;
    background-color: #facc15;
    background-image: linear-gradient(160deg, rgba(255, 255, 255, 0.35), rgba(255, 255, 255, 0) 45%, rgba(0, 0, 0, 0.12));
    box-shadow: 0 6px 14px rgba(0, 0, 0, 0.35), inset 0 -4px 0 rgba(0, 0, 0, 0.15);
  }

  /* The dark ring the mushroom sits in. */
  .estop-collar {
    position: absolute;
    width: 122px;
    height: 122px;
    border-radius: 50%;
    background: radial-gradient(circle at 50% 40%, #4b5563, #111827 70%);
    box-shadow: inset 0 3px 6px rgba(0, 0, 0, 0.6);
  }

  .estop-cap {
    position: relative;
    display: grid;
    place-items: center;
    width: 100px;
    height: 100px;
    border-radius: 50%;
    background-color: #dc2626;
    background-image: radial-gradient(circle at 36% 30%, #f87171 0, #dc2626 42%, #991b1b 100%);
    box-shadow: 0 8px 0 #7f1d1d, 0 12px 16px rgba(0, 0, 0, 0.45), inset 0 -3px 6px rgba(0, 0, 0, 0.25);
    transform: translateY(-5px);
    transition: transform 80ms ease-out, box-shadow 80ms ease-out;
  }

  .estop-symbol {
    width: 44px;
    height: 44px;
    fill: none;
    stroke: #ffffff;
    stroke-width: 2.6;
    stroke-linecap: round;
  }

  /* Pressed: the mushroom sinks into its collar (mouse :active, or a held key). */
  .estop:not(:disabled):active .estop-cap,
  .estop.pressing:not(:disabled) .estop-cap {
    transform: translateY(3px) scale(0.97);
    box-shadow: 0 1px 0 #7f1d1d, 0 2px 4px rgba(0, 0, 0, 0.4), inset 0 3px 8px rgba(0, 0, 0, 0.35);
  }

  .estop:not(:disabled):hover .estop-cap {
    filter: brightness(1.08);
  }

  .resetting {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    margin: 0.5rem 0 0;
    color: var(--text-primary);
  }

  .estop-label {
    font-weight: 700;
    font-size: 1rem;
    letter-spacing: 0.02em;
  }

  .estop:disabled {
    cursor: not-allowed;
    opacity: var(--disabled-opacity);
  }

</style>
