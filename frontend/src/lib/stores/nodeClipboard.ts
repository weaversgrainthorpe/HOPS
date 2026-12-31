import { derived, writable, get, type Readable } from 'svelte/store';
import type { TreeItem } from '#lib/types/layout.ts';
import type { ContainerRef } from '#lib/editor/treeOps.ts';
import { deleteNodes, locate, moveBetween, pasteSnapshot, type Where, type GrownCopy } from '#lib/editor/treeOps.ts';
import { sayGrownCopies } from '#lib/editor/grownCopies.ts';
import { apply, session, dirty, undoToast } from './editSession';
import { layoutDoc, findLayoutDashboard } from './config';
import { clearSelection, liveSelection, selectOnly } from './nodeSelection';
import { counted, countedIds, selectionTargets, theseItems } from '#lib/editor/selection.ts';
import { toast } from './toast';
import { showNewCopies, showSafely } from '#lib/editor/showCopies.ts';
import {
  documentIds, forgetMovedOutFolders, transferAndRebase, findIn, nodesOf, placementsFor, placementsNear, plain, type Cell
} from '#lib/editor/editorActions.ts';
import type { TreeDashboard, GridBox } from '#lib/types/layout.ts';
import { NOT_EDITING } from '#lib/editor/editWords.ts';
import { boxOf, isPlaced } from '#lib/layout/geometry.ts';
import { formatCount } from '#lib/utils/formatCount.ts';
import { named } from '#lib/utils/untitled.ts';

// Edit-mode clipboard for tiles and folders (Ctrl+C / Ctrl+X / Ctrl+V and the
// item menu). Held in memory only. Copy keeps a snapshot of the nodes. On the
// same dashboard the paste of a copy is made from it (fresh ids, deep) and the
// paste of a cut moves the originals; the paste of a copy on another dashboard
// goes through the transfer endpoint. Nothing reaches the server except that
// one, which is only allowed while the session has no unsaved changes.

export interface NodeClipboard {
  mode: 'copy' | 'cut';
  /**
   * A snapshot taken at Copy/Cut time. A paste on the SAME dashboard is made from it, so later edits to the
   * originals never change it. A paste of a copy on ANOTHER dashboard sends only the ids: HOPS copies what is
   * saved there at that moment (pasteAcross).
   */
  nodes: TreeItem[];
  sourceDashboardId: string;
}

const state = writable<NodeClipboard | null>(null);
export const nodeClipboard: Readable<NodeClipboard | null> = { subscribe: state.subscribe };

export function clearNodeClipboard(): void {
  state.set(null);
}

// A pending cut ends when edit mode ends (Save, Discard, the toggle, a dashboard change, a lost session):
// the items return to normal, with no message, because nothing moved. Moving them to another dashboard is
// what Move or copy to… is for. A COPY stays: pasting it on another dashboard is fine (pasteAcross).
session.subscribe((s) => {
  if (s === null && get(state)?.mode === 'cut') state.set(null);
});

/**
 * The items waiting to be moved by a paste (a Cut not yet pasted or cancelled): they are drawn dimmed with
 * a dashed edge (app.css [data-cut]) until then. Empty after a Copy.
 */
export const cutIds: Readable<ReadonlySet<string>> = derived(state, (c) =>
  c?.mode === 'cut' ? new Set(c.nodes.map((n) => n.id)) : new Set<string>()
);

/** What a cut (or copy) holds, in HOPS words ("2 tiles", "1 tile and 1 folder"). */
export function cutWhat(c: NodeClipboard): string {
  const folders = c.nodes.filter((n) => n.kind === 'folder').length;
  return counted(c.nodes.length - folders, folders);
}

/**
 * Cancel a pending cut (Escape with nothing ticked, or the bar's Cancel): the items stay where they were
 * and lose their cut look. Says so. False when there was no cut to cancel.
 */
export function cancelCut(): boolean {
  const c = get(state);
  if (c?.mode !== 'cut') return false;
  state.set(null);
  toast.info(`Cut cancelled: ${theseItems(c.nodes)} stay${c.nodes.length === 1 ? 's' : ''} where ${c.nodes.length === 1 ? 'it was' : 'they were'}`);
  return true;
}

/**
 * What Copy / Cut takes: the selection that still exists, minus items inside a selected folder (those
 * go with it), in reading order (selectionTargets) so a paste of many keeps their order.
 */
function topLevelSelection(ids?: string[]): TreeItem[] {
  const s = get(session);
  if (!s) return [];
  return selectionTargets(s.draft, ids ?? get(liveSelection))
    .map((id) => findIn(s.draft, id))
    .filter((n): n is TreeItem => !!n);
}

function take(mode: 'copy' | 'cut', ids?: string[]): boolean {
  const s = get(session);
  if (!s) {
    toast.error(NOT_EDITING);
    return false;
  }
  const nodes = topLevelSelection(ids);
  if (nodes.length === 0) {
    toast.info(`Tick a tile or folder to ${mode} first.`);
    return false;
  }
  state.set({ mode, nodes: plain(nodes), sourceDashboardId: s.dashboardId });
  if (mode === 'cut') {
    // The ticks clear: the cut items are drawn dimmed with a dashed edge, and the ticked row says
    // where to paste them (right-click there and Paste, or Ctrl+V on the tab), with Cancel (Escape).
    clearSelection();
    return true;
  }
  const what =
    nodes.length === 1
      ? `"${named(nodes[0].name)}"`
      : counted(nodes.filter((n) => n.kind !== 'folder').length, nodes.filter((n) => n.kind === 'folder').length);
  toast.info(`Copied ${what}`);
  return true;
}

/** Copy `ids` (default: the selection) to the HOPS clipboard. */
export function copySelection(ids?: string[]): boolean {
  return take('copy', ids);
}

/** Cut `ids` (default: the selection): a paste moves them. */
export function cutSelection(ids?: string[]): boolean {
  return take('cut', ids);
}

/**
 * Where pasted items go in a folder (an ordered list): right after `after` when it is in that
 * folder (the item the paste was asked on), else right after the copied source when it is there,
 * else at the end.
 */
function folderIndex(d: TreeDashboard, to: ContainerRef, after: string | undefined, sources: string[]): number {
  for (const id of [after, ...[...sources].reverse()]) {
    if (id === undefined) continue;
    const loc = locate(d, id);
    if (loc && loc.tabId === to.tabId && loc.folderChain[loc.folderChain.length - 1] === to.folderId) return loc.index + 1;
  }
  return Number.MAX_SAFE_INTEGER;
}

/**
 * Where pasted items go on tab `to` (pure): beside `after` when it is an item on that tab (the
 * nearest free cells to it: placementsNear), else the first at `cell` when free there and the rest
 * at the first free cells.
 */
function tabPlaces(d: TreeDashboard, to: ContainerRef, nodes: TreeItem[], cell?: Cell, after?: string): GridBox[] {
  if (after !== undefined) {
    const loc = locate(d, after);
    const n = findIn(d, after);
    if (loc && n && loc.tabId === to.tabId && loc.folderChain.length === 0 && isPlaced(n)) return placementsNear(d, to, nodes, boxOf(n));
  }
  return placementsFor(d, to, nodes, cell);
}

/**
 * Paste into a container (the tab root or a folder). On a tab: beside `after` (the item Paste was
 * asked on) when it is on that tab, else the first item at `cell` when it is free there, the rest at
 * the first free cells (tabPlaces); in a folder after `after` / the source (folderIndex). Across dashboards: the transfer endpoint, refused with a toast while this session
 * has unsaved changes.
 */
export async function pasteInto(to: ContainerRef, cell?: Cell, after?: string): Promise<boolean> {
  const s = get(session);
  if (!s) {
    toast.error(NOT_EDITING);
    return false;
  }
  const clip = get(state);
  if (!clip || clip.nodes.length === 0) {
    toast.info('Nothing to paste: copy or cut a tile or folder first.');
    return false;
  }
  let ids = clip.nodes.map((n) => n.id);
  // Only a copy can come from another dashboard: a cut ends with its edit session (the subscription above).
  if (clip.sourceDashboardId !== s.dashboardId) return pasteAcross(clip, ids, to);

  if (clip.mode === 'copy') {
    // Clones of the snapshot, with fresh ids: works even if the originals were edited or deleted since.
    let newIds: string[] = [];
    let grown: GrownCopy[] = [];
    const before = s.draft;
    const ok = apply(ids.length === 1 ? 'Paste' : `Paste ${formatCount(ids.length)} tiles and folders`, (d) => {
      const where: Where = to.folderId !== undefined ? folderIndex(d, to, after, ids) : tabPlaces(d, to, clip.nodes, cell, after);
      const r = pasteSnapshot(d, clip.nodes, to, where, documentIds());
      newIds = r.newIds;
      grown = r.grown;
      return r.dashboard;
    });
    if (ok && currentDraftIs(before)) return true; // nothing changed (no undo step): nothing to say
    if (ok) {
      sayGrownCopies(grown);
      selectOnly(newIds);
      undoToast(`Pasted ${cutWhat(clip)} here.`, before);
      // Take you to the copies (Task 31): scrolled to only when not fully in view, focused, marked.
      showSafely(() => {
        const now = get(session)?.draft;
        if (now) showNewCopies(now, newIds);
      });
    }
    return ok;
  }

  // What is left of the cut moves: one of the cut tiles may have been deleted since.
  const left = clip.nodes.filter((n) => locate(s.draft, n.id));
  ids = left.map((n) => n.id);
  if (left.length === 0) {
    toast.error('The tiles and folders you cut are no longer on this dashboard, so there is nothing to move.');
    return false;
  }
  const before = s.draft;
  const ok = apply(ids.length === 1 ? 'Move' : `Move ${countedIds(s.draft, ids)}`, (d) => {
    const nodes = nodesOf(d, ids);
    // The moved items vacate their own cells (and places in the order) before the new ones are chosen.
    const vacated = deleteNodes(d, ids);
    const where: Where = to.folderId !== undefined ? folderIndex(vacated, to, after, []) : tabPlaces(vacated, to, nodes, cell, after);
    const moved = moveBetween(d, ids, to, where);
    // Back where they were (pasted onto their own place): no step to undo, and it is said (review fix 6).
    return JSON.stringify(moved) === JSON.stringify(d) ? d : moved;
  });
  if (ok && currentDraftIs(before)) {
    // Pasted where they already are: nothing moved. Said, and the cut stays waiting (review fix 6).
    const one = left.length === 1;
    toast.info(`Nothing moved: ${theseItems(left)} ${one ? 'is' : 'are'} already here. Paste somewhere else, or press Escape to cancel the cut.`);
    return true;
  }
  if (ok) {
    state.set(null);
    forgetMovedOutFolders(s.draft, ids, to); // a sub-folder pasted onto a tab is minimised
    selectOnly(ids);
    undoToast(`Moved ${cutWhat({ ...clip, nodes: left })} here.`, before); // said, with Undo (never a silent move)
  }
  return ok;
}

/** The session's draft is still `d` (an apply that changed nothing makes no undo step). */
function currentDraftIs(d: TreeDashboard): boolean {
  return get(session)?.draft === d;
}

async function pasteAcross(clip: NodeClipboard, ids: string[], to: ContainerRef): Promise<boolean> {
  const s = get(session)!;
  if (get(dirty)) {
    toast.error(
      'Save or discard your changes first: pasting from another dashboard saves both dashboards straight away.'
    );
    return false;
  }
  const source = findLayoutDashboard(clip.sourceDashboardId, get(layoutDoc));
  if (!source || typeof source.revision !== 'number') {
    toast.error("The dashboard these tiles and folders came from is no longer on HOPS, so they can't be pasted.");
    return false;
  }
  const gone = clip.nodes.filter((n) => !locate(source, n.id));
  if (gone.length > 0) {
    const what = gone.length === 1 ? `"${named(gone[0].name)}" is` : `${cutWhat({ ...clip, nodes: gone })} you copied are`;
    const from = `"${named(source.name)}"`;
    toast.error(
      `Couldn't paste: ${what} no longer on ${from}. On another dashboard, HOPS pastes what is saved on ${from} now. Open ${from}, click the pencil in the top bar, copy what you want again, then paste it here.`,
      0
    );
    return false;
  }
  const ok = await transferAndRebase(
    {
      mode: 'copy',
      sourceId: clip.sourceDashboardId,
      sourceRevision: source.revision,
      nodeIds: ids,
      targetId: s.dashboardId,
      targetRevision: s.baseRevision,
      // Onto a tab: below everything already on it (the same rule for every move or copy between dashboards).
      target: to.folderId ? { tabId: to.tabId, folderId: to.folderId } : { tabId: to.tabId, atEnd: true }
    },
    `Copied ${theseItems(clip.nodes)} from "${named(source.name)}" and saved.`,
    "Couldn't paste",
    {}
  );
  return ok;
}
