import { describe, it, expect, beforeEach, vi } from 'vitest';
import { get } from 'svelte/store';
import {
  documentIds, setFolderBackground, setLook, addNode, blankTile, blankFolder, placementsFor,
  moveOrCopyTo, tileProblem, editNode, duplicate, editTab, editFolder
} from './editorActions';
import { dirty, session, undo, redo } from '$lib/stores/editSession';
import { folderMinCells } from '$lib/layout/geometry';
import { selectedNodes, ticking } from '$lib/stores/nodeSelection';
import { toast } from '$lib/stores/toast';
import {
  setLayout, resetEditor, startSession, draft, nodeIn, p, cells, home, other
} from '$lib/components/editor/editorTestKit';
import type { FolderNode, TileNode } from '$lib/types/layout';
import type { HeaderConfig } from '$lib/types';

let fetchSpy: ReturnType<typeof vi.fn>;
beforeEach(() => {
  resetEditor();
  setLayout();
  startSession();
  fetchSpy = vi.fn(() => Promise.reject(new Error('no network')));
  vi.stubGlobal('fetch', fetchSpy);
});

describe('editorActions', () => {
  it('documentIds covers every dashboard in the stored layout plus the draft', () => {
    addNode({ ...blankTile(), name: 'N', url: 'https://n.test' }, { tabId: 't1' });
    const ids = documentIds();
    for (const id of ['a', 'f1', 'x', 'c1', 'y', 'fa', 't1', 't2', 'o1', 'ot']) expect(ids.has(id)).toBe(true);
    const added = draft().tabs[0].root.children.at(-1)!;
    expect(ids.has(added.id)).toBe(true);
  });

  it('a duplicate never reuses an id from another dashboard', () => {
    const newId = duplicate('a')!;
    expect(newId).toMatch(/^tile-/);
    expect(['o1', 'ot', 'a']).not.toContain(newId);
  });

  it('Duplicate of a folder below its minimum: one Undo removes the copy and its growth, Redo brings both back (Task 41 M4)', () => {
    const d = home();
    (d.tabs[0].root.children[2] as FolderNode).placement = cells(0, 4, 4, 4);
    resetEditor();
    setLayout([d, other()]);
    startSession();
    const min = folderMinCells(nodeIn(draft(), 'f1') as FolderNode);
    expect(min.w > 4 || min.h > 4).toBe(true); // the fixture really is below its minimum
    const before = structuredClone(draft());
    const id = duplicate('f1')!;
    const grown = structuredClone(nodeIn(draft(), id)!.placement!);
    expect(grown.w >= min.w && grown.h >= min.h).toBe(true);
    expect(get(session)!.undo).toHaveLength(1);
    undo();
    expect(draft()).toEqual(before);
    redo();
    expect(nodeIn(draft(), id)!.placement).toEqual(grown);
    const orig = nodeIn(draft(), 'f1')!.placement!;
    expect([orig.w, orig.h]).toEqual([4, 4]); // the original is never resized
  });

  it('Header and Background edit the draft — no request, undoable', () => {
    setLook({ centerTitle: 'Draft' }, { type: 'color', value: '#123456' });
    expect(draft().header).toEqual({ centerTitle: 'Draft' });
    expect(draft().background).toEqual({ type: 'color', value: '#123456' });
    expect(get(dirty)).toBe(true);
    expect(fetchSpy).not.toHaveBeenCalled();
    undo();
    expect(get(dirty)).toBe(false);
  });

  it('setLook applies header and background as ONE undo step; unchanged adds none', () => {
    const before = draft();
    expect(setLook({ centerTitle: 'Saved title' }, undefined)).toBe(true);
    expect(draft()).toBe(before); // nothing changed: no undo step
    expect(get(session)!.undo).toHaveLength(0);
    expect(setLook({ centerTitle: 'Both' }, { type: 'color', value: '#123456' })).toBe(true);
    expect(draft().header).toEqual({ centerTitle: 'Both' });
    expect(draft().background).toEqual({ type: 'color', value: '#123456' });
    expect(get(session)!.undo).toHaveLength(1);
    expect(get(session)!.lastLabel).toBe('Edit dashboard');
    // Key order does not count as a change.
    expect(setLook({ centerTitle: 'Both' }, { value: '#123456', type: 'color' })).toBe(true);
    expect(get(session)!.undo).toHaveLength(1);
    undo();
    expect(draft()).toEqual(before);
    expect(get(dirty)).toBe(false);
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('a new (Medium) tile on a tab takes its 2 x 2 span at the first free cell; in a folder it goes last, unplaced', () => {
    const id = addNode({ ...blankTile(), name: 'F', url: 'https://f.test' }, { tabId: 't2' })!;
    const t = nodeIn(draft(), id) as TileNode;
    expect(t.placement).toEqual(p(2, 0));
    const inF = addNode({ ...blankTile(), name: 'G', url: 'https://g.test' }, { tabId: 't1', folderId: 'f1' })!;
    const kids = (nodeIn(draft(), 'f1') as FolderNode).content.children;
    expect(kids.map((n) => n.id)).toEqual(['x', inF]);
    expect('placement' in kids[1]).toBe(false);
  });

  it('a new folder on a tab takes its default box (Medium: 6 x 4 at the reference cell) at the first free cell, Medium with Medium contents', () => {
    const id = addNode({ ...blankFolder(), name: 'G' }, { tabId: 't1' })!;
    const f = nodeIn(draft(), id) as FolderNode;
    expect(f.placement).toEqual(p(14, 0, 6, 4));
    expect(f).toMatchObject({ size: 'medium', contentSize: 'medium', content: { children: [] } });
    expect('columns' in f.content).toBe(false);
    expect('layout' in f).toBe(false);
  });

  it('placements for several items never overlap, and a taken cell falls back to the first free one', () => {
    const at = placementsFor(draft(), { tabId: 't1' }, [
      { kind: 'tile', placement: p(0, 0) }, { kind: 'tile', placement: p(0, 0) }
    ] as never, { x: 0, y: 0 });
    expect(at).toEqual([p(4, 0), p(6, 0)]);
  });

  it('tiles need a name and an allowed URL (notes need no URL)', () => {
    expect(tileProblem({ name: 'x', url: 'javascript:alert(1)' })).toMatch(/URL/);
    expect(tileProblem({ name: 'x', url: 'https://ok.test' })).toBeNull();
    expect(tileProblem({ name: 'x', type: 'note', url: '' })).toBeNull();
    expect(tileProblem({ name: ' ', url: 'https://ok.test' })).toMatch(/name/);
    const err = vi.spyOn(toast, 'error');
    expect(editNode('a', { url: 'data:text/html,hi' } as never)).toBe(false);
    expect(err).toHaveBeenCalled();
  });

  it('editNode never patches id, kind, placement or content', () => {
    editNode('f1', { name: 'N', id: 'zz', placement: p(9, 9), content: { children: [] } } as never);
    const f = nodeIn(draft(), 'f1') as FolderNode;
    expect(f.name).toBe('N');
    expect(f.placement).toEqual(p(0, 2, 8, 6));
    expect(f.content.children).toHaveLength(1);
  });

  it('moveOrCopyTo moves to another tab, or copies with new ids', () => {
    expect(moveOrCopyTo(['a'], { tabId: 't2' }, 'move')).toBe(true);
    expect(nodeIn(draft(), 'a')).toBeDefined();
    expect(draft().tabs[1].root.children.some((n) => n.id === 'a')).toBe(true);
    expect(moveOrCopyTo(['b'], { tabId: 't1', folderId: 'f1' }, 'copy')).toBe(true);
    const inF1 = (nodeIn(draft(), 'f1') as FolderNode).content.children;
    expect(inF1).toHaveLength(2);
    expect(inF1[1].id).not.toBe('b');
    // the one copy is selected alone, not multi-select (decision 1)
    expect([...get(selectedNodes)]).toEqual([inF1[1].id]);
    expect(get(ticking)).toBe(false);
  });

  it('Move/Copy to… a tab on this dashboard lands at the end of it, below everything, in order (as between dashboards)', () => {
    // t2 holds fa and fb on row 0, with a gap between them that the first free cell would take.
    const bottomOf = (ids: string[]) =>
      Math.max(...draft().tabs[1].root.children.filter((n) => ids.includes(n.id)).map((n) => n.placement!.y + n.placement!.h));
    const before = bottomOf(['fa', 'fb']);
    expect(moveOrCopyTo(['b', 'a'], { tabId: 't2' }, 'move')).toBe(true);
    const t2 = draft().tabs[1].root.children;
    const b = t2.find((n) => n.id === 'b')!.placement!;
    const a = t2.find((n) => n.id === 'a')!.placement!;
    expect(b).toMatchObject({ x: 0, y: before });
    expect(a.y).toBe(before);
    expect(a.x).toBe(b.x + b.w); // in the order given, side by side
    // A copy onto the same tab goes below everything there too.
    const end = bottomOf(['fa', 'fb', 'a', 'b']);
    expect(moveOrCopyTo(['fa'], { tabId: 't2' }, 'copy')).toBe(true);
    const copy = draft().tabs[1].root.children.at(-1)!;
    expect(copy.id).not.toBe('fa');
    expect(copy.placement!.y).toBe(end);
  });

  it('editTab changes the name as one undo step; there is no layout to change (every tab is a grid)', () => {
    editTab('t1', { name: 'Renamed', layout: 'free', designWidth: 960 } as never);
    const t = draft().tabs[0];
    expect(t.name).toBe('Renamed');
    expect('layout' in t).toBe(false);
    expect('designWidth' in t).toBe(false);
    expect(t.root.columns).toBe(48);
    expect(nodeIn(draft(), 'b')!.placement).toEqual(p(2, 0));
    expect(get(session)!.undo).toHaveLength(1);
  });

  it('setFolderBackground is one undoable draft edit; undefined clears it', () => {
    const bg = { inherit: true, type: 'image' as const, value: '/backgrounds/a.jpg', opacity: 0.5 };
    expect(setFolderBackground('f1', bg)).toBe(true);
    expect((nodeIn(draft(), 'f1') as FolderNode).background).toEqual(bg);
    expect(get(session)!.undo).toHaveLength(1);
    expect(fetchSpy).not.toHaveBeenCalled();
    expect(setFolderBackground('f1', undefined)).toBe(true);
    expect(nodeIn(draft(), 'f1')).not.toHaveProperty('background');
    expect(get(session)!.undo).toHaveLength(2);
    undo();
    expect((nodeIn(draft(), 'f1') as FolderNode).background).toEqual(bg);
    undo();
    expect((nodeIn(draft(), 'f1') as FolderNode).background).toBeUndefined();
    expect(get(dirty)).toBe(false);
  });

  it('setFolderBackground refuses a tile or a missing id visibly, leaving the draft alone', () => {
    const err = vi.spyOn(toast, 'error');
    err.mockClear();
    const before = draft();
    expect(setFolderBackground('a', { type: 'color', value: '#000000' })).toBe(false);
    expect(setFolderBackground('nope', { type: 'color', value: '#000000' })).toBe(false);
    expect(draft()).toBe(before);
    expect(err).toHaveBeenCalledTimes(2);
  });

  it('editTab with a background is ONE undo step; null removes it; undefined leaves it', () => {
    expect(editTab('t1', { name: 'Main 2', background: { type: 'color', value: '#123456', opacity: 0.5 } })).toBe(true);
    expect(draft().tabs[0]).toMatchObject({ name: 'Main 2', background: { type: 'color', value: '#123456', opacity: 0.5 } });
    expect(get(session)!.undo).toHaveLength(1);
    expect(editTab('t1', { name: 'Main 3' })).toBe(true);
    expect(draft().tabs[0].background).toEqual({ type: 'color', value: '#123456', opacity: 0.5 });
    expect(editTab('t1', { name: 'Main 3', background: null })).toBe(true);
    expect(draft().tabs[0]).not.toHaveProperty('background');
    undo();
    undo();
    undo();
    expect(draft().tabs[0].name).toBe('Main');
    expect(draft().tabs[0]).not.toHaveProperty('background');
    expect(get(dirty)).toBe(false);
  });

  it('editFolder with a background is ONE undo step that reverts fields and background', () => {
    expect(editFolder('f1', { name: 'Renamed', background: { type: 'image', value: '/presets/network-grid.jpg' } })).toBe(true);
    expect(nodeIn(draft(), 'f1')).toMatchObject({ name: 'Renamed', background: { type: 'image' } });
    expect(get(session)!.undo).toHaveLength(1);
    undo();
    expect(nodeIn(draft(), 'f1')!.name).toBe('F1');
    expect(nodeIn(draft(), 'f1')).not.toHaveProperty('background');
  });

  // Picking "no colour" and saving kept the old colour, because the
  // dialog's undefined was lost on the way to the draft.
  it('editFolder with a field set to undefined removes it (no colour clears the colour)', () => {
    expect(editFolder('f1', { color: '#ec4899', iconBgColor: '#123456' })).toBe(true);
    expect(nodeIn(draft(), 'f1')).toMatchObject({ color: '#ec4899', iconBgColor: '#123456' });
    expect(editFolder('f1', { name: 'F1', color: undefined, iconBgColor: undefined })).toBe(true);
    expect(nodeIn(draft(), 'f1')).not.toHaveProperty('color');
    expect(nodeIn(draft(), 'f1')).not.toHaveProperty('iconBgColor');
    undo();
    expect(nodeIn(draft(), 'f1')).toMatchObject({ color: '#ec4899', iconBgColor: '#123456' });
  });

  it('editFolder leaves a field it was not given untouched', () => {
    expect(editFolder('f1', { color: '#ec4899' })).toBe(true);
    expect(editFolder('f1', { name: 'Renamed' })).toBe(true);
    expect(nodeIn(draft(), 'f1')).toMatchObject({ name: 'Renamed', color: '#ec4899' });
  });

  it('editNode with a tile field set to undefined removes it', () => {
    expect(editNode('a', { iconBgColor: '#123456', description: 'd' } as never)).toBe(true);
    expect(nodeIn(draft(), 'a')).toMatchObject({ iconBgColor: '#123456', description: 'd' });
    expect(editNode('a', { iconBgColor: undefined, description: undefined } as never)).toBe(true);
    expect(nodeIn(draft(), 'a')).not.toHaveProperty('iconBgColor');
    expect(nodeIn(draft(), 'a')).not.toHaveProperty('description');
  });
});

// Batch F review fix round 1: an open inner folder moved within the folder it is open in (a reorder,
// e.g. dragged by its name) stays open; moved anywhere else it closes (it never arrives already open).
describe('forgetMovedOutFolders: a reorder keeps an inner folder open', async () => {
  const { forgetMovedOutFolders } = await import('./editorActions');
  const { openInPlace, openInPlaceFor, resetOpenInPlaceForTests } = await import('$lib/stores/openInPlace');
  const kid = (id: string) => ({ kind: 'tile', id, name: id, url: 'http://x.invalid' });
  const sub = (id: string) => ({ kind: 'folder', id, name: id, display: 'collapsed', contentSize: 'medium', content: { children: [kid(id + 'x')] } });
  const dash = () => ({
    id: 'dm', name: 'D', path: '/dm', revision: 1,
    tabs: [{ id: 'tm', name: 'T', root: { columns: 48, children: [
      { kind: 'folder', id: 'P', name: 'P', display: 'expanded', contentSize: 'medium', placement: { x: 0, y: 0, w: 24, h: 12 },
        content: { children: [kid('a'), sub('S'), sub('Q')] } }
    ] } }]
  }) as any;
  beforeEach(() => resetOpenInPlaceForTests());
  it('within its own folder: stays open', () => {
    openInPlace('dm', 'P', 'S');
    forgetMovedOutFolders(dash(), ['S'], { tabId: 'tm', folderId: 'P' });
    expect(get(openInPlaceFor('dm'))).toEqual({ P: 'S' });
  });
  it('into another folder or onto the tab: closes', () => {
    openInPlace('dm', 'P', 'S');
    forgetMovedOutFolders(dash(), ['S'], { tabId: 'tm', folderId: 'Q' });
    expect(get(openInPlaceFor('dm'))).toEqual({});
    openInPlace('dm', 'P', 'S');
    forgetMovedOutFolders(dash(), ['S'], { tabId: 'tm' });
    expect(get(openInPlaceFor('dm'))).toEqual({});
  });
});

describe('New item size: the dashboard setting for items added from now on', () => {
  it('missing = Medium: a new tile and folder are Medium, as before', () => {
    expect(draft().newItemSize).toBeUndefined();
    expect(blankTile().size).toBe('medium');
    const f = blankFolder();
    expect(f.size).toBe('medium');
    expect(f.placement).toMatchObject({ w: 12, h: 8 });
  });

  it('Large: a new tile is Large, a new folder is Large closed and opens at its Large default box', () => {
    expect(setLook(draft().header as HeaderConfig | undefined, draft().background, 'large')).toBe(true);
    expect(draft().newItemSize).toBe('large');
    expect(blankTile().size).toBe('large');
    const f = blankFolder();
    expect(f.size).toBe('large');
    expect(f.contentSize).toBe('medium');
    expect(f.itemSizing).toBe('own');
    expect(f.placement).toMatchObject({ w: 24, h: 16 });
    // One undo step; undo restores Medium.
    expect(get(session)!.undo).toHaveLength(1);
    undo();
    expect(blankTile().size).toBe('medium');
  });

  it('Medium again removes the key; leaving it out keeps it', () => {
    setLook(draft().header as HeaderConfig | undefined, draft().background, 'small');
    expect(setLook(draft().header as HeaderConfig | undefined, draft().background)).toBe(true);
    expect(draft().newItemSize).toBe('small');
    setLook(draft().header as HeaderConfig | undefined, draft().background, 'medium');
    expect('newItemSize' in draft()).toBe(false);
  });

  it('only new items: existing tiles are untouched and a duplicate keeps the original size', () => {
    const before = nodeIn(draft(), 'a') as TileNode;
    const sizeBefore = before.size;
    setLook(draft().header as HeaderConfig | undefined, draft().background, 'large');
    expect((nodeIn(draft(), 'a') as TileNode).size).toBe(sizeBefore);
    const id = duplicate('a')!;
    expect((nodeIn(draft(), id) as TileNode).size).toBe(sizeBefore);
  });

  it('a given dashboard (the Add page) decides, not the draft', () => {
    expect(blankTile({ newItemSize: 'mediumplus' }).size).toBe('mediumplus');
    expect(blankTile(null).size).toBe('medium');
    expect(blankTile({ newItemSize: 'bogus' }).size).toBe('medium');
  });
});
