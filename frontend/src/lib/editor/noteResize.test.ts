import { describe, it, expect, beforeEach, vi } from 'vitest';
import { boxOf } from '#lib/layout/geometry.ts';
import { get } from 'svelte/store';
import { GRID_TILE_HINT, IN_FOLDER_HINT, NARROW_HINT, commitResize, resizeBlocked, resizeBy, resizeTarget } from './resize';
import { toast } from '#lib/stores/toast.ts';
import { duplicate, editNode, placementsFor, withNodeEdit } from './editorActions';
import { session, undo, redo } from '#lib/stores/editSession.ts';
import { setLayout, resetEditor, startSession, draft, nodeIn, other } from '#lib/components/editor/editorTestKit.ts';
import { placeNode } from './treeOps';
import { noteFitRows } from '#lib/layout/noteFit.ts';
import { noteCanvasWidth, resetCanvasWidthForTests } from '#lib/layout/canvasWidth.ts';
import { wireFixture } from '../../test/wireShape';
import type { TreeDashboard, TreeItem, GridBox } from '#lib/types/layout.ts';

// Task 108: a note on a tab is made wide by its width handle; its height follows its text. Other tiles keep
// their Size's square, and a note inside a folder is a normal square tile.

const p = (x: number, y: number, w: number, h: number): GridBox => ({ x, y, w, h });
/** A note: placed by its corner, or by its box when it is wider than its size (a wide note). */
const note = (id: string, pl: GridBox | { x: number; y: number }, extra: Record<string, unknown> = {}): TreeItem =>
  wireFixture({ kind: 'note', id, name: 'About', description: 'Some words. '.repeat(20), size: 'medium', placement: pl, note: { noteDroop: false }, ...extra } as unknown as TreeItem, 'item');
const link = (id: string, pl?: GridBox): TreeItem =>
  wireFixture({ kind: 'link', id, name: id, link: { url: 'http://x.test', statusCheck: false }, size: 'medium', ...(pl ? { placement: { x: pl.x, y: pl.y } } : {}) } as unknown as TreeItem, 'item', !!pl);
const dash = (...children: TreeItem[]): TreeDashboard =>
  wireFixture({ id: 'd', name: 'D', path: '/d', position: 0, revision: 1, adminOnly: false, tabs: [{ id: 't', name: 'T', stopsStatusChecks: false, items: children }] } as unknown as TreeDashboard);
const placementOf = (d: TreeDashboard, id: string) => boxOf(d.tabs[0].items.find((n) => n.id === id) as never);

beforeEach(() => resetCanvasWidthForTests());

describe('which tiles have the width handle', () => {
  it('a note on a tab can be resized; a link tile, a note in a folder and the phone layout cannot', () => {
    const d = dash(note('n', { x: 0, y: 0 }), link('l', p(8, 0, 4, 4)), {
      kind: 'folder', id: 'f', name: 'F', folder: { open: true, contentSize: 'medium', items: [{ ...note('inner', { x: 0, y: 0 }), placement: undefined }], showTitle: true, stopsStatusChecks: false }, size: 'medium',
      placement: p(0, 10, 14, 14)
    } as unknown as TreeItem);
    expect(resizeBlocked(d, 'n', false)).toBeNull();
    expect(resizeBlocked(d, 'l', false)).toBe(GRID_TILE_HINT);
    expect(resizeBlocked(d, 'inner', false)).toBe(IN_FOLDER_HINT);
    expect(resizeBlocked(d, 'n', true)).toBe(`${NARROW_HINT}.`);
  });
  it('a link tile is never made wide (the resolver refuses it)', () => {
    const t = resizeTarget(dash(link('l', p(0, 0, 4, 4))), 'l', 20, 4);
    expect(t.kind).toBe('invalid');
  });
});

describe('resizing a note', () => {
  it('wider: its height is the rows its text needs at that width, counted at the screen\'s cell', () => {
    const d = dash(note('n', { x: 0, y: 0 }));
    const t = resizeTarget(d, 'n', 30, 4, 25);
    if (t.kind !== 'resize') throw new Error(t.reason);
    const n = d.tabs[0].items[0];
    expect(t.at).toMatchObject({ x: 0, y: 0, w: 30, h: noteFitRows(n as never, 30, 25) });
    expect(t.limit).toBeUndefined();
  });
  it('as wide as the tab at most, and says so', () => {
    const t = resizeTarget(dash(note('n', { x: 10, y: 0 })), 'n', 60, 4, 25);
    if (t.kind !== 'resize') throw new Error(t.reason);
    expect(t.at.w).toBe(38);
    expect(t.limit).toMatch(/can't be any wider here/);
  });
  it('never narrower than its Size: back at its Size\'s width it is its square again, and says why it stops', () => {
    const d = dash(note('n', p(0, 0, 20, 3)));
    const t = resizeTarget(d, 'n', 2, 3, 25);
    if (t.kind !== 'resize') throw new Error(t.reason);
    expect(t.at).toMatchObject({ w: 4, h: 4 });
    expect(t.limit).toMatch(/at least as wide as its Size/);
  });
  it('pushes what it grows over aside (as a folder\'s resize does)', () => {
    const d = dash(note('n', { x: 0, y: 0 }), link('l', p(8, 0, 4, 4)));
    const t = resizeTarget(d, 'n', 20, 4, 25);
    if (t.kind !== 'resize') throw new Error(t.reason);
    expect(t.push.has('l')).toBe(true);
    const moved = t.push.get('l')!;
    expect(moved.y).toBeGreaterThanOrEqual(t.at.h);
  });
});

describe('the note\'s dialog keeps a wide note fitted to its text', () => {
  it('more text: taller, at the same width', () => {
    const d0 = dash(note('n', { x: 0, y: 0 }));
    const t = resizeTarget(d0, 'n', 24, 4);
    if (t.kind !== 'resize') throw new Error(t.reason);
    const d = placeNode(d0, 'n', t.at, t.push);
    const before = placementOf(d, 'n');
    const after = placementOf(withNodeEdit(d, 'n', { description: 'Many more words here. '.repeat(40) } as never), 'n');
    expect(after.w).toBe(24);
    expect(after.h).toBeGreaterThan(before.h);
  });
  it('a picked Size makes it that Size\'s square again', () => {
    const d = dash(note('n', p(0, 0, 24, 3)));
    expect(placementOf(withNodeEdit(d, 'n', {}, { size: 'large' }), 'n')).toMatchObject({ w: 8, h: 8 });
  });
  it('made a link tile, it is its Size\'s square again', () => {
    const d = dash(note('n', p(0, 0, 24, 3)));
    expect(placementOf(withNodeEdit(d, 'n', { kind: 'link', link: { url: 'http://x.test', statusCheck: false } } as never), 'n')).toMatchObject({ w: 4, h: 4 });
  });
  it('a square note stays square when its text changes', () => {
    const d = dash(note('n', { x: 0, y: 0 }));
    expect(placementOf(withNodeEdit(d, 'n', { description: 'x '.repeat(500) } as never), 'n')).toMatchObject({ w: 4, h: 4 });
  });
});

// Fix round 1 (M1): a wide, shaped note keeps its box and shape through Duplicate, Undo/Redo and paste.

describe('a wide shaped note through the editor\'s actions', () => {
  const wideDash = (): TreeDashboard => ({
    id: 'd1', name: 'Home', path: '/home', position: 0, revision: 5, adminOnly: false,
    tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [
      note('n', { x: 0, y: 0 }, { note: { shape: 'speech', noteDroop: false } }),
      note('w', p(0, 6, 30, 3), { note: { shape: 'sticky', noteDroop: false } })
    ] }]
  }) as unknown as TreeDashboard;
  beforeEach(() => {
    resetEditor();
    setLayout([wideDash(), other()]);
    startSession();
    vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new Error('no network'))));
  });

  it('Duplicate: the copy keeps its width, height and shape', () => {
    const id = duplicate('w')!;
    const copy = nodeIn(draft(), id)! as TreeItem & { note?: { shape?: string } };
    expect(boxOf(copy as never)).toMatchObject({ w: 30, h: 3 });
    expect(copy.note?.shape).toBe('sticky');
  });
  it('Undo after making a note wide gives back its square; Redo the wide box again', () => {
    const t = resizeTarget(draft(), 'n', 24, 4, 25);
    if (t.kind !== 'resize') throw new Error(t.reason);
    expect(commitResize(t)).toBe('Resize "About"');
    const wide = structuredClone(nodeIn(draft(), 'n')!.placement!);
    expect(wide.w).toBe(24);
    expect(get(session)!.undo).toHaveLength(1);
    undo();
    expect(boxOf(nodeIn(draft(), 'n') as never)).toMatchObject({ w: 4, h: 4 });
    redo();
    expect(boxOf(nodeIn(draft(), 'n') as never)).toEqual(wide);
  });
  it('Paste: a wide note is placed at its own box', () => {
    const w = nodeIn(draft(), 'w')!;
    const [at] = placementsFor(draft(), { tabId: 't1' }, [w], { x: 0, y: 12 });
    expect(at).toMatchObject({ x: 0, y: 12, w: 30, h: 3 });
  });
});

// Review step 17, finding 3: a square note comes from the server placed by its corner (no w or h). The same size
// is no change: Shift+Left at its narrowest says why in a toast and adds no undo step, and a handle let go at the
// size it had adds none either. (resizeUnchanged compared the stored w and h, absent on a square note, with the
// target's whole box, so neither was ever "unchanged".)
describe('a square note placed by its corner, resized to the size it has', () => {
  const squareDash = (): TreeDashboard => ({
    id: 'd1', name: 'Home', path: '/home', position: 0, revision: 5, adminOnly: false,
    display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [note('n', { x: 0, y: 0 })] }]
  }) as unknown as TreeDashboard;
  beforeEach(() => {
    resetEditor();
    setLayout([squareDash(), other()]);
    startSession();
  });

  it('Shift+Left at its narrowest: the toast says why, and there is no undo step', () => {
    expect(resizeBy('n', -1, 0)).toBe(false);
    expect(get(session)!.undo).toHaveLength(0);
    expect(get(toast).at(-1)?.message).toMatch(/^"About" can't be any narrower/);
  });

  it('a handle let go at the size it had: nothing to change, no undo step', () => {
    const t = resizeTarget(draft(), 'n', 4, 4);
    if (t.kind !== 'resize') throw new Error(t.reason);
    expect(commitResize(t)).toBe('');
    expect(get(session)!.undo).toHaveLength(0);
  });
});

// Task 9.38 (A38-2): a window under 768 px of canvas stacks the tab (its cells are a phone's), so its canvas over
// 48 is no cell any screen has: a wide note's dialog saved there stored more than twice its height.
describe('a wide note saved in a window that stacks the tab keeps the height it has on every other screen', () => {
  for (const [win, w] of [[720, 12], [768, 16], [820, 20], [831, 12]] as const) it(`its colour changed at ${win} px, ${w} cells wide`, () => {
    resetEditor();
    const h = noteFitRows(note('n', { x: 0, y: 0 }) as never, w, 38);
    setLayout([dash(note('n', p(0, 0, w, h)))]);
    startSession('d');
    noteCanvasWidth(win - 64);
    editNode('n', { color: '#ff0000' });
    expect(placementOf(draft(), 'n').h).toBe(h);
  });
});
