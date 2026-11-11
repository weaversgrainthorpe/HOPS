/**
 * What the selection bar does to the ticked items. Each action is ONE apply() on the session draft,
 * so one Undo restores everything it changed. A ticked folder carries its contents: an item inside
 * a ticked folder is acted on once, through the folder (selectionTargets).
 */
import type { Container, LayoutDashboard, LayoutNode } from '$lib/types/layout';
import { get } from 'svelte/store';
import { apply, session, undo } from '$lib/stores/editSession';
import { clearSelection } from '$lib/stores/nodeSelection';
import { confirm } from '$lib/stores/confirmModal';
import { toast } from '$lib/stores/toast';
import { tick } from 'svelte';
import { TreeOpError, deleteNodes, groupIntoNewFolder, locate } from './treeOps';
import { currentDraft, documentIds, findIn } from './editorActions';
import { inReadingOrder, selectionTargets } from './selection';

/** How many names a confirm lists before "and N more". */
export const NAMES_SHOWN = 5;

const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

/** "3 tiles and 1 folder", "4 tiles", "1 folder" (nothing counted: ""). */
function counted(tiles: number, folders: number): string {
  const parts: string[] = [];
  if (tiles > 0) parts.push(plural(tiles, 'tile'));
  if (folders > 0) parts.push(plural(folders, 'folder'));
  return parts.join(' and ');
}

const kids = (c: Container | undefined): LayoutNode[] => (Array.isArray(c?.children) ? c!.children : []);

/** Every tile and folder inside these folders, at any depth. */
function heldBy(folders: LayoutNode[]): { tiles: number; folders: number } {
  let tiles = 0;
  let subs = 0;
  const walk = (list: LayoutNode[]) => {
    for (const n of list) {
      if (!n) continue;
      if (n.kind === 'folder') {
        subs++;
        walk(kids(n.content));
      } else tiles++;
    }
  };
  for (const f of folders) if (f.kind === 'folder') walk(kids(f.content));
  return { tiles, folders: subs };
}

/**
 * The one confirm a group Delete asks (pure). It names what goes, in reading order: the items acted
 * on (an item inside a ticked folder goes with it and is not counted again), up to NAMES_SHOWN names
 * then "and N more", and how much the folders hold. None of `ids` in `d`: a TreeOpError.
 */
export function describeDelete(d: LayoutDashboard, ids: string[]): { title: string; message: string; confirmText: string } {
  const nodes = selectionTargets(d, ids)
    .map((id) => findIn(d, id))
    .filter((n): n is LayoutNode => !!n);
  if (nodes.length === 0) throw new TreeOpError('Those items no longer exist.');
  const folders = nodes.filter((n) => n.kind === 'folder');
  const tiles = nodes.length - folders.length;
  const what = counted(tiles, folders.length);

  let title: string;
  if (nodes.length === 1) title = `Delete this ${folders.length === 1 ? 'folder' : 'tile'}?`;
  else if (tiles === 0 || folders.length === 0) title = `Delete these ${what}?`;
  else title = `Delete ${what}?`;

  const names = nodes.slice(0, NAMES_SHOWN).map((n) => n.name || 'Untitled');
  const more = nodes.length - names.length;
  const parts = [names.join(', ') + (more > 0 ? ` and ${more} more` : '') + '.'];
  if (folders.length > 0) {
    const held = heldBy(folders);
    const one = folders.length === 1;
    const inside = counted(held.tiles, held.folders);
    parts.push(
      inside
        ? `The ${one ? 'folder holds' : 'folders hold'} ${inside}.`
        : `The ${one ? 'folder is' : 'folders are'} empty.`
    );
  }
  parts.push('You can undo this (Ctrl+Z) until you save.');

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
export async function deleteSelection(ids: string[], opts: { onDeleted?: () => void } = {}): Promise<boolean> {
  const d = currentDraft();
  if (!d) {
    toast.error('Not editing: click Edit first.');
    return false;
  }
  const targets = selectionTargets(d, ids);
  if (targets.length === 0) {
    if (ids.length > 0) toast.error('Those items no longer exist.');
    return false;
  }
  const ask = describeDelete(d, targets);
  const ok = await confirm({ ...ask, cancelText: 'Cancel', confirmStyle: 'danger' });
  if (!ok) return false;
  const n = targets.length;
  const near = nearestSurvivors(d, targets);
  // A refused delete (an item gone while the confirm was open) is toasted by apply.
  const done = apply(n === 1 ? 'Delete item' : `Delete ${n} items`, (dd) => deleteNodes(dd, targets));
  if (done) {
    clearSelection();
    try {
      opts.onDeleted?.();
    } catch (e) {
      // The delete itself is done (and undoable); say what failed after it, never swallow it.
      toast.error(`Deleted, but closing failed: ${e instanceof Error ? e.message : String(e)}`);
    }
    // The deleted items' controls are gone: keyboard focus goes to the item that took their place.
    void focusFirstItem(near);
  }
  return done;
}

/**
 * Make a folder (the selection bar): the selected items go into one new minimised folder "New folder"
 * where the first of them (in reading order) was, holding them in reading order (an item inside a
 * ticked folder goes with it). One undo step; the selection then clears and a toast says what was
 * made, with Undo. Returns the new folder's id, or null when nothing was made (a refusal is toasted
 * with its reason: never a silent no-op).
 */
export function makeFolderFromSelection(ids: string[]): string | null {
  const d = currentDraft();
  if (!d) {
    toast.error('Not editing: click Edit first.');
    return null;
  }
  const targets = selectionTargets(d, ids);
  if (targets.length === 0) {
    toast.error(ids.length > 0 ? 'Those items no longer exist.' : 'Nothing is selected, so there is nothing to put in a folder.');
    return null;
  }
  const nodes = targets.map((id) => findIn(d, id)).filter((n): n is LayoutNode => !!n);
  const folders = nodes.filter((n) => n.kind === 'folder').length;
  const what = counted(nodes.length - folders, folders);
  let folderId: string | null = null;
  // A refusal (too deep, no room, gone) is toasted by apply with its reason.
  const done = apply('Make a folder', (dd) => {
    const r = groupIntoNewFolder(dd, targets, documentIds());
    folderId = r.folderId;
    return r.dashboard;
  });
  if (!done) return null;
  const before = get(session)?.undo.at(-1);
  clearSelection();
  toast.add({
    type: 'success',
    message: `Made a folder with ${what}.`,
    duration: 8000,
    action: {
      label: 'Undo',
      onClick: () => {
        // Undo steps back only while this is still the latest change (else it would undo another one).
        const st = get(session);
        if (st && before !== undefined && st.undo[st.undo.length - 1] === before) undo();
        else toast.info('Other changes were made after that. Use Undo in the toolbar (Ctrl+Z) to step back through them.');
      }
    }
  });
  return folderId;
}

/** Every item in `d` (any depth), in reading order. */
function allInReadingOrder(d: LayoutDashboard): string[] {
  const ids: string[] = [];
  const walk = (list: LayoutNode[]) => {
    for (const n of list) {
      if (!n || typeof n.id !== 'string') continue;
      ids.push(n.id);
      if (n.kind === 'folder') walk(kids(n.content));
    }
  };
  for (const t of d.tabs ?? []) walk(kids(t.root));
  return inReadingOrder(d, ids);
}

/**
 * The items that stay when `deleted` go, nearest the first of them first (pure): on the same tab,
 * those after it in reading order, then those before it, nearest first. Items inside a deleted
 * folder go with it, so they are never offered.
 */
export function nearestSurvivors(d: LayoutDashboard, deleted: string[]): string[] {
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
 * Keyboard focus after the selection bar closes (Clear, Esc in the bar, Delete): the tick box of the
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
