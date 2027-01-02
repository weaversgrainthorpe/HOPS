import { writable, derived, get, type Readable } from 'svelte/store';
import type { TreeDashboard, TreeConfig } from '#lib/types/layout.ts';
import type { PictureEntry } from '#lib/generated/wire.ts';
import { saveDashboard, saveDashboardAsNew, undoTransfer, httpStatusOf, noClearAnswer, outcomeUnknown, ConflictError, EditLeaseError } from '#lib/utils/api.ts';
import { TreeOpError } from '#lib/editor/treeOps.ts';
import { boundsProblem } from '#lib/editor/bounds.ts';
import {
  layoutDoc,
  layoutStale,
  findLayoutDashboard,
  applySavedLayout,
  loadConfig,
  configError,
  noteWholeConfigNeeded,
  hasPartialDashboards,
  config,
  layoutFormProblem,
  showSaveWarning,
  animatedFolderBackgroundsFor
} from './config';
import { confirm, confirmChoice, type ConfirmChoice } from './confirmModal';
import { toast } from './toast';
import { forgetOpenInPlace } from './openInPlace';
import { logError, errorReason, errorReasonShort, notSaved, mayBeDone, MAYBE_SAVED, isSignedOut } from '#lib/utils/errors.ts';
import { afterPageFault } from '#lib/utils/reportWhere.ts';
import { NOT_EDITING } from '#lib/editor/editWords.ts';
import { named } from '#lib/utils/untitled.ts';

// Edit session (Tenet 5).
//
// Entering edit mode starts a session: a local DRAFT of one dashboard, taken
// from the stored v3 layout (layoutDoc — never the per-browser folder view).
// Every edit applies to the draft only; nothing reaches the server before
// save(). Discard restores the saved dashboard exactly and sends nothing.
// This store is the only thing that saves a session.

export interface EditSession {
  dashboardId: string;
  baseRevision: number;
  saved: TreeDashboard;
  draft: TreeDashboard;
  undo: TreeDashboard[];
  redo: TreeDashboard[];
  lastLabel?: string;
  /** The undo history has reached UNDO_CAP and dropped its oldest step (said once, in a toast). */
  undoDropped?: boolean;
  /**
   * The cross-dashboard move this session made (or received) last, which Undo can still take back
   * (see crossMoveUndoable). Any save or rebase that changes the base revision drops it.
   */
  crossMove?: CrossMove;
}

/**
 * A cross-dashboard move, saved on both dashboards at once (transferAndRebase). Its Undo puts both
 * dashboards back exactly as they were before it, in one server transaction (undoTransfer), and is
 * offered only while that is safe (decision 5): this session is clean with an empty undo stack, and
 * neither dashboard has changed since the move (each must still be at `revisionAfter`; the server
 * checks it again). Redo is never offered for it.
 */
export interface CrossMove {
  /** What moved, for the messages: "the 4 tiles", "the folder", "the 3 tiles and 1 folder". */
  label: string;
  /** Where it went: "Lab › Main" (the target dashboard › tab, › folder when it went into one). */
  where: string;
  /** The top-level items moved (their ids are kept by a move); empty for a move of whole tabs. */
  nodeIds: string[];
  /** A move of whole tabs (Task 18): their ids (kept by a move). Its Undo brings them back ticked. */
  tabIds?: string[];
  source: { id: string; revisionAfter: number; before: TreeDashboard };
  target: { id: string; revisionAfter: number; before: TreeDashboard };
}

/**
 * Counts every change of the draft's edit history: apply, undo, redo, discard, a restart, a new or
 * restored session. A save (same content, maybe a normalised copy) and absorbing a settings save do
 * not count. An Undo toast acts only while this has not moved since its change (undoToast).
 */
let edits = 0;

/**
 * Every write of the session state goes through here, so counting an edit can't be forgotten:
 * `edit` is true for a change of the draft's edit history, false for a save or an absorbed settings
 * save (same content and history).
 */
function setState(next: EditSession | null, o: { edit: boolean }): void {
  if (o.edit) edits++;
  const was = get(state)?.dashboardId;
  state.set(next);
  // Undo works only in the editing its change was made in: when that ends, so does every message's Undo button.
  if (was !== undefined && next?.dashboardId !== was) {
    for (const id of undoToasts) toast.dropAction(id);
    undoToasts.clear();
  }
}

/** The messages shown with an Undo button while this dashboard is edited (toastWithUndo). */
const undoToasts = new Set<string>();

/** THE success message with an Undo button: the button goes when edit mode is left or another dashboard is edited. */
export function toastWithUndo(message: string, duration: number, onUndo: () => void): void {
  undoToasts.add(toast.add({ type: 'success', message, duration, action: { label: 'Undo', onClick: onUndo } }));
}

/** How many changes Undo can step back. Older ones are dropped, and the user is told. */
export const UNDO_CAP = 100;

const state = writable<EditSession | null>(null);
export const session: Readable<EditSession | null> = { subscribe: state.subscribe };

/**
 * Structural equality, independent of key order. A key holding `undefined`
 * counts as absent (it does not survive the JSON the server stores).
 */
function deepEqual(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (typeof a !== 'object' || typeof b !== 'object' || a === null || b === null) {
    return Number.isNaN(a) && Number.isNaN(b);
  }
  if (Array.isArray(a) !== Array.isArray(b)) return false;
  if (Array.isArray(a)) {
    const bb = b as unknown[];
    return a.length === bb.length && a.every((v, i) => deepEqual(v, bb[i]));
  }
  const ao = a as Record<string, unknown>;
  const bo = b as Record<string, unknown>;
  const ak = Object.keys(ao).filter((k) => ao[k] !== undefined);
  const bk = Object.keys(bo).filter((k) => bo[k] !== undefined);
  if (ak.length !== bk.length) return false;
  return ak.every((k) => Object.prototype.hasOwnProperty.call(bo, k) && deepEqual(ao[k], bo[k]));
}

/**
 * The draft differs from the saved dashboard (the stored `revision` number is bookkeeping, not content; so are the
 * icons and backgrounds lists, which the server sends to draw by and never stores from a save).
 */
function isDirty(s: EditSession | null): boolean {
  if (!s) return false;
  const content = (d: TreeDashboard) => ({ ...d, revision: 0, icons: undefined, backgrounds: undefined });
  return !deepEqual(content(s.draft), content(s.saved));
}

/**
 * A picture picked while editing (the icon list, the background list, an upload): its entry, as the server sent it,
 * goes into the draft's icons or backgrounds list so the draft draws it at once (owner ruling 2026-12-01: "added to
 * the draft's icons list as sent"). Those lists are only what to draw by: never saved, not a change, no undo step.
 * Nothing happens when no dashboard is being edited (a Settings page's picker).
 */
export function addPictureEntry(list: 'icons' | 'backgrounds', entry: PictureEntry): void {
  const s = get(state);
  if (!s) return;
  const cur = (s.draft[list] ?? []) as PictureEntry[];
  setState({ ...s, draft: { ...s.draft, [list]: [...cur.filter((e) => e.ref !== entry.ref), entry] } }, { edit: false });
}

export const dirty: Readable<boolean> = derived(state, isDirty);

/** isDirty for a session object (the edit lease decides by it whether a lost lease ends editing). */
export function isDirtySession(s: EditSession | null): boolean {
  return isDirty(s);
}

/** This session's own side of its cross-dashboard move (it was the source, or the target). */
function ownSide(s: EditSession, m: CrossMove) {
  return m.source.id === s.dashboardId ? m.source : m.target;
}

/** The other dashboard of the session's move has changed since it, as far as the layout held here shows. */
function otherSideChanged(s: EditSession, m: CrossMove, doc: TreeConfig | null): boolean {
  const other = ownSide(s, m) === m.source ? m.target : m.source;
  const held = findLayoutDashboard(other.id, doc);
  return !!held && typeof held.revision === 'number' && held.revision !== other.revisionAfter;
}

/**
 * Undo can take back the session's cross-dashboard move: the session is clean, its undo stack is
 * empty, its base revision is still the one the move left it at, and the layout held here shows
 * the other dashboard at the revision the move left it at too (the server checks both again).
 */
function isCrossMoveUndoable(s: EditSession | null, doc: TreeConfig | null = get(layoutDoc)): boolean {
  const m = s?.crossMove;
  return (
    !!s && !!m && !isDirty(s) && s.undo.length === 0 && s.baseRevision === ownSide(s, m).revisionAfter &&
    !otherSideChanged(s, m, doc)
  );
}
export const crossMoveUndoable: Readable<boolean> = derived([state, layoutDoc], ([s, doc]) => isCrossMoveUndoable(s, doc));

/** What the session is busy with while a move's Undo is on its way to the server. */
export const UNDOING_MOVE = 'Undoing the move\u2026';
/** The longest the session stays busy waiting for that Undo; then it says so and frees the editor. */
export const CROSS_UNDO_TIMEOUT_MS = 20_000;
const busyState = writable<string | null>(null);
/**
 * Set (to UNDOING_MOVE) while a move's Undo is in flight: every edit, undo, redo and save is refused
 * with this reason, so the draft is still clean when the answer comes and the session can follow it.
 * It always ends: on the answer (success, 409 or error) or after CROSS_UNDO_TIMEOUT_MS.
 */
export const sessionBusy: Readable<string | null> = { subscribe: busyState.subscribe };

/**
 * Hold the session busy with `why` (e.g. "Moving to ‘Lab › Main’…") while a write made outside the
 * draft is on its way: every edit, undo, redo and save is refused with that reason, as during a
 * move's Undo. Returns the release (safe to call more than once), or null when the session is
 * already busy (nothing is held). The caller must always release it.
 */
export function holdBusy(why: string): (() => void) | null {
  if (get(busyState)) return null;
  busyState.set(why);
  let held = true;
  return () => {
    if (!held) return;
    held = false;
    if (get(busyState) === why) busyState.set(null);
  };
}

/** Refused while the session is busy: toasts why and returns true. */
export function refusedWhileBusy(): boolean {
  const why = get(busyState);
  if (!why) return false;
  toast.info(`${why} Wait for it to finish, then try again.`);
  return true;
}

/**
 * True while a page other than the editor holds unsaved changes (the dashboard order on Settings › Dashboards). It is
 * part of the same leave decision as the edit session: one dialog, one answer, so the user is
 * never asked twice. The page keeps this up to date; leaving anyway clears it, and a page that is
 * still there once the navigation is done (one that stayed on it) sets it again.
 */
export const pageUnsaved = writable(false);

/**
 * The page's own Save, for the leave prompt's Save while `pageUnsaved` is set (the Settings ›
 * Dashboards list's Save of the dashboard order): resolves true when it saved, false when it did not (the page shows why). A page with none
 * is offered Discard / Stay only: the prompt never invents a save.
 */
let pageSave: (() => Promise<boolean>) | null = null;
/**
 * Register the page's Save; returns its disposer, which clears it only while it is still this one.
 * Svelte creates the incoming page before destroying the outgoing one, so the old page's onDestroy
 * must never wipe the new page's Save.
 */
export function setPageSave(fn: (() => Promise<boolean>) | null): () => void {
  pageSave = fn;
  return () => {
    if (pageSave === fn) pageSave = null;
  };
}

/**
 * A leave the user answered Save or Discard is under way (a save in flight, then the navigation).
 * Another navigation meanwhile is cancelled quietly: it would ask again and could Discard under the
 * save, or race this navigation. The leave already in progress decides where the user goes.
 */
let leaving = false;

/**
 * Set when a session save was refused because the dashboard changed somewhere
 * else (HTTP 409). The draft is untouched. ConflictBanner shows it with
 * "Reload (lose my changes)" and "Keep editing".
 */
export const sessionConflict = writable<{ dashboardId: string; currentRevision: number } | null>(null);

/**
 * Set when the session's dashboard was deleted somewhere else: its Save got "not found" ('save'), or
 * a reload of the layout no longer has it ('reload'). The draft is kept. ConflictBanner shows it,
 * with Save as a new dashboard (when there are changes) and Leave edit mode; it never goes away by
 * itself.
 */
export const sessionGone = writable<{ dashboardId: string; name: string; when: 'save' | 'reload' } | null>(null);

/**
 * Set when this session's edit lease is held by another browser now (it lost it: a restart and
 * another browser took it first, an expiry, or its Save was refused by that lease). The draft is
 * kept. ConflictBanner shows the server's words, with Save my version as a new dashboard and Leave
 * edit mode; it goes away once this browser holds the lease again (editLease.ts keeps trying).
 */
export const leaseLost = writable<{ dashboardId: string; message: string } | null>(null);

/**
 * HOPS's edit lease (editLease.ts installs these from the root layout): the server's record that a
 * dashboard is being edited here, so writes from any other browser are refused up front. Without
 * them (unit tests of other things) no lease is taken.
 */
/** Why editing can't start: the words, and whether Take over editing is offered (another browser holds it). */
export interface EditLeaseRefusal {
  message: string;
  canTakeOver: boolean;
  /** The server's refusal, when there was one (for the Take over question). */
  error?: EditLeaseError;
}

export interface EditLeaseHooks {
  /** Take the lease on `id` before editing starts: null once it is held here, else the refusal. */
  acquire(id: string): Promise<EditLeaseRefusal | null>;
  /** Take over editing `id` (already confirmed): null once held here, else why not (words). */
  takeOver(id: string): Promise<string | null>;
  /** The lease token this browser holds for `id`, if any (sent with the session's own writes). */
  tokenFor(id: string): string | undefined;
  /** Give up a lease taken for an edit that then didn't start. */
  release(id: string): void;
}
let leaseHooks: EditLeaseHooks | null = null;
export function setEditLeaseHooks(h: EditLeaseHooks | null): void {
  leaseHooks = h;
}
/** Take the edit lease on `id` (null: held, or no lease in use; else the refusal to show). */
export function acquireEditLease(id: string): Promise<EditLeaseRefusal | null> {
  return leaseHooks ? leaseHooks.acquire(id) : Promise.resolve(null);
}
/** Take over editing `id`, already confirmed (null: held now; else why not). */
export function takeOverEditLease(id: string): Promise<string | null> {
  return leaseHooks ? leaseHooks.takeOver(id) : Promise.resolve(null);
}
/** Give back a lease taken for an edit that didn't start. */
export function dropEditLease(id: string): void {
  leaseHooks?.release(id);
}
/** The lease token for the session's own writes to `id`. */
export function editLeaseToken(id: string | undefined): string | undefined {
  return id ? leaseHooks?.tokenFor(id) : undefined;
}

/**
 * The lease of a CLEAN session went to another browser: editing here stops (it would show an old
 * copy while the other edits), saying why in a message that stays.
 */
export function endSessionForLease(dashboardId: string, message: string): void {
  if (get(state)?.dashboardId !== dashboardId || isDirty(get(state))) return;
  close();
  toast.error(`${message} Editing here has stopped.`, 0);
  sessionLostHandler?.();
}

/**
 * A dirty draft kept in memory after the user was signed out (session expiry
 * or sign-out while editing). Nothing is lost: after signing in, entering edit
 * mode on that dashboard restores it — with its original base revision, so a
 * change made elsewhere meanwhile takes the normal conflict path.
 * ParkedDraftBanner shows it persistently.
 */
const parkedState = writable<EditSession | null>(null);
export const parkedDraft: Readable<EditSession | null> = { subscribe: parkedState.subscribe };

/**
 * The dashboard's "animated folder backgrounds", as its folders should show it now: while it is
 * being edited, the draft's own setting (Edit dashboard › Settings puts it in the draft), else the
 * saved one (animatedFolderBackgroundsFor). A draft that resets it to inherit shows the global value,
 * read from a dashboard that inherits it; when no dashboard does, the saved value stays until Save.
 */
const editedAnimationCache = new Map<string, Readable<boolean>>();
export function editedAnimatedFolderBackgrounds(dashboardId: string): Readable<boolean> {
  let r = editedAnimationCache.get(dashboardId);
  if (!r) {
    const of = (d: TreeDashboard): unknown => (d.settings as { animatedFolderBackgrounds?: unknown } | undefined)?.animatedFolderBackgrounds ?? null;
    r = derived([animatedFolderBackgroundsFor(dashboardId), state, layoutDoc], ([$saved, $s, $doc]) => {
      if (!$s || $s.dashboardId !== dashboardId) return $saved;
      const draft = of($s.draft);
      if (JSON.stringify(draft) === JSON.stringify(of($s.saved))) return $saved;
      if (draft === true || draft === 'true') return true;
      if (draft === false || draft === 'false') return false;
      const inheriting = ($doc?.dashboards ?? []).find((d) => d.id !== dashboardId && d.partial !== true && of(d) === null);
      return inheriting ? inheriting.display?.animatedFolderBackgrounds === true : $saved;
    });
    editedAnimationCache.set(dashboardId, r);
  }
  return r;
}

/**
 * The dashboards with unsaved changes (or a draft kept from a sign-out) in the OTHER tabs of this
 * browser, as editPresence hears them (editSession can't import it: that would be a cycle).
 */
let otherTabsEditing: () => Set<string> = () => new Set();
export function setOtherTabsEditing(fn: (() => Set<string>) | null): void {
  otherTabsEditing = fn ?? (() => new Set());
}

/**
 * The dashboards being edited in this browser: an open edit session or a parked draft in this tab,
 * and in its other tabs unsaved changes, a parked draft, or an open session holding HOPS's edit
 * lease (editPresence.protectedIds). This is the fast first check, made
 * before anything is sent. Another browser or device is not seen here: HOPS itself refuses writes
 * to a dashboard being edited there (its edit lease, editLease.ts), and every writer shows that
 * refusal's words.
 */
export function dashboardsBeingEdited(): Set<string> {
  const here = [get(state)?.dashboardId, get(parkedState)?.dashboardId].filter((x): x is string => !!x);
  return new Set([...here, ...otherTabsEditing()]);
}

/**
 * THE rule for every write to a stored dashboard made from outside its edit session (Settings ›
 * Dashboards, Tab order, Duplicates, Check all links, discovery, import, reset, restore): while
 * that dashboard has an open edit session or a parked draft, the write is refused before anything
 * is sent, with the reason and what to do. Otherwise the session would hit a conflict on its next
 * Save, or (after a delete) be left with nothing to save to. Add to HOPS is the one exception: it
 * hands its tile to the open draft instead.
 * `refused` leads ("Not saved"), `then` ends ("save the tab order").
 * Two cases, each with its own way out: changes kept in this tab from before a sign-out (the banner's words,
 * ParkedDraftBanner), else another tab or window of this browser. This tab's own open session ends when its
 * dashboard's page is left (editMode.followRoute), except when that dashboard was deleted from another browser
 * meanwhile: then it is kept, and the words say "another tab or window" though it is this one. Too rare for words of
 * its own: the banner about the deleted dashboard, on the same page, has Leave edit mode.
 */
export function beingEditedMessage(id: string, name: string, refused: string, then: string): string {
  if (get(parkedState)?.dashboardId === id) {
    return `${refused}: you still have unsaved changes to "${name}", kept from before you were signed out. Open "${name}" and click the pencil in the top bar to save them, or click Discard at the top of this page (close any open dialog first), then ${then}.`;
  }
  return `${refused}: "${name}" is being edited in another tab or window of this browser. Save or discard any changes there and leave edit mode there (click the pencil in the top bar), then ${then}.`;
}

/**
 * The refusal for a write that replaces EVERY dashboard (factory reset, restoring a backup) while any
 * dashboard has an open edit session or a parked draft ('' = nothing open). Named by its saved name.
 */
export function anyBeingEditedRefusal(refused: string, then: string): string {
  const open = get(state) ?? get(parkedState);
  if (open) return beingEditedMessage(open.dashboardId, open.saved.name || open.saved.path, refused, then);
  const [other] = otherTabsEditing();
  if (!other) return '';
  const d = findLayoutDashboard(other, get(layoutDoc));
  return beingEditedMessage(other, d?.name || d?.path || other, refused, then);
}

/** The refusal for a write to dashboard `id` ('' = nothing open, go ahead). See beingEditedMessage. */
export function beingEditedRefusal(id: string, name: string, refused: string, then: string): string {
  return dashboardsBeingEdited().has(id) ? beingEditedMessage(id, name, refused, then) : '';
}

// Called when a session ends unexpectedly (a conflict reload that failed or
// could not restart the session), so edit mode never stays on with no
// session. editMode.ts registers it; editSession cannot import editMode.
let sessionLostHandler: (() => void) | null = null;
export function setSessionLostHandler(fn: (() => void) | null): void {
  sessionLostHandler = fn;
}

function clone<T>(v: T): T {
  return JSON.parse(JSON.stringify(v)) as T;
}

function close(): void {
  // Unsaved changes go: a folder made in them and opened isn't on the saved dashboard shown next, which would say
  // that somebody else had changed it.
  if (isDirty(get(state))) forgetOpenInPlace();
  setState(null, { edit: true });
  sessionConflict.set(null);
  sessionGone.set(null);
  leaseLost.set(null);
  // A lost save-as-new answer belongs to this session only.
  unknownSaveAsNew = null;
}

/**
 * Start a session on a dashboard, from the stored layout. Refuses — with a
 * visible error, leaving no session — when the layout is stale (refreshing)
 * or missing, or the dashboard is not in it, or while changes to another
 * dashboard are kept from a sign-out (parkedDraft). Beginning the dashboard
 * that is already open keeps the existing session.
 */
export function begin(dashboardId: string): void {
  const cur = get(state);
  if (cur && cur.dashboardId === dashboardId) return;
  if (cur && isDirty(cur)) {
    toast.error('Save or discard your changes to the other dashboard first.');
    return;
  }
  const parked = get(parkedState);
  if (parked && parked.dashboardId === dashboardId) {
    noteWholeConfigNeeded();
    parkedState.set(null);
    sessionConflict.set(null);
    setState(parked, { edit: true });
    toast.info('Your unsaved changes are back. Save them when you are ready.');
    return;
  }
  // Changes to another dashboard are still kept (one draft is, no more): a second expiry would replace them.
  if (parked) {
    const kept = parked.saved.name || parked.saved.path;
    toast.error(
      `You still have unsaved changes to "${kept}", kept from before you were signed out. Open "${kept}" and click the pencil in the top bar to save them, or click Discard at the top of this page. Then you can edit this dashboard.`,
      0
    );
    return;
  }
  if (get(layoutStale)) {
    toast.error("The layout is refreshing, so editing can't start yet. Try again in a moment.");
    return;
  }
  const doc = get(layoutDoc);
  if (!doc) {
    toast.error("The dashboard layout hasn't loaded, so editing can't start. Reload the page.");
    return;
  }
  // Index entries have no content to edit, and the editor reads every dashboard.
  if (hasPartialDashboards(doc)) {
    toast.error("The other dashboards haven't loaded, so editing can't start. Reload the page.");
    return;
  }
  const d = findLayoutDashboard(dashboardId, doc);
  if (!d) {
    toast.error("This dashboard is missing from the stored layout, so editing can't start. Reload the page.");
    return;
  }
  if (typeof d.revision !== 'number') {
    toast.error("HOPS can't tell which version of this dashboard this page has, so editing can't start. Reload the page.");
    return;
  }
  noteWholeConfigNeeded();
  sessionConflict.set(null);
  // draft starts as the same object as saved: operations are pure, so an
  // unchanged subtree stays the same reference and the dirty check skips it.
  const saved = clone(d);
  setState({
    dashboardId,
    baseRevision: d.revision,
    saved,
    draft: saved,
    undo: [],
    redo: []
  }, { edit: true });
}

/**
 * Apply one operation to the draft. The previous draft goes on the undo stack
 * (at most 100) and redo is cleared. A refused operation (TreeOpError) is
 * toasted with its message and leaves the draft unchanged; so does any other
 * failure. Returns false when the operation was refused or failed.
 */
export function apply(
  label: string,
  op: (d: TreeDashboard) => TreeDashboard,
  opts: { retickOnUndo?: string[] } = {}
): boolean {
  const s = get(state);
  if (!s) {
    toast.error(NOT_EDITING);
    return false;
  }
  if (refusedWhileBusy()) return false;
  let next: TreeDashboard;
  try {
    next = op(s.draft);
  } catch (e) {
    if (e instanceof TreeOpError) {
      toast.error(e.message);
    } else {
      // The program's own text: in the browser's console only, never on screen. Steps to follow: it stays until closed.
      console.error(`Edit "${label}"`, e);
      toast.error(`Couldn't make that change. ${afterPageFault(isDirty(s))}`, 0);
    }
    return false;
  }
  if (next === s.draft) return true; // nothing changed: no undo step
  // A change that a save would refuse (too deep, too many items or tabs) is refused now, saying why.
  const tooBig = boundsProblem(s.draft, next);
  if (tooBig) {
    toast.error(tooBig);
    return false;
  }
  const drops = s.undo.length >= UNDO_CAP;
  if (drops && !s.undoDropped) {
    toast.info(`Undo keeps your last ${UNDO_CAP} changes, so your earliest changes can no longer be undone. They're still in your unsaved changes; Discard still goes back to the last saved version.`);
  }
  setState({
    ...s,
    draft: next,
    undo: [...s.undo, s.draft].slice(-UNDO_CAP),
    redo: [],
    lastLabel: label,
    undoDropped: s.undoDropped || drops
  }, { edit: true });
  if (opts.retickOnUndo && opts.retickOnUndo.length > 0) retickOnUndo.set(next, [...opts.retickOnUndo]);
  return true;
}

/**
 * The items an Undo of a change brings back ticked (a group Delete, Make a folder), as a move's Undo
 * does: keyed by the draft that change MADE, so only undoing that very change ticks them (a redo
 * brings the same draft back, so undoing it again ticks them again).
 */
const retickOnUndo = new WeakMap<TreeDashboard, string[]>();

/**
 * A change was written to the server outside the draft (a cross-dashboard
 * transfer, only allowed while the session is clean). Restart the clean
 * session from the fresh layout so its base revision is current. Returns
 * false (and changes nothing) when the session is dirty or the dashboard is
 * missing from the layout.
 */
export function rebaseCleanSession(layout: TreeConfig | undefined): boolean {
  const s = get(state);
  if (!s || isDirty(s) || !layout) return false;
  const d = findLayoutDashboard(s.dashboardId, layout);
  if (!d || typeof d.revision !== 'number') return false;
  const saved = clone(d);
  setState({ ...s, baseRevision: d.revision, saved, draft: saved, undo: [], redo: [], lastLabel: undefined, crossMove: undefined }, { edit: true });
  return true;
}

/**
 * The layout store brought a NEWER revision of the session's dashboard (a
 * reload after another dashboard's 409, the generic conflict banner's Reload,
 * any background refresh). A CLEAN session follows it at once, visibly, so it
 * never keeps showing the older tree as current. A dirty session is left
 * alone: its Save takes the normal conflict path. Checked one microtask after
 * the store changes, so our own writes — which update the session's base
 * revision synchronously after updating the store (save, transfer rebase,
 * settings absorb) — are never mistaken for a change made elsewhere.
 */
function followLayout(): void {
  const s = get(state);
  if (!s || get(layoutStale)) return;
  const doc = get(layoutDoc);
  // Deleted somewhere else: said (never a session quietly showing a dashboard that is gone).
  if (doc && Array.isArray(doc.dashboards) && !doc.dashboards.some((x) => x?.id === s.dashboardId)) {
    if (get(sessionGone)?.dashboardId !== s.dashboardId) {
      sessionGone.set({ dashboardId: s.dashboardId, name: s.saved.name || s.saved.path, when: 'reload' });
    }
    return;
  }
  if (isDirty(s)) return;
  const d = findLayoutDashboard(s.dashboardId, doc);
  if (!d || typeof d.revision !== 'number' || d.revision <= s.baseRevision) return;
  const known = externalSave && externalSave.dashboardId === s.dashboardId && d.revision >= externalSave.revision ? externalSave : null;
  if (rebaseCleanSession(get(layoutDoc) ?? undefined)) {
    if (known) externalSave = null;
    toast.info(known?.message ?? 'This dashboard was changed somewhere else; you are now editing the latest version.');
  }
}

let externalSave: { dashboardId: string; revision: number; message: string } | null = null;

/**
 * A save of `dashboardId` at `revision` was made from another tab that said why (Add to HOPS).
 * When the clean session follows that revision, its notice says `message` instead of the usual one.
 */
export function expectExternalSave(dashboardId: string, revision: number, message: string): void {
  externalSave = { dashboardId, revision, message };
}
layoutDoc.subscribe(() => queueMicrotask(followLayout));

export function undo(): void {
  const s = get(state);
  if (!s) return;
  if (refusedWhileBusy()) return;
  if (s.undo.length === 0) {
    // Nothing left in the draft's history: the move to (or from) another dashboard, while that is safe.
    // When it can't be undone now, undoCrossMove says why (Ctrl+Z is never a silent no-op).
    if (s.crossMove) void undoCrossMove();
    return;
  }
  setState({
    ...s,
    draft: s.undo[s.undo.length - 1],
    undo: s.undo.slice(0, -1),
    redo: [...s.redo, s.draft]
  }, { edit: true });
  const back = retickOnUndo.get(s.draft);
  if (back) crossMoveRestored?.(back);
}

/**
 * The success toast for a change just applied, with an Undo button (a drop, Make a folder). Call it
 * right after the apply. `before` is the draft that change replaced. Undo steps back only while
 * that change is still the latest one: no apply, undo, redo or discard since (`edits`). Comparing
 * draft objects is not enough, as undo and apply reuse them: after Ctrl+Z and another change the
 * top of the stack is `before` again. A save does not count, so Undo survives one. Otherwise it
 * says so (never a silent no-op, never undoing a different change). The button itself goes when the editing ends
 * (toastWithUndo).
 */
export function undoToast(message: string, before: TreeDashboard, duration = 8000): void {
  const s = get(state);
  const stamp = edits;
  const dashboardId = s?.dashboardId;
  // Only when the change just applied is the latest step (its "before" is on top of the undo stack).
  const fresh = !!s && s.undo[s.undo.length - 1] === before;
  toastWithUndo(message, duration, () => {
    const st = get(state);
    if (fresh && st && st.dashboardId === dashboardId && edits === stamp) undo();
    else toast.info('That change was already undone, or other changes came after it. Use Undo in the toolbar (Ctrl+Z) to step back through your changes.');
  });
}

/** The moves Undo already took back: their toast's Undo says so instead of trying again. */
const undoneMoves = new WeakSet<CrossMove>();
let crossUndoInFlight: Promise<boolean> | null = null;

/**
 * Ticks the items an Undo brought back: a cross-move Undo's on this session's dashboard, and a group
 * Delete's or Make a folder's (nodeSelection registers it: it imports this store, so this store
 * cannot import it).
 */
let crossMoveRestored: ((ids: string[]) => void) | null = null;
export function setCrossMoveRestoredHook(fn: ((ids: string[]) => void) | null): void {
  crossMoveRestored = fn;
}

/**
 * Note the cross-dashboard move just saved (after the session was rebased onto it), so Undo can
 * take it back while that is safe. Only for a move this session's dashboard took part in.
 */
export function recordCrossMove(m: CrossMove): void {
  const s = get(state);
  if (!s || (m.source.id !== s.dashboardId && m.target.id !== s.dashboardId)) return;
  setState({ ...s, crossMove: m }, { edit: false });
}

function dropCrossMove(m: CrossMove): void {
  const s = get(state);
  if (s?.crossMove === m) setState({ ...s, crossMove: undefined }, { edit: false });
}

const nameOf = (id: string, fallback?: TreeDashboard) =>
  findLayoutDashboard(id, get(layoutDoc))?.name || fallback?.name || 'the other dashboard';
/** "is"/"are" and "it was"/"they were" for a move's label ("the tile" is one; "the 4 tiles" many). */
const one = (m: CrossMove) => /^the (tile|folder)$/.test(m.label) || /^the tab "/.test(m.label);
const isAre = (m: CrossMove) => (one(m) ? 'is' : 'are');
const Label = (m: CrossMove) => `${m.label.charAt(0).toUpperCase()}${m.label.slice(1)}`;
const stillOn = (m: CrossMove) => `${Label(m)} ${isAre(m)} still on ${m.where}.`;

/** What a clean session says when it follows its dashboard reloaded after an Undo with a late or unclear answer. */
const RELOADED_AFTER_UNDO = 'The dashboards were reloaded after the Undo: you are now editing this dashboard as it is stored now.';

/** Moves whose Undo got no clear answer (timeout, no HTTP answer): put aside, the layout reloaded. */
const unknownMoves = new WeakSet<CrossMove>();

/**
 * The Undo of `m` got no clear answer: it may or may not have happened. The move's Undo is put aside
 * (never offered again) and the layout reloaded, so what is shown is what the server has. A clean
 * session follows its own dashboard, saying it was reloaded (not "changed somewhere else").
 */
function undoOutcomeUnknown(m: CrossMove, why: string): void {
  unknownMoves.add(m);
  dropCrossMove(m);
  toast.error(`${why} HOPS can't tell whether the move was undone, so the dashboards are being reloaded to show where ${m.label} ${isAre(m)} now.`);
  reloadAfterUndo(m);
}

/**
 * Reload the layout after an Undo whose answer came late or not at all. If that reload makes the
 * clean session follow its dashboard, the notice says it was reloaded after the Undo; the notice
 * is for that reload only, and is forgotten once it settles (a later change made elsewhere is
 * still called that).
 */
function reloadAfterUndo(m: CrossMove): void {
  const s = get(state);
  const own = s && (s.dashboardId === m.source.id || s.dashboardId === m.target.id) ? ownSide(s, m) : null;
  reloadNoting(own ? { revision: own.revisionAfter + 1, message: RELOADED_AFTER_UNDO } : null);
}

/**
 * Reload the layout in the background after a write whose result is unknown. When `note` is given
 * and that reload makes the clean session follow its dashboard (at `revision` or later), the notice
 * says `message` (why it was reloaded) instead of "changed somewhere else". The note is for that
 * reload only, and is forgotten once it settles.
 */
export function reloadNoting(note: { revision: number; message: string } | null): void {
  const s = get(state);
  let held: typeof externalSave = null;
  if (s && note) {
    held = { dashboardId: s.dashboardId, revision: note.revision, message: note.message };
    externalSave = held;
  }
  // followLayout runs one microtask after the layout changes: forget the note only after it.
  const forget = () => queueMicrotask(() => {
    if (held && externalSave === held) externalSave = null;
  });
  void loadConfig({ background: true }).then(forget, forget);
}

/**
 * Why `m` can't be undone now (naming the dashboard), or null when it can be tried. Drops the move
 * when it can never be undone again (the other dashboard has changed since).
 */
function crossMoveRefusal(m: CrossMove): string | null {
  const s = get(state);
  if (undoneMoves.has(m)) return 'That move was already undone.';
  if (unknownMoves.has(m)) {
    return `Can't undo the move again: its last Undo got no clear answer, so the dashboards were reloaded to show where ${m.label} ${isAre(m)}. Move ${one(m) ? 'it' : 'them'} back by hand if needed.`;
  }
  if (!s || (s.dashboardId !== m.source.id && s.dashboardId !== m.target.id)) {
    return `Can't undo the move any more: the editing it was made in has ended. ${stillOn(m)}`;
  }
  if (s.crossMove !== m) {
    return `Can't undo the move any more: "${nameOf(s.dashboardId)}" has been saved, reloaded or closed since. ${stillOn(m)}`;
  }
  const own = ownSide(s, m);
  const name = nameOf(s.dashboardId, own.before);
  if (isDirty(s) || s.undo.length > 0) {
    return `Can't undo the move yet: "${name}" has changes made after it. Undo or discard them first, then Undo the move. ${stillOn(m)}`;
  }
  if (s.baseRevision !== own.revisionAfter) {
    dropCrossMove(m);
    return `Can't undo the move: "${name}" was changed after it. ${stillOn(m)}`;
  }
  if (otherSideChanged(s, m, get(layoutDoc))) {
    const otherSide = own === m.source ? m.target : m.source;
    dropCrossMove(m);
    return `Can't undo the move: "${nameOf(otherSide.id, otherSide.before)}" was changed after it. ${stillOn(m)}`;
  }
  return null;
}

/** A pre-move copy as the undo sends it: settings are never part of a move (the server keeps them). */
function sideOf(side: CrossMove['source']) {
  const dashboard = clone(side.before);
  delete (dashboard as { settings?: unknown }).settings;
  return { id: side.id, revision: side.revisionAfter, dashboard };
}

/**
 * Undo the session's cross-dashboard move (`expected`: the one a toast's Undo was for; default the
 * session's own). Both dashboards go back to how they were before it in one server write, or
 * nothing changes; every refusal says why and names the dashboard. Pressed again while it runs, it
 * joins the same request: the move is never undone twice. Resolves true when it was undone.
 */
export function undoCrossMove(expected?: CrossMove): Promise<boolean> {
  if (crossUndoInFlight) return crossUndoInFlight;
  // Another write is on its way (a move to another dashboard): the Undo waits its turn, saying why.
  if (refusedWhileBusy()) return Promise.resolve(false);
  const m = expected ?? get(state)?.crossMove;
  if (!m) {
    toast.info('There is no move to another dashboard to undo.');
    return Promise.resolve(false);
  }
  const why = crossMoveRefusal(m);
  if (why) {
    if (undoneMoves.has(m)) toast.info(why);
    else toast.error(why);
    return Promise.resolve(false);
  }
  busyState.set(UNDOING_MOVE);
  crossUndoInFlight = withTimeout(m).finally(() => {
    crossUndoInFlight = null;
    busyState.set(null);
  });
  return crossUndoInFlight;
}

/**
 * runCrossUndo, but the session waits for it at most CROSS_UNDO_TIMEOUT_MS. Past that the editor is
 * freed and the user told the result is unknown; the layout is reloaded so what is shown is what
 * the server has (a clean session follows it). A late answer is never applied (a newer layout may
 * already be held): it is said, and the layout reloaded again.
 */
function withTimeout(m: CrossMove): Promise<boolean> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let timedOut = false;
  const run = runCrossUndo(m, () => timedOut);
  const late = new Promise<boolean>((resolve) => {
    timer = setTimeout(() => {
      timedOut = true;
      undoOutcomeUnknown(m, 'Undoing the move is taking too long, so the editor has stopped waiting.');
      resolve(false);
    }, CROSS_UNDO_TIMEOUT_MS);
  });
  return Promise.race([run, late]).finally(() => clearTimeout(timer));
}

async function runCrossUndo(m: CrossMove, timedOut: () => boolean = () => false): Promise<boolean> {
  const formProblem = layoutFormProblem(get(config));
  if (formProblem) {
    toast.error(formProblem);
    return false;
  }
  const sessionId = get(state)?.dashboardId;
  try {
    const req = { source: sideOf(m.source), target: sideOf(m.target), ...(m.tabIds?.length ? { kind: 'tabs' as const } : {}) };
    // The session's lease token: its own lease never refuses its Undo.
    const leaseToken = editLeaseToken(sessionId);
    const resp = leaseToken ? await undoTransfer(req, leaseToken) : await undoTransfer(req);
    undoneMoves.add(m);
    if (timedOut()) {
      // The editor stopped waiting and may already hold a newer layout: never apply this late one.
      toast.info('The move was undone after all; the dashboards have been reloaded.');
      reloadAfterUndo(m);
      return true;
    }
    dropCrossMove(m);
    applySavedLayout(resp);
    if (resp.warning) showSaveWarning(resp.warning);
    const s = get(state);
    if (!s || (s.dashboardId !== m.source.id && s.dashboardId !== m.target.id)) {
      // Editing ended meanwhile: the layout just applied already shows it.
      toast.success(`Moved ${m.label} back from ${m.where}`);
      return true;
    }
    if (!rebaseCleanSession(resp.layout)) {
      toast.warning(`Moved ${m.label} back, but the editor could not refresh. Leave edit mode and reload to see it.`);
      return true;
    }
    if (sessionId === m.source.id) crossMoveRestored?.(m.tabIds?.length ? m.tabIds : m.nodeIds);
    toast.success(`Moved ${m.label} back from ${m.where}`);
    return true;
  } catch (e) {
    logError('Undo move to another dashboard', e);
    const status = httpStatusOf(e);
    const unknown = !(e instanceof ConflictError) && outcomeUnknown(e);
    if (timedOut()) {
      // Already said "unknown", and reloaded. A clear refusal is worth saying now that it is known.
      if (!unknown) toast.info(`The move was not undone after all: ${stillOn(m).charAt(0).toLowerCase()}${stillOn(m).slice(1)}`);
      return false;
    }
    if (unknown) {
      // No answer from HOPS itself (the connection dropped, an unreadable answer, or a proxy's
      // 502/503/504 or bare 500): the server may have done it.
      undoOutcomeUnknown(m, noClearAnswer(e));
      return false;
    }
    if (e instanceof ConflictError) {
      dropCrossMove(m);
      const side = e.dashboardId === m.source.id ? m.source : e.dashboardId === m.target.id ? m.target : undefined;
      const name = e.dashboardName || (e.dashboardId ? nameOf(e.dashboardId, side?.before) : 'One of the dashboards');
      toast.error(`Can't undo the move: "${name}" was changed after it. ${stillOn(m)}`);
      // Show what is there now (a clean session follows its own dashboard: followLayout).
      void loadConfig({ background: true });
      return false;
    }
    // A refusal (4xx) would only be refused again: the move's Undo goes. HOPS's own server error
    // (5xx with its error body) is before anything was written, so Undo stays offered to try again.
    if (status! < 500) dropCrossMove(m);
    const msg = e instanceof Error && e.message ? e.message : '';
    toast.error(
      isSignedOut(e)
        ? `Can't undo the move: you were signed out, so it was not undone. ${stillOn(m)}`
        : /^Can't undo the move/.test(msg)
          ? `${msg} ${stillOn(m)}`
          : `Can't undo the move${msg ? `: ${msg}` : '.'} ${stillOn(m)}`
    );
    return false;
  }
}

export function redo(): void {
  const s = get(state);
  if (!s || s.redo.length === 0) return;
  if (refusedWhileBusy()) return;
  setState({
    ...s,
    draft: s.redo[s.redo.length - 1],
    redo: s.redo.slice(0, -1),
    undo: [...s.undo, s.draft].slice(-UNDO_CAP)
  }, { edit: true });
}

let inFlight: Promise<'saved' | 'conflict' | 'error'> | null = null;

/**
 * Save the draft in one revision-checked write. Success: the draft becomes the
 * saved state at the server's new revision and the response's layout goes into
 * the config store. Conflict (409): the draft and session stay exactly as they
 * are and the conflict banner is raised. Any other failure is toasted and
 * keeps the draft. A clean draft sends nothing.
 */
//
// A save already in flight is shared: a second caller gets the SAME promise,
// whose result describes the draft that was sent first. Edits made after that
// draft was sent are not part of it and stay dirty (callers that need them
// saved, like end(), check dirty again afterwards).
export function save(): Promise<'saved' | 'conflict' | 'error'> {
  if (inFlight) return inFlight;
  if (get(busyState) && isDirty(get(state))) {
    refusedWhileBusy();
    return Promise.resolve('error');
  }
  inFlight = doSave().finally(() => {
    inFlight = null;
  });
  return inFlight;
}

async function doSave(): Promise<'saved' | 'conflict' | 'error'> {
  const s = get(state);
  if (!s) {
    toast.error('Nothing to save: not editing.');
    return 'error';
  }
  if (!isDirty(s)) return 'saved';
  const formProblem = layoutFormProblem(get(config));
  if (formProblem) {
    // Never write this layout form into a document of another version. The draft is kept.
    toast.error(formProblem);
    return 'error';
  }
  const sent = s.draft;
  try {
    // The dashboard's own settings (Edit dashboard › Settings) are in the draft itself, so they go in the
    // same write. The session's own lease token: its lease never refuses its own save (another browser's does).
    const leaseToken = editLeaseToken(s.dashboardId);
    const resp = leaseToken
      ? await saveDashboard(s.dashboardId, sent, s.baseRevision, { leaseToken })
      : await saveDashboard(s.dashboardId, sent, s.baseRevision);
    const cur = get(state);
    if (cur && cur.dashboardId === s.dashboardId) {
      // Prefer the server's normalised copy of what it stored.
      const stored = resp.layout ? findLayoutDashboard(s.dashboardId, resp.layout) : undefined;
      let saved = stored ? clone(stored) : { ...sent, revision: resp.revision };
      // Nothing edited during the save and the server stored exactly what was
      // sent: keep the SAME draft object (a drag in progress or an Undo toast
      // identifies the draft by reference; a fresh copy would cancel them).
      // Only its revision is brought up to date — not content, and nothing
      // else holds that object as a different state.
      if (cur.draft === sent && deepEqual({ ...saved, revision: 0 }, { ...sent, revision: 0 })) {
        if (!Object.isFrozen(sent)) sent.revision = resp.revision;
        saved = sent;
      }
      setState({
        ...cur,
        baseRevision: resp.revision,
        // The move's Undo would now put back a dashboard older than this save: it is gone.
        crossMove: undefined,
        saved,
        // Edits made while the save was in flight stay in the draft (and dirty).
        draft: cur.draft === sent ? saved : cur.draft
      }, { edit: false });
    }
    sessionConflict.set(null);
    applySavedLayout(resp);
    // R7 (Task 5.A8c, S3): what was saved, by name, as Edit dashboard's own Save says it.
    toast.success(`Saved "${named(sent.name)}"`);
    if (resp.warning) showSaveWarning(resp.warning);
    return 'saved';
  } catch (error) {
    logError('Dashboard save', error);
    if (error instanceof ConflictError) {
      sessionConflict.set({ dashboardId: s.dashboardId, currentRevision: error.currentRevision });
      toast.error('Not saved — changed somewhere else');
      return 'conflict';
    }
    if (error instanceof EditLeaseError) {
      // Another browser is editing it now: the banner says who and since when; the draft is kept.
      leaseLost.set({ dashboardId: s.dashboardId, message: error.message });
      toast.error(notSaved(error.message));
      return 'error';
    }
    if (httpStatusOf(error) === 404) {
      // Deleted somewhere else: the banner says so and what to do; the draft is kept.
      sessionGone.set({ dashboardId: s.dashboardId, name: s.saved.name || s.saved.path, when: 'save' });
      return 'error';
    }
    if (isSignedOut(error)) {
      // Kept as a parked draft: its banner says so, beside the signed-out toast (one message each, not a
      // second toast saying the same: Task 74).
      if (!get(parkedState)) toast.error('You were signed out, so your changes were not saved. Sign in again (the gear, top right), then save.');
    } else if (mayBeDone(error)) {
      // Reloading would lose the draft: Save again finds out (a save that was kept makes the next one a conflict).
      toast.error(`${MAYBE_SAVED} They are still here. Click Save again: if HOPS then says this dashboard was changed somewhere else, the first save was probably kept, so click Reload there to check.`, 0);
    } else {
      toast.error(notSaved(errorReason(error)));
    }
    return 'error';
  }
}

/**
 * Throw the draft away: it becomes the saved dashboard again, exactly, and
 * nothing is sent. Asks first when there are changes (unless
 * `confirm: false`). The session stays open. Returns false if the user chose
 * to keep the changes.
 */
export async function discard(opts: { confirm?: boolean } = {}): Promise<boolean> {
  // A save in flight settles first: discarding under it would toast "Changes
  // saved" right after the user chose Discard.
  if (inFlight && (await settleSave())) return true;
  const s = get(state);
  if (!s) return true;
  if (isDirty(s) && opts.confirm !== false) {
    const ok = await confirm({
      title: 'Discard changes?',
      message: 'Your unsaved changes to this dashboard will be lost.',
      confirmText: 'Discard',
      cancelText: 'Keep editing',
      confirmStyle: 'danger'
    });
    if (!ok) return false;
    if (inFlight && (await settleSave(true))) return true;
  }
  const cur = get(state);
  if (!cur) return true;
  setState({ ...cur, draft: cur.saved, undo: [], redo: [], lastLabel: undefined }, { edit: true });
  return true;
}

/**
 * End the session. With unsaved changes, asks Save / Discard / Keep editing:
 * Save ends only if the save succeeds; Keep editing (or a failed save) keeps
 * the session and returns false. A clean session ends silently.
 */
export async function end(opts: { message?: string } = {}): Promise<boolean> {
  // Let a save in flight settle before asking: its result decides whether
  // there is anything left to save or discard (it toasts its own outcome).
  if (inFlight) await inFlight;
  const s = get(state);
  if (!s) return true;
  if (!isDirty(s)) {
    close();
    return true;
  }
  const choice = await confirmChoice({
    title: 'Unsaved changes',
    message: opts.message ?? 'Save your changes to this dashboard before leaving edit mode?',
    confirmText: 'Save',
    confirmStyle: 'primary',
    alternateText: 'Discard',
    alternateStyle: 'danger',
    cancelText: 'Keep editing'
  });
  if (choice === 'cancel') return false;
  if (choice === 'confirm') {
    const r = await save();
    if (r !== 'saved') return false;
    // An edit made while the save was in flight is still unsaved: keep editing.
    if (isDirty(get(state))) return false;
  }
  // Discard chosen while a save started meanwhile: wait for it and say what it did.
  if (choice === 'alternate' && inFlight) await settleSave(true);
  close();
  return true;
}

/**
 * For a Discard: wait for a save in flight, if any, and tell the truth about
 * it — a save that landed cannot be discarded. Returns true when that save
 * left the session clean (there is nothing left to discard; the user is told
 * so). When `afterChoice` (the user already confirmed Discard) and the save
 * covered only part of the draft (edits arrived meanwhile), says that only the
 * later edits are being discarded.
 */
async function settleSave(afterChoice = false): Promise<boolean> {
  if (!inFlight) return false;
  const r = await inFlight;
  if (r !== 'saved') return false;
  const s = get(state);
  if (s && !isDirty(s)) {
    toast.info('Your changes were already saved, so there was nothing to discard.');
    return true;
  }
  if (s && afterChoice) {
    toast.info('Your changes were already saved up to when you clicked Save; only the later edits were discarded.');
  }
  return false;
}

/**
 * Drop the session without asking. Only for when the user has already chosen
 * to leave (navigation confirmed, signed out) or edit mode was switched off
 * from outside. Returns true if unsaved changes were dropped.
 */
export function abandon(): boolean {
  const wasDirty = isDirty(get(state));
  close();
  return wasDirty;
}

/**
 * The user was signed out. A dirty draft is parked (kept in memory with its
 * undo history and base revision) instead of being dropped; a clean session
 * just ends. Returns true when a draft was parked.
 */
export function park(): boolean {
  const s = get(state);
  close();
  if (!s || !isDirty(s)) return false;
  // A draft restored after signing in starts from an old layout: its move's Undo goes.
  parkedState.set({ ...s, crossMove: undefined });
  return true;
}

/** Throw away a parked draft (asks first). */
export async function discardParked(): Promise<boolean> {
  if (!get(parkedState)) return true;
  const ok = await confirm({
    title: 'Discard kept changes?',
    message: 'The unsaved changes kept from before you were signed out will be lost.',
    confirmText: 'Discard',
    cancelText: 'Keep them',
    confirmStyle: 'danger'
  });
  if (ok) parkedState.set(null);
  return ok;
}

/** Conflict banner: keep editing. The draft and session stay exactly as they are. */
export function keepEditingAfterConflict(): void {
  sessionConflict.set(null);
}

/**
 * Conflict banner: reload (lose my changes). Ends the session, reloads the
 * config, and — if the reload succeeded — starts a fresh session on the
 * reloaded dashboard so editing can continue from the current state.
 */
export async function reloadAfterConflict(): Promise<void> {
  const id = get(state)?.dashboardId;
  close();
  await loadConfig();
  if (get(configError) !== null) {
    toast.error("Couldn't reload the dashboard, so edit mode has been turned off.");
  } else if (id) {
    begin(id); // refuses visibly if it can't start
  }
  if (!get(state)) sessionLostHandler?.();
}

/** Banner (dashboard deleted somewhere else): leave edit mode, dropping the draft the user chose not to keep. */
export function leaveAfterGone(): void {
  close();
  sessionLostHandler?.();
}

/** Thrown when HOPS can't tell whether "Save as a new dashboard" was saved (its answer was lost). */
export class MaybeSavedError extends Error {}

/** The names held before a Save as a new dashboard whose answer was lost: a retry looks for its copy first. */
let unknownSaveAsNew: { draftName: string; namesBefore: Set<string> } | null = null;

const SAVING_AS_NEW = 'Saving your changes as a new dashboard…';

/** A dashboard named `name` or "name (n)" that wasn't there before: what a lost Save as a new dashboard made. */
function madeSince(draftName: string, before: Set<string>): TreeDashboard | undefined {
  const esc = draftName.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const re = new RegExp(`^${esc}( \\(\\d+\\))?$`);
  return (get(layoutDoc)?.dashboards ?? []).find((d): d is TreeDashboard => d.partial !== true && re.test(d.name ?? '') && !before.has(d.name ?? ''));
}

/** The session is done with: ended, the new dashboard said (a sticky message), editing left. */
function endAfterSavedAsNew(name: string, problem: string): null {
  close();
  toast.error(`Your changes were saved as a new dashboard, "${name}", but ${problem}. Find it in Settings › Dashboards.`, 0);
  sessionLostHandler?.();
  return null;
}

/**
 * Banners (deleted somewhere else, or changed somewhere else): save the draft as a NEW dashboard,
 * so the changes are kept (saveDashboardAsNew: the whole draft, as a save sends it, with new ids for
 * everything on it). Its name and address are the draft's, or the next free pair ("Lab (2)" at
 * /lab-2) when they are taken, so the dashboard as it is stored is left alone. While it runs, editing
 * waits ("Saving your changes as a new dashboard…"), so nothing typed meanwhile is lost.
 *
 * Resolves to the new dashboard's name and address once it is held here (the session has ended),
 * or to null when it was saved but can't be opened: that is said in a message that stays, and edit
 * mode is left. Throws with the reason when nothing was saved (session and draft kept), or a
 * MaybeSavedError when HOPS can't tell; a retry after that looks for the copy first, so it never
 * makes a second one blindly.
 */
export async function saveDraftAsNewDashboard(): Promise<{ name: string; path: string } | null> {
  const s = get(state);
  if (!s) throw new Error('there are no changes to save (not editing)');
  const release = holdBusy(SAVING_AS_NEW);
  if (!release) throw new Error(`${get(busyState) ?? 'the editor is busy'} Wait for it to finish`);
  try {
    // A retry after a lost answer: if the earlier attempt did save, take that copy.
    if (unknownSaveAsNew) {
      await loadConfig();
      if (get(configError)) throw new Error(`HOPS couldn't check whether the last try was saved: ${get(configError)}`);
      const earlier = madeSince(unknownSaveAsNew.draftName, unknownSaveAsNew.namesBefore);
      if (earlier) {
        unknownSaveAsNew = null;
        close();
        toast.success(`Found "${earlier.name}", made since your earlier try, which looks like that save, and opened it. Check it has your changes.`);
        return { name: earlier.name, path: earlier.path };
      }
      unknownSaveAsNew = null;
    }
    const draft = get(state)!.draft;
    const namesBefore = new Set((get(layoutDoc)?.dashboards ?? []).map((x) => x.name ?? ''));
    let result;
    try {
      result = await saveDashboardAsNew(draft);
    } catch (e) {
      if (outcomeUnknown(e)) {
        unknownSaveAsNew = { draftName: (draft.name ?? '').trim(), namesBefore };
        const why = e instanceof Error && e.message ? errorReasonShort(e) : 'no answer';
        throw new MaybeSavedError(
          `HOPS couldn't tell whether your changes were saved as a new dashboard (${why}). Check Settings › Dashboards for it before trying again: trying again here looks for it first`
        );
      }
      throw e;
    }
    // From here the new dashboard exists: every outcome is said in a message that stays.
    const { id, name } = result;
    if (result.warning) showSaveWarning(result.warning);
    close();
    if (result.layout) applySavedLayout(result);
    else await loadConfig();
    const made = !get(configError) && (get(layoutDoc)?.dashboards ?? []).find((x) => x.id === id);
    if (!made) return endAfterSavedAsNew(name, `HOPS couldn't open it${get(configError) ? ` (${errorReasonShort(get(configError))})` : ''}`);
    toast.success(`Your changes were saved as a new dashboard, "${name}"`);
    return { name, path: made.path };
  } finally {
    release();
  }
}

/** The in-app "Add to HOPS" page, which an edit session survives (editMode.followRoute too). */
export function isAddPage(url: Pick<URL, 'pathname' | 'origin'>): boolean {
  return url.pathname === '/add' && (typeof location === 'undefined' || url.origin === location.origin);
}

/** The subset of SvelteKit's BeforeNavigate that guardNavigation uses. */
export interface NavigationLike {
  willUnload: boolean;
  to: { url: URL } | null;
  cancel: () => void;
  type?: string;
  delta?: number;
}

/**
 * THE question before what is typed and not saved would be lost: Save / Discard / Stay ('confirm' / 'alternate' /
 * 'cancel'), or Discard / Stay ('confirm' / 'cancel') where nothing can save it. Leaving a page asks it, and so does
 * Settings › Global settings before it reads the settings again over what is typed there.
 */
export function askUnsaved(canSave: boolean): Promise<ConfirmChoice> {
  return confirmChoice(
    canSave
      ? {
          title: 'Unsaved changes',
          message: 'You have unsaved changes. Save keeps them and goes on; Discard throws them away and goes on.',
          confirmText: 'Save',
          confirmStyle: 'primary',
          alternateText: 'Discard',
          alternateStyle: 'danger',
          cancelText: 'Stay'
        }
      : {
          title: 'Unsaved changes',
          message: 'You have unsaved changes. Discard throws them away and goes on.',
          confirmText: 'Discard',
          confirmStyle: 'danger',
          cancelText: 'Stay'
        }
  );
}

/**
 * beforeNavigate guard. With unsaved changes: a page unload (reload, close,
 * external link) is cancelled, which makes the browser ask "leave site?"; an
 * in-app navigation is cancelled and the user asked in the app's own dialog:
 * Save (the toolbar's Save, and the page's own, then navigates via `go` — a
 * failed save stays here with its error and the draft kept), Discard (drops the
 * changes, then navigates) or Stay. A page with unsaved changes and no Save of
 * its own (setPageSave) is offered Discard / Stay only. Returns true when it
 * cancelled the navigation. `toDashboardId` is the destination's dashboard, if any.
 */
export function guardNavigation(
  nav: NavigationLike,
  go: (href: string) => Promise<void>,
  toDashboardId?: string | null
): boolean {
  const page = get(pageUnsaved);
  if (!get(dirty) && !page) return false;
  if (leaving) {
    nav.cancel();
    return true;
  }
  // A navigation the session survives needs no asking: to "Add to HOPS" (/add, which adds into
  // this draft) and back to this session's own dashboard (followRoute keeps the session there).
  // Never when a page also holds unsaved changes: those would be lost by any navigation.
  if (!page && !nav.willUnload && nav.to && (isAddPage(nav.to.url) || (!!toDashboardId && toDashboardId === get(state)?.dashboardId))) {
    return false;
  }
  nav.cancel();
  if (nav.willUnload || !nav.to) return true;
  const url = nav.to.url;
  const href = url.pathname + url.search + url.hash;
  const savePage = page ? pageSave : null;
  // Save is offered only when everything unsaved has a save: the draft has the toolbar's.
  const canSave = !page || savePage !== null;
  void askUnsaved(canSave).then(async (choice) => {
    if (choice === 'cancel') return;
    leaving = true;
    try {
      if (canSave && choice === 'confirm') {
        // The toolbar's Save: a failure (409 conflict, network, refused) says so itself (toast,
        // conflict banner) and keeps the draft, so we stay. An edit made meanwhile is still unsaved.
        if (get(dirty) && ((await save()) !== 'saved' || get(dirty))) return;
        // The page's own Save shows its own error when it doesn't save.
        if (page && savePage && !(await savePage())) return;
      } else if (get(dirty)) {
        // Discard. Only a draft with changes goes: with just the page unsaved, a clean session stays open.
        abandon();
      }
      pageUnsaved.set(false);
      // Back/forward: repeat the same history step rather than pushing a new
      // entry (goto would turn [A, B] + Back into [A, B, A]).
      if (nav.type === 'popstate' && typeof nav.delta === 'number' && nav.delta !== 0) {
        history.go(nav.delta);
        return;
      }
      await go(href);
    } catch (e) {
      // The page is still open with its changes: guard it again.
      pageUnsaved.set(page);
      logError('Navigation', e);
      toast.error("Couldn't open that page. Reload and try again.");
    } finally {
      leaving = false;
    }
  });
  return true;
}

/**
 * beforeunload guard: the native "leave site?" prompt while the live session
 * is dirty OR a draft is parked (signed out) — a reload or tab close would
 * lose either, since drafts live only in memory.
 */
export function guardUnload(e: BeforeUnloadEvent): void {
  if (!get(dirty) && !get(parkedState) && !get(pageUnsaved)) return;
  e.preventDefault();
  e.returnValue = '';
}


/** Tests only: forget the session, any parked draft and the conflict. */
export function resetEditSessionForTests(): void {
  externalSave = null;
  unknownSaveAsNew = null;
  crossUndoInFlight = null;
  busyState.set(null);
  close();
  parkedState.set(null);
  pageUnsaved.set(false);
  pageSave = null;
  leaving = false;
}
