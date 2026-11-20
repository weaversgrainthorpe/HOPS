/**
 * Edit-mode actions behind the toolbar, context menu, dialogs and keyboard.
 * Every action edits the session DRAFT through editSession.apply (so it is
 * undoable, and a refused tree op is toasted by apply). Nothing here writes to
 * the server; saving is the session's job.
 */
import { get } from 'svelte/store';
import type {
  ContainerRef
} from './treeOps';
import {
  TreeOpError, cellIsFree, copyNodes, deleteNodes, extractFolder, duplicateNode, firstFreeCell,
  insertNode, locate, moveNodes, newNodeId, resolveContainer, setFolderDisplay, setZ,
  addTab, assertFolderLook, fitFolderMinimum, placeNode, pushAside, resizedPlacement,
  updateNode, updateTab
} from './treeOps';
import type {
  Container, FolderNode, ItemSize, LayoutDashboard, LayoutDoc, LayoutNode, LayoutTab, Placement, TileNode
} from '$lib/types/layout';
import type { Background, HeaderConfig } from '$lib/types';
import { SHAPE_CREATED, defaultFolderBox, SIZE_LABELS, isPlaced, isWideNote, sizeOf, sizeSpan, tabSpan } from '$lib/layout/geometry';
import { itemSizingOf } from '$lib/layout/inPlace';
import { noteFitRows } from '$lib/layout/noteFit';
import { lastCellPx } from '$lib/layout/canvasWidth';
import { withLook } from './dashboardLook';
import { config, layoutDoc, findLayoutDashboard, applySavedLayout, loadConfig, layoutFormProblem, showSaveWarning } from '$lib/stores/config';
import { apply, session, rebaseCleanSession, recordCrossMove, holdBusy, refusedWhileBusy, reloadNoting, sessionConflict, undoCrossMove, editLeaseToken, type CrossMove } from '$lib/stores/editSession';
import { countedIds, theseItems } from './selection';
import { transferNodes, ConflictError, EditLeaseError, httpStatusOf, offerEditLeaseTakeOver, outcomeUnknown, type TransferRequest, type SettingsChanges } from '$lib/utils/api';
import { logError } from '$lib/utils/errors';
import { toast } from '$lib/stores/toast';
import { clearSelection, selectOnly, toggleNode } from '$lib/stores/nodeSelection';
import { folderNavFor, forgetFolderMemory, revealItemPage } from '$lib/stores/folderView';
import { closeMovedOpen, inPlacePagesFor } from '$lib/stores/openInPlace';
import { outStarts, playOutOfFolders, sayAnimationFailure, type OutStart } from './drag/dropAnimation';
import { abortExtract, playDuplicate, playExtract, startExtract } from './drag/flourishes';
import { isValidUrl } from '$lib/utils/url';
import { sayGrownCopies } from './grownCopies';
import type { GrownCopy } from './treeOps';
import { showElsewhereAction, showNewCopies, showSafely } from './showCopies';
import { NOT_EDITING } from '$lib/editor/editWords';

export type Cell = { x: number; y: number };

/** A plain JSON copy (dialog state may be a Svelte $state proxy, which structuredClone refuses). */
export function plain<T>(v: T): T {
  return v === undefined ? v : (JSON.parse(JSON.stringify(v)) as T);
}

export function currentDraft(): LayoutDashboard | null {
  return get(session)?.draft ?? null;
}

/** Every id in the document: all dashboards in the stored layout plus the draft. */
export function documentIds(): Set<string> {
  const out = new Set<string>();
  const walk = (c: Container | undefined) => {
    for (const n of Array.isArray(c?.children) ? c!.children : []) {
      if (!n || typeof n.id !== 'string') continue;
      out.add(n.id);
      if (n.kind === 'folder') walk(n.content);
    }
  };
  const addDash = (d: LayoutDashboard) => {
    for (const t of Array.isArray(d.tabs) ? d.tabs : []) {
      out.add(t.id);
      walk(t.root);
    }
  };
  for (const d of get(layoutDoc)?.dashboards ?? []) addDash(d);
  const draft = currentDraft();
  if (draft) addDash(draft);
  return out;
}

function tabOf(d: LayoutDashboard, tabId: string): LayoutTab | undefined {
  return d.tabs.find((t) => t.id === tabId);
}

/** The cells an item takes on a tab (geometry.tabSpan): a tile its Size's span; a folder its box. */
export function sizeFor(n: Pick<LayoutNode, 'kind' | 'placement'> & { size?: unknown }): { w: number; h: number } {
  return tabSpan(n);
}

// ---------------------------------------------------------------- sizes

export type TileSize = ItemSize;

/**
 * The size an item SHOWS at: on a tab (`parent` undefined) and inside a folder whose items are each
 * at their own size, its own size; inside a one-size folder (itemSizing missing or 'one'), the
 * folder's contents size, for tiles and sub-folders alike. The item's own size never changes by
 * being in a folder. Missing or unknown = Medium.
 */
export function displaySize(node: Pick<LayoutNode, 'kind'> & { size?: unknown }, parent: FolderNode | undefined): ItemSize {
  return sizeOf(parent && itemSizingOf(parent) === 'one' ? parent.contentSize : node.size);
}

/** A tile's own Size, as the dialog shows it: one of the five sizes (missing or unknown = Medium). */
export function tileSizeOf(t: { size?: unknown }): TileSize {
  return sizeOf(t.size);
}

export type SizeResult =
  /** `at` is set for a tile on a tab (its new span); a tile inside a folder has no placement. */
  | { kind: 'size'; id: string; at?: Placement; push: Map<string, Placement> }
  | { kind: 'invalid'; reason: string };

/**
 * Where tile `id` goes when its Size is set to `size`. On a tab: the span (sizeSpan) at its own
 * top-left, shifted left when it would pass the right edge, with neighbours pushed aside
 * (pushAside, as drag and resize). Inside a folder the tile keeps its place in the order; when it
 * shows at its own size there (an own-size folder) the tab-level box holding it grows to its new
 * minimum (fitFolderMinimum, neighbours pushed). Trial-run, so a returned target never throws on
 * commit. Pure.
 */
export function sizeTarget(d: LayoutDashboard, id: string, size: unknown): SizeResult {
  try {
    const n = findIn(d, id);
    const to = containerOfNode(d, id);
    if (!n || !to) return { kind: 'invalid', reason: 'That tile or folder is no longer on this dashboard.' };
    if (n.kind !== 'tile') return { kind: 'invalid', reason: 'Only tiles have a size.' };
    if (to.folderId !== undefined) {
      fitFolderMinimum(updateNode(d, id, { size: sizeOf(size) } as Partial<LayoutNode>), id); // the very op the commit runs
      return { kind: 'size', id, push: new Map() };
    }
    const r = resolveContainer(d, to);
    const span = sizeSpan(size);
    if (span > r.columns) return { kind: 'invalid', reason: tooNarrow(size, r.columns) };
    const cur = n.placement as Placement;
    const x = Math.min(Math.max(0, Math.floor(cur.x)), r.columns - span);
    const at: Placement = { x, y: Math.max(0, Math.floor(cur.y)), w: span, h: span };
    if (cur.z !== undefined) at.z = cur.z;
    const push = pushAside(r.container, new Set([id]), at);
    placeNode(updateNode(d, id, { size: sizeOf(size) } as Partial<LayoutNode>), id, at, push); // the very op the commit runs
    return { kind: 'size', id, at, push };
  } catch (e) {
    return { kind: 'invalid', reason: e instanceof Error && e.message ? e.message : "That size isn't possible here." };
  }
}

function sizeName(size: unknown): string {
  return SIZE_LABELS[sizeOf(size)];
}

function tooNarrow(size: unknown, columns: number): string {
  return `There isn't room for a ${sizeName(size)} tile here: this tab is only ${columns} column${columns === 1 ? '' : 's'} wide.`;
}

/** Why a NEW tile of `size` can't go in `to` (too narrow), or null. A folder takes any size. */
export function newTileSizeProblem(d: LayoutDashboard, to: ContainerRef, size: unknown): string | null {
  try {
    const r = resolveContainer(d, to);
    if (r.kind === 'folder') return null;
    return sizeSpan(size) > r.columns ? tooNarrow(size, r.columns) : null;
  } catch (e) {
    return e instanceof Error && e.message ? e.message : "That size isn't possible here.";
  }
}

/** Nodes of the draft by id (refusing one that has gone). */
export function nodesOf(d: LayoutDashboard, ids: string[]): LayoutNode[] {
  return ids.map((id) => {
    const n = findIn(d, id);
    if (!n) throw new TreeOpError('That tile or folder is no longer on this dashboard.');
    return n;
  });
}

/**
 * Placements for `nodes` going onto tab `to`, none overlapping each other or what is there. The
 * first goes at `cell` when it is free there; the rest (or all, without a usable cell) at
 * firstFreeCell — never a fake push. Stored footprints count, so a minimised folder's
 * reserved cells are taken. A folder target is ordered: no placements ([]).
 *
 * `atEnd` (Move/Copy to… onto a tab): all of them go below everything already on the tab, in their
 * order, filling the rows from there (the server's rule for a transfer with atEnd); `cell` is unused.
 */
export function placementsFor(
  d: LayoutDashboard, to: ContainerRef, nodes: (Pick<LayoutNode, 'kind' | 'placement'> & { size?: unknown })[], cell?: Cell,
  atEnd = false
): Placement[] {
  const r = resolveContainer(d, to);
  if (r.kind === 'folder') return [];
  const work: Container = { columns: r.columns, children: [...r.container.children] };
  const bottom = Math.ceil(
    work.children.filter((n) => isPlaced(n)).reduce((m, n) => Math.max(m, n.placement!.y + n.placement!.h), 0)
  );
  const out: Placement[] = [];
  nodes.forEach((n, i) => {
    const { w, h } = sizeFor(n);
    let at: Placement | undefined;
    if (atEnd) {
      const cw = Math.min(w, r.columns);
      for (let y = bottom; !at; y++) {
        for (let x = 0; x + cw <= r.columns && !at; x++) {
          const cand: Placement = { x, y, w: cw, h };
          if (cellIsFree(work, cand)) at = cand;
        }
      }
    } else if (i === 0 && cell) {
      const cand: Placement = { x: Math.floor(cell.x), y: Math.floor(cell.y), w: Math.min(w, r.columns), h };
      if (cellIsFree(work, cand)) at = cand;
    }
    if (!at) {
      at = firstFreeCell(work, w, h);
      at.h = h;
    }
    out.push(at);
    work.children.push({ kind: 'tile', id: `\u0000slot-${i}`, placement: at } as unknown as LayoutNode);
  });
  return out;
}

/** `a` sorts before `b`, comparing entry by entry. */
function lexLess(a: number[], b: number[]): boolean {
  for (let k = 0; k < a.length; k++) if (a[k] !== b[k]) return a[k] < b[k];
  return false;
}

/**
 * Placements for `nodes` going onto tab `to` as close as there is room to `near` (the item a Paste was
 * asked beside), none overlapping each other or what is there: each in turn takes the free spot with
 * the smallest gap to `near`, then the one on `near`'s rows, then one to its right before its left,
 * then reading order. Below everything is always free, so every node gets a spot. A folder: [].
 */
export function placementsNear(
  d: LayoutDashboard, to: ContainerRef, nodes: (Pick<LayoutNode, 'kind' | 'placement'> & { size?: unknown })[], near: Placement
): Placement[] {
  const r = resolveContainer(d, to);
  if (r.kind === 'folder') return [];
  const work: Container = { columns: r.columns, children: [...r.container.children] };
  const out: Placement[] = [];
  nodes.forEach((n, i) => {
    const { w, h } = sizeFor(n);
    const cw = Math.min(w, r.columns);
    const bottom = work.children
      .filter((c) => isPlaced(c))
      .reduce((m, c) => Math.max(m, c.placement!.y + c.placement!.h), near.y + near.h);
    let best: Placement | undefined;
    let bestScore: number[] = [];
    for (let y = 0; y <= bottom; y++) {
      for (let x = 0; x + cw <= r.columns; x++) {
        const cand: Placement = { x, y, w: cw, h };
        if (!cellIsFree(work, cand)) continue;
        const dx = Math.max(0, cand.x - (near.x + near.w), near.x - (cand.x + cw));
        const dy = Math.max(0, cand.y - (near.y + near.h), near.y - (cand.y + h));
        const score = [dx + dy, Math.abs(cand.y - near.y), cand.x < near.x ? 1 : 0];
        if (!best || lexLess(score, bestScore)) {
          best = cand;
          bestScore = score;
        }
      }
    }
    const at = best ?? { ...firstFreeCell(work, w, h), h };
    out.push(at);
    work.children.push({ kind: 'tile', id: `\u0000near-${i}`, placement: at } as unknown as LayoutNode);
  });
  return out;
}

// ---------------------------------------------------------------- new nodes

/**
 * The size new items are made at: the dashboard's "New item size" (its `newItemSize`; missing or unknown
 * = Medium). `d` is the dashboard the item goes into (default: the draft being edited, or none = Medium).
 */
export function newItemSizeOf(d?: { newItemSize?: unknown } | null): ItemSize {
  return sizeOf((d === undefined ? currentDraft() : d)?.newItemSize);
}

export function blankTile(d?: { newItemSize?: unknown } | null): TileNode {
  return { kind: 'tile', id: '', type: 'link', name: '', url: '', icon: '', openMode: 'newtab', size: newItemSizeOf(d), order: 0 };
}

export function blankFolder(d?: { newItemSize?: unknown } | null): FolderNode {
  const size = newItemSizeOf(d);
  const box = defaultFolderBox({ size, contentSize: 'medium' });
  return {
    kind: 'folder', id: '', name: 'New folder', display: 'expanded', size, contentSize: 'medium',
    itemSizing: 'own', shape: SHAPE_CREATED, showTitle: true, placement: { x: 0, y: 0, ...box }, content: { children: [] }
  };
}

function freshId(kind: 'tile' | 'folder'): string {
  const used = documentIds();
  for (let i = 0; i < 1000; i++) {
    const id = newNodeId(kind);
    if (!used.has(id)) return id;
  }
  throw new TreeOpError("HOPS couldn't add that just now. Try again.");
}

/** A link tile needs a URL (a note and an SSH script tile need none; the SSH script editor checks its own fields) the allow-list accepts (security checklist). Returns the reason, or null. */
export function tileProblem(t: Partial<TileNode>): string | null {
  if (!t.name || !String(t.name).trim()) return 'A tile needs a name.';
  if (t.type !== 'note' && t.type !== 'sshScript' && !isValidUrl(String(t.url ?? ''))) {
    return "That URL can't be used: it must start with http://, https:// or another allowed scheme.";
  }
  return null;
}

/**
 * Insert an already-id'd new item into `to` (pure): a tile takes its Size's span on a tab (too
 * narrow a tab refuses, saying why) at `cell` if free, else the first free cell; in a folder it goes
 * at the end of the order (no placement). Shared by addNode and the "Add to HOPS" page.
 */
export function insertNew(d: LayoutDashboard, placed: LayoutNode, to: ContainerRef, cell?: Cell): LayoutDashboard {
  if (placed.kind === 'tile') {
    const why = newTileSizeProblem(d, to, placed.size);
    if (why) throw new TreeOpError(why);
  }
  if (to.folderId !== undefined) return insertNode(d, placed, to, Number.MAX_SAFE_INTEGER);
  const [at] = placementsFor(d, to, [placed], cell);
  return insertNode(d, placed, to, at);
}

/**
 * A new tile added to a STORED dashboard outside any edit session ("Add to HOPS"): the same checks
 * (tileProblem, size) and placement as the tile dialog's Add. Returns the new dashboard and id, or
 * throws a TreeOpError saying why not. Pure apart from reading the document's ids.
 */
export function withNewTile(d: LayoutDashboard, tile: TileNode, to: ContainerRef): { dashboard: LayoutDashboard; id: string } {
  const why = tileProblem(tile);
  if (why) throw new TreeOpError(why);
  const id = freshId('tile');
  return { dashboard: insertNew(plain(d), { ...plain(tile), id }, to), id };
}

/**
 * Add a new tile or folder to `to`: on a tab at `cell` if free there, else the first free cell; in
 * a folder at the end of its order. The new id avoids every id in the document. Selects the new
 * item. Returns its id, or null if refused.
 */
export function addNode(node: LayoutNode, to: ContainerRef, cell?: Cell): string | null {
  const d = currentDraft();
  if (!d) {
    toast.error(NOT_EDITING);
    return null;
  }
  if (node.kind === 'tile') {
    const why = tileProblem(node);
    if (why) {
      toast.error(why);
      return null;
    }
  }
  let id: string;
  try {
    id = freshId(node.kind);
  } catch (e) {
    toast.error(e instanceof Error ? e.message : "Couldn't add that tile or folder. Try again.");
    return null;
  }
  const placed = { ...plain(node), id } as LayoutNode;
  if (placed.kind === 'folder') {
    placed.content = { ...placed.content, children: [] };
    // A new folder's box is its default box for the size and contents size picked in the dialog,
    // never below its minimum.
    if (to.folderId === undefined) placed.placement = { ...(placed.placement ?? { x: 0, y: 0 }), ...defaultFolderBox(placed) } as Placement;
  }
  const ok = apply(node.kind === 'tile' ? 'Add tile' : 'Add folder', (dd) => {
    // A new tile takes the span of its Size on a tab; too narrow a tab refuses, saying why.
    // In a folder it goes at the end of the order (no placement).
    return insertNew(dd, placed, to, cell);
  });
  if (!ok) return null;
  toggleNode(id, false);
  showItsPage(id);
  return id;
}

/**
 * An item just added or duplicated inside a folder: each folder on the way to it shows the page it landed
 * on (batch D: one that does not fit where it goes lands on the next page, and that page is shown).
 */
function showItsPage(id: string): void {
  const d = currentDraft();
  const at = d ? locate(d, id) : undefined;
  if (d && at && at.folderChain.length > 0) revealItemPage(d.id, at.folderChain, id);
}

// ---------------------------------------------------------------- edit

const LOCKED = ['id', 'kind', 'placement', 'content'];

/**
 * A dialog's fields as a patch: a field set to undefined is REMOVED from the node (e.g. "no
 * colour"), a field not given is left as it is. plain() alone would drop the undefined ones, so
 * the old value stayed.
 */
function toPatch(fields: Record<string, unknown>): { patch: Record<string, unknown>; cleared: string[] } {
  const patch: Record<string, unknown> = {};
  const cleared: string[] = [];
  for (const [k, v] of Object.entries(fields)) {
    if (LOCKED.includes(k)) continue;
    if (v === undefined) cleared.push(k);
    else patch[k] = plain(v);
  }
  return { patch, cleared };
}

/** Node `id` with the `cleared` fields removed. */
function withoutFields(d: LayoutDashboard, id: string, cleared: string[]): LayoutDashboard {
  if (cleared.length === 0) return d;
  return mapNode(d, id, (n) => {
    const c = { ...n } as Record<string, unknown>;
    for (const k of cleared) delete c[k];
    return c as unknown as LayoutNode;
  });
}

/**
 * Update a node's own fields from a dialog (id/kind/placement/content are never patched here).
 * `opts.size` (a tile's Size picked in the dialog) also sets its span, pushing grid
 * neighbours aside — in the SAME undo step. A refused size changes nothing and says why.
 */
export function editNode(id: string, edited: Partial<LayoutNode>, opts: { size?: TileSize } = {}): boolean {
  const d = currentDraft();
  const node = d ? findIn(d, id) : undefined;
  if (!d || !node) {
    toast.error('That tile or folder is no longer on this dashboard.');
    return false;
  }
  if (node.kind === 'folder') return editFolder(id, edited as Partial<FolderNode>);
  if (node.kind === 'tile') {
    const why = tileProblem({ ...node, ...(edited as Partial<TileNode>) });
    if (why) {
      toast.error(why);
      return false;
    }
  }
  return apply(node.kind === 'tile' ? 'Edit tile' : 'Edit folder', (dd) => withNodeEdit(dd, id, edited, opts));
}

/**
 * `d` with item `id`'s own fields patched from a dialog (and, for a tile, its picked Size), pure:
 * what editNode applies to the draft, and what a Settings report's Edit… saves straight to the
 * dashboard (reportActions). Throws TreeOpError with the reason when it can't be done.
 */
export function withNodeEdit(d: LayoutDashboard, id: string, edited: Partial<LayoutNode>, opts: { size?: TileSize } = {}): LayoutDashboard {
  const node = findIn(d, id);
  if (!node) throw new TreeOpError('That tile or folder is no longer on this dashboard.');
  const { patch, cleared } = toPatch(edited as Record<string, unknown>);
  const next = withoutFields(updateNode(d, id, patch as Partial<LayoutNode>), id, cleared);
  if (node.kind === 'tile' && opts.size === undefined && isWideNote(node)) return refitWideNote(next, id);
  if (node.kind !== 'tile' || opts.size === undefined) return next;
  const t = sizeTarget(next, id, opts.size);
  if (t.kind === 'invalid') throw new TreeOpError(t.reason);
  const sized = updateNode(next, id, { size: opts.size } as Partial<LayoutNode>);
  return t.at ? placeNode(sized, id, t.at, t.push) : fitFolderMinimum(sized, id);
}

/**
 * A wide note after its dialog was saved (Task 108): its height follows its text, so it is given the rows
 * its new text, icon or shape needs at its width (noteFit.noteFitRows at this screen's cell; neighbours pushed aside, as a resize does). Made a
 * link or SSH tile, it is its Size's square again. Unchanged otherwise. Throws TreeOpError when there is no room.
 */
function refitWideNote(d: LayoutDashboard, id: string): LayoutDashboard {
  const n = findIn(d, id);
  if (!n || n.kind !== 'tile' || !n.placement) return d;
  if (n.type !== 'note') {
    const t = sizeTarget(d, id, n.size);
    if (t.kind === 'invalid') throw new TreeOpError(t.reason);
    return t.at ? placeNode(d, id, t.at, t.push) : d;
  }
  const rows = noteFitRows(n, n.placement.w, lastCellPx());
  if (rows === n.placement.h) return d;
  const at = resizedPlacement(d, id, n.placement.w, rows);
  const ref = containerOfNode(d, id);
  if (!ref) return d;
  return placeNode(d, id, at, pushAside(resolveContainer(d, ref).container, new Set([id]), at));
}

/**
 * Save the folder dialog as ONE undo step: its look (and sizes) through updateNode, and "Starts"
 * through setFolderDisplay.
 */
export function editFolder(
  id: string, fields: Omit<Partial<FolderNode>, 'background'> & { background?: Background | null }
): boolean {
  // background: undefined = unchanged, null = removed (a picker choice staged in the dialog).
  // statusChecksEnabled: undefined = unchanged, false = Disabled, null or true = Enabled (the key is removed).
  const { background: rawBackground, statusChecksEnabled, display: rawDisplay, ...rest } = fields as {
    background?: Background | null; statusChecksEnabled?: boolean | null; display?: FolderNode['display']
  } & Record<string, unknown>;
  const background = plain(rawBackground);
  const display = plain(rawDisplay);
  const { patch, cleared } = toPatch(rest);
  return apply('Edit folder', (dd) => {
    assertFolderLook(patch);
    let next = withoutFields(updateNode(dd, id, patch as Partial<LayoutNode>), id, cleared);
    if (display !== undefined) next = setFolderDisplay(next, id, display);
    if (background !== undefined) next = folderWithBackground(next, id, background ?? undefined);
    if (statusChecksEnabled !== undefined) {
      next = mapNode(next, id, (f) => withStatusChecks(f, statusChecksEnabled) as LayoutNode);
    }
    // A larger contents size needs a larger smallest open box, and a shape change needs room
    // for its tab (a box below the tab-aware minimum): grown here, neighbours pushed, in this
    // same undo step — or the whole Save is refused with the reason (TreeOpError → toast).
    return LOOK_KEYS.some((k) => k in patch || cleared.includes(k)) ? fitFolderMinimum(next, id) : next;
  });
}

/**
 * The dialog fields that can change a folder's smallest open box: its item sizing and contents size,
 * its look, and its own size (it is one of the items of an own-size folder it sits in).
 */
const LOOK_KEYS = ['contentSize', 'itemSizing', 'size', 'shape', 'tabPosition'];

/**
 * Why folder `id` can't take look `shape` (and `tabPosition`), or null: an unknown name, or its open
 * box can't grow to the minimum on its tab. The trial run of the very op editFolder runs;
 * the dialog shows it.
 */
export function shapeProblem(d: LayoutDashboard, id: string, shape: unknown, tabPosition?: unknown): string | null {
  try {
    const patch = { shape, ...(tabPosition !== undefined ? { tabPosition } : {}) };
    assertFolderLook(patch);
    fitFolderMinimum(updateNode(d, id, patch as Partial<LayoutNode>), id);
    return null;
  } catch (e) {
    return e instanceof Error && e.message ? e.message : "That look isn't possible here.";
  }
}

/**
 * Why folder `id` can't take contents size `contentSize` (its open box can't grow to the new smallest
 * box on its tab), or null. The trial run of the very op editFolder runs; the dialog shows it.
 */
export function contentSizeProblem(d: LayoutDashboard, id: string, contentSize: unknown): string | null {
  try {
    fitFolderMinimum(updateNode(d, id, { contentSize: sizeOf(contentSize) } as Partial<LayoutNode>), id);
    return null;
  } catch (e) {
    return e instanceof Error && e.message ? e.message : "That contents size isn't possible here.";
  }
}

export function findIn(d: LayoutDashboard, id: string): LayoutNode | undefined {
  const loc = locate(d, id);
  if (!loc) return undefined;
  let list = tabOf(d, loc.tabId)?.root.children ?? [];
  for (const fid of loc.folderChain) list = (list.find((n) => n.id === fid) as FolderNode).content.children;
  return list[loc.index];
}

/** The container holding a node. */
export function containerOfNode(d: LayoutDashboard, id: string): ContainerRef | undefined {
  const loc = locate(d, id);
  if (!loc) return undefined;
  const folderId = loc.folderChain[loc.folderChain.length - 1];
  return folderId ? { tabId: loc.tabId, folderId } : { tabId: loc.tabId };
}

/**
 * After `ids` were MOVED to `to`: a folder among them open in place inside another closes
 * (closeMovedOpen: it never arrives somewhere already open) — unless it was only reordered within that
 * same folder, and each folder among them that came out
 * of a folder onto a tab is a minimised folder there (treeOps.placedOnTab), so this browser forgets its
 * open / page memory — an "open" remembered from before must not draw it open. `before` is the draft
 * the move was made from.
 */
export function forgetMovedOutFolders(before: LayoutDashboard, ids: string[], to: ContainerRef): void {
  // A folder reordered within the folder it is open in (the same tab and parent) is not arriving
  // anywhere new, so it stays open (batch F fix round 1: dragged by its name, it stays open).
  const sameParent = (id: string) => {
    const loc = locate(before, id);
    return !!loc && to.folderId !== undefined && loc.tabId === to.tabId && loc.folderChain[loc.folderChain.length - 1] === to.folderId;
  };
  const folders = ids.filter((id) => findIn(before, id)?.kind === 'folder' && !sameParent(id));
  if (folders.length > 0) closeMovedOpen(before.id, folders);
  if (to.folderId !== undefined) return;
  const out = ids.filter((id) => findIn(before, id)?.kind === 'folder' && (locate(before, id)?.folderChain.length ?? 0) > 0);
  if (out.length > 0) forgetFolderMemory(before.id, out);
}

// Deleting items (one or many, with its one confirm) is selectionActions.deleteSelection.

/**
 * "Extract and delete" on a folder: every item inside it moves to the folder's own container, then the
 * emptied folder is deleted — one undo step, no confirm (nothing is lost). All or nothing: when there
 * is no room the draft is untouched and a toast says why. The items fly out as one, then the folder goes.
 */
export function extractAndDelete(id: string): boolean {
  const d = currentDraft();
  const folder = d ? findIn(d, id) : undefined;
  if (!d || !folder || folder.kind !== 'folder') {
    toast.error('That folder no longer exists.');
    return false;
  }
  const itemIds = folder.content.children.map((n) => n.id);
  const parent = containerOfNode(d, id);
  const start = safely(() => startExtract(d.id, id, itemIds)); // measured before the change is drawn
  const ok = apply('Take everything out, then delete folder', (dd) => extractFolder(dd, id));
  if (!ok) {
    safely(() => abortExtract(start)); // refused: nothing changes, so nothing of the animation stays
    return false;
  }
  clearSelection();
  // The folder is gone: this browser forgets it being open (in place, or its page); its items that are
  // folders arrive wherever they landed closed, as in any move.
  safely(() => {
    closeMovedOpen(d.id, [id]);
    forgetFolderMemory(d.id, [id]);
    if (parent) forgetMovedOutFolders(d, itemIds, parent);
  });
  const n = itemIds.length;
  toast.success(`Moved ${countedIds(d, itemIds)} out of "${folder.name || 'Untitled'}" and deleted the folder`);
  safely(() => playExtract(start));
  return true;
}

export function duplicate(id: string): string | null {
  let newId: string | null = null;
  let grown: GrownCopy[] = [];
  const ok = apply('Duplicate', (dd) => {
    const r = duplicateNode(dd, id, documentIds());
    newId = r.newId;
    grown = r.grown;
    return r.dashboard;
  });
  if (!ok || !newId) return null;
  sayGrownCopies(grown);
  const copyId: string = newId;
  // "A cell splitting" (batch T): called before the copy is drawn. Its page is shown at once when
  // nothing plays, else after the original's pinch (a copy on another page) — never blocked.
  const d = currentDraft();
  const at = d ? locate(d, copyId) : undefined;
  const chain = at?.folderChain ?? [];
  const folderId = chain[chain.length - 1];
  // The page the copy's folder shows (a box on the tab: this browser's folder page; a folder open in
  // place: its own page), read before and after the reveal so the page turns only when it changed.
  const pageOf = d && folderId
    ? () => (chain.length === 1 ? get(folderNavFor(d.id)).page[folderId] : get(inPlacePagesFor(d.id))[folderId]) ?? 0
    : undefined;
  try {
    playDuplicate(d?.id, id, copyId, { reveal: () => showItsPage(copyId), folderId, pageOf });
  } catch (e) {
    sayAnimationFailure(e);
    showItsPage(copyId);
  }
  toggleNode(copyId, false);
  // Take you to the copy (Task 31): scrolled to only when not fully in view, focused, marked briefly.
  showSafely(() => {
    const now = currentDraft();
    if (now) showNewCopies(now, [copyId]);
  });
  return copyId;
}

/** Edit mode's open / minimise of a folder on the tab: its saved default (how it starts), one undo step. */
export function setDisplay(id: string, display: FolderNode['display']): boolean {
  return apply(display === 'collapsed' ? 'Minimise folder' : 'Open folder', (dd) => setFolderDisplay(dd, id, display));
}

/**
 * "Make this folder big enough": a folder stored below its smallest open box (imported, converted, or saved
 * before the minimum) grown to it, neighbours pushed aside by the push-aside rules — one undo step, the same
 * growth path as a contents-size change (fitFolderMinimum); no room: toasted with the reason.
 */
export function makeFolderBigEnough(id: string): boolean {
  return apply('Make folder big enough', (dd) => fitFolderMinimum(dd, id));
}

/** Bring forward / Send back (menu and Ctrl+] / Ctrl+[): one undo step, or a toast when already there. */
export function zOrder(id: string, dir: 'forward' | 'back'): boolean {
  const before = currentDraft();
  const ok = apply(dir === 'forward' ? 'Bring forward' : 'Send back', (dd) => setZ(dd, id, dir));
  if (ok && before && currentDraft() === before) {
    toast.info(dir === 'forward' ? 'It is already in front of everything here.' : 'It is already behind everything here.');
  }
  return ok;
}

/**
 * Ctrl+] / Ctrl+[ on the selection. Every tab is a grid (free layout is removed), where items
 * never overlap, so this changes nothing and says why — never a silent no-op.
 */
export function zOrderSelection(ids: string[], _dir: 'forward' | 'back'): boolean {
  const d = currentDraft();
  if (!d || ids.length === 0) return false;
  if (!containerOfNode(d, ids[0])) {
    toast.error('That tile or folder is no longer on this dashboard.');
    return false;
  }
  toast.info('Tiles and folders never overlap, so there is nothing to bring forward or send back.');
  return false;
}

/** Move or copy items to another container on THIS dashboard (a tab's end, below everything; a folder's end). */
export function moveOrCopyTo(ids: string[], to: ContainerRef, mode: 'move' | 'copy'): boolean {
  const d = currentDraft();
  if (!d || ids.length === 0) return false;
  // Each item leaving a folder pops out of where it was (measured now, before the change is drawn).
  // Each with its tab: when the source isn't drawn (it is on another tab), it starts from that tab's button.
  const leaving: { id: string; sourceId: string; tabId: string }[] = [];
  for (const id of ids) {
    const src = containerOfNode(d, id);
    if (src?.folderId !== undefined && (src.folderId !== to.folderId || src.tabId !== to.tabId)) leaving.push({ id, sourceId: src.folderId, tabId: src.tabId });
  }
  const starts: OutStart[] = leaving.length ? (safely(() => outStarts(d.id, leaving)) ?? []) : [];
  let newIds: string[] = [];
  let grown: GrownCopy[] = [];
  const ok = apply(mode === 'move' ? 'Move' : 'Copy', (dd) => {
    const nodes = nodesOf(dd, ids);
    // Moving within the same container: the moved items vacate their own cells first.
    const vacated = mode === 'move' ? deleteNodes(dd, ids) : dd;
    // Onto a tab: at its end, below everything already there (the same rule as between dashboards).
    const at = placementsFor(vacated, to, nodes, undefined, true);
    if (mode === 'move') return moveNodes(dd, ids, to, at);
    const r = copyNodes(dd, ids, to, at, documentIds());
    newIds = r.newIds;
    grown = r.grown;
    return r.dashboard;
  });
  if (ok && mode === 'copy' && newIds.length) {
    sayGrownCopies(grown);
    selectOnly(newIds);
    // Take you to the copies (Task 31); on another tab, a message with Show.
    const ids = newIds;
    showSafely(() => {
      const now = currentDraft();
      if (now) showNewCopies(now, ids);
    });
  }
  if (ok && mode === 'move') forgetMovedOutFolders(d, ids, to);
  if (ok && starts.length) {
    safely(() => playOutOfFolders(d.id, starts, {
      landed: (id) => (mode === 'copy' ? newIds[ids.indexOf(id)] : id),
      label: (id) => findIn(d, id)?.name ?? '',
      intoId: to.folderId
    }));
  }
  return ok;
}

/** Decoration after a change is made: a throw is said once, never undoing or hiding the change. */
function safely<T>(fn: () => T): T | null {
  try {
    return fn();
  } catch (e) {
    sayAnimationFailure(e);
    return null;
  }
}

// ---------------------------------------------------------------- tabs

export interface TabFields {
  name: string;
  icon?: string;
  iconUrl?: string;
  iconBgColor?: string;
  color?: string;
  opacity?: number;
  /** 0–1 opacity of its name, and of its icon (undefined: the key is removed; missing = 1). */
  textOpacity?: number;
  iconOpacity?: number;
  /** Auto (undefined: the key is removed; missing = Auto), Light or Dark. */
  textColor?: 'light' | 'dark';
  /** A background picked in the dialog: undefined = unchanged, null = removed. */
  background?: Background | null;
  /** Status-check gate: undefined = unchanged, false = Disabled, null or true = Enabled (key removed). */
  statusChecksEnabled?: boolean | null;
}

function tabPatch(f: TabFields): Partial<LayoutTab> {
  const patch: Partial<LayoutTab> = {
    name: f.name, icon: f.icon, iconUrl: f.iconUrl, iconBgColor: f.iconBgColor, color: f.color, opacity: f.opacity,
    textOpacity: f.textOpacity, iconOpacity: f.iconOpacity, textColor: f.textColor
  };
  return patch;
}

/** A tab or folder with its status-check gate: Disabled is stored as false; Enabled removes the key. */
function withStatusChecks<T extends object>(o: T, v: boolean | null): T {
  const next = { ...o } as Record<string, unknown>;
  if (v === false) next.statusChecksEnabled = false;
  else delete next.statusChecksEnabled;
  return next as T;
}

/** Name/look via updateTab, plus its background and status-check setting. */
function applyTabFields(d: LayoutDashboard, tabId: string, f: TabFields): LayoutDashboard {
  let named = updateTab(d, tabId, tabPatch(f));
  if (f.background !== undefined) {
    const bg = f.background === null ? undefined : plain(f.background);
    named = {
      ...named,
      tabs: named.tabs.map((t) => {
        if (t.id !== tabId) return t;
        const next = { ...t };
        if (bg === undefined) delete next.background;
        else next.background = bg;
        return next;
      })
    };
  }
  if (f.statusChecksEnabled !== undefined) {
    const v = f.statusChecksEnabled;
    named = { ...named, tabs: named.tabs.map((t) => (t.id === tabId ? withStatusChecks(t, v) : t)) };
  }
  return named;
}

export function addTabWith(f: TabFields): string | null {
  let tabId: string | null = null;
  const ok = apply('Add tab', (dd) => {
    const r = addTab(dd, f.name);
    tabId = r.tabId;
    return applyTabFields(r.dashboard, r.tabId, f);
  });
  return ok ? tabId : null;
}

export function editTab(tabId: string, f: TabFields): boolean {
  return apply('Edit tab', (dd) => applyTabFields(dd, tabId, f));
}

/**
 * A folder's background: one undoable draft edit. `undefined` removes the
 * key (no background of its own); the inherit form keeps its stored picture.
 * A missing id or a non-folder is refused (apply toasts the TreeOpError).
 */
export function setFolderBackground(folderId: string, background: Background | undefined): boolean {
  return apply('Folder background', (dd) => folderWithBackground(dd, folderId, background));
}

/** The draft with one folder's background set (undefined removes the key). Throws for a non-folder. */
function folderWithBackground(dd: LayoutDashboard, folderId: string, background: Background | undefined): LayoutDashboard {
  const n = findIn(dd, folderId);
  if (!n) throw new TreeOpError('That folder no longer exists.');
  if (n.kind !== 'folder') throw new TreeOpError('Only folders have a background here.');
  const bg = plain(background);
  return mapNode(dd, folderId, (f) => {
    const next = { ...f } as FolderNode;
    if (bg === undefined) delete next.background;
    else next.background = bg;
    return next;
  });
}

/** Where a background lives: the dashboard itself, one of its tabs, or a folder (any depth). */
export type BackgroundOwner = { kind: 'dashboard' } | { kind: 'tab' | 'folder'; id: string };

/** The background `owner` has in `d` now; `found` false: that tab or folder isn't on `d` any more. */
export function backgroundOf(d: LayoutDashboard, owner: BackgroundOwner): { found: boolean; background?: Background } {
  if (owner.kind === 'dashboard') return { found: true, background: d.background };
  if (owner.kind === 'tab') {
    const t = Array.isArray(d.tabs) ? d.tabs.find((x) => x.id === owner.id) : undefined;
    return t ? { found: true, background: t.background } : { found: false };
  }
  const n = Array.isArray(d.tabs) ? findIn(d, owner.id) : undefined;
  return n?.kind === 'folder' ? { found: true, background: n.background } : { found: false };
}

/**
 * `d` with `owner`'s background set (undefined removes the key: no picture of its own), saved from
 * outside edit mode (Settings › Backgrounds' Edit…). A tab or folder that isn't on `d` is refused
 * (TreeOpError), never added.
 */
export function withOwnerBackground(d: LayoutDashboard, owner: BackgroundOwner, background: Background | undefined): LayoutDashboard {
  const bg = plain(background);
  if (owner.kind === 'folder') return folderWithBackground(d, owner.id, bg);
  if (owner.kind === 'dashboard') {
    const next = { ...d };
    if (bg === undefined) delete next.background;
    else next.background = bg;
    return next;
  }
  if (!backgroundOf(d, owner).found) throw new TreeOpError('That tab no longer exists.');
  return {
    ...d,
    tabs: d.tabs.map((t) => {
      if (t.id !== owner.id) return t;
      const next = { ...t };
      if (bg === undefined) delete next.background;
      else next.background = bg;
      return next;
    })
  };
}

/** Replace one node anywhere in the draft (tabs and folders, any depth). */
function mapNode(d: LayoutDashboard, id: string, fn: (n: LayoutNode) => LayoutNode): LayoutDashboard {
  // A malformed container is passed through untouched (never emptied).
  const walk = (c: Container): Container => !Array.isArray(c?.children) ? c : ({
    ...c,
    children: c.children.map((n) => {
      if (n?.id === id) return fn(n);
      return n?.kind === 'folder' && n.content ? { ...n, content: walk(n.content) } : n;
    })
  });
  return { ...d, tabs: d.tabs.map((t) => ({ ...t, root: walk(t.root) })) };
}

// ---------------------------------------------------------------- dashboard-level (draft)

/**
 * The Edit dashboard dialog's fields (name, address, header, background, New item size and the dashboard's own settings) applied to
 * the draft as ONE undo step (withLook, shared with the direct save from Settings › Dashboards).
 * Nothing changed (whatever the key order): no undo step. `name`/`path` undefined: left as they are.
 */
export function setLook(
  header: HeaderConfig | undefined,
  background: Background | undefined,
  newItemSize?: ItemSize,
  details: { name?: string; path?: string; settings?: SettingsChanges; adminOnly?: boolean } = {}
): boolean {
  return apply('Edit dashboard', (dd) => withLook(dd, { header, background, newItemSize, ...details }));
}

// ---------------------------------------------------------------- cross-dashboard transfer

/** "Lab › Main" (› the folder's name when the items went into one): where a transfer put them. */
export function placeName(d: LayoutDashboard, tabId: string, folderId?: string): string {
  const tab = d.tabs.find((t) => t.id === tabId);
  const parts = [d.name || 'Untitled dashboard', tab?.name || 'Untitled tab'];
  if (folderId) parts.push(findIn(d, folderId)?.name || 'a folder');
  return parts.join(' \u203a ');
}

/**
 * THE one path for a cross-dashboard move/copy (the Move or copy dialog, from the bar, the menu and the item dialogs; the
 * paste of a cut from another dashboard): transfer endpoint, then refresh the layout and rebase
 * the clean session. Returns true when the server did it. Failures are always visible: a 409 for
 * the session's own dashboard raises the conflict banner; a 409 for the other dashboard toasts, and
 * the layout is reloaded so pickers show fresh data (nothing was changed); HOPS's other refusals are
 * toasted. A result that is unknown (no answer, a proxy's 502/503/504, a 500 without HOPS's error
 * body, or no answer within TRANSFER_TIMEOUT_MS) is said as unknown and the layout reloaded, never
 * "nothing was moved". While the request is out the session is busy ("Moving to ‘Lab › Main’…"):
 * every edit, undo, redo and save is refused with that reason, as during a move's Undo.
 * `success` is the toast after a refreshed rebase; `failure` prefixes HOPS's refusals.
 *
 * `undoable` (a move only): both dashboards are copied from the held layout before sending, and
 * after the rebase the move is recorded (recordCrossMove) and the success toast offers Undo, which
 * puts both back while that is safe (undoCrossMove says why when it isn't). `reselect`: the ids to
 * select after the rebase (items that landed on this dashboard).
 */
export async function transferAndRebase(
  req: TransferRequest,
  success: string,
  failure: string,
  opts: { undoable?: boolean; reselect?: string[] } = {}
): Promise<boolean> {
  const sessionId = get(session)?.dashboardId ?? '';
  if (refusedWhileBusy()) return false;
  const formProblem = layoutFormProblem(get(config));
  if (formProblem) {
    toast.error(formProblem); // never write this layout form into a document of another
    return false;
  }
  // The two dashboards as they are before the move, exactly as stored (what an Undo puts back).
  const held = get(layoutDoc);
  const targetHeld = findLayoutDashboard(req.targetId, held);
  const where = !targetHeld || !Array.isArray(targetHeld.tabs)
    ? 'the other dashboard'
    : req.tabIds?.length
      ? targetHeld.name || 'Untitled dashboard'
      : placeName(targetHeld, req.target.tabId, req.target.folderId);
  // While the request is out the editor is busy, exactly as during a move's Undo: every edit, undo,
  // redo and save is refused with this reason, so the session is still clean when the answer comes.
  const release = holdBusy(`${req.mode === 'copy' ? 'Copying' : 'Moving'} to "${where}"…`);
  if (!release) {
    refusedWhileBusy();
    return false;
  }
  try {
    return await transferWhileBusy(req, success, failure, opts, sessionId, held, release);
  } finally {
    release();
  }
}

/** The longest the editor stays busy waiting for a move or copy to another dashboard. */
export const TRANSFER_TIMEOUT_MS = 20_000;

/** transferAndRebase once the session is held busy (`release` frees it early, on a timeout). */
async function transferWhileBusy(
  req: TransferRequest,
  success: string,
  failure: string,
  opts: { undoable?: boolean; reselect?: string[] },
  sessionId: string,
  held: LayoutDoc | null,
  release: () => void
): Promise<boolean> {
  const verb = req.mode === 'copy' ? 'copied' : 'moved';
  // A clean session that follows its own dashboard after an unclear answer says why it was reloaded.
  const reloadNote = (): { revision: number; message: string } | null => {
    const s = get(session);
    if (!s) return null;
    if (s.dashboardId === req.targetId) return { revision: req.targetRevision + 1, message: reloadedAfter(req.mode) };
    if (s.dashboardId === req.sourceId && req.mode === 'move') return { revision: req.sourceRevision + 1, message: reloadedAfter(req.mode) };
    return null;
  };
  /** The result is unknown: say so plainly (no Undo is offered) and show what the server has. */
  const unknown = (why: string) => {
    toast.error(`${why} HOPS couldn't tell whether the tiles and folders were ${verb}, so the dashboards are being reloaded to show where they are now.`);
    reloadNoting(reloadNote());
  };
  // The two dashboards exactly as stored before the move (what an Undo puts back), copied now.
  const copyOf = (id: string, revision: number): LayoutDashboard | undefined => {
    const d = findLayoutDashboard(id, held);
    return d && d.partial !== true && Array.isArray(d.tabs) && d.revision === revision
      ? (JSON.parse(JSON.stringify(d)) as LayoutDashboard)
      : undefined;
  };
  const source = opts.undoable && req.mode === 'move' ? copyOf(req.sourceId, req.sourceRevision) : undefined;
  const before = { source, target: source ? copyOf(req.targetId, req.targetRevision) : undefined };
  let timer: ReturnType<typeof setTimeout> | undefined;
  const late = new Promise<'timeout'>((resolve) => {
    timer = setTimeout(() => resolve('timeout'), TRANSFER_TIMEOUT_MS);
  });
  // The session's lease token: its own lease never refuses the move (another browser's does).
  const leaseToken = editLeaseToken(sessionId);
  const sent = leaseToken ? transferNodes(req, leaseToken) : transferNodes(req);
  let resp: Awaited<ReturnType<typeof transferNodes>> | 'timeout';
  try {
    resp = await Promise.race([sent, late]);
  } catch (e) {
    clearTimeout(timer);
    return transferFailed(e, failure, req.mode, sessionId, unknown);
  }
  clearTimeout(timer);
  if (resp === 'timeout') {
    release();
    unknown(`${verb === 'copied' ? 'Copying' : 'Moving'} is taking too long, so the editor has stopped waiting.`);
    // A late answer is never applied (a newer layout may already be held): it is said, and reloaded.
    sent.then(
      () => {
        toast.info(`The tiles and folders were ${verb} after all; the dashboards have been reloaded.`);
        reloadNoting(reloadNote());
      },
      (e) => {
        logError(failure, e);
        if (e instanceof ConflictError || !outcomeUnknown(e)) toast.info(`The tiles and folders were not ${verb} after all.`);
      }
    );
    return false;
  }
  return transferDone(resp, req, success, opts, before);
}

/** The notice of a clean session that follows its dashboard reloaded after a move or copy with an unclear answer. */
const reloadedAfter = (mode: TransferRequest['mode']) =>
  `The dashboards were reloaded after the ${mode === 'copy' ? 'copy' : 'move'}: you are now editing this dashboard as it is stored now.`;

/** The server did it: refresh the layout, rebase the clean session, and say so (with Undo for a move). */
function transferDone(
  resp: Awaited<ReturnType<typeof transferNodes>>,
  req: TransferRequest,
  success: string,
  opts: { undoable?: boolean; reselect?: string[] },
  before: { source?: LayoutDashboard; target?: LayoutDashboard }
): boolean {
  applySavedLayout(resp);
  if (resp.warning) showSaveWarning(resp.warning);
  // A copy to another dashboard: its message offers Show, which opens it there (Task 31).
  const copies = req.mode === 'copy' && resp.newIds?.length ? resp.newIds : null;
  const sessionId = get(session)?.dashboardId;
  const target = copies && req.targetId !== sessionId ? findLayoutDashboard(req.targetId, get(layoutDoc)) : undefined;
  // A throw while making Show is said by showSafely in its own words (re-review M-b): the success text
  // then says nothing more, rather than a second, wrong "couldn't find".
  let threw = false;
  const show = copies && target && Array.isArray(target.tabs)
    ? showSafely(() => {
        try {
          return showElsewhereAction(target, copies, !!req.tabIds?.length);
        } catch (e) {
          threw = true;
          throw e;
        }
      }) ?? undefined
    : undefined;
  // Copies made elsewhere that can't be found there to show: said, never a silently missing Show.
  if (copies && req.targetId !== sessionId && !show && !threw) success = `${success} (HOPS couldn't find the copies there to show them.)`;
  if (!get(session)) {
    // Editing ended while the request was out: the layout just applied already shows it.
    toast.add({ type: 'success', message: success, ...(show ? { action: show, duration: 10000 } : {}) });
    return true;
  }
  if (!rebaseCleanSession(resp.layout)) {
    // No fresh layout came back (or edits arrived meanwhile): the layout is
    // marked stale and reloading; say so rather than show the old draft as current.
    toast.warning('Saved, but the editor could not refresh. Leave edit mode and reload to see it.');
    return true;
  }
  if (opts.reselect && opts.reselect.length > 0) selectOnly(opts.reselect);
  const { source: sourceBefore, target: targetBefore } = before;
  if (sourceBefore && targetBefore) {
    const sides = {
      source: { id: req.sourceId, revisionAfter: resp.sourceRevision, before: sourceBefore },
      target: { id: req.targetId, revisionAfter: resp.targetRevision, before: targetBefore }
    };
    const tabs = req.tabIds?.length ? sourceBefore.tabs.filter((t) => req.tabIds!.includes(t.id)) : null;
    const m: CrossMove = tabs
      ? {
        // Whole tabs (Task 18): "the tab "Media"" / "the 3 tabs", gone to the end of the other dashboard's tabs.
        label: tabs.length === 1 ? `the tab "${tabs[0].name || 'Untitled'}"` : `the ${tabs.length} tabs`,
        where: `"${targetBefore.name || 'Untitled dashboard'}"`,
        nodeIds: [],
        tabIds: tabs.map((t) => t.id),
        ...sides
      }
      : {
        label: theseItems(req.nodeIds.map((id) => findIn(sourceBefore, id)).filter((n): n is LayoutNode => !!n)),
        where: placeName(targetBefore, req.target.tabId, req.target.folderId),
        nodeIds: [...req.nodeIds],
        ...sides
      };
    recordCrossMove(m);
    toast.add({ type: 'success', message: success, duration: 10000, action: { label: 'Undo', onClick: () => void undoCrossMove(m) } });
  } else if (opts.undoable && req.mode === 'move') {
    // Asked for, but the copies to put back weren't held: never a silently missing Undo.
    toast.success(`${success} (This move can't be undone: this page had an older copy of the dashboard.)`);
  } else if (show) {
    toast.add({ type: 'success', message: success, duration: 10000, action: show });
  } else {
    toast.success(success);
  }
  // Copies that landed on this dashboard (a Paste of items copied on another one): selected, and
  // shown as any paste is (Task 31).
  if (copies && req.targetId === sessionId && !req.tabIds?.length) {
    selectOnly(copies);
    showSafely(() => {
      const now = currentDraft();
      if (now) showNewCopies(now, copies);
    });
  }
  return true;
}

/**
 * The transfer failed. HOPS's own refusals are certain (nothing was written): a 409 for the
 * session's own dashboard raises the conflict banner; a 409 for the other dashboard toasts and
 * reloads; any other refusal is toasted with `failure`. A failure whose result is unknown (no
 * answer, a proxy's 502/503/504, a 500 without HOPS's error body) is said as unknown, and reloaded.
 */
function transferFailed(e: unknown, failure: string, mode: TransferRequest['mode'], sessionId: string, unknown: (why: string) => void): false {
  logError(failure, e);
  if (e instanceof ConflictError) {
    if (e.dashboardId && e.dashboardId === sessionId) {
      sessionConflict.set({ dashboardId: sessionId, currentRevision: e.currentRevision });
      toast.error('Not saved — this dashboard was changed somewhere else.');
    } else {
      const other = e.dashboardId ? findLayoutDashboard(e.dashboardId, get(layoutDoc)) : undefined;
      const who = e.dashboardName || other?.name;
      toast.error(`${who ? `"${who}"` : 'The other dashboard'} was changed somewhere else, so nothing was ${mode === 'copy' ? 'copied' : 'moved'}. Try again.`);
      void loadConfig({ background: true });
    }
  } else if (e instanceof EditLeaseError && e.dashboardId && e.dashboardId !== sessionId) {
    // The OTHER dashboard is being edited in another browser (its edit lease): one message, saying
    // nothing was moved, with Take over editing (Task 16), the same for items and tabs.
    const said = new EditLeaseError(`${failure}: ${e.message}`, e.dashboardId, e.dashboardName, e.holderLabel, e.since, e.takenOver);
    if (!offerEditLeaseTakeOver(said)) toast.error(said.message);
  } else if (outcomeUnknown(e)) {
    const status = httpStatusOf(e);
    unknown(
      status === undefined
        ? 'No clear answer came back from HOPS.'
        : `An error (${status}) came from between this browser and HOPS, not from HOPS itself.`
    );
  } else {
    toast.error(e instanceof Error && e.message ? `${failure}: ${e.message}` : `${failure}.`);
  }
  return false;
}
