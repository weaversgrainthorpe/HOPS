import { describe, it, expect, beforeEach, vi } from 'vitest';
import { get } from 'svelte/store';
import { GRID_TILE_HINT, IN_FOLDER_HINT, NARROW_HINT, commitResize, resizeBlocked, resizeTarget } from './resize';
import { duplicate, placementsFor, withNodeEdit } from './editorActions';
import { session, undo, redo } from '$lib/stores/editSession';
import { setLayout, resetEditor, startSession, draft, nodeIn, other } from '$lib/components/editor/editorTestKit';
import { placeNode } from './treeOps';
import { noteFitRows } from '$lib/layout/noteFit';
import { resetCanvasWidthForTests } from '$lib/layout/canvasWidth';
import type { LayoutDashboard, LayoutNode, Placement } from '$lib/types/layout';

// Task 108: a note on a tab is made wide by its width handle; its height follows its text. Other tiles keep
// their Size's square, and a note inside a folder is a normal square tile.

const p = (x: number, y: number, w: number, h: number): Placement => ({ x, y, w, h });
const note = (id: string, pl: Placement, extra: Record<string, unknown> = {}): LayoutNode =>
  ({ kind: 'tile', id, type: 'note', name: 'About', description: 'Some words. '.repeat(20), url: '', size: 'medium', placement: pl, ...extra }) as unknown as LayoutNode;
const link = (id: string, pl?: Placement): LayoutNode =>
  ({ kind: 'tile', id, type: 'link', name: id, url: 'http://x.test', size: 'medium', ...(pl ? { placement: pl } : {}) }) as unknown as LayoutNode;
const dash = (...children: LayoutNode[]): LayoutDashboard =>
  ({ id: 'd', name: 'D', path: '/d', revision: 1, tabs: [{ id: 't', name: 'T', root: { columns: 48, children } }] }) as unknown as LayoutDashboard;
const placementOf = (d: LayoutDashboard, id: string) => d.tabs[0].root.children.find((n) => n.id === id)!.placement!;

beforeEach(() => resetCanvasWidthForTests());

describe('which tiles have the width handle', () => {
  it('a note on a tab can be resized; a link tile, a note in a folder and the phone layout cannot', () => {
    const d = dash(note('n', p(0, 0, 4, 4)), link('l', p(8, 0, 4, 4)), {
      kind: 'folder', id: 'f', name: 'F', display: 'expanded', size: 'medium', contentSize: 'medium',
      placement: p(0, 10, 14, 14), content: { children: [{ ...note('inner', p(0, 0, 4, 4)), placement: undefined }] }
    } as unknown as LayoutNode);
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
    const d = dash(note('n', p(0, 0, 4, 4)));
    const t = resizeTarget(d, 'n', 30, 4, 25);
    if (t.kind !== 'resize') throw new Error(t.reason);
    const n = d.tabs[0].root.children[0];
    expect(t.at).toMatchObject({ x: 0, y: 0, w: 30, h: noteFitRows(n as never, 30, 25) });
    expect(t.limit).toBeUndefined();
  });
  it('as wide as the tab at most, and says so', () => {
    const t = resizeTarget(dash(note('n', p(10, 0, 4, 4))), 'n', 60, 4, 25);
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
    const d = dash(note('n', p(0, 0, 4, 4)), link('l', p(8, 0, 4, 4)));
    const t = resizeTarget(d, 'n', 20, 4, 25);
    if (t.kind !== 'resize') throw new Error(t.reason);
    expect(t.push.has('l')).toBe(true);
    const moved = t.push.get('l')!;
    expect(moved.y).toBeGreaterThanOrEqual(t.at.h);
  });
});

describe('the note\'s dialog keeps a wide note fitted to its text', () => {
  it('more text: taller, at the same width', () => {
    const d0 = dash(note('n', p(0, 0, 4, 4)));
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
    expect(placementOf(withNodeEdit(d, 'n', { type: 'link', url: 'http://x.test' } as never), 'n')).toMatchObject({ w: 4, h: 4 });
  });
  it('a square note stays square when its text changes', () => {
    const d = dash(note('n', p(0, 0, 4, 4)));
    expect(placementOf(withNodeEdit(d, 'n', { description: 'x '.repeat(500) } as never), 'n')).toMatchObject({ w: 4, h: 4 });
  });
});

// Fix round 1 (M1): a wide, shaped note keeps its box and shape through Duplicate, Undo/Redo and paste.

describe('a wide shaped note through the editor\'s actions', () => {
  const wideDash = (): LayoutDashboard => ({
    id: 'd1', name: 'Home', path: '/home', revision: 5,
    tabs: [{ id: 't1', name: 'Main', root: { columns: 48, children: [
      note('n', p(0, 0, 4, 4), { shape: 'speech' }),
      note('w', p(0, 6, 30, 3), { shape: 'sticky' })
    ] } }]
  }) as unknown as LayoutDashboard;
  beforeEach(() => {
    resetEditor();
    setLayout([wideDash(), other()]);
    startSession();
    vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new Error('no network'))));
  });

  it('Duplicate: the copy keeps its width, height and shape', () => {
    const id = duplicate('w')!;
    const copy = nodeIn(draft(), id)! as LayoutNode & { shape?: string };
    expect(copy.placement).toMatchObject({ w: 30, h: 3 });
    expect(copy.shape).toBe('sticky');
  });
  it('Undo after making a note wide gives back its square; Redo the wide box again', () => {
    const t = resizeTarget(draft(), 'n', 24, 4, 25);
    if (t.kind !== 'resize') throw new Error(t.reason);
    expect(commitResize(t)).toBe('Resize "About"');
    const wide = structuredClone(nodeIn(draft(), 'n')!.placement!);
    expect(wide.w).toBe(24);
    expect(get(session)!.undo).toHaveLength(1);
    undo();
    expect(nodeIn(draft(), 'n')!.placement).toMatchObject({ w: 4, h: 4 });
    redo();
    expect(nodeIn(draft(), 'n')!.placement).toEqual(wide);
  });
  it('Paste: a wide note is placed at its own box', () => {
    const w = nodeIn(draft(), 'w')!;
    const [at] = placementsFor(draft(), { tabId: 't1' }, [w], { x: 0, y: 12 });
    expect(at).toMatchObject({ x: 0, y: 12, w: 30, h: 3 });
  });
});
