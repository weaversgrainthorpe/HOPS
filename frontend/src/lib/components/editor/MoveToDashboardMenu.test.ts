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
import { apply, crossMoveUndoable, dirty, redo, session, sessionBusy, undo, undoCrossMove } from '$lib/stores/editSession';
import { moveSelectionToDashboard, setSizeForSelection } from '$lib/editor/selectionActions';
import { TRANSFER_TIMEOUT_MS } from '$lib/editor/editorActions';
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
    vi.mocked(api.transferNodes).mockRejectedValue(api.withHttpStatus(new Error('boom'), 400));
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

describe('the move itself: the editor waits for it, and an unknown result is said as unknown', () => {
  const BUSY = 'Moving to ‘Lab › Main’…';

  it('while the move is on its way, every edit, undo, redo and an earlier move’s Undo are refused with that reason', async () => {
    // An earlier move, whose Undo is still offered.
    vi.mocked(api.transferNodes).mockResolvedValueOnce({ sourceRevision: 6, targetRevision: 4, layout: afterMove(['a'], 'lt') });
    expect(await moveSelectionToDashboard(['a'], 'lab', 'lt')).toBe(true);
    expect(get(crossMoveUndoable)).toBe(true);
    // The next move hangs until answered.
    let answer!: (v: Awaited<ReturnType<typeof api.transferNodes>>) => void;
    vi.mocked(api.transferNodes).mockReturnValueOnce(new Promise((r) => { answer = r; }));
    const pending = moveSelectionToDashboard(['b'], 'lab', 'lm');
    await Promise.resolve();
    expect(get(sessionBusy)).toBe(BUSY);
    const info = vi.spyOn(toast, 'info');
    const was = get(session)!;
    expect(apply('edit', (d) => updateNode(d, 'fa', { name: 'zz' } as Partial<LayoutNode>))).toBe(false);
    expect(setSizeForSelection(['fa'], 'large')).toBe(false);
    undo(); // Ctrl+Z: would be the earlier move's Undo
    redo();
    expect(await undoCrossMove()).toBe(false);
    expect(get(session)).toBe(was);
    expect(api.undoTransfer).not.toHaveBeenCalled();
    expect(info).toHaveBeenCalledWith(`${BUSY} Wait for it to finish, then try again.`);
    expect(info.mock.calls.every(([m]) => m === `${BUSY} Wait for it to finish, then try again.`)).toBe(true);

    // The answer comes: the session (still clean) follows it, Undo is offered, and the editor is free.
    const two = afterMove(['a'], 'lt');
    const h = two.dashboards[0];
    h.tabs.forEach((t) => (t.root.children = t.root.children.filter((n) => n.id !== 'b')));
    h.revision = 7;
    two.dashboards[2].revision = 5;
    answer({ sourceRevision: 7, targetRevision: 5, layout: two });
    expect(await pending).toBe(true);
    expect(get(sessionBusy)).toBeNull();
    expect(get(session)!.baseRevision).toBe(7);
    expect(get(crossMoveUndoable)).toBe(true);
    expect(apply('edit', (d) => updateNode(d, 'fa', { name: 'zz' } as Partial<LayoutNode>))).toBe(true);
  });

  it('no HTTP answer: it says HOPS can’t tell whether they moved (never "nothing was moved"), reloads, and offers no Undo', async () => {
    vi.mocked(api.transferNodes).mockRejectedValue(new TypeError('Failed to fetch'));
    vi.mocked(api.getConfig).mockClear();
    const err = vi.spyOn(toast, 'error');
    expect(await moveSelectionToDashboard(['a', 'b'], 'lab', 'lm')).toBe(false);
    expect(err).toHaveBeenCalledWith(
      "No clear answer came back from HOPS. HOPS couldn't tell whether the items were moved, so the dashboards are being reloaded to show where they are now."
    );
    expect(err.mock.calls.some(([m]) => /nothing was moved/.test(String(m)))).toBe(false);
    expect(api.getConfig).toHaveBeenCalled();
    expect(get(sessionBusy)).toBeNull();
    expect(get(session)!.crossMove).toBeUndefined();
    expect(toasts().some((t) => t.action?.label === 'Undo')).toBe(false);
  });

  it.each([
    ['a proxy 502', 502, false],
    ['a proxy 503', 503, false],
    ['a gateway timeout 504', 504, false],
    ['a bare 500 (no HOPS error body)', 500, false]
  ])('%s is an unknown result, said as unknown and reloaded', async (_name, status, body) => {
    const e = new Error('HOPS hit an error — check the server logs for details.');
    vi.mocked(api.transferNodes).mockRejectedValue(api.withHttpStatus(body ? api.withHopsAnswer(e) : e, status));
    vi.mocked(api.getConfig).mockClear();
    const err = vi.spyOn(toast, 'error');
    expect(await moveSelectionToDashboard(['a'], 'lab', 'lm')).toBe(false);
    expect(err).toHaveBeenCalledWith(expect.stringMatching(new RegExp(`^An error \\(${status}\\) came from between this browser and HOPS, not from HOPS itself\\. HOPS couldn't tell whether the items were moved`)));
    expect(err.mock.calls.some(([m]) => /nothing was moved/.test(String(m)))).toBe(false);
    expect(api.getConfig).toHaveBeenCalled();
  });

  it("HOPS's own refusal (a 500 with its error body, or a 4xx) is certain: nothing was moved", async () => {
    vi.mocked(api.transferNodes).mockRejectedValue(api.withHttpStatus(api.withHopsAnswer(new Error('disk full')), 500));
    const err = vi.spyOn(toast, 'error');
    expect(await moveSelectionToDashboard(['a'], 'lab', 'lm')).toBe(false);
    expect(err).toHaveBeenCalledWith("Couldn't move the tile to ‘Lab’; nothing was moved: disk full");
  });

  it('no answer within the time limit: the editor stops waiting, says so, reloads; a late answer is said, never applied', async () => {
    vi.useFakeTimers();
    try {
      let answer!: (v: Awaited<ReturnType<typeof api.transferNodes>>) => void;
      vi.mocked(api.transferNodes).mockReturnValue(new Promise((r) => { answer = r; }));
      vi.mocked(api.getConfig).mockClear();
      const err = vi.spyOn(toast, 'error');
      const pending = moveSelectionToDashboard(['a'], 'lab', 'lm');
      await Promise.resolve();
      expect(get(sessionBusy)).toBe(BUSY);
      expect(TRANSFER_TIMEOUT_MS).toBeLessThanOrEqual(30_000);
      await vi.advanceTimersByTimeAsync(TRANSFER_TIMEOUT_MS);
      expect(await pending).toBe(false);
      expect(get(sessionBusy)).toBeNull();
      expect(err).toHaveBeenCalledWith(expect.stringMatching(/^Moving is taking too long, so the editor has stopped waiting\. HOPS couldn't tell whether the items were moved/));
      expect(api.getConfig).toHaveBeenCalled();
      // The late answer: said, the layout reloaded, the session never moved onto it.
      const info = vi.spyOn(toast, 'info');
      vi.mocked(api.getConfig).mockClear();
      answer({ sourceRevision: 6, targetRevision: 4, layout: afterMove(['a'], 'lm') });
      await vi.advanceTimersByTimeAsync(0);
      expect(info).toHaveBeenCalledWith('The items were moved after all; the dashboards have been reloaded.');
      expect(api.getConfig).toHaveBeenCalled();
      expect(get(session)!.baseRevision).toBe(5);
      expect(get(session)!.crossMove).toBeUndefined();
    } finally {
      vi.useRealTimers();
    }
  });
});
