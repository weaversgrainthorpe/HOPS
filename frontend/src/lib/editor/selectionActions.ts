/**
 * What the ticked row does to the ticked items. Each action is ONE apply() on the session draft,
 * so one Undo restores everything it changed. A ticked folder carries its contents: an item inside
 * a ticked folder is acted on once, through the folder (selectionTargets).
 */
import type { FolderPart, ItemSize, TreeDashboard, TreeItem, GridBox, TileItem } from '#lib/types/layout.ts';
import { apply, beingEditedRefusal, dirty, refusedWhileBusy, session, undoToast } from '#lib/stores/editSession.ts';
import { findLayoutDashboard, layoutDoc } from '#lib/stores/config.ts';
import { errorReasonShort } from '#lib/utils/errors.ts';
import { IF_IT_KEEPS_HAPPENING } from '#lib/utils/reportWhere.ts';
import { boundsProblem } from './bounds';
import { get } from 'svelte/store';
import { clearSelection, selectOnly, selectTabsOnly, selectionInDraft, selectionNotice, showTabKeepingSelection } from '#lib/stores/nodeSelection.ts';
import { openChildOf } from '#lib/stores/openInPlace.ts';
import { confirm } from '#lib/stores/confirmModal.ts';
import { toast } from '#lib/stores/toast.ts';
import { tick } from 'svelte';
import {
  TreeOpError, deleteNodes, fitFolderMinimum, groupIntoNewFolder, locate, placeNode, resolveContainer, updateNode,
  type ContainerRef
} from './treeOps';
import {
  containerOfNode, currentDraft, documentIds, findIn, moveOrCopyTo, placeName, sizeTarget, transferAndRebase
} from './editorActions';
import { copySelection, cutSelection, pasteInto, type NodeClipboard } from '#lib/stores/nodeClipboard.ts';
import { canvasStacked, openDialog } from './editorUi';
import { fitReason, fitToContents } from './resize';
import { ITEM_SIZES, SIZE_LABELS, boxOf, isPlaced, isRenderable } from '#lib/layout/geometry.ts';
import { isCheckableTile, tileSetting } from './statusChecks';
import { itemSizingOf } from '#lib/layout/inPlace.ts';
import { freshStatusBaseFor, settledStatusBase } from '#lib/stores/statusCheckBase.ts';
import { findBlocked } from './blockedStatusChecks';
import { counted, countedIds, heldBy, inReadingOrder, selectionTargets, theseItems, tilesReached } from './selection';
import { allTabsReason, deleteTabs, deleteTabsLabel, duplicateTabs, tabsOf } from './tabActions';
import { NOT_EDITING } from '#lib/editor/editWords.ts';
import { countWords, formatCount } from '#lib/utils/formatCount.ts';
import { named } from '#lib/utils/untitled.ts';

/** How many names a confirm lists before "and N more". */
export const NAMES_SHOWN = 5;

/**
 * The delete's message (R7; Task 5.A8c, S3): what went, by name, as its question named it: `Deleted "Albums".`, or
 * `Deleted 2 tiles and 1 folder: "A", "B" and "C".` (up to NAMES_SHOWN names, then "and N more").
 */
export function deletedWords(nodes: TreeItem[]): string {
  if (nodes.length === 1) return `Deleted "${named(nodes[0].name)}".`;
  const folders = nodes.filter((n) => n.kind === 'folder').length;
  const names = nodes.slice(0, NAMES_SHOWN).map((n) => `"${named(n.name)}"`);
  const more = nodes.length - names.length;
  const list = more > 0 ? `${names.join(', ')} and ${formatCount(more)} more` : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`;
  return `Deleted ${counted(nodes.length - folders, folders)}: ${list}.`;
}


export { counted };

const kids = (f: FolderPart | undefined): TreeItem[] => (Array.isArray(f?.items) ? f!.items : []);

/**
 * The one confirm a group Delete asks (pure). It names what goes, in reading order: the items acted
 * on (an item inside a ticked folder goes with it and is not counted again), up to NAMES_SHOWN names
 * then "and N more", and how much the folders hold. None of `ids` in `d`: a TreeOpError.
 */
export function describeDelete(d: TreeDashboard, ids: string[], tickedInside = 0): { title: string; message: string; confirmText: string } {
  const nodes = selectionTargets(d, ids)
    .map((id) => findIn(d, id))
    .filter((n): n is TreeItem => !!n);
  if (nodes.length === 0) throw new TreeOpError('Those tiles and folders are no longer on this dashboard.');
  const folders = nodes.filter((n) => n.kind === 'folder');
  const tiles = nodes.length - folders.length;
  const what = counted(tiles, folders.length);

  let title: string;
  // One thing: the question names it (as every delete question does); its name isn't repeated below.
  if (nodes.length === 1) title = `Delete "${named(nodes[0].name)}"?`;
  else if (tiles === 0 || folders.length === 0) title = `Delete these ${what}?`;
  else title = `Delete ${what}?`;

  const names = nodes.slice(0, NAMES_SHOWN).map((n) => named(n.name));
  const more = nodes.length - names.length;
  const parts = nodes.length === 1 ? [] : [names.join(', ') + (more > 0 ? ` and ${formatCount(more)} more` : '') + '.'];
  if (folders.length > 0) {
    const held = heldBy(folders);
    const one = folders.length === 1;
    const inside = counted(held.tiles, held.folders);
    parts.push(
      inside
        ? `The ${one ? 'folder holds' : 'folders hold'} ${inside}.`
        : `The ${one ? 'folder is' : 'folders are'} empty.`
    );
    // Ticked items inside an unticked folder go with it (the menu beside the ticks: review N4): say so.
    if (tickedInside > 0) parts.push(`${tickedInside} of them ${tickedInside === 1 ? 'is' : 'are'} ticked.`);
  }
  parts.push('You can undo this (Ctrl+Z) until you leave edit mode.');

  return {
    title,
    message: parts.join(' '),
    confirmText: nodes.length === 1 ? 'Delete' : `Delete ${what}`
  };
}

/**
 * Delete the selected items after one confirm, as one undo step; the selection then clears. Items
 * inside a ticked folder go with it. Returns true when they were deleted. Nothing left to delete,
 * or a refused delete, is said in a toast (never a silent no-op). `onDeleted` runs right after the
 * delete and before focus moves: a dialog closes there, so its focus trap's restore can't take the
 * focus back from the item that took the deleted ones' place.
 */
export async function deleteSelection(ids: string[], opts: { onDeleted?: () => void; keepTicks?: boolean } = {}): Promise<boolean> {
  const d = currentDraft();
  if (!d) {
    toast.error(NOT_EDITING);
    return false;
  }
  const targets = selectionTargets(d, ids);
  if (targets.length === 0) {
    if (ids.length > 0) toast.error('Those tiles and folders are no longer on this dashboard.');
    return false;
  }
  // Busy (a move or its Undo on its way): say so now, rather than ask and then refuse.
  if (refusedWhileBusy()) return false;
  // Ticked items inside an unticked folder being deleted (a child of a ticked folder shows no tick of its own: not counted).
  const sel = selectionInDraft();
  const inside = sel.filter((t) => !targets.includes(t) && (locate(d, t)?.folderChain ?? []).some((f) => targets.includes(f) && !sel.includes(f)));
  const ask = describeDelete(d, targets, inside.length);
  const ok = await confirm({ ...ask, cancelText: 'Cancel', confirmStyle: 'danger' });
  if (!ok) return false;
  const n = targets.length;
  const near = nearestSurvivors(d, targets);
  const nodes = targets.map((id) => findIn(d, id)).filter((x): x is TreeItem => !!x);
  const folders = nodes.filter((x) => x.kind === 'folder').length;
  const before = currentDraft();
  // A refused delete (an item gone while the confirm was open) is toasted by apply.
  // A group's Undo brings them back ticked, as a move's Undo does.
  const done = apply(n === 1 ? (folders ? 'Delete folder' : 'Delete tile') : `Delete ${counted(nodes.length - folders, folders) || `${formatCount(n)} tiles and folders`}`, (dd) => deleteNodes(dd, targets), n > 1 ? { retickOnUndo: targets } : {});
  if (done) {
    // keepTicks: an item deleted from its own section of the menu beside the ticks (Task 130): the ticks stay.
    if (!opts.keepTicks) clearSelection();
    // The same guarded Undo as the bar's other actions (only while this delete is the latest change).
    if (before && currentDraft() !== before) undoToast(deletedWords(nodes), before);
    try {
      opts.onDeleted?.();
    } catch (e) {
      // The delete itself is done (and undoable); say what failed after it, never swallow it.
      console.error('Delete: closing failed', e);
      toast.error('Deleted, but HOPS couldn\'t tidy the page afterwards. Reload the page.');
    }
    // The deleted items' controls are gone: keyboard focus goes to the item that took their place.
    void focusFirstItem(near);
  }
  return done;
}

/**
 * Make a folder (the ticked row): the selected items go into one new minimised folder "New folder"
 * where the first of them (in reading order) was, holding them in reading order (an item inside a
 * ticked folder goes with it). One undo step; the selection then clears and a toast says what was
 * made, with Undo. When the folder lands on a tab other than `viewedTabId` (the selection spans tabs,
 * or the tab was switched after ticking), the toast names that tab, so items never vanish from view
 * unexplained. Returns the new folder's id, or null when nothing was made (a refusal is toasted with
 * its reason: never a silent no-op).
 */
export function makeFolderFromSelection(ids: string[], opts: { viewedTabId?: string } = {}): string | null {
  const d = currentDraft();
  if (!d) {
    toast.error(NOT_EDITING);
    return null;
  }
  const targets = selectionTargets(d, ids);
  if (targets.length === 0) {
    toast.error(ids.length > 0 ? 'Those tiles and folders are no longer on this dashboard.' : 'Nothing is selected, so there is nothing to put in a folder.');
    return null;
  }
  const nodes = targets.map((id) => findIn(d, id)).filter((n): n is TreeItem => !!n);
  const folders = nodes.filter((n) => n.kind === 'folder').length;
  const what = counted(nodes.length - folders, folders);
  const landsOn = locate(d, targets[0])?.tabId;
  const elsewhere = landsOn !== undefined && opts.viewedTabId !== undefined && landsOn !== opts.viewedTabId;
  const tabName = d.tabs.find((t) => t.id === landsOn)?.name;
  const where = !elsewhere ? '' : tabName ? ` on the "${tabName}" tab` : ' on another tab';
  let folderId: string | null = null;
  // A refusal (too deep, gone) is toasted by apply with its reason.
  // Its Undo brings the items back ticked, as a move's Undo does.
  const done = apply('Make a folder', (dd) => {
    const r = groupIntoNewFolder(dd, targets, documentIds());
    folderId = r.folderId;
    return r.dashboard;
  }, { retickOnUndo: targets });
  if (!done) return null;
  clearSelection();
  undoToast(`Made a folder with ${what}${where}.`, d);
  return folderId;
}

/**
 * Set every selected tile, and every tile inside a selected folder at any depth (a ticked folder
 * carries everything inside it, as in every bar action), to `size` (pure). Each tile is sized once,
 * in reading order, through sizeTarget then placeNode (on a tab: its new span at its own top-left,
 * neighbours pushed aside) or fitFolderMinimum (inside a folder: the folder grows to fit when it
 * must), so each one sees the room the ones before it took. The folders keep their own size and are
 * counted (`skippedFolders`: the ticked ones and those inside them); `noTiles`: no tile was reached
 * at all. A tile inside a folder that uses one size for all its items shows at the folder's size
 * whatever its own: it is skipped and counted (`skippedOneSize`), never "sized" with nothing to see.
 * A tile that can't take the size refuses the whole action: a TreeOpError naming it, nothing changed.
 */
export function sizeAll(
  d: TreeDashboard, ids: string[], size: ItemSize
): { dashboard: TreeDashboard; sized: number; skippedFolders: number; skippedOneSize: number; noTiles: boolean } {
  if (!(ITEM_SIZES as readonly string[]).includes(size)) throw new TreeOpError(`That size isn't available ("${String(size)}").`);
  let next = d;
  let sized = 0;
  let skippedOneSize = 0;
  const reached = tilesReached(d, ids);
  for (const id of reached.tiles) {
    const n = findIn(next, id);
    if (!n) throw new TreeOpError('Those tiles and folders are no longer on this dashboard.');
    const parentId = locate(next, id)?.folderChain.at(-1);
    const parent = parentId === undefined ? undefined : findIn(next, parentId);
    if (parent?.kind === 'folder' && itemSizingOf(parent) === 'one') {
      skippedOneSize++;
      continue;
    }
    const t = sizeTarget(next, id, size);
    if (t.kind === 'invalid') throw new TreeOpError(`"${named(n.name)}" can't be ${SIZE_LABELS[size]}: ${t.reason}`);
    // Already this size where it stands: counted, but not rewritten (no change, no empty undo step).
    if (n.size === size && t.push.size === 0 && (!t.at || (isPlaced(n) && samePlace(t.at, boxOf(n))))) {
      sized++;
      continue;
    }
    const withSize = updateNode(next, id, { size } as Partial<TreeItem>);
    next = t.at ? placeNode(withSize, id, t.at, t.push) : fitFolderMinimum(withSize, id);
    sized++;
  }
  return { dashboard: next, sized, skippedFolders: reached.folders, skippedOneSize, noTiles: reached.tiles.length === 0 };
}

function samePlace(a: GridBox, b: GridBox | undefined): boolean {
  return !!b && a.x === b.x && a.y === b.y && a.w === b.w && a.h === b.h;
}

/**
 * Size ▾ in the ticked row: every selected tile, and every tile inside a selected folder, set to
 * `size` as ONE undo step, then a toast ("Size set for 3 tiles; 1 folder keeps its own size.") with
 * Undo. Nothing that can take a size (only folders with no tiles in them, or only tiles in one-size
 * folders), or a tile that can't take it, is refused with the reason and makes no undo step.
 * Returns true when the sizes were set. The selection stays (another action may follow).
 */
export function setSizeForSelection(ids: string[], size: ItemSize): boolean {
  const d = currentDraft();
  if (!d) {
    toast.error(NOT_EDITING);
    return false;
  }
  const targets = selectionTargets(d, ids);
  if (targets.length === 0) {
    toast.error(ids.length > 0 ? 'Those tiles and folders are no longer on this dashboard.' : 'Nothing is selected, so there is no size to set.');
    return false;
  }
  let r: ReturnType<typeof sizeAll>;
  try {
    r = sizeAll(d, targets, size);
  } catch (e) {
    if (!(e instanceof TreeOpError)) throw e; // said by whoever ran it (sayActionFailed)
    toast.error(e.message);
    return false;
  }
  const oneSize = r.skippedOneSize > 0
    ? `${countWords(r.skippedOneSize, 'tile')} ${r.skippedOneSize === 1 ? 'is in a folder that uses' : 'are in folders that use'} one size for all, so ${r.skippedOneSize === 1 ? 'it stays as it is' : 'they stay as they are'}`
    : '';
  if (r.sized === 0) {
    const f = r.skippedFolders;
    const why = r.noTiles
      ? `Only tiles have a size, and ${f === 1 ? 'the selection has a folder with no tiles in it' : `the selection has ${countWords(f, 'folder')} with no tiles in them`}`
      : oneSize;
    toast.error(`${why}: nothing was changed.`);
    return false;
  }
  if (!apply('Set size', () => r.dashboard)) return false;
  const left = r.skippedFolders > 0 ? `; ${countWords(r.skippedFolders, 'folder')} ${r.skippedFolders === 1 ? 'keeps its' : 'keep their'} own size` : '';
  const tail = oneSize ? ` ${oneSize[0].toUpperCase()}${oneSize.slice(1)}.` : '';
  if (currentDraft() === d) toast.info(`${r.sized === 1 ? 'That tile is' : `All ${formatCount(r.sized)} tiles are`} already ${SIZE_LABELS[size]}${left}.${tail}`);
  else undoToast(`Size set for ${countWords(r.sized, 'tile')}${left}.${tail}`, d);
  return true;
}

/**
 * Turn the status check On or Off for every selected tile that can be checked (pure): a link tile
 * with a web address (isCheckableTile). A ticked folder carries everything inside it, at any depth:
 * its tiles are set too, each once (tilesReached), and the folders' own Enabled/Disabled is left
 * alone. Tiles without a link (a note, a remote script, a link with no address) are skipped and
 * counted, and so are ticked folders with no tile in them (`skipped.folders`). `tiles`: every
 * checkable tile reached, set or already so. A tile whose
 * own setting already is On (or Off: a tile with no check is Off) counts as set but is not rewritten,
 * as the tile dialog writes only a changed choice; the write keeps the link's other fields (its
 * check's rules among them).
 */
export function statusAll(
  d: TreeDashboard, ids: string[], on: boolean
): { dashboard: TreeDashboard; set: number; tiles: string[]; skipped: { folders: number; notLink: number } } {
  const change = new Set<string>();
  const already = new Set<string>();
  const reached = tilesReached(d, ids);
  const skipped = { folders: reached.emptyFolders, notLink: 0 };
  for (const id of reached.tiles) {
    const n = findIn(d, id);
    if (!n || n.kind === 'folder') continue;
    if (!isCheckableTile(n)) skipped.notLink++;
    else if (tileSetting(n) === (on ? 'on' : 'off')) already.add(id);
    else change.add(id);
  }
  // Tiles already set this way count as set, but are not rewritten (no change, no empty undo step).
  let next = d;
  for (const id of change) {
    const link = { ...(findIn(next, id) as TileItem).link, statusCheck: on };
    next = updateNode(next, id, { link } as Partial<TreeItem>);
  }
  return { dashboard: next, set: change.size + already.size, tiles: [...change, ...already], skipped };
}

/** "1 empty folder and 2 tiles without a link" (nothing skipped: ""). */
function skippedText(s: { folders: number; notLink: number }): string {
  const parts: string[] = [];
  if (s.folders > 0) parts.push(countWords(s.folders, 'empty folder'));
  if (s.notLink > 0) parts.push(`${countWords(s.notLink, 'tile')} without a link`);
  return parts.join(' and ');
}

/**
 * Status checks ▾ in the ticked row: On or Off for every selected link tile, and every link tile
 * inside a selected folder at any depth, as ONE undo step, then
 * a toast with Undo naming what was skipped. Tiles turned On that a Disabled folder, tab or dashboard
 * still stops are said too (never a silent "on" that checks nothing). Nothing that can be checked in
 * the selection is refused with the reason and makes no undo step. Returns true when it was set.
 * The change is made at once; for On, the toast waits (up to `globalWaitMs`) for the global setting,
 * so it can say when status checks are off for the whole of HOPS, or that it couldn't tell.
 */
export async function setStatusChecksForSelection(ids: string[], on: boolean, globalWaitMs = 3000): Promise<boolean> {
  const d = currentDraft();
  if (!d) {
    toast.error(NOT_EDITING);
    return false;
  }
  const targets = selectionTargets(d, ids);
  if (targets.length === 0) {
    toast.error(ids.length > 0 ? 'Those tiles and folders are no longer on this dashboard.' : 'Nothing is selected, so there is no status check to set.');
    return false;
  }
  const r = statusAll(d, targets, on);
  const skipped = skippedText(r.skipped);
  if (r.set === 0) {
    toast.error(`Status checks are only for tiles with a link, and the selection has none (${skipped}): nothing was changed.`);
    return false;
  }
  if (!apply(on ? 'Status checks on' : 'Status checks off', () => r.dashboard)) return false;
  const changed = currentDraft() !== d;
  const parts = [`Status checks ${changed ? '' : 'were already '}${on ? 'on' : 'off'} for ${countWords(r.set, 'tile')}`];
  if (skipped) parts[0] += `; skipped ${skipped}`;
  const base = on ? await settledStatusBase(d.id, globalWaitMs) : undefined;
  const globalOff = base !== undefined && base !== 'timeout' && base.state === 'ok' && !base.base.global;
  if (globalOff) {
    parts.push(`Status checks are off for the whole of HOPS (Settings), ${r.set === 1 ? 'so it is not checked' : 'so none of them are checked'}`);
  } else if (base === 'timeout') {
    parts.push("Couldn't tell whether status checks are on for the whole of HOPS (no answer from the server)");
  } else if (base?.state === 'error') {
    parts.push(`Couldn't tell whether status checks are on for the whole of HOPS (${errorReasonShort(base.message)})`);
  }
  if (on && !globalOff) {
    const setIds = new Set(r.tiles);
    const stopped = findBlocked([r.dashboard]).filter((b) => setIds.has(b.tileId)).length;
    if (stopped > 0) {
      parts.push(
        `${stopped === r.set ? (stopped === 1 ? 'It stays' : 'They stay') : `${stopped} of them stay`} unchecked: status checks are off for their folder, tab or dashboard`
      );
    }
  }
  const message = parts.join('. ') + '.';
  if (changed) undoToast(message, d);
  else toast.info(message);
  return true;
}

/**
 * Select everything in a folder or on a tab (its menu): the selection becomes every item directly inside it, in
 * reading order, never what those folders hold (a ticked folder carries its contents anyway). Only
 * the items that are drawn there count (on a tab: placed ones). It starts multi-select, so the tick
 * boxes and the ticked row show. Returns how many were selected. An empty folder or tab, one that
 * is gone, or not editing, is said in a toast and the selection is left as it was (returns 0).
 * Items it ticks that aren't drawn (inside a minimised or closed folder, or on other pages of the
 * folder) are said too, in a toast and the ticked row's live region: never ticked out of sight
 * unexplained.
 */
export function selectAllIn(ref: ContainerRef): number {
  const d = currentDraft();
  if (!d) {
    toast.error(NOT_EDITING);
    return 0;
  }
  let r: ReturnType<typeof resolveContainer>;
  try {
    r = resolveContainer(d, ref);
  } catch (e) {
    if (!(e instanceof TreeOpError)) throw e; // said by whoever ran it (sayActionFailed)
    toast.error(e.message);
    return 0;
  }
  const isFolder = r.kind === 'folder';
  const name = named(isFolder ? r.folder?.name : d.tabs.find((t) => t.id === ref.tabId)?.name);
  const all = r.items;
  const ids = all.filter((n) => (isFolder ? isRenderable(n) : isPlaced(n))).map((n) => n.id);
  if (ids.length === 0) {
    const what = isFolder ? 'folder' : 'tab';
    toast.info(
      all.length === 0
        ? `Nothing to select in "${name}": the ${what} is empty.`
        : `Nothing to select in "${name}": nothing in the ${what} can be shown.`
    );
    return 0;
  }
  const ordered = inReadingOrder(d, ids);
  selectOnly(ordered, 'all');
  const unseen = isFolder && ref.folderId !== undefined ? unseenIn(d, ref.folderId, ordered) : null;
  if (unseen) {
    const n = ordered.length;
    const k = unseen.count;
    const which = k === n ? (n === 1 ? "it isn't" : "they aren't") : `${formatCount(k)} of them ${k === 1 ? "isn't" : "aren't"}`;
    const note = `Ticked ${countedIds(d, ordered)} in "${name}"; ${which} shown (${unseen.why}).`;
    selectionNotice.set(note);
    toast.info(note);
  }
  return ordered.length;
}

/**
 * How many of `ids` (the contents of folder `folderId`) aren't drawn on the edit canvas, and why: the
 * folder is minimised on the tab, or a folder on its way in isn't open in place (none of them is
 * drawn), else they are on other pages of the folder (only its current page is drawn: read from
 * the canvas, so nothing is said when there is no canvas to read). Null: all are drawn.
 */
function unseenIn(d: TreeDashboard, folderId: string, ids: string[]): { count: number; why: string } | null {
  const chain = [...(locate(d, folderId)?.folderChain ?? []), folderId];
  const top = findIn(d, chain[0]);
  if (top?.kind === 'folder' && !top.folder.open) return { count: ids.length, why: 'inside a minimised folder' };
  for (let i = 1; i < chain.length; i++) {
    if (openChildOf(d.id, chain[i - 1]) !== chain[i]) return { count: ids.length, why: "inside a folder that isn't open" };
  }
  if (typeof document === 'undefined' || !document.querySelector('.canvas-panel.editing')) return null;
  const count = ids.filter((id) => !drawnOnCanvas(id)).length;
  if (count === 0) return null;
  return { count, why: count === 1 ? 'on another page' : 'on other pages' };
}

/** Item `id` is drawn on the edit canvas (outside anything inert). */
function drawnOnCanvas(id: string): boolean {
  for (const el of document.querySelectorAll<HTMLElement>(`.canvas-panel.editing [data-node-id="${CSS.escape(id)}"]`)) {
    if (!el.closest('[inert]')) return true;
  }
  return false;
}

/** Every item in `d` (any depth), in reading order. */
function allInReadingOrder(d: TreeDashboard): string[] {
  const ids: string[] = [];
  const walk = (list: TreeItem[]) => {
    for (const n of list) {
      if (!n || typeof n.id !== 'string') continue;
      ids.push(n.id);
      if (n.kind === 'folder') walk(kids(n.folder));
    }
  };
  for (const t of d.tabs ?? []) walk((t.items ?? []));
  return inReadingOrder(d, ids);
}

/**
 * The items that stay when `deleted` go, nearest the first of them first (pure): on the same tab,
 * those after it in reading order, then those before it, nearest first. Items inside a deleted
 * folder go with it, so they are never offered.
 */
export function nearestSurvivors(d: TreeDashboard, deleted: string[]): string[] {
  const gone = new Set(deleted);
  const order = allInReadingOrder(d);
  const first = order.findIndex((id) => gone.has(id));
  if (first < 0) return [];
  const tabId = locate(d, order[first])?.tabId;
  const stays = (id: string) => {
    const loc = locate(d, id);
    return !!loc && loc.tabId === tabId && !gone.has(id) && !loc.folderChain.some((f) => gone.has(f));
  };
  const after = order.slice(first + 1).filter(stays);
  const before = order.slice(0, first).filter(stays).reverse();
  return [...after, ...before];
}

/** The tick box of item `id` on the edit canvas (its own, not one of its contents'), if it is drawn. */
function tickBoxOf(id: string): HTMLElement | null {
  if (typeof document === 'undefined') return null;
  for (const host of document.querySelectorAll<HTMLElement>(`.canvas-panel.editing [data-node-id="${CSS.escape(id)}"]`)) {
    if (host.closest('[inert]')) continue;
    for (const box of host.querySelectorAll<HTMLElement>('[data-tick-box]')) {
      if (box.closest('[data-node-id]') === host) return box;
    }
  }
  return null;
}

/**
 * Keyboard focus after the ticked row closes (Untick all, Esc in the row, Delete): the tick box of the
 * first of `ids` that is drawn, else the edit canvas itself, so focus never falls to the page body.
 * Waits for the change to be drawn. Returns what it focused (null: there is no edit canvas).
 */
export async function focusFirstItem(ids: string[]): Promise<HTMLElement | null> {
  await tick();
  for (const id of ids) {
    const box = tickBoxOf(id);
    if (box) {
      box.focus({ preventScroll: false, focusVisible: true } as FocusOptions);
      if (document.activeElement === box) return box;
    }
  }
  const canvas = typeof document === 'undefined' ? null : document.querySelector<HTMLElement>('.canvas-panel.editing');
  if (!canvas) return null;
  if (!canvas.hasAttribute('tabindex')) canvas.setAttribute('tabindex', '-1');
  canvas.focus({ focusVisible: true } as FocusOptions);
  return canvas;
}

/** What a move or copy to another dashboard needs first, while the draft has unsaved changes. */
export const SAVE_FIRST = 'Save your changes first';

/** The whole reason, said when a move or copy to another dashboard is asked for while unsaved. */
export const SAVE_FIRST_REASON = `${SAVE_FIRST}: moving or copying to another dashboard saves both dashboards straight away.`;

/** `d` with `nodes` added at the end of container `to` (pure; the tab root or a folder at any depth). */
function withAdded(d: TreeDashboard, to: ContainerRef, nodes: TreeItem[]): TreeDashboard {
  const into = (list: TreeItem[]): TreeItem[] =>
    list.map((n) => {
      if (n.kind !== 'folder') return n;
      if (n.id === to.folderId) return { ...n, folder: { ...n.folder, items: [...kids(n.folder), ...nodes] } };
      return { ...n, folder: { ...n.folder, items: into(kids(n.folder)) } };
    });
  return {
    ...d,
    tabs: d.tabs.map((t) => {
      if (t.id !== to.tabId) return t;
      const items = t.items ?? [];
      return { ...t, items: to.folderId === undefined ? [...items, ...nodes] : into(items) };
    })
  };
}

/**
 * Why `target` could not take `nodes` put into container `to` (pure): the same limits a save checks
 * (items, depth), or null. `leaving`: ids that leave `target` first (a move within one dashboard).
 * A dashboard other than the one being edited (`named`) is said by name. The server still decides.
 */
export function landingLimitProblem(
  target: TreeDashboard, to: ContainerRef, nodes: TreeItem[], opts: { leaving?: string[]; named?: boolean } = {}
): string | null {
  let base = target;
  if (opts.leaving?.length) {
    try {
      base = deleteNodes(target, opts.leaving);
    } catch {
      return 'Those tiles and folders are no longer on this dashboard.';
    }
  }
  const problem = boundsProblem(target, withAdded(base, to, nodes));
  if (!problem || !opts.named) return problem;
  return problem.replace('on this dashboard', `on "${named(target.name)}"`);
}

/**
 * Move or copy the selected items (top level, in reading order) to container `to` (a tab, or a folder
 * at any depth) of ANOTHER dashboard `targetId`, saved on both dashboards at once (or neither). Only
 * while the draft has no unsaved changes (SAVE_FIRST_REASON). A move or copy the other dashboard
 * can't take is refused before sending, saying why; the server checks everything again. Onto a tab
 * the items go at its end. On success a move's toast offers Undo (undoCrossMove: only while that is
 * safe), the selection clears, `onDone` runs (a dialog closes there), and then keyboard focus goes to
 * the nearest item that stayed. Failures are always said (transferAndRebase).
 */
let transferring = false;
export async function transferSelection(
  ids: string[], mode: 'move' | 'copy', targetId: string, to: ContainerRef, opts: { onDone?: () => void } = {}
): Promise<boolean> {
  if (transferring) {
    toast.info('A move or copy to another dashboard is already under way. Wait for it to finish.');
    return false;
  }
  transferring = true;
  try {
    return await transferNow(ids, mode, targetId, to, opts);
  } finally {
    transferring = false;
  }
}

async function transferNow(
  ids: string[], mode: 'move' | 'copy', targetId: string, to: ContainerRef, opts: { onDone?: () => void }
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
    toast.error(`That is this dashboard: choose a tab or folder on another one to ${verb} to.`);
    return false;
  }
  const d = s.draft;
  const targets = selectionTargets(d, ids);
  if (targets.length === 0) {
    toast.error(ids.length > 0 ? 'Those tiles and folders are no longer on this dashboard.' : `Nothing is selected, so there is nothing to ${verb}.`);
    return false;
  }
  const nodes = targets.map((id) => findIn(d, id)).filter((n): n is TreeItem => !!n);
  const what = theseItems(nodes);
  const target = findLayoutDashboard(targetId, get(layoutDoc));
  if (!target || target.partial === true || !Array.isArray(target.tabs) || typeof target.revision !== 'number') {
    toast.error(`That dashboard is no longer available, so ${what} stayed here. Reload the page, then try again.`);
    return false;
  }
  const name = named(target.name);
  if (!target.tabs.some((t) => t.id === to.tabId)) {
    toast.error(`That tab is no longer on "${name}", so ${what} stayed here. Choose another.`);
    return false;
  }
  if (to.folderId !== undefined && findIn(target, to.folderId)?.kind !== 'folder') {
    toast.error(`That folder is no longer on "${name}", so ${what} stayed here. Choose another.`);
    return false;
  }
  // The shared rule: a dashboard with an edit session or unsaved draft open (another browser tab, or
  // parked here) takes no write from outside it, or that session would hit a conflict on its Save.
  const editing = beingEditedRefusal(targetId, name, mode === 'move' ? 'Not moved' : 'Not copied', `${verb} ${what} there`);
  if (editing) {
    toast.error(editing);
    return false;
  }
  const nothing = mode === 'move' ? 'Nothing was moved.' : 'Nothing was copied.';
  const problem = landingLimitProblem(target, to, nodes, { named: true });
  if (problem) {
    toast.error(`Can't ${verb} ${what} to "${name}": ${problem} ${nothing}`);
    return false;
  }
  const survivors = mode === 'move' ? nearestSurvivors(d, targets) : [];
  const where = placeName(target, to.tabId, to.folderId);
  const ok = await transferAndRebase(
    {
      mode,
      sourceId: s.dashboardId,
      sourceRevision: s.baseRevision,
      nodeIds: targets,
      targetId,
      targetRevision: target.revision,
      // Onto a tab: below everything already on it (the same rule for every move or copy between dashboards).
      target: to.folderId !== undefined ? { tabId: to.tabId, folderId: to.folderId } : { tabId: to.tabId, atEnd: true }
    },
    mode === 'move'
      ? `Moved ${what} to ${where} and saved both dashboards.`
      : `Copied ${what} to ${where} and saved.`,
    `Couldn't ${verb} ${what} to "${name}"; ${nothing.toLowerCase().replace(/\.$/, '')}`,
    { undoable: mode === 'move' }
  );
  if (ok) {
    if (mode === 'move') clearSelection();
    sayAfter(opts.onDone);
    if (mode === 'move') void focusFirstItem(survivors);
  }
  return ok;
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
 * Move or copy to a tab or folder of THIS dashboard (the Move or copy dialog): an edit of the draft,
 * one undo step (moveOrCopyTo; a refusal is said with its reason). A move clears the selection (as
 * a move to another dashboard does), `onDone` runs, then keyboard focus goes to the nearest item
 * that stayed where the moved ones were.
 */
export function moveOrCopyHere(ids: string[], mode: 'move' | 'copy', to: ContainerRef, opts: { onDone?: () => void } = {}): boolean {
  const d = currentDraft();
  if (!d) {
    toast.error(NOT_EDITING);
    return false;
  }
  const targets = selectionTargets(d, ids);
  if (targets.length === 0) {
    toast.error(ids.length > 0 ? 'Those tiles and folders are no longer on this dashboard.' : `Nothing is selected, so there is nothing to ${mode}.`);
    return false;
  }
  const survivors = mode === 'move' ? nearestSurvivors(d, targets) : [];
  const ok = moveOrCopyTo(targets, to, mode);
  if (ok) {
    // As a move to another dashboard: the selection clears (a copy selects the new items).
    if (mode === 'move') clearSelection();
    sayAfter(opts.onDone);
    if (mode === 'move') void focusFirstItem(survivors);
  }
  return ok;
}

// ---------------------------------------------------------------- the one action list

/**
 * The selection's actions, defined ONCE: the ticked row (SelectionBar) and the item menu
 * (NodeContextMenu, on one item or on a member of a selection) both show exactly this list, in this
 * order, with these labels, icons and reasons. No subset: the menu adds its own single-item actions
 * (Edit, Open, Duplicate…) around it, never removes one of these. The one exception: the menu opened
 * on the empty space inside a folder has its own "Paste here" (into that folder) and leaves out this
 * list's Paste, so there aren't two.
 */
export type SelectionActionId = 'cut' | 'copy' | 'paste' | 'movecopy' | 'duplicate' | 'makefolder' | 'size' | 'fit' | 'status' | 'delete'
  | 'edit' | 'select' | 'selectall' | 'selecttabs';

export const SELECTION_ACTION_IDS: readonly SelectionActionId[] = [
  'cut', 'copy', 'paste', 'movecopy', 'makefolder', 'size', 'status', 'delete'
];
/**
 * Task 34: with a folder among them, Fit to contents comes after Size (FOLDER_SELECTION_ACTION_IDS). It
 * can never apply to tiles alone, so it is not shown for them (the tabs' rule), in the bar and the menu alike.
 */
export const FOLDER_SELECTION_ACTION_IDS: readonly SelectionActionId[] = [
  'cut', 'copy', 'paste', 'movecopy', 'makefolder', 'size', 'fit', 'status', 'delete'
];

/**
 * Ticked TABS (Task 18) get the same list, in the same order, with only the actions that apply to a
 * tab: Move or copy to… (a dashboard), Duplicate and Delete. The rule: an action that can never apply
 * to a tab is not shown, rather than greyed out — Cut, Copy and Paste (the HOPS clipboard holds tiles
 * and folders, and pastes beside or into one; a tab goes to a dashboard, which Move or copy to…
 * does), Make a folder, Size and Status checks (tiles' and folders' settings). Duplicate is in the
 * tabs' list because it applies to several tabs at once; an item's Duplicate is one of its menu's own
 * single-item actions. The bar and a tab's menu show exactly this list (tabSelectionActions).
 */
export const TAB_ACTION_IDS: readonly SelectionActionId[] = ['movecopy', 'duplicate', 'delete'];

/**
 * For exactly ONE tab the list leads with the tab's own actions, in its menu's order: Edit (the tab
 * dialog), Select (the menu only: on the bar the tab is already ticked) and Select everything on <tab>, then Select all tabs.
 * With several tabs ticked there are none of these (they are single-tab actions).
 */
export const ONE_TAB_ACTION_IDS: readonly SelectionActionId[] = ['edit', 'select', 'selectall', 'selecttabs', ...TAB_ACTION_IDS];

/** The ticked tabs' actions (or one tab's, from its menu): TAB_ACTION_IDS, the bar's and the menu's. */
export function tabSelectionActions(ctx: { tabIds: string[]; withSelect?: boolean }): SelectionAction[] {
  const ids = [...ctx.tabIds];
  const d = currentDraft();
  const n = d ? tabsOf(d, ids).length : ids.length;
  const total = d?.tabs.length ?? 0;
  const own: SelectionAction[] = [];
  if (ids.length === 1) {
    const id = ids[0];
    const name = named(d?.tabs.find((t) => t.id === id)?.name);
    own.push({
      id: 'edit', label: 'Edit…', icon: 'mdi:pencil', changes: false, disabledReason: null,
      hint: 'Edit this tab', run: () => openDialog({ kind: 'tab', id })
    });
    if (ctx.withSelect) {
      own.push({
        id: 'select', label: 'Tick', icon: 'mdi:check-circle-outline', changes: false, disabledReason: null,
        hint: 'Tick this tab to act on it with others', run: () => selectTabsOnly([id])
      });
    }
    own.push({
      id: 'selectall', label: `Select everything on ${name}`, icon: 'mdi:checkbox-multiple-marked-outline', changes: false, disabledReason: null,
      hint: 'Tick every tile and folder on this tab',
      // Shows that tab keeping the selection (a plain tab switch clears it).
      run: () => { if (selectAllIn({ tabId: id }) > 0) showTabKeepingSelection(id); }
    });
  }
  // Select all tabs: every tab of this dashboard. Not shown once every tab is ticked (or there is only one tab:
  // Select already does that), the shared list's rule for an action that doesn't apply.
  if (d && total > 1 && n < total) {
    own.push({
      id: 'selecttabs', label: 'Select all tabs', icon: 'mdi:checkbox-multiple-marked-outline', changes: false, disabledReason: null,
      hint: 'Tick every tab of this dashboard', run: () => selectTabsOnly(d.tabs.map((t) => t.id))
    });
  }
  return [
    ...own,
    {
      id: 'movecopy', label: 'Move or copy to…', icon: 'mdi:folder-move', changes: true, disabledReason: null,
      hint: n === 1 ? 'Move or copy this tab to another dashboard (or copy it on this one)' : 'Move or copy these tabs to another dashboard (or copy them on this one)',
      run: () => openDialog({ kind: 'movecopy', ids: [], tabIds: ids })
    },
    {
      id: 'duplicate', label: 'Duplicate', icon: 'mdi:content-duplicate', changes: true, disabledReason: null,
      hint: n === 1 ? 'A copy of this tab, at the end of the tab strip' : 'A copy of each tab, at the end of the tab strip',
      run: () => duplicateTabs(ids)
    },
    {
      id: 'delete', label: deleteTabsLabel(n), icon: 'mdi:trash-can', danger: true, keys: 'Delete', changes: true,
      disabledReason: d && n > 0 && n >= total ? allTabsReason(total) : null,
      hint: 'Delete (you can undo this until you leave edit mode)', run: () => deleteTabs(ids)
    }
  ];
}

export interface SelectionChoice {
  label: string;
  run: () => unknown;
}

export interface SelectionAction {
  id: SelectionActionId;
  label: string;
  icon: string;
  /** Why it can't be used right now, shown on it (title, and said when chosen); null: it can. */
  disabledReason: string | null;
  /** What it does, shown on it (title) when it can be used. */
  hint?: string;
  danger?: boolean;
  /** The keys that do the same (aria-keyshortcuts). */
  keys?: string;
  /** Changes the draft: refused at once while the editor is busy (a move on its way). */
  changes: boolean;
  /** An action: runs at once. */
  run?: () => unknown;
  /** A submenu (Size, Status checks): one of these runs. */
  choices?: SelectionChoice[];
  /** Called as the choices open (Status checks asks for the global setting now). */
  onOpen?: () => void;
}

export interface SelectionContext {
  /** What the actions act on (selectionTargets: a ticked folder carries its contents). */
  ids: string[];
  /** Where Paste puts the clipboard: beside this item, or into it when it is a folder. */
  anchor: string | null;
  /** What the HOPS clipboard holds (null: nothing). */
  clipboard: NodeClipboard | null;
  /** The tab in view (Make a folder names the tab its folder lands on when it is another one). */
  viewedTabId?: string | null;
}

/**
 * Delete's label, the same in the bar and the menu: "Delete" for one item, else what goes in HOPS
 * words ("Delete 2 tiles", "Delete 1 tile and 1 folder"), counting the items acted on (a ticked
 * folder's contents go with it and are said in the confirm).
 */
export function deleteLabel(ids: string[]): string {
  if (ids.length <= 1) return 'Delete';
  const d = currentDraft();
  const nodes = d ? ids.map((id) => findIn(d, id)).filter((n): n is TreeItem => !!n) : [];
  if (nodes.length !== ids.length) return `Delete ${formatCount(ids.length)} tiles and folders`;
  const folders = nodes.filter((n) => n.kind === 'folder').length;
  return `Delete ${counted(nodes.length - folders, folders)}`;
}

/**
 * Paste beside item `anchorId` in its own tab or folder, or into it when it is a folder (the menu's
 * and the bar's Paste). Nothing to paste, or the item gone, is said.
 */
export async function pasteAt(anchorId: string | null): Promise<boolean> {
  const d = currentDraft();
  if (!d) {
    toast.error(NOT_EDITING);
    return false;
  }
  const n = anchorId ? findIn(d, anchorId) : undefined;
  const loc = anchorId ? locate(d, anchorId) : undefined;
  if (!n || !loc || !anchorId) {
    toast.error('That tile or folder is no longer on this dashboard, so there is nowhere to paste beside it.');
    return false;
  }
  if (n.kind === 'folder') return pasteInto({ tabId: loc.tabId, folderId: anchorId });
  const to = containerOfNode(d, anchorId);
  return to ? pasteInto(to, undefined, anchorId) : false;
}

/** Why Paste is off while the clipboard is empty. */
export const NOTHING_TO_PASTE = 'Nothing to paste: copy or cut a tile or folder first.';

/**
 * Why Paste is off on the very items that were cut (pasting them beside themselves would reshuffle them).
 * The rule after Cut (T2), the same in the bar and the menu: the ticks clear and the cut items are drawn
 * dimmed with a dashed edge; the bar then says where they go ("right-click where they should go and choose
 * Paste, or press Ctrl+V on the tab") with Cancel (Escape). Paste is on everywhere else and off only with a
 * cut item (or one inside a cut folder) as its anchor, saying this reason. The paste says "Moved N … here."
 * with Undo.
 */
export const PASTE_ON_CUT =
  'These are the tiles and folders you cut: right-click the tile or folder they should go beside (or into) and choose Paste, or press Ctrl+V to paste them onto the tab.';

/**
 * Paste for anchor `anchor` with clipboard `clip` (pure but for the draft): why it is off, else where
 * it puts the items, said truthfully. Off: nothing to paste, or the anchor is one of the cut items or
 * inside a cut folder. From this dashboard: beside a tile (on a tab, the nearest free cells to it; in
 * a folder, right after it), into a folder. From another dashboard (saved straight away, the transfer
 * rule): at the end of the tab, or of the folder.
 */
export function pasteState(clip: NodeClipboard | null, anchor: string | null): { off: string | null; hint?: string } {
  if (!clip || clip.nodes.length === 0) return { off: NOTHING_TO_PASTE };
  const d = currentDraft();
  const n = anchor && d ? findIn(d, anchor) : undefined;
  if (!d || !n || !anchor) return { off: null };
  const loc = locate(d, anchor);
  const here = clip.sourceDashboardId === d.id;
  if (here && clip.mode === 'cut') {
    const cut = new Set(clip.nodes.map((c) => c.id));
    if (cut.has(anchor) || loc?.folderChain.some((f) => cut.has(f))) return { off: PASTE_ON_CUT };
  }
  const name = (x: { name?: string } | undefined) => `"${named(x?.name)}"`;
  if (n.kind === 'folder') return { off: null, hint: `Paste into ${name(n)}` };
  if (here) return { off: null, hint: `Paste beside ${name(n)}` };
  const parentId = loc?.folderChain.at(-1);
  if (parentId !== undefined) return { off: null, hint: `Paste at the end of the folder ${name(findIn(d, parentId))}` };
  return { off: null, hint: `Paste at the end of the tab ${name(d.tabs.find((t) => t.id === loc?.tabId))}` };
}

/** The selection's actions for `ctx`, in their one order (see SelectionActionId). */
export function selectionActions(ctx: SelectionContext): SelectionAction[] {
  const ids = [...ctx.ids];
  const anchor = ctx.anchor;
  const viewed = ctx.viewedTabId ?? undefined;
  const paste = pasteState(ctx.clipboard, anchor);
  return [
    {
      id: 'cut', label: 'Cut', icon: 'mdi:content-cut', keys: 'Control+X', changes: false, disabledReason: null,
      hint: 'Cut: paste to move them (Ctrl+X)', run: () => cutSelection(ids)
    },
    {
      id: 'copy', label: 'Copy', icon: 'mdi:content-copy', keys: 'Control+C', changes: false, disabledReason: null,
      hint: 'Copy to the HOPS clipboard (Ctrl+C)', run: () => copySelection(ids)
    },
    {
      id: 'paste', label: 'Paste', icon: 'mdi:content-paste', changes: true,
      disabledReason: paste.off, hint: paste.hint, run: () => pasteAt(anchor)
    },
    {
      id: 'movecopy', label: 'Move or copy to…', icon: 'mdi:folder-move', changes: true, disabledReason: null,
      hint: 'Move or copy to a tab or folder, on this dashboard or another',
      run: () => openDialog({ kind: 'movecopy', ids })
    },
    {
      id: 'makefolder', label: 'Make a folder', icon: 'mdi:folder-plus', changes: true, disabledReason: null,
      hint: 'Put them in a new folder',
      run: () => {
        const id = makeFolderFromSelection(ids, viewed ? { viewedTabId: viewed } : {});
        if (id) void focusFirstItem([id]);
      }
    },
    {
      id: 'size', label: 'Size', icon: 'mdi:resize', changes: true, disabledReason: null,
      hint: 'Set the size of every tile',
      choices: ITEM_SIZES.map((sz) => ({ label: SIZE_LABELS[sz], run: () => setSizeForSelection(ids, sz) }))
    },
    ...fitAction(ids),
    ...statusAction(ids),
    {
      id: 'delete', label: deleteLabel(ids), icon: 'mdi:trash-can', danger: true, keys: 'Delete', changes: true,
      disabledReason: null, hint: 'Delete (you can undo this until you leave edit mode)', run: () => deleteSelection(ids)
    }
  ];
}

/**
 * Fit to contents (Task 34), when a folder is among `ids`: each ticked open folder on a tab takes the
 * smallest size that shows all its items (resize.fitToContents: one undo step). Off, saying why, when none
 * would change (already fits, minimised, inside a folder).
 */
function fitAction(ids: string[]): SelectionAction[] {
  const d = currentDraft();
  const folders = d ? ids.filter((id) => findIn(d, id)?.kind === 'folder') : [];
  if (!d || folders.length === 0) return [];
  return [{
    id: 'fit', label: 'Fit to contents', icon: 'mdi:arrow-collapse-all', changes: true,
    disabledReason: fitReason(d, folders, get(canvasStacked)),
    hint: folders.length === 1 ? 'Make this open folder the smallest size that shows everything in it' : 'Make each open folder the smallest size that shows everything in it',
    run: () => fitToContents(folders)
  }];
}

/**
 * Status checks, when a tile with a link is among `ids` or inside a folder among them. An action that can never apply
 * isn't shown (TAB_ACTION_IDS' rule): a remote script tile, a note and a tile with no link have no status check
 * (Task 5.B1b, U5).
 */
function statusAction(ids: string[]): SelectionAction[] {
  const d = currentDraft();
  if (d && statusAll(d, selectionTargets(d, ids), false).set === 0) return [];
  return [{
    id: 'status', label: 'Status checks', icon: 'mdi:heart-pulse', changes: true, disabledReason: null,
    hint: 'Turn status checks on or off for every tile with a link',
    choices: [
      { label: 'On', run: () => setStatusChecksForSelection(ids, true) },
      { label: 'Off', run: () => setStatusChecksForSelection(ids, false) }
    ],
    onOpen: () => {
      const draft = currentDraft();
      if (draft) freshStatusBaseFor(draft.id);
    }
  }];
}

/** The title an action shows: why it is off, else what it does. */
export function actionTitle(a: SelectionAction): string | undefined {
  return a.disabledReason ?? a.hint;
}

/**
 * An action or menu item broke: said by its on-screen name. A refusal of HOPS's own (TreeOpError) keeps its reason;
 * any other error is the program's own text, which goes to the browser's console only.
 */
export function sayActionFailed(label: string, err: unknown): void {
  const what = `Couldn't do "${label.replace(/…$/, '')}"`;
  console.error(what, err);
  toast.error(err instanceof TreeOpError ? `${what}: ${err.message}` : `${what}. Try again; ${IF_IT_KEEPS_HAPPENING}.`);
}

/**
 * Run action `a` (or its `choice`), from the bar or the menu alike. One that is off says why (never a
 * silent no-op); while the editor is busy one that changes the draft is refused at once with that
 * reason; a failure is said. Returns false when it did not run.
 */
export async function runSelectionAction(a: SelectionAction, choice?: SelectionChoice): Promise<boolean> {
  if (a.disabledReason) {
    toast.info(a.disabledReason);
    return false;
  }
  if (a.changes && refusedWhileBusy()) return false;
  const label = choice ? `${a.label.replace(/…$/, '')}: ${choice.label}` : a.label;
  try {
    await (choice ? choice.run() : a.run?.());
    return true;
  } catch (err) {
    sayActionFailed(label, err);
    return false;
  }
}
