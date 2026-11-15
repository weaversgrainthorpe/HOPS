// The row actions every Settings › Dashboards report offers on a tile (Dead links, Check all links
// now, Duplicates, Blocked status checks), in one order: Locate, Edit…, Open address, Delete. The
// component is ReportRowActions.svelte; the saves are here.
//
// A report edits a stored dashboard from outside its edit session, so every change goes through
// saveReportChanges: THE revision-checked save the Duplicates merge uses. It is refused before
// anything is sent while that dashboard has an edit session or unsaved draft in this browser
// (beingEditedMessage); another browser's edit lease is refused by HOPS (409), and fetchAPI then shows
// the server's words with Take over editing (editLease.ts), as every other write from outside an
// edit session. A dashboard changed elsewhere is a conflict: nothing more is saved and the
// dashboards are reloaded. Every refusal comes back as words for the row (never silent).
import { get } from 'svelte/store';
import {
  config, applySavedLayout, showSaveWarning, loadConfig, findLayoutDashboard, layoutFormProblem,
  hasPartialDashboards, ensureFullConfig
} from '$lib/stores/config';
import { dashboardsBeingEdited, beingEditedMessage } from '$lib/stores/editSession';
import { saveDashboardV3, ConflictError, EditLeaseError } from '$lib/utils/api';
import { confirm } from '$lib/stores/confirmModal';
import { removeTiles } from '$lib/utils/duplicates';
import { findIn, withNodeEdit, type TileSize } from './editorActions';
import { contextForNode } from './statusChecks';
import { safeOpenUrl, isValidUrl } from '$lib/utils/url';
import { isSshUrl, openSshInPlace } from '$lib/utils/ssh';
import type { LayoutDashboard, LayoutNode, TileNode } from '$lib/types/layout';

/** A tile a report row is about: where it lives, enough to Locate, Edit and Delete it. */
export interface ReportTile {
  id: string;
  name: string;
  dashboardId: string;
  dashboardPath: string;
  dashboardName: string;
  tabId: string;
  folderIds: string[];
}

/** One dashboard's change: `change` gets the dashboard as stored now and returns it changed (or throws, with the reason). */
export interface DashboardChange {
  dashboardId: string;
  dashboardName: string;
  change: (d: LayoutDashboard) => LayoutDashboard;
  /** The revision the change was decided on (a confirmation or dialog opened at it): a dashboard changed since is a conflict. */
  baseRevision?: number;
}

/** The words a refusal is said in (the merge's: 'Not merged', 'merge', 'nothing more was deleted', 'Merge failed'). */
export interface ChangeWords {
  /** Leads a refusal: "Not deleted". */
  refused: string;
  /** Ends the being-edited refusal: "…Save or discard that first, then <then>." */
  then: string;
  /** What a conflict left undone: "nothing more was deleted". */
  conflictUndone: string;
  /** Leads any other failure: "Not deleted". */
  failed: string;
}

/** `saved`: the names of the dashboards saved; `savedIds`: their ids. */
export type ChangeOutcome =
  | { ok: true; saved: string[]; savedIds: string[] }
  | { ok: false; message: string; saved: string[]; savedIds: string[]; leaseRefused?: boolean };

/**
 * Save `changes` (one revision-checked save per dashboard, in order), as the Duplicates merge does.
 * Never throws: a refusal or failure is returned in words, naming any dashboard already saved.
 */
export async function saveReportChanges(changes: DashboardChange[], words: ChangeWords): Promise<ChangeOutcome> {
  // Refused before anything is saved if any affected dashboard is open for editing here.
  const editing = dashboardsBeingEdited();
  const blocked = changes.find((c) => editing.has(c.dashboardId));
  if (blocked) return { ok: false, message: beingEditedMessage(words.refused, blocked.dashboardName, words.then), saved: [], savedIds: [] };
  const saved: string[] = [];
  const savedIds: string[] = [];
  try {
    // A report never saves from a dashboard held only as an index entry (it would lose its tabs).
    if (hasPartialDashboards(get(config))) await ensureFullConfig();
    // Never save from the signed-out view, or into a document of another layout form.
    const formProblem = layoutFormProblem(get(config));
    if (formProblem) return { ok: false, message: formProblem, saved, savedIds };
    for (const c of changes) {
      const d = findLayoutDashboard(c.dashboardId, get(config));
      if (!d) throw new Error(`Dashboard "${c.dashboardName}" no longer exists. Reload and try again.`);
      const next = c.change(d);
      const resp = await saveDashboardV3(d.id, next, c.baseRevision ?? d.revision);
      applySavedLayout(resp);
      if (resp.warning) showSaveWarning(resp.warning);
      saved.push(d.name || '(no name)');
      savedIds.push(d.id);
    }
    return { ok: true, saved, savedIds };
  } catch (e) {
    const partial = saved.length ? ` Already saved before this failed: ${saved.join(', ')}.` : '';
    if (e instanceof ConflictError) {
      void loadConfig({ background: true });
      return {
        ok: false,
        saved,
        savedIds,
        message: `${words.refused}: a dashboard was changed somewhere else, so ${words.conflictUndone}. The list below has been reloaded; check it and try again.${partial}`
      };
    }
    // Being edited in another browser: the server's words (and, from fetchAPI, Take over editing).
    const why = (e instanceof Error && e.message ? e.message : 'request failed').replace(/\.$/, '');
    return { ok: false, saved, savedIds, message: `${words.failed}: ${why}.${partial}`, leaseRefused: e instanceof EditLeaseError };
  }
}

const named = (s: string | undefined) => s || '(no name)';

/** The tile `id` in its stored dashboard now (undefined: gone). */
export function storedTile(t: Pick<ReportTile, 'id' | 'dashboardId'>): { dashboard: LayoutDashboard; tile: TileNode } | undefined {
  const d = findLayoutDashboard(t.dashboardId, get(config));
  const n = d ? findIn(d, t.id) : undefined;
  return d && n?.kind === 'tile' ? { dashboard: d, tile: n } : undefined;
}

/** Where tile `id` is now: "Home › Main › Media" (dashboard › tab › folders), or '' when it's gone. */
export function placeOf(d: LayoutDashboard, id: string): string {
  const ctx = contextForNode(d, id);
  if (!ctx) return '';
  return [ctx.dashboardName, ctx.tab?.name, ...ctx.folders.map((f) => f.name)].map(named).join(' › ');
}

/** The tile is gone from its dashboard: why nothing can be done to it. */
export function goneText(t: Pick<ReportTile, 'name' | 'dashboardName'>): string {
  return `"${named(t.name)}" isn't on "${named(t.dashboardName)}" any more (deleted or moved to another dashboard), so there is nothing to change. The list below has been brought up to date.`;
}

const DELETE_WORDS = (n: number): ChangeWords => ({
  refused: 'Not deleted',
  then: n === 1 ? 'delete it' : 'delete them',
  conflictUndone: 'nothing more was deleted',
  failed: 'Not deleted'
});

const tiles = (n: number) => `${n} tile${n === 1 ? '' : 's'}`;
const NAMES_SHOWN = 5;

export type DeleteOutcome =
  | { ok: true; deleted: string[]; message: string }
  | { ok: false; cancelled?: boolean; deleted: string[]; message: string };

/**
 * Delete report tiles, after one confirmation naming each and its dashboard › tab › (folder) path.
 * Saved straight away (saveReportChanges), one save per dashboard. Tiles already gone are said, never
 * silently skipped. `cancelled`: the confirmation was declined (nothing to say).
 */
export async function deleteReportTiles(targets: ReportTile[]): Promise<DeleteOutcome> {
  const found: { t: ReportTile; d: LayoutDashboard; where: string }[] = [];
  const gone: ReportTile[] = [];
  for (const t of targets) {
    const s = storedTile(t);
    if (s) found.push({ t, d: s.dashboard, where: placeOf(s.dashboard, t.id) });
    else gone.push(t);
  }
  if (found.length === 0) {
    return { ok: false, deleted: [], message: gone.length === 1 ? goneText(gone[0]) : `None of these ${tiles(gone.length)} is where the list says any more (deleted or moved to another dashboard), so nothing was deleted.` };
  }
  const n = found.length;
  const lines = found.slice(0, NAMES_SHOWN).map((x) => `"${named(x.t.name)}" on ${x.where}`);
  const more = n - lines.length;
  const goneNote = gone.length ? ` ${tiles(gone.length)} ${gone.length === 1 ? "isn't" : "aren't"} there any more and ${gone.length === 1 ? 'is' : 'are'} left out.` : '';
  const ok = await confirm({
    title: n === 1 ? 'Delete this tile?' : `Delete these ${tiles(n)}?`,
    message:
      `${lines.join(', ')}${more > 0 ? ` and ${more} more` : ''}.${goneNote} ` +
      `Saved straight away as an edit of ${new Set(found.map((x) => x.d.id)).size === 1 ? 'that dashboard' : 'each dashboard'}, so the dashboard's backup taken just before the save holds the deleted ${n === 1 ? 'tile' : 'tiles'} and you can restore ${n === 1 ? 'it' : 'them'} from there.`,
    confirmText: n === 1 ? 'Delete' : `Delete ${tiles(n)}`,
    cancelText: 'Cancel',
    confirmStyle: 'danger'
  });
  if (!ok) return { ok: false, cancelled: true, deleted: [], message: '' };

  const byDash = new Map<string, { name: string; revision: number; ids: Set<string> }>();
  for (const x of found) {
    const e = byDash.get(x.d.id) ?? { name: x.d.name || x.t.dashboardName, revision: x.d.revision, ids: new Set<string>() };
    e.ids.add(x.t.id);
    byDash.set(x.d.id, e);
  }
  const changes: DashboardChange[] = [...byDash].map(([dashboardId, e]) => ({
    dashboardId,
    dashboardName: e.name,
    baseRevision: e.revision,
    change: (d) => removeTiles(d, e.ids)
  }));
  const r = await saveReportChanges(changes, DELETE_WORDS(n));
  const deleted = found.filter((x) => r.savedIds.includes(x.d.id)).map((x) => x.t.id);
  if (!r.ok) return { ok: false, deleted, message: r.message };
  const what = n === 1 ? `"${named(found[0].t.name)}" from ${found[0].where}` : tiles(n);
  return { ok: true, deleted: found.map((x) => x.t.id), message: `Deleted ${what}.${goneNote}` };
}

export type EditOutcome = { ok: true; before: TileNode; after: TileNode } | { ok: false; message: string };

/**
 * Save the tile dialog's fields for report tile `t`, straight to its dashboard (saveReportChanges),
 * at the revision the dialog opened at: a dashboard changed since is a conflict, never overwritten.
 */
export async function saveReportTileEdit(
  t: ReportTile, before: TileNode, revision: number, edited: Partial<LayoutNode>, opts: { size?: TileSize }
): Promise<EditOutcome> {
  const r = await saveReportChanges(
    [{ dashboardId: t.dashboardId, dashboardName: t.dashboardName, baseRevision: revision, change: (d) => withNodeEdit(d, t.id, edited, opts) }],
    { refused: 'Not saved', then: 'edit it here', conflictUndone: 'your changes to this tile were not saved', failed: 'Not saved' }
  );
  if (!r.ok) return { ok: false, message: r.message };
  const after = storedTile(t)?.tile;
  if (!after) return { ok: false, message: `Saved, but "${named(t.name)}" can't be found in the saved dashboard. Reload the page to see it as it is now.` };
  return { ok: true, before, after };
}

/** Open a report row's address (ssh:// in this computer's SSH app): false, with the reason, when HOPS can't. */
export function openReportAddress(url: string): string | null {
  if (isSshUrl(url) && isValidUrl(url)) {
    openSshInPlace(url);
    return null;
  }
  return safeOpenUrl(url, '_blank') ? null : `Couldn't open "${url}": it isn't an address HOPS can open.`;
}
