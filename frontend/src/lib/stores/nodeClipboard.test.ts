import { describe, it, expect, beforeEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { boxOf } from '#lib/layout/geometry.ts';
import { get } from 'svelte/store';

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  transferNodes: vi.fn(),
  saveDashboard: vi.fn(),
  getConfig: vi.fn(async () => { throw new Error('offline in tests'); })
}));

import * as api from '#lib/utils/api.ts';
import { config } from './config';
import { toast } from './toast';
import { begin, apply, end, undo, session, dirty, sessionConflict, resetEditSessionForTests } from './editSession';
import { toggleNode, tickNode, clearSelection, selectedNodes, ticking } from './nodeSelection';
import { nodeClipboard, copySelection, cutSelection, pasteInto, clearNodeClipboard, cutIds, cancelCut } from './nodeClipboard';
import { updateNode, deleteNodes, moveBetween } from '#lib/editor/treeOps.ts';
import { folderNavFor, folderViewFor, resetFolderViewsForTests, setFolderPage, setFolderView } from './folderView';
import { openInPlace, openInPlaceFor, resetOpenInPlaceForTests } from './openInPlace';
import type { Config } from '#lib/types/index.ts';
import { everyLine } from '../../test/everyLine';
import type { FolderItem, TreeDashboard, TreeConfig, TreeItem, GridBox } from '#lib/types/layout.ts';

// 48 columns, a Medium tile 4 x 4; folder contents are ordered, with no placements. Placements are
// written in 3.1's 24-column cells and doubled by `p` (as 3.2 converts every 3.1 layout).
const p = (x: number, y: number, w = 2, h = 2): GridBox => ({ x: 2 * x, y: 2 * y, w: 2 * w, h: 2 * h });
/** A tile; on a tab it is placed by its corner (its box is its Size's square). */
const tile = (id: string, pl?: { x: number; y: number }): TreeItem =>
  ({ kind: 'link', id, name: id, link: { url: 'http://x', statusCheck: false }, size: 'medium', ...(pl ? { placement: { x: pl.x, y: pl.y } } : {}) }) as unknown as TreeItem;
const folder = (id: string, pl: GridBox | undefined, children: TreeItem[]): FolderItem => ({
  kind: 'folder', id, name: id, folder: { open: true, contentSize: 'medium', items: children, showTitle: true, stopsStatusChecks: false }, size: 'medium',
  ...(pl ? { placement: pl } : {})
});
function home(): TreeDashboard {
  return { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'd', name: 'D', path: '/d', position: 0, revision: 7,
    tabs: [
      { id: 't1', name: 'One', stopsStatusChecks: false, items: [
        tile('a', p(0, 0)), tile('b', p(2, 0)),
        folder('f1', p(0, 4, 8, 6), [tile('x')]),
        folder('src', p(10, 4, 8, 6), [tile('s1'), folder('deep', undefined, [tile('s2')])])
      ] },
      { id: 't2', name: 'Two', stopsStatusChecks: false, items: [] }
    ]
  };
}
function other(): TreeDashboard {
  return { id: 'o', name: 'O', path: '/o', position: 0, revision: 3, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [
    { id: 'ot', name: 'OT', stopsStatusChecks: false, items: [tile('o1', p(0, 0))] }
  ] };
}
const doc = (): TreeConfig => ({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [home(), other()] });
const draft = () => get(session)!.draft;
const kidsOf = (folderId: string): TreeItem[] => {
  const walk = (c: TreeItem[]): FolderItem | undefined => {
    for (const n of c) {
      if (n.kind === 'folder') {
        if (n.id === folderId) return n;
        const r = walk(n.folder.items);
        if (r) return r;
      }
    }
    return undefined;
  };
  for (const t of draft().tabs) { const f = walk(t.items); if (f) return f.folder.items; }
  throw new Error('no folder ' + folderId);
};
const allIds = (d: TreeDashboard) => {
  const out: string[] = [];
  const walk = (c: TreeItem[]) => c.forEach((n) => { out.push(n.id); if (n.kind === 'folder') walk(n.folder.items); });
  d.tabs.forEach((t) => walk(t.items));
  return out;
};

beforeEach(() => {
  vi.clearAllMocks();
  resetEditSessionForTests();
  clearSelection();
  clearNodeClipboard();
  toast.clear();
  config.set(doc());
});

describe('copy then paste', () => {
  it('copy then paste into a folder deep-copies with new ids, at the end of its order, unplaced', async () => {
    begin('d');
    toggleNode('src', false);
    expect(copySelection()).toBe(true);
    expect(get(nodeClipboard)!.mode).toBe('copy');
    expect(get(nodeClipboard)!.sourceDashboardId).toBe('d');
    await pasteInto({ tabId: 't1', folderId: 'f1' });
    const inF1 = kidsOf('f1');
    expect(inF1).toHaveLength(2);
    const copy = inF1[1] as FolderItem;
    expect(copy.kind).toBe('folder');
    expect(copy.id).not.toBe('src');
    const before = new Set(allIds(home()).concat(allIds(other())));
    const copiedIds = allIds({ ...home(), tabs: [{ id: 'x', name: 'x', stopsStatusChecks: false, items: [copy] }] });
    expect(copiedIds).toHaveLength(4); // folder + s1 + deep + s2
    for (const id of copiedIds) expect(before.has(id)).toBe(false);
    // The original is still there; the copy has no placement inside the folder.
    expect(kidsOf('src')).toHaveLength(2);
    expect('placement' in copy).toBe(false);
    // The clipboard stays for another paste; the selection is the new copy.
    expect(get(nodeClipboard)).not.toBeNull();
    expect([...get(selectedNodes)]).toEqual([copy.id]);
    expect(api.transferNodes).not.toHaveBeenCalled();
  });

  it('several items paste without overlapping each other', async () => {
    begin('d');
    toggleNode('a', false);
    toggleNode('b', true);
    copySelection();
    await pasteInto({ tabId: 't2' });
    const kids = draft().tabs[1].items;
    expect(kids.map((k) => boxOf(k as never))).toEqual([p(0, 0), p(2, 0)]);
  });

  it('an item inside a selected folder is not copied twice', () => {
    begin('d');
    // A folder and its own child both selected: ticking can't make it (Task 130), but an edit can. Tick a and f1, then
    // move a into f1 (as an Undo of a paste out of it would put it back): both ids stay selected.
    tickNode('a');
    tickNode('f1');
    expect(apply('Move', (dd) => moveBetween(dd, ['a'], { tabId: 't1', folderId: 'f1' }, 0))).toBe(true);
    expect([...get(selectedNodes)].sort()).toEqual(['a', 'f1']);
    copySelection();
    expect(get(nodeClipboard)!.nodes.map((n) => n.id)).toEqual(['f1']);
  });

  it('nothing selected: says so and keeps the clipboard', () => {
    begin('d');
    const info = vi.spyOn(toast, 'info');
    expect(copySelection()).toBe(false);
    expect(info).toHaveBeenCalledWith(expect.stringMatching(/^Tick a tile or folder/));
  });

  it('paste with an empty clipboard says so', async () => {
    begin('d');
    const info = vi.spyOn(toast, 'info');
    await pasteInto({ tabId: 't1' });
    expect(info).toHaveBeenCalledWith(expect.stringMatching(/nothing to paste/i));
  });

  it('a paste at a free right-clicked cell lands there; at a taken cell, at the first free one', async () => {
    begin('d');
    toggleNode('a', false);
    copySelection();
    await pasteInto({ tabId: 't1' }, { x: 36, y: 0 });
    const kids = draft().tabs[0].items;
    expect(boxOf(kids[kids.length - 1] as never)).toEqual(p(18, 0));
    await pasteInto({ tabId: 't1' }, { x: 0, y: 0 }); // taken by a
    const k2 = draft().tabs[0].items;
    expect(boxOf(k2[k2.length - 1] as never)).toEqual(p(4, 0));
  });

  it('a collapsed folder\'s reserved footprint counts as taken', async () => {
    config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{
      ...home(), tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [
        { ...folder('c', p(0, 0, 4, 4), []), folder: { ...folder('c', p(0, 0, 4, 4), []).folder, open: false } }, tile('a', p(0, 4))
      ] }]
    }] } as unknown as Config);
    begin('d');
    toggleNode('a', false);
    copySelection();
    await pasteInto({ tabId: 't1' }, { x: 4, y: 4 }); // inside c's reserved cells
    const kids = draft().tabs[0].items;
    expect(boxOf(kids[kids.length - 1] as never)).toEqual(p(4, 0)); // the first free cell, just right of c's footprint
  });
});

describe('copy and paste of many (the ticked row)', () => {
  const overlaps = (a: GridBox, b: GridBox) =>
    a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

  it('copy four then paste into a folder: four copies in reading order, one undo step', async () => {
    begin('d');
    // Ticked out of reading order: the copies still come in reading order (a, b, f1, src).
    for (const id of ['src', 'b', 'f1', 'a']) tickNode(id);
    expect(copySelection()).toBe(true);
    expect(get(nodeClipboard)!.nodes.map((n) => n.id)).toEqual(['a', 'b', 'f1', 'src']);
    const steps = get(session)!.undo.length;
    expect(await pasteInto({ tabId: 't1', folderId: 'deep' })).toBe(true);
    const inDeep = kidsOf('deep');
    expect(inDeep.map((n) => n.name)).toEqual(['s2', 'a', 'b', 'f1', 'src']);
    expect(inDeep.slice(1).every((n) => !['a', 'b', 'f1', 'src'].includes(n.id))).toBe(true);
    expect(get(session)!.undo.length).toBe(steps + 1);
    undo();
    expect(kidsOf('deep').map((n) => n.id)).toEqual(['s2']);
  });

  it('paste onto a tab: none overlap', async () => {
    begin('d');
    for (const id of ['src', 'a', 'f1', 'b']) tickNode(id);
    copySelection();
    const steps = get(session)!.undo.length;
    expect(await pasteInto({ tabId: 't1' }, { x: 0, y: 0 })).toBe(true); // the first cell is taken
    expect(get(session)!.undo.length).toBe(steps + 1);
    const kids = draft().tabs[0].items;
    expect(kids).toHaveLength(8);
    const pls = kids.map((k) => boxOf(k as never));
    for (let i = 0; i < pls.length; i++)
      for (let j = i + 1; j < pls.length; j++) expect(overlaps(pls[i], pls[j]), `${kids[i].id} / ${kids[j].id}`).toBe(false);
    // The copies are added in reading order; pasted beside their originals, each name is taken, so
    // each gets "(Copy)" (Task 31).
    expect(kids.slice(4).map((k) => k.name)).toEqual(['a (Copy)', 'b (Copy)', 'f1 (Copy)', 'src (Copy)']);
  });

  it('folder plus its child copies the folder once', async () => {
    begin('d');
    tickNode('s1');
    tickNode('a');
    tickNode('src');
    expect(copySelection()).toBe(true);
    expect(get(nodeClipboard)!.nodes.map((n) => n.id)).toEqual(['a', 'src']);
    await pasteInto({ tabId: 't2' });
    const kids = draft().tabs[1].items;
    expect(kids.map((k) => k.name)).toEqual(['a', 'src']);
    expect((kids[1] as FolderItem).folder.items.map((n) => n.name)).toEqual(['s1', 'deep']);
  });

  it('paste selects all pasted (ticking)', async () => {
    begin('d');
    tickNode('a');
    tickNode('b');
    tickNode('f1');
    copySelection();
    clearSelection();
    await pasteInto({ tabId: 't2' });
    const pasted = draft().tabs[1].items.map((k) => k.id);
    expect(pasted).toHaveLength(3);
    expect([...get(selectedNodes)]).toEqual(pasted);
    expect(get(ticking)).toBe(true); // the ticked row shows with the pasted items
  });

  it('a single pasted item is a plain selection (no bar)', async () => {
    begin('d');
    toggleNode('a', false);
    copySelection();
    await pasteInto({ tabId: 't2' });
    expect(get(selectedNodes).size).toBe(1);
    expect(get(ticking)).toBe(false);
  });

  it('copy of many says what it took', () => {
    begin('d');
    const info = vi.spyOn(toast, 'info');
    tickNode('a');
    tickNode('b');
    tickNode('src');
    copySelection();
    expect(info).toHaveBeenCalledWith('Copied 2 tiles and 1 folder');
  });

  it('a ticked item an undo removed is not copied', () => {
    begin('d');
    apply('Delete', (d) => deleteNodes(d, ['b']));
    tickNode('a');
    tickNode('b'); // ticked in the store, but gone from the draft
    copySelection();
    expect(get(nodeClipboard)!.nodes.map((n) => n.id)).toEqual(['a']);
  });
});

describe('cut then paste', () => {
  it('T2: Cut marks its items as cut and clears the ticks; a paste moves them, says so with Undo, and unmarks them', async () => {
    begin('d');
    tickNode('a');
    tickNode('b');
    expect(cutSelection()).toBe(true);
    expect([...get(cutIds)].sort()).toEqual(['a', 'b']);
    expect(get(selectedNodes).size).toBe(0);
    const add = vi.spyOn(toast, 'add');
    const before = draft();
    await pasteInto({ tabId: 't1', folderId: 'f1' });
    expect(kidsOf('f1').map((n) => n.id)).toEqual(['x', 'a', 'b']);
    expect(get(cutIds).size).toBe(0);
    const said = add.mock.calls.map((c) => c[0]).find((t) => t.message === 'Moved 2 tiles here.');
    expect(said, 'the move is said').toBeTruthy();
    expect(said!.action?.label).toBe('Undo');
    said!.action!.onClick();
    expect(draft()).toBe(before);
    add.mockRestore();
  });

  it('T2 review fix 6: a cut pasted back where it already is says "Nothing moved", makes no step and stays cut', async () => {
    begin('d');
    toggleNode('x', false);
    cutSelection();
    const info = vi.spyOn(toast, 'info');
    const before = draft();
    const steps = get(session)!.undo.length;
    await pasteInto({ tabId: 't1', folderId: 'f1' }); // x is f1's only item: it would land where it is
    expect(draft()).toBe(before);
    expect(get(session)!.undo.length).toBe(steps);
    expect(info).toHaveBeenCalledWith('Nothing moved: the tile is already here. Paste somewhere else, or press Escape to cancel the cut.');
    expect([...get(cutIds)]).toEqual(['x']);
    info.mockRestore();
  });

  it('Task 21 U3: leaving edit mode ends a pending cut, silently; a copy stays', async () => {
    begin('d');
    toggleNode('a', false);
    cutSelection();
    expect(get(cutIds).size).toBe(1);
    const info = vi.spyOn(toast, 'info');
    expect(await end()).toBe(true);
    expect(get(session)).toBeNull();
    expect(get(nodeClipboard)).toBeNull();
    expect(get(cutIds).size).toBe(0);
    expect(info).not.toHaveBeenCalled();
    begin('d');
    expect(get(nodeClipboard)).toBeNull();
    toggleNode('a', false);
    copySelection();
    await end();
    expect(get(nodeClipboard)?.mode).toBe('copy');
    info.mockRestore();
  });

  it('T2: cancelCut unmarks the items, says so, and leaves everything where it was; a copy marks nothing', () => {
    begin('d');
    toggleNode('a', false);
    cutSelection();
    const info = vi.spyOn(toast, 'info');
    const before = draft();
    expect(cancelCut()).toBe(true);
    expect(info).toHaveBeenCalledWith('Cut cancelled: the tile stays where it was');
    expect(get(nodeClipboard)).toBeNull();
    expect(get(cutIds).size).toBe(0);
    expect(draft()).toBe(before);
    expect(cancelCut()).toBe(false); // nothing to cancel: no message
    expect(info).toHaveBeenCalledTimes(1);
    toggleNode('b', false);
    copySelection();
    expect(get(cutIds).size).toBe(0);
    expect(cancelCut()).toBe(false); // a copy is not cancelled by Escape
    info.mockRestore();
  });

  it('moves within the dashboard (same ids) and empties the clipboard', async () => {
    begin('d');
    toggleNode('a', false);
    expect(cutSelection()).toBe(true);
    await pasteInto({ tabId: 't1', folderId: 'f1' });
    expect(kidsOf('f1').map((n) => n.id)).toEqual(['x', 'a']);
    expect(draft().tabs[0].items.some((n) => n.id === 'a')).toBe(false);
    expect(get(nodeClipboard)).toBeNull();
    expect(api.transferNodes).not.toHaveBeenCalled();
  });

  // A sub-folder cut out of a folder and pasted onto a tab is minimised
  // there, and this browser forgets that it had it open and its page; open in place, it closes.
  it('a sub-folder pasted onto a tab forgets this browser\'s open / page memory of it, and is no longer open in place', async () => {
    localStorage.clear();
    resetFolderViewsForTests();
    resetOpenInPlaceForTests();
    setFolderView('d', 'deep', true);
    setFolderPage('d', 'deep', 1);
    openInPlace('d', 'src', 'deep');
    setFolderView('d', 'f1', false); // another folder's memory is kept
    begin('d');
    toggleNode('deep', false);
    expect(cutSelection()).toBe(true);
    await pasteInto({ tabId: 't2' });
    const pasted = draft().tabs[1].items.find((n) => n.id === 'deep') as FolderItem;
    expect(pasted.folder.open).toBe(false);
    expect(get(folderViewFor('d'))).toEqual({ f1: false });
    expect(get(folderNavFor('d'))).toEqual({ page: {} });
    expect(get(openInPlaceFor('d'))).toEqual({});
  });

  it('a refused move (folder into itself) is toasted and changes nothing', async () => {
    begin('d');
    toggleNode('src', false);
    cutSelection();
    const err = vi.spyOn(toast, 'error');
    const before = draft();
    await pasteInto({ tabId: 't1', folderId: 'deep' });
    expect(err).toHaveBeenCalled();
    expect(draft()).toBe(before);
    expect(get(nodeClipboard)).not.toBeNull();
  });
});

describe('across dashboards', () => {
  function copyFromOther(mode: 'copy' | 'cut') {
    begin('o');
    toggleNode('o1', false);
    if (mode === 'copy') copySelection(); else cutSelection();
    resetEditSessionForTests();
    begin('d');
  }

  it('is refused while the session has unsaved changes, with a toast saying why', async () => {
    copyFromOther('copy');
    apply('Rename', (d) => updateNode(d, 'a', { name: 'zz' } as Partial<TreeItem>));
    expect(get(dirty)).toBe(true);
    const err = vi.spyOn(toast, 'error');
    await pasteInto({ tabId: 't1' });
    expect(api.transferNodes).not.toHaveBeenCalled();
    expect(err).toHaveBeenCalledWith(expect.stringMatching(/save or discard/i));
    expect(get(nodeClipboard)).not.toBeNull();
  });

  it('a clean session uses the transfer endpoint with both revisions, then rebases on the fresh layout', async () => {
    copyFromOther('copy');
    const fresh: TreeConfig = {
      format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
      dashboards: [
        { ...home(), revision: 8, tabs: [{ ...home().tabs[0], items: [
          ...home().tabs[0].items, tile('o1', p(4, 0))
        ] }, home().tabs[1]] },
        { ...other(), revision: 4, tabs: [{ id: 'ot', name: 'OT', stopsStatusChecks: false, items: [] }] }
      ]
    };
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 4, targetRevision: 8, layout: fresh });
    await pasteInto({ tabId: 't1', folderId: 'f1' });
    expect(api.transferNodes).toHaveBeenCalledWith({
      mode: 'copy', sourceId: 'o', sourceRevision: 3, nodeIds: ['o1'],
      targetId: 'd', targetRevision: 7, target: { tabId: 't1', folderId: 'f1' }
    });
    const s = get(session)!;
    expect(s.baseRevision).toBe(8);
    expect(s.draft.tabs[0].items.some((n) => n.id === 'o1')).toBe(true);
    expect(get(dirty)).toBe(false);
    expect(get(nodeClipboard)?.mode).toBe('copy');
  });

  // Review 3.6c list r16, R16-2: a nameless dashboard is quoted as "Untitled", never as if named "another dashboard".
  it('a copy from a nameless dashboard says it came from "Untitled"', async () => {
    config.set({ ...doc(), dashboards: [home(), { ...other(), name: '' }] });
    copyFromOther('copy');
    const fresh: TreeConfig = { ...doc(), dashboards: [{ ...home(), revision: 8 }, { ...other(), name: '', revision: 4 }] };
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 4, targetRevision: 8, layout: fresh });
    const said: string[] = [];
    vi.spyOn(toast, 'success').mockImplementation((m: string) => { said.push(m); return 0 as never; });
    vi.spyOn(toast, 'add').mockImplementation((t: { message: string }) => { said.push(t.message); return 0 as never; });
    await pasteInto({ tabId: 't1' });
    everyLine('copy from a nameless dashboard', said[0] ?? '');
    expect(said).toEqual(['Copied the tile from "Untitled" and saved.']);
  });

  it('a copy across dashboards keeps the clipboard; a failure is toasted and changes nothing', async () => {
    copyFromOther('copy');
    vi.mocked(api.transferNodes).mockRejectedValue(api.withHttpStatus(new Error('The dashboard you are moving or copying from is no longer on HOPS. Reload the page.'), 404));
    const err = vi.spyOn(toast, 'error');
    const before = draft();
    await pasteInto({ tabId: 't1' });
    expect(vi.mocked(api.transferNodes).mock.calls[0][0].mode).toBe('copy');
    expect(err).toHaveBeenCalledWith(expect.stringContaining('The dashboard you are moving or copying from is no longer on HOPS'));
    expect(draft()).toBe(before);
    expect(get(nodeClipboard)).not.toBeNull();
  });
});

// Task 9.34, A34-6: on another dashboard HOPS pastes what is saved on the one it was copied from, so a tile deleted
// (or never saved) there can't be pasted: said in words that fit a paste, nothing sent, the copy kept.
describe('paste on another dashboard of something no longer saved where it was copied', () => {
  const copyThenGone = (left: TreeItem[]) => {
    const o = other();
    o.tabs[0].items.push(tile('o2', p(4, 0)));
    config.set({ ...doc(), dashboards: [home(), o] });
    begin('o');
    copySelection(o.tabs[0].items.map((n) => n.id));
    resetEditSessionForTests();
    config.set({ ...doc(), dashboards: [home(), { ...o, revision: 4, tabs: [{ ...o.tabs[0], items: left }] }] });
    begin('d');
  };
  it('one gone: named, with what to do', async () => {
    copyThenGone([tile('o2', p(4, 0))]);
    const err = vi.spyOn(toast, 'error');
    expect(await pasteInto({ tabId: 't1' })).toBe(false);
    expect(api.transferNodes).not.toHaveBeenCalled();
    expect(err).toHaveBeenCalledWith(
      'Couldn\'t paste: "o1" is no longer on "O". On another dashboard, HOPS pastes what is saved on "O" now. Open "O", click the pencil in the top bar, copy what you want again, then paste it here.',
      0 // stays until closed: it says what to do on another dashboard
    );
    expect(get(nodeClipboard)).not.toBeNull();
  });
  it('several gone: counted', async () => {
    copyThenGone([]);
    const err = vi.spyOn(toast, 'error');
    expect(await pasteInto({ tabId: 't1' })).toBe(false);
    expect(err).toHaveBeenCalledWith(expect.stringMatching(/^Couldn't paste: 2 tiles you copied are no longer on "O"\. On another dashboard, HOPS pastes what is saved on "O" now\. /), 0);
  });
});

describe('paste across dashboards: many items, Undo', () => {
  it('Task 21 U3: a cut made on another dashboard is gone with its edit session: nothing to move, nothing sent', async () => {
    const o = other();
    config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [home(), o] } as Config);
    begin('o');
    tickNode('o1');
    cutSelection();
    resetEditSessionForTests();
    begin('d');
    expect(get(nodeClipboard)).toBeNull();
    expect(get(cutIds).size).toBe(0);
    const info = vi.spyOn(toast, 'info');
    expect(await pasteInto({ tabId: 't2' })).toBe(false);
    expect(info).toHaveBeenCalledWith('Nothing to paste: copy or cut a tile or folder first.');
    expect(api.transferNodes).not.toHaveBeenCalled();
    info.mockRestore();
  });
});

describe('paste across dashboards: conflict reporting (shared transfer path)', () => {
  function copyFromOther2() {
    begin('o');
    toggleNode('o1', false);
    copySelection();
    resetEditSessionForTests();
    begin('d');
  }

  it('a 409 for the session dashboard raises the banner state', async () => {
    copyFromOther2();
    vi.mocked(api.transferNodes).mockRejectedValue(new api.ConflictError('d', 12));
    expect(await pasteInto({ tabId: 't1' })).toBe(false);
    expect(get(sessionConflict)).toEqual({ dashboardId: 'd', currentRevision: 12 });
  });

  it('a 409 for the other dashboard toasts by name and reloads the layout, with no banner', async () => {
    copyFromOther2();
    vi.mocked(api.transferNodes).mockRejectedValue(new api.ConflictError('o', 12));
    vi.mocked(api.getConfig).mockClear();
    const err = vi.spyOn(toast, 'error');
    expect(await pasteInto({ tabId: 't1' })).toBe(false);
    expect(get(sessionConflict)).toBeNull();
    expect(err).toHaveBeenCalledWith(expect.stringContaining('was changed somewhere else, so nothing was copied. Try again.'));
    expect(api.getConfig).toHaveBeenCalled();
  });
});

describe('paste of a copy uses the snapshot taken at Copy time', () => {
  it('copy → delete the original → paste still works (fresh ids, deep)', async () => {
    begin('d');
    toggleNode('src', false);
    copySelection();
    apply('Delete', (d) => deleteNodes(d, ['src']));
    expect(await pasteInto({ tabId: 't2' })).toBe(true);
    const pasted = draft().tabs[1].items[0] as FolderItem;
    expect(pasted.name).toBe('src');
    expect(pasted.id).not.toBe('src');
    expect(pasted.folder.items).toHaveLength(2);
    expect(pasted.folder.items.map((n) => n.id)).not.toContain('s1');
  });

  it('copy → edit the original → paste gives the pre-edit version', async () => {
    begin('d');
    toggleNode('a', false);
    copySelection();
    apply('Rename', (d) => updateNode(d, 'a', { name: 'edited later' } as Partial<TreeItem>));
    await pasteInto({ tabId: 't2' });
    expect(draft().tabs[1].items[0].name).toBe('a');
  });

  it('a cut whose original is gone stays refused with a toast', async () => {
    begin('d');
    toggleNode('a', false);
    cutSelection();
    apply('Delete', (d) => deleteNodes(d, ['a']));
    const err = vi.spyOn(toast, 'error');
    const before = draft();
    expect(await pasteInto({ tabId: 't2' })).toBe(false);
    expect(err).toHaveBeenCalledWith(expect.stringMatching(/no longer/i));
    expect(draft()).toBe(before);
  });

  // Task 9.34, A34-9: what is left of a cut still moves; it is refused only when nothing of it is left.
  it('cut 3, delete 1, paste: the 2 that are left move, and only they are counted', async () => {
    begin('d');
    cutSelection(['a', 'b', 'src']);
    apply('Delete', (d) => deleteNodes(d, ['b']));
    const err = vi.spyOn(toast, 'error');
    const said = vi.spyOn(toast, 'add');
    expect(await pasteInto({ tabId: 't2' })).toBe(true);
    expect(err).not.toHaveBeenCalled();
    expect(draft().tabs[1].items.map((n) => n.id)).toEqual(expect.arrayContaining(['a', 'src']));
    expect(said.mock.calls.map((c) => c[0].message)).toEqual(['Moved 1 tile and 1 folder here.']);
    expect(get(nodeClipboard)).toBeNull();
  });

  it('inside a folder a paste goes right after its source (or after the item it was asked on)', async () => {
    begin('d');
    toggleNode('s1', false);
    copySelection();
    await pasteInto({ tabId: 't1', folderId: 'src' });
    const kids = kidsOf('src');
    expect(kids).toHaveLength(3);
    expect(kids[0].id).toBe('s1');
    expect(kids[2].id).toBe('deep');
    expect(kids[1].id).not.toBe('s1');
    await pasteInto({ tabId: 't1', folderId: 'src' }, undefined, 'deep');
    expect(kidsOf('src').map((n) => n.id).slice(-2)[0]).toBe('deep');
  });

  it('a folder copied from inside a folder lands on a tab minimised, at its default box', async () => {
    begin('d');
    toggleNode('deep', false);
    copySelection();
    await pasteInto({ tabId: 't2' });
    const pasted = draft().tabs[1].items[0] as FolderItem;
    expect(pasted.folder.open).toBe(false);
    expect(boxOf(pasted as never)).toEqual(p(0, 0, 6, 4));
    expect('placement' in pasted.folder.items[0]).toBe(false);
  });
});
