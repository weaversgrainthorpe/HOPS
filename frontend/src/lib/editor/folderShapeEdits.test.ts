// A shape change in the folder dialog grows a box below the (tab-aware) minimum,
// pushing neighbours, in the Save's one undo step — or refuses visibly. New and
// merged folders start Flat.
import { describe, it, expect, beforeEach, vi } from 'vitest';
import { boxOf } from '#lib/layout/geometry.ts';
import { get } from 'svelte/store';
import { addNode, blankFolder, editFolder, shapeProblem, currentDraft, documentIds } from './editorActions';
import { mergeIntoNewFolder } from './treeOps';
import { session, undo } from '#lib/stores/editSession.ts';
import { toast } from '#lib/stores/toast.ts';
import { setLayout, resetEditor, startSession, draft, nodeIn, p, tile, folder, at } from '#lib/components/editor/editorTestKit.ts';
import type { FolderItem, TreeDashboard } from '#lib/types/layout.ts';

/** One tab: folder g at 6 x 6 (below the Medium minimum 6 x 8; `narrow`: 2 x 6) with tile `below` under it. */
function tight(narrow = false): TreeDashboard {
  return { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'd1', name: 'Home', path: '/home', position: 0, revision: 5,
    tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [
      folder('g', p(0, 0, narrow ? 1 : 3, 3), [tile('x')], { folder: { shape: 'rounded' } }),
      tile('below', at(0, 3))
    ] }]
  };
}

beforeEach(() => {
  resetEditor();
  vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new Error('no network'))));
});

describe('a shape change grows the box to the minimum, or refuses visibly', () => {
  it('grows the box to the new minimum and pushes the neighbour, in ONE undo step', () => {
    setLayout([tight()]);
    startSession();
    expect(editFolder('g', { name: 'G', folder: { shape: 'folder-paper', tabPosition: 'right' } })).toBe(true);
    const g = nodeIn(draft(), 'g') as FolderItem;
    expect(g.folder.shape).toBe('folder-paper');
    expect(g.folder.tabPosition).toBe('right');
    expect(boxOf(g as never)).toEqual(p(0, 0, 3, 4));
    const below = nodeIn(draft(), 'below')!.placement!;
    expect(below.x >= 6 || below.y >= 8).toBe(true); // pushed clear of the grown box
    expect(get(session)!.undo).toHaveLength(1);
    undo();
    expect((nodeIn(draft(), 'g') as FolderItem).placement).toEqual(p(0, 0, 3, 3));
    expect((nodeIn(draft(), 'g') as FolderItem).folder.shape).toBe('rounded');
  });

  it('a box already at its minimum is not grown', () => {
    setLayout([tight()]);
    startSession();
    expect(editFolder('g', { folder: { shape: 'folder-flat' } })).toBe(true);
    expect(editFolder('g', { folder: { shape: 'simple-tab' } })).toBe(true);
    expect((nodeIn(draft(), 'g') as FolderItem).placement).toEqual(p(0, 0, 3, 4));
  });

  it('a narrow folder grows the same way: never refused for room (a tab has 48 columns)', () => {
    setLayout([tight(true)]);
    startSession();
    const err = vi.spyOn(toast, 'error');
    expect(editFolder('g', { folder: { shape: 'folder-cartoon' } })).toBe(true);
    expect(err).not.toHaveBeenCalled();
    expect((nodeIn(draft(), 'g') as FolderItem).placement).toEqual(p(0, 0, 3, 4));
    expect(get(session)!.undo).toHaveLength(1);
  });

  it('shapeProblem: the dialog\'s trial run of the same op — null when it can be saved, the reason when not', () => {
    setLayout([tight(true)]);
    startSession();
    expect(shapeProblem(currentDraft()!, 'g', 'folder-open')).toBeNull();
    expect(shapeProblem(currentDraft()!, 'g', 'folder-tab')).toMatch(/look/i);
  });

  it('an unknown shape or tab position is refused visibly, never saved (the server would refuse it)', () => {
    setLayout([tight()]);
    startSession();
    const err = vi.spyOn(toast, 'error');
    expect(editFolder('g', { folder: { shape: 'folder-tab' } } as unknown as Partial<FolderItem>)).toBe(false);
    expect(err).toHaveBeenLastCalledWith(expect.stringMatching(/look/i));
    expect(editFolder('g', { folder: { tabPosition: 'middle' } } as unknown as Partial<FolderItem>)).toBe(false);
    expect(err).toHaveBeenLastCalledWith(expect.stringMatching(/tab position/i));
    expect((nodeIn(draft(), 'g') as FolderItem).folder.shape).toBe('rounded');
    expect(shapeProblem(currentDraft()!, 'g', 'folder-tab')).toMatch(/look/i);
  });
});

describe('folders made in HOPS start Flat', () => {
  beforeEach(() => {
    setLayout();
    startSession();
  });

  it('a new folder (the dialog\'s blank) is Flat, and keeps it when added', () => {
    expect(blankFolder().folder.shape).toBe('folder-flat');
    const id = addNode({ ...blankFolder(), name: 'N' }, { tabId: 't1' })!;
    expect((nodeIn(draft(), id) as FolderItem).folder.shape).toBe('folder-flat');
  });

  it('a merge on a tab makes a Flat folder', () => {
    const r = mergeIntoNewFolder(draft(), ['b'], 'a', documentIds());
    expect((nodeIn(r.dashboard, r.folderId) as FolderItem).folder.shape).toBe('folder-flat');
  });

  it('a merge inside a folder makes a Flat sub-folder', () => {
    const d: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
      id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1,
      tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [
        folder('f', p(0, 0, 8, 8), [tile('i1'), tile('i2')])
      ] }]
    };
    const r = mergeIntoNewFolder(d, ['i2'], 'i1', new Set(['d1', 't1', 'f', 'i1', 'i2']));
    expect((nodeIn(r.dashboard, r.folderId) as FolderItem).folder.shape).toBe('folder-flat');
  });
});
