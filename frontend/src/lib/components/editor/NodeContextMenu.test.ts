import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { boxOf } from '#lib/layout/geometry.ts';
import { render, screen, fireEvent, cleanup, within } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { tick } from 'svelte';

// Spy on the tree ops while keeping their real behaviour, so a test can see
// which op an action ran AND what it did to the draft.
const gotoMock = vi.hoisted(() => vi.fn(() => Promise.resolve()));
vi.mock('$app/navigation', () => ({ goto: gotoMock }));

vi.mock('#lib/editor/treeOps.ts', async () => {
  const real = await vi.importActual<typeof import('#lib/editor/treeOps.ts')>('#lib/editor/treeOps.ts');
  const spy = <K extends keyof typeof real>(k: K) => vi.fn(real[k] as (...a: unknown[]) => unknown);
  return {
    ...real,
    duplicateNode: spy('duplicateNode'),
    deleteNodes: spy('deleteNodes'),
    copyNodes: spy('copyNodes'),
    pasteSnapshot: spy('pasteSnapshot'),
    moveNodes: spy('moveNodes'),
    moveBetween: spy('moveBetween'),
    setFolderOpen: spy('setFolderOpen'),
    insertNode: spy('insertNode')
  };
});

import * as ops from '#lib/editor/treeOps.ts';
import NodeContextMenu from './NodeContextMenu.svelte';
import { resetDragForTests, setActiveTab } from '#lib/editor/drag/dragController.ts';
import { editorDialog, showTabRequest, type MenuRequest } from '#lib/editor/editorUi.ts';
import { nodeClipboard } from '#lib/stores/nodeClipboard.ts';
import { liveTabSelection, selectTabsOnly, selectedNodes, tickNode, ticking, toggleNode } from '#lib/stores/nodeSelection.ts';
import { resetFolderViewsForTests, setFolderView, setFolderPage, folderViewFor, folderNavFor } from '#lib/stores/folderView.ts';
import { openInPlace, openInPlaceFor, resetOpenInPlaceForTests } from '#lib/stores/openInPlace.ts';
import { holdBusy, undo, session, parkedDraft } from '#lib/stores/editSession.ts';
import SelectionBar from './SelectionBar.svelte';
import { PASTE_ON_CUT, SELECTION_ACTION_IDS, FOLDER_SELECTION_ACTION_IDS, ONE_TAB_ACTION_IDS, TAB_ACTION_IDS, pasteState } from '#lib/editor/selectionActions.ts';
import { editMode } from '#lib/stores/editMode.ts';
import EditorDialogs from './EditorDialogs.svelte';
import { setLayout, resetEditor, startSession, draft, nodeIn, answerConfirm, home, other, folder, tile, p } from './editorTestKit';
import { toast } from '#lib/stores/toast.ts';
import { afterPageFault } from '#lib/utils/reportWhere.ts';
import { confirmModalState } from '#lib/stores/confirmModal.ts';
import type { FolderItem } from '#lib/types/layout.ts';

function open(target: MenuRequest['target']) {
  const onClose = vi.fn();
  const r = render(NodeContextMenu, { request: { x: 40, y: 50, target }, onClose });
  return { ...r, onClose };
}
const broken = () => { throw new TypeError("Cannot read properties of undefined (reading 'x')"); };
const item = (name: RegExp | string) => screen.getByRole('menuitem', { name });

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  resetFolderViewsForTests();
  resetOpenInPlaceForTests();
  resetEditor();
  setLayout();
  startSession();
});

describe('NodeContextMenu — structure and keyboard', () => {
  it('is a menu of menuitems, focuses the first item, and arrows move between items', async () => {
    open({ kind: 'node', id: 'a' });
    await tick();
    const menu = screen.getByRole('menu');
    const items = screen.getAllByRole('menuitem').filter((b) => !(b as HTMLButtonElement).disabled);
    expect(document.activeElement).toBe(items[0]);
    await fireEvent.keyDown(menu, { key: 'ArrowDown' });
    expect(document.activeElement).toBe(items[1]);
    await fireEvent.keyDown(menu, { key: 'ArrowUp' });
    await fireEvent.keyDown(menu, { key: 'ArrowUp' });
    expect(document.activeElement).toBe(items[items.length - 1]);
    await fireEvent.keyDown(menu, { key: 'Home' });
    expect(document.activeElement).toBe(items[0]);
    await fireEvent.keyDown(menu, { key: 'End' });
    expect(document.activeElement).toBe(items[items.length - 1]);
  });

  it('Escape closes it and is not passed on', async () => {
    const { onClose } = open({ kind: 'node', id: 'x' });
    await tick();
    const ev = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true });
    screen.getByRole('menu').dispatchEvent(ev);
    expect(onClose).toHaveBeenCalled();
    expect(ev.defaultPrevented).toBe(true);
  });

  it('a tile offers the v2 actions and no z-order (items never overlap; there is no free layout)', async () => {
    const r = open({ kind: 'node', id: 'a' });
    for (const n of ['Edit…', 'Duplicate', 'Cut', 'Copy', 'Paste', 'Move or copy to…', 'Make a folder', 'Size', 'Status checks', 'Delete']) {
      expect(item(n)).toBeInTheDocument();
    }
    expect(screen.queryByRole('menuitem', { name: 'Bring forward' })).toBeNull();
    r.unmount();
    open({ kind: 'node', id: 'x' });
    expect(screen.queryByRole('menuitem', { name: 'Bring forward' })).toBeNull();
    expect(screen.queryByRole('menuitem', { name: 'Send back' })).toBeNull();
  });

  it('right-clicking an unselected item selects just it', () => {
    toggleNode('b', false);
    open({ kind: 'node', id: 'a' });
    expect([...get(selectedNodes)]).toEqual(['a']);
  });
});

describe('NodeContextMenu — each action calls the right op', () => {
  it('Edit opens the tile dialog; for a folder, the folder dialog', async () => {
    const r = open({ kind: 'node', id: 'a' });
    await fireEvent.click(item('Edit…'));
    expect(get(editorDialog)).toEqual({ kind: 'tile', id: 'a' });
    expect(r.onClose).toHaveBeenCalled();
    r.unmount();
    open({ kind: 'node', id: 'f1' });
    await fireEvent.click(item('Edit…'));
    expect(get(editorDialog)).toEqual({ kind: 'folder', id: 'f1'  });
  });

  it('Duplicate (folder) → duplicateNode: a deep copy with new ids', async () => {
    open({ kind: 'node', id: 'f1' });
    await fireEvent.click(item('Duplicate'));
    expect(ops.duplicateNode).toHaveBeenCalledTimes(1);
    const root = draft().tabs[0].items;
    const copy = root[root.length - 1] as FolderItem;
    expect(copy.kind).toBe('folder');
    expect(copy.id).not.toBe('f1');
    expect(copy.folder.items[0].id).not.toBe('x');
    expect([...get(selectedNodes)]).toEqual([copy.id]);
  });

  it('Delete asks, then deleteNodes; Undo brings it back', async () => {
    open({ kind: 'node', id: 'b' });
    await fireEvent.click(item('Delete'));
    expect(ops.deleteNodes).not.toHaveBeenCalled();
    await answerConfirm(true);
    expect(ops.deleteNodes).toHaveBeenCalledTimes(1);
    expect(nodeIn(draft(), 'b')).toBeUndefined();
    undo();
    expect(nodeIn(draft(), 'b')).toBeDefined();
  });

  it('Delete cancelled changes nothing', async () => {
    const before = draft();
    open({ kind: 'node', id: 'b' });
    await fireEvent.click(item('Delete'));
    await answerConfirm(false);
    expect(draft()).toBe(before);
  });

  it('Delete acts on the whole selection when the item is part of it', async () => {
    toggleNode('a', false);
    toggleNode('b', true);
    open({ kind: 'node', id: 'b' });
    expect(screen.queryByRole('menuitem', { name: 'Edit…' })).toBeNull(); // single-item actions hidden
    await fireEvent.click(item('Delete 2 tiles'));
    await answerConfirm(true);
    expect(vi.mocked(ops.deleteNodes).mock.calls.at(-1)![1]).toEqual(['a', 'b']);
  });

  it('Task 130: ticking a folder drops the tick of its child (the folder carries it); the group menu then names the folder and what it holds', async () => {
    tickNode('x');
    tickNode('a');
    tickNode('f1');
    expect([...get(selectedNodes)].sort()).toEqual(['a', 'f1']);
    open({ kind: 'node', id: 'f1' });
    // The group's menu: no single-item actions for the folder that was right-clicked.
    for (const n of ['Edit…', 'Duplicate', 'Take everything out, then delete folder', 'Minimise']) expect(screen.queryByRole('menuitem', { name: n })).toBeNull();
    await fireEvent.click(item('Delete 1 tile and 1 folder'));
    expect(get(confirmModalState).options?.title).toBe('Delete 1 tile and 1 folder?');
    expect(get(confirmModalState).options?.message).toMatch(/The folder holds 1 tile\./);
    await answerConfirm(true);
    // The folder goes, carrying its child: it is deleted once, never counted twice.
    expect(vi.mocked(ops.deleteNodes).mock.calls.at(-1)![1]).toEqual(['a', 'f1']);
    expect(nodeIn(draft(), 'f1')).toBeUndefined();
  });

  // Task 130 (controller ruling after fix round 1): beside the ticks, the menu has two headed sections and every
  // action names its target. Opening it never unticks anything.
  const section = (heading: string) => screen.getByRole('group', { name: heading });
  const inSection = (heading: string) => within(section(heading)).getAllByRole('menuitem').map((b) => b.textContent!.replace(/\s+/g, ' ').trim());

  it('an unticked item beside the ticks: a section for it and one for the ticked items, each naming its target', async () => {
    tickNode('a');
    tickNode('f1');
    open({ kind: 'node', id: 'b' });
    expect([...get(selectedNodes)].sort()).toEqual(['a', 'f1']);
    expect(inSection('"B"')).toEqual(['Edit B…', 'Copy B', 'Size of B ›', 'Status checks for B ›', 'Tick B', 'Delete B']);
    expect(inSection('The 2 ticked: 1 tile and F1 (and the 1 tile in it)')).toEqual([
      'Cut the 2 ticked', 'Copy the 2 ticked', 'Move or copy the 2 ticked…', 'Make a folder of the 2 ticked', 'Size of the 2 ticked ›',
      'Fit the 2 ticked to their contents', 'Status checks for the 2 ticked ›', 'Delete the 2 ticked', 'Untick all'
    ]);
    expect(screen.getByRole('menu')).toHaveAccessibleName('Actions: "B", and the 2 ticked');
  });

  it('review N1/N2: each Size submenu says whose size it changes, changes only that, and Back returns to the item that opened it', async () => {
    tickNode('a');
    tickNode('f1');
    open({ kind: 'node', id: 'b' });
    await fireEvent.click(item('Size of the 2 ticked'));
    await tick();
    expect(screen.getByRole('menu')).toHaveAccessibleName('Size of the 2 ticked');
    expect(document.querySelector('[data-sub-heading]')!.textContent).toBe('Size of the 2 ticked');
    // Back: focus on the ticked section's Size, not the item's.
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Back' }));
    await tick();
    expect(document.activeElement!.textContent!.replace(/[›\s]+/g, ' ').trim()).toBe('Size of the 2 ticked');
    await fireEvent.click(item('Size of B'));
    await tick();
    expect(screen.getByRole('menu')).toHaveAccessibleName('Size of B');
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Small' }));
    expect(nodeIn(draft(), 'b')).toMatchObject({ size: 'small' });
    expect(nodeIn(draft(), 'a')).toMatchObject({ size: 'medium' });
    expect([...get(selectedNodes)].sort()).toEqual(['a', 'f1']);
  });

  it('N5 ruling: a menu on an unticked tab keeps the ticked tabs; a section for it and one for the ticked tabs, each naming its target', async () => {
    selectTabsOnly(['t1']);
    open({ kind: 'tab', id: 't2' });
    expect(get(liveTabSelection)).toEqual(['t1']);
    expect(inSection('"Two"')).toEqual(['Edit Two…', 'Tick Two', 'Delete Two']);
    expect(inSection('The 1 ticked: 1 tab')).toEqual(['Move or copy the 1 ticked tab…', 'Duplicate the 1 ticked tab', 'Delete the 1 ticked tab', 'Untick all']);
    expect(screen.getByRole('menu')).toHaveAccessibleName('Actions: "Two", and the 1 ticked tab');
  });

  it('N5 ruling: Delete Two deletes just that tab and the ticks stay; Tick Two adds it', async () => {
    const d = home();
    d.tabs.push({ id: 't3', name: 'Three', stopsStatusChecks: false, items: [] } as never);
    setLayout([d, other()]);
    resetEditor();
    startSession();
    selectTabsOnly(['t1']);
    open({ kind: 'tab', id: 't2' });
    await fireEvent.click(item('Tick Two'));
    expect(get(liveTabSelection)).toEqual(['t1', 't2']);
    cleanup();
    open({ kind: 'tab', id: 't3' });
    await fireEvent.click(within(section('"Three"')).getByRole('menuitem', { name: 'Delete Three' }));
    await answerConfirm(true);
    expect(draft().tabs.map((t) => t.id)).toEqual(['t1', 't2']);
    expect(get(liveTabSelection)).toEqual(['t1', 't2']);
  });

  it('N5 ruling: Delete in the ticked tabs\' section deletes only them, never the clicked tab; a dashboard keeps one tab', async () => {
    selectTabsOnly(['t1']);
    open({ kind: 'tab', id: 't2' });
    await fireEvent.click(item('Delete the 1 ticked tab'));
    await answerConfirm(true);
    expect(draft().tabs.map((t) => t.id)).toEqual(['t2']);
    cleanup();
    // One tab left: its own Delete is off, saying why (the existing rule).
    open({ kind: 'tab', id: 't2' });
    expect(item('Delete')).toHaveAttribute('aria-disabled', 'true');
  });

  it('N5 ruling: right-clicking a tile while tabs are ticked keeps the tab ticks; the tile is marked while its menu is open (R2)', async () => {
    const host = document.createElement('div');
    host.className = 'canvas-panel editing';
    host.innerHTML = '<div data-node-id="a"></div>';
    document.body.appendChild(host);
    selectTabsOnly(['t1']);
    open({ kind: 'node', id: 'a' });
    await tick();
    expect(get(liveTabSelection)).toEqual(['t1']);
    expect(item('Edit…')).toBeInTheDocument();
    expect(host.querySelector('[data-node-id="a"]')!.hasAttribute('data-menu-for')).toBe(true);
    cleanup();
    expect(host.querySelector('[data-node-id="a"]')!.hasAttribute('data-menu-for')).toBe(false);
    host.remove();
  });

  it('the menu names one ticked tab in the singular, and two in the plural', async () => {
    const { theTickedTabs } = await import('#lib/editor/selection.ts');
    expect(theTickedTabs(1)).toBe('the 1 ticked tab');
    expect(theTickedTabs(2)).toBe('the 2 ticked tabs');
  });

  it('review N4: deleting an unticked folder that holds a ticked item says so in its question', async () => {
    tickNode('x'); // inside f1, which isn't ticked
    tickNode('a');
    open({ kind: 'node', id: 'f1' });
    await fireEvent.click(within(section('"F1"')).getByRole('menuitem', { name: 'Delete F1' }));
    expect(get(confirmModalState).options?.message).toMatch(/The folder holds 1 tile\. 1 of them is ticked\./);
    await answerConfirm(false);
  });

  it('Delete in the item\'s section deletes just it, and the ticks stay', async () => {
    tickNode('a');
    tickNode('f1');
    open({ kind: 'node', id: 'b' });
    await fireEvent.click(within(section('"B"')).getByRole('menuitem', { name: 'Delete B' }));
    expect(get(confirmModalState).options?.title).toBe('Delete "B"?');
    await answerConfirm(true);
    expect(vi.mocked(ops.deleteNodes).mock.calls.at(-1)![1]).toEqual(['b']);
    expect(nodeIn(draft(), 'b')).toBeUndefined();
    expect(nodeIn(draft(), 'a')).toBeDefined();
    expect([...get(selectedNodes)].sort()).toEqual(['a', 'f1']);
    expect(get(ticking)).toBe(true);
  });

  it('Delete in the ticked section deletes just the ticked items, never the clicked one', async () => {
    tickNode('a');
    tickNode('f1');
    open({ kind: 'node', id: 'b' });
    await fireEvent.click(item('Delete the 2 ticked'));
    expect(get(confirmModalState).options?.title).toBe('Delete 1 tile and 1 folder?');
    await answerConfirm(true);
    expect(vi.mocked(ops.deleteNodes).mock.calls.at(-1)![1]).toEqual(['a', 'f1']);
    expect(nodeIn(draft(), 'b')).toBeDefined();
  });

  it('Copy in the item\'s section copies just it; Untick all unticks; Tick adds it', async () => {
    const { nodeClipboard } = await import('#lib/stores/nodeClipboard.ts');
    tickNode('a');
    open({ kind: 'node', id: 'b' });
    await fireEvent.click(item('Copy B'));
    expect(get(nodeClipboard)!.nodes.map((n) => n.id)).toEqual(['b']);
    expect([...get(selectedNodes)]).toEqual(['a']);
    cleanup();
    open({ kind: 'node', id: 'b' });
    await fireEvent.click(item('Tick B'));
    expect([...get(selectedNodes)].sort()).toEqual(['a', 'b']);
    cleanup();
    open({ kind: 'node', id: 'c1' });
    await fireEvent.click(item('Untick all'));
    expect(get(selectedNodes).size).toBe(0);
  });

  it('an item inside a ticked folder: the same two sections, without Tick (it goes with its folder); no tick is dropped', async () => {
    tickNode('a');
    tickNode('f1');
    open({ kind: 'node', id: 'x' });
    expect([...get(selectedNodes)].sort()).toEqual(['a', 'f1']);
    expect(inSection('"X"')).toEqual(['Edit X…', 'Copy X', 'Size of X ›', 'Status checks for X ›', 'Delete X']);
    expect(inSection('The 2 ticked: 1 tile and F1 (and the 1 tile in it)')).toContain('Delete the 2 ticked');
  });

  it('Task 130 fix round 1 (review M2): Tick on a folder from its menu says what it now includes', async () => {
    const { selectionNotice } = await import('#lib/stores/nodeSelection.ts');
    tickNode('x');
    tickNode('a');
    open({ kind: 'node', id: 'f1' });
    await fireEvent.click(item('Tick F1'));
    expect([...get(selectedNodes)].sort()).toEqual(['a', 'f1']);
    expect(get(selectionNotice)).toBe('1 tile is now included with "F1"');
  });

  it('a single item\'s Delete asks with the same wording as the ticked row', async () => {
    open({ kind: 'node', id: 'b' });
    await fireEvent.click(item('Delete'));
    expect(get(confirmModalState).options).toMatchObject({ title: 'Delete "B"?', confirmText: 'Delete' });
    expect(get(confirmModalState).options?.message).toMatch(/^You can undo this/);
    await answerConfirm(false);
  });

  it('Copy and Cut fill the clipboard; Paste on a folder → pasteSnapshot (copy) / moveBetween (cut), after the item asked on', async () => {
    let r = open({ kind: 'node', id: 'a' });
    await fireEvent.click(item('Copy'));
    expect(get(nodeClipboard)).toMatchObject({ mode: 'copy', sourceDashboardId: 'd1' });
    r.unmount();
    r = open({ kind: 'node', id: 'f1' });
    expect(item('Paste')).toHaveAttribute('title', 'Paste into "F1"');
    await fireEvent.click(item('Paste'));
    await tick();
    expect(ops.pasteSnapshot).toHaveBeenCalledTimes(1);
    expect((nodeIn(draft(), 'f1') as FolderItem).folder.items).toHaveLength(2);
    r.unmount();
    r = open({ kind: 'node', id: 'b' });
    await fireEvent.click(item('Cut'));
    expect(get(nodeClipboard)).toMatchObject({ mode: 'cut' });
    r.unmount();
    open({ kind: 'node', id: 'x' }); // paste beside x = into f1, right after x
    expect(item('Paste')).toHaveAttribute('title', 'Paste beside "X"');
    await fireEvent.click(item('Paste'));
    await tick();
    expect(ops.moveBetween).toHaveBeenCalledTimes(1);
    const kids = (nodeIn(draft(), 'f1') as FolderItem).folder.items.map((n) => n.id);
    expect(kids.slice(0, 2)).toEqual(['x', 'b']);
  });

  it('Paste is off with an empty clipboard, saying why (the same reason as the bar), and says it when chosen', async () => {
    open({ kind: 'node', id: 'a' });
    const paste = item('Paste');
    expect(paste).toHaveAttribute('aria-disabled', 'true');
    expect(paste).toHaveAttribute('title', 'Nothing to paste: copy or cut a tile or folder first.');
    const info = vi.spyOn(toast, 'info');
    const before = draft();
    await fireEvent.click(paste);
    expect(info).toHaveBeenCalledWith('Nothing to paste: copy or cut a tile or folder first.');
    expect(draft()).toBe(before);
    info.mockRestore();
  });

  // A35-4: an item that breaks outside the draft (its dialog doesn't open), and one whose change to the draft breaks.
  it.each([
    ['Edit…', () => vi.spyOn(editorDialog, 'set').mockImplementationOnce(broken), 'Couldn\'t do "Edit".'],
    ['Duplicate', () => vi.mocked(ops.duplicateNode).mockImplementationOnce(broken), "Couldn't make that change."]
  ])("%s that breaks says so in HOPS's words, never the program's own text", async (name, breakIt, words) => {
    const error = vi.spyOn(toast, 'error');
    const log = vi.spyOn(console, 'error').mockImplementation(() => {});
    open({ kind: 'node', id: 'a' });
    breakIt();
    try {
      await fireEvent.click(item(name));
      await vi.waitFor(() => expect(error).toHaveBeenCalled());
      expect(error.mock.calls.map((c) => c[0])).toEqual([`${words} ${afterPageFault(false)}`]);
      expect(log.mock.calls.flat().map(String).join(' ')).toContain('Cannot read properties');
    } finally {
      error.mockRestore();
      log.mockRestore();
    }
  });

  it('Move or copy to… opens the move/copy dialog for the selection', async () => {
    open({ kind: 'node', id: 'a' });
    await fireEvent.click(item('Move or copy to…'));
    expect(get(editorDialog)).toEqual({ kind: 'movecopy', ids: ['a'] });
  });

  it('a folder on a tab: open offers Minimise, minimised offers Open — both open/minimise it in place as its saved default (undoable)', async () => {
    let r = open({ kind: 'node', id: 'f1' });
    expect(screen.queryByRole('menuitem', { name: 'Open' })).toBeNull();
    expect(screen.queryByRole('menuitem', { name: /Start (collapsed|expanded)/ })).toBeNull();
    await fireEvent.click(item('Minimise'));
    expect(ops.setFolderOpen).toHaveBeenLastCalledWith(expect.anything(), 'f1', false);
    expect((nodeIn(draft(), 'f1') as FolderItem).folder.open).toBe(false);
    r.unmount();
    r = open({ kind: 'node', id: 'f1' });
    expect(screen.queryByRole('menuitem', { name: 'Minimise' })).toBeNull();
    await fireEvent.click(item('Open'));
    expect((nodeIn(draft(), 'f1') as FolderItem).folder.open).toBe(true);
    undo();
    expect((nodeIn(draft(), 'f1') as FolderItem).folder.open).toBe(false);
    expect(document.querySelector('[role="dialog"]')).toBeNull(); // nothing pops over
  });

  it('a sub-folder inside a folder: Open opens it in place (never saved; the draft is unchanged)', async () => {
    const d = home();
    (d.tabs[0].items[2] as FolderItem).folder.items.push(folder('s', undefined, [tile('z')]));
    setLayout([d]);
    resetEditor();
    startSession();
    const before = draft();
    open({ kind: 'node', id: 's' });
    expect(screen.queryByRole('menuitem', { name: 'Minimise' })).toBeNull();
    await fireEvent.click(item('Open'));
    expect(get(openInPlaceFor('d1'))).toEqual({ f1: 's' });
    expect(draft()).toEqual(before);
    expect(get(session)!.undo).toHaveLength(0);
  });

  it('a sub-folder open in place: Minimise puts it back to its tile, no Open, and closes the folder open inside it', async () => {
    const d = home();
    (d.tabs[0].items[2] as FolderItem).folder.items.push(folder('s', undefined, [folder('s2', undefined, [tile('z')])]));
    setLayout([d]);
    resetEditor();
    startSession();
    openInPlace('d1', 'f1', 's');
    openInPlace('d1', 's', 's2');
    const before = draft();
    open({ kind: 'node', id: 's' });
    expect(screen.queryByRole('menuitem', { name: 'Open' })).toBeNull();
    await fireEvent.click(item('Minimise'));
    expect(get(openInPlaceFor('d1'))).toEqual({});
    expect(draft()).toEqual(before);
    expect(get(session)!.undo).toHaveLength(0);
  });
  it('empty space: Add tile here / Add folder here open the new-item dialog at that cell; Paste here pastes there', async () => {
    let r = open({ kind: 'container', ref: { tabId: 't1' }, cell: { x: 36, y: 0 } });
    await fireEvent.click(item('Add tile here'));
    expect(get(editorDialog)).toEqual({ kind: 'tile', to: { tabId: 't1' }, cell: { x: 36, y: 0 } });
    r.unmount();
    r = open({ kind: 'container', ref: { tabId: 't1', folderId: 'f1' }, cell: { x: 4, y: 2 } });
    await fireEvent.click(item('Add folder here'));
    expect(get(editorDialog)).toEqual({ kind: 'folder', to: { tabId: 't1', folderId: 'f1' }, cell: { x: 4, y: 2 } });
    r.unmount();
    toggleNode('a', false);
    const { copySelection } = await import('#lib/stores/nodeClipboard.ts');
    copySelection();
    open({ kind: 'container', ref: { tabId: 't1' }, cell: { x: 36, y: 0 } });
    await fireEvent.click(item('Paste here'));
    await tick();
    const root = draft().tabs[0].items;
    expect(boxOf(root[root.length - 1] as never)).toEqual({ x: 36, y: 0, w: 4, h: 4 });
  });

  it("inside a folder: the add items, then the folder's own items (Edit, Duplicate, Cut, Copy, Move or copy, Delete), one Paste here", async () => {
    open({ kind: 'container', ref: { tabId: 't1', folderId: 'f1' }, cell: { x: 4, y: 2 } });
    const names = screen.getAllByRole('menuitem').map((b) => b.textContent!.trim());
    expect(names.slice(0, 3)).toEqual(['Add tile here', 'Add folder here', 'Paste here']);
    for (const n of ['Edit…', 'Duplicate', 'Cut', 'Copy', 'Move or copy to…', 'Make a folder', 'Delete']) expect(names).toContain(n);
    // Its "Paste here" (into this folder) stands in for the shared list's Paste: never two.
    expect(names.filter((n) => n === 'Paste here')).toHaveLength(1);
    expect(names).not.toContain('Paste');
    expect(screen.getByRole('menu').getAttribute('aria-label')).toMatch(/^Folder actions: /);
    await fireEvent.click(item('Edit…'));
    expect(get(editorDialog)).toEqual({ kind: 'folder', id: 'f1'  });
  });

  it('on the tab itself (no folder): the add items, then Select everything on the tab', async () => {
    open({ kind: 'container', ref: { tabId: 't1' }, cell: { x: 36, y: 0 } });
    expect(screen.getAllByRole('menuitem').map((b) => b.textContent!.trim())).toEqual(
      ['Add tile here', 'Add folder here', 'Paste here', 'Select everything on Main']
    );
    await fireEvent.click(item('Select everything on Main'));
    expect([...get(selectedNodes)]).toEqual(['a', 'b', 'f1', 'c1']);
    expect(get(ticking)).toBe(true);
  });

  it('inside a folder, Delete deletes that folder (with the usual confirm)', async () => {
    open({ kind: 'container', ref: { tabId: 't1', folderId: 'f1' }, cell: { x: 4, y: 2 } });
    await fireEvent.click(item('Delete'));
    await answerConfirm(true);
    expect(ops.deleteNodes).toHaveBeenCalledWith(expect.anything(), ['f1']);
  });

  it('an item that no longer exists shows a visible note instead of actions', () => {
    open({ kind: 'node', id: 'gone' });
    expect(screen.getByRole('menu').textContent).toMatch(/no longer on this dashboard/i);
  });

  it('the folder dialog saves "Starts" via setFolderOpen with its look, as ONE undo step', async () => {
    editMode.set(true);
    render(EditorDialogs, { tabId: 't1' });
    editorDialog.set({ kind: 'folder', id: 'f1'  });
    await tick();
    await fireEvent.click(screen.getByRole('radio', { name: 'Minimised' }));
    await fireEvent.click(screen.getByRole('radio', { name: 'Folder with paper' }));
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(ops.setFolderOpen).toHaveBeenLastCalledWith(expect.anything(), 'f1', false);
    const f1 = nodeIn(draft(), 'f1') as FolderItem;
    expect(f1.folder.open).toBe(false);
    expect(f1.folder.shape).toBe('folder-paper');
    expect('layout' in f1).toBe(false);
    expect(get(session)!.undo).toHaveLength(1);
    editMode.set(false);
  });
});

// A folder inside a folder is opened by whoever looks: its own Starts would do nothing, and 2 set to Open stop a Save.
describe('the folder dialog offers Starts only for a folder on a tab (R27-5)', () => {
  const starts = () => screen.queryByRole('group', { name: 'Starts' });
  async function dialog(what: { id: string } | { to: { tabId: string; folderId?: string } }) {
    const d = home();
    (d.tabs[0].items.find((n) => n.id === 'f1') as FolderItem).folder.items.push(folder('inner', undefined, []));
    resetEditor();
    setLayout([d]);
    startSession();
    editMode.set(true);
    render(EditorDialogs, { tabId: 't1' });
    editorDialog.set({ kind: 'folder', ...what });
    await tick();
    // The rest of the dialog is as it was.
    expect(screen.getByRole('slider', { name: /Size when minimised/ })).toBeInTheDocument();
    expect(screen.getByRole('radiogroup', { name: 'When open, its tiles are' })).toBeInTheDocument();
  }
  afterEach(() => editMode.set(false));

  it('on a tab: shown', async () => {
    await dialog({ id: 'f1' });
    expect(starts()).toBeInTheDocument();
  });
  it('a new one on a tab: shown', async () => {
    await dialog({ to: { tabId: 't1' } });
    expect(starts()).toBeInTheDocument();
  });
  it('inside a folder: not shown', async () => {
    await dialog({ id: 'inner' });
    expect(starts()).toBeNull();
  });
  it('a new one inside a folder: not shown', async () => {
    await dialog({ to: { tabId: 't1', folderId: 'f1' } });
    expect(starts()).toBeNull();
  });
});

describe('NodeContextMenu — Extract and delete', () => {
  const withEmpty = () => {
    const d = home();
    d.tabs[0].items.push(folder('e', p(14, 2, 4, 4), []));
    setLayout([d]);
    startSession();
  };
  const toasts = () => get(toast).map((t) => t.message);

  it("a folder with items offers it before the selection's actions, on its title bar and inside it", () => {
    const r = open({ kind: 'node', id: 'f1' });
    const names = screen.getAllByRole('menuitem').map((b) => b.textContent!.trim());
    expect(names.indexOf('Take everything out, then delete folder')).toBeGreaterThan(-1);
    expect(names.indexOf('Take everything out, then delete folder')).toBeLessThan(names.indexOf('Cut'));
    r.unmount();
    open({ kind: 'container', ref: { tabId: 't1', folderId: 'f1' }, cell: { x: 4, y: 2 } });
    expect(screen.getByRole('menuitem', { name: 'Take everything out, then delete folder' })).toBeInTheDocument();
  });

  it('is absent for a tile, an empty folder and a multi-selection', () => {
    withEmpty();
    let r = open({ kind: 'node', id: 'a' });
    expect(screen.queryByRole('menuitem', { name: 'Take everything out, then delete folder' })).toBeNull();
    r.unmount();
    r = open({ kind: 'node', id: 'e' });
    expect(screen.queryByRole('menuitem', { name: 'Take everything out, then delete folder' })).toBeNull();
    r.unmount();
    toggleNode('f1', false);
    toggleNode('a', true);
    open({ kind: 'node', id: 'f1' });
    expect(screen.queryByRole('menuitem', { name: 'Take everything out, then delete folder' })).toBeNull();
  });

  it('click: the items move to the tab, the folder is gone, ONE undo step brings it all back, and a toast says so', async () => {
    open({ kind: 'node', id: 'f1' });
    await fireEvent.click(item('Take everything out, then delete folder'));
    expect(nodeIn(draft(), 'f1')).toBeUndefined();
    expect(nodeIn(draft(), 'x')?.placement).toBeDefined();
    expect(toasts()).toContain('Moved 1 tile out of "F1" and deleted the folder');
    undo();
    expect(nodeIn(draft(), 'f1')).toBeDefined();
    expect((nodeIn(draft(), 'f1') as FolderItem).folder.items.map((n) => n.id)).toEqual(['x']);
    expect(nodeIn(draft(), 'x')?.placement).toBeUndefined();
  });

  it('forgets the folder being open / on a page, a sub-folder open in place inside it, and a remembered-open sub-folder that lands on the tab', async () => {
    const d = home();
    (d.tabs[0].items[2] as FolderItem).folder.items.push(folder('s', undefined, [tile('z')]));
    setLayout([d]);
    resetEditor();
    startSession();
    setFolderView('d1', 'f1', true);
    setFolderPage('d1', 'f1', 2);
    setFolderView('d1', 's', true);
    openInPlace('d1', 'f1', 's');
    expect(get(openInPlaceFor('d1'))).toEqual({ f1: 's' });
    open({ kind: 'node', id: 'f1' });
    await fireEvent.click(item('Take everything out, then delete folder'));
    expect(get(openInPlaceFor('d1'))).toEqual({});
    const views = get(folderViewFor('d1'));
    expect('f1' in views).toBe(false);
    expect('s' in views).toBe(false); // arrives on the tab minimised, not open
    expect('f1' in get(folderNavFor('d1')).page).toBe(false);
    expect(nodeIn(draft(), 's')).toBeDefined();
  });
});

describe('NodeContextMenu — Select all', () => {
  const ticked = () => [...get(selectedNodes)];

  it('tab menu item present and ticks all on the tab root', async () => {
    showTabRequest.set(null);
    open({ kind: 'tab', id: 't1' });
    const names = screen.getAllByRole('menuitem').map((b) => b.textContent!.trim());
    expect(names).toEqual(['Edit…', 'Tick', 'Select everything on Main', 'Select all tabs', 'Move or copy to…', 'Duplicate', 'Tab order…', 'Delete']);
    await fireEvent.click(item('Select everything on Main'));
    // Directly on the tab, in reading order; never what the folders hold.
    expect(ticked()).toEqual(['a', 'b', 'f1', 'c1']);
    expect(get(ticking)).toBe(true);
    expect(get(showTabRequest)).toBe('t1');
  });

  it('Tab order… opens the Tab order dialog over the dashboard: no navigation, the session stays open and is not parked (Task 147)', async () => {
    open({ kind: 'tab', id: 't1' });
    gotoMock.mockClear();
    await fireEvent.click(item('Tab order…'));
    expect(gotoMock).not.toHaveBeenCalled();
    expect(get(editorDialog)).toEqual({ kind: 'taborder' });
    expect(get(session)?.dashboardId).toBe('d1');
    expect(get(parkedDraft)).toBeNull();
    // EditorDialogs draws it, on the draft's tabs; Save there is one "Reorder tabs" step.
    cleanup();
    render(EditorDialogs, { tabId: 't1' });
    const dlg = await screen.findByRole('dialog', { name: /^Tab order: / });
    const before = get(session)!.undo.length;
    const first = draft().tabs[0];
    await fireEvent.click(within(dlg).getByRole('button', { name: `Move ${first.name} to the bottom` }));
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    expect(draft().tabs[draft().tabs.length - 1].id).toBe(first.id);
    expect(get(session)!.undo.length).toBe(before + 1);
    expect(get(session)!.lastLabel).toBe('Reorder tabs');
    expect(get(editorDialog)).toBeNull();
    expect(gotoMock).not.toHaveBeenCalled();
    undo();
    expect(draft().tabs[0].id).toBe(first.id);
  });

  it('Select everything on ANOTHER tab survives the real switch to that tab (R1); a plain switch afterwards clears it', async () => {
    resetDragForTests();
    setActiveTab('t2'); // viewing Two, as DragLayer reports it
    showTabRequest.set(null);
    open({ kind: 'tab', id: 't1' });
    await fireEvent.click(item('Select everything on Main'));
    expect(get(showTabRequest)).toBe('t1');
    // Dashboard takes the request and switches; DragLayer reports the new tab: the selection stays.
    setActiveTab(get(showTabRequest));
    expect(ticked()).toEqual(['a', 'b', 'f1', 'c1']);
    expect(get(ticking)).toBe(true);
    // The kept switch was one-off: the user's own switch clears it, as always.
    setActiveTab('t2');
    expect(ticked()).toEqual([]);
    resetDragForTests();
  });

  it('a folder (single) offers "Select everything in <folder>" and ticks its direct contents', async () => {
    open({ kind: 'node', id: 'f1' });
    await fireEvent.click(item('Select everything in F1'));
    expect(ticked()).toEqual(['x']);
    expect(get(ticking)).toBe(true);
  });

  it('inside a folder (empty space): the same item, through the folder\'s own items', async () => {
    open({ kind: 'container', ref: { tabId: 't1', folderId: 'f1' }, cell: { x: 4, y: 2 } });
    await fireEvent.click(item('Select everything in F1'));
    expect(ticked()).toEqual(['x']);
  });

  it('a tile, and a folder in a selection of several, offer no Select all', () => {
    open({ kind: 'node', id: 'a' });
    expect(screen.queryByRole('menuitem', { name: /^Select all/ })).toBeNull();
    cleanup();
    toggleNode('f1', false);
    toggleNode('a', true);
    open({ kind: 'node', id: 'f1' });
    expect(screen.queryByRole('menuitem', { name: /^Select all/ })).toBeNull();
  });

  it('"Tick" ticks the item and starts multi-select (no Ctrl/Cmd-click needed, e.g. on touch); once ticked it offers "Untick"', async () => {
    open({ kind: 'node', id: 'f1' });
    await fireEvent.click(item(/^Tick$/));
    expect(ticked()).toEqual(['f1']);
    expect(get(ticking)).toBe(true);
    cleanup();
    open({ kind: 'node', id: 'f1' });
    expect(screen.queryByRole('menuitem', { name: /^Tick$/ })).toBeNull();
    expect(item(/^Untick$/)).toBeTruthy();
  });

  // Task 117 fix round 2 (owner ruling, option b): a folder open in place on small cells has a tick target under
  // 24 px tall, allowed because its menu's Tick / Untick does exactly what the tick box does, at full size.
  it('Tick / Untick do what the tick box does to the ticked items: add it, or take just it out', async () => {
    // The tick box's own result, from the same start, to compare with.
    const boxResult = (start: string[], id: string) => {
      selectTabsOnly([]);
      toggleNode(start[0], true);
      for (const s of start.slice(1)) toggleNode(s, true);
      toggleNode(id, true, 'tick');
      const out = { ids: ticked(), ticking: get(ticking) };
      for (const s of ticked()) toggleNode(s, true);
      return out;
    };
    const addF1 = boxResult(['a'], 'f1');
    const dropF1 = boxResult(['a', 'f1'], 'f1');

    // Ticking A, then the menu on F1 (not ticked): the ticks are kept (Task 130 fix round 1); Tick F1 adds it, as its
    // tick box does.
    toggleNode('a', true);
    open({ kind: 'node', id: 'f1' });
    expect(ticked()).toEqual(['a']);
    expect(screen.queryByRole('menuitem', { name: /^Untick F1/ })).toBeNull();
    await fireEvent.click(item('Tick F1'));
    expect({ ids: ticked(), ticking: get(ticking) }).toEqual(addF1);
    expect(addF1).toEqual({ ids: ['a', 'f1'], ticking: true });
    cleanup();

    // The menu on F1, now one of the ticked items (its menu acts on the group): Untick F1 takes just it out.
    open({ kind: 'node', id: 'f1' });
    expect(screen.queryByRole('menuitem', { name: /^Tick$/ })).toBeNull();
    await fireEvent.click(item('Untick F1'));
    expect({ ids: ticked(), ticking: get(ticking) }).toEqual(dropF1);
    expect(dropF1).toEqual({ ids: ['a'], ticking: true });
    cleanup();

    // The last ticked item: Untick leaves nothing ticked, as unticking its box does.
    for (const s of ticked()) toggleNode(s, true);
    toggleNode('f1', true);
    open({ kind: 'node', id: 'f1' });
    await fireEvent.click(item(/^Untick$/));
    expect(ticked()).toEqual([]);
    expect(get(ticking)).toBe(false);
  });

  it('Tick / Untick are menu items: reached with the arrow keys and chosen with Enter, like the others', async () => {
    toggleNode('a', true);
    open({ kind: 'node', id: 'f1' });
    await tick();
    const menu = screen.getByRole('menu');
    const items = screen.getAllByRole('menuitem').filter((b) => !(b as HTMLButtonElement).disabled);
    const at = items.findIndex((b) => b.textContent!.trim() === 'Tick F1');
    expect(at).toBeGreaterThanOrEqual(0);
    expect(document.activeElement).toBe(items[0]);
    for (let i = 0; i < at; i++) await fireEvent.keyDown(menu, { key: 'ArrowDown' });
    expect(document.activeElement).toBe(items[at]);
    // A menu item is a button: Enter activates it (the browser turns Enter on a focused button into its click).
    expect(items[at].tagName).toBe('BUTTON');
    await fireEvent.click(document.activeElement!);
    expect(ticked()).toEqual(['a', 'f1']);
  });

  it('empty folder: disabled or says nothing to select', async () => {
    const d = home();
    d.tabs[0].items.push(folder('e', p(16, 0), [], { name: 'Spare' }));
    setLayout([d]);
    resetEditor();
    startSession();
    open({ kind: 'node', id: 'e' });
    const before = ticked(); // right-clicking it selected just it
    await fireEvent.click(item('Select everything in Spare'));
    expect(get(toast).map((t) => t.message)).toContain('Nothing to select in "Spare": the folder is empty.');
    expect(ticked()).toEqual(before); // the selection is left as it was
    expect(get(ticking)).toBe(false);
  });
});

describe('NodeContextMenu — the selection\'s one action list (the same as the ticked row)', () => {
  const actionIds = (root: ParentNode) =>
    Array.from(root.querySelectorAll<HTMLElement>('[data-action]')).map((b) => b.dataset.action);
  const shown = (root: ParentNode) =>
    Array.from(root.querySelectorAll<HTMLElement>('[data-action]')).map((b) => ({
      id: b.dataset.action,
      label: b.textContent!.replace(/[▾›]/g, '').replace(/\s+/g, ' ').trim(),
      // The same icon (its drawing); the bar draws it at 14 px, the menu at 18 px.
      icon: (b.querySelector('svg')?.outerHTML ?? '').replace(/ (width|height)="\d+"/g, ''),
      off: b.getAttribute('aria-disabled'),
      title: b.getAttribute('title'),
      keys: b.getAttribute('aria-keyshortcuts')
    }));

  it('the bar and the menu on a group show the same actions, in the same order, labels, icons, reasons and keys', async () => {
    toggleNode('a', false);
    toggleNode('b', true);
    const barR = render(SelectionBar, { tabId: 't1' });
    await tick();
    const bar = screen.getByRole('toolbar', { name: 'Ticked items' });
    open({ kind: 'node', id: 'a' });
    await tick();
    const menu = screen.getByRole('menu');
    expect(actionIds(bar)).toEqual([...SELECTION_ACTION_IDS]);
    expect(actionIds(menu)).toEqual([...SELECTION_ACTION_IDS]);
    expect(shown(menu)).toEqual(shown(bar));
    expect(shown(bar).map((x) => x.label)).toEqual([
      'Cut', 'Copy', 'Paste', 'Move or copy to…', 'Make a folder', 'Size', 'Status checks', 'Delete 2 tiles'
    ]);
    barR.unmount();
  });

  it('Task 18: ticked tabs: the bar and a ticked tab\'s menu show the same tab actions (Move or copy to…, Duplicate, Delete N tabs) and nothing else', async () => {
    selectTabsOnly(['t1', 't2']);
    const barR = render(SelectionBar, { tabId: 't1' });
    await tick();
    const bar = screen.getByRole('toolbar', { name: 'Ticked items' });
    expect(bar.textContent!.replace(/\s+/g, ' ')).toContain('2 ticked: 2 tabs');
    open({ kind: 'tab', id: 't2' });
    await tick();
    const menu = screen.getByRole('menu');
    expect(actionIds(bar)).toEqual([...TAB_ACTION_IDS]);
    expect(actionIds(menu)).toEqual([...TAB_ACTION_IDS]);
    expect(shown(menu)).toEqual(shown(bar));
    // Every tab of the dashboard: Delete is off, saying why, in both.
    expect(shown(bar).map((x) => x.label)).toEqual(['Move or copy to…', 'Duplicate', 'Delete 2 tabs']);
    expect(shown(bar)[2].off).toBe('true');
    expect(shown(bar)[2].title).toMatch(/^A dashboard needs at least one tab/);
    // A group menu: no single-tab actions.
    expect(screen.getAllByRole('menuitem').map((b) => b.textContent!.trim())).toEqual(['Move or copy to…', 'Duplicate', 'Delete 2 tabs']);
    barR.unmount();
  });

  it('Task 18: one tab\'s menu (nothing ticked) ends with the same tab actions, on just it', async () => {
    open({ kind: 'tab', id: 't2' });
    await tick();
    expect(get(liveTabSelection)).toEqual([]);
    expect(actionIds(screen.getByRole('menu'))).toEqual([...ONE_TAB_ACTION_IDS]);
    expect(item('Delete')).not.toHaveAttribute('aria-disabled');
    await fireEvent.click(item('Tick'));
    expect(get(liveTabSelection)).toEqual(['t2']);
  });

  it('Task 21 U1: the bar for ONE ticked tab shows the tab menu\'s actions but Select; with two tabs, no Edit or Select all', async () => {
    selectTabsOnly(['t2']);
    const barR = render(SelectionBar, { tabId: 't1' });
    await tick();
    const bar = screen.getByRole('toolbar', { name: 'Ticked items' });
    open({ kind: 'tab', id: 't2' });
    await tick();
    const menu = screen.getByRole('menu');
    expect(actionIds(menu)).toEqual(ONE_TAB_ACTION_IDS.filter((x) => x === 'selectall' || x === 'selecttabs' || x === 'edit' || TAB_ACTION_IDS.includes(x)));
    expect(actionIds(bar)).toEqual(actionIds(menu));
    expect(shown(bar)).toEqual(shown(menu));
    expect(shown(bar).map((x) => x.label)[0]).toBe('Edit…');
    expect(actionIds(bar)).not.toContain('select');
    barR.unmount();
    selectTabsOnly(['t1', 't2']);
    const bar2 = render(SelectionBar, { tabId: 't1' });
    await tick();
    expect(actionIds(screen.getByRole('toolbar', { name: 'Ticked items' }))).toEqual([...TAB_ACTION_IDS]); // every tab ticked: no Select all tabs
    bar2.unmount();
  });

  it('Task 23: Select all tabs is in the bar and the menu when a tab is ticked, ticks every tab, then goes', async () => {
    selectTabsOnly(['t2']);
    const barR = render(SelectionBar, { tabId: 't1' });
    await tick();
    const bar = screen.getByRole('toolbar', { name: 'Ticked items' });
    expect(shown(bar).map((x) => x.label)).toContain('Select all tabs');
    open({ kind: 'tab', id: 't2' });
    await tick();
    expect(actionIds(screen.getByRole('menu'))).toContain('selecttabs');
    await fireEvent.click(item('Select all tabs'));
    expect(get(liveTabSelection)).toEqual(get(session)!.draft.tabs.map((t) => t.id));
    await tick();
    expect(actionIds(screen.getByRole('toolbar', { name: 'Ticked items' }))).not.toContain('selecttabs');
    barR.unmount();
  });

  it('review M3: Duplicate from the menu on the one ticked tab ticks the copy, as the bar does', async () => {
    selectTabsOnly(['t2']);
    open({ kind: 'tab', id: 't2' });
    await fireEvent.click(item('Duplicate'));
    await tick();
    const copy = get(session)!.draft.tabs[2].id;
    expect(get(liveTabSelection)).toEqual([copy]);
  });

  it('Task 18: Move or copy to… on a tab opens the one dialog for that tab', async () => {
    open({ kind: 'tab', id: 't2' });
    await fireEvent.click(item('Move or copy to…'));
    await tick();
    expect(get(editorDialog)).toEqual({ kind: 'movecopy', ids: [], tabIds: ['t2'] });
  });

  it('Task 34: with a folder among them, the bar and the menu both add Fit to contents after Size, with the same reason', async () => {
    toggleNode('a', false);
    toggleNode('f1', true);
    const barR = render(SelectionBar, { tabId: 't1' });
    await tick();
    const bar = screen.getByRole('toolbar', { name: 'Ticked items' });
    open({ kind: 'node', id: 'f1' });
    await tick();
    const menu = screen.getByRole('menu');
    expect(actionIds(bar)).toEqual([...FOLDER_SELECTION_ACTION_IDS]);
    expect(actionIds(menu)).toEqual([...FOLDER_SELECTION_ACTION_IDS]);
    expect(shown(menu)).toEqual(shown(bar));
    const fit = shown(bar).find((x) => x.id === 'fit')!;
    expect(fit.label).toBe('Fit to contents');
    barR.unmount();
  });

  it('the menu on one item shows the whole list too (no subset), after its own actions', async () => {
    open({ kind: 'node', id: 'a' });
    await tick();
    expect(actionIds(screen.getByRole('menu'))).toEqual([...SELECTION_ACTION_IDS]);
  });

  it('Size opens its choices in the menu; one sets every tile of the group (a ticked folder carries its tiles), one undo step', async () => {
    const h = home();
    (h.tabs[0].items.find((n) => n.id === 'f1') as FolderItem).folder.itemSizing = 'own';
    resetEditor();
    setLayout([h, other()]);
    startSession();
    toggleNode('a', false);
    toggleNode('f1', true);
    const { onClose } = open({ kind: 'node', id: 'a' });
    await fireEvent.click(item('Size'));
    await tick();
    expect(onClose).not.toHaveBeenCalled();
    const menu = screen.getByRole('menu');
    expect(menu).toHaveAccessibleName('Size');
    const names = screen.getAllByRole('menuitem').map((b) => b.textContent!.trim());
    expect(names).toEqual(['Back', 'Small', 'Small+', 'Medium', 'Medium+', 'Large']);
    expect(document.activeElement).toBe(item('Small'));
    // Back (or ArrowLeft) returns to the actions, on Size.
    await fireEvent.keyDown(menu, { key: 'ArrowLeft' });
    await tick();
    expect(document.activeElement).toBe(item('Size'));
    await fireEvent.click(item('Size'));
    await tick();
    const before = draft();
    await fireEvent.click(item('Large'));
    expect(onClose).toHaveBeenCalled();
    expect(nodeIn(draft(), 'a')).toMatchObject({ size: 'large' });
    expect(nodeIn(draft(), 'x')).toMatchObject({ size: 'large' }); // inside the ticked folder (Task 11)
    undo();
    expect(draft()).toBe(before);
  });

  it('Status checks › On turns them on for every link tile of the group, a ticked folder\'s too', async () => {
    toggleNode('b', false);
    toggleNode('f1', true);
    open({ kind: 'node', id: 'b' });
    await fireEvent.click(item('Status checks'));
    await tick();
    expect(screen.getAllByRole('menuitem').map((b) => b.textContent!.trim())).toEqual(['Back', 'On', 'Off']);
    await fireEvent.click(item('On'));
    await waitForDraft(() => (nodeIn(draft(), 'x') as unknown as { link?: { statusCheck?: boolean } }).link?.statusCheck === true);
    expect((nodeIn(draft(), 'b') as unknown as { link: { statusCheck: boolean } }).link.statusCheck).toBe(true);
  });

  it('Make a folder puts the group in a new folder, one undo step', async () => {
    toggleNode('a', false);
    toggleNode('b', true);
    open({ kind: 'node', id: 'b' });
    const before = draft();
    await fireEvent.click(item('Make a folder'));
    await tick();
    const root = draft().tabs[0].items;
    const made = root.find((n) => n.kind === 'folder' && n.name === 'New folder') as FolderItem;
    expect(made.folder.items.map((n) => n.id)).toEqual(['a', 'b']);
    expect(get(selectedNodes).size).toBe(0);
    undo();
    expect(draft().tabs[0].items.map((n) => n.id)).toEqual(before.tabs[0].items.map((n) => n.id));
  });

  it('Make a folder on one item puts just it in a new folder', async () => {
    open({ kind: 'node', id: 'b' });
    await fireEvent.click(item('Make a folder'));
    await tick();
    const made = draft().tabs[0].items.find((n) => n.kind === 'folder' && n.name === 'New folder') as FolderItem;
    expect(made.folder.items.map((n) => n.id)).toEqual(['b']);
  });

  it('while the editor is busy, Size is refused at once with the reason (its choices never open)', async () => {
    const release = holdBusy('Moving to "Other › OT"…')!;
    try {
      const info = vi.spyOn(toast, 'info');
      const { onClose } = open({ kind: 'node', id: 'a' });
      await fireEvent.click(item('Size'));
      expect(onClose).toHaveBeenCalled();
      expect(info).toHaveBeenCalledWith('Moving to "Other › OT"… Wait for it to finish, then try again.');
      info.mockRestore();
    } finally {
      release();
    }
  });
});

async function waitForDraft(ok: () => boolean) {
  for (let i = 0; i < 50 && !ok(); i++) await new Promise((r) => setTimeout(r, 10));
  expect(ok()).toBe(true);
}

describe('NodeContextMenu — Paste says truly where it goes, and is off on the cut items themselves', () => {
  it('after Cut, Paste on a cut item, or on an item inside a cut folder, is off with the reason; on another item it is on', async () => {
    let r = open({ kind: 'node', id: 'f1' });
    await fireEvent.click(item('Cut'));
    r.unmount();
    for (const id of ['f1', 'x']) {
      r = open({ kind: 'node', id });
      const paste = item('Paste');
      expect(paste).toHaveAttribute('aria-disabled', 'true');
      expect(paste).toHaveAttribute('title', PASTE_ON_CUT);
      const info = vi.spyOn(toast, 'info');
      const before = draft();
      await fireEvent.click(paste);
      expect(info).toHaveBeenCalledWith(PASTE_ON_CUT);
      expect(draft()).toBe(before);
      info.mockRestore();
      r.unmount();
    }
    open({ kind: 'node', id: 'a' });
    expect(item('Paste')).not.toHaveAttribute('aria-disabled');
    expect(item('Paste')).toHaveAttribute('title', 'Paste beside "A"');
  });

  it('Paste beside a tile on a tab lands in the nearest free cells to it, not the first free cells of the tab', async () => {
    resetEditor();
    const h = home();
    h.tabs[0].items = [tile('a', { x: 30, y: 20 }), tile('b', { x: 0, y: 0 })];
    setLayout([h, other()]);
    startSession();
    let r = open({ kind: 'node', id: 'b' });
    await fireEvent.click(item('Copy'));
    r.unmount();
    r = open({ kind: 'node', id: 'a' });
    await fireEvent.click(item('Paste'));
    await tick();
    const made = draft().tabs[0].items.filter((n) => n.id !== 'a' && n.id !== 'b');
    expect(made).toHaveLength(1);
    expect(boxOf(made[0] as never)).toMatchObject({ x: 34, y: 20, w: 4, h: 4 }); // right beside A, on its row
    r.unmount();
    // A cut moves the original beside it the same way.
    r = open({ kind: 'node', id: 'b' });
    await fireEvent.click(item('Cut'));
    r.unmount();
    open({ kind: 'node', id: 'a' });
    await fireEvent.click(item('Paste'));
    await tick();
    const b = draft().tabs[0].items.find((n) => n.id === 'b')!;
    const gapX = Math.max(0, b.placement!.x - 34, 30 - (b.placement!.x + 4));
    const gapY = Math.max(0, b.placement!.y - 24, 20 - (b.placement!.y + 4));
    expect(gapX + gapY).toBe(0); // touching A
  });

  it('a clipboard from another dashboard says where it really lands (the end of the tab, or of the folder)', () => {
    const clip = { mode: 'copy' as const, nodes: [tile('z')], sourceDashboardId: 'o' };
    expect(pasteState(clip, 'a')).toEqual({ off: null, hint: 'Paste at the end of the tab "Main"' });
    expect(pasteState(clip, 'x')).toEqual({ off: null, hint: 'Paste at the end of the folder "F1"' });
    expect(pasteState(clip, 'f1')).toEqual({ off: null, hint: 'Paste into "F1"' });
    expect(pasteState(null, 'a').off).toBe('Nothing to paste: copy or cut a tile or folder first.');
  });

  it('Delete names what goes in HOPS words: tiles and folders', () => {
    toggleNode('a', false);
    toggleNode('f1', true);
    open({ kind: 'node', id: 'a' });
    expect(item('Delete 1 tile and 1 folder')).toBeInTheDocument();
  });
});

describe('NodeContextMenu — Make this folder big enough (owner K2; Task 56 fix round 1, M2)', () => {
  it('a folder stored below its smallest open box offers the fix, and it grows the folder (one undo step)', async () => {
    const d = home();
    d.tabs[0].items.push(folder('small', p(14, 2, 1, 1), [tile('s1'), tile('s2'), tile('s3')]));
    resetEditor();
    setLayout([d]);
    startSession();
    open({ kind: 'node', id: 'small' });
    await fireEvent.click(item('Make this folder big enough'));
    const grown = nodeIn(draft()!, 'small') as FolderItem;
    expect(grown.placement!.w).toBeGreaterThan(2);
    expect(get(session)!.undo).toHaveLength(1);
  });

  it('is absent for a folder that is big enough, and for a tile', () => {
    let r = open({ kind: 'node', id: 'f1' });
    expect(screen.queryByRole('menuitem', { name: 'Make this folder big enough' })).toBeNull();
    r.unmount();
    r = open({ kind: 'node', id: 'a' });
    expect(screen.queryByRole('menuitem', { name: 'Make this folder big enough' })).toBeNull();
  });
});

// Task 191 review 2, finding 7: the page keeps room for its scrollbar at the right (scrollbar-gutter: stable), so the
// page (1265 px) is narrower than the window (1280 px): a menu opened near the right edge is held 8 px inside the page.
describe('kept inside the page', () => {
  it('opened near the right edge: ends 8 px inside the page, not the window', async () => {
    const w = window.innerWidth;
    const h = window.innerHeight;
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1280 });
    Object.defineProperty(window, 'innerHeight', { configurable: true, value: 900 });
    const rect = (r: Partial<DOMRect>) => ({ x: 0, y: 0, top: 0, left: 0, right: 0, bottom: 0, width: 0, height: 0, toJSON: () => ({}), ...r }) as DOMRect;
    const proto = HTMLElement.prototype.getBoundingClientRect;
    HTMLElement.prototype.getBoundingClientRect = function (this: HTMLElement) {
      if (this === document.documentElement) return rect({ width: 1265, height: 40 });
      return this.getAttribute('role') === 'menu' ? rect({ width: 200, height: 100 }) : proto.call(this);
    };
    try {
      render(NodeContextMenu, { request: { x: 1250, y: 50, target: { kind: 'node', id: 'a' } }, onClose: vi.fn() });
      await tick();
      await tick();
      expect(screen.getByRole('menu').style.left).toBe(`${1265 - 200 - 8}px`);
    } finally {
      HTMLElement.prototype.getBoundingClientRect = proto;
      Object.defineProperty(window, 'innerWidth', { configurable: true, value: w });
      Object.defineProperty(window, 'innerHeight', { configurable: true, value: h });
    }
  });
});
