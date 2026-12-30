import { derived, writable, readonly, get, type Readable, type Writable } from 'svelte/store';
import type { FolderItem, TreeDashboard, TreeItem, TreeTab } from '#lib/types/layout.ts';

/**
 * The drag's own layer (Task 6): folders a drag has opened by holding over them, drawn open for that
 * drag only. Never saved, never in undo, never in this browser's memory: openInPlaceFor and
 * inPlacePagesFor show it merged over the real state while it lasts, and the drag discards it when it
 * ends (it keeps only what a drop landed inside — dragController). `inner`: per parent folder, the child
 * it opened there (it replaces that parent's own open child for the drag: one open per parent);
 * `boxes`: closed folders on the tab drawn open (TabCanvas); `pages`: the page a folder shows while the
 * layer lasts (a box following a folder the drag opened on its next page), never this browser's page.
 */
export interface DragOpenLayer {
  dashboardId: string;
  inner: Record<string, string>;
  boxes: string[];
  pages: Record<string, number>;
}
const layer = writable<DragOpenLayer | null>(null);
/** The drag's layer, or null when no drag has opened anything. */
export const dragOpenLayer: Readable<DragOpenLayer | null> = readonly(layer);

/** The drag opened these folders (each in `parent`: a folder id, or null for a closed folder on the tab). */
export function setDragOpens(dashboardId: string, opens: readonly { id: string; parent: string | null }[]): void {
  const cur = get(layer);
  const base = cur && cur.dashboardId === dashboardId ? cur : { dashboardId, inner: {}, boxes: [], pages: {} };
  const inner: Record<string, string> = {};
  const boxes: string[] = [];
  for (const o of opens) {
    if (o.parent === null) boxes.push(o.id);
    else inner[o.parent] = o.id;
  }
  if (cur && cur === base && JSON.stringify(cur.inner) === JSON.stringify(inner) && cur.boxes.join() === boxes.join()) return;
  layer.set({ ...base, inner, boxes });
}

/** While the layer lasts: the page `folderId` shows (never this browser's memory). */
export function setDragPage(dashboardId: string, folderId: string, page: number): void {
  if (!(Number.isInteger(page) && page >= 0)) throw new Error(`Folder page must be a whole number from 0, not ${page}`);
  const cur = get(layer) ?? { dashboardId, inner: {}, boxes: [], pages: {} };
  if (cur.dashboardId !== dashboardId || cur.pages[folderId] === page) return;
  layer.set({ ...cur, pages: { ...cur.pages, [folderId]: page } });
}

/** True while a drag's layer is drawn on `dashboardId`: pages turned then belong to it (setDragPage). */
export function dragLayerOn(dashboardId: string): boolean {
  return get(layer)?.dashboardId === dashboardId;
}

/** The drag ended: its layer is discarded (returned, so the caller can keep what a drop landed inside). */
export function clearDragOpens(): DragOpenLayer | null {
  const cur = get(layer);
  if (cur) layer.set(null);
  return cur;
}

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
 * its own items (inPlace.pagedFolder; batch D): per open folder id, its page (> 0 only). Viewing state,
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

const mergedPages = new Map<string, Readable<PageMap>>();
/** Every open folder's own page on `dashboardId` (absent: its first), as a store — a drag's layer's pages over them. */
export function inPlacePagesFor(dashboardId: string): Readable<PageMap> {
  let s = mergedPages.get(dashboardId);
  if (!s) {
    s = derived([pagesOf(dashboardId), layer], ([p, l]) =>
      l && l.dashboardId === dashboardId && Object.keys(l.pages).length > 0 ? { ...p, ...l.pages } : p
    );
    mergedPages.set(dashboardId, s);
  }
  return s;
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

/**
 * Entering edit mode (owner ruling 2026-11-19, one state for everyone): every folder opened inside a folder
 * in view mode closes, so edit mode shows the saved layout as a reload would. Their pages go with them.
 * The same when unsaved changes are dropped (editSession's close).
 */
export function forgetOpenInPlace(): void {
  for (const s of stores.values()) s.set({});
  for (const s of pageStores.values()) s.set({});
}

/** Test hook: a fresh start, as after a reload. */
export function resetOpenInPlaceForTests(): void {
  stores.clear();
  pageStores.clear();
  merged.clear();
  mergedPages.clear();
  layer.set(null);
}

const merged = new Map<string, Readable<OpenMap>>();
/**
 * Every parent's open child on `dashboardId`, as a store: the real state with a drag's layer over it
 * (a folder the drag opened replaces its parent's own open child while the drag lasts).
 */
export function openInPlaceFor(dashboardId: string): Readable<OpenMap> {
  let s = merged.get(dashboardId);
  if (!s) {
    s = derived([storeOf(dashboardId), layer], ([m, l]) =>
      l && l.dashboardId === dashboardId && Object.keys(l.inner).length > 0 ? { ...m, ...l.inner } : m
    );
    merged.set(dashboardId, s);
  }
  return s;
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
export function pruneOpen(dashboardId: string, tab: TreeTab, dash?: TreeDashboard): string[] {
  const cur = get(storeOf(dashboardId));
  if (Object.keys(cur).length === 0) return [];
  const gone: string[] = [];
  const walk = (items: TreeItem[] | undefined) => {
    for (const n of Array.isArray(items) ? items : []) {
      if (!n || (n as { kind?: unknown }).kind !== 'folder') continue;
      const f = n as FolderItem;
      const kids = Array.isArray(f.folder?.items) ? f.folder.items : [];
      const open = cur[f.id];
      if (open !== undefined) {
        const still = kids.some((k) => !!k && (k as { kind?: unknown }).kind === 'folder' && (k as FolderItem).id === open);
        if (!still) gone.push(f.id);
      }
      walk(f.folder?.items);
    }
  };
  walk(tab?.items);
  // Parents gone from the whole dashboard (deleted, with nothing left to say on this tab).
  const orphans: string[] = [];
  if (dash) {
    const ids = new Set<string>();
    const all = (items: TreeItem[] | undefined) => {
      for (const n of Array.isArray(items) ? items : []) {
        if (!n || (n as { kind?: unknown }).kind !== 'folder') continue;
        ids.add((n as FolderItem).id);
        all((n as FolderItem).folder?.items);
      }
    };
    for (const t of Array.isArray(dash.tabs) ? dash.tabs : []) all(t?.items);
    for (const p of Object.keys(cur)) if (!ids.has(p) && !gone.includes(p)) orphans.push(p);
  }
  if (gone.length === 0 && orphans.length === 0) return [];
  const next = { ...cur };
  for (const p of [...gone, ...orphans]) dropChain(next, p);
  commit(dashboardId, next);
  return gone;
}
