/**
 * Pure tree operations for the layout editor. Every function takes a
 * LayoutDashboard (or Container) and returns a NEW value; inputs are never
 * mutated. Invalid operations throw TreeOpError with a user-facing message.
 *
 * Two kinds of container (one folder model):
 * - a TAB's root: a 48-column grid of placed items. Gaps persist: moving or deleting never shifts
 *   any other node; only pushAside (an explicit reflow for a drop target) relocates displaced
 *   nodes. A tile on a tab always takes its Size's span (S 2 x 2, S+ 3 x 3, M 4 x 4, M+ 6 x 6, L 8 x 8).
 * - a FOLDER's content: an ORDERED list with no placements. Items are inserted at an index.
 */
import type { Container, FolderNode, LayoutDashboard, LayoutNode, LayoutTab, Placement } from '../types/layout';
import {
  ROOT_COLUMNS, SHAPE_CREATED, clampPlacement, containerColumns, defaultFolderBox, folderMinCells, isFolderShape, isPlaced,
  isTabPosition, levelItemSize, sizeOf, sizeSpan, tabSpan,
  SIZE_LABELS
} from '../layout/geometry';
import { itemSizingOf } from '../layout/inPlace';
import { landingProblem } from './bounds';
import { copyName, copyNames } from './copyName';

export type ContainerRef = { tabId: string; folderId?: string }; // folderId absent = tab root
export interface NodeLocation { tabId: string; folderChain: string[]; index: number }
/** Where items go: placements on a tab (one per item), or an index in a folder's order. */
export type Where = Placement[] | number;

export class TreeOpError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'TreeOpError';
  }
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

function kids(c: Container | undefined): LayoutNode[] {
  return Array.isArray(c?.children) ? (c as Container).children : [];
}

function findTab(d: LayoutDashboard, tabId: string): LayoutTab {
  const t = d.tabs.find((x) => x.id === tabId);
  if (!t) throw new TreeOpError('That tab no longer exists.');
  return t;
}

/** Folder chain (outermost first) leading to the folder with this id, or undefined. */
function folderPath(children: LayoutNode[], folderId: string): FolderNode[] | undefined {
  for (const n of children) {
    if (n.kind !== 'folder') continue;
    if (n.id === folderId) return [n];
    const sub = folderPath(kids(n.content), folderId);
    if (sub) return [n, ...sub];
  }
  return undefined;
}

interface Resolved { tab: LayoutTab; chain: FolderNode[]; container: Container; folder?: FolderNode }

function resolveRef(d: LayoutDashboard, ref: ContainerRef): Resolved {
  const tab = findTab(d, ref.tabId);
  if (ref.folderId === undefined) return { tab, chain: [], container: tab.root };
  const chain = folderPath(kids(tab.root), ref.folderId);
  if (!chain) throw new TreeOpError('That folder no longer exists.');
  const folder = chain[chain.length - 1];
  return { tab, chain, container: folder.content, folder };
}

/**
 * The container a ref names (throws TreeOpError if gone): a tab root (`columns` = its grid's) or a
 * folder's ordered content (`columns` 0: it has none).
 */
export function resolveContainer(
  d: LayoutDashboard, ref: ContainerRef
): { kind: 'tab' | 'folder'; container: Container; columns: number; folder?: FolderNode } {
  const r = resolveRef(d, ref);
  return r.folder
    ? { kind: 'folder', container: r.container, columns: 0, folder: r.folder }
    : { kind: 'tab', container: r.container, columns: containerColumns(r.container) };
}

/**
 * The level a container's items are at: 1 on a tab, one below the folder inside a folder. (It lives
 * here, not in bounds.ts, so bounds.ts imports nothing from treeOps: no import cycle.)
 */
export function childLevel(d: LayoutDashboard, folderId?: string): number {
  if (folderId === undefined) return 1;
  const loc = locate(d, folderId);
  return loc ? loc.folderChain.length + 2 : 1;
}

export function locate(d: LayoutDashboard, nodeId: string): NodeLocation | undefined {
  const walk = (children: LayoutNode[], chain: string[]): { chain: string[]; index: number } | undefined => {
    for (let i = 0; i < children.length; i++) {
      const n = children[i];
      if (n.id === nodeId) return { chain, index: i };
      if (n.kind === 'folder') {
        const r = walk(kids(n.content), [...chain, n.id]);
        if (r) return r;
      }
    }
    return undefined;
  };
  for (const t of d.tabs) {
    const r = walk(kids(t.root), []);
    if (r) return { tabId: t.id, folderChain: r.chain, index: r.index };
  }
  return undefined;
}

export function isDescendant(d: LayoutDashboard, ancestorFolderId: string, nodeId: string): boolean {
  const loc = locate(d, nodeId);
  return !!loc && loc.folderChain.includes(ancestorFolderId);
}

function findNode(d: LayoutDashboard, id: string): LayoutNode {
  const loc = locate(d, id);
  if (!loc) throw new TreeOpError('That tile or folder is no longer on this dashboard.');
  const tab = findTab(d, loc.tabId);
  let list = kids(tab.root);
  for (const fid of loc.folderChain) list = kids((list.find((n) => n.id === fid) as FolderNode).content);
  return list[loc.index];
}

function mustFind(d: LayoutDashboard, ids: string[]): LayoutNode[] {
  if (new Set(ids).size !== ids.length) throw new TreeOpError('The same tile or folder was selected twice.');
  return ids.map((id) => findNode(d, id));
}

function refOf(loc: NodeLocation): ContainerRef {
  const folderId = loc.folderChain[loc.folderChain.length - 1];
  return folderId === undefined ? { tabId: loc.tabId } : { tabId: loc.tabId, folderId };
}

// ---------------------------------------------------------------- immutable rewriting

/** Rewrite every container's children list through `fn` (depth-first, children first). */
function mapChildren(children: LayoutNode[], fn: (n: LayoutNode) => LayoutNode | null): LayoutNode[] {
  const out: LayoutNode[] = [];
  for (const n of children) {
    const inner: LayoutNode =
      n.kind === 'folder' ? { ...n, content: { ...n.content, children: mapChildren(kids(n.content), fn) } } : n;
    const r = fn(inner);
    if (r) out.push(r);
  }
  return out;
}

function mapTabs(d: LayoutDashboard, fn: (n: LayoutNode) => LayoutNode | null): LayoutDashboard {
  return {
    ...d,
    tabs: d.tabs.map((t) => ({ ...t, root: { ...t.root, children: mapChildren(kids(t.root), fn) } }))
  };
}

/** Replace the container at `ref` with fn(container). */
function editContainer(d: LayoutDashboard, ref: ContainerRef, fn: (c: Container) => Container): LayoutDashboard {
  const r = resolveRef(d, ref);
  const chainIds = r.chain.map((f) => f.id);
  const rewrite = (c: Container, rest: string[]): Container => {
    if (rest.length === 0) return fn(c);
    return {
      ...c,
      children: kids(c).map((n) =>
        n.kind === 'folder' && n.id === rest[0] ? { ...n, content: rewrite(n.content, rest.slice(1)) } : n
      )
    };
  };
  return { ...d, tabs: d.tabs.map((t) => (t.id === ref.tabId ? { ...t, root: rewrite(t.root, chainIds) } : t)) };
}

function removeIds(d: LayoutDashboard, ids: Set<string>): LayoutDashboard {
  return mapTabs(d, (n) => (ids.has(n.id) ? null : n));
}

// ---------------------------------------------------------------- shapes per level

/** A node as it sits in a folder: no placement. Its own size is kept. */
function unplaced(n: LayoutNode): LayoutNode {
  if (!('placement' in n)) return n;
  const out = { ...n } as Record<string, unknown>;
  delete out.placement;
  return out as unknown as LayoutNode;
}

/**
 * A node as it sits on a tab at `at`: validated inside the columns; a tile must be asked at exactly
 * its Size's span (its size is the truth) — any other footprint is REFUSED, never silently
 * resized, so a preview can never show one footprint and commit another; a folder arriving from
 * inside a folder is minimised.
 */
function placedOnTab(n: LayoutNode, at: Placement, cols: number, fromFolder: boolean): LayoutNode {
  finitePlacement(at);
  if (n.kind === 'tile') {
    const span = sizeSpan(n.size);
    // A note may be wider than its Size (Task 108: a wide note, its height following its text).
    const wideNote = n.type === 'note' && at.w > span && at.h >= 1;
    if ((at.w !== span || at.h !== span) && !wideNote) {
      const name = sizeOf(n.size);
      throw new TreeOpError(
        `A ${name[0].toUpperCase()}${name.slice(1)} tile takes ${span} x ${span} cells on a tab, not ${at.w} x ${at.h}.`
      );
    }
  }
  const p: Placement = { x: at.x, y: at.y, w: at.w, h: at.h };
  if (at.z !== undefined) p.z = at.z;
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
        `"${n.name || 'Untitled'}" needs at least ${min.w} x ${min.h} cells on a tab when open, not ${p.w} x ${p.h}.`
      );
    }
    return { ...n, display: 'collapsed', placement: p };
  }
  return { ...n, placement: p } as LayoutNode;
}

function finitePlacement(p: Placement): void {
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

const overlaps = (a: Placement, b: Placement): boolean =>
  a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

/**
 * A tab never holds overlapping items. Throws "That space is taken" if any node in `only`
 * (default: all) overlaps another. Checking only the changed ids keeps legacy overlaps elsewhere
 * from blocking unrelated edits.
 */
export function assertGridNoOverlap(c: Container, only?: Set<string>): void {
  const cols = containerColumns(c);
  const nodes = kids(c).filter(isPlaced).map((n) => ({ id: n.id, p: clampPlacement(n.placement, cols) }));
  for (let i = 0; i < nodes.length; i++) {
    for (let j = i + 1; j < nodes.length; j++) {
      if (only && !only.has(nodes[i].id) && !only.has(nodes[j].id)) continue;
      if (overlaps(nodes[i].p, nodes[j].p)) throw new TreeOpError('That space is taken');
    }
  }
}

/**
 * True when `p` can go on tab root `c` as it is: inside the columns and clear of every sibling's
 * STORED footprint (a minimised folder's reserved cells count).
 */
export function cellIsFree(c: Container, p: Placement): boolean {
  if (![p.x, p.y, p.w, p.h].every((v) => typeof v === 'number' && Number.isFinite(v))) return false;
  const cols = containerColumns(c);
  if (p.x < 0 || p.y < 0 || p.w < 1 || p.h < 1 || p.x + p.w > cols) return false;
  return !kids(c).filter(isPlaced).some((n) => overlaps(clampPlacement(n.placement, cols), p));
}

/** Apply a pushAside map to a children list (ids not present are ignored). */
function applyPush(children: LayoutNode[], push?: Map<string, Placement>): LayoutNode[] {
  if (!push || push.size === 0) return children;
  return children.map((n) => (push.has(n.id) ? ({ ...n, placement: push.get(n.id) } as LayoutNode) : n));
}

/**
 * Put `add` (already shaped for the level) into the container at `to`: appended on a tab, with
 * `push` applied to its siblings and no overlap; inserted at `index` in a folder (no push there).
 */
function commit(
  d: LayoutDashboard, to: ContainerRef, add: LayoutNode[], index: number | undefined, push?: Map<string, Placement>
): LayoutDashboard {
  if (to.folderId !== undefined) {
    if (push && push.size > 0) throw new TreeOpError('Tiles and folders inside a folder have no place of their own, so nothing can be pushed aside.');
    const folderId = to.folderId;
    const next = editContainer(d, to, (c) => {
      const list = [...kids(c)];
      const at = Math.min(Math.max(0, index ?? END), list.length);
      list.splice(at, 0, ...add);
      return { ...c, children: list };
    });
    return growForMinimum(d, next, folderId);
  }
  const changed = new Set<string>([...add.map((a) => a.id), ...(push ? push.keys() : [])]);
  return editContainer(d, to, (c) => {
    const next = { ...c, children: [...applyPush(kids(c), push), ...add] };
    assertGridNoOverlap(next, changed);
    return next;
  });
}

/**
 * The shaped nodes and folder index for `nodes` going to `to` at `where`. A tab needs one
 * placement per item; a folder takes an index (placements given for a folder mean "at the end").
 */
function shapeFor(
  d: LayoutDashboard, to: ContainerRef, nodes: LayoutNode[], where: Where, fromFolder: boolean[]
): { add: LayoutNode[]; index?: number } {
  const r = resolveRef(d, to);
  if (r.folder) {
    const index = typeof where === 'number' ? checkIndex(where) : END;
    return { add: nodes.map(unplaced), index };
  }
  if (!Array.isArray(where) || where.length !== nodes.length) {
    throw new TreeOpError('Each tile and folder on the tab needs a position.');
  }
  const cols = containerColumns(r.container);
  return { add: nodes.map((n, i) => placedOnTab(n, where[i], cols, fromFolder[i])) };
}

function fromFolderFlags(d: LayoutDashboard, ids: string[]): boolean[] {
  return ids.map((id) => (locate(d, id)?.folderChain.length ?? 0) > 0);
}

// ---------------------------------------------------------------- move / copy / insert

function checkMovable(d: LayoutDashboard, nodes: LayoutNode[], toFolderId: string | undefined, verb: string): void {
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
  d: LayoutDashboard, ids: string[], to: ContainerRef, where: Where, push?: Map<string, Placement>
): LayoutDashboard {
  const nodes = mustFind(d, ids);
  resolveRef(d, to);
  checkMovable(d, nodes, to.folderId, 'moved');
  const { add, index } = shapeFor(d, to, nodes, where, fromFolderFlags(d, ids));
  return commit(removeIds(d, new Set(ids)), to, add, index, push);
}

/** Move `ids` to `to`: at `at` on a tab; at the end of a folder (use moveBetween for an index). */
export function moveNodes(
  d: LayoutDashboard, ids: string[], to: ContainerRef, at: Placement[], push?: Map<string, Placement>
): LayoutDashboard {
  return moveBetween(d, ids, to, to.folderId !== undefined ? END : at, push);
}

/** Reorder one direct child of a folder to `toIndex` (among the others). Same place → same dashboard. */
export function reorderInFolder(d: LayoutDashboard, folderId: string, nodeId: string, toIndex: number): LayoutDashboard {
  checkIndex(toIndex);
  const loc = locate(d, folderId);
  if (!loc) throw new TreeOpError('That folder no longer exists.');
  const f = findNode(d, folderId);
  if (f.kind !== 'folder') throw new TreeOpError('Only a folder keeps what is inside it in order.');
  const list = kids(f.content);
  const from = list.findIndex((n) => n.id === nodeId);
  if (from === -1) throw new TreeOpError('That tile or folder is not in this folder.');
  if (Math.min(Math.max(0, toIndex), list.length - 1) === from) return d;
  return moveBetween(d, [nodeId], { tabId: loc.tabId, folderId }, toIndex);
}

/** Deep-copy a node with fresh ids (nodes and every descendant) drawn from `used`. */
function cloneWithNewIds(node: LayoutNode, used: Set<string>): LayoutNode {
  const copy = structuredClone(node) as LayoutNode;
  const walk = (n: LayoutNode): void => {
    n.id = uniqueId(n.kind, used);
    if (n.kind === 'folder') kids(n.content).forEach(walk);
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
function nameCopies(c: Container, copies: LayoutNode[], naming: CopyNaming): void {
  for (const kind of ['tile', 'folder'] as const) {
    const mine = copies.filter((n) => n.kind === kind);
    if (mine.length === 0) continue;
    const taken = kids(c).filter((n) => n.kind === kind).map((n) => n.name ?? '');
    const names = copyNames(mine.map((n) => n.name ?? ''), taken, naming === 'always');
    mine.forEach((n, i) => (n.name = names[i]));
  }
}

/** Deep copies of `ids` (fresh ids avoiding `allIds`) put in `to` at `where`, named by `naming`. */
export function copyNodes(
  d: LayoutDashboard, ids: string[], to: ContainerRef, where: Where, allIds: Set<string>,
  push?: Map<string, Placement>, naming: CopyNaming = 'clash'
): { dashboard: LayoutDashboard; newIds: string[]; grown: GrownCopy[] } {
  const nodes = mustFind(d, ids);
  const r = resolveRef(d, to);
  const used = new Set(allIds); // never mutate the caller's set
  const copies = nodes.map((n) => cloneWithNewIds(n, used));
  nameCopies(r.container, copies, naming);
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
 * untouched. Returns what was grown, for the caller to say so. No room across the tab: TreeOpError.
 */
export function growNewFolders(
  d: LayoutDashboard, copies: { id: string; name: string }[]
): { dashboard: LayoutDashboard; grown: GrownCopy[] } {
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
    const p = findNode(out, c.id).placement as Placement;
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
  d: LayoutDashboard, nodes: LayoutNode[], to: ContainerRef, where: Where,
  allIds: Set<string>, push?: Map<string, Placement>
): { dashboard: LayoutDashboard; newIds: string[]; grown: GrownCopy[] } {
  const r = resolveRef(d, to);
  const used = new Set(allIds);
  const copies = nodes.map((n) => cloneWithNewIds(n, used));
  nameCopies(r.container, copies, 'clash'); // "(Copy)" only when the name is taken here
  // A snapshot with no placement came from inside a folder.
  const { add, index } = shapeFor(d, to, copies, where, nodes.map((n) => !n.placement));
  const g = growNewFolders(commit(d, to, add, index, push), copies.map((c, i) => ({ id: c.id, name: nodes[i].name ?? '' })));
  return { dashboard: g.dashboard, newIds: copies.map((c) => c.id), grown: g.grown };
}

/** Insert a NEW node (its ids unused) into `to` at `where`. */
export function insertNode(
  d: LayoutDashboard, node: LayoutNode, to: ContainerRef, where: Placement | number, push?: Map<string, Placement>
): LayoutDashboard {
  const seen = new Set<string>();
  const walk = (n: LayoutNode): void => {
    if (locate(d, n.id) || seen.has(n.id)) throw new TreeOpError('That tile or folder is already on this dashboard.');
    seen.add(n.id);
    if (n.kind === 'folder') kids(n.content).forEach(walk);
  };
  walk(node);
  const { add, index } = shapeFor(d, to, [node], typeof where === 'number' ? where : [where], [false]);
  return commit(d, to, add, index, push);
}

/** Insert a NEW node into folder `folderId` at `index` (past the end appends). */
export function insertIntoFolder(d: LayoutDashboard, folderId: string, node: LayoutNode, index: number): LayoutDashboard {
  checkIndex(index);
  const loc = locate(d, folderId);
  if (!loc) throw new TreeOpError('That folder no longer exists.');
  if (findNode(d, folderId).kind !== 'folder') throw new TreeOpError('Only a folder keeps what is inside it in order.');
  return insertNode(d, node, { tabId: loc.tabId, folderId }, index);
}

/**
 * A copy of `id` next to it, named "<name> (Copy)" (copyName.ts): inside a folder right after the
 * source; on a tab at the first free cells of its span.
 */
export function duplicateNode(
  d: LayoutDashboard, id: string, allIds: Set<string>
): { dashboard: LayoutDashboard; newId: string; grown: GrownCopy[] } {
  const node = findNode(d, id);
  const loc = locate(d, id)!;
  const ref = refOf(loc);
  let where: Where;
  if (ref.folderId !== undefined) {
    where = loc.index + 1;
  } else {
    const r = resolveRef(d, ref);
    const span = tabSpan(node);
    const cell = firstFreeCell(r.container, span.w, span.h);
    if (node.placement?.z !== undefined) cell.z = node.placement.z;
    where = [cell];
  }
  const out = copyNodes(d, [id], ref, where, allIds, undefined, 'always');
  return { dashboard: out.dashboard, newId: out.newIds[0], grown: out.grown };
}

// ---------------------------------------------------------------- merge into a new folder

/**
 * Merge `draggedIds` and the target tile into a new minimised folder in the target's place:
 * `{ size: 'medium', contentSize: 'medium', itemSizing: 'own', content: { children: [target, ...dragged] } }`, the
 * children in that order with no placements. On a tab the folder keeps the default open box
 * (defaultFolderBox: 12 x 8 for a Medium folder with Medium contents, raised to its minimum) at the target's top-left (shifted left at the right edge);
 * nodes it now overlaps are pushed aside (pushAside), so the result never overlaps. Inside a folder
 * it takes the target's index. `allIds` is every id in the document; the new folder id avoids it.
 */
export function mergeIntoNewFolder(
  d: LayoutDashboard, draggedIds: string[], targetTileId: string, allIds: Set<string>
): { dashboard: LayoutDashboard; folderId: string } {
  const target = findNode(d, targetTileId);
  if (target.kind !== 'tile') throw new TreeOpError('Tiles and folders can only be dropped onto a tile to make a folder.');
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
 * "New folder" (itemSizing 'own') where the first of them was: the selection bar's "Make a folder".
 * The folder holds them in that order. When the first was on a tab the folder takes its top-left at
 * the default open box (defaultFolderBox), at the dashboard's New item size, and the neighbours it
 * now overlaps are pushed aside; when the first was in a folder it takes its index and the tab-level
 * box grows to its new minimum (growForMinimum). Shares its placement with mergeIntoNewFolder.
 * Nothing selected, an item with the folder that contains it (a folder inside itself), or a landing
 * too many levels down (checked before anything else): a TreeOpError with the reason.
 */
export function groupIntoNewFolder(
  d: LayoutDashboard, ids: string[], allIds: Set<string>
): { dashboard: LayoutDashboard; folderId: string } {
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
function newFolderInPlace(d: LayoutDashboard, anchorId: string, members: string[], folderId: string): LayoutDashboard {
  const anchor = findNode(d, anchorId);
  const ref = refOf(locate(d, anchorId)!);
  const parent = ref.folderId !== undefined ? findNode(d, ref.folderId) : undefined;
  const size: FolderNode['contentSize'] =
    parent?.kind !== 'folder' ? sizeOf(d.newItemSize) : itemSizingOf(parent) === 'own' ? sizeOf(anchor.size) : (parent.contentSize ?? 'medium');
  const folder: FolderNode = {
    kind: 'folder', id: folderId, name: 'New folder', display: 'collapsed', size,
    contentSize: parent?.kind === 'folder' ? size : 'medium', itemSizing: 'own',
    shape: SHAPE_CREATED, showTitle: true, content: { children: members.map((id) => unplaced(findNode(d, id))) }
  };
  // The anchor stays in the tree until the folder replaces it, so the folder keeps its place.
  const without = removeIds(d, new Set(members.filter((id) => id !== anchorId)));
  if (ref.folderId !== undefined) {
    const merged = editContainer(without, ref, (c) => ({
      ...c, children: kids(c).map((x) => (x.id === anchorId ? folder : x))
    }));
    return growForMinimum(d, merged, ref.folderId);
  }
  const after = resolveRef(without, ref);
  const cols = containerColumns(after.container);
  const box = defaultFolderBox(folder);
  const w = Math.min(box.w, cols);
  const tp = anchor.placement as Placement;
  const placement: Placement = { x: Math.max(0, Math.min(Math.floor(tp.x), cols - w)), y: Math.floor(tp.y), w, h: box.h };
  if (tp.z !== undefined) placement.z = tp.z;
  folder.placement = placement;
  const push = pushAside(after.container, new Set(members), placement);
  return editContainer(without, ref, (c) => {
    const next = { ...c, children: applyPush(kids(c), push).map((x) => (x.id === anchorId ? folder : x)) };
    assertGridNoOverlap(next, new Set([folderId, ...push.keys()]));
    return next;
  });
}

/**
 * The free spot of size w x h on tab root `c` closest to `near` (cells away, then higher, then further
 * left): "spreading into the nearest free space". Always finds one (the row below everything is free).
 */
function nearestFreeCell(c: Container, w: number, h: number, near: { x: number; y: number }): Placement {
  const cols = containerColumns(c);
  const cw = Math.min(Math.max(1, Math.floor(w) || 1), cols);
  const ch = Math.max(1, Math.floor(h) || 1);
  const taken = kids(c).filter(isPlaced).map((n) => clampPlacement(n.placement, cols));
  const bottom = taken.reduce((m, t) => Math.max(m, t.y + t.h), 0);
  let best: Placement | undefined;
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
 * All or nothing: when the parent cannot take them all, TreeOpError says so in plain words and
 * nothing is changed. An empty folder is refused (there is nothing to take out).
 */
export function extractFolder(d: LayoutDashboard, folderId: string): LayoutDashboard {
  const folder = findNode(d, folderId);
  if (folder.kind !== 'folder') throw new TreeOpError('Only a folder can have what is inside it taken out.');
  const items = kids(folder.content);
  const fname = folder.name || 'Untitled';
  if (items.length === 0) throw new TreeOpError(`'${fname}' is empty, so there is nothing to take out.`);
  const loc = locate(d, folderId)!;
  const ref = refOf(loc);
  const parent = ref.folderId !== undefined ? findNode(d, ref.folderId) : undefined;
  const where = parent ? `'${parent.name || 'Untitled'}'` : `'${findTab(d, ref.tabId).name || 'Untitled'}'`;
  const noRoom = () =>
    new TreeOpError(`There isn't room in ${where} for everything in '${fname}' (${items.length === 1 ? '1 tile or folder' : `${items.length} tiles and folders`}).`);
  const without = removeIds(d, new Set([folderId]));
  try {
    if (parent) return commit(without, ref, items.map(unplaced), loc.index);
    const cols = containerColumns(resolveRef(without, ref).container);
    const fp = folder.kind === 'folder' && isPlaced(folder) ? clampPlacement(folder.placement as Placement, cols) : { x: 0, y: 0 };
    const work: Container = { columns: cols, children: [...kids(resolveRef(without, ref).container)] };
    const add: LayoutNode[] = items.map((n, i) => {
      const { w, h } = tabSpan(n);
      const at = nearestFreeCell(work, w, h, fp);
      work.children.push({ kind: 'tile', id: `\u0000slot-${i}`, placement: at } as unknown as LayoutNode);
      return placedOnTab(n, at, cols, true);
    });
    return commit(without, ref, add, undefined);
  } catch (e) {
    if (e instanceof TreeOpError) throw noRoom();
    throw e;
  }
}

// ---------------------------------------------------------------- update / delete / resize / z

export function updateNode(d: LayoutDashboard, id: string, patch: Partial<LayoutNode>): LayoutDashboard {
  findNode(d, id);
  const p = patch as Record<string, unknown>;
  for (const k of ['id', 'kind', 'placement', 'content']) {
    if (k in p) throw new TreeOpError("That can't be changed here.");
  }
  return mapTabs(d, (n) => (n.id === id ? ({ ...n, ...patch } as LayoutNode) : n));
}

/**
 * Set a folder's SAVED default display (what a browser with no remembered view shows).
 * Unchanged → the same dashboard (no undo step).
 */
export function setFolderDisplay(
  d: LayoutDashboard, id: string, display: FolderNode['display']
): LayoutDashboard {
  if (display !== 'expanded' && display !== 'collapsed') throw new TreeOpError("That folder setting isn't valid. Pick one from the list.");
  const node = findNode(d, id);
  if (node.kind !== 'folder') throw new TreeOpError('Only folders can start collapsed or expanded.');
  if (node.display === display) return d;
  return mapTabs(d, (n) => (n.id === id ? ({ ...n, display } as LayoutNode) : n));
}

export function deleteNodes(d: LayoutDashboard, ids: string[]): LayoutDashboard {
  mustFind(d, ids);
  return removeIds(d, new Set(ids));
}

/** The tab root holding `id`, refusing an item inside a folder (it has no placement there). */
function onTab(d: LayoutDashboard, id: string, what: string): { node: LayoutNode; ref: ContainerRef; r: Resolved } {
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
export function resizedPlacement(d: LayoutDashboard, id: string, w: number, h: number): Placement {
  if (!Number.isFinite(w) || !Number.isFinite(h)) throw new TreeOpError('That size is not valid.');
  const { node, r } = onTab(d, id, 'resized');
  const cols = containerColumns(r.container);
  if (node.kind === 'tile' && node.type === 'note') {
    // A note (Task 108): never narrower than its Size; as wide as the tab allows. At its Size's width it is
    // its square again; wider, it is `h` rows high (resize.resizeTarget works out the rows its text needs).
    const span = sizeSpan(node.size);
    const sized = clampPlacement({ ...(node.placement as Placement), w, h }, cols);
    sized.w = Math.max(sized.w, Math.min(span, cols - sized.x));
    if (sized.w <= span) sized.h = span;
    return sized;
  }
  if (node.kind !== 'folder') throw new TreeOpError('A tile takes the space of its Size — change its Size in the tile dialog instead.');
  const sized = clampPlacement({ ...(node.placement as Placement), w, h }, cols);
  const min = folderMinCells(node);
  sized.w = Math.max(sized.w, Math.min(min.w, cols - sized.x));
  sized.h = Math.max(sized.h, min.h);
  return sized;
}

/**
 * The tab-level folder holding `id` (or `id` itself) grown to its smallest open box when it is below
 * it — after its contents size (or a sub-folder's) went up. Its neighbours are
 * pushed aside by the push-aside rules (pushAside). Already big enough, or not on a tab: the same dashboard.
 * No room across the tab: TreeOpError with the reason, nothing changed.
 */
export function fitFolderMinimum(d: LayoutDashboard, id: string): LayoutDashboard {
  const loc = locate(d, id);
  if (!loc) throw new TreeOpError('That folder no longer exists.');
  const topId = loc.folderChain[0] ?? id;
  const top = findNode(d, topId);
  if (top.kind !== 'folder' || !isPlaced(top)) return d;
  const r = resolveRef(d, refOf(locate(d, topId)!));
  const cols = containerColumns(r.container);
  const min = folderMinCells(top);
  const cur = clampPlacement(top.placement as Placement, cols);
  if (cur.w >= min.w && cur.h >= min.h) return d;
  if (min.w > cols) {
    throw new TreeOpError(
      `There isn't room for "${top.name || 'Untitled'}" here: open, it needs at least ${min.w} columns ` +
        `(room for its ${SIZE_LABELS[levelItemSize(top)]} tiles and folders` +
        `${(top.content?.children ?? []).some((c) => c?.kind === 'folder') ? ' and for the folders inside it to open' : ''}) ` +
        `and this tab has ${cols}.`
    );
  }
  const w = Math.max(cur.w, min.w);
  const at: Placement = { x: Math.min(cur.x, cols - w), y: cur.y, w, h: Math.max(cur.h, min.h) };
  if (cur.z !== undefined) at.z = cur.z;
  return placeNode(d, topId, at, pushAside(r.container, new Set([topId]), at));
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
 * in the same operation (so the same undo step); no room is a TreeOpError with the reason. A move that
 * does not raise the minimum leaves the box exactly as it was.
 */
function growForMinimum(before: LayoutDashboard, after: LayoutDashboard, folderId: string): LayoutDashboard {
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
  d: LayoutDashboard, id: string, w: number, h: number, push?: Map<string, Placement>
): LayoutDashboard {
  return placeNode(d, id, resizedPlacement(d, id, w, h), push);
}

/**
 * Put `id` at `at` (position and size) on its tab, applying `push` to its siblings (pushAside,
 * the push map). Used when a tile's Size sets its span, which may also shift it left at
 * the right edge. Validated and never overlapping (else TreeOpError).
 */
export function placeNode(
  d: LayoutDashboard, id: string, at: Placement, push?: Map<string, Placement>
): LayoutDashboard {
  const { node, ref, r } = onTab(d, id, 'placed');
  const placed = placedOnTab(node, at, containerColumns(r.container), false);
  const changed = new Set<string>([id, ...(push ? push.keys() : [])]);
  return editContainer(d, ref, (c) => {
    const next = { ...c, children: applyPush(kids(c), push).map((n) => (n.id === id ? placed : n)) };
    assertGridNoOverlap(next, changed);
    return next;
  });
}

const Z_LIMIT = 1000;
/** A node's z as stored, read the way the renderer reads it: finite, truncated, within ±1000. */
function zOf(n: LayoutNode | undefined): number {
  const z = n?.placement?.z;
  return typeof z === 'number' && Number.isFinite(z) ? Math.min(Z_LIMIT, Math.max(-Z_LIMIT, Math.trunc(z))) : 0;
}

/**
 * Bring forward (above every sibling) / send back (below every sibling) on a tab. Unchanged → the
 * same dashboard. At the ±1000 limit the siblings are first renumbered 0..n-1 in their current
 * stacking order (z, then document order, as rendered), so a tie at the limit still moves past.
 */
export function setZ(d: LayoutDashboard, id: string, dir: 'forward' | 'back'): LayoutDashboard {
  const { node, ref, r } = onTab(d, id, 'brought forward or sent back');
  const list = kids(r.container);
  const others = list.filter((n) => n.id !== id).map(zOf);
  const cur = zOf(node);
  if (others.length === 0) return d;
  const top = Math.max(...others);
  const bottom = Math.min(...others);
  if (dir === 'forward' ? top < cur : bottom > cur) return d; // already in front / behind
  const want = dir === 'forward' ? top + 1 : bottom - 1;
  if (want <= Z_LIMIT && want >= -Z_LIMIT) {
    return mapTabs(d, (n) => (n.id === id ? ({ ...n, placement: { ...n.placement, z: want } } as LayoutNode) : n));
  }
  // At the limit: renumber in stacking order, then put this one past the end.
  const stack = list.map((n, i) => ({ n, i })).filter((e) => e.n.id !== id).sort((a, b) => zOf(a.n) - zOf(b.n) || a.i - b.i);
  const z = new Map<string, number>(stack.map((e, k) => [e.n.id, k]));
  z.set(id, dir === 'forward' ? stack.length : -1);
  return editContainer(d, ref, (c) => ({
    ...c,
    children: kids(c).map((n) => (z.has(n.id) && n.placement ? ({ ...n, placement: { ...n.placement, z: z.get(n.id) } } as LayoutNode) : n))
  }));
}

// ---------------------------------------------------------------- tabs

export function reorderTabs(d: LayoutDashboard, tabIds: string[]): LayoutDashboard {
  const have = d.tabs.map((t) => t.id);
  if (tabIds.length !== have.length || new Set(tabIds).size !== tabIds.length || !tabIds.every((i) => have.includes(i))) {
    throw new TreeOpError('The tab order is not valid.');
  }
  return { ...d, tabs: tabIds.map((i) => d.tabs.find((t) => t.id === i) as LayoutTab) };
}

export function addTab(d: LayoutDashboard, name: string): { dashboard: LayoutDashboard; tabId: string } {
  const clean = (name ?? '').trim();
  if (!clean) throw new TreeOpError('A tab needs a name.');
  const tabId = newNodeId('tab');
  const tab: LayoutTab = { id: tabId, name: clean, root: { columns: ROOT_COLUMNS, children: [] } };
  return { dashboard: { ...d, tabs: [...d.tabs, tab] }, tabId };
}

export function updateTab(d: LayoutDashboard, tabId: string, patch: Partial<LayoutTab>): LayoutDashboard {
  findTab(d, tabId);
  if ('id' in patch && patch.id !== tabId) throw new TreeOpError("That can't be changed here.");
  return { ...d, tabs: d.tabs.map((t) => (t.id === tabId ? { ...t, ...patch } : t)) };
}

/**
 * Append a deep copy of a tab, named "<name> (Copy)" ("(Copy 2)"… when taken: copyName.ts), with a new tab id and new ids for every
 * node. `allIds` is every id in the document (all dashboards + draft); new ids avoid it.
 */
export function duplicateTab(
  d: LayoutDashboard, tabId: string, allIds: Set<string>
): { dashboard: LayoutDashboard; tabId: string; grown: GrownCopy[] } {
  const src = findTab(d, tabId);
  const used = new Set(allIds);
  for (const t of d.tabs) used.add(t.id);
  let newId = newNodeId('tab');
  for (let i = 0; used.has(newId) && i < 1000; i++) newId = newNodeId('tab');
  if (used.has(newId)) throw new TreeOpError("HOPS couldn't add that just now. Try again.");
  const copy: LayoutTab = {
    ...structuredClone(src),
    id: newId,
    name: copyName(src.name, d.tabs.map((t) => t.name), true),
    root: { ...src.root, children: kids(src.root).map((n) => cloneWithNewIds(n, used)) }
  };
  // Its folders on the tab are new copies: one stored below its minimum is grown to it (growNewFolders).
  const srcKids = kids(src.root);
  const g = growNewFolders({ ...d, tabs: [...d.tabs, copy] }, kids(copy.root).map((n, i) => ({ id: n.id, name: srcKids[i]?.name ?? '' })));
  return { dashboard: g.dashboard, tabId: newId, grown: g.grown };
}

export function deleteTab(d: LayoutDashboard, tabId: string): LayoutDashboard {
  findTab(d, tabId);
  if (d.tabs.length <= 1) throw new TreeOpError('A dashboard needs at least one tab.');
  return { ...d, tabs: d.tabs.filter((t) => t.id !== tabId) };
}

// ---------------------------------------------------------------- free cells / reflow (tab level)

/** First position of size w x h on tab root `c` that overlaps nothing: row-major, one cell at a time. */
export function firstFreeCell(c: Container, w: number, h: number): Placement {
  const cols = containerColumns(c);
  const cw = Math.min(Math.max(1, Math.floor(w) || 1), cols);
  const chh = Math.max(1, Math.floor(h) || 1);
  const taken = kids(c).filter(isPlaced).map((n) => n.placement);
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
 * never pushed, so such an overlap would stay). Ruling K: the Go twin
 * (backend/internal/configdoc/foldergrow.go pushAside: the upgrade's B3 and the import fallback)
 * follows the same rule; both run backend/internal/configdoc/testdata/push_below_cases.json.
 */
export function pushAside(
  c: Container, moving: Set<string>, target: Placement, fixed: Set<string> = new Set()
): Map<string, Placement> {
  const out = new Map<string, Placement>();
  const cols = containerColumns(c);
  const tgt = clampPlacement(target, cols);
  const placed = kids(c).filter((n) => isPlaced(n) && !moving.has(n.id));
  const pinned = placed.filter((n) => fixed.has(n.id)).map((n) => clampPlacement(n.placement as Placement, cols));
  const others = placed
    .filter((n) => !fixed.has(n.id))
    .map((n, i) => ({ id: n.id, i, p: clampPlacement(n.placement as Placement, cols) }))
    .sort((a, b) => a.p.y - b.p.y || a.p.x - b.p.x || a.i - b.i);
  const order = new Map(others.map((o, k) => [o.id, k]));
  const where = new Map(others.map((o) => [o.id, o.p]));
  const settled: Placement[] = [tgt, ...pinned]; // `fixed` ids never move: what is pushed goes below them
  const settledIds = new Set<string>();
  // Pending pushes: id -> the placement it is pushed to (only ever lower).
  const pending = new Map<string, Placement>();
  const pushBelow = (by: Placement) => {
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
