<script lang="ts">
  import { errorReasonShort } from '#lib/utils/errors.ts';
  // Edit… on a dashboard's, tab's or folder's row on Settings › Backgrounds: that place's background
  // picker (the dialog the tab and folder editors use, the same Background section as the dashboard's),
  // saved straight to its dashboard through the reports' revision-checked save
  // (reportActions.saveReportBackgroundEdit), never through edit mode. The same for all three kinds.
  //
  // It is held by the page, not by the row (Task 48 fix round 1): reading where pictures are used again
  // can remove the row (the place moved to another picture, or was deleted), and the picker and what it
  // has to say must outlive that. Every outcome that isn't a plain success goes to the page's notices
  // (`onnotice`: role=alert, kept until dismissed), never only a toast:
  //   - gone (the tab or folder was deleted): nothing saved, said, the picker closed;
  //   - conflict (the dashboard changed elsewhere): said, the dashboards and the usage reloaded, and the
  //     picker reopened at the new revision with the choice kept (also when only the usage re-read failed);
  //   - a refusal (someone is editing it — fetchAPI's toast has Take over editing —, being edited here,
  //     or the server's own refusal): in the picker, which stays open with the choice;
  //   - saved, but the usage couldn't be read again: said.
  import { get } from 'svelte/store';
  import { onMount } from 'svelte';
  import BackgroundConfigModal from './BackgroundConfigModal.svelte';
  import DashboardEditModal from '#lib/components/editor/DashboardEditModal.svelte';
  import { toast } from '#lib/stores/toast.ts';
  import { config, ensureFullConfig, hasPartialDashboards, animatedFolderBackgroundsFor } from '#lib/stores/config.ts';
  import { reducedMotion } from '#lib/stores/backgroundAnimation.ts';
  import { backgroundSummary } from '#lib/components/background/backgroundSummary.ts';
  import { storedBackground, saveReportBackgroundEdit, placeGoneText, type BackgroundPlaceRef } from '#lib/editor/reportActions.ts';
  import type { Background } from '#lib/types/index.ts';

  interface Props {
    place: BackgroundPlaceRef;
    /** The picker closed (saved, cancelled, or the place gone). */
    onclose: () => void;
    /** Read where pictures are used again; throws if it can't. */
    onchanged?: () => void | Promise<void>;
    /** Something to say that must stay on screen until dismissed (the page's notices). */
    onnotice: (text: string) => void;
  }

  let { place, onclose, onchanged, onnotice }: Props = $props();

  /** What the picker starts with, the revision it was read at, and `round` (a new round redraws it). */
  let editing = $state<{ start: Background | undefined; revision: number; round: number } | null>(null);
  let saving = $state(false);
  let hostError = $state('');
  // A folder's "animations are off" note links to its dashboard's settings (Settings' own dialog).
  let dashboardSettings = $state(false);

  // svelte-ignore state_referenced_locally
  const animated = animatedFolderBackgroundsFor(place.dashboardId);
  const runtime = $derived({
    reducedMotion: $reducedMotion,
    ...(place.kind === 'folder' ? { folderAnimationsOn: $animated } : {})
  });

  /** Read where pictures are used again; '' when done, else what to say. */
  async function refresh(): Promise<string> {
    try {
      await onchanged?.();
      return '';
    } catch (e) {
      return `The list couldn't be brought up to date: ${e instanceof Error ? e.message : String(e)}. Reload the page (press F5) before trying again.`;
    }
  }

  async function gone() {
    editing = null;
    const failed = await refresh();
    onnotice(failed ? `${placeGoneText(place).replace(/ The list below has been brought up to date\.$/, '')} ${failed}` : placeGoneText(place));
    onclose();
  }

  onMount(() => {
    void (async () => {
      try {
        if (hasPartialDashboards(get(config))) await ensureFullConfig();
      } catch (e) {
        onnotice(`Couldn't open the background of "${place.name}": the dashboards couldn't be read (${errorReasonShort(e)}). Reload the page and try again.`);
        return onclose();
      }
      if (!get(config)) {
        onnotice(`Couldn't open the background of "${place.name}": the dashboards aren't loaded in this page. Reload the page (press F5) and try again.`);
        return onclose();
      }
      const s = storedBackground(place);
      if (!s) return void (await gone());
      editing = { start: s.background, revision: s.dashboard.revision, round: 1 };
    })();
  });

  async function save(bg: Background | undefined) {
    if (!editing || saving) return;
    hostError = '';
    saving = true;
    try {
      const was = editing;
      const r = await saveReportBackgroundEdit(place, was.revision, bg);
      if (r.ok) {
        editing = null;
        toast.success(r.message);
        const failed = await refresh();
        if (failed) onnotice(`Saved the background of "${place.name}", but ${failed.charAt(0).toLowerCase()}${failed.slice(1)}`);
        onclose();
        return;
      }
      if (r.gone) return void (await gone());
      if (!r.conflict) {
        // Refused: being edited here or in another browser (fetchAPI's toast has Take over editing), or
        // the server's own refusal. The picker stays open with the choice.
        hostError = r.message;
        return;
      }
      // Changed elsewhere; the dashboards are reloaded by now. Reopen first (the picker is the page's,
      // so reading the usage again can't take it away), then bring the list up to date.
      const now = storedBackground(place);
      if (!now) return void (await gone());
      if (r.reloadError) {
        editing = null;
        onnotice(r.message);
        onclose();
        return;
      }
      const theirs = JSON.stringify(now.background ?? null) !== JSON.stringify(was.start ?? null);
      editing = { start: bg, revision: now.dashboard.revision, round: was.round + 1 };
      const failed = await refresh();
      hostError = (theirs
        ? `Not saved: someone else changed this background meanwhile (it is now: ${backgroundSummary(now.background, 'none of its own')}). Your choice is shown; Save puts it in place of theirs.`
        : 'Not saved: someone else changed this dashboard meanwhile (not this background). Your choice is kept; click Save again.') + (failed ? ` ${failed}` : '');
      onnotice(`The background of "${place.name}" was not saved yet: its dashboard was changed somewhere else meanwhile. The picker is open again with your choice kept; check it, then click Save.${failed ? ` ${failed}` : ''}`);
    } finally {
      saving = false;
    }
  }

  function cancel() {
    editing = null;
    onclose();
  }
</script>

{#if editing}
  {#key editing.round}
    <BackgroundConfigModal
      background={editing.start}
      level={place.kind}
      {runtime}
      placeName={place.name}
      {hostError}
      busy={saving}
      manageLink={false}
      onOpenDashboardSettings={place.kind === 'folder' ? () => (dashboardSettings = true) : undefined}
      onSave={(bg) => void save(bg)}
      onCancel={cancel}
    />
  {/key}
{/if}

{#if dashboardSettings}
  <DashboardEditModal
    dashboardId={place.dashboardId}
    saveTo="server"
    initialSection="settings"
    focusSetting="animatedFolderBackgrounds"
    raised
    onClose={() => (dashboardSettings = false)}
  />
{/if}
