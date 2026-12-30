import { writable, readonly, get, type Readable, type Writable } from 'svelte/store';
import type { FolderItem, TreeDashboard, TreeItem, TreeTab } from '#lib/types/layout.ts';
import { minimisedPlacement } from '#lib/layout/geometry.ts';
import { forgetOpenInPlace, openInPlace, openInPlaceFor } from './openInPlace';

/**
 * How each folder is viewed. Nothing here is ever sent to the server or saved to the layout:
 * - the view: a folder open (true) or minimised (false) in view mode (absent = follow its saved `open`, its Starts).
 *   For this visit only (owner ruling 2026-11-19: one state for everyone): kept in memory, never in
 *   the browser's storage, so a reload shows every folder as it starts; entering edit mode drops it
 *   first (forgetTemporaryFolderViews), so edit mode shows the saved layout exactly as a reload would.
 *   An older build's stored views (hops.folderView.*) are ignored and removed quietly;
 * - the page each box shows: for this visit only too, never stored (it applies in edit mode too: it is
 *   how its contents are reached). An older build's stored pages (hops.folderNav.*) are removed quietly.
 * Which folder is open inside a folder is not remembered here: that is openInPlace (forgotten on reload).
 */
/** Per folder id: open (true) or minimised (false) in view mode this visit. */
type Views = Record<string, boolean>;
/** Per folder id: its page (> 0 only). */
export interface FolderNav {
  page: Record<string, number>;
}

const viewKey = (dashboardId: string) => `hops.folderView.${dashboardId}`;
const navKey = (dashboardId: string) => `hops.folderNav.${dashboardId}`;


/**
 * Views are for this visit only: an older build's stored views for the dashboard are removed (quietly: it
 * was a per-browser convenience, never data) and nothing is read from them.
 */
function loadViews(dashboardId: string): Views {
  try {
    localStorage.removeItem(viewKey(dashboardId));
  } catch {
    /* nsf: allow With storage blocked, nothing was stored to remove. */
  }
  return {};
}

/**
 * Remove an older build's leftovers from this browser's storage, quietly (each was a per-browser
 * convenience, never data): every key `isLeftover` names. The one way to do it, shared by every store
 * that has a leftover (the folder views and pages here; the signed-out buttons' old copy in config.ts).
 */
export function dropStoredLeftovers(isLeftover: (key: string) => boolean): void {
  try {
    const keys: string[] = [];
    for (let i = 0; i < localStorage.length; i++) {
      const k = localStorage.key(i);
      if (k && isLeftover(k)) keys.push(k);
    }
    for (const k of keys) localStorage.removeItem(k);
  } catch {
    /* nsf: allow With storage blocked, nothing was stored to remove. */
  }
}
// Every older build's stored folder views and pages (hops.folderView.*, hops.folderNav.*), once, at start.
dropStoredLeftovers((k) => k.startsWith('hops.folderView.') || k.startsWith('hops.folderNav.'));

/**
 * A folder's page is for this visit only too (one state for everyone, 2026-11-19): kept in memory, never
 * stored. It stays through edit mode (that is how a folder's contents are reached; nothing moves). An older
 * build's stored pages are removed quietly.
 */
function loadNav(dashboardId: string): FolderNav {
  try {
    localStorage.removeItem(navKey(dashboardId));
  } catch {
    /* nsf: allow With storage blocked, nothing was stored to remove. */
  }
  return { page: {} };
}

const viewStores = new Map<string, Writable<Views>>();
const navStores = new Map<string, Writable<FolderNav>>();
function viewsOf(dashboardId: string): Writable<Views> {
  let s = viewStores.get(dashboardId);
  if (!s) {
    s = writable<Views>(loadViews(dashboardId));
    viewStores.set(dashboardId, s);
  }
  return s;
}
function navOf(dashboardId: string): Writable<FolderNav> {
  let s = navStores.get(dashboardId);
  if (!s) {
    s = writable<FolderNav>(loadNav(dashboardId));
    navStores.set(dashboardId, s);
  }
  return s;
}

/** Test hook: forget every cached store (and any pending reveal) so the next read reloads from storage. */
export function resetFolderViewsForTests(): void {
  viewStores.clear();
  navStores.clear();
  pending.set([]);
}

export function folderViewFor(dashboardId: string): Readable<Views> {
  return readonly(viewsOf(dashboardId));
}

export function folderNavFor(dashboardId: string): Readable<FolderNav> {
  return readonly(navOf(dashboardId));
}

/** A folder opened or minimised in view mode: for this visit only (never stored). */
export function setFolderView(dashboardId: string, folderId: string, open: boolean): void {
  const st = viewsOf(dashboardId);
  st.set({ ...get(st), [folderId]: open });
}

/** Restore: forget the temporary view so the folder follows its saved Starts again. */
export function clearFolderView(dashboardId: string, folderId: string): void {
  const st = viewsOf(dashboardId);
  const next: Views = { ...get(st) };
  delete next[folderId];
  st.set(next);
}

/**
 * Entering edit mode: every temporary view-mode open or minimise is dropped first, folders opened inside
 * folders included, so edit mode (and view mode after it) shows each folder as it starts for everyone, as a
 * reload would. (A tab-level folder's page stays: it is where its contents are, and nothing moves.)
 */
export function forgetTemporaryFolderViews(): void {
  for (const st of viewStores.values()) st.set({});
  // Folders opened inside folders too: edit mode shows every folder as it starts, at every level.
  forgetOpenInPlace();
}

function setNav(dashboardId: string, change: (n: FolderNav) => void): void {
  const st = navOf(dashboardId);
  const cur = get(st);
  const next: FolderNav = { page: { ...cur.page } };
  change(next);
  st.set(next);
}

/** The page `folderId` shows (0 = the first, forgotten). A bad page is a caller bug: refused loudly. */
export function setFolderPage(dashboardId: string, folderId: string, page: number): void {
  if (!(Number.isInteger(page) && page >= 0)) throw new Error(`Folder page must be a whole number from 0, not ${page}`);
  setNav(dashboardId, (n) => {
    if (page === 0) delete n.page[folderId];
    else n.page[folderId] = page;
  });
}

/**
 * Forget this browser's memory of `folderIds` — open/minimised and page. A sub-folder
 * moved out to the tab is a minimised folder there, so an "open" remembered from before
 * must not draw it open. No memory of them: nothing is written.
 */
export function forgetFolderMemory(dashboardId: string, folderIds: string[]): void {
  const views = get(viewsOf(dashboardId));
  const nav = get(navOf(dashboardId));
  const ids = folderIds.filter((id) => id in views || id in nav.page);
  if (ids.length === 0) return;
  if (ids.some((id) => id in views)) {
    const next: Views = { ...views };
    for (const id of ids) delete next[id];
    viewsOf(dashboardId).set(next);
  }
  if (ids.some((id) => id in nav.page)) {
    setNav(dashboardId, (n) => {
      for (const id of ids) delete n.page[id];
    });
  }
}

/**
 * An item's page asked for (search, or an item just added or duplicated): the folder `folderId` flips to
 * the page holding `itemId` once it knows its pages — a box its own page (folderNav), a folder open in
 * place that pages its own items its page there (openInPlace.setInPlacePage).
 */
export interface PageReveal {
  dashboardId: string;
  folderId: string;
  itemId: string;
}
const pending = writable<PageReveal[]>([]);
/** The page reveals waiting, one per folder on the way to the item (outermost first). */
export const pageReveal: Readable<PageReveal[]> = readonly(pending);

/** Take the pending page reveal for `folderId` on `dashboardId`, if there is one (it is then gone). */
export function takePageReveal(dashboardId: string, folderId: string): PageReveal | null {
  const all = get(pending);
  const i = all.findIndex((r) => r.dashboardId === dashboardId && r.folderId === folderId);
  if (i < 0) return null;
  pending.set([...all.slice(0, i), ...all.slice(i + 1)]);
  return all[i];
}

/** Forget every pending page reveal (the item was not found, or the reveal gave up). */
export function clearPageReveal(): void {
  if (get(pending).length > 0) pending.set([]);
}

/**
 * Ask each folder of the chain (outermost first, ending with the folder that holds the item) for the page
 * holding the chain's next step, the last for the item itself. Nothing is opened. A box's page is how its
 * contents are reached; a folder open in place pages only when it is bigger than its parent's page.
 */
export function revealItemPage(dashboardId: string, folderIds: string[], itemId: string): void {
  if (folderIds.length === 0) return;
  // Only the folders that are shown take an ask (fix round 1): the box, then each folder open in place in
  // the one before it; past the first that is not open nothing is drawn, so nothing would ever take it.
  const open = get(openInPlaceFor(dashboardId));
  let shown = 1;
  while (shown < folderIds.length && open[folderIds[shown - 1]] === folderIds[shown]) shown++;
  const asks = folderIds.slice(0, shown).map((folderId, i) => ({ dashboardId, folderId, itemId: folderIds[i + 1] ?? itemId }));
  const ids = new Set(folderIds);
  pending.set([...get(pending).filter((r) => !(r.dashboardId === dashboardId && ids.has(r.folderId))), ...asks]);
}

/**
 * Search reveal: open the folder chain (outermost first, ending with the folder that holds the item)
 * in place — the box on the tab as this viewer's view, each folder inside it open in its parent
 * (openInPlace) — and ask each to flip to the page holding the chain's next step (revealItemPage). All
 * as if the user had done it. `view: false` (edit mode) leaves the box's open/minimised view alone.
 */
export function revealInFolders(
  dashboardId: string, folderIds: string[], itemId: string, opts: { view?: boolean } = {}
): void {
  if (folderIds.length === 0) return;
  // Edit mode opens the outermost folder in the draft instead (the caller), as its menu's Open does.
  if (opts.view !== false) setFolderView(dashboardId, folderIds[0], true);
  for (let i = 0; i + 1 < folderIds.length; i++) openInPlace(dashboardId, folderIds[i], folderIds[i + 1]);
  revealItemPage(dashboardId, folderIds, itemId);
}

/** Whether a folder is drawn open in place: this viewer's view when there is one, else its saved `open`. */
export function drawnOpen(folder: FolderItem, remembered: boolean | undefined): boolean {
  return remembered ?? folder.folder.open;
}

/** True when the remembered view differs from what the saved default would show (none saved: open). */
export function differsFromSaved(saved: boolean | undefined, remembered: boolean | undefined): boolean {
  return remembered !== undefined && remembered !== (saved ?? true);
}

/**
 * The tab as this viewer sees it: each remembered folder re-displayed. Every collapsed
 * folder on the tab (saved or minimised) shrinks to a tile of its own size
 * (geometry.minimisedPlacement) in the space it keeps; nothing else moves. Folders inside a
 * folder have no placement: only their display changes (and inside a folder every sub-folder is
 * drawn as its minimised tile anyway).
 * Ids with no folder in the tab are ignored silently (a deleted folder's memory).
 * Render-only: the input is never modified. Returns the SAME tab object only when the
 * tab has no effectively collapsed folder and no remembered view changes a display;
 * every effectively collapsed folder (saved or remembered) is always re-created with
 * its shrunken placement, so a tab holding one is always a new object (and so are its
 * containers on the path to that folder).
 */
export function applyFolderViews(_dash: TreeDashboard, tab: TreeTab, views: Views): TreeTab {
  function walk(list: TreeItem[] | undefined): TreeItem[] | undefined {
    const kids = Array.isArray(list) ? list : [];
    let changed = false;
    const next = kids.map((n: TreeItem) => {
      if (!n || (n as { kind?: unknown }).kind !== 'folder') return n;
      const f = n as FolderItem;
      const inner = walk(f.folder?.items);
      const innerChanged = inner !== f.folder?.items;
      const v = views[f.id];
      const open = drawnOpen(f, v);
      // ANY effectively collapsed folder on the tab (saved or remembered) is a tile of its own size; render-only.
      const shrink = !open && !!f.placement;
      let out = f;
      if (innerChanged || open !== f.folder.open || shrink) {
        out = { ...f, folder: { ...f.folder, open, ...(innerChanged ? { items: inner ?? [] } : {}) } } as FolderItem;
        if (shrink && f.placement) out.placement = minimisedPlacement(f.placement, f.size);
      }
      if (out !== f) changed = true;
      return out;
    });
    return changed ? next : list;
  }

  const items = walk(tab.items);
  return items === tab.items ? tab : { ...tab, items: items ?? [] };
}

/** A folder as drawn during a drag: the dragged ids left out of its flow (`applyDragOut`), for the drop's place. */
export type DrawnFolder = FolderItem & { dragOut?: string[] };

/**
 * The tab as a drag draws it while it holds folders open (Task 6, spec rule 12: the dragged item leaves
 * the flow, so an opening folder can't displace it). In each folder `inner` names (a parent with a folder
 * the drag opened in it), the dragged items AFTER that opened folder are left out of its flow — the ones
 * before it can't be moved by it, and leaving them in keeps the opened folder exactly where it was held.
 * Each such folder lists what it left out (`dragOut`), so a drop's place still counts in the real order.
 * Render-only; the input is never modified; the same tab when nothing changes.
 */
export function applyDragOut(tab: TreeTab, inner: Record<string, string>, dragged: readonly string[]): TreeTab {
  if (dragged.length === 0 || Object.keys(inner).length === 0) return tab;
  const out = new Set(dragged);
  function walk(list: TreeItem[] | undefined): TreeItem[] | undefined {
    const kids = Array.isArray(list) ? list : [];
    let changed = false;
    const next = kids.map((n: TreeItem) => {
      if (!n || (n as { kind?: unknown }).kind !== 'folder') return n;
      const f = n as FolderItem;
      const innerKids = walk(f.folder?.items);
      let part = innerKids !== f.folder?.items ? { ...f.folder, items: innerKids ?? [] } : f.folder;
      let left: string[] = [];
      const opened = inner[f.id];
      const ks = Array.isArray(part?.items) ? part.items : [];
      const at = opened !== undefined ? ks.findIndex((k) => (k as { id?: unknown } | null)?.id === opened) : -1;
      if (at >= 0) {
        left = ks.slice(at + 1).filter((k) => !!k && out.has((k as TreeItem).id)).map((k) => (k as TreeItem).id);
        if (left.length > 0) part = { ...part, items: ks.filter((k, i) => i <= at || !(k && out.has((k as TreeItem).id))) };
      }
      if (part === f.folder) return f;
      changed = true;
      return { ...f, folder: part, ...(left.length > 0 ? { dragOut: left } : {}) } as DrawnFolder;
    });
    return changed ? next : list;
  }
  const items = walk(tab.items);
  return items === tab.items ? tab : { ...tab, items: items ?? [] };
}

/** Context TabCanvas gives its folders: the viewer's remembered view and the saved default. */
export const FOLDER_VIEW_CONTEXT = 'hops.folderViewContext';
export interface FolderViewContext {
  dashboardId: string;
  /** This viewer's view: open (true), minimised (false), or none. */
  remembered(folderId: string): boolean | undefined;
  /** The folder's saved `open` (before this viewer's choice was applied). */
  saved(folderId: string): boolean | undefined;
}
