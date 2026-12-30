/**
 * Pure tree operations for the layout editor. Every function takes a
 * TreeDashboard (or a list of items) and returns a NEW value; inputs are never
 * mutated. Invalid operations throw TreeOpError with a user-facing message.
 *
 * Two kinds of place for items (one folder model):
 * - a TAB's items: a 48-column grid of placed items. Gaps persist: moving or deleting never shifts
 *   any other node; only pushAside (an explicit reflow for a drop target) relocates displaced
 *   nodes. A tile on a tab always takes its Size's span (S 2 x 2, S+ 3 x 3, M 4 x 4, M+ 6 x 6, L 8 x 8).
 * - a FOLDER's items (folder.items): an ORDERED list with no placements. Items are inserted at an index.
 */
import type { FolderItem, TreeDashboard, TreeItem, TreeTab, PlacedItem, GridBox } from '../types/layout';
import {
  ROOT_COLUMNS, SHAPE_CREATED, clampPlacement, defaultFolderBox, folderMinCells, isFolderShape, isPlaced,
  isTabPosition, sizeOf, sizeSpan, tabSpan, boxOf, placeFor
} from '../layout/geometry';
import { itemSizingOf } from '../layout/inPlace';
import { landingProblem } from './bounds';
import { copyNameFitting, copyNames } from './copyName';
import { ITEM_KINDS } from '#lib/generated/lists.ts';
import { named } from '#lib/utils/untitled.ts';

export type ContainerRef = { tabId: string; folderId?: string }; // folderId absent = tab root
export interface NodeLocation { tabId: string; folderChain: string[]; index: number }
/** Where items go: placements on a tab (one per item), or an index in a folder's order. */
export type Where = GridBox[] | number;

export class TreeOpError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'TreeOpError';
  }
}

/** A failure's words: HOPS's own refusal, else `fallback` (the program's own text goes to the browser's console only). */
export function refusalWords(e: unknown, fallback: string): string {
  if (e instanceof TreeOpError) return e.message;
  console.error(fallback, e);
  return fallback;
}

// ---------------------------------------------------------------- ids

export function newNodeId(kind: 'tile' | 'folder' | 'tab'): string {
  const c = (globalThis as { crypto?: { randomUUID?: () => string } }).crypto;
  if (c && typeof c.randomUUID === 'function') return `${kind}-${c.randomUUID()}`;
  return `${kind}-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 12)}`;
}

/** An id absent from `used`; adds it to `used`. */
function uniqueId(kind: 'tile' | 'folder', used: Set<string>): string {
  for (let i = 0; i < 1000; i++) {
    const id = newNodeId(kind);
    if (!used.has(id)) {
      used.add(id);
      return id;
    }
  }
  throw new TreeOpError("HOPS couldn't add that just now. Try again.");
}

// ---------------------------------------------------------------- lookup

/** A tab's tiles and folders, in order. */
function tabItems(t: TreeTab | undefined): TreeItem[] {
  return Array.isArray(t?.items) ? (t as TreeTab).items : [];
}

/** A folder's tiles and folders, in order. */
function folderItems(f: FolderItem | undefined): TreeItem[] {
  return Array.isArray(f?.folder?.items) ? (f as FolderItem).folder.items : [];
}

function findTab(d: TreeDashboard, tabId: string): TreeTab {
  const t = d.tabs.find((x) => x.id === tabId);
  if (!t) throw new TreeOpError('That tab no longer exists.');
  return t;
}

/** Folder chain (outermost first) leading to the folder with this id, or undefined. */
function folderPath(children: TreeItem[], folderId: string): FolderItem[] | undefined {
  for (const n of children) {
    if (n.kind !== 'folder') continue;
    if (n.id === folderId) return [n];
    const sub = folderPath(folderItems(n), folderId);
    if (sub) return [n, ...sub];
  }
  return undefined;
}

interface Resolved { tab: TreeTab; chain: FolderItem[]; items: TreeItem[]; folder?: FolderItem }

function resolveRef(d: TreeDashboard, ref: ContainerRef): Resolved {
  const tab = findTab(d, ref.tabId);
  if (ref.folderId === undefined) return { tab, chain: [], items: tabItems(tab) };
  const chain = folderPath(tabItems(tab), ref.folderId);
  if (!chain) throw new TreeOpError('That folder no longer exists.');
  const folder = chain[chain.length - 1];
  return { tab, chain, items: folderItems(folder), folder };
}

/**
 * The items of the place a ref names (throws TreeOpError if gone): a tab's (`columns`: its grid's,
 * ROOT_COLUMNS) or a folder's, in order (`columns` 0: it has none).
 */
export function resolveContainer(
  d: TreeDashboard, ref: ContainerRef
): { kind: 'tab' | 'folder'; items: TreeItem[]; columns: number; folder?: FolderItem } {
  const r = resolveRef(d, ref);
  return r.folder
    ? { kind: 'folder', items: r.items, columns: 0, folder: r.folder }
    : { kind: 'tab', items: r.items, columns: ROOT_COLUMNS };
}

/**
 * The level a container's items are at: 1 on a tab, one below the folder inside a folder. (It lives
 * here, not in bounds.ts, so bounds.ts imports nothing from treeOps: no import cycle.)
 */
export function childLevel(d: TreeDashboard, folderId?: string): number {
  if (folderId === undefined) return 1;
  const loc = locate(d, folderId);
  return loc ? loc.folderChain.length + 2 : 1;
}

export function locate(d: TreeDashboard, nodeId: string): NodeLocation | undefined {
  const walk = (children: TreeItem[], chain: string[]): { chain: string[]; index: number } | undefined => {
    for (let i = 0; i < children.length; i++) {
      const n = children[i];
      if (n.id === nodeId) return { chain, index: i };
      if (n.kind === 'folder') {
        const r = walk(folderItems(n), [...chain, n.id]);
        if (r) return r;
      }
    }
    return undefined;
  };
  for (const t of d.tabs) {
    const r = walk(tabItems(t), []);
    if (r) return { tabId: t.id, folderChain: r.chain, index: r.index };
  }
  return undefined;
}

export function isDescendant(d: TreeDashboard, ancestorFolderId: string, nodeId: string): boolean {
  const loc = locate(d, nodeId);
  return !!loc && loc.folderChain.includes(ancestorFolderId);
}

function findNode(d: TreeDashboard, id: string): TreeItem {
  const loc = locate(d, id);
  if (!loc) throw new TreeOpError('That tile or folder is no longer on this dashboard.');
  const tab = findTab(d, loc.tabId);
  let list = tabItems(tab);
  for (const fid of loc.folderChain) list = folderItems(list.find((n) => n.id === fid) as FolderItem);
  return list[loc.index];
}

function mustFind(d: TreeDashboard, ids: string[]): TreeItem[] {
  if (new Set(ids).size !== ids.length) throw new TreeOpError('The same tile or folder was selected twice.');
  return ids.map((id) => findNode(d, id));
}

function refOf(loc: NodeLocation): ContainerRef {
  const folderId = loc.folderChain[loc.folderChain.length - 1];
  return folderId === undefined ? { tabId: loc.tabId } : { tabId: loc.tabId, folderId };
}

// ---------------------------------------------------------------- immutable rewriting

/** Rewrite every container's children list through `fn` (depth-first, children first). */
function mapChildren(children: TreeItem[], fn: (n: TreeItem) => TreeItem | null): TreeItem[] {
  const out: TreeItem[] = [];
  for (const n of children) {
    const inner: TreeItem =
      n.kind === 'folder' ? { ...n, folder: { ...n.folder, items: mapChildren(folderItems(n), fn) } } : n;
    const r = fn(inner);
    if (r) out.push(r);
  }
  return out;
}

function mapTabs(d: TreeDashboard, fn: (n: TreeItem) => TreeItem | null): TreeDashboard {
  return { ...d, tabs: d.tabs.map((t) => ({ ...t, items: mapChildren(tabItems(t), fn) })) };
}

/** Replace the items of the place at `ref` with fn(items). */
function editContainer(d: TreeDashboard, ref: ContainerRef, fn: (items: TreeItem[]) => TreeItem[]): TreeDashboard {
  const r = resolveRef(d, ref);
  const chainIds = r.chain.map((f) => f.id);
  const rewrite = (items: TreeItem[], rest: string[]): TreeItem[] => {
    if (rest.length === 0) return fn(items);
    return items.map((n) =>
      n.kind === 'folder' && n.id === rest[0] ? { ...n, folder: { ...n.folder, items: rewrite(folderItems(n), rest.slice(1)) } } : n
    );
  };
  return { ...d, tabs: d.tabs.map((t) => (t.id === ref.tabId ? { ...t, items: rewrite(tabItems(t), chainIds) } : t)) };
}

function removeIds(d: TreeDashboard, ids: Set<string>): TreeDashboard {
  return mapTabs(d, (n) => (ids.has(n.id) ? null : n));
}

// ---------------------------------------------------------------- shapes per level

/** A node as it sits in a folder: no placement. Its own size is kept. */
function unplaced(n: TreeItem): TreeItem {
  if (!('placement' in n)) return n;
  const out = { ...n } as Record<string, unknown>;
  delete out.placement;
  return out as unknown as TreeItem;
}

/**
 * A node as it sits on a tab at `at`: validated inside the columns; a tile must be asked at exactly
 * its Size's span (its size is the truth) — any other footprint is REFUSED, never silently
 * resized, so a preview can never show one footprint and commit another; a folder arriving from
 * inside a folder is minimised.
 */
function placedOnTab(n: TreeItem, at: GridBox, cols: number, fromFolder: boolean): TreeItem {
  finitePlacement(at);
  if (n.kind !== 'folder') {
    const span = sizeSpan(n.size);
    // A note may be wider than its Size (Task 108: a wide note, its height following its text).
    const wideNote = n.kind === 'note' && at.w > span && at.h >= 1;
    if ((at.w !== span || at.h !== span) && !wideNote) {
      const name = sizeOf(n.size);
      throw new TreeOpError(
        `A ${name[0].toUpperCase()}${name.slice(1)} tile is always the square its Size gives it, so it can't go on a tab at another size. Nothing was moved.`
      );
    }
  }
  const p: GridBox = { x: at.x, y: at.y, w: at.w, h: at.h };
  if (!Number.isInteger(p.x) || !Number.isInteger(p.y) || !Number.isInteger(p.w) || !Number.isInteger(p.h)) {
    throw new TreeOpError('That position is not valid.');
  }
  if (p.x < 0 || p.y < 0 || p.w < 1 || p.h < 1 || p.x + p.w > cols) {
    throw new TreeOpError('That position is outside the grid.');
  }
  if (n.kind === 'folder' && fromFolder) {
    // Out of a folder it has no box of its own: it is given its default box (tabSpan), never one below
    // its minimum — a smaller one is refused, never silently grown.
    const min = folderMinCells(n);
    if (p.w < min.w || p.h < min.h) {
      throw new TreeOpError(
        `"${named(n.name)}" is too small to open on a tab: it needs more room to show what's in it. Nothing was moved.`
      );
    }
    // On a tab it has no most per page (only a folder inside a folder has one): left out, as a save would drop it
    // (decision 4).
    const { maxTiles: _inner, ...part } = n.folder;
    return { ...n, folder: { ...part, open: false }, placement: p };
  }
  return { ...n, placement: placeFor(n, p) } as TreeItem;
}

function finitePlacement(p: GridBox): void {
  for (const k of ['x', 'y', 'w', 'h'] as const) {
    if (typeof p?.[k] !== 'number' || !Number.isFinite(p[k])) throw new TreeOpError('That position is not valid.');
  }
}

/** An index into a folder's order: a whole number (clamped to the list by the insert). */
function checkIndex(i: unknown): number {
  if (typeof i !== 'number' || !Number.isInteger(i)) throw new TreeOpError('That position in the folder is not valid.');
  return i;
}

const END = Number.MAX_SAFE_INTEGER;

// ---------------------------------------------------------------- grid overlap contract

const overlaps = (a: GridBox, b: GridBox): boolean =>
  a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

/**
 * A tab never holds overlapping items. Throws "That space is taken" if any node in `only`
 * (default: all) overlaps another. Checking only the changed ids keeps legacy overlaps elsewhere
 * from blocking unrelated edits.
 */
export function assertGridNoOverlap(items: TreeItem[], only?: Set<string>): void {
  const cols = ROOT_COLUMNS;
  const nodes = items.filter(isPlaced).map((n) => ({ id: n.id, p: clampPlacement(boxOf(n), cols) }));
  for (let i = 0; i < nodes.length; i++) {
    for (let j = i + 1; j < nodes.length; j++) {
      if (only && !only.has(nodes[i].id) && !only.has(nodes[j].id)) continue;
      if (overlaps(nodes[i].p, nodes[j].p)) throw new TreeOpError('That space is taken');
    }
  }
}

/**
 * True when `p` can go among a tab's `items` as it is: inside the columns and clear of every sibling's
 * STORED footprint (a minimised folder's reserved cells count).
 */
export function cellIsFree(items: TreeItem[], p: GridBox): boolean {
  if (![p.x, p.y, p.w, p.h].every((v) => typeof v === 'number' && Number.isFinite(v))) return false;
  const cols = ROOT_COLUMNS;
  if (p.x < 0 || p.y < 0 || p.w < 1 || p.h < 1 || p.x + p.w > cols) return false;
  return !items.filter(isPlaced).some((n) => overlaps(clampPlacement(boxOf(n), cols), p));
}

/** Apply a pushAside map to a children list (ids not present are ignored). */
function applyPush(children: TreeItem[], push?: Map<string, GridBox>): TreeItem[] {
  if (!push || push.size === 0) return children;
  return children.map((n) => (push.has(n.id) ? ({ ...n, placement: placeFor(n, push.get(n.id)!) } as TreeItem) : n));
}

/**
 * Put `add` (already shaped for the level) into the container at `to`: appended on a tab, with
 * `push` applied to its siblings and no overlap; inserted at `index` in a folder (no push there).
 */
function commit(
  d: TreeDashboard, to: ContainerRef, add: TreeItem[], index: number | undefined, push?: Map<string, GridBox>
): TreeDashboard {
  if (to.folderId !== undefined) {
    if (push && push.size > 0) throw new TreeOpError('Tiles and folders inside a folder have no place of their own, so nothing can be pushed aside.');
    const folderId = to.folderId;
    const next = editContainer(d, to, (c) => {
      const list = [...c];
      const at = Math.min(Math.max(0, index ?? END), list.length);
      list.splice(at, 0, ...add);
      return list;
    });
    return growForMinimum(d, next, folderId);
  }
  const changed = new Set<string>([...add.map((a) => a.id), ...(push ? push.keys() : [])]);
  return editContainer(d, to, (c) => {
    const next = [...applyPush(c, push), ...add];
    assertGridNoOverlap(next, changed);
    return next;
  });
}

/**
 * The shaped nodes and folder index for `nodes` going to `to` at `where`. A tab needs one
 * placement per item; a folder takes an index (placements given for a folder mean "at the end").
 */
function shapeFor(
  d: TreeDashboard, to: ContainerRef, nodes: TreeItem[], where: Where, fromFolder: boolean[]
): { add: TreeItem[]; index?: number } {
  const r = resolveRef(d, to);
  if (r.folder) {
    const index = typeof where === 'number' ? checkIndex(where) : END;
    return { add: nodes.map(unplaced), index };
  }
  if (!Array.isArray(where) || where.length !== nodes.length) {
    throw new TreeOpError('Each tile and folder on the tab needs a position.');
  }
  const cols = ROOT_COLUMNS;
  return { add: nodes.map((n, i) => placedOnTab(n, where[i], cols, fromFolder[i])) };
}

function fromFolderFlags(d: TreeDashboard, ids: string[]): boolean[] {
  return ids.map((id) => (locate(d, id)?.folderChain.length ?? 0) > 0);
}

// ---------------------------------------------------------------- move / copy / insert

function checkMovable(d: TreeDashboard, nodes: TreeItem[], toFolderId: string | undefined, verb: string): void {
  const idSet = new Set(nodes.map((n) => n.id));
  for (const n of nodes) {
    if (n.kind === 'folder' && toFolderId !== undefined && (n.id === toFolderId || isDescendant(d, n.id, toFolderId))) {
      throw new TreeOpError('A folder cannot be moved into itself.');
    }
    const loc = locate(d, n.id)!;
    if (loc.folderChain.some((f) => idSet.has(f))) {
      throw new TreeOpError(`A tile or folder can't be ${verb} together with the folder that holds it.`);
    }
  }
}

/**
 * THE move: `ids` to `to` — tab ⇄ folder, folder ⇄ folder, within one folder — at `where`
 * (placements on a tab, an index in a folder). In a folder the index counts the items that stay
 * (the moved ones are taken out first), and several items keep their given order there. A folder
 * into itself or a descendant is refused, as is an item moved with the folder that holds it.
 */
export function moveBetween(
  d: TreeDashboard, ids: string[], to: ContainerRef, where: Where, push?: Map<string, GridBox>
): TreeDashboard {
  const nodes = mustFind(d, ids);
  resolveRef(d, to);
  checkMovable(d, nodes, to.folderId, 'moved');
  const { add, index } = shapeFor(d, to, nodes, where, fromFolderFlags(d, ids));
  return commit(removeIds(d, new Set(ids)), to, add, index, push);
}

/** Move `ids` to `to`: at `at` on a tab; at the end of a folder (use moveBetween for an index). */
export function moveNodes(
  d: TreeDashboard, ids: string[], to: ContainerRef, at: GridBox[], push?: Map<string, GridBox>
): TreeDashboard {
  return moveBetween(d, ids, to, to.folderId !== undefined ? END : at, push);
}

/** Deep-copy a node with fresh ids (nodes and every descendant) drawn from `used`. */
function cloneWithNewIds(node: TreeItem, used: Set<string>): TreeItem {
  const copy = structuredClone(node) as TreeItem;
  const walk = (n: TreeItem): void => {
    n.id = uniqueId(n.kind === 'folder' ? 'folder' : 'tile', used);
    if (n.kind === 'folder') folderItems(n).forEach(walk);
  };
  walk(copy);
  return copy;
}

/**
 * How copies are named (copyName.ts): 'always' (Duplicate) adds "(Copy)"; 'clash' (Paste, Copy in
 * Move or copy to…, a copying drag) only when `to` already holds one of the same kind by that name.
 */
export type CopyNaming = 'always' | 'clash';

/** Rename `copies` (fresh clones, mutated) for container `c` by the copy naming rule, per kind. */
function nameCopies(items: TreeItem[], copies: TreeItem[], naming: CopyNaming): void {
  // Every tile (link, note or script) is one kind here, as the server's copy namer has it.
  const group = (n: TreeItem) => (n.kind === 'folder' ? 'folder' : 'tile');
  for (const kind of ['tile', 'folder'] as const) {
    const mine = copies.filter((n) => group(n) === kind);
    if (mine.length === 0) continue;
    const taken = items.filter((n) => group(n) === kind).map((n) => n.name ?? '');
    const names = copyNames(mine.map((n) => n.name ?? ''), taken, naming === 'always');
    mine.forEach((n, i) => (n.name = names[i]));
  }
}

/** Deep copies of `ids` (fresh ids avoiding `allIds`) put in `to` at `where`, named by `naming`. */
export function copyNodes(
  d: TreeDashboard, ids: string[], to: ContainerRef, where: Where, allIds: Set<string>,
  push?: Map<string, GridBox>, naming: CopyNaming = 'clash'
): { dashboard: TreeDashboard; newIds: string[]; grown: GrownCopy[] } {
  const nodes = mustFind(d, ids);
  const r = resolveRef(d, to);
  const used = new Set(allIds); // never mutate the caller's set
  const copies = nodes.map((n) => cloneWithNewIds(n, used));
  nameCopies(r.items, copies, naming);
  const { add, index } = shapeFor(d, to, copies, where, fromFolderFlags(d, ids));
  const g = growNewFolders(commit(d, to, add, index, push), copies.map((c, i) => ({ id: c.id, name: nodes[i].name ?? '' })));
  return { dashboard: g.dashboard, newIds: copies.map((c) => c.id), grown: g.grown };
}

/** A copy that was made big enough for what's in it when it was made (growNewFolders). */
export interface GrownCopy {
  /** The original's name. */
  name: string;
  w: number;
  h: number;
}

/**
 * New copies (`copies`: their ids and their originals' names) that are folders on a tab, stored below
 * their smallest open box (a copy of an old folder kept at its saved size), grown to it as they are made,
 * neighbours pushed aside by the push-aside rules (fitFolderMinimum). A save refuses a new folder below its
 * minimum (Task 41), and growing a copy moves nothing the user already had in it; the original is
 * untouched. Returns what was grown, for the caller to say so.
 */
export function growNewFolders(
  d: TreeDashboard, copies: { id: string; name: string }[]
): { dashboard: TreeDashboard; grown: GrownCopy[] } {
  const grown: GrownCopy[] = [];
  let out = d;
  for (const c of copies) {
    const loc = locate(out, c.id);
    if (!loc || loc.folderChain.length > 0) continue; // inside a folder: it has no box of its own
    const n = findNode(out, c.id);
    if (n.kind !== 'folder' || !isPlaced(n)) continue;
    const before = out;
    out = fitFolderMinimum(out, c.id);
    if (out === before) continue;
    const p = findNode(out, c.id).placement as GridBox;
    grown.push({ name: c.name, w: p.w, h: p.h });
  }
  return { dashboard: out, grown };
}

/**
 * Paste clones of a clipboard SNAPSHOT (taken at Copy time, so later edits or deletion of the
 * originals do not change what is pasted): fresh ids for every node, avoiding `allIds`; put in `to`
 * at `where`. Named as a paste: "(Copy)" only when that name is taken there (copyName.ts).
 */
export function pasteSnapshot(
  d: TreeDashboard, nodes: TreeItem[], to: ContainerRef, where: Where,
  allIds: Set<string>, push?: Map<string, GridBox>
): { dashboard: TreeDashboard; newIds: string[]; grown: GrownCopy[] } {
  const r = resolveRef(d, to);
  const used = new Set(allIds);
  const copies = nodes.map((n) => cloneWithNewIds(n, used));
  nameCopies(r.items, copies, 'clash'); // "(Copy)" only when the name is taken here
  // A snapshot with no placement came from inside a folder.
  const { add, index } = shapeFor(d, to, copies, where, nodes.map((n) => !n.placement));
  const g = growNewFolders(commit(d, to, add, index, push), copies.map((c, i) => ({ id: c.id, name: nodes[i].name ?? '' })));
  return { dashboard: g.dashboard, newIds: copies.map((c) => c.id), grown: g.grown };
}

/** Insert a NEW node (its ids unused) into `to` at `where`. */
export function insertNode(
  d: TreeDashboard, node: TreeItem, to: ContainerRef, where: GridBox | number, push?: Map<string, GridBox>
): TreeDashboard {
  const seen = new Set<string>();
  const walk = (n: TreeItem): void => {
    if (locate(d, n.id) || seen.has(n.id)) throw new TreeOpError('That tile or folder is already on this dashboard.');
    seen.add(n.id);
    if (n.kind === 'folder') folderItems(n).forEach(walk);
  };
  walk(node);
  const { add, index } = shapeFor(d, to, [node], typeof where === 'number' ? where : [where], [false]);
  return commit(d, to, add, index, push);
}

/**
 * A copy of `id` next to it, named "<name> (Copy)" (copyName.ts): inside a folder right after the
 * source; on a tab at the first free cells of its span.
 */
export function duplicateNode(
  d: TreeDashboard, id: string, allIds: Set<string>
): { dashboard: TreeDashboard; newId: string; grown: GrownCopy[] } {
  const node = findNode(d, id);
  const loc = locate(d, id)!;
  const ref = refOf(loc);
  let where: Where;
  if (ref.folderId !== undefined) {
    where = loc.index + 1;
  } else {
    const r = resolveRef(d, ref);
    const span = tabSpan(node);
    const cell = firstFreeCell(r.items, span.w, span.h);
    where = [cell];
  }
  const out = copyNodes(d, [id], ref, where, allIds, undefined, 'always');
  return { dashboard: out.dashboard, newId: out.newIds[0], grown: out.grown };
}

// ---------------------------------------------------------------- merge into a new folder

/**
 * Merge `draggedIds` and the target tile into a new minimised folder in the target's place:
 * `{ size: 'medium', folder: { contentSize: 'medium', itemSizing: 'own', items: [target, ...dragged] } }`, the
 * children in that order with no placements. On a tab the folder keeps the default open box
 * (defaultFolderBox: 12 x 8 for a Medium folder with Medium contents, raised to its minimum) at the target's top-left (shifted left at the right edge);
 * nodes it now overlaps are pushed aside (pushAside), so the result never overlaps. Inside a folder
 * it takes the target's index. `allIds` is every id in the document; the new folder id avoids it.
 */
export function mergeIntoNewFolder(
  d: TreeDashboard, draggedIds: string[], targetTileId: string, allIds: Set<string>
): { dashboard: TreeDashboard; folderId: string } {
  const target = findNode(d, targetTileId);
  if (target.kind === 'folder') throw new TreeOpError('Tiles and folders can only be dropped onto a tile to make a folder.');
  if (draggedIds.length === 0) throw new TreeOpError('Nothing to merge.');
  if (draggedIds.includes(targetTileId)) throw new TreeOpError('A tile can\'t be dropped onto itself.');
  const dragged = mustFind(d, draggedIds);
  const idSet = new Set(draggedIds);
  for (const n of dragged) {
    const loc = locate(d, n.id)!;
    if (loc.folderChain.some((f) => idSet.has(f))) {
      throw new TreeOpError('A tile or folder can\'t be dropped together with the folder that holds it.');
    }
    if (n.kind === 'folder' && isDescendant(d, n.id, targetTileId)) {
      throw new TreeOpError('A folder cannot be moved into itself.');
    }
  }
  const folderId = uniqueId('folder', new Set(allIds));
  const dashboard = newFolderInPlace(d, targetTileId, [targetTileId, ...draggedIds], folderId);
  return { dashboard, folderId };
}

/**
 * Group `ids` (already in reading order, none inside another of them) into a new minimised folder
 * "New folder" (itemSizing 'own') where the first of them was: the ticked row's "Make a folder".
 * The folder holds them in that order. When the first was on a tab the folder takes its top-left at
 * the default open box (defaultFolderBox), at the dashboard's New item size, and the neighbours it
 * now overlaps are pushed aside; when the first was in a folder it takes its index and the tab-level
 * box grows to its new minimum (growForMinimum). Shares its placement with mergeIntoNewFolder.
 * Nothing selected, an item with the folder that contains it (a folder inside itself), or a landing
 * too many levels down (checked before anything else): a TreeOpError with the reason.
 */
export function groupIntoNewFolder(
  d: TreeDashboard, ids: string[], allIds: Set<string>
): { dashboard: TreeDashboard; folderId: string } {
  if (ids.length === 0) throw new TreeOpError('Nothing is selected, so there is nothing to put in a folder.');
  const nodes = mustFind(d, ids);
  const idSet = new Set(ids);
  for (const n of nodes) {
    // Reading order puts a folder before its contents, so this is also "a folder inside itself".
    if (locate(d, n.id)!.folderChain.some((f) => idSet.has(f))) {
      throw new TreeOpError('A tile or folder can\'t be put in a folder together with the folder that holds it.');
    }
  }
  // Too deep is checked first (from the members alone), so it is the reason given, never a later one.
  const level = locate(d, ids[0])!.folderChain.length + 1; // the new folder's level
  const deep = landingProblem(nodes, level + 1);
  if (deep) throw new TreeOpError(deep);
  const folderId = uniqueId('folder', new Set(allIds));
  const dashboard = newFolderInPlace(d, ids[0], ids, folderId);
  return { dashboard, folderId };
}

/**
 * The shared body of mergeIntoNewFolder and groupIntoNewFolder: `members` (in order; `anchorId` is
 * one of them) leave their places and go into a new minimised folder `folderId` that takes the
 * anchor's place. Inside a folder the new sub-folder is one of its items: in a one-size folder it is
 * drawn at — and its own size and contents size are — the parent's contents size; in an own-size
 * folder it takes the anchor's size (drawn at its own size there, in the anchor's place). On the tab
 * it is closed at the dashboard's New item size (its contents stay Medium), at the default open box
 * (defaultFolderBox, raised to its minimum) at the anchor's top-left (shifted left at the right
 * edge), and the nodes it now overlaps are pushed aside (pushAside), so the result never overlaps.
 * Made in HOPS, so its items are each at their own size.
 */
function newFolderInPlace(d: TreeDashboard, anchorId: string, members: string[], folderId: string): TreeDashboard {
  const anchor = findNode(d, anchorId);
  const ref = refOf(locate(d, anchorId)!);
  const parent = ref.folderId !== undefined ? findNode(d, ref.folderId) : undefined;
  const size: FolderItem['folder']['contentSize'] =
    parent?.kind !== 'folder' ? sizeOf(d.newItemSize) : itemSizingOf(parent) === 'own' ? sizeOf(anchor.size) : (parent.folder.contentSize ?? 'medium');
  const folder: FolderItem = {
    kind: 'folder', id: folderId, name: 'New folder', size,
    folder: {
      // Its items each keep their own size, so it has no one size for them (decision 4: a save drops a value its
      // other choices hide; "kept while empty" is an empty folder's only).
      open: false, itemSizing: 'own', shape: SHAPE_CREATED, showTitle: true,
      stopsStatusChecks: false, items: members.map((id) => unplaced(findNode(d, id)))
    }
  };
  // The anchor stays in the tree until the folder replaces it, so the folder keeps its place.
  const without = removeIds(d, new Set(members.filter((id) => id !== anchorId)));
  if (ref.folderId !== undefined) {
    const merged = editContainer(without, ref, (c) => c.map((x) => (x.id === anchorId ? folder : x)));
    return growForMinimum(d, merged, ref.folderId);
  }
  const after = resolveRef(without, ref);
  const cols = ROOT_COLUMNS;
  const box = defaultFolderBox(folder);
  const w = Math.min(box.w, cols);
  const tp = anchor.placement as GridBox;
  const placement: GridBox = { x: Math.max(0, Math.min(Math.floor(tp.x), cols - w)), y: Math.floor(tp.y), w, h: box.h };
  folder.placement = placement;
  const push = pushAside(after.items, new Set(members), placement);
  return editContainer(without, ref, (c) => {
    const next = applyPush(c, push).map((x) => (x.id === anchorId ? folder : x));
    assertGridNoOverlap(next, new Set([folderId, ...push.keys()]));
    return next;
  });
}

/**
 * The free spot of size w x h among a tab's `items` closest to `near` (cells away, then higher, then further
 * left): "spreading into the nearest free space". Always finds one (the row below everything is free).
 */
function nearestFreeCell(items: TreeItem[], w: number, h: number, near: { x: number; y: number }): GridBox {
  const cols = ROOT_COLUMNS;
  const cw = Math.min(Math.max(1, Math.floor(w) || 1), cols);
  const ch = Math.max(1, Math.floor(h) || 1);
  const taken = items.filter(isPlaced).map((n) => clampPlacement(boxOf(n), cols));
  const bottom = taken.reduce((m, t) => Math.max(m, t.y + t.h), 0);
  let best: GridBox | undefined;
  let bestD = Infinity;
  for (let y = 0; y <= Math.max(bottom, near.y); y++) {
    for (let x = 0; x + cw <= cols; x++) {
      const dist = Math.abs(x - near.x) + Math.abs(y - near.y);
      if (dist >= bestD) continue;
      const cand = { x, y, w: cw, h: ch };
      if (taken.some((t) => overlaps(cand, t))) continue;
      best = cand;
      bestD = dist;
    }
  }
  return best ?? { x: 0, y: Math.max(bottom, near.y + 1), w: cw, h: ch };
}

/**
 * "Extract and delete" (the inverse of mergeIntoNewFolder): every item directly inside folder
 * `folderId` moves, whole, to the folder's own parent (the tab, or the folder above), then the emptied
 * folder is deleted. On a tab the items take the folder's place, in their order, each in the free spot
 * nearest to where the folder was (never overlapping); a folder inside comes out minimised, as when
 * moved out by any other way. In a parent folder they take the folder's place in its order.
 * There is always room: a tab has free rows below, and a parent folder grows to its new minimum
 * (fitFolderMinimum). An empty folder is refused (there is nothing to take out).
 */
export function extractFolder(d: TreeDashboard, folderId: string): TreeDashboard {
  const folder = findNode(d, folderId);
  if (folder.kind !== 'folder') throw new TreeOpError('Only a folder can have what is inside it taken out.');
  const items = folderItems(folder);
  const fname = named(folder.name);
  if (items.length === 0) throw new TreeOpError(`'${fname}' is empty, so there is nothing to take out.`);
  const loc = locate(d, folderId)!;
  const ref = refOf(loc);
  const parent = ref.folderId !== undefined ? findNode(d, ref.folderId) : undefined;
  const without = removeIds(d, new Set([folderId]));
  if (parent) return commit(without, ref, items.map(unplaced), loc.index);
  const cols = ROOT_COLUMNS;
  const fp = folder.kind === 'folder' && isPlaced(folder) ? clampPlacement(folder.placement as GridBox, cols) : { x: 0, y: 0 };
  const work: TreeItem[] = [...resolveRef(without, ref).items];
  const add: TreeItem[] = items.map((n, i) => {
    const { w, h } = tabSpan(n);
    const at = nearestFreeCell(work, w, h, fp);
    work.push({ kind: 'folder', id: `\u0000slot-${i}`, placement: at, folder: { items: [] } } as unknown as TreeItem);
    return placedOnTab(n, at, cols, true);
  });
  return commit(without, ref, add, undefined);
}

// ---------------------------------------------------------------- update / delete / resize / z

export function updateNode(d: TreeDashboard, id: string, patch: Partial<TreeItem>): TreeDashboard {
  const node = findNode(d, id);
  const p = patch as Record<string, unknown>;
  for (const k of ['id', 'placement']) {
    if (k in p) throw new TreeOpError("That can't be changed here.");
  }
  // A tile may become another kind of tile (the tile dialog's Tile type); a tile never becomes a folder, nor a folder a tile.
  if ('kind' in p && p.kind !== node.kind && (node.kind === 'folder' || p.kind === 'folder' || !(ITEM_KINDS as readonly unknown[]).includes(p.kind))) {
    throw new TreeOpError("That can't be changed here.");
  }
  // A folder's own part is merged (only its settings: what it holds moves by the tree ops, never by a patch).
  const part = p.folder as Record<string, unknown> | undefined;
  if (part !== undefined && (node.kind !== 'folder' || !part || typeof part !== 'object' || 'items' in part)) {
    throw new TreeOpError("That can't be changed here.");
  }
  return mapTabs(d, (n) =>
    n.id === id ? ({ ...n, ...patch, ...(part && n.kind === 'folder' ? { folder: { ...n.folder, ...part } } : {}) } as TreeItem) : n
  );
}

/**
 * Set whether a folder is saved open or closed (what a browser with no remembered view shows).
 * Unchanged → the same dashboard (no undo step).
 */
export function setFolderOpen(d: TreeDashboard, id: string, open: boolean): TreeDashboard {
  if (typeof open !== 'boolean') throw new TreeOpError("That folder setting isn't valid. Pick one from the list.");
  const node = findNode(d, id);
  if (node.kind !== 'folder') throw new TreeOpError('Only folders can start collapsed or expanded.');
  if (node.folder.open === open) return d;
  return mapTabs(d, (n) => (n.id === id && n.kind === 'folder' ? { ...n, folder: { ...n.folder, open } } : n));
}

export function deleteNodes(d: TreeDashboard, ids: string[]): TreeDashboard {
  mustFind(d, ids);
  return removeIds(d, new Set(ids));
}

/** The tab root holding `id`, refusing an item inside a folder (it has no placement there). */
function onTab(d: TreeDashboard, id: string, what: string): { node: TreeItem; ref: ContainerRef; r: Resolved } {
  const node = findNode(d, id);
  const loc = locate(d, id)!;
  if (loc.folderChain.length > 0 || !isPlaced(node)) {
    throw new TreeOpError(`Tiles and folders inside a folder take its contents size and order, so they can't be ${what}.`);
  }
  const ref = refOf(loc);
  return { node, ref, r: resolveRef(d, ref) };
}

/**
 * The placement resizeNode would give folder `id` on a tab for a requested w x h: clamped to the
 * columns, and never smaller than its bar, padding, one item at its LARGEST contents size (its own or
 * any sub-folder's) and the page bar (geometry.folderMinCells; the folder pages its contents instead of growing to fit
 * them). Pure; the resize preview uses it so the
 * highlight shows exactly what the commit stores.
 */
export function resizedPlacement(d: TreeDashboard, id: string, w: number, h: number): GridBox {
  if (!Number.isFinite(w) || !Number.isFinite(h)) throw new TreeOpError('That size is not valid.');
  const { node } = onTab(d, id, 'resized');
  const cols = ROOT_COLUMNS;
  if (node.kind === 'note') {
    // A note (Task 108): never narrower than its Size; as wide as the tab allows. At its Size's width it is
    // its square again; wider, it is `h` rows high (resize.resizeTarget works out the rows its text needs).
    const span = sizeSpan(node.size);
    const sized = clampPlacement({ ...(node.placement as GridBox), w, h }, cols);
    sized.w = Math.max(sized.w, Math.min(span, cols - sized.x));
    if (sized.w <= span) sized.h = span;
    return sized;
  }
  if (node.kind !== 'folder') throw new TreeOpError('A tile takes the space of its Size — change its Size in the tile dialog instead.');
  const sized = clampPlacement({ ...(node.placement as GridBox), w, h }, cols);
  const min = folderMinCells(node);
  sized.w = Math.max(sized.w, Math.min(min.w, cols - sized.x));
  sized.h = Math.max(sized.h, min.h);
  return sized;
}

/**
 * The tab-level folder holding `id` (or `id` itself) grown to its smallest open box when it is below
 * it — after its contents size (or a sub-folder's) went up. Its neighbours are
 * pushed aside by the push-aside rules (pushAside). Already big enough, or not on a tab: the same dashboard.
 */
export function fitFolderMinimum(d: TreeDashboard, id: string): TreeDashboard {
  const loc = locate(d, id);
  if (!loc) throw new TreeOpError('That folder no longer exists.');
  const topId = loc.folderChain[0] ?? id;
  const top = findNode(d, topId);
  if (top.kind !== 'folder' || !isPlaced(top)) return d;
  const r = resolveRef(d, refOf(locate(d, topId)!));
  const cols = ROOT_COLUMNS;
  const min = folderMinCells(top);
  const cur = clampPlacement(top.placement as GridBox, cols);
  if (cur.w >= min.w && cur.h >= min.h) return d;
  // Always fits across: a folder's smallest open box is at most 23 columns wide (twelve levels down, each
  // level adding one, MAX_NESTING_DEPTH) and a tab has 48. Should it not, placeNode refuses visibly.
  const w = Math.max(cur.w, min.w);
  const at: GridBox = { x: Math.min(cur.x, cols - w), y: cur.y, w, h: Math.max(cur.h, min.h) };
  return placeNode(d, topId, at, pushAside(r.items, new Set([topId]), at));
}

/**
 * A folder look from a dialog: `shape` one of the seven names and `tabPosition` left /
 * centre / right, when given (undefined = unchanged / absent). Anything else is a TreeOpError with the
 * reason — the server would refuse it on save, so it is refused here, visibly, before it gets there.
 */
export function assertFolderLook(patch: { shape?: unknown; tabPosition?: unknown }): void {
  if (patch.shape !== undefined && !isFolderShape(patch.shape)) {
    throw new TreeOpError("That folder look isn't available. Pick one of the looks in the list.");
  }
  if (patch.tabPosition !== undefined && !isTabPosition(patch.tabPosition)) {
    throw new TreeOpError(`That tab position isn't available ("${String(patch.tabPosition)}"). Pick left, centre or right.`);
  }
}

/**
 * After items went into folder `folderId` (`before` → `after`), the tab-level open box
 * holding it grows to its new minimum when that minimum went UP (geometry.folderMinCells: a larger item,
 * or a folder that needs more room open, came in) — fitFolderMinimum, pushing neighbours by the push-aside rules,
 * in the same operation (so the same undo step). A move that
 * does not raise the minimum leaves the box exactly as it was.
 */
function growForMinimum(before: TreeDashboard, after: TreeDashboard, folderId: string): TreeDashboard {
  const loc = locate(after, folderId);
  if (!loc) return after;
  const topId = loc.folderChain[0] ?? folderId;
  const was = locate(before, topId) ? findNode(before, topId) : undefined;
  const now = findNode(after, topId);
  if (was?.kind !== 'folder' || now.kind !== 'folder') return after;
  const a = folderMinCells(now), b = folderMinCells(was);
  if (a.w <= b.w && a.h <= b.h) return after;
  return fitFolderMinimum(after, folderId);
}

export function resizeNode(
  d: TreeDashboard, id: string, w: number, h: number, push?: Map<string, GridBox>
): TreeDashboard {
  return placeNode(d, id, resizedPlacement(d, id, w, h), push);
}

/**
 * Put `id` at `at` (position and size) on its tab, applying `push` to its siblings (pushAside,
 * the push map). Used when a tile's Size sets its span, which may also shift it left at
 * the right edge. Validated and never overlapping (else TreeOpError).
 */
export function placeNode(
  d: TreeDashboard, id: string, at: GridBox, push?: Map<string, GridBox>
): TreeDashboard {
  const { node, ref } = onTab(d, id, 'placed');
  const placed = placedOnTab(node, at, ROOT_COLUMNS, false);
  const changed = new Set<string>([id, ...(push ? push.keys() : [])]);
  return editContainer(d, ref, (c) => {
    const next = applyPush(c, push).map((n) => (n.id === id ? placed : n));
    assertGridNoOverlap(next, changed);
    return next;
  });
}

// ---------------------------------------------------------------- tabs

export function reorderTabs(d: TreeDashboard, tabIds: string[]): TreeDashboard {
  const have = d.tabs.map((t) => t.id);
  if (tabIds.length !== have.length || new Set(tabIds).size !== tabIds.length || !tabIds.every((i) => have.includes(i))) {
    throw new TreeOpError('The tab order is not valid.');
  }
  return { ...d, tabs: tabIds.map((i) => d.tabs.find((t) => t.id === i) as TreeTab) };
}

export function addTab(d: TreeDashboard, name: string): { dashboard: TreeDashboard; tabId: string } {
  const clean = (name ?? '').trim();
  if (!clean) throw new TreeOpError('A tab needs a name.');
  const tabId = newNodeId('tab');
  const tab: TreeTab = { id: tabId, name: clean, stopsStatusChecks: false, items: [] };
  return { dashboard: { ...d, tabs: [...d.tabs, tab] }, tabId };
}

export function updateTab(d: TreeDashboard, tabId: string, patch: Partial<TreeTab>): TreeDashboard {
  findTab(d, tabId);
  if ('id' in patch && patch.id !== tabId) throw new TreeOpError("That can't be changed here.");
  return { ...d, tabs: d.tabs.map((t) => (t.id === tabId ? { ...t, ...patch } : t)) };
}

/**
 * Append a deep copy of a tab, named "<name> (Copy)" ("(Copy 2)"… when taken: copyName.ts), with a new tab id and new ids for every
 * node. `allIds` is every id in the document (all dashboards + draft); new ids avoid it.
 */
export function duplicateTab(
  d: TreeDashboard, tabId: string, allIds: Set<string>
): { dashboard: TreeDashboard; tabId: string; grown: GrownCopy[] } {
  const src = findTab(d, tabId);
  const used = new Set(allIds);
  for (const t of d.tabs) used.add(t.id);
  let newId = newNodeId('tab');
  for (let i = 0; used.has(newId) && i < 1000; i++) newId = newNodeId('tab');
  if (used.has(newId)) throw new TreeOpError("HOPS couldn't add that just now. Try again.");
  const copy: TreeTab = {
    ...structuredClone(src),
    id: newId,
    name: copyNameFitting(src.name, d.tabs.map((t) => t.name), true),
    items: tabItems(src).map((n) => cloneWithNewIds(n, used))
  };
  // Its folders on the tab are new copies: one stored below its minimum is grown to it (growNewFolders).
  const srcKids = tabItems(src);
  const g = growNewFolders({ ...d, tabs: [...d.tabs, copy] }, tabItems(copy).map((n, i) => ({ id: n.id, name: srcKids[i]?.name ?? '' })));
  return { dashboard: g.dashboard, tabId: newId, grown: g.grown };
}

// ---------------------------------------------------------------- free cells / reflow (tab level)

/**
 * First position of size w x h among a tab's `items` that overlaps nothing: row-major, one cell at a time.
 * Twin of the server's freeSpace.place (backend/internal/api/dashboard_v3.go); shared cases:
 * backend/internal/api/testdata/first_free_cell_cases.json.
 */
export function firstFreeCell(items: TreeItem[], w: number, h: number): GridBox {
  const cols = ROOT_COLUMNS;
  const cw = Math.min(Math.max(1, Math.floor(w) || 1), cols);
  const chh = Math.max(1, Math.floor(h) || 1);
  const taken = items.filter(isPlaced).map((n) => boxOf(n));
  const bottom = taken.reduce((m, t) => Math.max(m, t.y + t.h), 0);
  for (let y = 0; y <= bottom; y++) {
    for (let x = 0; x + cw <= cols; x++) {
      const cand = { x, y, w: cw, h: chh };
      if (!taken.some((t) => overlaps(cand, t))) return cand;
    }
  }
  return { x: 0, y: bottom, w: cw, h: chh };
}

/**
 * Grid reflow for a drop or a resize on a tab (Jonathan's rule, 2026-11-07). `moving` are the ids
 * being dragged (they vacate their cells, so they are ignored); `target` is where the displacer will
 * be. Returns only the nodes that must move (empty when the target is free). Each node the target
 * overlaps goes DIRECTLY BELOW it: its top is the target's bottom, at its own x (shifted left only
 * if it would pass the right edge), keeping its size. Whatever it then overlaps in its columns is
 * pushed down below it, and so on (cascade), so the reading order is kept: the displacer, then what
 * it displaced, then what was below. Items are settled top-down (several displaced at once keep
 * their reading order); a settled item never moves again, and a pushed item only ever moves down,
 * so the result never overlaps and an item is never sent to the bottom of the tab when a gap
 * directly below the displacer can be made. Ids in `fixed` (a group drop's already-placed items)
 * never move; `target` must not overlap a fixed item (the caller refuses that: a fixed item is
 * never pushed, so such an overlap would stay). Ruling K. Twin of the server's pushAside
 * (backend/internal/configdoc/foldergrow.go: the upgrade's B3 and the import fallback); shared cases:
 * backend/internal/configdoc/testdata/push_below_cases.json.
 */
export function pushAside(
  items: TreeItem[], moving: Set<string>, target: GridBox, fixed: Set<string> = new Set()
): Map<string, GridBox> {
  const out = new Map<string, GridBox>();
  const cols = ROOT_COLUMNS;
  const tgt = clampPlacement(target, cols);
  const placed = items.filter((n) => isPlaced(n) && !moving.has(n.id));
  const pinned = placed.filter((n) => fixed.has(n.id)).map((n) => clampPlacement(boxOf(n as PlacedItem), cols));
  const others = placed
    .filter((n) => !fixed.has(n.id))
    .map((n, i) => ({ id: n.id, i, p: clampPlacement(boxOf(n as PlacedItem), cols) }))
    .sort((a, b) => a.p.y - b.p.y || a.p.x - b.p.x || a.i - b.i);
  const order = new Map(others.map((o, k) => [o.id, k]));
  const where = new Map(others.map((o) => [o.id, o.p]));
  const settled: GridBox[] = [tgt, ...pinned]; // `fixed` ids never move: what is pushed goes below them
  const settledIds = new Set<string>();
  // Pending pushes: id -> the placement it is pushed to (only ever lower).
  const pending = new Map<string, GridBox>();
  const pushBelow = (by: GridBox) => {
    for (const o of others) {
      if (settledIds.has(o.id)) continue;
      const cur = pending.get(o.id) ?? where.get(o.id)!;
      if (!overlaps(cur, by)) continue;
      pending.set(o.id, { ...cur, y: Math.max(cur.y, by.y + by.h) }); // own x: placements are clamped above
    }
  };
  pushBelow(tgt);
  while (pending.size > 0) {
    // the highest pending item first; ties in the original reading order
    let next: string | undefined;
    for (const [id, p] of pending) {
      if (next === undefined) { next = id; continue; }
      const q = pending.get(next)!;
      if (p.y < q.y || (p.y === q.y && order.get(id)! < order.get(next)!)) next = id;
    }
    const id = next as string;
    let p = pending.get(id)!;
    pending.delete(id);
    for (let hit = settled.find((s) => overlaps(p, s)); hit; hit = settled.find((s) => overlaps(p, s))) {
      p = { ...p, y: hit.y + hit.h };
    }
    settled.push(p);
    settledIds.add(id);
    where.set(id, p);
    out.set(id, p);
    pushBelow(p);
  }
  return out;
}
