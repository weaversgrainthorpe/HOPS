/**
 * What the selection bar does to the ticked items. Each action is ONE apply() on the session draft,
 * so one Undo restores everything it changed. A ticked folder carries its contents: an item inside
 * a ticked folder is acted on once, through the folder (selectionTargets).
 */
import type { Container, LayoutDashboard, LayoutNode } from '$lib/types/layout';
import { apply } from '$lib/stores/editSession';
import { clearSelection } from '$lib/stores/nodeSelection';
import { confirm } from '$lib/stores/confirmModal';
import { toast } from '$lib/stores/toast';
import { deleteNodes } from './treeOps';
import { currentDraft, findIn } from './editorActions';
import { selectionTargets } from './selection';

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
 * then "and N more", and how much the folders hold.
 */
export function describeDelete(d: LayoutDashboard, ids: string[]): { title: string; message: string; confirmText: string } {
  const nodes = selectionTargets(d, ids)
    .map((id) => findIn(d, id))
    .filter((n): n is LayoutNode => !!n);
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
 * or a refused delete, is said in a toast (never a silent no-op).
 */
export async function deleteSelection(ids: string[]): Promise<boolean> {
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
  // A refused delete (an item gone while the confirm was open) is toasted by apply.
  const done = apply(n === 1 ? 'Delete item' : `Delete ${n} items`, (dd) => deleteNodes(dd, targets));
  if (done) clearSelection();
  return done;
}
