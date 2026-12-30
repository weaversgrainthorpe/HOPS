import { untrack } from 'svelte';
import { writable, get } from 'svelte/store';
import { isAuthenticated } from './auth';
import { config, currentRoute, ensureFullConfig, hasPartialDashboards, layoutDoc } from './config';
import { begin, end, abandon, park, session, setSessionLostHandler, isAddPage, acquireEditLease, dropEditLease, takeOverEditLease } from './editSession';
import { confirm } from './confirmModal';
import { takeOverQuestion } from '#lib/utils/editLeaseText.ts';
import type { EditLeaseError } from '#lib/utils/api.ts';
import { page } from '$app/state';
import { toast } from './toast';
import { forgetTemporaryFolderViews } from './folderView';
import { logWarn, errorReason } from '#lib/utils/errors.ts';
import { editTooNarrow } from './phoneScreen';

// Global edit mode state. Edit mode = an edit session (editSession.ts):
// turning it on begins a session on the route's dashboard; turning it off
// ends the session (asking Save / Discard / Keep editing when dirty).
export const editMode = writable(false);

/**
 * The pencil was pressed and the other dashboards are not all here: `busy` while they load (the
 * pencil is disabled), still set after a failure so the page shows it with Retry. Null otherwise.
 */
export const editEntry = writable<{ dashboardId: string; busy: boolean } | null>(null);

/** The current route's dashboard id (null off a dashboard page). */
export function routeDashboardId(): string | null {
  return get(currentRoute)?.id ?? null;
}

export async function toggleEditMode(): Promise<boolean> {
  if (get(editMode)) return disableEditMode();
  return enableEditMode();
}

/**
 * Enter edit mode on the route's dashboard. The editor works on the whole config (moves and copies
 * reach other dashboards), so it is loaded first; if it can't be, editing does not start and the
 * reason is shown.
 */
export async function enableEditMode(): Promise<boolean> {
  // Only allow enabling if authenticated
  if (!get(isAuthenticated)) {
    logWarn('Edit mode requires authentication');
    editMode.set(false);
    return false;
  }
  if (get(editMode) && get(session)) return true;
  // Editing needs a window at least 720 px wide (Task 109; a phone, 480 px and narrower, is inside that,
  // Task 92): narrower, editing never starts. The top bar says why in the pencil's place.
  if (get(editTooNarrow)) return false;
  const id = routeDashboardId();
  if (!id) {
    toast.error(
      get(config)
        ? "There's no dashboard here to edit."
        : "Your dashboards couldn't be loaded, so editing can't start. This page says what to do."
    );
    return false;
  }
  if (get(editEntry)?.busy) return false;
  const waiting = hasPartialDashboards(get(config));
  if (waiting) editEntry.set({ dashboardId: id, busy: true });
  try {
    await ensureFullConfig();
  } catch (e) {
    if (waiting) editEntry.set({ dashboardId: id, busy: false });
    toast.error(`Couldn't load all your dashboards, so editing can't start: ${errorReason(e)}`);
    return false;
  }
  editEntry.set(null);
  // The load may have taken a moment: signed out or moved on meanwhile, the press no longer applies.
  if (!get(isAuthenticated) || routeDashboardId() !== id) return false;
  if (get(editMode) && get(session)) return true;
  // HOPS's edit lease first: while another browser edits this dashboard, editing here doesn't
  // start, and the server's words say who and since when (never editing against its lease).
  const refused = await acquireEditLease(id);
  if (refused) {
    if (refused.canTakeOver && refused.error) {
      // Another browser is editing it: the words, with Take over editing (asks first).
      const err = refused.error;
      toast.add({
        type: 'error',
        message: refused.message,
        duration: 0,
        action: { label: 'Take over editing', onClick: () => void takeOverAndEdit(id, err) }
      });
    } else {
      toast.error(refused.message, 0);
    }
    return false;
  }
  // The answer may have taken a moment: signed out or moved on meanwhile, the press no longer applies.
  if (!get(isAuthenticated) || routeDashboardId() !== id) {
    dropEditLease(id);
    return false;
  }
  if (get(editMode) && get(session)) return true;
  begin(id); // refuses visibly (toast) when it can't start
  if (get(session)?.dashboardId !== id) {
    dropEditLease(id);
    return false;
  }
  // One state for everyone (owner ruling 2026-11-19): folders opened or minimised in view mode this visit
  // go back to how they start, so edit mode shows the saved layout exactly as a reload would.
  forgetTemporaryFolderViews();
  editMode.set(true);
  return true;
}

/** Take over editing `id` from another browser (asks first), then enter edit mode on it. */
async function takeOverAndEdit(id: string, err: EditLeaseError): Promise<void> {
  if (!(await confirm({
    title: 'Take over editing?',
    message: takeOverQuestion(err),
    confirmText: 'Take over editing',
    cancelText: 'Cancel',
    confirmStyle: 'danger'
  }))) return;
  const why = await takeOverEditLease(id);
  if (why) {
    toast.error(why, 0);
    return;
  }
  // Still on that dashboard: edit it (the lease is held here now, so this only renews it).
  if (routeDashboardId() === id) await enableEditMode();
  else dropEditLease(id);
}

/**
 * Leave edit mode. With unsaved changes the user picks Save / Discard / Keep
 * editing; returns false (edit mode stays on) for Keep editing or a failed save.
 */
export async function disableEditMode(opts: { message?: string } = {}): Promise<boolean> {
  const ok = await end(opts);
  if (ok) editMode.set(false);
  return ok;
}

/**
 * Keep the session on the route's dashboard while in edit mode: after a
 * navigation (already confirmed by the beforeNavigate guard when there were
 * changes), end the old dashboard's session and begin one on the new
 * dashboard. Off a dashboard page there is no session until the user is back
 * on one. If a session can't begin (visible error), edit mode turns off.
 */
export function followRoute(): void {
  if (!get(editMode)) return;
  const id = routeDashboardId();
  const s = get(session);
  if (s && s.dashboardId === id) return;
  // On "Add to HOPS" the session waits: the tile may go into this draft, then you come back.
  if (!id && isAddPage(untrack(() => page.url))) return;
  // The dashboard was deleted somewhere else (it is gone from the layout, so the route no longer
  // resolves): the draft is kept and the banner says so, with what to do (sessionGone).
  const doc = get(layoutDoc);
  if (s && !id && doc && Array.isArray(doc.dashboards) && !doc.dashboards.some((d) => d?.id === s.dashboardId)) return;
  if (s && abandon()) toast.warning('Left the dashboard \u2014 your unsaved changes were discarded.');
  if (!id) return;
  begin(id);
  if (get(session)?.dashboardId !== id) editMode.set(false);
}

// Edit mode switched off from outside (sign-out, the idle timeout) ends
// the session too. Dropping unsaved changes this way is said out loud.
editMode.subscribe((on) => {
  if (on) return;
  if (abandon()) toast.warning('Edit mode ended — your unsaved changes were discarded.');
});

// A session that ended unexpectedly (e.g. a failed conflict reload) turns
// edit mode off: edit mode never stays on without a session.
setSessionLostHandler(() => editMode.set(false));

// Automatically disable edit mode when the user is signed out. A dirty draft
// is parked (kept in memory, shown by ParkedDraftBanner) rather than dropped;
// signing back in and entering edit mode on that dashboard restores it.
isAuthenticated.subscribe(authenticated => {
  if (!authenticated) {
    park();
    editMode.set(false);
  }
});
