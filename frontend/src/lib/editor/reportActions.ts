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
import { drawnIcon, entryLists } from '#lib/icons/iconPointer.ts';
import { get } from 'svelte/store';
import {
  config, configError, applySavedLayout, showSaveWarning, loadConfig, findLayoutDashboard, layoutFormProblem,
  hasPartialDashboards, ensureFullConfig
} from '#lib/stores/config.ts';
import { dashboardsBeingEdited, beingEditedMessage } from '#lib/stores/editSession.ts';
import { saveDashboard, ConflictError, EditLeaseError } from '#lib/utils/api.ts';
import { confirm } from '#lib/stores/confirmModal.ts';
import { removeTiles } from '#lib/utils/duplicates.ts';
import { backupTime, hopsNow } from '#lib/utils/dateTime.ts';
import { named } from '#lib/utils/untitled.ts';
import { countWords, formatCount } from '#lib/utils/formatCount.ts';
import { LOCKED, findIn, withNodeEdit, backgroundOf, withOwnerBackground, type TileSize, type BackgroundOwner } from './editorActions';
import { contextForNode } from './statusChecks';
import { locate } from './treeOps';
import { safeOpenUrl, isValidUrl } from '#lib/utils/url.ts';
import { isSshUrl, openSshInPlace } from '#lib/utils/ssh.ts';
import type { TreeDashboard, TreeConfig, TreeItem, TileItem } from '#lib/types/layout.ts';
import type { Background } from '#lib/types/index.ts';
import { errorReason, errorReasonInline, errorReasonShort, writeFailed } from '#lib/utils/errors.ts';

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
  change: (d: TreeDashboard) => TreeDashboard;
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
  /**
   * What is true after a conflict (the dashboards are always reloaded first). Default: the list below
   * was brought up to date, which the caller makes true (Duplicates and Blocked status checks follow
   * the dashboards; Dead links and Check all links refresh their rows on RowChange 'conflict').
   */
  conflictTail?: string;
}

/**
 * `saved`: the names of the dashboards saved; `savedIds`: their ids. `wayBack`: how to get what was saved back, for
 * the end of the caller's message ('' when nothing was saved).
 */
export type ChangeOutcome =
  | { ok: true; saved: string[]; savedIds: string[]; wayBack: string }
  | {
      ok: false; message: string; saved: string[]; savedIds: string[]; wayBack: string;
      /** Another browser's edit lease: fetchAPI already shows its words with Take over editing. */
      leaseRefused?: boolean;
      /** A dashboard was changed elsewhere; the dashboards were reloaded (`reloadError`: that failed too). */
      conflict?: boolean;
      reloadError?: string;
    };

/** The conflict tail every report makes true by refreshing its rows (see ChangeWords.conflictTail). */
export const REFRESHED_TAIL = 'The list below has been brought up to date; check it and try again.';

/**
 * Save `changes` (one revision-checked save per dashboard, in order), as the Duplicates merge does.
 * Never throws: a refusal or failure is returned in words, naming any dashboard already saved. A
 * conflict reloads the dashboards before it returns, so what the words say has happened.
 */
export async function saveReportChanges(changes: DashboardChange[], words: ChangeWords): Promise<ChangeOutcome> {
  // Refused before anything is saved if any affected dashboard is open for editing here.
  const editing = dashboardsBeingEdited();
  const blocked = changes.find((c) => editing.has(c.dashboardId));
  if (blocked) return { ok: false, message: beingEditedMessage(blocked.dashboardId, blocked.dashboardName, words.refused, words.then), saved: [], savedIds: [], wayBack: '' };
  const saved: string[] = [];
  const savedIds: string[] = [];
  let wayBack = '';
  try {
    // A report never saves from a dashboard held only as an index entry (it would lose its tabs).
    if (hasPartialDashboards(get(config))) await ensureFullConfig();
    // Never save from the signed-out view, or into a document of another layout form.
    const formProblem = layoutFormProblem(get(config));
    if (formProblem) return { ok: false, message: formProblem, saved, savedIds, wayBack };
    for (const c of changes) {
      const d = findLayoutDashboard(c.dashboardId, get(config));
      if (!d) throw new Error(`Dashboard "${c.dashboardName}" no longer exists. Reload and try again.`);
      const next = c.change(d);
      const at = hopsNow();
      const resp = await saveDashboard(d.id, next, c.baseRevision ?? d.revision);
      // The first save's backup is the one that holds every dashboard as it was; a later one already has that change.
      if (saved.length === 0) wayBack = wayBackFrom(at, resp.warning);
      applySavedLayout(resp);
      if (resp.warning) showSaveWarning(resp.warning);
      saved.push(named(d.name));
      savedIds.push(d.id);
    }
    return { ok: true, saved, savedIds, wayBack };
  } catch (e) {
    const partial = saved.length ? ` Already saved before this failed: ${saved.map((n) => `"${n}"`).join(', ')}.` : '';
    if (e instanceof ConflictError) {
      let reloadError: string | undefined;
      try {
        await loadConfig({ background: true });
        reloadError = get(configError) ?? undefined;
      } catch (x) {
        reloadError = errorReason(x);
      }
      const then = reloadError
        ? `Reloading the dashboards failed too (${errorReasonShort(reloadError)}): reload the page to see them as they are now.`
        : (words.conflictTail ?? REFRESHED_TAIL);
      return {
        ok: false, saved, savedIds, wayBack, conflict: true, reloadError,
        message: `${words.refused}: a dashboard was changed somewhere else, so ${words.conflictUndone}. ${then}${partial}`
      };
    }
    // Being edited in another browser: the server's words (and, from fetchAPI, Take over editing).
    const why = errorReasonInline(e);
    return { ok: false, saved, savedIds, wayBack, message: writeFailed(words.failed, `${why}.${partial}`), leaseRefused: e instanceof EditLeaseError };
  }
}


/**
 * THE path line of a report row (ReportRow): the names from the dashboard down to the tile's folder,
 * "Home › Main › Media", a missing name said as "Untitled" (named). Every report and Settings › Icons'
 * place rows use it, so one tile's path reads the same everywhere.
 */
export function reportPath(parts: readonly (string | undefined)[]): string {
  return parts.map(named).join(' › ');
}

/**
 * Tile `id`'s icon in dashboard `dashboardId` of `doc`, drawn (iconPointer.drawnIcon): a set icon's name (`icon`) or
 * a picture's address (`iconUrl`), the row's picture; {} when it has none (or No icon) or is gone.
 */
export function tileIconIn(
  doc: TreeConfig | null, dashboardId: string, id: string
): { icon?: string; iconUrl?: string } {
  const d = findLayoutDashboard(dashboardId, doc);
  const n = d ? findIn(d, id) : undefined;
  if (!n || n.kind === 'folder') return {};
  const drawn = drawnIcon(n.icon, entryLists(d?.icons, doc));
  return drawn.address ? { iconUrl: drawn.address } : drawn.name ? { icon: drawn.name } : {};
}

/** The tile `id` in its stored dashboard now (undefined: gone from it). */
export function storedTile(t: Pick<ReportTile, 'id' | 'dashboardId'>): { dashboard: TreeDashboard; tile: TileItem } | undefined {
  const d = findLayoutDashboard(t.dashboardId, get(config));
  const n = d ? findIn(d, t.id) : undefined;
  return d && n && n.kind !== 'folder' ? { dashboard: d, tile: n } : undefined;
}

/** Where a tile is now, on any dashboard. */
export interface TilePlace {
  dashboard: TreeDashboard;
  tile: TileItem;
  tabId: string;
  folderIds: string[];
  /** Dashboard, tab, then each folder name. */
  path: string[];
}

/** Tile `id` wherever it is now (undefined: deleted). */
export function whereIsTile(id: string): TilePlace | undefined {
  for (const d of get(config)?.dashboards ?? []) {
    if (!Array.isArray(d?.tabs)) continue;
    const n = findIn(d, id);
    if (!n || n.kind === 'folder') continue;
    const loc = locate(d, id);
    const ctx = contextForNode(d, id);
    if (!loc || !ctx) continue;
    return {
      dashboard: d, tile: n, tabId: loc.tabId, folderIds: loc.folderChain,
      path: [ctx.dashboardName, ctx.tab?.name ?? '', ...ctx.folders.map((f) => f.name)].map(named)
    };
  }
  return undefined;
}

/** Where tile `id` is now: "Home › Main › Media" (dashboard › tab › folders), or '' when it's gone. */
export function placeOf(d: TreeDashboard, id: string): string {
  const ctx = contextForNode(d, id);
  if (!ctx) return '';
  return [ctx.dashboardName, ctx.tab?.name, ...ctx.folders.map((f) => f.name)].map(named).join(' › ');
}

/** What became of a tile that isn't on its row's dashboard: `deleted` or `moved to "Other › Main"`. */
export function fateOf(t: Pick<ReportTile, 'id'>): string {
  const p = whereIsTile(t.id);
  return p ? `moved to "${p.path.join(' › ')}"` : 'deleted';
}

/** The tile is gone from its row's dashboard: why nothing was done to it (the report then refreshes its rows). */
export function goneText(t: Pick<ReportTile, 'id' | 'name'>): string {
  return `"${named(t.name)}" was ${fateOf(t)} since this list was made, so nothing was changed. The list below has been brought up to date.`;
}

// ---- the safety net: there is no Undo here, only the backup HOPS takes before every save.

/**
 * How to get a change back (there is no Undo): short, with where to click. Which backups are kept is
 * one link away (SAFETY_NET_LINK), not quoted here (owner, 2026-11-16: the dialogs were too wordy).
 */
export function safetyNetText(): string {
  return "There's no Undo. HOPS backs up all dashboards just before saving, so you can get it back from Settings (the gear) › Backups: restore the backup taken just before this change.";
}

/** The small link under the safety net: where the kept-backups rule is set. */
export const SAFETY_NET_LINK = { href: '/settings/global#backups', text: 'Which backups HOPS keeps' };

/**
 * What HOPS's warning says when the backup before a change wasn't made (backend/internal/api/backups_tables.go: both of
 * its sentences; reportWayBack.test.ts checks they still do). The answer has no other sign of it.
 */
export const NO_BACKUP_WORDS = 'make the backup it takes before each change';

/**
 * After a change saved at `at` (HOPS's clock, just before the save) and answered with `warning`: how to get it back, with
 * the time to look for on Settings › Backups; or, when no backup was made, that there is none. "Or just after": HOPS's
 * clock is known here to about a second (at worst a little behind), and the backup is made once the save reaches HOPS.
 */
function wayBackFrom(at: number, warning: string | undefined): string {
  return warning?.includes(NO_BACKUP_WORDS)
    ? "HOPS couldn't make a backup just before this change, so there is none to get it back from. An older backup on Settings (the gear) › Backups would also undo everything changed since it was made."
    : `To get it back: Settings (the gear) › Backups, Restore the earliest backup from ${backupTime(at)} or just after (it puts back every dashboard as it was then).`;
}

const DELETE_WORDS = (n: number, conflictTail?: string): ChangeWords => ({
  refused: 'Not deleted',
  then: n === 1 ? 'delete it' : 'delete them',
  conflictUndone: 'nothing more was deleted',
  failed: 'Not deleted',
  conflictTail
});

const tiles = (n: number) => countWords(n, 'tile');
const NAMES_SHOWN = 5;

export type DeleteOutcome =
  | { ok: true; deleted: string[]; goneIds: string[]; message: string }
  | {
      ok: false; cancelled?: boolean; deleted: string[]; goneIds: string[]; message: string;
      leaseRefused?: boolean; conflict?: boolean;
    };

/**
 * Delete report tiles, after one confirmation naming each and its dashboard › tab › (folder) path,
 * and how to get them back. Saved straight away (saveReportChanges), one save per dashboard. Tiles
 * no longer where the list says are named, with what became of them (`goneIds`), never silently
 * skipped. `cancelled`: the confirmation was declined (nothing to say). `hidden`: how many of the
 * targets the list's filters hide (Check all links' ticked rows): the question says so. `sending`:
 * called once the question is answered and the save starts (a caller's Deleting… shows from then).
 */
export async function deleteReportTiles(targets: ReportTile[], opts: { hidden?: number; sending?: () => void } = {}): Promise<DeleteOutcome> {
  const found: { t: ReportTile; d: TreeDashboard; where: string }[] = [];
  const gone: ReportTile[] = [];
  for (const t of targets) {
    const s = storedTile(t);
    if (s) found.push({ t, d: s.dashboard, where: `"${placeOf(s.dashboard, t.id)}"` });
    else gone.push(t);
  }
  const goneIds = gone.map((t) => t.id);
  const goneNames = gone.map((t) => `"${named(t.name)}" (${fateOf(t)})`).join(', ');
  if (found.length === 0) {
    return {
      ok: false, deleted: [], goneIds,
      message: gone.length === 1
        ? goneText(gone[0])
        : `Nothing was deleted: none of these ${tiles(gone.length)} is where the list says any more: ${goneNames}. The list below has been brought up to date.`
    };
  }
  const n = found.length;
  const lines = found.slice(0, NAMES_SHOWN).map((x) => `"${named(x.t.name)}" — ${x.where}`);
  const more = n - lines.length;
  if (more > 0) lines.push(`and ${formatCount(more)} more`);
  const goneNote = gone.length ? ` Left out, as ${gone.length === 1 ? "it isn't" : "they aren't"} where the list says any more: ${goneNames}.` : '';
  // Ticked rows the filters hide are deleted too: said, so none goes unseen inside "and N more".
  const hidden = Math.min(opts.hidden ?? 0, n);
  // Worded as Settings › Dashboards' question (deleteDashboards.ts), with "filters" for "search".
  const hiddenNote = !hidden
    ? ''
    : n === 1
      ? "It isn't shown by your filters."
      : hidden === n
        ? `${n === 2 ? 'Neither is' : 'None of them is'} shown by your filters.`
        : `Including ${formatCount(hidden)} not shown by your filters.`;
  const ok = await confirm({
    title: n === 1 ? `Delete "${named(found[0].t.name)}"?` : `Delete these ${tiles(n)}?`,
    message: n === 1 ? found[0].where : '',
    list: n === 1 ? undefined : lines,
    notes: [...(hiddenNote ? [hiddenNote] : []), ...(goneNote ? [goneNote.trim()] : []), safetyNetText()],
    link: SAFETY_NET_LINK,
    confirmText: n === 1 ? 'Delete' : `Delete ${tiles(n)}`,
    cancelText: 'Cancel',
    confirmStyle: 'danger'
  });
  if (!ok) return { ok: false, cancelled: true, deleted: [], goneIds, message: '' };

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
  opts.sending?.();
  const r = await saveReportChanges(changes, DELETE_WORDS(n));
  const deleted = found.filter((x) => r.savedIds.includes(x.d.id)).map((x) => x.t.id);
  if (!r.ok) {
    const hint = r.wayBack ? ` ${r.wayBack}` : '';
    return { ok: false, deleted, goneIds, message: `${r.message}${goneNote}${hint}`, leaseRefused: r.leaseRefused, conflict: r.conflict };
  }
  const what = n === 1 ? `"${named(found[0].t.name)}" from ${found[0].where}` : tiles(n);
  return { ok: true, deleted: found.map((x) => x.t.id), goneIds, message: `Deleted ${what}.${goneNote} ${r.wayBack}` };
}

export type EditOutcome =
  | { ok: true; before: TileItem; after: TileItem; message: string }
  | { ok: false; message: string; leaseRefused?: boolean; conflict?: boolean; reloadError?: string };

/**
 * Save the tile dialog's fields for report tile `t`, straight to its dashboard (saveReportChanges),
 * at the revision the dialog opened at: a dashboard changed since is a conflict, never overwritten
 * (the caller re-bases the dialog on the tile as it is now, or closes it: rebaseEdit).
 */
export async function saveReportTileEdit(
  t: ReportTile, before: TileItem, revision: number, edited: Partial<TreeItem>, opts: { size?: TileSize }
): Promise<EditOutcome> {
  const r = await saveReportChanges(
    [{ dashboardId: t.dashboardId, dashboardName: t.dashboardName, baseRevision: revision, change: (d) => withNodeEdit(d, t.id, edited, opts) }],
    { refused: 'Not saved', then: 'edit it here', conflictUndone: 'your changes to this tile were not saved', failed: 'Not saved' }
  );
  if (!r.ok) return { ok: false, message: r.message, leaseRefused: r.leaseRefused, conflict: r.conflict, reloadError: r.reloadError };
  const after = storedTile(t)?.tile;
  if (!after) return { ok: false, message: `Saved, but "${named(t.name)}" can't be found in the saved dashboard. Reload the page to see it as it is now.` };
  return { ok: true, before, after, message: `Saved "${named(after.name)}". ${r.wayBack}` };
}

// ---- a dashboard's, tab's or folder's background, from Settings › Backgrounds (Task 48)

/** A place whose background a Settings › Backgrounds row can change: enough to find it and name it. */
export interface BackgroundPlaceRef {
  kind: 'dashboard' | 'tab' | 'folder';
  /** The dashboard's, tab's or folder's id. */
  id: string;
  /** How the row names it: "Home", "Home › Media", "Home › Media › Services". */
  name: string;
  dashboardId: string;
  dashboardName: string;
}

const ownerOf = (p: BackgroundPlaceRef): BackgroundOwner => (p.kind === 'dashboard' ? { kind: 'dashboard' } : { kind: p.kind, id: p.id });

/**
 * The place's background in its stored dashboard now: `dashboard` (with the revision to save at) and
 * `background` (undefined: none of its own). Undefined: the dashboard, tab or folder is gone.
 */
export function storedBackground(p: BackgroundPlaceRef): { dashboard: TreeDashboard; background: Background | undefined } | undefined {
  const d = findLayoutDashboard(p.dashboardId, get(config));
  if (!d) return undefined;
  const b = backgroundOf(d, ownerOf(p));
  return b.found ? { dashboard: d, background: b.background } : undefined;
}

/** The place is gone (deleted, or moved off its dashboard) since the list was made: nothing was changed. */
export function placeGoneText(p: BackgroundPlaceRef): string {
  const what = p.kind === 'dashboard' ? 'dashboard' : p.kind === 'tab' ? 'tab' : 'folder';
  const where = p.kind === 'dashboard' ? 'deleted' : `deleted, or moved off "${named(p.dashboardName)}"`;
  return `The ${what} "${named(p.name)}" was ${where} since this list was made, so nothing was changed. The list below has been brought up to date.`;
}

export type BackgroundEditOutcome =
  | { ok: true; message: string }
  | { ok: false; message: string; gone?: boolean; leaseRefused?: boolean; conflict?: boolean; reloadError?: string };

/**
 * Save a place's background straight to its dashboard: the same revision-checked save as a report
 * tile's Edit… (saveReportChanges), at the revision the dialog opened at. Refused while that dashboard
 * is being edited in this browser; another browser's edit lease is the server's refusal (with Take over
 * editing, from fetchAPI); a dashboard changed since is a conflict (reloaded, nothing overwritten); a
 * tab or folder deleted since is `gone`. Never throws.
 */
export async function saveReportBackgroundEdit(
  p: BackgroundPlaceRef, revision: number, background: Background | undefined
): Promise<BackgroundEditOutcome> {
  if (!storedBackground(p)) return { ok: false, gone: true, message: placeGoneText(p) };
  const r = await saveReportChanges(
    [{ dashboardId: p.dashboardId, dashboardName: p.dashboardName, baseRevision: revision, change: (d) => withOwnerBackground(d, ownerOf(p), background) }],
    { refused: 'Not saved', then: 'change its background here', conflictUndone: 'your new background was not saved', failed: 'Not saved' }
  );
  if (!r.ok) {
    // Deleted between opening the dialog and saving (the save's own check found it gone).
    if (!r.conflict && !r.leaseRefused && !storedBackground(p)) return { ok: false, gone: true, message: placeGoneText(p) };
    return { ok: false, message: r.message, leaseRefused: r.leaseRefused, conflict: r.conflict, reloadError: r.reloadError };
  }
  return { ok: true, message: `Saved the background of "${named(p.name)}". ${r.wayBack}` };
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/**
 * After a conflict: the dialog's typed changes on top of the tile as it is now, when that is clean
 * (the tile is still on its dashboard, no Size was picked, and nothing the user changed was also
 * changed elsewhere). Null: not clean, so the dialog closes and says to click Edit… again.
 */
export function rebaseEdit(
  t: Pick<ReportTile, 'id' | 'dashboardId'>, before: TileItem, edited: Record<string, unknown>, opts: { size?: TileSize }
): { dashboard: TreeDashboard; before: TileItem; entry: TileItem } | null {
  if (opts.size !== undefined) return null;
  const now = storedTile(t);
  if (!now) return null;
  const was = before as unknown as Record<string, unknown>;
  const fresh = now.tile as unknown as Record<string, unknown>;
  const typed: Record<string, unknown> = {};
  // Only the fields the dialog sends (an absent one is left as it is on save, as toPatch does).
  for (const k of Object.keys(edited)) {
    if (LOCKED.includes(k) || same(edited[k], was[k])) continue;
    if (!same(fresh[k], was[k])) return null; // changed here and there
    typed[k] = edited[k];
  }
  // A field the user cleared stays here as undefined: the next Save must still clear it.
  const entry = { ...fresh, ...typed };
  return { dashboard: now.dashboard, before: now.tile, entry: entry as unknown as TileItem };
}

/** The words when a conflict closes the Edit… dialog (rebaseEdit wasn't clean). */
export const EDIT_CONFLICT_CLOSED = 'Not saved: someone else changed this dashboard. Click Edit… again to see its latest version.';

/** Open a report row's address (ssh:// in this computer's SSH app): the reason when HOPS can't, else null. */
export function openReportAddress(url: string): string | null {
  if (isSshUrl(url) && isValidUrl(url)) {
    openSshInPlace(url);
    return null;
  }
  return safeOpenUrl(url, '_blank') ? null : `Couldn't open "${url}": it isn't an address HOPS can open.`;
}
