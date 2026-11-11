import { describe, it, expect, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { describeDelete, deleteSelection, focusFirstItem, makeFolderFromSelection, nearestSurvivors } from './selectionActions';
import { apply, session, undo } from '$lib/stores/editSession';
import { confirmModalState } from '$lib/stores/confirmModal';
import { liveSelection, tickNode } from '$lib/stores/nodeSelection';
import { toast } from '$lib/stores/toast';
import {
  setLayout, resetEditor, startSession, draft, nodeIn, answerConfirm, folder, tile, p
} from '$lib/components/editor/editorTestKit';
import type { LayoutDashboard } from '$lib/types/layout';

// One tab: tiles t1..t7 along row 0 (reading order = t1..t7), folder F (holding u1, u2 and
// sub-folder G holding g1) and an empty folder E on the row below.
function dash(): LayoutDashboard {
  return {
    id: 'd1', name: 'Home', path: '/home', revision: 5,
    tabs: [
      { id: 'tab', name: 'Main', root: { columns: 48, children: [
        tile('t3', p(4, 0)), tile('t1', p(0, 0)), tile('t2', p(2, 0)), tile('t4', p(6, 0)),
        tile('t5', p(8, 0)), tile('t6', p(10, 0)), tile('t7', p(12, 0)),
        folder('F', p(0, 2, 8, 6), [tile('u1'), tile('u2'), folder('G', undefined, [tile('g1')])]),
        folder('E', p(10, 2, 4, 4), [])
      ] } }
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
    expect(r.message).toBe('T1, T2, T3, T4. You can undo this (Ctrl+Z) until you save.');
    expect(r.confirmText).toBe('Delete 4 tiles');
  });

  it('truncates after five with "and N more"', () => {
    const r = describeDelete(draft(), ['t7', 't6', 't5', 't4', 't3', 't2', 't1']);
    expect(r.title).toBe('Delete these 7 tiles?');
    expect(r.message).toMatch(/^T1, T2, T3, T4, T5 and 2 more\. /);
  });

  it('counts tiles inside ticked folders', () => {
    const r = describeDelete(draft(), ['t1', 'F', 't2', 't3']);
    expect(r.title).toBe('Delete 3 tiles and 1 folder?');
    expect(r.message).toBe('T1, T2, T3, F. The folder holds 3 tiles and 1 folder. You can undo this (Ctrl+Z) until you save.');
    expect(r.confirmText).toBe('Delete 3 tiles and 1 folder');
    expect(describeDelete(draft(), ['F', 'E']).message).toMatch(/^F, E\. The folders hold 3 tiles and 1 folder\. /);
    expect(describeDelete(draft(), ['E']).message).toMatch(/^E\. The folder is empty\. /);
  });

  it('folder plus its child counts the folder once', () => {
    const r = describeDelete(draft(), ['u1', 'F', 'g1']);
    expect(r.title).toBe('Delete this folder?');
    expect(r.message).toMatch(/^F\. The folder holds 3 tiles and 1 folder\. /);
    expect(r.confirmText).toBe('Delete');
  });

  it('no surviving ids: a TreeOpError, never a "Delete these ?" title', () => {
    expect(() => describeDelete(draft(), ['gone'])).toThrow(/no longer exist/);
  });

  it('one tile: "Delete this tile?" with its name', () => {
    const r = describeDelete(draft(), ['t1']);
    expect(r.title).toBe('Delete this tile?');
    expect(r.message).toMatch(/^T1\. /);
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
    expect(get(session)!.lastLabel).toBe('Delete 3 items');
    expect(get(liveSelection)).toEqual([]);
    undo();
    expect(draft()).toEqual(before);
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

  it('items that no longer exist are said in a toast, with no confirm', async () => {
    const errors: string[] = [];
    const unsub = toast.subscribe((list) => {
      for (const t of list as unknown as { type: string; message: string }[]) if (t.type === 'error') errors.push(t.message);
    });
    expect(await deleteSelection(['gone'])).toBe(false);
    unsub();
    expect(get(confirmModalState).isOpen).toBe(false);
    expect(errors.join(' ')).toMatch(/no longer exist/);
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
  const rootIds = () => draft().tabs[0].root.children.map((n) => n.id);

  it('make folder is one undo step', () => {
    const before = draft();
    for (const id of ['t3', 't1', 'u1']) tickNode(id);
    const id = makeFolderFromSelection(get(liveSelection));
    expect(id).toBeTruthy();
    const f = nodeIn(draft(), id!) as { kind: string; name: string; content: { children: { id: string }[] } };
    expect(f).toMatchObject({ kind: 'folder', name: 'New folder' });
    // In reading order: t1, t3, then u1 (inside F, on the row below).
    expect(f.content.children.map((n) => n.id)).toEqual(['t1', 't3', 'u1']);
    expect(get(session)!.undo.length).toBe(1);
    expect(get(session)!.lastLabel).toBe('Make a folder');
    undo();
    expect(draft()).toEqual(before);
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
    expect(errors).toEqual(['Nothing is selected, so there is nothing to put in a folder.', 'Those items no longer exist.']);
    expect(draft()).toBe(before);
  });
});
