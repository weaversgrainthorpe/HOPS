import { writable, get, type Readable } from 'svelte/store';
import type { LayoutNode } from '$lib/types/layout';
import type { ContainerRef } from '$lib/editor/treeOps';
import { deleteNodes, locate, moveBetween, pasteSnapshot, type Where } from '$lib/editor/treeOps';
import { apply, session, dirty } from './editSession';
import { layoutDoc, findLayoutDashboard } from './config';
import { liveSelection, selectOnly } from './nodeSelection';
import { counted, selectionTargets, theseItems } from '$lib/editor/selection';
import { toast } from './toast';
import {
  documentIds, forgetMovedOutFolders, transferAndRebase, findIn, nodesOf, placementsFor, placementsNear, plain, type Cell
} from '$lib/editor/editorActions';
import type { LayoutDashboard, Placement } from '$lib/types/layout';

// Edit-mode clipboard for tiles and folders (Ctrl+C / Ctrl+X / Ctrl+V and the
// item menu). Held in memory only. Copy keeps a snapshot of the nodes; the
// paste of a copy uses copyNodes (fresh ids, deep), the paste of a cut moves
// the originals (moveNodes on the same dashboard, the transfer endpoint across
// dashboards). Nothing reaches the server except a cross-dashboard paste,
// which is only allowed while the session has no unsaved changes.

export interface NodeClipboard {
  mode: 'copy' | 'cut';
  /** A snapshot taken at Copy/Cut time: later edits to the originals never change a pasted copy. */
  nodes: LayoutNode[];
  sourceDashboardId: string;
}

const state = writable<NodeClipboard | null>(null);
export const nodeClipboard: Readable<NodeClipboard | null> = { subscribe: state.subscribe };

export function clearNodeClipboard(): void {
  state.set(null);
}

/**
 * What Copy / Cut takes: the selection that still exists, minus items inside a selected folder (those
 * go with it), in reading order (selectionTargets) so a paste of many keeps their order.
 */
function topLevelSelection(ids?: string[]): LayoutNode[] {
  const s = get(session);
  if (!s) return [];
  return selectionTargets(s.draft, ids ?? get(liveSelection))
    .map((id) => findIn(s.draft, id))
    .filter((n): n is LayoutNode => !!n);
}

function take(mode: 'copy' | 'cut', ids?: string[]): boolean {
  const s = get(session);
  if (!s) {
    toast.error('Not editing: click Edit first.');
    return false;
  }
  const nodes = topLevelSelection(ids);
  if (nodes.length === 0) {
    toast.info(`Select a tile or folder to ${mode} first.`);
    return false;
  }
  state.set({ mode, nodes: plain(nodes), sourceDashboardId: s.dashboardId });
  const what =
    nodes.length === 1
      ? `"${nodes[0].name || 'Untitled'}"`
      : counted(nodes.filter((n) => n.kind !== 'folder').length, nodes.filter((n) => n.kind === 'folder').length);
  toast.info(mode === 'copy' ? `Copied ${what}` : `Cut ${what} — paste to move ${nodes.length === 1 ? 'it' : 'them'}`);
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
function folderIndex(d: LayoutDashboard, to: ContainerRef, after: string | undefined, sources: string[]): number {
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
function tabPlaces(d: LayoutDashboard, to: ContainerRef, nodes: LayoutNode[], cell?: Cell, after?: string): Placement[] {
  if (after !== undefined) {
    const loc = locate(d, after);
    const n = findIn(d, after);
    if (loc && n && loc.tabId === to.tabId && loc.folderChain.length === 0 && n.placement) return placementsNear(d, to, nodes, n.placement);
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
    toast.error('Not editing: click Edit first.');
    return false;
  }
  const clip = get(state);
  if (!clip || clip.nodes.length === 0) {
    toast.info('Nothing to paste: copy or cut a tile or folder first.');
    return false;
  }
  const ids = clip.nodes.map((n) => n.id);
  if (clip.sourceDashboardId !== s.dashboardId) return pasteAcross(clip, ids, to);

  if (clip.mode === 'copy') {
    // Clones of the snapshot, with fresh ids: works even if the originals were edited or deleted since.
    let newIds: string[] = [];
    const ok = apply(ids.length === 1 ? 'Paste' : `Paste ${ids.length} items`, (d) => {
      const where: Where = to.folderId !== undefined ? folderIndex(d, to, after, ids) : tabPlaces(d, to, clip.nodes, cell, after);
      const r = pasteSnapshot(d, clip.nodes, to, where, documentIds());
      newIds = r.newIds;
      return r.dashboard;
    });
    if (ok) selectOnly(newIds);
    return ok;
  }

  if (ids.some((id) => !locate(s.draft, id))) {
    toast.error('The cut items are no longer on this dashboard, so there is nothing to move.');
    return false;
  }
  const ok = apply(ids.length === 1 ? 'Move' : `Move ${ids.length} items`, (d) => {
    const nodes = nodesOf(d, ids);
    // The moved items vacate their own cells (and places in the order) before the new ones are chosen.
    const vacated = deleteNodes(d, ids);
    const where: Where = to.folderId !== undefined ? folderIndex(vacated, to, after, []) : tabPlaces(vacated, to, nodes, cell, after);
    return moveBetween(d, ids, to, where);
  });
  if (ok) {
    state.set(null);
    forgetMovedOutFolders(s.draft, ids, to); // a sub-folder pasted onto a tab is minimised
    selectOnly(ids);
  }
  return ok;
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
    toast.error("The dashboard these items came from is no longer available, so they can't be pasted.");
    return false;
  }
  const ok = await transferAndRebase(
    {
      mode: clip.mode === 'copy' ? 'copy' : 'move',
      sourceId: clip.sourceDashboardId,
      sourceRevision: source.revision,
      nodeIds: ids,
      targetId: s.dashboardId,
      targetRevision: s.baseRevision,
      // Onto a tab: below everything already on it (the same rule for every move or copy between dashboards).
      target: to.folderId ? { tabId: to.tabId, folderId: to.folderId } : { tabId: to.tabId, atEnd: true }
    },
    `${clip.mode === 'copy' ? 'Copied' : 'Moved'} ${theseItems(clip.nodes)} from ‘${source.name || 'another dashboard'}’ and saved${clip.mode === 'copy' ? '' : ' both dashboards'}.`,
    'Paste failed',
    // A cut pasted here is a move: Undo puts it back on its dashboard while that is safe, and the
    // pasted items are selected (a copy's items get new ids on the server, so they can't be).
    clip.mode === 'cut' ? { undoable: true, reselect: ids } : {}
  );
  if (ok && clip.mode === 'cut') state.set(null);
  return ok;
}
