import { describe, it, expect, beforeEach, vi } from 'vitest';
import { boxOf } from '#lib/layout/geometry.ts';
import { get } from 'svelte/store';
import {
  documentIds, setLook, addNode, blankTile, blankFolder, placementsFor,
  moveOrCopyTo, tileProblem, editNode, duplicate, editTab, editFolder
} from './editorActions';
import { dirty, session, undo, redo } from '#lib/stores/editSession.ts';
import { folderMinCells } from '#lib/layout/geometry.ts';
import { selectedNodes, ticking } from '#lib/stores/nodeSelection.ts';
import { toast } from '#lib/stores/toast.ts';
import { linkUrlProblem } from '#lib/utils/tileUrl.ts';
import {
  setLayout, resetEditor, startSession, draft, nodeIn, p, cells, home, other
} from '#lib/components/editor/editorTestKit.ts';
import type { FolderItem, TileItem } from '#lib/types/layout.ts';
import type { Header } from '#lib/generated/wire.ts';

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
    addNode({ ...blankTile(), name: 'N', link: { url: 'https://n.test', statusCheck: false } }, { tabId: 't1' });
    const ids = documentIds();
    for (const id of ['a', 'f1', 'x', 'c1', 'y', 'fa', 't1', 't2', 'o1', 'ot']) expect(ids.has(id)).toBe(true);
    const added = draft().tabs[0].items.at(-1)!;
    expect(ids.has(added.id)).toBe(true);
  });

  it('a duplicate never reuses an id from another dashboard', () => {
    const newId = duplicate('a')!;
    expect(newId).toMatch(/^tile-/);
    expect(['o1', 'ot', 'a']).not.toContain(newId);
  });

  it('Duplicate of a folder below its minimum: one Undo removes the copy and its growth, Redo brings both back (Task 41 M4)', () => {
    const d = home();
    (d.tabs[0].items[2] as FolderItem).placement = cells(0, 4, 4, 4);
    resetEditor();
    setLayout([d, other()]);
    startSession();
    const min = folderMinCells(nodeIn(draft(), 'f1') as FolderItem);
    expect(min.w > 4 || min.h > 4).toBe(true); // the fixture really is below its minimum
    const before = structuredClone(draft());
    const id = duplicate('f1')!;
    const grown = boxOf(nodeIn(draft(), id) as never);
    expect(grown.w >= min.w && grown.h >= min.h).toBe(true);
    expect(get(session)!.undo).toHaveLength(1);
    undo();
    expect(draft()).toEqual(before);
    redo();
    expect(boxOf(nodeIn(draft(), id) as never)).toEqual(grown);
    const orig = nodeIn(draft(), 'f1')!.placement!;
    expect([orig.w, orig.h]).toEqual([4, 4]); // the original is never resized
  });

  it('Header and Background edit the draft — no request, undoable', () => {
    setLook({ title: 'own', titleText: 'Draft' }, { kind: 'colour', color: '#123456' });
    expect(draft().header).toEqual({ title: 'own', titleText: 'Draft' });
    expect(draft().background).toEqual({ kind: 'colour', color: '#123456' });
    expect(get(dirty)).toBe(true);
    expect(fetchSpy).not.toHaveBeenCalled();
    undo();
    expect(get(dirty)).toBe(false);
  });

  it('setLook applies header and background as ONE undo step; unchanged adds none', () => {
    const before = draft();
    expect(setLook({ title: 'own', titleText: 'Saved title' }, undefined)).toBe(true);
    expect(draft()).toBe(before); // nothing changed: no undo step
    expect(get(session)!.undo).toHaveLength(0);
    expect(setLook({ title: 'own', titleText: 'Both' }, { kind: 'colour', color: '#123456' })).toBe(true);
    expect(draft().header).toEqual({ title: 'own', titleText: 'Both' });
    expect(draft().background).toEqual({ kind: 'colour', color: '#123456' });
    expect(get(session)!.undo).toHaveLength(1);
    expect(get(session)!.lastLabel).toBe('Edit dashboard');
    // Key order does not count as a change.
    expect(setLook({ title: 'own', titleText: 'Both' }, { color: '#123456', kind: 'colour' })).toBe(true);
    expect(get(session)!.undo).toHaveLength(1);
    undo();
    expect(draft()).toEqual(before);
    expect(get(dirty)).toBe(false);
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('a new (Medium) tile on a tab takes its 2 x 2 span at the first free cell; in a folder it goes last, unplaced', () => {
    const id = addNode({ ...blankTile(), name: 'F', link: { url: 'https://f.test', statusCheck: false } }, { tabId: 't2' })!;
    const t = nodeIn(draft(), id) as TileItem;
    expect(boxOf(t as never)).toEqual(p(2, 0));
    const inF = addNode({ ...blankTile(), name: 'G', link: { url: 'https://g.test', statusCheck: false } }, { tabId: 't1', folderId: 'f1' })!;
    const kids = (nodeIn(draft(), 'f1') as FolderItem).folder.items;
    expect(kids.map((n) => n.id)).toEqual(['x', inF]);
    expect('placement' in kids[1]).toBe(false);
  });

  it('a new folder on a tab takes its default box (Medium: 6 x 4 at the reference cell) at the first free cell, Medium with Medium contents', () => {
    const id = addNode({ ...blankFolder(), name: 'G' }, { tabId: 't1' })!;
    const f = nodeIn(draft(), id) as FolderItem;
    expect(boxOf(f as never)).toEqual(p(14, 0, 6, 4));
    expect(f).toMatchObject({ size: 'medium', folder: { contentSize: 'medium', items: [] } });
    expect('layout' in f).toBe(false);
  });

  it('placements for several items never overlap, and a taken cell falls back to the first free one', () => {
    const at = placementsFor(draft(), { tabId: 't1' }, [
      { kind: 'link', placement: p(0, 0) }, { kind: 'tile', placement: p(0, 0) }
    ] as never, { x: 0, y: 0 });
    expect(at).toEqual([p(4, 0), p(6, 0)]);
  });

  // Task 9.97 (F1): the tab's menu opens at its right edge too, where no whole tile starts.
  it('a place at the right edge: the tile goes there, as far right as it fits, not to the top of the tab', () => {
    const at = placementsFor(draft(), { tabId: 't1' }, [{ kind: 'link', size: 'medium' }] as never, { x: 47, y: 30 });
    expect(at).toEqual([{ x: 44, y: 30, w: 4, h: 4 }]);
  });

  it('tiles need a name and an address HOPS can open (notes need none), refused in the tile dialog\'s own words (A26-10)', () => {
    for (const url of ['javascript:alert(1)', 'not an address', 'http//nas.lan', '']) {
      const why = tileProblem({ name: 'x', link: { url, statusCheck: false } });
      expect(why).toBe(linkUrlProblem(url));
      expect(why).not.toMatch(/URL/);
    }
    expect(tileProblem({ name: 'x', link: { url: 'javascript:alert(1)', statusCheck: false } }))
      .toBe('Enter a valid address (http, https, ftp, ssh or mailto), e.g. http://192.168.1.1');
    expect(tileProblem({ name: 'x', link: { url: 'https://ok.test', statusCheck: false } })).toBeNull();
    expect(tileProblem({ name: 'x', kind: 'note' })).toBeNull();
    expect(tileProblem({ name: ' ', link: { url: 'https://ok.test', statusCheck: false } })).toMatch(/name/);
    const err = vi.spyOn(toast, 'error');
    expect(editNode('a', { link: { url: 'data:text/html,hi', statusCheck: false } } as never)).toBe(false);
    expect(err).toHaveBeenCalled();
  });

  it('editNode never patches id or placement, and never what a folder holds', () => {
    editNode('f1', { name: 'N', id: 'zz', placement: p(9, 9) } as never);
    const f = nodeIn(draft(), 'f1') as FolderItem;
    expect(f.name).toBe('N');
    expect(boxOf(f as never)).toEqual(p(0, 2, 8, 6));
    // Its items move by the tree ops only: a patch of them is refused, and nothing changes.
    expect(editNode('f1', { folder: { items: [] } } as never)).toBe(false);
    expect((nodeIn(draft(), 'f1') as FolderItem).folder.items).toHaveLength(1);
  });

  it('moveOrCopyTo moves to another tab, or copies with new ids', () => {
    expect(moveOrCopyTo(['a'], { tabId: 't2' }, 'move')).toBe(true);
    expect(nodeIn(draft(), 'a')).toBeDefined();
    expect(draft().tabs[1].items.some((n) => n.id === 'a')).toBe(true);
    expect(moveOrCopyTo(['b'], { tabId: 't1', folderId: 'f1' }, 'copy')).toBe(true);
    const inF1 = (nodeIn(draft(), 'f1') as FolderItem).folder.items;
    expect(inF1).toHaveLength(2);
    expect(inF1[1].id).not.toBe('b');
    // the one copy is selected alone, not multi-select (decision 1)
    expect([...get(selectedNodes)]).toEqual([inF1[1].id]);
    expect(get(ticking)).toBe(false);
  });

  it('Move/Copy to… a tab on this dashboard lands at the end of it, below everything, in order (as between dashboards)', () => {
    // t2 holds fa and fb on row 0, with a gap between them that the first free cell would take.
    const bottomOf = (ids: string[]) =>
      Math.max(...draft().tabs[1].items.filter((n) => ids.includes(n.id)).map((n) => { const x = boxOf(n as never); return x.y + x.h; }));
    const before = bottomOf(['fa', 'fb']);
    expect(moveOrCopyTo(['b', 'a'], { tabId: 't2' }, 'move')).toBe(true);
    const t2 = draft().tabs[1].items;
    const b = boxOf(t2.find((n) => n.id === 'b') as never);
    const a = boxOf(t2.find((n) => n.id === 'a') as never);
    expect(b).toMatchObject({ x: 0, y: before });
    expect(a.y).toBe(before);
    expect(a.x).toBe(b.x + b.w); // in the order given, side by side
    // A copy onto the same tab goes below everything there too.
    const end = bottomOf(['fa', 'fb', 'a', 'b']);
    expect(moveOrCopyTo(['fa'], { tabId: 't2' }, 'copy')).toBe(true);
    const copy = draft().tabs[1].items.at(-1)!;
    expect(copy.id).not.toBe('fa');
    expect(copy.placement!.y).toBe(end);
  });

  it('editTab changes the name as one undo step; there is no layout to change (every tab is a grid)', () => {
    editTab('t1', { name: 'Renamed', layout: 'free', designWidth: 960 } as never);
    const t = draft().tabs[0];
    expect(t.name).toBe('Renamed');
    expect('layout' in t).toBe(false);
    expect('designWidth' in t).toBe(false);
    expect(boxOf(nodeIn(draft(), 'b') as never)).toEqual(p(2, 0));
    expect(get(session)!.undo).toHaveLength(1);
  });

  it('editTab with a background is ONE undo step; null removes it; undefined leaves it', () => {
    expect(editTab('t1', { name: 'Main 2', background: { kind: 'colour', color: '#123456', opacity: 0.5 } })).toBe(true);
    expect(draft().tabs[0]).toMatchObject({ name: 'Main 2', background: { kind: 'colour', color: '#123456', opacity: 0.5 } });
    expect(get(session)!.undo).toHaveLength(1);
    expect(editTab('t1', { name: 'Main 3' })).toBe(true);
    expect(draft().tabs[0].background).toEqual({ kind: 'colour', color: '#123456', opacity: 0.5 });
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
    expect(editFolder('f1', { name: 'Renamed', background: { kind: 'picture', picture: 'preset:network-grid.jpg' } })).toBe(true);
    expect(nodeIn(draft(), 'f1')).toMatchObject({ name: 'Renamed', folder: { background: { kind: 'picture' } } });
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

  it("the tile dialog's Tile type changes the tile's kind, in one undo step (phase 3.2b step 6)", () => {
    const before = get(session)!.undo.length;
    expect(editNode('a', { kind: 'note' } as never)).toBe(true);
    expect(nodeIn(draft(), 'a')!.kind).toBe('note');
    expect(get(session)!.undo.length).toBe(before + 1);
    expect(editNode('a', { kind: 'script', script: { computer: 'h1', action: 'backup', showOutput: true, whenClicked: 'run', signedInOnly: true } } as never)).toBe(true);
    expect(nodeIn(draft(), 'a')!.kind).toBe('script');
  });

  it('a tile is never made a folder, nor a folder a tile: refused, said, and the draft unchanged', () => {
    const was = draft();
    const err = vi.spyOn(toast, 'error');
    err.mockClear();
    expect(editNode('a', { kind: 'folder' } as never)).toBe(false);
    expect(editNode('f1', { kind: 'link', name: 'N' } as never)).toBe(false);
    expect(err.mock.calls.map((c) => c[0])).toEqual(["That can't be changed here.", "That can't be changed here."]);
    expect(draft()).toBe(was);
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
  const { openInPlace, openInPlaceFor, resetOpenInPlaceForTests } = await import('#lib/stores/openInPlace.ts');
  const kid = (id: string) => ({ kind: 'link', id, name: id, link: { url: 'http://x.invalid', statusCheck: false } });
  const sub = (id: string) => ({ kind: 'folder', id, name: id, folder: { open: false, contentSize: 'medium', items: [kid(id + 'x')], showTitle: true, stopsStatusChecks: false } });
  const dash = () => ({
    id: 'dm', name: 'D', path: '/dm', position: 0, adminOnly: false, revision: 1,
    tabs: [{ id: 'tm', name: 'T', stopsStatusChecks: false, items: [
      { kind: 'folder', id: 'P', name: 'P', folder: { open: true, contentSize: 'medium', items: [kid('a'), sub('S'), sub('Q')], showTitle: true, stopsStatusChecks: false }, placement: { x: 0, y: 0, w: 24, h: 12 } }
    ] }]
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
    expect(boxOf(f as never)).toMatchObject({ w: 12, h: 8 });
  });

  it('Large: a new tile is Large, a new folder is Large closed and opens at its Large default box', () => {
    expect(setLook(draft().header as Header | undefined, draft().background, 'large')).toBe(true);
    expect(draft().newItemSize).toBe('large');
    expect(blankTile().size).toBe('large');
    const f = blankFolder();
    expect(f.size).toBe('large');
    expect(f.folder.contentSize).toBe('medium');
    expect(f.folder.itemSizing).toBe('own');
    expect(boxOf(f as never)).toMatchObject({ w: 24, h: 16 });
    // One undo step; undo restores Medium.
    expect(get(session)!.undo).toHaveLength(1);
    undo();
    expect(blankTile().size).toBe('medium');
  });

  it('Medium again removes the key; leaving it out keeps it', () => {
    setLook(draft().header as Header | undefined, draft().background, 'small');
    expect(setLook(draft().header as Header | undefined, draft().background)).toBe(true);
    expect(draft().newItemSize).toBe('small');
    setLook(draft().header as Header | undefined, draft().background, 'medium');
    expect('newItemSize' in draft()).toBe(false);
  });

  it('only new items: existing tiles are untouched and a duplicate keeps the original size', () => {
    const before = nodeIn(draft(), 'a') as TileItem;
    const sizeBefore = before.size;
    setLook(draft().header as Header | undefined, draft().background, 'large');
    expect((nodeIn(draft(), 'a') as TileItem).size).toBe(sizeBefore);
    const id = duplicate('a')!;
    expect((nodeIn(draft(), id) as TileItem).size).toBe(sizeBefore);
  });

  it('a given dashboard (the Add page) decides, not the draft', () => {
    expect(blankTile({ newItemSize: 'mediumplus' }).size).toBe('mediumplus');
    expect(blankTile(null).size).toBe('medium');
    expect(blankTile({ newItemSize: 'bogus' }).size).toBe('medium');
  });
});
