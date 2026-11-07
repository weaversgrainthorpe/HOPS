import { writable, readonly, get, type Readable, type Writable } from 'svelte/store';
import type { Container, FolderNode, LayoutDashboard, LayoutTab } from '$lib/types/layout';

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

/**
 * The page each folder open in place shows when it is bigger than a whole page of its parent and pages
 * its own items (inPlace.pagedBlock; batch D): per open folder id, its page (> 0 only). Viewing state,
 * like the box's page, but never written to storage: it is forgotten when the folder closes (and on
 * reload, which closes it), so reopening shows its first page.
 */
type PageMap = Record<string, number>;
const pageStores = new Map<string, Writable<PageMap>>();
function pagesOf(dashboardId: string): Writable<PageMap> {
  let s = pageStores.get(dashboardId);
  if (!s) {
    s = writable<PageMap>({});
    pageStores.set(dashboardId, s);
  }
  return s;
}

/** Every open folder's own page on `dashboardId` (absent: its first), as a store. */
export function inPlacePagesFor(dashboardId: string): Readable<PageMap> {
  return readonly(pagesOf(dashboardId));
}

/** The page folder `folderId`, open in place, shows (0 = the first). A bad page is a caller bug: refused loudly. */
export function setInPlacePage(dashboardId: string, folderId: string, page: number): void {
  if (!(Number.isInteger(page) && page >= 0)) throw new Error(`Folder page must be a whole number from 0, not ${page}`);
  const st = pagesOf(dashboardId);
  const cur = get(st);
  if ((cur[folderId] ?? 0) === page) return;
  const next = { ...cur };
  if (page === 0) delete next[folderId];
  else next[folderId] = page;
  st.set(next);
}

/** The open map changes to `next`: any folder no longer open forgets its page. */
function commit(dashboardId: string, next: OpenMap): void {
  storeOf(dashboardId).set(next);
  const ps = pagesOf(dashboardId);
  const cur = get(ps);
  const open = new Set(Object.values(next));
  const gone = Object.keys(cur).filter((id) => !open.has(id));
  if (gone.length === 0) return;
  const kept = { ...cur };
  for (const id of gone) delete kept[id];
  ps.set(kept);
}

/** Test hook: a fresh start, as after a reload. */
export function resetOpenInPlaceForTests(): void {
  stores.clear();
  pageStores.clear();
}

/** Every parent's open child on `dashboardId`, as a store. */
export function openInPlaceFor(dashboardId: string): Readable<OpenMap> {
  return readonly(storeOf(dashboardId));
}

/** The child folder open in place inside `folderId`, or null. */
export function openChildOf(dashboardId: string, folderId: string): string | null {
  return get(storeOf(dashboardId))[folderId] ?? null;
}

/** Drop `parentId`'s open child from `m`, and everything open below it (the chain it heads). */
function dropChain(m: OpenMap, parentId: string): void {
  const seen = new Set<string>();
  for (let at: string | undefined = parentId; at !== undefined && !seen.has(at); ) {
    seen.add(at);
    const child: string | undefined = m[at];
    delete m[at];
    at = child;
  }
}

/**
 * Open `folderId` in place inside `parentId`; a sibling open there closes, and so does everything that
 * was open inside that sibling (one open per parent; reopened, a folder shows closed inside).
 */
export function openInPlace(dashboardId: string, parentId: string, folderId: string): void {
  const cur = get(storeOf(dashboardId));
  if (cur[parentId] === folderId) return;
  const next = { ...cur };
  dropChain(next, parentId);
  next[parentId] = folderId;
  commit(dashboardId, next);
}

/**
 * Close whatever is open in place inside `parentId` (it is drawn as its tile again), and every folder
 * open below it, so reopening it shows it closed inside. Minimising a box closes its whole chain too.
 */
export function closeInPlace(dashboardId: string, parentId: string): void {
  const cur = get(storeOf(dashboardId));
  if (!(parentId in cur)) return;
  const next = { ...cur };
  dropChain(next, parentId);
  commit(dashboardId, next);
}

/**
 * Folders `folderIds` were moved (a drag, cut/paste, Move to): any of them open in place closes, so a
 * folder never arrives somewhere already open. Done with the move, so it is never taken for "changed
 * elsewhere". Returns the parents closed.
 */
export function closeMovedOpen(dashboardId: string, folderIds: string[]): string[] {
  const moved = new Set(folderIds);
  const cur = get(storeOf(dashboardId));
  const gone = Object.keys(cur).filter((p) => moved.has(cur[p]));
  if (gone.length === 0) return [];
  const next = { ...cur };
  for (const p of gone) dropChain(next, p);
  commit(dashboardId, next);
  return gone;
}

/**
 * A reload, an undo or an edit may delete, move or empty an open folder: every parent on `tab` whose
 * open child is no longer a folder directly inside it is closed (Review Focus 5), with everything open
 * below it. A parent that is no longer anywhere on the dashboard (`dash`, when given) is dropped too.
 * Returns the parents closed on this tab (the caller says so). Parents on other tabs are left alone.
 */
export function pruneOpen(dashboardId: string, tab: LayoutTab, dash?: LayoutDashboard): string[] {
  const cur = get(storeOf(dashboardId));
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
  // Parents gone from the whole dashboard (deleted, with nothing left to say on this tab).
  const orphans: string[] = [];
  if (dash) {
    const ids = new Set<string>();
    const all = (c: Container | undefined) => {
      for (const n of Array.isArray(c?.children) ? c!.children : []) {
        if (!n || (n as { kind?: unknown }).kind !== 'folder') continue;
        ids.add((n as FolderNode).id);
        all((n as FolderNode).content);
      }
    };
    for (const t of Array.isArray(dash.tabs) ? dash.tabs : []) all(t?.root);
    for (const p of Object.keys(cur)) if (!ids.has(p) && !gone.includes(p)) orphans.push(p);
  }
  if (gone.length === 0 && orphans.length === 0) return [];
  const next = { ...cur };
  for (const p of [...gone, ...orphans]) dropChain(next, p);
  commit(dashboardId, next);
  return gone;
}
