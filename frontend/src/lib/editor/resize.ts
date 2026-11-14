/**
 * Resizing : the one resolver and commit shared by the resize handles
 * (a pointer drag through the drag engine) and the keyboard (Shift+Arrow on the selection).
 *
 * - Only open folders on a tab resize. A tile's span is set by its Size in the tile dialog
 *   (Small 2 x 2 up to Large 8 x 8); a minimised folder renders as a tile of its size,
 *   so it has no handles — it is opened first; items inside a folder take its contents
 *   size and order.
 * - The phone (stacked) layout has no resizing.
 * - A resize that would overlap pushes the neighbours aside; the push is part of the
 *   target and trial-run here, so what the preview shows is exactly what the commit stores.
 * - Handles snap to whole cells (free resize is gone with free layout). An open folder is never
 *   smaller than its bar, padding, one item and the page bar (treeOps.resizedPlacement clamps to
 *   geometry.minOpenFolderCells); it pages its contents instead of growing to fit them.
 */
import { get } from 'svelte/store';
import type { MaxTiles, Placement } from '$lib/types/layout';
import { clampMaxTiles, maxTilesOf } from '$lib/layout/inPlace';
import { isRenderable } from '$lib/layout/geometry';
import { locate, pushAside, resizeNode, resizedPlacement, resolveContainer, updateNode, type ContainerRef } from './treeOps';
import { revealItemPage } from '$lib/stores/folderView';
import { containerOfNode, currentDraft, findIn } from './editorActions';
import { canvasStacked } from './editorUi';
import type { LayoutDashboard } from '$lib/types/layout';
import { apply } from '$lib/stores/editSession';
import { toast } from '$lib/stores/toast';

export type ResizeEdge = 'corner' | 'right' | 'bottom';

export interface ResizeTarget {
  kind: 'resize';
  id: string;
  to: ContainerRef;
  /** The node's placement after the resize (clamped exactly as the commit will). */
  at: Placement;
  /** Neighbours pushed aside. */
  push: Map<string, Placement>;
  /** Set when the asked-for size was clamped (the folder's minimum, the tab's width): shown, never silent. */
  limit?: string;
  /**
   * A folder open inside a folder (batch D3): the maximum its handles set, in its own tiles (`at` is then
   * the outline it draws at, in cells from its own top-left), and the live "cols × rows" readout.
   */
  tiles?: MaxTiles;
  readout?: string;
  /** The maximum it is drawn at (tiles clamped to its room). */
  shown?: MaxTiles;
}

/**
 * The handles of a folder open inside a folder (batch D3, R1/R4/R5), from its drawing: its tile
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

/** The phone hint (toolbar) and the reason a resize is refused there. */
export const NARROW_HINT = 'Resizing needs a wider screen';
export const COLLAPSED_HINT =
  'This folder is minimised, so it has no resize handles — click it (or choose "Open" in its menu) to open it in place and resize it.';
export const GRID_TILE_HINT = 'A tile takes the space of its Size — change its Size in the tile dialog instead.';
export const IN_FOLDER_HINT = "Items inside a folder take the folder's contents size — set it in the folder's dialog.";
export const INNER_FOLDER_HINT =
  "A folder inside a folder has no fixed size: open it, then drag the handles on its dashed outline (or press Shift+Arrow keys) to set the most of its tiles it shows.";

/** Why `id` can't be resized here, or null when it can. */
export function resizeBlocked(d: LayoutDashboard, id: string, stacked: boolean): string | null {
  const n = findIn(d, id);
  if (!n) return 'That item no longer exists.';
  if (!isRenderable(n)) return "That item can't be drawn, so it can't be resized.";
  if (stacked) return `${NARROW_HINT}.`;
  const ref = containerOfNode(d, id);
  if (!ref) return 'That item no longer exists.';
  if (ref.folderId !== undefined) return n.kind === 'folder' ? INNER_FOLDER_HINT : IN_FOLDER_HINT;
  if (n.kind === 'tile') return GRID_TILE_HINT;
  if (n.display === 'collapsed') return COLLAPSED_HINT;
  return null;
}

/** THE resize resolver: `id` at w x h (cells / design units), with the push, trial-run. Pure. */
export function resizeTarget(d: LayoutDashboard, id: string, w: number, h: number): ResizeResult {
  try {
    const to = containerOfNode(d, id);
    if (!to) return { kind: 'invalid', reason: 'That item no longer exists.' };
    const r = resolveContainer(d, to);
    const at = resizedPlacement(d, id, w, h);
    const push = pushAside(r.container, new Set([id]), at);
    resizeNode(d, id, at.w, at.h, push); // the very op the commit runs: a shown target never throws
    const limit = limitNote(at, w, h);
    return limit ? { kind: 'resize', id, to, at, push, limit } : { kind: 'resize', id, to, at, push };
  } catch (e) {
    return { kind: 'invalid', reason: e instanceof Error && e.message ? e.message : "That size isn't possible here." };
  }
}

/**
 * THE resolver for a folder open inside a folder's handles (batch D3): its maximum moved by `dCols` x
 * `dRows` of its tiles from the one drawn, snapped to whole tiles and kept between its minimum and its
 * room (`inner`): the handles just stop there, never a "too small" or "no room" message. An axis not
 * moved keeps its stored value (so a press that doesn't move changes nothing). Pure.
 */
export function innerResizeTarget(d: LayoutDashboard, id: string, inner: InnerResize, dCols: number, dRows: number): ResizeResult {
  const n = findIn(d, id);
  const to = containerOfNode(d, id);
  if (!n || !to) return { kind: 'invalid', reason: 'That item no longer exists.' };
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
  if ((dCols < 0 && want.cols < inner.min.cols) || (dRows < 0 && want.rows < inner.min.rows)) why.push('the fewest its items allow');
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

/** Why the size `at` differs from the asked-for w x h, or undefined when it doesn't. */
function limitNote(at: Placement, w: number, h: number): string | undefined {
  const notes: string[] = [];
  if (at.h > h) notes.push("can't be any shorter: it needs room for its title, one item and the page bar");
  if (at.w > w) notes.push("can't be any narrower: it needs room for one item");
  if (at.w < w) notes.push("can't be any wider here: it reaches the edge of the tab");
  if (!notes.length) return undefined;
  const text = notes.join('; and ');
  return text[0].toUpperCase() + text.slice(1);
}

/** True when the target changes nothing (same size, nothing pushed). */
export function resizeUnchanged(d: LayoutDashboard, t: ResizeTarget): boolean {
  const n = findIn(d, t.id);
  if (t.tiles) {
    if (!n || n.kind !== 'folder') return false;
    const m = maxTilesOf(n);
    return m.cols === t.tiles.cols && m.rows === t.tiles.rows;
  }
  return !!n && t.push.size === 0 && n.placement?.w === t.at.w && n.placement?.h === t.at.h;
}

/**
 * Store exactly `t` as one undo step ('Resize …'). Returns the label when it changed the draft,
 * '' when there was nothing to change, and null when it was refused (apply has said why).
 */
export function commitResize(t: ResizeTarget): string | null {
  const d = currentDraft();
  if (!d) {
    toast.error('Not editing: click Edit first.');
    return null;
  }
  if (!findIn(d, t.id)) {
    toast.error('That item no longer exists, so nothing changed.');
    return null;
  }
  if (resizeUnchanged(d, t)) return '';
  const label = `Resize "${findIn(d, t.id)?.name || 'Untitled'}"`;
  const tiles = t.tiles;
  if (tiles) {
    if (!apply(label, (dd) => updateNode(dd, t.id, { maxTiles: { cols: tiles.cols, rows: tiles.rows } }))) return null;
    // Fewer items than its new maximum holds: it is still drawn at what they take (R2), so say what changed
    // (T1 review fix 2: never a resize that looks like nothing happened).
    const f = findIn(currentDraft() ?? d, t.id);
    const items = f && f.kind === 'folder' && Array.isArray(f.content?.children) ? f.content.children.length : 0;
    const sh = t.shown ?? tiles;
    if (items < sh.cols * sh.rows) {
      toast.info(`"${f?.name || 'Untitled'}" now shows at most ${sh.cols} × ${sh.rows} tiles; it grows to that as you add tiles.`);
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
      const nm = findIn(d, id)?.name || 'Untitled';
      toast.info(
        dw < 0 || dh < 0
          ? `"${nm}" can't show fewer tiles: one of its items needs this much.`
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
  const cur = n.placement!; // resizeBlocked refused anything without a placement
  const t = resizeTarget(d, id, Math.max(1, cur.w + dw), Math.max(1, cur.h + dh));
  if (t.kind === 'invalid') {
    toast.error(t.reason);
    return false;
  }
  if (resizeUnchanged(d, t)) {
    const name = n.name || 'Untitled';
    toast.info(
      dw < 0 || dh < 0
        ? `"${name}" can't get any smaller: it needs room for its title, one item and the page bar.`
        : `"${name}" can't get any bigger here.`
    );
    return false;
  }
  return commitResize(t) !== null;
}
