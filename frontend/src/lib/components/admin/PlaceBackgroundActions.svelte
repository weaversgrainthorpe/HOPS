<script lang="ts">
  // A dashboard's, tab's or folder's row under a picture on Settings › Backgrounds: Locate, and Edit…,
  // which opens that place's background picker (the dialog the tab and folder editors use, the same
  // Background section as the dashboard's) and saves straight to its dashboard through the reports'
  // revision-checked save (reportActions.saveReportBackgroundEdit), never through edit mode. The same
  // for all three kinds. Every refusal is said: a conflict on the row and in the reopened dialog (your
  // choice kept), a deleted tab or folder on the row, someone editing that dashboard with the reports'
  // Take over editing message (from fetchAPI). After a save, `onchanged` reads where pictures are used
  // again, so the row moves to its new picture (or goes); a failed re-read is said on the row too.
  import { get } from 'svelte/store';
  import BackgroundConfigModal from './BackgroundConfigModal.svelte';
  import { toast } from '$lib/stores/toast';
  import { config, ensureFullConfig, hasPartialDashboards, animatedFolderBackgroundsFor } from '$lib/stores/config';
  import { reducedMotion } from '$lib/stores/backgroundAnimation';
  import { backgroundSummary } from '$lib/components/background/backgroundSummary';
  import { storedBackground, saveReportBackgroundEdit, placeGoneText, type BackgroundPlaceRef } from '$lib/editor/reportActions';
  import type { Background } from '$lib/types';

  type Change = { kind: 'edited' | 'gone' | 'conflict'; id: string };

  interface Props {
    place: BackgroundPlaceRef;
    /** Locate (a tab or folder: show it; a dashboard: open it). */
    onlocate: () => void;
    /** A save, a conflict or a place found gone: the page reads where pictures are used again (throws if it can't). */
    onchanged?: (c: Change) => void | Promise<void>;
  }

  let { place, onlocate, onchanged }: Props = $props();

  /** What the last action had to say, on the row. */
  let note = $state('');
  /** The open picker: what it starts with, the revision it was read at, and `round` (a new round redraws it). */
  let editing = $state<{ start: Background | undefined; revision: number; round: number } | null>(null);
  let saving = $state(false);
  let hostError = $state('');

  const runtime = $derived({
    reducedMotion: $reducedMotion,
    ...(place.kind === 'folder' ? { folderAnimationsOn: get(animatedFolderBackgroundsFor(place.dashboardId)) } : {})
  });

  function say(msg: string) {
    note = msg;
    toast.error(msg);
  }

  /** Bring the list up to date; '' when it is, else what to say instead. */
  async function refresh(c: Change): Promise<string> {
    try {
      await onchanged?.(c);
      return '';
    } catch (e) {
      const msg = `The list couldn't be brought up to date: ${e instanceof Error ? e.message : String(e)}. Reload the page (press F5) before trying again.`;
      toast.error(msg);
      return msg;
    }
  }

  async function gone() {
    editing = null;
    const why = placeGoneText(place);
    const failed = await refresh({ kind: 'gone', id: place.id });
    note = failed || why;
    if (!failed) toast.error(why);
  }

  async function edit() {
    note = '';
    hostError = '';
    try {
      if (hasPartialDashboards(get(config))) await ensureFullConfig();
    } catch (e) {
      say(`Couldn't read the dashboards: ${e instanceof Error && e.message ? e.message : 'the request failed'}. Reload the page and try again.`);
      return;
    }
    if (!get(config)) {
      say("The dashboards aren't loaded in this page, so this background can't be changed here. Reload the page (press F5) and try again.");
      return;
    }
    const s = storedBackground(place);
    if (!s) return void (await gone());
    editing = { start: s.background, revision: s.dashboard.revision, round: (editing?.round ?? 0) + 1 };
  }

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
        const failed = await refresh({ kind: 'edited', id: place.id });
        if (failed) note = failed;
        return;
      }
      if (r.gone) return void (await gone());
      if (!r.conflict) {
        // Refused (being edited here, or another browser's edit lease: fetchAPI's toast has Take over editing).
        hostError = r.message;
        return;
      }
      // Changed elsewhere (the dashboards are reloaded by now): say so on the row, bring the list up to
      // date, and reopen the picker at the new revision with the choice kept.
      const failed = await refresh({ kind: 'conflict', id: place.id });
      const now = storedBackground(place);
      if (failed || r.reloadError || !now) {
        editing = null;
        if (!now && !failed && !r.reloadError) return void (await gone());
        note = failed || r.message;
        return;
      }
      const theirs = JSON.stringify(now.background ?? null) !== JSON.stringify(was.start ?? null);
      say('Not saved yet: this dashboard was changed somewhere else meanwhile. Your choice is kept in the dialog; check it, then click Save again.');
      editing = { start: bg, revision: now.dashboard.revision, round: was.round + 1 };
      hostError = theirs
        ? `Not saved: someone else changed this background meanwhile (it is now: ${backgroundSummary(now.background, 'none of its own')}). Your choice is shown; Save puts it in place of theirs.`
        : 'Not saved: someone else changed this dashboard meanwhile (not this background). Your choice is kept; click Save again.';
    } finally {
      saving = false;
    }
  }
</script>

<div class="row-actions" data-place-actions>
  <div class="btns">
    <button type="button" class="btn-secondary" aria-label={`Locate ${place.name}`} onclick={() => { note = ''; onlocate(); }}>Locate</button>
    <button type="button" class="btn-secondary" aria-label={`Edit ${place.name}`} data-place-edit onclick={() => void edit()}>Edit…</button>
  </div>
  {#if note}<p class="error" role="alert" data-row-note>{note}</p>{/if}
</div>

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
      onSave={(bg) => void save(bg)}
      onCancel={() => {
        editing = null;
        hostError = '';
      }}
    />
  {/key}
{/if}

<style>
  .row-actions {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    align-items: flex-end;
    min-width: 0;
  }
  .btns {
    display: flex;
    gap: 0.5rem;
    align-items: flex-start;
    flex-wrap: wrap;
    justify-content: flex-end;
  }
  .error {
    margin: 0;
    color: var(--color-error-text);
    font-size: 0.85rem;
    max-width: 32rem;
    overflow-wrap: anywhere;
  }
</style>
