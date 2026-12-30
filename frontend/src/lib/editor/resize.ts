/**
 * Resizing : the one resolver and commit shared by the resize handles
 * (a pointer drag through the drag engine) and the keyboard (Shift+Arrow on the selection).
 *
 * - On a tab, open folders resize, and notes in width only (their height follows their text). A
 *   tile's span is set by its Size in the tile dialog (Small 2 x 2 up to Large 8 x 8); a minimised
 *   folder renders as a tile of its size, so it has no handles — it is opened first.
 * - Inside a folder, only a folder open in place resizes: its handles set the most of its tiles it
 *   shows (InnerResize). Tiles and notes there take the folder's contents size and order.
 * - The phone (stacked) layout has no resizing.
 * - A resize that would overlap pushes the neighbours aside; the push is part of the
 *   target and trial-run here, so what the preview shows is exactly what the commit stores.
 * - Handles snap to whole cells (free resize is gone with free layout). An open folder is never
 *   smaller than its bar, padding, one item and the page bar (treeOps.resizedPlacement clamps to
 *   geometry.folderMinCells); it pages its contents instead of growing to fit them.
 */
import { get } from 'svelte/store';
import type { MaxTiles, GridBox } from '#lib/types/layout.ts';
import { clampMaxTiles, maxTilesOf } from '#lib/layout/inPlace.ts';
import { boxOf, isRenderable, sizeSpan } from '#lib/layout/geometry.ts';
import { noteFitRows } from '#lib/layout/noteFit.ts';
import { lastCellPx } from '#lib/layout/canvasWidth.ts';
import { fitToContentsCells, folderMinReason } from '#lib/layout/folderFit.ts';
import { TreeOpError, locate, pushAside, refusalWords, resizeNode, resizedPlacement, resolveContainer, updateNode, type ContainerRef } from './treeOps';
import { revealItemPage } from '#lib/stores/folderView.ts';
import { containerOfNode, currentDraft, findIn } from './editorActions';
import { canvasStacked } from './editorUi';
import type { TreeDashboard, TreeItem, PlacedItem } from '#lib/types/layout.ts';
import { apply } from '#lib/stores/editSession.ts';
import { toast } from '#lib/stores/toast.ts';
import { NOT_EDITING } from '#lib/editor/editWords.ts';
import { countWords } from '#lib/utils/formatCount.ts';
import { named } from '#lib/utils/untitled.ts';

export type ResizeEdge = 'corner' | 'right' | 'bottom';

export interface ResizeTarget {
  kind: 'resize';
  id: string;
  to: ContainerRef;
  /** The node's placement after the resize (clamped exactly as the commit will). */
  at: GridBox;
  /** Neighbours pushed aside. */
  push: Map<string, GridBox>;
  /** Set when the asked-for size was clamped (the folder's minimum, the tab's width): shown, never silent. */
  limit?: string;
  /**
   * A folder open inside a folder: the maximum its handles set, in its own tiles (`at` is then
   * the outline it draws at, in cells from its own top-left), and the live "cols × rows" readout.
   */
  tiles?: MaxTiles;
  readout?: string;
  /** The maximum it is drawn at (tiles clamped to its room). */
  shown?: MaxTiles;
}

/**
 * The handles of a folder open inside a folder, from its drawing: its tile
 * (`unitCells` of the parent's cells, `cellPx` each), the maximum it may be set to (`min` .. `max`, in its
 * tiles: maxTilesLimits — its minimum, its parent's page), the maximum stored and the one drawn (`start`),
 * and the outline a maximum draws at (inPlace.maxOutline).
 */
export interface InnerResize {
  unitCells: number;
  cellPx: number;
  min: MaxTiles;
  max: MaxTiles;
  stored: MaxTiles;
  start: MaxTiles;
  outline: (t: MaxTiles) => { w: number; h: number };
  /**
   * Whether it sits at the start of its parent's row (x = 0) / top of its page (y = 0): its room is counted
   * from its place (T1), so the reason it can't grow is its parent there, else what is left from its place.
   */
  atStart?: { cols: boolean; rows: boolean };
}

/**
 * Why an inner folder's handles stop growing it (owner try T1, review fix 1): said in the readout while
 * dragged and by Shift+Arrow, in true words about where it sits. Null for an axis that isn't stopped.
 */
export function innerLimitReason(inner: InnerResize, axis: 'cols' | 'rows'): string {
  const atStart = inner.atStart?.[axis] ?? true;
  if (axis === 'cols') {
    return atStart
      ? "as wide as the folder it's in allows"
      : 'as wide as there is room for from here; move it to the start of a row to make it wider';
  }
  return atStart ? "as tall as the folder it's in allows" : 'as tall as there is room for below it';
}
export type ResizeResult = ResizeTarget | { kind: 'invalid'; reason: string };

/**
 * The window width it takes to resize, at every text size: the tab's grid (PHONE_BREAKPOINT_PX, 768), the space at the
 * dashboard's sides (2rem each, up to 80 px in all) and the page's scrollbar. Less is enough at a smaller text size.
 */
const RESIZE_WINDOW_PX = 870;
const WIDEN_WINDOW = `make this window at least ${RESIZE_WINDOW_PX} px wide`;
/** The toolbar's hint in a window too narrow for the tab's grid, and the reason a resize is refused there. */
export const NARROW_HINT = `To resize folders and notes, ${WIDEN_WINDOW}`;
export const COLLAPSED_HINT =
  'This folder is minimised, so it has no resize handles — click it (or choose "Open" in its menu) to open it in place and resize it.';
export const GRID_TILE_HINT = 'A tile takes the space of its Size — change its Size in the tile dialog instead.';
/** A note's height follows its text (Task 108): Shift+Up or Shift+Down says so. */
export const NOTE_HEIGHT_HINT =
  "A note's height follows its text: drag its right edge (or press Shift+Left or Shift+Right) to change its width, or change its text.";
export const IN_FOLDER_HINT = "Tiles inside a folder take the folder's contents size — set it in the folder's dialog.";
export const INNER_FOLDER_HINT =
  "A folder inside a folder has no fixed size: open it, then drag the handles on its dashed outline (or press Shift+Arrow keys) to set the most of its tiles it shows.";

/** Why `id` can't be resized here, or null when it can. */
export function resizeBlocked(d: TreeDashboard, id: string, stacked: boolean): string | null {
  const n = findIn(d, id);
  if (!n) return 'That tile or folder is no longer on this dashboard.';
  if (!isRenderable(n)) return "That tile or folder can't be drawn, so it can't be resized.";
  if (stacked) return `${NARROW_HINT}.`;
  const ref = containerOfNode(d, id);
  if (!ref) return 'That tile or folder is no longer on this dashboard.';
  if (ref.folderId !== undefined) return n.kind === 'folder' ? INNER_FOLDER_HINT : IN_FOLDER_HINT;
  if (n.kind !== 'folder') return n.kind === 'note' ? null : GRID_TILE_HINT;
  if (!n.folder.open) return COLLAPSED_HINT;
  return null;
}

/**
 * THE resize resolver: `id` at w x h (cells / design units), with the push, trial-run. Pure. A note (Task 108)
 * takes only the width: its height is the rows its text needs at that width (noteFit.noteFitRows, at
 * `cellPx`, the tab's cell on this screen), or its Size's square at its Size's width.
 */
export function resizeTarget(d: TreeDashboard, id: string, w: number, h: number, cellPx: number = lastCellPx()): ResizeResult {
  try {
    const to = containerOfNode(d, id);
    if (!to) return { kind: 'invalid', reason: 'That tile or folder is no longer on this dashboard.' };
    const r = resolveContainer(d, to);
    const n0 = findIn(d, id);
    const note = n0?.kind === 'note' ? n0 : null;
    const at = note ? noteAt(d, id, w, cellPx) : resizedPlacement(d, id, w, h);
    const push = pushAside(r.items, new Set([id]), at);
    resizeNode(d, id, at.w, at.h, push); // the very op the commit runs: a shown target never throws
    const node = findIn(d, id);
    const limit = note ? noteLimit(at, w, sizeSpan(note.size)) : limitNote(at, w, h, node?.kind === 'folder' ? folderMinReason(node) : undefined);
    return limit ? { kind: 'resize', id, to, at, push, limit } : { kind: 'resize', id, to, at, push };
  } catch (e) {
    return { kind: 'invalid', reason: refusalWords(e, "That size isn't possible here.") };
  }
}

/** A note's placement for a width of `w` cells: the width clamped, the height its text's rows (or its square). */
function noteAt(d: TreeDashboard, id: string, w: number, cellPx: number): GridBox {
  const n = findIn(d, id)!;
  const first = resizedPlacement(d, id, w, 1);
  const span = sizeSpan(n.size);
  if (first.w <= span) return first;
  return resizedPlacement(d, id, first.w, noteFitRows(n as Parameters<typeof noteFitRows>[0], first.w, cellPx));
}

/** Why a note's width differs from the asked-for `w` (plain words), or undefined. */
function noteLimit(at: GridBox, w: number, span: number): string | undefined {
  if (at.w > w) return at.w <= span ? "It can't be any narrower: a note is at least as wide as its Size. Pick a smaller Size in its dialog to make it smaller." : undefined;
  if (at.w < w) return "It can't be any wider here: it reaches the edge of the tab.";
  return undefined;
}

/**
 * THE resolver for a folder open inside a folder's handles: its maximum moved by `dCols` x
 * `dRows` of its tiles from the one drawn, snapped to whole tiles and kept between its minimum and its
 * room (`inner`): the handles just stop there, never a "too small" or "no room" message. An axis not
 * moved keeps its stored value (so a press that doesn't move changes nothing). Pure.
 */
export function innerResizeTarget(d: TreeDashboard, id: string, inner: InnerResize, dCols: number, dRows: number): ResizeResult {
  const n = findIn(d, id);
  const to = containerOfNode(d, id);
  if (!n || !to) return { kind: 'invalid', reason: 'That tile or folder is no longer on this dashboard.' };
  if (n.kind !== 'folder' || to.folderId === undefined) return { kind: 'invalid', reason: 'Only a folder inside a folder has these handles.' };
  const moved = clampMaxTiles({ cols: inner.start.cols + dCols, rows: inner.start.rows + dRows }, inner);
  // An axis is written only when the handle really changed it: one kept at its stored value (bigger than the
  // folder around it allows) is not cut down by a drag that comes back to where it started.
  const tiles = {
    cols: dCols === 0 || moved.cols === inner.start.cols ? inner.stored.cols : moved.cols,
    rows: dRows === 0 || moved.rows === inner.start.rows ? inner.stored.rows : moved.rows
  };
  const drawn = clampMaxTiles(tiles, inner);
  const o = inner.outline(drawn);
  // The readout says what is drawn, and why it stops, never silently (T1 review fix 1): asked past its room
  // by this drag, or a stored maximum its room cuts down (fix round 1, M3); at its fewest, that too.
  const want = { cols: inner.start.cols + dCols, rows: inner.start.rows + dRows };
  const over = (a: 'cols' | 'rows') => ((a === 'cols' ? dCols : dRows) > 0 && want[a] > inner.max[a]) || tiles[a] > drawn[a];
  const why: string[] = [];
  if (over('cols')) why.push(innerLimitReason(inner, 'cols'));
  if (over('rows')) why.push(innerLimitReason(inner, 'rows'));
  if ((dCols < 0 && want.cols < inner.min.cols) || (dRows < 0 && want.rows < inner.min.rows)) why.push('the fewest its tiles and folders allow');
  return {
    kind: 'resize', id, to, at: { x: 0, y: 0, w: o.w, h: o.h }, push: new Map(), tiles, shown: drawn,
    readout: `${drawn.cols} × ${drawn.rows}${why.length ? ` (${why.join('; ')})` : ''}`
  };
}

/**
 * The handles' limits of each folder inside a folder drawn in edit mode at its maximum (Folder.svelte sets
 * them while it is drawn), so the keyboard steps it within the same limits as its handles (fix round 1, M4).
 */
const innerLimits = new Map<string, InnerResize>();
export function setInnerLimits(id: string, l: InnerResize | null, was?: InnerResize): void {
  if (l) innerLimits.set(id, l);
  else if (!was || innerLimits.get(id) === was) innerLimits.delete(id);
}

/**
 * Why the size `at` differs from the asked-for w x h, or undefined when it doesn't. `why` (folderMinReason):
 * what the folder's smallest box makes room for, so the note names the real reason (a folder inside it
 * that must be able to open there, or one of its items).
 */
function limitNote(at: GridBox, w: number, h: number, why?: { w: string; h: string }): string | undefined {
  // Plain words only: never the grid's half-steps or cells (a guard test bans them in visible text).
  const notes: string[] = [];
  if (at.h > h) notes.push(`It can't be any shorter: it needs ${why?.h ?? 'room for its title, one tile and the page bar'}.`);
  if (at.w > w) notes.push(`It can't be any narrower: it needs ${why?.w ?? 'room for one tile'}.`);
  if (at.w < w) notes.push("It can't be any wider here: it reaches the edge of the tab.");
  return notes.length ? notes.join(' ') : undefined;
}

/** True when the target changes nothing (same size, nothing pushed). */
export function resizeUnchanged(d: TreeDashboard, t: ResizeTarget): boolean {
  const n = findIn(d, t.id);
  if (t.tiles) {
    if (!n || n.kind !== 'folder') return false;
    const m = maxTilesOf(n);
    return m.cols === t.tiles.cols && m.rows === t.tiles.rows;
  }
  if (!n?.placement || t.push.size > 0) return false;
  // Its box as drawn (a tile's placement is its corner, its span from its Size; a folder's and a wide note's
  // their own box), against the target's box.
  const b = boxOf(n as PlacedItem);
  return b.w === t.at.w && b.h === t.at.h;
}

/**
 * Store exactly `t` as one undo step ('Resize …'). Returns the label when it changed the draft,
 * '' when there was nothing to change, and null when it was refused (apply has said why).
 */
export function commitResize(t: ResizeTarget): string | null {
  const d = currentDraft();
  if (!d) {
    toast.error(NOT_EDITING);
    return null;
  }
  if (!findIn(d, t.id)) {
    toast.error('That tile or folder is no longer on this dashboard, so nothing changed.');
    return null;
  }
  if (resizeUnchanged(d, t)) return '';
  const label = `Resize "${named(findIn(d, t.id)?.name)}"`;
  const tiles = t.tiles;
  if (tiles) {
    if (!apply(label, (dd) => updateNode(dd, t.id, { folder: { maxTiles: { cols: tiles.cols, rows: tiles.rows } } } as Partial<TreeItem>))) return null;
    // Fewer items than its new maximum holds: it is still drawn at what they take (R2), so say what changed
    // (T1 review fix 2: never a resize that looks like nothing happened).
    const f = findIn(currentDraft() ?? d, t.id);
    const items = f && f.kind === 'folder' && Array.isArray(f.folder?.items) ? f.folder.items.length : 0;
    const sh = t.shown ?? tiles;
    if (items < sh.cols * sh.rows) {
      toast.info(`"${named(f?.name)}" now shows at most ${sh.cols} × ${sh.rows} tiles; it grows to that as you add tiles.`);
    }
    // Bigger, it may no longer fit after the items before it and start its parent's next page (R1): each
    // folder on the way to it shows the page it is on, so it never vanishes from under the handle.
    const nd = currentDraft();
    const at = nd ? locate(nd, t.id) : undefined;
    if (nd && at && at.folderChain.length > 0) revealItemPage(nd.id, at.folderChain, t.id);
    return label;
  }
  return apply(label, (dd) => resizeNode(dd, t.id, t.at.w, t.at.h, t.push)) ? label : null;
}

/**
 * Keyboard resize (Shift+Arrow): grow or shrink `id` by one cell.
 * Never a silent no-op: a refusal or a size that can't change is told in a toast.
 */
export function resizeBy(id: string, dw: number, dh: number): boolean {
  const d = currentDraft();
  if (!d) return false;
  const blocked = resizeBlocked(d, id, get(canvasStacked));
  const lim = innerLimits.get(id);
  if (blocked === INNER_FOLDER_HINT && lim) {
    // A folder inside a folder, open and drawn at its maximum: one tile a key, the handles' limits, one undo step.
    const t = innerResizeTarget(d, id, lim, Math.sign(dw), Math.sign(dh));
    if (t.kind === 'invalid') {
      toast.error(t.reason);
      return false;
    }
    if (resizeUnchanged(d, t)) {
      const nm = named(findIn(d, id)?.name);
      toast.info(
        dw < 0 || dh < 0
          ? `"${nm}" can't show fewer tiles: one of its tiles or folders needs this much.`
          : `"${nm}" is already ${innerLimitReason(lim, dw > 0 ? 'cols' : 'rows')}.`
      );
      return false;
    }
    return commitResize(t) !== null;
  }
  if (blocked) {
    toast.info(blocked);
    return false;
  }
  const n = findIn(d, id)!;
  const cur = boxOf(n as PlacedItem); // resizeBlocked refused anything without a placement
  if (n.kind === 'note') {
    // A note (Task 108): Shift+Left / Shift+Right change its width; its height follows its text.
    if (dw === 0) {
      toast.info(NOTE_HEIGHT_HINT);
      return false;
    }
    const t = resizeTarget(d, id, Math.max(1, cur.w + dw), cur.h);
    if (t.kind === 'invalid') {
      toast.error(t.reason);
      return false;
    }
    if (resizeUnchanged(d, t)) {
      toast.info(`"${named(n.name)}" ${t.limit ? t.limit.replace(/^It /, '') : "can't change here."}`);
      return false;
    }
    return commitResize(t) !== null;
  }
  const t = resizeTarget(d, id, Math.max(1, cur.w + dw), Math.max(1, cur.h + dh));
  if (t.kind === 'invalid') {
    toast.error(t.reason);
    return false;
  }
  if (resizeUnchanged(d, t)) {
    const name = named(n.name);
    const why = n.kind === 'folder' ? folderMinReason(n) : null;
    toast.info(
      dw < 0 || dh < 0
        ? why
          ? `"${name}" can't get any ${dw < 0 ? 'narrower' : 'shorter'}: it needs ${dw < 0 ? why.w : why.h}.`
          : `"${name}" can't get any smaller: it needs room for its title, one tile and the page bar.`
        : `"${name}" ${t.limit ? t.limit.replace(/^It /, '') : "can't change here."}`
    );
    return false;
  }
  return commitResize(t) !== null;
}

// ---------------------------------------------------------------- Fit to contents (Task 34)

export const FIT_COLLAPSED = 'Open the folder to fit it to its contents (click it, or choose Open in its menu).';
export const FIT_ALREADY = 'Already fits its contents.';
export const FIT_INNER = "A folder inside a folder already takes the size of its contents when it is open.";
export const FIT_PHONE = `To fit a folder to its contents, ${WIDEN_WINDOW}.`;

/**
 * Why Fit to contents can't change folder `id` (null: it can), and the size it would set. Only an open
 * folder on a tab has a size of its own; a minimised one is refused, not fitted unseen (its open size
 * would change with nothing to show for it).
 */
export function fitState(d: TreeDashboard, id: string, stacked = false): { off: string | null; w?: number; h?: number } {
  const n = findIn(d, id);
  if (!n || n.kind !== 'folder') return { off: 'Only a folder can be fitted to its contents.' };
  if (stacked) return { off: FIT_PHONE };
  const ref = containerOfNode(d, id);
  if (!ref) return { off: 'That folder no longer exists.' };
  if (ref.folderId !== undefined) return { off: FIT_INNER };
  if (!n.folder.open) return { off: FIT_COLLAPSED };
  if (!n.placement) return { off: "That folder has no place on the tab, so it can't be fitted." };
  const want = fitToContentsCells(n, n.placement.w, n.placement.h);
  const t = resizeTarget(d, id, want.w, want.h);
  if (t.kind === 'invalid') return { off: t.reason };
  if (resizeUnchanged(d, t)) return { off: FIT_ALREADY };
  return { off: null, w: want.w, h: want.h };
}

/** The ticked folders Fit to contents acts on (pure): every folder among `ids`, in reading order. */
function fitFolders(d: TreeDashboard, ids: string[]): string[] {
  return ids.filter((id) => findIn(d, id)?.kind === 'folder');
}

/**
 * Fit to contents for the menu, the bar and the folder dialog: off (with why) when no ticked folder can
 * change — one folder's own reason, or, for several, the first one's.
 */
export function fitReason(d: TreeDashboard | null | undefined, ids: string[], stacked = false): string | null {
  if (!d) return NOT_EDITING;
  const folders = fitFolders(d, ids);
  if (folders.length === 0) return 'Only a folder can be fitted to its contents.';
  const states = folders.map((id) => fitState(d, id, stacked));
  if (states.some((s) => s.off === null)) return null;
  if (folders.length === 1 || states.every((s) => s.off === states[0].off)) return states[0].off;
  // Different reasons: each folder's own (fix round 1, M-4), as the skipped toast names them.
  return `None of these folders can change: ${folders.map((id, i) => folderWhy(d, id, states[i].off)).join('; ')}.`;
}

/** One folder of several that can't be fitted, and why: "Media": Already fits its contents. */
const folderWhy = (d: TreeDashboard, id: string, off: string | null) =>
  `"${named(findIn(d, id)?.name)}": ${(off ?? '').replace(/\.$/, '')}`;

/**
 * Fit each ticked open folder on a tab to its contents (Task 34): ONE undo step, a manual resize's rule
 * (resizeTarget: neighbours pushed aside). The ones that can't change are skipped and said, never silent.
 * Returns true when it changed the draft.
 */
export function fitToContents(ids: string[]): boolean {
  const d = currentDraft();
  if (!d) {
    toast.error(NOT_EDITING);
    return false;
  }
  const stacked = get(canvasStacked);
  const off = fitReason(d, ids, stacked);
  if (off) {
    toast.info(off);
    return false;
  }
  const folders = fitFolders(d, ids);
  const fitted: string[] = [];
  const skipped: string[] = [];
  const name = (id: string) => `"${named(findIn(d, id)?.name)}"`;
  const label = folders.length === 1 ? `Fit ${name(folders[0])} to its contents` : `Fit ${countWords(folders.length, 'folder')} to their contents`;
  const ok = apply(label, (dd) => {
    let cur = dd;
    for (const id of folders) {
      // Worked out on the draft as it is now: an earlier folder's push may have moved this one.
      const st = fitState(cur, id, stacked);
      if (st.off !== null || st.w === undefined || st.h === undefined) {
        skipped.push(folderWhy(d, id, st.off));
        continue;
      }
      const t = resizeTarget(cur, id, st.w, st.h);
      if (t.kind === 'invalid') throw new TreeOpError(`${name(id)}: ${t.reason}`);
      cur = resizeNode(cur, id, t.at.w, t.at.h, t.push);
      fitted.push(id);
    }
    return cur;
  });
  if (ok && skipped.length > 0) {
    toast.info(`Fitted ${countWords(fitted.length, 'folder')}; left as they were: ${skipped.join('; ')}.`);
  }
  return ok && fitted.length > 0;
}
