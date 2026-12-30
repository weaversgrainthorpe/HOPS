import { describe, it, expect, beforeEach, vi } from 'vitest';
import { boxOf } from '#lib/layout/geometry.ts';

vi.mock('#lib/utils/api.ts', async () => {
  const actual = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
  return { ...actual, getDashboardSettings: vi.fn(), listSettings: vi.fn() };
});
import { getDashboardSettings, listSettings } from '#lib/utils/api.ts';
import { resetStatusBaseCache } from '#lib/stores/statusCheckBase.ts';
import { get } from 'svelte/store';
import {
  describeDelete, deleteSelection, focusFirstItem, makeFolderFromSelection, nearestSurvivors, selectAllIn,
  runSelectionAction, setSizeForSelection, setStatusChecksForSelection, sizeAll, statusAll, selectionActions, type SelectionAction
} from './selectionActions';
import { apply, holdBusy, redo, session, undo } from '#lib/stores/editSession.ts';
import { confirmModalState } from '#lib/stores/confirmModal.ts';
import { liveSelection, selectionNotice, selectedNodes, tickNode, ticking, toggleNode } from '#lib/stores/nodeSelection.ts';
import { render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import SelectionBar from '#lib/components/editor/SelectionBar.svelte';
import { openInPlace, resetOpenInPlaceForTests } from '#lib/stores/openInPlace.ts';
import type { FolderItem } from '#lib/types/layout.ts';
import { folderMinCells } from '#lib/layout/geometry.ts';
import { toast } from '#lib/stores/toast.ts';
import { TreeOpError } from '#lib/editor/treeOps.ts';
import { afterPageFault } from '#lib/utils/reportWhere.ts';
import {
  setLayout, resetEditor, startSession, draft, nodeIn, answerConfirm, folder, tile, p, at } from '#lib/components/editor/editorTestKit.ts';
import type { TreeDashboard, TreeItem, GridBox, TileItem } from '#lib/types/layout.ts';

// One tab: tiles t1..t7 along row 0 (reading order = t1..t7), folder F (holding u1, u2 and
// sub-folder G holding g1) and an empty folder E on the row below.
function dash(): TreeDashboard {
  return { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'd1', name: 'Home', path: '/home', position: 0, revision: 5,
    tabs: [
      { id: 'tab', name: 'Main', stopsStatusChecks: false, items: [
        tile('t3', at(4, 0)), tile('t1', at(0, 0)), tile('t2', at(2, 0)), tile('t4', at(6, 0)),
        tile('t5', at(8, 0)), tile('t6', at(10, 0)), tile('t7', at(12, 0)),
        folder('F', p(0, 2, 8, 6), [tile('u1'), tile('u2'), folder('G', undefined, [tile('g1')])]),
        folder('E', p(10, 2, 4, 4), [])
      ] }
    ]
  };
}

beforeEach(() => {
  resetEditor();
  setLayout([dash()]);
  startSession();
});

describe('describeDelete', () => {
  it('describeDelete names four tiles', () => {
    const r = describeDelete(draft(), ['t4', 't2', 't1', 't3']);
    expect(r.title).toBe('Delete these 4 tiles?');
    expect(r.message).toBe('"T1", "T2", "T3", "T4". You can undo this (Ctrl+Z) until you leave edit mode.');
    expect(r.confirmText).toBe('Delete 4 tiles');
  });

  it('truncates after five with "and N more"', () => {
    const r = describeDelete(draft(), ['t7', 't6', 't5', 't4', 't3', 't2', 't1']);
    expect(r.title).toBe('Delete these 7 tiles?');
    expect(r.message).toMatch(/^"T1", "T2", "T3", "T4", "T5" and 2 more\. /);
  });

  it('counts tiles inside ticked folders', () => {
    const r = describeDelete(draft(), ['t1', 'F', 't2', 't3']);
    expect(r.title).toBe('Delete 3 tiles and 1 folder?');
    expect(r.message).toBe('"T1", "T2", "T3", "F". The folder holds 3 tiles and 1 folder. You can undo this (Ctrl+Z) until you leave edit mode.');
    expect(r.confirmText).toBe('Delete 3 tiles and 1 folder');
    expect(describeDelete(draft(), ['F', 'E']).message).toMatch(/^"F", "E"\. The folders hold 3 tiles and 1 folder\. /);
    expect(describeDelete(draft(), ['E']).message).toMatch(/^The folder is empty\. /);
  });

  it('folder plus its child counts the folder once', () => {
    const r = describeDelete(draft(), ['u1', 'F', 'g1']);
    expect(r.title).toBe('Delete "F"?');
    expect(r.message).toMatch(/^The folder holds 3 tiles and 1 folder\. /);
    expect(r.confirmText).toBe('Delete');
  });

  it('no surviving ids: a TreeOpError, never a "Delete these ?" title', () => {
    expect(() => describeDelete(draft(), ['gone'])).toThrow(/no longer on this dashboard/);
  });

  it('one tile: the question names it, as every delete question does', () => {
    const r = describeDelete(draft(), ['t1']);
    expect(r.title).toBe('Delete "T1"?');
    expect(r.message).toBe('You can undo this (Ctrl+Z) until you leave edit mode.');
  });
});

describe('deleteSelection', () => {
  it('deleteSelection is one undo step and undo restores all', async () => {
    const before = draft();
    const undoLen = get(session)!.undo.length;
    for (const id of ['t1', 'F', 'u1', 't5']) tickNode(id);
    const done = deleteSelection(get(liveSelection));
    expect(get(confirmModalState).options?.title).toBe('Delete 2 tiles and 1 folder?');
    await answerConfirm(true);
    expect(await done).toBe(true);
    for (const id of ['t1', 'F', 'u1', 't5']) expect(nodeIn(draft(), id)).toBeUndefined();
    expect(get(session)!.undo.length).toBe(undoLen + 1);
    expect(get(session)!.lastLabel).toBe('Delete 2 tiles and 1 folder');
    expect(get(liveSelection)).toEqual([]);
    undo();
    expect(draft()).toEqual(before);
    // The Undo brings them back ticked (multi-select on), as a move's Undo does.
    expect([...get(liveSelection)].sort()).toEqual(['F', 't1', 't5'].sort());
    expect(get(ticking)).toBe(true);
  });

  it('only undoing that very change re-ticks them (again after a redo); undoing a later change does not', async () => {
    tickNode('t1');
    tickNode('t2');
    const done = deleteSelection(get(liveSelection));
    await answerConfirm(true);
    expect(await done).toBe(true);
    undo();
    expect(get(liveSelection)).toEqual(['t1', 't2']);
    // Redo, then Undo again: ticked again.
    redo();
    expect(get(liveSelection)).toEqual([]);
    undo();
    expect(get(liveSelection)).toEqual(['t1', 't2']);
    // An unrelated change on top of the restored draft, undone: the selection is left as it is.
    toggleNode('t7', false);
    expect(apply('Rename', (d) => ({ ...d, name: 'Renamed' }))).toBe(true);
    undo();
    expect([...get(selectedNodes)]).toEqual(['t7']);
  });

  it('a single item\'s Delete Undo leaves it unticked (no multi-select for one item)', async () => {
    toggleNode('t1', false);
    const done = deleteSelection(['t1']);
    await answerConfirm(true);
    expect(await done).toBe(true);
    undo();
    expect(get(ticking)).toBe(false);
  });

  it('cancel changes nothing', async () => {
    const before = draft();
    tickNode('t1');
    tickNode('t2');
    const done = deleteSelection(get(liveSelection));
    await answerConfirm(false);
    expect(await done).toBe(false);
    expect(draft()).toBe(before);
    expect(get(session)!.undo.length).toBe(0);
    expect(get(liveSelection)).toEqual(['t1', 't2']);
  });

  it('the delete offers the same guarded Undo in its message as the bar\'s other actions', async () => {
    const before = draft();
    for (const id of ['t1', 'F', 't5']) tickNode(id);
    const done = deleteSelection(get(liveSelection));
    await answerConfirm(true);
    expect(await done).toBe(true);
    const t = get(toast).find((x) => x.action?.label === 'Undo')!;
    // R7 (Task 5.A8c, S3): what went, by name.
    expect(t.message).toBe('Deleted 2 tiles and 1 folder: "T1", "T5" and "F".');
    t.action!.onClick();
    expect(draft()).toEqual(before);
  });

  it('its Undo is refused, saying so, once another change came after it', async () => {
    tickNode('t1');
    const done = deleteSelection(get(liveSelection));
    await answerConfirm(true);
    expect(await done).toBe(true);
    const t = get(toast).find((x) => x.action?.label === 'Undo')!;
    expect(t.message).toBe('Deleted "T1".');
    expect(apply('later', (d) => ({ ...d, name: 'Later' }))).toBe(true);
    const after = draft();
    const info = vi.spyOn(toast, 'info');
    t.action!.onClick();
    expect(draft()).toBe(after);
    expect(info).toHaveBeenCalledWith(expect.stringMatching(/already undone, or other changes came after it/));
  });

  it('while the editor is busy (a move on its way) it says so at once: no confirm is asked first', async () => {
    tickNode('t1');
    tickNode('t2');
    const release = holdBusy('Moving to \u2018Lab \u203a Main\u2019\u2026')!;
    const info = vi.spyOn(toast, 'info');
    try {
      expect(await deleteSelection(get(liveSelection))).toBe(false);
    } finally {
      release();
    }
    expect(get(confirmModalState).isOpen).toBe(false);
    expect(info).toHaveBeenCalledWith('Moving to \u2018Lab \u203a Main\u2019\u2026 Wait for it to finish, then try again.');
    expect(nodeIn(draft(), 't1')).toBeDefined();
  });

  it('items that no longer exist are said in a toast, with no confirm', async () => {
    const errors: string[] = [];
    const unsub = toast.subscribe((list) => {
      for (const t of list as unknown as { type: string; message: string }[]) if (t.type === 'error') errors.push(t.message);
    });
    expect(await deleteSelection(['gone'])).toBe(false);
    unsub();
    expect(get(confirmModalState).isOpen).toBe(false);
    expect(errors.join(' ')).toMatch(/no longer on this dashboard/);
  });
});

describe('focus after the bar closes', () => {
  it('nearestSurvivors: after the first deleted item in reading order, then before it; never inside a deleted folder', () => {
    expect(nearestSurvivors(draft(), ['t2', 't3'])).toEqual(['t4', 't5', 't6', 't7', 'F', 'u1', 'u2', 'G', 'g1', 'E', 't1']);
    expect(nearestSurvivors(draft(), ['F', 'E'])).toEqual(['t7', 't6', 't5', 't4', 't3', 't2', 't1']);
    expect(nearestSurvivors(draft(), ['gone'])).toEqual([]);
  });

  /** A stand-in edit canvas: each id an item with its own tick box (F holds u1's). */
  function canvas(ids: string[]): HTMLElement {
    const panel = document.createElement('div');
    panel.className = 'canvas-panel editing';
    for (const id of ids) {
      const host = document.createElement('div');
      host.dataset.nodeId = id;
      const box = document.createElement('button');
      box.setAttribute('data-tick-box', '');
      host.appendChild(box);
      panel.appendChild(host);
    }
    document.body.appendChild(panel);
    return panel;
  }
  const boxOf = (id: string) => document.querySelector(`[data-node-id="${id}"] > [data-tick-box]`);

  it('focusFirstItem focuses the first drawn item\'s own tick box', async () => {
    const panel = canvas(['t4', 't5']);
    expect(await focusFirstItem(['gone', 't4', 't5'])).toBe(boxOf('t4'));
    expect(document.activeElement).toBe(boxOf('t4'));
    panel.remove();
  });

  it('no item left to focus: the edit canvas takes focus, not the page body', async () => {
    const panel = canvas([]);
    expect(await focusFirstItem(['gone'])).toBe(panel);
    expect(document.activeElement).toBe(panel);
    expect(panel.getAttribute('tabindex')).toBe('-1');
    panel.remove();
  });

  it('after a Delete, focus goes to the item that took the deleted ones\' place', async () => {
    const panel = canvas(['t1', 't2', 't3', 't4']);
    tickNode('t2');
    tickNode('t3');
    const done = deleteSelection(get(liveSelection));
    await answerConfirm(true);
    expect(await done).toBe(true);
    // The fake canvas isn't redrawn: t2/t3 are still in it, but the next survivor in order is t4.
    await new Promise((r) => setTimeout(r, 0));
    expect(document.activeElement).toBe(boxOf('t4'));
    panel.remove();
  });

  it('onDeleted (a dialog closing, its trap restoring focus) runs first; focus then goes to the survivor', async () => {
    const panel = canvas(['t1', 't2', 't3']);
    const order: string[] = [];
    const done = deleteSelection(['t2'], {
      onDeleted: () => {
        order.push('onDeleted');
        (boxOf('t1') as HTMLElement).focus(); // what a focus trap's restore does on close
      }
    });
    await answerConfirm(true);
    expect(await done).toBe(true);
    order.push('returned');
    await new Promise((r) => setTimeout(r, 0));
    expect(order).toEqual(['onDeleted', 'returned']);
    expect(document.activeElement).toBe(boxOf('t3'));
    panel.remove();
  });

  it('onDeleted is not called when the delete is cancelled', async () => {
    let called = false;
    const done = deleteSelection(['t2'], { onDeleted: () => (called = true) });
    await answerConfirm(false);
    expect(await done).toBe(false);
    expect(called).toBe(false);
  });
});

describe('makeFolderFromSelection', () => {
  type T = { type: string; message: string; action?: { label: string; onClick: () => void } };
  function toasts(): { list: T[]; stop: () => void } {
    const list: T[] = [];
    const seen = new Set<string>();
    const stop = toast.subscribe((all) => {
      for (const t of all as unknown as (T & { id: string })[]) if (!seen.has(t.id)) { seen.add(t.id); list.push(t); }
    });
    return { list, stop };
  }
  const rootIds = () => draft().tabs[0].items.map((n) => n.id);

  it('make folder is one undo step', () => {
    const before = draft();
    for (const id of ['t3', 't1', 'u1']) tickNode(id);
    const id = makeFolderFromSelection(get(liveSelection));
    expect(id).toBeTruthy();
    const f = nodeIn(draft(), id!) as FolderItem;
    expect(f).toMatchObject({ kind: 'folder', name: 'New folder' });
    // In reading order: t1, t3, then u1 (inside F, on the row below).
    expect(f.folder.items.map((n) => n.id)).toEqual(['t1', 't3', 'u1']);
    expect(get(session)!.undo.length).toBe(1);
    expect(get(session)!.lastLabel).toBe('Make a folder');
    undo();
    expect(draft()).toEqual(before);
    // The Undo brings them back ticked (multi-select on), as a move's Undo does.
    expect(get(liveSelection)).toEqual(['t1', 't3', 'u1']);
    expect(get(ticking)).toBe(true);
  });

  it('selection clears', () => {
    tickNode('t1');
    tickNode('t2');
    expect(makeFolderFromSelection(get(liveSelection))).toBeTruthy();
    expect(get(liveSelection)).toEqual([]);
  });

  it('toast offers Undo', () => {
    const before = draft();
    const t = toasts();
    for (const id of ['t1', 't2', 'F']) tickNode(id);
    const id = makeFolderFromSelection(get(liveSelection));
    t.stop();
    const made = t.list.find((x) => x.type === 'success');
    expect(made?.message).toBe('Made a folder with 2 tiles and 1 folder.');
    expect(made?.action?.label).toBe('Undo');
    expect(rootIds()).toContain(id);
    made!.action!.onClick();
    expect(draft()).toEqual(before);
  });

  it('the toast says "N tiles" for tiles only', () => {
    const t = toasts();
    for (const id of ['t1', 't2', 't3']) tickNode(id);
    makeFolderFromSelection(get(liveSelection));
    t.stop();
    expect(t.list.find((x) => x.type === 'success')?.message).toBe('Made a folder with 3 tiles.');
  });

  it('the toast\'s Undo never undoes a later change', () => {
    const t = toasts();
    tickNode('t1');
    const id = makeFolderFromSelection(get(liveSelection));
    expect(apply('Other', (d) => ({ ...d, name: 'Renamed' }))).toBe(true);
    t.list.find((x) => x.type === 'success')!.action!.onClick();
    t.stop();
    expect(draft().name).toBe('Renamed');
    expect(nodeIn(draft(), id!)).toBeTruthy();
    expect(t.list.some((x) => x.type === 'info' && /already undone, or other changes came after it/.test(x.message))).toBe(true);
  });

  it('the toast\'s Undo never undoes a later change made after a Ctrl+Z', () => {
    const t = toasts();
    tickNode('t1');
    const id = makeFolderFromSelection(get(liveSelection));
    undo(); // the folder is gone; the undo stack's top is the same draft object again after the next change
    expect(nodeIn(draft(), id!)).toBeUndefined();
    expect(apply('Other', (d) => ({ ...d, name: 'Renamed' }))).toBe(true);
    t.list.find((x) => x.type === 'success')!.action!.onClick();
    t.stop();
    expect(draft().name).toBe('Renamed');
    expect(t.list.some((x) => x.type === 'info' && /already undone, or other changes came after it/.test(x.message))).toBe(true);
  });

  it('a folder landing on a tab other than the one viewed: the toast names that tab', () => {
    const t = toasts();
    tickNode('t1');
    tickNode('t2');
    makeFolderFromSelection(get(liveSelection), { viewedTabId: 'other-tab' });
    tickNode('t3');
    makeFolderFromSelection(get(liveSelection), { viewedTabId: 'tab' });
    t.stop();
    expect(t.list.filter((x) => x.type === 'success').map((x) => x.message)).toEqual([
      'Made a folder with 2 tiles on the "Main" tab.',
      'Made a folder with 1 tile.'
    ]);
  });

  it('an unnamed tab the folder lands on: "on another tab", not a made-up name in quotes', () => {
    expect(apply('Unname', (d) => ({ ...d, tabs: d.tabs.map((t) => ({ ...t, name: '' })) }))).toBe(true);
    const t = toasts();
    tickNode('t1');
    makeFolderFromSelection(get(liveSelection), { viewedTabId: 'other-tab' });
    t.stop();
    expect(t.list.find((x) => x.type === 'success')?.message).toBe('Made a folder with 1 tile on another tab.');
  });

  it('a refusal is toasted with its reason; nothing changes and the selection stays', () => {
    const before = draft();
    const t = toasts();
    expect(makeFolderFromSelection([])).toBeNull();
    expect(makeFolderFromSelection(['gone'])).toBeNull();
    t.stop();
    const errors = t.list.filter((x) => x.type === 'error').map((x) => x.message);
    expect(errors).toEqual(['Nothing is selected, so there is nothing to put in a folder.', 'Those tiles and folders are no longer on this dashboard.']);
    expect(draft()).toBe(before);
  });
});

type Toast = { type: string; message: string; action?: { label: string; onClick: () => void } };
function collectToasts(): { list: Toast[]; stop: () => void } {
  const list: Toast[] = [];
  const seen = new Set<string>();
  const stop = toast.subscribe((all) => {
    for (const t of all as unknown as (Toast & { id: string })[]) if (!seen.has(t.id)) { seen.add(t.id); list.push(t); }
  });
  return { list, stop };
}

/** No two placed items on the first tab share a cell. */
function overlaps(d: TreeDashboard): string[] {
  const placed = d.tabs[0].items.filter((n) => n.placement) as (TreeItem & { placement: GridBox })[];
  const out: string[] = [];
  for (let i = 0; i < placed.length; i++) {
    for (let j = i + 1; j < placed.length; j++) {
      const a = placed[i].placement, b = placed[j].placement;
      if (a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h) out.push(`${placed[i].id}/${placed[j].id}`);
    }
  }
  return out;
}

describe('Size for the selection', () => {
  it('sizeAll: folders keep their own size and are counted, with the folders inside them', () => {
    const before = draft();
    const r = sizeAll(before, ['F', 't1', 'E', 't2'], 'small');
    expect(r.sized).toBe(2);
    // F, G inside it, and E. F and G use one size for all, so u1, u2 and g1 stay as they are.
    expect(r.skippedFolders).toBe(3);
    expect(r.skippedOneSize).toBe(3);
    expect(nodeIn(r.dashboard, 't1')).toMatchObject({ size: 'small', placement: { x: 0, y: 0 } }); // a tile's place is its corner
    expect(nodeIn(r.dashboard, 't2')).toMatchObject({ size: 'small', placement: { x: 4, y: 0 } });
    // The folders (and, as they use one size for all, what they hold) are left as they were.
    expect(nodeIn(r.dashboard, 'F')).toEqual(nodeIn(before, 'F'));
    expect(nodeIn(r.dashboard, 'E')).toEqual(nodeIn(before, 'E'));
    // Pure: the draft is untouched.
    expect(draft()).toBe(before);
  });

  it('pushes neighbours without overlap', () => {
    const r = sizeAll(draft(), ['t1', 't2', 't3'], 'large');
    expect(r.sized).toBe(3);
    for (const id of ['t1', 't2', 't3']) {
      const n = nodeIn(r.dashboard, id) as TreeItem & { placement: GridBox };
      expect(n.size).toBe('large');
      expect([boxOf(n as never).w, boxOf(n as never).h]).toEqual([8, 8]);
    }
    expect(overlaps(r.dashboard)).toEqual([]);
  });

  it('a tile inside an own-size folder takes the size, and its folder grows to fit when it must', () => {
    const own = draft();
    expect(apply('Own sizes', (d) => ({ ...d, tabs: d.tabs.map((t) => ({ ...t, items: t.items.map((n) =>
      n.id === 'F' && n.kind === 'folder' ? ({ ...n, folder: { ...n.folder, itemSizing: 'own' } } as TreeItem) : n) })) }))).toBe(true);
    expect(draft()).not.toBe(own);
    const before = nodeIn(draft(), 'F') as TreeItem & { placement: GridBox };
    const r = sizeAll(draft(), ['u1'], 'large');
    expect(r).toMatchObject({ sized: 1, skippedOneSize: 0 });
    expect(nodeIn(r.dashboard, 'u1')).toMatchObject({ size: 'large' });
    expect((nodeIn(r.dashboard, 'F') as TreeItem & { placement: GridBox }).placement.w).toBeGreaterThanOrEqual(before.placement.w);
    expect(overlaps(r.dashboard)).toEqual([]);
  });

  it('tiles in a one-size folder are skipped and named in the toast', () => {
    const r = sizeAll(draft(), ['u1', 'u2', 't1'], 'large');
    expect(r).toMatchObject({ sized: 1, skippedFolders: 0, skippedOneSize: 2 });
    expect(nodeIn(r.dashboard, 'u1')).toMatchObject({ size: 'medium' });
    const t = collectToasts();
    expect(setSizeForSelection(['u1', 'u2', 't1', 'E'], 'large')).toBe(true);
    t.stop();
    expect(t.list.find((x) => x.type === 'success')?.message).toBe(
      'Size set for 1 tile; 1 folder keeps its own size. 2 tiles are in folders that use one size for all, so they stay as they are.'
    );
  });

  it('every tile in a one-size folder: refused with that reason, no undo step', () => {
    const before = draft();
    const t = collectToasts();
    expect(setSizeForSelection(['u1', 'u2'], 'small')).toBe(false);
    t.stop();
    expect(draft()).toBe(before);
    expect(get(session)!.undo.length).toBe(0);
    expect(t.list.map((x) => [x.type, x.message])).toEqual([
      ['error', '2 tiles are in folders that use one size for all, so they stay as they are: nothing was changed.']
    ]);
  });

  it('one undo step', () => {
    const before = draft();
    const t = collectToasts();
    for (const id of ['t2', 'F', 't1']) tickNode(id);
    expect(setSizeForSelection(get(liveSelection), 'large')).toBe(true);
    t.stop();
    expect(get(session)!.undo.length).toBe(1);
    expect(get(session)!.lastLabel).toBe('Set size');
    expect(nodeIn(draft(), 't1')).toMatchObject({ size: 'large' });
    expect(nodeIn(draft(), 't2')).toMatchObject({ size: 'large' });
    const ok = t.list.find((x) => x.type === 'success');
    expect(ok?.message).toBe(
      'Size set for 2 tiles; 2 folders keep their own size. 3 tiles are in folders that use one size for all, so they stay as they are.'
    );
    expect(ok?.action?.label).toBe('Undo');
    // The selection stays, for another action.
    expect(get(liveSelection)).toEqual(['t2', 'F', 't1']);
    undo();
    expect(draft()).toEqual(before);
  });

  it('tiles in a narrow folder take the size: the folder grows to its new minimum, in one undo step (never refused for room)', () => {
    const narrow: TreeDashboard = { ...dash(), tabs: [{ id: 'tab', name: 'Main', stopsStatusChecks: false, items: [
      folder('N', { x: 0, y: 0, w: 2, h: 2 }, [tile('n1', undefined, { size: 'small' }), tile('n2', undefined, { size: 'small' })],
        { folder: { itemSizing: 'own' } }),
      tile('t1', { x: 0, y: 2 })
    ] }] };
    resetEditor();
    setLayout([narrow]);
    startSession();
    const t = collectToasts();
    expect(setSizeForSelection(['n1', 'n2'], 'large')).toBe(true);
    t.stop();
    expect(t.list.filter((x) => x.type === 'error')).toEqual([]);
    expect(nodeIn(draft(), 'n1')).toMatchObject({ size: 'large' });
    expect(nodeIn(draft(), 'n2')).toMatchObject({ size: 'large' });
    const n = nodeIn(draft(), 'N') as FolderItem;
    expect(boxOf(n as never)).toEqual({ x: 0, y: 0, ...folderMinCells(n) });
    const below = nodeIn(draft(), 't1')!.placement!;
    expect(below.x >= n.placement!.w || below.y >= n.placement!.h).toBe(true); // pushed clear of the grown box
    expect(get(session)!.undo.length).toBe(1);
  });

  it('only folders with no tiles in them: refused with the reason, no undo step', () => {
    const before = draft();
    const t = collectToasts();
    expect(setSizeForSelection(['E'], 'small')).toBe(false);
    // F's tiles are all in folders that use one size for all: that is the reason given.
    expect(setSizeForSelection(['F', 'E'], 'small')).toBe(false);
    t.stop();
    expect(draft()).toBe(before);
    expect(get(session)!.undo.length).toBe(0);
    expect(t.list.map((x) => [x.type, x.message])).toEqual([
      ['error', "Size sets the size of tiles, and the selection has a folder with no tiles in it: nothing was changed. To change a folder's own size, right-click it, choose Edit… and change Size when minimised."],
      ['error', '3 tiles are in folders that use one size for all, so they stay as they are: nothing was changed.']
    ]);
  });

  // With several ticked, a right-click gives the menu for all of them, which has no Edit….
  it('several folders with no tiles in them: says to untick the others first (R27-3)', () => {
    expect(apply('Another empty folder', (d) => ({ ...d, tabs: d.tabs.map((t, i) => (i === 0 ? { ...t, items: [...t.items, folder('E2', p(30, 30, 6, 8), [])] } : t)) }))).toBe(true);
    const t = collectToasts();
    expect(setSizeForSelection(['E', 'E2'], 'small')).toBe(false);
    t.stop();
    expect(t.list.map((x) => [x.type, x.message])).toEqual([
      ['error', "Size sets the size of tiles, and the selection has 2 folders with no tiles in them: nothing was changed. To change a folder's own size, untick the others, right-click it, choose Edit… and change Size when minimised."]
    ]);
  });

  /** F and G inside it each at their own size, so the tiles inside them show the size they are given. */
  function ownSizes(): void {
    const own = (n: TreeItem): TreeItem =>
      n.kind === 'folder' ? ({ ...n, folder: { ...n.folder, itemSizing: 'own', items: n.folder.items.map(own) } } as TreeItem) : n;
    expect(apply('Own sizes', (d) => ({ ...d, tabs: d.tabs.map((t) => ({ ...t, items: t.items.map(own) })) }))).toBe(true);
  }

  it('Size reaches tiles inside a ticked folder, at any depth', () => {
    ownSizes();
    const before = draft();
    const r = sizeAll(before, ['F'], 'small');
    expect(r).toMatchObject({ sized: 3, skippedFolders: 2, skippedOneSize: 0 });
    for (const id of ['u1', 'u2', 'g1']) expect(nodeIn(r.dashboard, id)).toMatchObject({ size: 'small' });
    // The folders' own size is left alone.
    expect(nodeIn(r.dashboard, 'F')).toMatchObject({ size: 'medium' });
    expect(nodeIn(r.dashboard, 'G')).toMatchObject({ size: 'medium' });

    const t = collectToasts();
    expect(setSizeForSelection(['F'], 'small')).toBe(true);
    t.stop();
    expect(t.list.find((x) => x.type === 'success')?.message).toBe('Size set for 3 tiles; 2 folders keep their own size.');
    for (const id of ['u1', 'u2', 'g1']) expect(nodeIn(draft(), id)).toMatchObject({ size: 'small' });
  });

  it('tiles already at that size: said, and no empty undo step', () => {
    const t = collectToasts();
    expect(setSizeForSelection(['t1', 't2'], 'medium')).toBe(true);
    t.stop();
    expect(get(session)!.undo.length).toBe(0);
    expect(t.list.map((x) => [x.type, x.message])).toEqual([['info', 'All 2 tiles are already Medium.']]);
  });
});

describe('Status checks for the selection', () => {
  const rules = { url: 'http://x.test', statusCheck: false, timeoutSeconds: 5, upCodes: [{ from: 200, to: 299 }], mustContain: 'ok' };
  function withKinds(extra: { gateOff?: boolean } = {}): TreeDashboard {
    const d = dash();
    d.tabs[0].items = d.tabs[0].items.map((n) => {
      if (n.id === 't1') return { ...n, link: rules } as unknown as TreeItem;
      if (n.id === 't3') return { ...n, kind: 'note', link: undefined } as unknown as TreeItem;
      if (n.id === 't4') return { ...n, kind: 'script', link: undefined } as unknown as TreeItem;
      if (n.id === 't5') return { ...n, link: { statusCheck: false } } as unknown as TreeItem;
      if (n.id === 'F' && n.kind === 'folder' && extra.gateOff) return { ...n, folder: { ...n.folder, stopsStatusChecks: true } } as unknown as TreeItem;
      return n;
    });
    return d;
  }
  const globalIs = (v: string) => {
    vi.mocked(getDashboardSettings).mockResolvedValue({ overrides: { statusChecksEnabled: null }, revision: 1 } as never);
    vi.mocked(listSettings).mockResolvedValue({ settings: [{ key: 'status.checks_enabled', value: v }] } as never);
  };
  beforeEach(() => {
    resetEditor();
    setLayout([withKinds()]);
    startSession();
    resetStatusBaseCache();
    vi.mocked(getDashboardSettings).mockReset();
    vi.mocked(listSettings).mockReset();
    globalIs('true');
  });

  it('status On keeps existing rules fields', () => {
    const r = statusAll(draft(), ['t1', 't2'], true);
    expect(r.set).toBe(2);
    expect((nodeIn(r.dashboard, 't1') as TileItem).link).toEqual({ ...rules, statusCheck: true });
    expect((nodeIn(r.dashboard, 't2') as TileItem).link).toEqual({ url: 'http://x.test', statusCheck: true });
    const off = statusAll(r.dashboard, ['t1'], false);
    expect((nodeIn(off.dashboard, 't1') as TileItem).link).toEqual(rules);
  });

  it('note and remote script tiles are skipped with count', async () => {
    const r = statusAll(draft(), ['t2', 't3', 't4', 't5', 'F', 't6'], true);
    // t2, t6, and u1, u2, g1 inside the ticked folder F.
    expect(r.set).toBe(5);
    expect(r.skipped).toEqual({ folders: 0, notLink: 3 });
    for (const id of ['t3', 't4', 't5']) expect((nodeIn(r.dashboard, id) as TileItem).link?.statusCheck ?? false).toBe(false);

    const t = collectToasts();
    expect(await setStatusChecksForSelection(['t2', 't3', 't4', 't5', 'F', 't6'], true)).toBe(true);
    t.stop();
    expect(get(session)!.undo.length).toBe(1);
    expect(get(session)!.lastLabel).toBe('Status checks on');
    const ok = t.list.find((x) => x.type === 'success');
    expect(ok?.message).toBe('Status checks on for 5 tiles; skipped 3 tiles without a link.');
    expect(ok?.action?.label).toBe('Undo');
  });

  // Task 5.B1b, U5: the menu and the bar don't offer what the ticked tiles can't have.
  it('Status checks is offered only when a tile with a link is among them, or inside a folder among them', () => {
    const offered = (ids: string[]) => selectionActions({ ids, anchor: null, clipboard: null }).some((a) => a.id === 'status');
    for (const ids of [['t4'], ['t3'], ['t5'], ['E'], ['t3', 't4', 'E']]) expect(offered(ids), ids.join()).toBe(false);
    for (const ids of [['t2'], ['F'], ['t4', 't2']]) expect(offered(ids), ids.join()).toBe(true);
  });

  it('all skipped → refused, no undo step', async () => {
    const before = draft();
    const t = collectToasts();
    expect(await setStatusChecksForSelection(['t3', 'E'], true)).toBe(false);
    t.stop();
    expect(draft()).toBe(before);
    expect(get(session)!.undo.length).toBe(0);
    expect(t.list.map((x) => [x.type, x.message])).toEqual([
      ['error', 'Status checks are only for tiles with a link, and the selection has none (1 empty folder and 1 tile without a link): nothing was changed.']
    ]);
  });

  const checkOf = (d: TreeDashboard, id: string) => (nodeIn(d, id) as TileItem).link;

  it('Status checks On reaches tiles inside a ticked folder, at any depth', async () => {
    const before = draft();
    const r = statusAll(before, ['F'], true);
    expect(r.set).toBe(3);
    for (const id of ['u1', 'u2', 'g1']) expect(checkOf(r.dashboard, id)?.statusCheck).toBe(true);
    // The folders' own Enabled/Disabled is left alone.
    expect((nodeIn(r.dashboard, 'F') as FolderItem).folder.stopsStatusChecks).toBe(false);

    const t = collectToasts();
    expect(await setStatusChecksForSelection(['F', 't2'], true)).toBe(true);
    t.stop();
    expect(get(session)!.undo.length).toBe(1);
    for (const id of ['t2', 'u1', 'u2', 'g1']) expect(checkOf(draft(), id)?.statusCheck).toBe(true);
    expect(t.list.find((x) => x.type === 'success')?.message).toBe('Status checks on for 4 tiles.');
  });

  it('Status checks Off reaches tiles inside a ticked folder, at any depth', async () => {
    expect(await setStatusChecksForSelection(['F'], true)).toBe(true);
    const t = collectToasts();
    expect(await setStatusChecksForSelection(['F'], false)).toBe(true);
    t.stop();
    for (const id of ['u1', 'u2', 'g1']) expect(checkOf(draft(), id)?.statusCheck).toBe(false);
    expect(t.list.filter((x) => x.type === 'success').at(-1)?.message).toBe('Status checks off for 3 tiles.');
  });

  it('a tile ticked both itself and through its folder is changed once', async () => {
    // u1 and g1 are ticked themselves and inside the ticked folder F (g1 through G too).
    const r = statusAll(draft(), ['u1', 'F', 'g1', 'G'], true);
    expect(r.set).toBe(3);
    expect(r.tiles).toHaveLength(3);
    const t = collectToasts();
    expect(await setStatusChecksForSelection(['u1', 'F', 'g1', 'G'], true)).toBe(true);
    t.stop();
    expect(t.list.find((x) => x.type === 'success')?.message).toBe('Status checks on for 3 tiles.');

    // Size: each tile once, so a tile is placed and its folder grown once, never twice.
    expect(apply('Own sizes', (d) => ({ ...d, tabs: d.tabs.map((tb) => ({ ...tb, items: tb.items.map((n) =>
      n.id === 'F' ? ({ ...n, folder: { ...(n as FolderItem).folder, itemSizing: 'own', items: (n as FolderItem).folder.items.map((c) =>
        c.id === 'G' ? ({ ...c, folder: { ...(c as FolderItem).folder, itemSizing: 'own' } } as TreeItem) : c) } } as TreeItem) : n) })) }))).toBe(true);
    const s = sizeAll(draft(), ['u1', 'F', 'g1', 'G'], 'small');
    expect(s).toMatchObject({ sized: 3, skippedFolders: 2 });
  });

  it('one undo step for Off, and Undo restores every tile', async () => {
    expect(await setStatusChecksForSelection(['t1', 't2', 't6'], true)).toBe(true);
    const before = draft();
    const t = collectToasts();
    expect(await setStatusChecksForSelection(['t1', 't2', 't6'], false)).toBe(true);
    t.stop();
    expect(get(session)!.undo.length).toBe(2);
    expect(get(session)!.lastLabel).toBe('Status checks off');
    expect((nodeIn(draft(), 't1') as TileItem).link).toEqual(rules);
    expect(t.list.filter((x) => x.type === 'success').at(-1)?.message).toBe('Status checks off for 3 tiles.');
    undo();
    expect(draft()).toEqual(before);
  });

  it('Off on tiles that never had a check, or are already off: nothing written, no undo step, said', async () => {
    const before = draft();
    const t = collectToasts();
    // t1, t2 and t6 store statusCheck false: all are already Off.
    expect(await setStatusChecksForSelection(['t1', 't2', 't6'], false)).toBe(true);
    t.stop();
    expect(draft()).toBe(before);
    expect(get(session)!.undo.length).toBe(0);
    expect(t.list.map((x) => [x.type, x.message])).toEqual([['info', 'Status checks were already off for 3 tiles.']]);
  });

  it('On for a tile already On: left exactly as it is', () => {
    expect(apply('On', (d) => ({ ...d, tabs: d.tabs.map((tb) => ({ ...tb, items: tb.items.map((n) =>
      n.id === 't2' ? ({ ...n, link: { url: 'http://x.test', statusCheck: true, mustContain: 'ok' } } as unknown as TreeItem) : n) })) }))).toBe(true);
    const r = statusAll(draft(), ['t2'], true);
    expect(r.set).toBe(1);
    expect(r.dashboard).toBe(draft());
  });

  it('when status checks are off for the whole of HOPS, the toast says so', async () => {
    globalIs('false');
    const t = collectToasts();
    expect(await setStatusChecksForSelection(['t2', 't6'], true)).toBe(true);
    t.stop();
    expect(t.list.find((x) => x.type === 'success')?.message).toBe(
      'Status checks on for 2 tiles. Status checks are off for the whole of HOPS in Settings › Global settings, so none of them are checked.'
    );
    resetStatusBaseCache();
  });

  it('On chosen before the global setting comes back: the change is made at once, and the toast waits for the answer', async () => {
    let answer!: (v: unknown) => void;
    vi.mocked(listSettings).mockReturnValue(new Promise((r) => (answer = r)) as never);
    const t = collectToasts();
    const done = setStatusChecksForSelection(['t2'], true);
    // Made straight away: one undo step, before the answer.
    expect(get(session)!.undo.length).toBe(1);
    expect((nodeIn(draft(), 't2') as TileItem).link?.statusCheck).toBe(true);
    expect(t.list.filter((x) => x.type === 'success')).toEqual([]);
    answer({ settings: [{ key: 'status.checks_enabled', value: 'false' }] });
    expect(await done).toBe(true);
    t.stop();
    expect(t.list.find((x) => x.type === 'success')?.message).toBe(
      'Status checks on for 1 tile. Status checks are off for the whole of HOPS in Settings › Global settings, so it is not checked.'
    );
  });

  it('no answer about the global setting in time: the toast says it couldn\'t tell', async () => {
    vi.mocked(listSettings).mockReturnValue(new Promise(() => {}) as never);
    const t = collectToasts();
    expect(await setStatusChecksForSelection(['t2'], true, 20)).toBe(true);
    t.stop();
    expect(t.list.find((x) => x.type === 'success')?.message).toBe(
      'Status checks on for 1 tile. Couldn\'t tell whether status checks are on for the whole of HOPS (no answer from the server).'
    );
  });

  it('when it couldn\'t be told whether status checks are on for the whole of HOPS, the toast says so', async () => {
    vi.mocked(getDashboardSettings).mockRejectedValue(new Error('offline'));
    const t = collectToasts();
    expect(await setStatusChecksForSelection(['t2'], true)).toBe(true);
    t.stop();
    expect(t.list.find((x) => x.type === 'success')?.message).toBe(
      'Status checks on for 1 tile. Couldn\'t tell whether status checks are on for the whole of HOPS (offline).'
    );
    resetStatusBaseCache();
  });

  it('On for a tile a Disabled folder stops: the toast says it stays unchecked', async () => {
    resetEditor();
    setLayout([withKinds({ gateOff: true })]);
    startSession();
    const t = collectToasts();
    expect(await setStatusChecksForSelection(['u1', 't2'], true)).toBe(true);
    t.stop();
    expect(t.list.find((x) => x.type === 'success')?.message).toBe(
      'Status checks on for 2 tiles. 1 of them stay unchecked: status checks are off for their folder, tab or dashboard.'
    );
  });

  it('On for a ticked Disabled folder: the tiles inside it are counted as staying unchecked', async () => {
    resetEditor();
    setLayout([withKinds({ gateOff: true })]);
    startSession();
    const t = collectToasts();
    expect(await setStatusChecksForSelection(['F', 't2'], true)).toBe(true);
    t.stop();
    expect(t.list.find((x) => x.type === 'success')?.message).toBe(
      'Status checks on for 4 tiles. 3 of them stay unchecked: status checks are off for their folder, tab or dashboard.'
    );
  });
});

describe('selectAllIn', () => {
  const toasts = () => get(toast).map((t) => t.message);

  it('selects direct children only, not grandchildren', () => {
    expect(selectAllIn({ tabId: 'tab', folderId: 'F' })).toBe(3);
    expect(get(liveSelection)).toEqual(['u1', 'u2', 'G']); // never g1, inside G
    expect(get(ticking)).toBe(true);
  });

  it('a tab: its own items in reading order, never what its folders hold', () => {
    expect(selectAllIn({ tabId: 'tab' })).toBe(9);
    expect(get(liveSelection)).toEqual(['t1', 't2', 't3', 't4', 't5', 't6', 't7', 'F', 'E']);
  });

  it('replaces the selection that was there', () => {
    tickNode('t1');
    selectAllIn({ tabId: 'tab', folderId: 'G' });
    expect([...get(selectedNodes)]).toEqual(['g1']);
  });

  it('empty folder: says nothing to select, returns 0 and leaves the selection as it was', () => {
    toggleNode('t1', false);
    expect(selectAllIn({ tabId: 'tab', folderId: 'E' })).toBe(0);
    expect(toasts()).toContain('Nothing to select in "E": the folder is empty.');
    expect([...get(selectedNodes)]).toEqual(['t1']);
    expect(get(ticking)).toBe(false);
  });

  it('a folder or tab that no longer exists, or not editing: said, never a silent no-op', () => {
    expect(selectAllIn({ tabId: 'tab', folderId: 'gone' })).toBe(0);
    expect(toasts()).toContain('That folder no longer exists.');
    resetEditor();
    expect(selectAllIn({ tabId: 'tab' })).toBe(0);
    expect(toasts()).toContain('Not editing: click the pencil (Enter edit mode) in the top bar first.');
  });

  it('a folder whose contents are all drawn: no note', () => {
    selectAllIn({ tabId: 'tab', folderId: 'F' }); // no canvas to read: nothing claimed
    expect(get(selectionNotice)).toBeNull();
    expect(get(toast)).toHaveLength(0);
  });

  it('inside a minimised folder: says none of them are shown, in a toast and to the bar', () => {
    const d = dash();
    (d.tabs[0].items[7] as FolderItem).folder.open = false;
    resetEditor();
    setLayout([d]);
    startSession();
    expect(selectAllIn({ tabId: 'tab', folderId: 'F' })).toBe(3);
    const note = 'Ticked 2 tiles and 1 folder in "F"; they aren\'t shown (inside a minimised folder).';
    expect(toasts()).toContain(note);
    expect(get(selectionNotice)).toBe(note);
    // A sub-folder of a minimised folder: the same reason.
    expect(selectAllIn({ tabId: 'tab', folderId: 'G' })).toBe(1);
    expect(toasts()).toContain('Ticked 1 tile in "G"; it isn\'t shown (inside a minimised folder).');
  });

  it('a sub-folder not open in place: says so; open in place: nothing to say', () => {
    resetOpenInPlaceForTests();
    selectAllIn({ tabId: 'tab', folderId: 'G' });
    expect(toasts()).toContain('Ticked 1 tile in "G"; it isn\'t shown (inside a folder that isn\'t open).');
    toast.clear();
    openInPlace('d1', 'F', 'G');
    selectAllIn({ tabId: 'tab', folderId: 'G' });
    expect(toasts()).toEqual([]);
    resetOpenInPlaceForTests();
  });

  it('items on other pages of the folder: says how many are not shown', () => {
    const canvas = document.createElement('div');
    canvas.className = 'canvas-panel editing';
    canvas.innerHTML = '<div data-node-id="u1"></div>';
    document.body.appendChild(canvas);
    try {
      selectAllIn({ tabId: 'tab', folderId: 'F' });
      expect(toasts()).toContain('Ticked 2 tiles and 1 folder in "F"; 2 of them aren\'t shown (on other pages).');
      toast.clear();
      canvas.innerHTML = '<div data-node-id="u1"></div><div data-node-id="u2"></div>';
      selectAllIn({ tabId: 'tab', folderId: 'F' });
      expect(toasts()).toContain('Ticked 2 tiles and 1 folder in "F"; 1 of them isn\'t shown (on another page).');
      toast.clear();
      canvas.innerHTML += '<div data-node-id="G"></div>';
      selectAllIn({ tabId: 'tab', folderId: 'F' });
      expect(toasts()).toEqual([]);
    } finally {
      canvas.remove();
    }
  });

  it('the bar\'s live region reads the note with the count', async () => {
    render(SelectionBar);
    resetOpenInPlaceForTests();
    selectAllIn({ tabId: 'tab', folderId: 'G' });
    await tick();
    await tick();
    expect(screen.getByRole('status').textContent).toBe(
      '1 ticked: 1 tile. Ticked 1 tile in "G"; it isn\'t shown (inside a folder that isn\'t open).'
    );
    expect(get(selectionNotice)).toBeNull();
  });

  it('the ticked row says what is ticked, by kind', async () => {
    render(SelectionBar);
    selectAllIn({ tabId: 'tab', folderId: 'F' });
    await tick();
    const bar = screen.getByRole('toolbar', { name: 'Ticked items' });
    expect(bar.querySelector('[data-ticked-count]')!.textContent!.replace(/\s+/g, ' ')).toBe('3 ticked: 2 tiles and G (and the 1 tile in it)');
  });
});

// Review 1 of Task 179, finding 2: every count in these messages is in the one number style (formatCount).
describe('an action that breaks (A35-4)', () => {
  const broken = (e: Error): SelectionAction => ({
    id: 'fit', label: 'Fit to contents…', icon: '', changes: false, disabledReason: null, run: () => { throw e; },
    choices: [{ label: 'On', run: () => Promise.reject(e) }]
  });
  it("says so in HOPS's words: the program's own text only in the console; a refusal of HOPS's keeps its reason", async () => {
    const error = vi.spyOn(toast, 'error');
    const log = vi.spyOn(console, 'error').mockImplementation(() => {});
    try {
      const a = broken(new TypeError("Cannot read properties of undefined (reading 'x')"));
      expect(await runSelectionAction(a)).toBe(false);
      expect(await runSelectionAction(a, a.choices![0])).toBe(false);
      expect(await runSelectionAction(broken(new TreeOpError('That folder no longer exists.')))).toBe(false);
      expect(error.mock.calls.map((c) => c[0])).toEqual([
        `Couldn't do "Fit to contents". ${afterPageFault(false)}`,
        `Couldn't do "Fit to contents: On". ${afterPageFault(false)}`,
        'Couldn\'t do "Fit to contents": That folder no longer exists.'
      ]);
      expect(log).toHaveBeenCalledTimes(3);
    } finally {
      error.mockRestore();
      log.mockRestore();
    }
  });
});

describe('selection messages over 999 items', () => {
  const many = (n: number): TreeDashboard => ({ adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'd1', name: 'Home', path: '/home', position: 0, revision: 5,
    tabs: [{ id: 'tab', name: 'Main', stopsStatusChecks: false, items: Array.from({ length: n }, (_, i) =>
      tile(`m${i}`, { x: (i % 24) * 2, y: Math.floor(i / 24) * 2 }, { size: 'small' })) }]
  });
  const ids = (n: number) => Array.from({ length: n }, (_, i) => `m${i}`);
  it('the delete question: the total and "and 1,495 more"', () => {
    const r = describeDelete(many(1500), ids(1500));
    expect(r.title).toBe('Delete these 1,500 tiles?');
    expect(r.message).toContain('"M4" and 1,495 more.');
  });
  it('"All 1,000 tiles are already Small"', () => {
    // In one own-size folder (its tiles have no grid places to check, so this stays quick).
    const inFolder: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
      id: 'd1', name: 'Home', path: '/home', position: 0, revision: 5,
      tabs: [{ id: 'tab', name: 'Main', stopsStatusChecks: false, items: [
        folder('BIG', p(0, 0, 8, 6), Array.from({ length: 1000 }, (_, i) => tile(`m${i}`, undefined, { size: 'small' })), { folder: { itemSizing: 'own' } })
      ] }]
    };
    resetEditor();
    setLayout([inFolder]);
    startSession();
    const info = vi.spyOn(toast, 'info');
    info.mockClear();
    const err = vi.spyOn(toast, 'error');
    err.mockClear();
    expect(setSizeForSelection(ids(1000), 'small'), JSON.stringify(err.mock.calls)).toBe(true);
    expect(info).toHaveBeenLastCalledWith(expect.stringMatching(/^All 1,000 tiles are already Small/));
  });
});
