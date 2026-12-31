import { ACTIONS } from '#lib/components/shared/actions.ts';
import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { get } from 'svelte/store';

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  transferNodes: vi.fn(),
  getConfig: vi.fn(async () => { throw new Error('offline in tests'); })
}));

import * as api from '#lib/utils/api.ts';
import MoveCopyDialog from './MoveCopyDialog.svelte';
import SelectionBar from './SelectionBar.svelte';
import EditorDialogs from './EditorDialogs.svelte';
import { tick } from 'svelte';
import { selectedNodes, tickNode } from '#lib/stores/nodeSelection.ts';
import { transferSelection } from '#lib/editor/selectionActions.ts';
import { apply, dirty, session, sessionConflict, setOtherTabsEditing } from '#lib/stores/editSession.ts';
import { updateNode } from '#lib/editor/treeOps.ts';
import { toast } from '#lib/stores/toast.ts';
import { setLayout, resetEditor, startSession, draft, nodeIn, home, other, folder, p } from './editorTestKit';
import type { FolderItem, TreeDashboard } from '#lib/types/layout.ts';

/** d1 gets f1 > g1 > h1 (three deep); dashboard o gets of1 > of2 > of3. */
function deepHome(): TreeDashboard {
  const h = home();
  const f1 = h.tabs[0].items.find((n) => n.id === 'f1') as FolderItem;
  f1.folder.items.push(folder('g1', undefined, [folder('h1', undefined, [])]));
  return h;
}
function deepOther(): TreeDashboard {
  const o = other();
  o.tabs[0].items.push(folder('of1', p(6, 0, 4, 4), [folder('of2', undefined, [folder('of3', undefined, [])])]));
  return o;
}

const onClose = vi.fn();
const item = (name: RegExp | string) => screen.getByRole('treeitem', { name });
async function expand(name: RegExp | string) {
  await fireEvent.keyDown(item(name), { key: 'ArrowRight' });
}

beforeEach(() => {
  resetEditor();
  onClose.mockReset();
  vi.mocked(api.transferNodes).mockReset();
  setLayout([deepHome(), deepOther()]);
  startSession();
});

describe('MoveCopyDialog tree picker', () => {
  it('lists folders three deep across two dashboards, rendering only expanded branches', async () => {
    render(MoveCopyDialog, { ids: ['a'], onClose });
    expect(screen.getAllByRole('treeitem').length).toBeLessThan(10);
    expect(screen.queryByRole('treeitem', { name: /^G1/ })).toBeNull();
    await expand(/^Main/);
    await expand(/^F1/);
    await expand(/^G1/);
    expect(item(/^H1/)).toBeInTheDocument();
    expect(item(/^H1/)).toHaveAttribute('aria-level', '5');
    await expand(/^Other/);
    await expand(/^OT/);
    await expand(/^OF1/);
    await expand(/^OF2/);
    expect(item(/^OF3/)).toBeInTheDocument();
  });

  it('a same-dashboard move changes the draft only (one undo step)', async () => {
    render(MoveCopyDialog, { ids: ['a'], onClose });
    await fireEvent.click(item(/^Two/));
    await fireEvent.click(screen.getByRole('button', { name: /^Move$/ }));
    expect(draft().tabs[1].items.map((n) => n.id)).toContain('a');
    expect(api.transferNodes).not.toHaveBeenCalled();
    expect(onClose).toHaveBeenCalled();
  });

  it('other-dashboard targets say "Save your changes first" while the session is dirty; chosen, Move and Copy are off and Save is offered', async () => {
    apply('edit', (d) => updateNode(d, 'a', { name: 'changed' }));
    expect(get(dirty)).toBe(true);
    render(MoveCopyDialog, { ids: ['a'], onClose });
    await expand(/^Other/);
    const ot = item(/^OT/);
    expect(ot.textContent).toContain('Save your changes first');
    await fireEvent.click(ot);
    expect(screen.getByRole('button', { name: /^Copy$/ })).toBeDisabled();
    expect(screen.getByRole('button', { name: /^Move$/ })).toBeDisabled();
    expect(screen.getByText(/^Save your changes first:/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
    // T5: the edit toolbar's Save — the shared action button, primary, small, with the save icon.
    const inline = screen.getByRole('button', { name: 'Save' });
    expect(inline).toHaveClass('action-btn', 'btn-primary', 'btn-sm');
    expect(inline).toHaveAttribute('data-icon', ACTIONS.save.icon);
    // This dashboard's own tabs still take a move while unsaved (a draft edit): no Save asked.
    await fireEvent.click(item(/^Two/));
    expect(screen.queryByRole('button', { name: 'Save' })).toBeNull();
    expect(screen.getByRole('button', { name: /^Move$/ })).toBeEnabled();
  });

  it('a destination on this dashboard that would nest too deep says why before anything changes', async () => {
    // f1 > g1 > h1: put a folder holding 11 levels into h1 and it would be too deep.
    let deep = folder('z0', p(30, 0, 4, 4), []);
    let cur = deep;
    for (let i = 1; i < 11; i++) {
      const next = folder(`z${i}`, undefined, []);
      cur.folder.items.push(next);
      cur = next;
    }
    apply('add', (d) => ({ ...d, tabs: d.tabs.map((t, i) => (i === 0 ? { ...t, items: [...t.items, deep] } : t)) }));
    render(MoveCopyDialog, { ids: ['z0'], onClose });
    await expand(/^Main/);
    await expand(/^F1/);
    await expand(/^G1/);
    await fireEvent.click(item(/^H1/));
    expect(screen.getByText(/Too deep: that would put tiles .* Choose another destination\./)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /^Move$/ })).toBeDisabled();
    expect(screen.getByRole('button', { name: /^Copy$/ })).toBeDisabled();
    const before = draft();
    await fireEvent.click(screen.getByRole('button', { name: /^Move$/ }));
    expect(draft()).toBe(before);
  });

  it('copy to another dashboard calls transfer with both revisions, then refreshes the session', async () => {
    const fresh = {
      format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
      dashboards: [{ ...deepHome(), revision: 6 }, { ...deepOther(), revision: 3 }]
    };
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 6, targetRevision: 3, layout: fresh });
    render(MoveCopyDialog, { ids: ['a'], onClose });
    await expand(/^Other/);
    await fireEvent.click(item(/^OT/));
    await fireEvent.click(screen.getByRole('button', { name: /^Copy$/ }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(api.transferNodes).toHaveBeenCalledWith({
      mode: 'copy', sourceId: 'd1', sourceRevision: 5, nodeIds: ['a'],
      targetId: 'o', targetRevision: 2, target: { tabId: 'ot', atEnd: true }
    });
    expect(get(session)!.baseRevision).toBe(6);
    expect(get(dirty)).toBe(false);
  });

  it('a folder target on another dashboard passes folderId', async () => {
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 6, targetRevision: 3 });
    render(MoveCopyDialog, { ids: ['a'], onClose });
    await expand(/^Other/);
    await expand(/^OT/);
    await fireEvent.click(item(/^OF1/));
    await fireEvent.click(screen.getByRole('button', { name: /^Move$/ }));
    await waitFor(() => expect(api.transferNodes).toHaveBeenCalled());
    expect(vi.mocked(api.transferNodes).mock.calls[0][0]).toMatchObject({ mode: 'move', target: { tabId: 'ot', folderId: 'of1' } });
  });

  it('a folder and its descendants are disabled as targets for it', async () => {
    render(MoveCopyDialog, { ids: ['f1'], onClose });
    await expand(/^Main/);
    await expand(/^F1/);
    expect(item(/^F1/)).toHaveAttribute('aria-disabled', 'true');
    expect(item(/^G1/)).toHaveAttribute('aria-disabled', 'true');
    expect(item(/^G1/).textContent).toContain("can't go inside itself");
    expect(item(/^C1/)).not.toHaveAttribute('aria-disabled');
  });

  it('a 409 for the session dashboard raises the conflict banner state', async () => {
    vi.mocked(api.transferNodes).mockRejectedValue(new api.ConflictError('d1', 9));
    render(MoveCopyDialog, { ids: ['a'], onClose });
    await expand(/^Other/);
    await fireEvent.click(item(/^OT/));
    await fireEvent.click(screen.getByRole('button', { name: /^Move$/ }));
    await waitFor(() => expect(get(sessionConflict)).toEqual({ dashboardId: 'd1', currentRevision: 9 }));
    expect(onClose).not.toHaveBeenCalled();
    expect(nodeIn(draft(), 'a')).toBeTruthy();
  });

  it('a 409 for the target dashboard toasts by name, reloads the layout, and raises no banner', async () => {
    vi.mocked(api.transferNodes).mockRejectedValue(new api.ConflictError('o', 9));
    vi.mocked(api.getConfig).mockClear();
    const err = vi.spyOn(toast, 'error');
    render(MoveCopyDialog, { ids: ['a'], onClose });
    await expand(/^Other/);
    await fireEvent.click(item(/^OT/));
    await fireEvent.click(screen.getByRole('button', { name: /^Move$/ }));
    await waitFor(() => expect(err).toHaveBeenCalledWith(expect.stringContaining('"Other" was changed somewhere else')));
    expect(get(sessionConflict)).toBeNull();
    await waitFor(() => expect(api.getConfig).toHaveBeenCalled());
    expect(onClose).not.toHaveBeenCalled();
  });

  it('a chosen destination that vanishes from the layout is cleared with a visible notice', async () => {
    render(MoveCopyDialog, { ids: ['a'], onClose });
    await expand(/^Other/);
    await fireEvent.click(item(/^OT/));
    expect(screen.getByRole('button', { name: /^Copy$/ })).toBeEnabled();
    setLayout([deepHome(), { ...other(), tabs: [] }]);
    await waitFor(() => expect(screen.getByText(/That destination no longer exists/)).toBeInTheDocument());
    expect(screen.getByRole('button', { name: /^Copy$/ })).toBeDisabled();
  });

  it('a chosen destination hidden by closing the row it is in: Move and Copy are off and the dialog says why', async () => {
    const note = 'The destination you chose is inside a row you closed. Open that row, or choose another destination.';
    render(MoveCopyDialog, { ids: ['a'], onClose });
    await expand(/^Main/);
    await fireEvent.click(item(/^F1/));
    expect(screen.queryByText(note)).toBeNull();
    await fireEvent.keyDown(item(/^Main/), { key: 'ArrowLeft' });
    expect(screen.getByRole('button', { name: /^Move$/ })).toBeDisabled();
    expect(screen.getByRole('button', { name: /^Copy$/ })).toBeDisabled();
    expect(screen.getByText(note)).toHaveAttribute('role', 'status');
    // Open again: the choice is still there.
    await expand(/^Main/);
    expect(screen.queryByText(note)).toBeNull();
    expect(screen.getByRole('button', { name: /^Move$/ })).toBeEnabled();
  });

  it('dashboard rows are never selectable (aria-disabled)', () => {
    render(MoveCopyDialog, { ids: ['a'], onClose });
    expect(item(/^Home/)).toHaveAttribute('aria-disabled', 'true');
  });

  it('another failure is toasted visibly and the dialog stays open', async () => {
    vi.mocked(api.transferNodes).mockRejectedValue(api.withHttpStatus(new Error('boom'), 400));
    const err = vi.spyOn(toast, 'error');
    render(MoveCopyDialog, { ids: ['a'], onClose });
    await expand(/^Other/);
    await fireEvent.click(item(/^OT/));
    await fireEvent.click(screen.getByRole('button', { name: /^Copy$/ }));
    await waitFor(() => expect(err).toHaveBeenCalledWith(expect.stringContaining('boom')));
    expect(onClose).not.toHaveBeenCalled();
  });

  it('arrow keys move focus, collapse and expand; Enter selects', async () => {
    render(MoveCopyDialog, { ids: ['a'], onClose });
    const main = item(/^Main/);
    main.focus();
    await fireEvent.keyDown(main, { key: 'ArrowDown' });
    await waitFor(() => expect(item(/^Two/)).toHaveFocus());
    await fireEvent.keyDown(item(/^Two/), { key: 'Enter' });
    expect(item(/^Two/)).toHaveAttribute('aria-selected', 'true');
    await fireEvent.keyDown(item(/^Two/), { key: 'ArrowLeft' });
    await waitFor(() => expect(item(/^Home/)).toHaveFocus());
    await fireEvent.keyDown(item(/^Home/), { key: 'ArrowLeft' });
    expect(screen.queryByRole('treeitem', { name: /^Main/ })).toBeNull();
  });

  it('folder plus its child sends only the folder', async () => {
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 6, targetRevision: 3 });
    // x is inside f1: it goes with its folder, and is neither sent again nor counted again.
    render(MoveCopyDialog, { ids: ['x', 'f1'], onClose });
    expect(screen.getByText(/Move or copy this folder to/)).toBeInTheDocument();
    await expand(/^Other/);
    await fireEvent.click(item(/^OT/));
    await fireEvent.click(screen.getByRole('button', { name: /^Move$/ }));
    await waitFor(() => expect(api.transferNodes).toHaveBeenCalledTimes(1));
    expect(vi.mocked(api.transferNodes).mock.calls[0][0]).toMatchObject({ mode: 'move', nodeIds: ['f1'] });
  });

  it('a move to another dashboard offers Undo in its toast; a copy does not', async () => {
    const moved = deepHome();
    moved.tabs[0].items = moved.tabs[0].items.filter((n) => n.id !== 'a');
    const fresh = { format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...moved, revision: 6 }, { ...deepOther(), revision: 3 }] };
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 6, targetRevision: 3, layout: fresh });
    toast.clear();
    render(MoveCopyDialog, { ids: ['a'], onClose });
    await expand(/^Other/);
    await fireEvent.click(item(/^OT/));
    await fireEvent.click(screen.getByRole('button', { name: /^Move$/ }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    const t = get(toast).find((x) => x.action?.label === 'Undo');
    expect(t?.message).toBe('Moved the tile to "Other \u203a OT" and saved both dashboards.');
    expect(get(session)!.crossMove).toMatchObject({ nodeIds: ['a'], where: '"Other \u203a OT"' });
  });
});

describe('Move or copy from the ticked row (the same dialog)', () => {
  it('the bar opens the dialog for the ticked items, and it can target a folder on this dashboard', async () => {
    render(SelectionBar, { tabId: 't1' });
    render(EditorDialogs, { tabId: 't1' });
    tickNode('a');
    tickNode('b');
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Move or copy to…' }));
    await tick();
    expect(screen.getByRole('dialog', { name: 'Move or copy' })).toBeInTheDocument();
    expect(screen.getByText(/Move or copy these 2 tiles to/)).toBeInTheDocument();
    await expand(/^Main/);
    await fireEvent.click(item(/^C1/));
    await fireEvent.click(screen.getByRole('button', { name: /^Move$/ }));
    await tick();
    const c1 = nodeIn(draft(), 'c1') as FolderItem;
    expect(c1.folder.items.map((n) => n.id)).toEqual(['y', 'a', 'b']);
    expect(screen.queryByRole('dialog', { name: 'Move or copy' })).toBeNull();
  });

  it('and a folder on another dashboard', async () => {
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 6, targetRevision: 3 });
    render(SelectionBar, { tabId: 't1' });
    render(EditorDialogs, { tabId: 't1' });
    tickNode('a');
    tickNode('b');
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Move or copy to…' }));
    await tick();
    await expand(/^Other/);
    await expand(/^OT/);
    await fireEvent.click(item(/^OF1/));
    await fireEvent.click(within(screen.getByRole('dialog', { name: 'Move or copy' })).getByRole('button', { name: /^Copy$/ }));
    await waitFor(() => expect(api.transferNodes).toHaveBeenCalledTimes(1));
    expect(vi.mocked(api.transferNodes).mock.calls[0][0]).toMatchObject({ mode: 'copy', nodeIds: ['a', 'b'], target: { tabId: 'ot', folderId: 'of1' } });
  });
});

describe('Move or copy: the same after-state on this dashboard as to another, and the being-edited rule', () => {
  it('a move within this dashboard clears the selection and sends focus to the nearest item that stayed', async () => {
    const canvas = document.createElement('div');
    canvas.className = 'canvas-panel editing';
    for (const id of ['a', 'b', 'f1', 'c1']) {
      const host = document.createElement('div');
      host.dataset.nodeId = id;
      const box = document.createElement('button');
      box.setAttribute('data-tick-box', '');
      host.appendChild(box);
      canvas.appendChild(host);
    }
    document.body.appendChild(canvas);
    try {
      tickNode('a');
      render(MoveCopyDialog, { ids: ['a'], onClose });
      await fireEvent.click(item(/^Two/));
      await fireEvent.click(screen.getByRole('button', { name: /^Move$/ }));
      expect(onClose).toHaveBeenCalled();
      expect(get(selectedNodes).size).toBe(0);
      await waitFor(() => expect(document.activeElement).toBe(canvas.querySelector('[data-node-id="b"] [data-tick-box]')));
    } finally {
      canvas.remove();
    }
  });

  it('a dashboard being edited elsewhere takes nothing: its rows say so, the full reason shows, nothing is sent', async () => {
    setOtherTabsEditing(() => new Set(['o']));
    try {
      render(MoveCopyDialog, { ids: ['a'], onClose });
      await expand(/^Other/);
      expect(item(/^OT/).textContent).toContain('Being edited');
      await fireEvent.click(item(/^OT/));
      expect(screen.getByText(/^Not moved or copied: "Other" is being edited in another tab or window of this browser/)).toBeInTheDocument();
      expect(screen.getByRole('button', { name: /^Move$/ })).toBeDisabled();
      expect(screen.getByRole('button', { name: /^Copy$/ })).toBeDisabled();
      // And called directly, it is refused before sending, saying why.
      const err = vi.spyOn(toast, 'error');
      expect(await transferSelection(['a'], 'move', 'o', { tabId: 'ot' })).toBe(false);
      expect(err.mock.calls.at(-1)![0]).toMatch(/^Not moved: "Other" is being edited in another tab or window of this browser/);
      expect(api.transferNodes).not.toHaveBeenCalled();
    } finally {
      setOtherTabsEditing(null);
    }
  });
});
