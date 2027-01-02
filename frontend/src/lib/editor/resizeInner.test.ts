import { describe, it, expect, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { commitResize, innerResizeTarget, resizeBlocked, resizeBy, resizeUnchanged, setInnerLimits, INNER_FOLDER_HINT, IN_FOLDER_HINT, type InnerResize } from './resize';
import { toast } from '#lib/stores/toast.ts';
import { clampMaxTiles, maxOutline, maxTilesLimits, maxTilesOf } from '#lib/layout/inPlace.ts';
import { session, undo, redo } from '#lib/stores/editSession.ts';
import { setLayout, resetEditor, startSession, draft, nodeIn, tile, folder, p, home, other } from '#lib/components/editor/editorTestKit.ts';
import type { FolderItem, TreeDashboard } from '#lib/types/layout.ts';

// The handles of a folder open inside a folder set its maximum (maxTiles) in its own tiles —
// snapped to whole tiles, stopped at its minimum and at its parent's page, one undo step.

/** d1 with tab t1's folder f1 holding `inner` (a folder inside a folder) beside tile x. */
function withInner(inner: FolderItem): TreeDashboard {
  const d = home();
  const f1 = d.tabs[0].items.find((c) => c.id === 'f1') as FolderItem;
  f1.placement = p(0, 2, 16, 10);
  f1.folder.items = [tile('x'), inner];
  return d;
}
const inner = (o: Omit<Partial<FolderItem>, 'folder'> & { folder?: Partial<FolderItem['folder']> } = {}) =>
  folder('in', undefined, [tile('i1'), tile('i2'), tile('i3'), tile('i4'), tile('i5')], { ...o, folder: { itemSizing: 'own', ...o.folder } });

/** The handles' limits as Folder.svelte gives them, for a room of `room` parent cells (its chrome off). */
function handles(f: FolderItem, room = { cols: 30, rows: 18 }, cellPx = 20): InnerResize {
  const lim = maxTilesLimits(f, room);
  return {
    unitCells: lim.unit, cellPx, min: lim.min, max: lim.max, stored: maxTilesOf(f),
    start: clampMaxTiles(maxTilesOf(f), lim), outline: (t) => maxOutline(f, t, room, cellPx)
  };
}

beforeEach(() => {
  resetEditor();
});

describe('maxTilesLimits: where the handles stop (R4, R5)', () => {
  it('a Medium folder: at least one tile, at most its parent\'s page (in its tiles) and 12', () => {
    const l = maxTilesLimits(inner(), { cols: 30, rows: 18 });
    expect(l.unit).toBe(4);
    expect(l.min).toEqual({ cols: 1, rows: 1 });
    expect(l.max).toEqual({ cols: 7, rows: 4 }); // floor(30 / 4), floor(18 / 4)
    expect(maxTilesLimits(inner(), { cols: Infinity, rows: Infinity }).max).toEqual({ cols: 12, rows: 12 });
  });
  it('a Large item in an own-size folder: its minimum is 2 x 2 of its Medium tiles (rounded up)', () => {
    const f = folder('in', undefined, [tile('L', undefined, { size: 'large' })], { folder: { itemSizing: 'own' } });
    expect(maxTilesLimits(f, { cols: 40, rows: 40 }).min).toEqual({ cols: 2, rows: 2 });
  });
  it('a folder holding a folder: the folder inside at its minimum (11 cells for its bar) — 3 Medium tiles across', () => {
    const f = folder('in', undefined, [folder('deep', undefined, [tile('d1')])], { folder: { itemSizing: 'own' } });
    const l = maxTilesLimits(f, { cols: 40, rows: 40 });
    expect(l.min.cols).toBe(3); // ceil(11 / 4)
    expect(l.min.rows).toBe(2); // ceil((4 + 1) / 4)
  });
  it('a parent smaller than its minimum: the handles still allow its minimum (never "too small")', () => {
    const f = folder('in', undefined, [tile('L', undefined, { size: 'large' })], { folder: { itemSizing: 'own' } });
    const l = maxTilesLimits(f, { cols: 5, rows: 5 });
    expect(l.max).toEqual(l.min);
  });
  it('a one-size Small folder counts in Small tiles', () => {
    const f = folder('in', undefined, [tile('s')], { folder: { contentSize: 'small' } });
    const l = maxTilesLimits(f, { cols: 30, rows: 18 });
    expect(l.unit).toBe(2);
    expect(l.max).toEqual({ cols: 12, rows: 9 });
  });
});

describe('innerResizeTarget: snapping and clamping', () => {
  beforeEach(() => {
    setLayout([withInner(inner()), other()]);
    startSession();
  });
  it('from 4 x 3 to 2 x 2: two tiles left and one up', () => {
    const d = draft();
    const t = innerResizeTarget(d, 'in', handles(nodeIn(d, 'in') as FolderItem), -2, -1);
    if (t.kind !== 'resize') throw new Error(t.reason);
    expect(t.tiles).toEqual({ cols: 2, rows: 2 });
    expect(t.readout).toBe('2 × 2');
    expect(t.limit).toBeUndefined();
    // Its preview: the outline it draws at (block's own rule: maxOutline).
    expect(t.at).toEqual({ x: 0, y: 0, ...maxOutline(nodeIn(d, 'in') as FolderItem, { cols: 2, rows: 2 }, { cols: 30, rows: 18 }, 20) });
  });
  it('stops at its minimum and at its parent: never refused, never a "too small" message', () => {
    const d = draft();
    const h = handles(nodeIn(d, 'in') as FolderItem);
    const small = innerResizeTarget(d, 'in', h, -40, -40);
    if (small.kind !== 'resize') throw new Error(small.reason);
    expect(small.tiles).toEqual({ cols: 1, rows: 1 });
    expect(small.limit).toBeUndefined();
    const big = innerResizeTarget(d, 'in', h, 40, 40);
    if (big.kind !== 'resize') throw new Error(big.reason);
    expect(big.tiles).toEqual({ cols: 7, rows: 4 });
    expect(big.limit).toBeUndefined();
    // Never a silent stop (T1 review fix 1): the readout says why, in true words about where it sits.
    expect(big.readout).toBe("7 × 4 (as wide as the folder it's in allows; as tall as the folder it's in allows)");
    expect(small.readout).toBe('1 × 1 (the fewest its tiles and folders allow)');
    const mid = { ...h, atStart: { cols: false, rows: false } };
    const far = innerResizeTarget(d, 'in', mid, 40, 0);
    if (far.kind !== 'resize') throw new Error(far.reason);
    expect(far.readout).toBe('7 × 3 (as wide as there is room for from here; move it to the start of a row to make it wider)');
    const tall = innerResizeTarget(d, 'in', mid, 0, 40);
    if (tall.kind !== 'resize') throw new Error(tall.reason);
    expect(tall.readout).toBe('4 × 4 (as tall as there is room for below it)');
    // Within its room: just the size.
    const fits = innerResizeTarget(d, 'in', mid, 1, 0);
    if (fits.kind !== 'resize') throw new Error(fits.reason);
    expect(fits.readout).toBe('5 × 3');
  });
  it('an axis not moved keeps its stored value; no move at all changes nothing', () => {
    resetEditor();
    setLayout([withInner(inner({ folder: { maxTiles: { cols: 9, rows: 3 } } })), other()]);
    startSession();
    const d = draft();
    const h = handles(nodeIn(d, 'in') as FolderItem); // its parent allows 7 across: drawn at 7
    expect(h.start).toEqual({ cols: 7, rows: 3 });
    const t = innerResizeTarget(d, 'in', h, 0, 0);
    if (t.kind !== 'resize') throw new Error(t.reason);
    expect(t.tiles).toEqual({ cols: 9, rows: 3 });
    expect(resizeUnchanged(d, t)).toBe(true);
    expect(commitResize(t)).toBe('');
    expect(t.readout).toBe("7 × 3 (as wide as the folder it's in allows)");
    const down = innerResizeTarget(d, 'in', h, 0, 1);
    if (down.kind !== 'resize') throw new Error(down.reason);
    expect(down.tiles).toEqual({ cols: 9, rows: 4 });
    // The readout is what is drawn (7 across: the parent's limit), saying it is limited (M3).
    expect(down.readout).toBe("7 × 4 (as wide as the folder it's in allows)");
    // A drag to make it wider that the parent stops (7 → 7) keeps the stored 9; one that narrows it writes it.
    const wider = innerResizeTarget(d, 'in', h, 1, 0);
    if (wider.kind !== 'resize') throw new Error(wider.reason);
    expect(wider.tiles).toEqual({ cols: 9, rows: 3 });
    const narrower = innerResizeTarget(d, 'in', h, -2, 0);
    if (narrower.kind !== 'resize') throw new Error(narrower.reason);
    expect(narrower.tiles).toEqual({ cols: 5, rows: 3 });
    expect(narrower.readout).toBe('5 × 3');
  });
  it('a tab folder is not an inner folder', () => {
    const d = draft();
    expect(innerResizeTarget(d, 'f1', handles(nodeIn(d, 'in') as FolderItem), 1, 0).kind).toBe('invalid');
  });
});

describe('commitResize of a folder inside a folder: one undo step', () => {
  beforeEach(() => {
    setLayout([withInner(inner()), other()]);
    startSession();
  });
  it('writes maxTiles into the draft; undo and redo', () => {
    const d = draft();
    const t = innerResizeTarget(d, 'in', handles(nodeIn(d, 'in') as FolderItem), -2, -1);
    if (t.kind !== 'resize') throw new Error(t.reason);
    expect(commitResize(t)).toBe('Resized "IN"');
    expect((nodeIn(draft(), 'in') as FolderItem).folder.maxTiles).toEqual({ cols: 2, rows: 2 });
    // Nothing else changed: its parent keeps its placement.
    expect((nodeIn(draft(), 'f1') as FolderItem).placement).toEqual(p(0, 2, 16, 10));
    const steps = get(session)!.undo.length;
    expect(steps).toBe(1);
    undo();
    expect((nodeIn(draft(), 'in') as FolderItem).folder.maxTiles).toBeUndefined();
    redo();
    expect((nodeIn(draft(), 'in') as FolderItem).folder.maxTiles).toEqual({ cols: 2, rows: 2 });
  });
  it('T1 review fix 2: set to more tiles than it holds, it says so on release (drawn smaller until it fills); full, no note', () => {
    toast.clear();
    const d = draft();
    const t = innerResizeTarget(d, 'in', handles(nodeIn(d, 'in') as FolderItem), 40, 40);
    if (t.kind !== 'resize') throw new Error(t.reason);
    expect(commitResize(t)).toBe('Resized "IN"');
    expect(get(toast).at(-1)?.message).toBe('"IN" now shows at most 7 × 4 tiles; it grows to that as you add tiles.');
    toast.clear();
    const d2 = draft();
    const t2 = innerResizeTarget(d2, 'in', handles(nodeIn(d2, 'in') as FolderItem), -40, -40); // 1 x 1: 5 items fill it
    if (t2.kind !== 'resize') throw new Error(t2.reason);
    expect(commitResize(t2)).toBe('Resized "IN"');
    expect(get(toast)).toHaveLength(0);
  });
  it('the default 4 x 3 asked for a folder that stores none changes nothing', () => {
    const d = draft();
    const h = handles(nodeIn(d, 'in') as FolderItem);
    const t = innerResizeTarget(d, 'in', h, 1, 0);
    if (t.kind !== 'resize') throw new Error(t.reason);
    const back = { ...t, tiles: { cols: 4, rows: 3 } };
    expect(resizeUnchanged(d, back)).toBe(true);
  });
  it('Shift+Arrow on a folder inside a folder says how to set its maximum', () => {
    const d = draft();
    expect(resizeBlocked(d, 'in', false)).toBe(INNER_FOLDER_HINT);
    expect(resizeBlocked(d, 'x', false)).toBe(IN_FOLDER_HINT);
  });
});

describe('keyboard: Shift+Arrow on a folder inside a folder steps its maximum a tile (fix round 1, M4)', () => {
  beforeEach(() => {
    setLayout([withInner(inner()), other()]);
    startSession();
    toast.clear();
  });
  it('drawn at its maximum: one tile a key within its limits, one undo step a key', () => {
    const f = nodeIn(draft(), 'in') as FolderItem;
    const h = handles(f);
    setInnerLimits('in', h);
    try {
      expect(resizeBy('in', -1, 0)).toBe(true);
      expect((nodeIn(draft(), 'in') as FolderItem).folder.maxTiles).toEqual({ cols: 3, rows: 3 });
      expect(get(session)!.undo.length).toBe(1);
      setInnerLimits('in', handles(nodeIn(draft(), 'in') as FolderItem)); // Folder.svelte redraws it
      expect(resizeBy('in', 0, 1)).toBe(true);
      expect((nodeIn(draft(), 'in') as FolderItem).folder.maxTiles).toEqual({ cols: 3, rows: 4 });
      expect(get(session)!.undo.length).toBe(2);
      // At its parent's limit (4 rows of Mediums in 18 cells): nothing changes, and it says so.
      setInnerLimits('in', handles(nodeIn(draft(), 'in') as FolderItem));
      expect(resizeBy('in', 0, 1)).toBe(false);
      expect(get(session)!.undo.length).toBe(2);
      expect(get(toast).at(-1)?.message).toBe('"IN" is already as tall as the folder it\'s in allows.');
      undo();
      expect((nodeIn(draft(), 'in') as FolderItem).folder.maxTiles).toEqual({ cols: 3, rows: 3 });
    } finally {
      setInnerLimits('in', null);
    }
  });
  it('not open (no limits drawn): it says how to set it', () => {
    expect(resizeBy('in', 1, 0)).toBe(false);
    expect(get(toast).at(-1)?.message).toBe(INNER_FOLDER_HINT);
  });
});
