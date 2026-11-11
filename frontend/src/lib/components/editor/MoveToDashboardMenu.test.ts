import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { get } from 'svelte/store';

vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  transferNodes: vi.fn(),
  undoTransfer: vi.fn(),
  saveDashboardV3: vi.fn(),
  getConfig: vi.fn(async () => { throw new Error('offline in tests'); })
}));

import * as api from '$lib/utils/api';
import MoveToDashboardMenu from './MoveToDashboardMenu.svelte';
import { apply, crossMoveUndoable, dirty, session, undoCrossMove } from '$lib/stores/editSession';
import { selectedNodes } from '$lib/stores/nodeSelection';
import { updateNode } from '$lib/editor/treeOps';
import { toast } from '$lib/stores/toast';
import { setLayout, resetEditor, startSession, draft, nodeIn, home, other, tile, p } from './editorTestKit';
import type { LayoutDashboard, LayoutNode } from '$lib/types/layout';

/** A third dashboard with two tabs. */
function lab(): LayoutDashboard {
  return {
    id: 'lab', name: 'Lab', path: '/lab', revision: 3, tabs: [
      { id: 'lm', name: 'Main', root: { columns: 48, children: [tile('l1', p(0, 0))] } },
      { id: 'lt', name: 'Tools', root: { columns: 48, children: [] } }
    ]
  };
}

const onClose = vi.fn();
const entries = () => screen.getAllByRole('menuitem');
const toasts = () => get(toast);

/** The layout the server returns after moving `ids` from d1 onto lab's tab `tabId`. */
function afterMove(ids: string[], tabId: string) {
  const h = home();
  const moved: LayoutNode[] = [];
  for (const t of h.tabs) {
    t.root.children = t.root.children.filter((n) => (ids.includes(n.id) ? (moved.push(n), false) : true));
  }
  const l = lab();
  l.tabs.find((t) => t.id === tabId)!.root.children.push(...moved);
  return { schemaVersion: 3 as const, layoutVersion: 3, dashboards: [{ ...h, revision: 6 }, other(), { ...l, revision: 4 }] };
}

beforeEach(() => {
  vi.restoreAllMocks(); // the toast spies
  resetEditor();
  onClose.mockReset();
  vi.mocked(api.transferNodes).mockReset();
  vi.mocked(api.undoTransfer).mockReset();
  vi.mocked(api.saveDashboardV3).mockReset();
  setLayout([home(), other(), lab()]);
  startSession();
});

describe('MoveToDashboardMenu', () => {
  it("lists only other dashboards' tabs", () => {
    render(MoveToDashboardMenu, { ids: ['a'], onClose });
    expect(entries().map((e) => e.textContent?.trim())).toEqual(['Other › OT', 'Lab › Main', 'Lab › Tools']);
    for (const e of entries()) expect(e).not.toHaveAttribute('aria-disabled');
    // This dashboard's own tabs are never offered (you drag within it).
    expect(screen.queryByText(/^Home/)).toBeNull();
  });

  it('disabled with reason when dirty', async () => {
    apply('edit', (d) => updateNode(d, 'b', { name: 'changed' } as Partial<LayoutNode>));
    expect(get(dirty)).toBe(true);
    render(MoveToDashboardMenu, { ids: ['a'], onClose });
    expect(
      screen.getByText('Save or discard your changes first: moving to another dashboard saves both dashboards straight away')
    ).toBeInTheDocument();
    const lt = screen.getByRole('menuitem', { name: 'Lab › Tools' });
    expect(lt).toHaveAttribute('aria-disabled', 'true');
    for (const e of entries().filter((x) => x.textContent?.trim() !== 'Save')) expect(e).toHaveAttribute('aria-disabled', 'true');
    await fireEvent.click(lt);
    expect(api.transferNodes).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
    // Save is offered, and it is the session's own Save.
    vi.mocked(api.saveDashboardV3).mockResolvedValue({ revision: 6 });
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Save' }));
    await waitFor(() => expect(api.saveDashboardV3).toHaveBeenCalledWith('d1', expect.anything(), 5));
    await waitFor(() => expect(screen.getByRole('menuitem', { name: 'Lab › Tools' })).not.toHaveAttribute('aria-disabled'));
    expect(screen.queryByRole('menuitem', { name: 'Save' })).toBeNull();
  });

  it('sends top-level reading-order ids with atEnd', async () => {
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 6, targetRevision: 4, layout: afterMove(['a', 'b', 'f1'], 'lt') });
    // Picked out of order, and x is inside the ticked folder f1: it goes with it.
    render(MoveToDashboardMenu, { ids: ['f1', 'x', 'b', 'a'], onClose });
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Lab › Tools' }));
    expect(onClose).toHaveBeenCalled();
    await waitFor(() => expect(api.transferNodes).toHaveBeenCalledTimes(1));
    expect(api.transferNodes).toHaveBeenCalledWith({
      mode: 'move', sourceId: 'd1', sourceRevision: 5, nodeIds: ['a', 'b', 'f1'],
      targetId: 'lab', targetRevision: 3, target: { tabId: 'lt', atEnd: true }
    });
    await waitFor(() => expect(get(session)!.baseRevision).toBe(6));
    expect(nodeIn(draft(), 'a')).toBeUndefined();
  });

  it('failure toasts and leaves draft untouched', async () => {
    vi.mocked(api.transferNodes).mockRejectedValue(new Error('boom'));
    const err = vi.spyOn(toast, 'error');
    const before = draft();
    render(MoveToDashboardMenu, { ids: ['a', 'b'], onClose });
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Lab › Main' }));
    await waitFor(() => expect(err).toHaveBeenCalledWith(expect.stringContaining('boom')));
    expect(err.mock.calls.at(-1)![0]).toContain('\u2018Lab\u2019');
    expect(err.mock.calls.at(-1)![0]).toContain('nothing was moved');
    expect(draft()).toBe(before);
    expect(get(session)!.baseRevision).toBe(5);
    expect(get(session)!.crossMove).toBeUndefined();
  });

  it("a move the other dashboard can't take is refused before sending, naming it", async () => {
    const full = lab();
    full.tabs[1].root.children = Array.from({ length: 4999 }, (_, i) => tile(`n${i}`));
    setLayout([home(), other(), full]);
    const err = vi.spyOn(toast, 'error');
    render(MoveToDashboardMenu, { ids: ['a', 'b'], onClose });
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Lab › Main' }));
    await waitFor(() => expect(err).toHaveBeenCalled());
    expect(err.mock.calls[0][0]).toMatch(/Can't move the 2 tiles to \u2018Lab\u2019: .*on \u2018Lab\u2019.* Nothing was moved\./);
    expect(api.transferNodes).not.toHaveBeenCalled();
  });

  it('a move while an Undo of a move is under way is refused, saying why', async () => {
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 6, targetRevision: 4, layout: afterMove(['a'], 'lm') });
    render(MoveToDashboardMenu, { ids: ['a'], onClose });
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Lab \u203a Main' }));
    await waitFor(() => expect(get(crossMoveUndoable)).toBe(true));
    vi.mocked(api.undoTransfer).mockReturnValue(new Promise(() => {}));
    void undoCrossMove();
    const info = vi.spyOn(toast, 'info');
    vi.mocked(api.transferNodes).mockClear();
    render(MoveToDashboardMenu, { ids: ['b'], onClose });
    await fireEvent.click(screen.getAllByRole('menuitem', { name: 'Lab \u203a Tools' }).at(-1)!);
    await waitFor(() => expect(info).toHaveBeenCalledWith('Undoing the move\u2026 Wait for it to finish, then try again.'));
    expect(api.transferNodes).not.toHaveBeenCalled();
  });

  it('success toast has Undo', async () => {
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 6, targetRevision: 4, layout: afterMove(['a', 'b'], 'lm') });
    render(MoveToDashboardMenu, { ids: ['a', 'b'], onClose });
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Lab › Main' }));
    await waitFor(() => expect(toasts().some((t) => t.action?.label === 'Undo')).toBe(true));
    const t = toasts().find((x) => x.action?.label === 'Undo')!;
    expect(t.type).toBe('success');
    expect(t.message).toBe('Moved the 2 tiles to Lab › Main and saved both dashboards.');
    expect(get(crossMoveUndoable)).toBe(true);
    expect(get(session)!.crossMove).toMatchObject({ label: 'the 2 tiles', where: 'Lab › Main', nodeIds: ['a', 'b'] });

    // Undo sends both dashboards' exact pre-move copies, at the revisions the move left.
    vi.mocked(api.undoTransfer).mockResolvedValue({
      sourceRevision: 7, targetRevision: 5,
      layout: { schemaVersion: 3, layoutVersion: 3, dashboards: [{ ...home(), revision: 7 }, other(), { ...lab(), revision: 5 }] }
    });
    const ok = vi.spyOn(toast, 'success');
    t.action!.onClick();
    await waitFor(() => expect(api.undoTransfer).toHaveBeenCalledTimes(1));
    expect(api.undoTransfer).toHaveBeenCalledWith({
      source: { id: 'd1', revision: 6, dashboard: home() },
      target: { id: 'lab', revision: 4, dashboard: lab() }
    });
    await waitFor(() => expect(ok).toHaveBeenCalledWith('Moved the 2 tiles back from Lab › Main.'));
    expect(nodeIn(draft(), 'a')).toBeTruthy();
    expect(get(session)!.baseRevision).toBe(7);
    expect([...get(selectedNodes)]).toEqual(['a', 'b']);
    expect(get(crossMoveUndoable)).toBe(false);
    // The toast's Undo again: said, never sent twice.
    const info = vi.spyOn(toast, 'info');
    t.action!.onClick();
    await Promise.resolve();
    expect(api.undoTransfer).toHaveBeenCalledTimes(1);
    expect(info).toHaveBeenCalledWith('That move was already undone.');
  });
});
