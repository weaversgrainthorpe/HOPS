import { writable, readonly, get, type Readable, type Writable } from 'svelte/store';
import type { Container, FolderNode, LayoutTab } from '$lib/types/layout';

/**
 * Which folder inside a folder is open in place (plan ruling 4): per parent folder id, the id of its
 * one open child folder. A viewing state only: never saved to the layout and never written to this
 * browser's storage, so a reload closes every inner folder. (A tab box's own open / minimised state is
 * folderView's, as before.) One map per dashboard.
 */
type OpenMap = Record<string, string>;

const stores = new Map<string, Writable<OpenMap>>();
function storeOf(dashboardId: string): Writable<OpenMap> {
  let s = stores.get(dashboardId);
  if (!s) {
    s = writable<OpenMap>({});
    stores.set(dashboardId, s);
  }
  return s;
}

/** Test hook: a fresh start, as after a reload. */
export function resetOpenInPlaceForTests(): void {
  stores.clear();
}

/** Every parent's open child on `dashboardId`, as a store. */
export function openInPlaceFor(dashboardId: string): Readable<OpenMap> {
  return readonly(storeOf(dashboardId));
}

/** The child folder open in place inside `folderId`, or null. */
export function openChildOf(dashboardId: string, folderId: string): string | null {
  return get(storeOf(dashboardId))[folderId] ?? null;
}

/** Open `folderId` in place inside `parentId`; a sibling open there closes (one open per parent). */
export function openInPlace(dashboardId: string, parentId: string, folderId: string): void {
  const st = storeOf(dashboardId);
  const cur = get(st);
  if (cur[parentId] === folderId) return;
  st.set({ ...cur, [parentId]: folderId });
}

/** Close whatever is open in place inside `parentId` (it is drawn as its tile again). */
export function closeInPlace(dashboardId: string, parentId: string): void {
  const st = storeOf(dashboardId);
  const cur = get(st);
  if (!(parentId in cur)) return;
  const next = { ...cur };
  delete next[parentId];
  st.set(next);
}

/**
 * Folders `folderIds` were moved (a drag, cut/paste, Move to): any of them open in place closes, so a
 * folder never arrives somewhere already open. Done with the move, so it is never taken for "changed
 * elsewhere". Returns the parents closed.
 */
export function closeMovedOpen(dashboardId: string, folderIds: string[]): string[] {
  const moved = new Set(folderIds);
  const st = storeOf(dashboardId);
  const cur = get(st);
  const gone = Object.keys(cur).filter((p) => moved.has(cur[p]));
  if (gone.length === 0) return [];
  const next = { ...cur };
  for (const p of gone) delete next[p];
  st.set(next);
  return gone;
}

/**
 * A reload, an undo or an edit may delete, move or empty an open folder: every parent on `tab` whose
 * open child is no longer a folder directly inside it is closed (Review Focus 5). Returns the parents
 * closed (the caller says so). Parents not on this tab are left alone (they may be on another tab).
 */
export function pruneOpen(dashboardId: string, tab: LayoutTab): string[] {
  const st = storeOf(dashboardId);
  const cur = get(st);
  if (Object.keys(cur).length === 0) return [];
  const gone: string[] = [];
  const walk = (c: Container | undefined) => {
    for (const n of Array.isArray(c?.children) ? c!.children : []) {
      if (!n || (n as { kind?: unknown }).kind !== 'folder') continue;
      const f = n as FolderNode;
      const kids = Array.isArray(f.content?.children) ? f.content.children : [];
      const open = cur[f.id];
      if (open !== undefined) {
        const still = kids.some((k) => !!k && (k as { kind?: unknown }).kind === 'folder' && (k as FolderNode).id === open);
        if (!still) gone.push(f.id);
      }
      walk(f.content);
    }
  };
  walk(tab?.root);
  if (gone.length === 0) return [];
  const next = { ...cur };
  for (const p of gone) delete next[p];
  st.set(next);
  return gone;
}
