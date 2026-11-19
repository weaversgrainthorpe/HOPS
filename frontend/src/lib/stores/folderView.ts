import { writable, readonly, get, type Readable, type Writable } from 'svelte/store';
import type { Container, FolderNode, LayoutDashboard, LayoutNode, LayoutTab } from '$lib/types/layout';
import { minimisedPlacement } from '$lib/layout/geometry';
import { openInPlace, openInPlaceFor } from './openInPlace';

/**
 * How each folder is viewed. Nothing here is ever sent to the server or saved to the layout:
 * - the view: a folder minimised or open in view mode (absent = follow the saved `display`, its Starts).
 *   For this visit only (owner ruling 2026-11-19: one state for everyone): kept in memory, never in
 *   the browser's storage, so a reload shows every folder as it starts; entering edit mode drops it
 *   first (forgetTemporaryFolderViews), so edit mode shows the saved layout exactly as a reload would.
 *   An older build's stored views (hops.folderView.*) are ignored and removed quietly;
 * - the page each box shows (it applies in edit mode too: it is how its contents are reached).
 * Two states only: a "maximised" written by an older build reads as open. Which folder is open inside
 * a folder is not remembered here: that is openInPlace (forgotten on reload). An older build's drill
 * memory is ignored when read and dropped at the next write.
 */
export type FolderViewState = 'collapsed' | 'expanded';
type Views = Record<string, FolderViewState>;
/** Per folder id: its page (> 0 only). */
export interface FolderNav {
  page: Record<string, number>;
}

const viewKey = (dashboardId: string) => `hops.folderView.${dashboardId}`;
const navKey = (dashboardId: string) => `hops.folderNav.${dashboardId}`;

// Per-browser memory only (localStorage). Unreadable, corrupt or unwritable storage deliberately
// degrades to in-memory state, no error: this is a viewing convenience, not data.
function read(key: string): unknown {
  let raw: string | null = null;
  try {
    raw = localStorage.getItem(key);
  } catch {
    return null;
  }
  if (!raw) return null;
  try {
    return JSON.parse(raw);
  } catch {
    return null;
  }
}

function write(key: string, v: unknown): void {
  try {
    localStorage.setItem(key, JSON.stringify(v));
  } catch {
    /* in-memory only (storage full, blocked or private mode) */
  }
}

const isRecord = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);
const isPage = (v: unknown): v is number => typeof v === 'number' && Number.isInteger(v) && v > 0;

/**
 * Views are for this visit only: an older build's stored views for the dashboard are removed (quietly: it
 * was a per-browser convenience, never data) and nothing is read from them.
 */
function loadViews(dashboardId: string): Views {
  try {
    localStorage.removeItem(viewKey(dashboardId));
  } catch {
    /* storage blocked: nothing stored to remove */
  }
  return {};
}

/** Remove every older build's stored folder views (hops.folderView.*), quietly; once, at start. */
function dropStoredViews(): void {
  try {
    const keys: string[] = [];
    for (let i = 0; i < localStorage.length; i++) {
      const k = localStorage.key(i);
      if (k && k.startsWith('hops.folderView.')) keys.push(k);
    }
    for (const k of keys) localStorage.removeItem(k);
  } catch {
    /* storage blocked: nothing stored to remove */
  }
}
dropStoredViews();

function loadNav(dashboardId: string): FolderNav {
  const parsed = read(navKey(dashboardId));
  const out: FolderNav = { page: {} };
  if (!isRecord(parsed)) return out;
  if (isRecord(parsed.page)) for (const [id, v] of Object.entries(parsed.page)) if (isPage(v)) out.page[id] = v;
  // An older build's `drill` (folders drilled into) is ignored: inner folders now open in place.
  return out;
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
export function setFolderView(dashboardId: string, folderId: string, s: FolderViewState): void {
  const st = viewsOf(dashboardId);
  st.set({ ...get(st), [folderId]: s });
}

/** Restore: forget the temporary view so the folder follows its saved Starts again. */
export function clearFolderView(dashboardId: string, folderId: string): void {
  const st = viewsOf(dashboardId);
  const next: Views = { ...get(st) };
  delete next[folderId];
  st.set(next);
}

/**
 * Entering edit mode: every temporary view-mode open or minimise is dropped first, so edit mode (and view
 * mode after it) shows each folder as it starts for everyone, as a reload would.
 */
export function forgetTemporaryFolderViews(): void {
  for (const st of viewStores.values()) st.set({});
}

function setNav(dashboardId: string, change: (n: FolderNav) => void): void {
  const st = navOf(dashboardId);
  const cur = get(st);
  const next: FolderNav = { page: { ...cur.page } };
  change(next);
  st.set(next);
  write(navKey(dashboardId), next);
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
  if (opts.view !== false) setFolderView(dashboardId, folderIds[0], 'expanded');
  for (let i = 0; i + 1 < folderIds.length; i++) openInPlace(dashboardId, folderIds[i], folderIds[i + 1]);
  revealItemPage(dashboardId, folderIds, itemId);
}

/** How a folder is drawn in place. */
export function effectiveDisplay(folder: FolderNode, remembered: FolderViewState | undefined): 'collapsed' | 'expanded' {
  if (remembered === 'collapsed') return 'collapsed';
  if (remembered === 'expanded') return 'expanded';
  return folder.display === 'collapsed' ? 'collapsed' : 'expanded';
}

/** True when the remembered view differs from what the saved default would show. */
export function differsFromSaved(saved: FolderNode['display'] | undefined, remembered: FolderViewState | undefined): boolean {
  if (remembered === undefined) return false;
  const savedState: FolderViewState = saved === 'collapsed' ? 'collapsed' : 'expanded';
  return remembered !== savedState;
}

/** Outermost-first chain of folders ending at `id`, or null when it is not under `c`. */
export function findFolderChain(c: Container | undefined, id: string): FolderNode[] | null {
  const kids = Array.isArray(c?.children) ? c!.children : [];
  for (const n of kids) {
    if (!n || (n as { kind?: unknown }).kind !== 'folder') continue;
    const f = n as FolderNode;
    if (f.id === id) return [f];
    const inner = findFolderChain(f.content, id);
    if (inner) return [f, ...inner];
  }
  return null;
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
export function applyFolderViews(_dash: LayoutDashboard, tab: LayoutTab, views: Views): LayoutTab {
  function walk(c: Container): Container {
    const kids = Array.isArray(c?.children) ? c.children : [];
    let changed = false;
    const next = kids.map((n: LayoutNode) => {
      if (!n || (n as { kind?: unknown }).kind !== 'folder') return n;
      const f = n as FolderNode;
      const inner = f.content ? walk(f.content) : f.content;
      const v = views[f.id];
      const display = v === undefined ? f.display : effectiveDisplay(f, v);
      // ANY effectively collapsed folder on the tab (saved or remembered) is a tile of its own size; render-only.
      const shrink = display === 'collapsed' && !!f.placement;
      let out = f;
      if (inner !== f.content || display !== f.display || shrink) {
        out = { ...f, display, ...(inner !== f.content ? { content: inner } : {}) } as FolderNode;
        if (shrink && f.placement) out.placement = minimisedPlacement(f.placement, f.size);
      }
      if (out !== f) changed = true;
      return out;
    });
    return changed ? { ...c, children: next } : c;
  }

  const root = walk(tab.root);
  return root === tab.root ? tab : { ...tab, root };
}

/** A folder as drawn during a drag: the dragged ids left out of its flow (`applyDragOut`), for the drop's place. */
export type DrawnFolder = FolderNode & { dragOut?: string[] };

/**
 * The tab as a drag draws it while it holds folders open (Task 6, spec rule 12: the dragged item leaves
 * the flow, so an opening folder can't displace it). In each folder `inner` names (a parent with a folder
 * the drag opened in it), the dragged items AFTER that opened folder are left out of its flow — the ones
 * before it can't be moved by it, and leaving them in keeps the opened folder exactly where it was held.
 * Each such folder lists what it left out (`dragOut`), so a drop's place still counts in the real order.
 * Render-only; the input is never modified; the same tab when nothing changes.
 */
export function applyDragOut(tab: LayoutTab, inner: Record<string, string>, dragged: readonly string[]): LayoutTab {
  if (dragged.length === 0 || Object.keys(inner).length === 0) return tab;
  const out = new Set(dragged);
  function walk(c: Container): Container {
    const kids = Array.isArray(c?.children) ? c.children : [];
    let changed = false;
    const next = kids.map((n: LayoutNode) => {
      if (!n || (n as { kind?: unknown }).kind !== 'folder') return n;
      const f = n as FolderNode;
      let content = f.content ? walk(f.content) : f.content;
      let left: string[] = [];
      const opened = inner[f.id];
      const ks = Array.isArray(content?.children) ? content.children : [];
      const at = opened !== undefined ? ks.findIndex((k) => (k as { id?: unknown } | null)?.id === opened) : -1;
      if (at >= 0) {
        left = ks.slice(at + 1).filter((k) => !!k && out.has((k as LayoutNode).id)).map((k) => (k as LayoutNode).id);
        if (left.length > 0) content = { ...content, children: ks.filter((k, i) => i <= at || !(k && out.has((k as LayoutNode).id))) };
      }
      if (content === f.content) return f;
      changed = true;
      return { ...f, content, ...(left.length > 0 ? { dragOut: left } : {}) } as DrawnFolder;
    });
    return changed ? { ...c, children: next } : c;
  }
  const root = walk(tab.root);
  return root === tab.root ? tab : { ...tab, root };
}

/** Context TabCanvas gives its folders: the viewer's remembered view and the saved default. */
export const FOLDER_VIEW_CONTEXT = 'hops.folderViewContext';
export interface FolderViewContext {
  dashboardId: string;
  remembered(folderId: string): FolderViewState | undefined;
  /** The folder's saved `display` (before this viewer's choice was applied). */
  saved(folderId: string): FolderNode['display'] | undefined;
}
