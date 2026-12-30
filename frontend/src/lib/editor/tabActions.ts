/**
 * What the ticked row and the tab menu do to ticked tabs (Task 18): Duplicate, Delete and Move or
 * copy to…, on one tab or several. Each draft change is ONE apply(), so one Undo restores it; a move
 * or copy to another dashboard is saved on both at once (the transfer endpoint), as for items.
 */
import { get } from 'svelte/store';
import type { FolderPart, TreeDashboard, TreeItem, TreeTab } from '#lib/types/layout.ts';
import { apply, beingEditedRefusal, dirty, refusedWhileBusy, session, undoToast } from '#lib/stores/editSession.ts';
import { findLayoutDashboard, layoutDoc } from '#lib/stores/config.ts';
import { clearTabSelection, liveTabSelection, selectTabsOnly } from '#lib/stores/nodeSelection.ts';
import { confirm } from '#lib/stores/confirmModal.ts';
import { toast } from '#lib/stores/toast.ts';
import { showNewTabs } from './showCopies';
import { TreeOpError, duplicateTab, type GrownCopy } from './treeOps';
import { sayGrownCopies } from './grownCopies';
import { counted } from './selection';
import { boundsProblem } from './bounds';
import { currentDraft, documentIds, transferAndRebase } from './editorActions';
import { NOT_EDITING } from '#lib/editor/editWords.ts';
import { countWords, formatCount } from '#lib/utils/formatCount.ts';
import { named } from '#lib/utils/untitled.ts';

/** How many names a confirm lists before "and N more" (as for items). */
const NAMES_SHOWN = 5;

const kids = (f: FolderPart | undefined): TreeItem[] => (Array.isArray(f?.items) ? f!.items : []);
const tabName = (t: { name?: string } | undefined) => named(t?.name);

/** These tabs of `d`, in the tab strip's order (ids not in `d` are dropped). */
export function tabsOf(d: TreeDashboard, ids: string[]): TreeTab[] {
  const want = new Set(ids);
  return d.tabs.filter((t) => want.has(t.id));
}

/** "the tab "Main"", "the 3 tabs" (the messages' words for what moved). */
export function theseTabs(tabs: { name?: string }[]): string {
  if (tabs.length === 1) return `the tab "${tabName(tabs[0])}"`;
  return tabs.length === 0 ? 'the tabs' : `the ${formatCount(tabs.length)} tabs`;
}

/** Every tile and folder on these tabs, at any depth. */
export function heldOnTabs(tabs: TreeTab[]): { tiles: number; folders: number } {
  let tiles = 0;
  let folders = 0;
  const walk = (list: TreeItem[]) => {
    for (const n of list) {
      if (!n) continue;
      if (n.kind === 'folder') {
        folders++;
        walk(kids(n.folder));
      } else tiles++;
    }
  };
  for (const t of tabs) walk((t.items ?? []));
  return { tiles, folders };
}

/** THE rule, and what every refusal says: a dashboard keeps at least one tab. */
export function allTabsReason(total: number): string {
  return total === 1
    ? 'A dashboard needs at least one tab, and this is its only one.'
    : `A dashboard needs at least one tab: these are all ${formatCount(total)} of its tabs. Untick one to keep it.`;
}

/** Delete's label for ticked tabs: "Delete" for one, "Delete 3 tabs" for several (as for items). */
export function deleteTabsLabel(n: number): string {
  return n <= 1 ? 'Delete' : `Delete ${countWords(n, 'tab')}`;
}

/**
 * The one confirm a Delete of tabs asks (pure): it names them (up to NAMES_SHOWN, then "and N
 * more") and counts what is on them, at any depth ("3 tabs, with 24 tiles and 5 folders").
 */
export function describeTabDelete(d: TreeDashboard, ids: string[]): { title: string; message: string; confirmText: string } {
  const tabs = tabsOf(d, ids);
  if (tabs.length === 0) throw new TreeOpError('Those tabs no longer exist.');
  const n = tabs.length;
  const names = tabs.slice(0, NAMES_SHOWN).map((t) => `"${tabName(t)}"`);
  const more = n - names.length;
  const held = heldOnTabs(tabs);
  const inside = counted(held.tiles, held.folders);
  // One tab: "Main" holds 3 tiles. Several: "Main", "Two": 2 tabs, with 6 tiles and 2 folders.
  const what = n === 1
    ? `It ${inside ? `holds ${inside}` : 'is empty'}`
    : `${names.join(', ')}${more > 0 ? ` and ${formatCount(more)} more` : ''}: ${countWords(n, 'tab')}, ${inside ? `with ${inside}` : 'all empty'}`;
  return {
    title: n === 1 ? `Delete ${names[0]}?` : `Delete these ${countWords(n, 'tab')}?`,
    message: `${what}. You can undo this (Ctrl+Z) until you leave edit mode.`,
    confirmText: n === 1 ? 'Delete' : `Delete ${countWords(n, 'tab')}`
  };
}

/** These tabs are all ticked right now (then a Duplicate ticks its copies, and an Undo re-ticks them). */
function allTicked(ids: string[]): boolean {
  const ticked = get(liveTabSelection);
  return ids.length > 0 && ids.every((id) => ticked.includes(id));
}

/**
 * Delete these tabs after one confirm, as one undo step (its Undo brings them back, ticked again when
 * they were ticked, one tab or several). Every tab
 * of the dashboard is refused, saying why (a dashboard keeps at least one tab). Nothing left to
 * delete is said. Returns true when they were deleted.
 */
export async function deleteTabs(ids: string[], opts: { keepTicks?: boolean } = {}): Promise<boolean> {
  const d = currentDraft();
  if (!d) {
    toast.error(NOT_EDITING);
    return false;
  }
  const tabs = tabsOf(d, ids);
  if (tabs.length === 0) {
    toast.error(ids.length > 0 ? 'Those tabs no longer exist.' : 'No tab is selected, so there is nothing to delete.');
    return false;
  }
  if (tabs.length >= d.tabs.length) {
    toast.error(`Not deleted: ${allTabsReason(d.tabs.length)}`);
    return false;
  }
  if (refusedWhileBusy()) return false;
  const ok = await confirm({ ...describeTabDelete(d, ids), cancelText: 'Cancel', confirmStyle: 'danger' });
  if (!ok) return false;
  const gone = new Set(tabs.map((t) => t.id));
  const wereTicked = allTicked([...gone]);
  const before = currentDraft();
  const done = apply(tabs.length === 1 ? 'Delete tab' : `Delete ${countWords(tabs.length, 'tab')}`, (dd) => {
    const left = dd.tabs.filter((t) => !gone.has(t.id));
    if (left.length === dd.tabs.length) throw new TreeOpError('Those tabs no longer exist.');
    if (left.length === 0) throw new TreeOpError(`Not deleted: ${allTabsReason(dd.tabs.length)}`);
    return { ...dd, tabs: left };
  }, wereTicked ? { retickOnUndo: [...gone] } : {});
  if (!done) return false;
  // keepTicks: an unticked tab deleted from its own section of the menu beside the ticked tabs (Task 130): they stay.
  if (!opts.keepTicks) clearTabSelection();
  if (before && currentDraft() !== before) {
    undoToast(tabs.length === 1 ? `Deleted ${theseTabs(tabs)}.` : `Deleted ${countWords(tabs.length, 'tab')}.`, before);
  }
  return true;
}

/**
 * THE Duplicate for tabs (the bar, the tab menu, the tab dialog, and Copy to this dashboard in the
 * Move or copy dialog): as one undo step, each copy goes at the end of the tab strip, named
 * "<name> (Copy)", with new ids. The first copy is shown, and a message with Undo says so. When the
 * tabs were ticked, the copies are ticked instead. Returns the copies' ids (empty: nothing was made;
 * said).
 */
export function duplicateTabs(ids: string[]): string[] {
  const d = currentDraft();
  if (!d) {
    toast.error(NOT_EDITING);
    return [];
  }
  const tabs = tabsOf(d, ids);
  if (tabs.length === 0) {
    toast.error(ids.length > 0 ? 'Those tabs no longer exist.' : 'No tab is selected, so there is nothing to duplicate.');
    return [];
  }
  const copies: string[] = [];
  let grown: GrownCopy[] = [];
  const tickCopies = allTicked(tabs.map((t) => t.id));
  const before = d;
  // A refusal (too many tabs or items for one dashboard) is said by apply with its reason.
  const done = apply(tabs.length === 1 ? 'Duplicate tab' : `Duplicate ${countWords(tabs.length, 'tab')}`, (dd) => {
    copies.length = 0;
    grown = [];
    const used = documentIds();
    let next = dd;
    for (const t of tabs) {
      const r = duplicateTab(next, t.id, used);
      used.add(r.tabId);
      copies.push(r.tabId);
      grown.push(...r.grown);
      next = r.dashboard;
    }
    return next;
  });
  if (!done || copies.length === 0) return [];
  sayGrownCopies(grown);
  if (tickCopies) selectTabsOnly(copies);
  // The first copy is shown, its tab focused, and every copy's tab marked briefly (Task 31).
  showNewTabs(d.id, copies);
  undoToast(
    tabs.length === 1
      ? `Duplicated ${theseTabs(tabs)}: the copy is at the end of the tab strip.`
      : `Duplicated ${countWords(tabs.length, 'tab')}: the copies are at the end of the tab strip.`,
    before
  );
  return copies;
}

/** `d` with copies of `tabs` (fresh ids) added at the end of its tab strip, for a size check (pure). */
function withTabsAdded(d: TreeDashboard, tabs: TreeTab[]): TreeDashboard {
  return { ...d, tabs: [...d.tabs, ...tabs] };
}

/**
 * Why `target` could not take these tabs at the end of its tab strip (pure): the limits a save checks
 * (tabs per dashboard, items per dashboard), or null. A dashboard other than the one being edited
 * (`named`) is said by name. The server still decides.
 */
export function tabLandingProblem(target: TreeDashboard, tabs: TreeTab[], opts: { named?: boolean } = {}): string | null {
  const problem = boundsProblem(target, withTabsAdded(target, tabs));
  if (!problem || !opts.named) return problem;
  const name = `"${named(target.name)}"`;
  return problem.replace('on this dashboard', `on ${name}`).replace(/^That would make (\d+) tabs;/, `That would make $1 tabs on ${name};`);
}

/** What a move or copy to another dashboard needs first, while the draft has unsaved changes. */
const SAVE_FIRST_REASON = 'Save your changes first: moving or copying to another dashboard saves both dashboards straight away.';

/**
 * Copy these tabs to the end of THIS dashboard's tab strip (the Move or copy dialog's Copy on this
 * dashboard): the same as Duplicate, one undo step. `onDone` runs after (a dialog closes there).
 */
export function copyTabsHere(ids: string[], opts: { onDone?: () => void } = {}): boolean {
  if (duplicateTabs(ids).length === 0) return false;
  sayAfter(opts.onDone);
  return true;
}

/** Run `fn` after a change is done: a throw is said, never swallowed (the change itself stands). */
function sayAfter(fn: (() => void) | undefined): void {
  try {
    fn?.();
  } catch (e) {
    console.error("Couldn't close", e);
    toast.error('Done, but HOPS couldn\'t tidy the page afterwards. Reload the page.');
  }
}

/**
 * Move or copy these tabs to the end of ANOTHER dashboard's tab strip, saved on both dashboards at
 * once (or neither), with the same checks as items: only while the draft has no unsaved changes, not
 * to a dashboard being edited elsewhere, not past its size limits, and a move never leaves this
 * dashboard without a tab. The server checks again (revisions, edit lease, limits). Copies get fresh
 * ids. A move's message offers Undo (while that is safe). Failures are always said.
 */
let transferring = false;
export async function transferTabs(
  ids: string[], mode: 'move' | 'copy', targetId: string, opts: { onDone?: () => void } = {}
): Promise<boolean> {
  if (transferring) {
    toast.info('A move or copy to another dashboard is already under way. Wait for it to finish.');
    return false;
  }
  transferring = true;
  try {
    return await transferTabsNow(ids, mode, targetId, opts);
  } finally {
    transferring = false;
  }
}

async function transferTabsNow(
  ids: string[], mode: 'move' | 'copy', targetId: string, opts: { onDone?: () => void }
): Promise<boolean> {
  const s = get(session);
  if (!s) {
    toast.error(NOT_EDITING);
    return false;
  }
  const verb = mode === 'move' ? 'move' : 'copy';
  if (get(dirty)) {
    toast.error(SAVE_FIRST_REASON);
    return false;
  }
  if (targetId === s.dashboardId) {
    toast.error(mode === 'move'
      ? 'The tabs are already on this dashboard: choose another dashboard to move them to.'
      : 'That is this dashboard: use Copy there from the Move or copy dialog, or Duplicate.');
    return false;
  }
  const d = s.draft;
  const tabs = tabsOf(d, ids);
  if (tabs.length === 0) {
    toast.error(ids.length > 0 ? 'Those tabs no longer exist.' : `No tab is selected, so there is nothing to ${verb}.`);
    return false;
  }
  const what = theseTabs(tabs);
  const nothing = mode === 'move' ? 'Nothing was moved.' : 'Nothing was copied.';
  if (mode === 'move' && tabs.length >= d.tabs.length) {
    toast.error(`Can't move ${what}: ${allTabsReason(d.tabs.length)} ${nothing}`);
    return false;
  }
  const target = findLayoutDashboard(targetId, get(layoutDoc));
  if (!target || target.partial === true || !Array.isArray(target.tabs) || typeof target.revision !== 'number') {
    toast.error(`That dashboard is no longer available, so ${what} stayed here. Reload the page, then try again.`);
    return false;
  }
  const name = named(target.name);
  // The shared rule: a dashboard with an edit session or unsaved draft open elsewhere takes no write.
  const editing = beingEditedRefusal(targetId, name, mode === 'move' ? 'Not moved' : 'Not copied', `${verb} ${what} there`);
  if (editing) {
    toast.error(editing);
    return false;
  }
  const problem = tabLandingProblem(target, tabs, { named: true });
  if (problem) {
    toast.error(`Can't ${verb} ${what} to "${name}": ${problem} ${nothing}`);
    return false;
  }
  const tabIds = tabs.map((t) => t.id);
  const ok = await transferAndRebase(
    {
      mode,
      sourceId: s.dashboardId,
      sourceRevision: s.baseRevision,
      nodeIds: [],
      tabIds,
      targetId,
      targetRevision: target.revision,
      target: { tabId: '' }
    },
    mode === 'move'
      ? `Moved ${what} to "${name}" (at the end of its tabs) and saved both dashboards.`
      : `Copied ${what} to "${name}" (at the end of its tabs) and saved.`,
    `Couldn't ${verb} ${what} to "${name}"; ${nothing.toLowerCase().replace(/\.$/, '')}`,
    { undoable: mode === 'move' }
  );
  if (ok) {
    if (mode === 'move') clearTabSelection();
    sayAfter(opts.onDone);
  }
  return ok;
}

/** Ctrl+C / Ctrl+X with tabs ticked: the clipboard is for tiles and folders (never a silent no-op). */
export const TABS_NO_CLIPBOARD =
  'Cut and Copy are for tiles and folders. To move or copy tabs, use Move or copy to… in the ticked row of the editing bar at the bottom.';
