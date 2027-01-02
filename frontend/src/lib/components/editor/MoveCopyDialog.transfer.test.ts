import { describe, it, expect, beforeEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { get } from 'svelte/store';

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  transferNodes: vi.fn(),
  undoTransfer: vi.fn(),
  saveDashboard: vi.fn(),
  getConfig: vi.fn(async () => { throw new Error('offline in tests'); })
}));

// Re-review M-b: making Show for copies on another dashboard can be made to throw.
const showFail = vi.hoisted(() => ({ on: false }));
vi.mock('#lib/editor/showCopies.ts', async () => {
  const real = await vi.importActual<typeof import('#lib/editor/showCopies.ts')>('#lib/editor/showCopies.ts');
  return {
    ...real,
    showElsewhereAction: (...a: Parameters<typeof real.showElsewhereAction>) => {
      if (showFail.on) throw new Error('boom');
      return real.showElsewhereAction(...a);
    }
  };
});

import * as api from '#lib/utils/api.ts';
import MoveCopyDialog from './MoveCopyDialog.svelte';
import { apply, crossMoveUndoable, dirty, redo, abandon, session, sessionBusy, undo, undoCrossMove } from '#lib/stores/editSession.ts';
import { transferSelection, setSizeForSelection } from '#lib/editor/selectionActions.ts';
import { TRANSFER_TIMEOUT_MS } from '#lib/editor/editorActions.ts';
import { selectedNodes, tickNode } from '#lib/stores/nodeSelection.ts';
import { updateNode } from '#lib/editor/treeOps.ts';
import { toast } from '#lib/stores/toast.ts';
import { setLayout, resetEditor, startSession, draft, nodeIn, home, other, tile, at } from './editorTestKit';
import type { TreeDashboard, TreeItem } from '#lib/types/layout.ts';

/** A third dashboard with two tabs. */
function lab(): TreeDashboard {
  return { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'lab', name: 'Lab', path: '/lab', position: 0, revision: 3, tabs: [
      { id: 'lm', name: 'Main', stopsStatusChecks: false, items: [tile('l1', at(0, 0))] },
      { id: 'lt', name: 'Tools', stopsStatusChecks: false, items: [] }
    ]
  };
}

const onClose = vi.fn();
const toasts = () => get(toast);
const row = (name: RegExp | string) => screen.getByRole('treeitem', { name });
const btn = (name: 'Move' | 'Copy') => screen.getByRole('button', { name: new RegExp(`^${name}$`) });

/** The Move or copy dialog for `ids`, with Lab expanded and its tab `tab` chosen. */
async function chooseLab(ids: string[], tab: 'Main' | 'Tools') {
  const r = render(MoveCopyDialog, { ids, onClose });
  await fireEvent.keyDown(row(/^Lab/), { key: 'ArrowRight' });
  await fireEvent.click(document.getElementById(`mc-t:lab:${tab === 'Main' ? 'lm' : 'lt'}`)!);
  return r;
}

/** The layout the server returns after moving `ids` from d1 onto lab's tab `tabId`. */
function afterMove(ids: string[], tabId: string) {
  const h = home();
  const moved: TreeItem[] = [];
  for (const t of h.tabs) {
    t.items = t.items.filter((n) => (ids.includes(n.id) ? (moved.push(n), false) : true));
  }
  const l = lab();
  l.tabs.find((t) => t.id === tabId)!.items.push(...moved);
  return { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...h, revision: 6 }, other(), { ...l, revision: 4 }] };
}

beforeEach(() => {
  vi.restoreAllMocks(); // the toast spies
  resetEditor();
  onClose.mockReset();
  vi.mocked(api.transferNodes).mockReset();
  vi.mocked(api.undoTransfer).mockReset();
  vi.mocked(api.saveDashboard).mockReset();
  setLayout([home(), other(), lab()]);
  startSession();
});

describe('Move or copy to another dashboard (the one dialog, as the bar used to do it)', () => {
  it('re-review M-b: a copy whose Show fails to be made says so once, never also "couldn\'t find the copies"', async () => {
    const layout = afterMove([], 'lm');
    const lm = layout.dashboards[2].tabs.find((t) => t.id === 'lm')!;
    lm.items.push(tile('nc', at(4, 0)));
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 6, targetRevision: 4, layout, newIds: ['nc'] });
    showFail.on = true;
    try {
      await chooseLab(['a'], 'Main');
      await fireEvent.click(btn('Copy'));
      await waitFor(() => expect(toasts().some((t) => t.type === 'success')).toBe(true));
    } finally {
      showFail.on = false;
    }
    const msgs = toasts().map((t) => t.message);
    expect(msgs.filter((m) => /couldn't take you to it/.test(m))).toHaveLength(1);
    expect(msgs.some((m) => /couldn't find the copies/.test(m))).toBe(false);
  });

  it("lists every tab of the other dashboards; this one's tabs are there too (moved within it as a draft edit)", async () => {
    render(MoveCopyDialog, { ids: ['a'], onClose });
    await fireEvent.keyDown(row(/^Lab/), { key: 'ArrowRight' });
    expect(document.getElementById('mc-t:lab:lm')).toBeInTheDocument();
    expect(document.getElementById('mc-t:lab:lt')).toBeInTheDocument();
    expect(row(/^Lab/)).toHaveAttribute('aria-disabled', 'true'); // a dashboard itself is never a destination
  });

  it('while the draft has unsaved changes: says "Save your changes first", offers Save, and after Save the move goes ahead', async () => {
    apply('edit', (d) => updateNode(d, 'b', { name: 'changed' } as Partial<TreeItem>));
    expect(get(dirty)).toBe(true);
    await chooseLab(['a'], 'Tools');
    expect(screen.getByText(/Save your changes first:/)).toBeInTheDocument();
    expect(btn('Move')).toBeDisabled();
    expect(btn('Copy')).toBeDisabled();
    expect(api.transferNodes).not.toHaveBeenCalled();
    // Save is offered, and it is the session's own Save.
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 6 });
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledWith('d1', expect.anything(), 5));
    await waitFor(() => expect(btn('Move')).toBeEnabled());
    expect(screen.queryByRole('button', { name: 'Save' })).toBeNull();
    // The move goes ahead, from the saved revision.
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 7, targetRevision: 4, layout: afterMove(['a'], 'lt') });
    await fireEvent.click(btn('Move'));
    await waitFor(() => expect(api.transferNodes).toHaveBeenCalledTimes(1));
    expect(vi.mocked(api.transferNodes).mock.calls[0][0]).toMatchObject({ mode: 'move', sourceRevision: 6, nodeIds: ['a'], target: { tabId: 'lt', atEnd: true } });
    await waitFor(() => expect(onClose).toHaveBeenCalled());
  });

  it('sends top-level reading-order ids with atEnd', async () => {
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 6, targetRevision: 4, layout: afterMove(['a', 'b', 'f1'], 'lt') });
    // Picked out of order, and x is inside the ticked folder f1: it goes with it.
    await chooseLab(['f1', 'x', 'b', 'a'], 'Tools');
    await fireEvent.click(btn('Move'));
    await waitFor(() => expect(api.transferNodes).toHaveBeenCalledTimes(1));
    expect(api.transferNodes).toHaveBeenCalledWith({
      mode: 'move', sourceId: 'd1', sourceRevision: 5, nodeIds: ['a', 'b', 'f1'],
      targetId: 'lab', targetRevision: 3, target: { tabId: 'lt', atEnd: true }
    });
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    await waitFor(() => expect(get(session)!.baseRevision).toBe(6));
    expect(nodeIn(draft(), 'a')).toBeUndefined();
  });

  it.each(['Move', 'Copy'] as const)('%s shows its spinner while it is on its way, and the other button does not', async (mode) => {
    let end: () => void = () => {};
    vi.mocked(api.transferNodes).mockImplementation(() => new Promise((_, no) => (end = () => no(new Error('stopped by the test')))));
    await chooseLab(['a'], 'Tools');
    await fireEvent.click(btn(mode));
    await waitFor(() => expect(btn(mode)).toHaveAttribute('aria-busy', 'true')); // the shared buttons' spinner
    const rest = btn(mode === 'Move' ? 'Copy' : 'Move');
    expect(rest).toBeDisabled();
    expect(rest).not.toHaveAttribute('aria-busy');
    end();
    await waitFor(() => expect(btn(mode)).toBeEnabled());
    expect(btn(mode)).not.toHaveAttribute('aria-busy');
  });

  it('failure toasts with its reason, leaves the draft untouched and the dialog open', async () => {
    vi.mocked(api.transferNodes).mockRejectedValue(api.withHttpStatus(new Error('boom'), 400));
    const err = vi.spyOn(toast, 'error');
    const before = draft();
    await chooseLab(['a', 'b'], 'Main');
    await fireEvent.click(btn('Move'));
    await waitFor(() => expect(err).toHaveBeenCalledWith(expect.stringContaining('boom')));
    expect(err.mock.calls.at(-1)![0]).toContain('"Lab"');
    expect(err.mock.calls.at(-1)![0]).toContain('nothing was moved');
    expect(draft()).toBe(before);
    expect(get(session)!.baseRevision).toBe(5);
    expect(get(session)!.crossMove).toBeUndefined();
    expect(onClose).not.toHaveBeenCalled();
  });

  it("a destination the other dashboard can't take says why before sending, and nothing can be sent", async () => {
    const full = lab();
    full.tabs[1].items = Array.from({ length: 4999 }, (_, i) => tile(`n${i}`, at((i % 12) * 2, Math.floor(i / 12) * 2)));
    setLayout([home(), other(), full]);
    await chooseLab(['a', 'b'], 'Main');
    expect(screen.getByText(/a dashboard holds at most 5,000\. Choose another destination\./)).toBeInTheDocument();
    expect(screen.getByText(/on "Lab"/)).toBeInTheDocument();
    expect(btn('Move')).toBeDisabled();
    expect(btn('Copy')).toBeDisabled();
    await fireEvent.click(btn('Move'));
    expect(api.transferNodes).not.toHaveBeenCalled();
  });

  it("refused before sending, naming the dashboard, when called directly too (the server isn't asked)", async () => {
    const full = lab();
    full.tabs[1].items = Array.from({ length: 4999 }, (_, i) => tile(`n${i}`, at((i % 12) * 2, Math.floor(i / 12) * 2)));
    setLayout([home(), other(), full]);
    const err = vi.spyOn(toast, 'error');
    expect(await transferSelection(['a', 'b'], 'move', 'lab', { tabId: 'lm' })).toBe(false);
    expect(err.mock.calls[0][0]).toMatch(/Can't move the 2 tiles to "Lab": .*on "Lab".* Nothing was moved\./);
    expect(await transferSelection(['a'], 'copy', 'lab', { tabId: 'lm' })).toBe(false);
    expect(err.mock.calls[1][0]).toMatch(/Can't copy the tile to "Lab": .* Nothing was copied\./);
    expect(api.transferNodes).not.toHaveBeenCalled();
  });

  it('a move while an Undo of a move is under way is refused, saying why', async () => {
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 6, targetRevision: 4, layout: afterMove(['a'], 'lm') });
    expect(await transferSelection(['a'], 'move', 'lab', { tabId: 'lm' })).toBe(true);
    await waitFor(() => expect(get(crossMoveUndoable)).toBe(true));
    vi.mocked(api.undoTransfer).mockReturnValue(new Promise(() => {}));
    void undoCrossMove();
    const info = vi.spyOn(toast, 'info');
    vi.mocked(api.transferNodes).mockClear();
    await chooseLab(['b'], 'Tools');
    await fireEvent.click(btn('Move'));
    await waitFor(() => expect(info).toHaveBeenCalledWith('Undoing the move\u2026 Wait for it to finish, then try again.'));
    expect(api.transferNodes).not.toHaveBeenCalled();
  });

  it('success toast has Undo', async () => {
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 6, targetRevision: 4, layout: afterMove(['a', 'b'], 'lm') });
    await chooseLab(['a', 'b'], 'Main');
    await fireEvent.click(btn('Move'));
    await waitFor(() => expect(toasts().some((t) => t.action?.label === 'Undo')).toBe(true));
    const t = toasts().find((x) => x.action?.label === 'Undo')!;
    expect(t.type).toBe('success');
    expect(t.message).toBe('Moved the 2 tiles to "Lab \u203a Main" and saved both dashboards.');
    expect(get(crossMoveUndoable)).toBe(true);
    expect(get(session)!.crossMove).toMatchObject({ label: 'the 2 tiles', where: '"Lab \u203a Main"', nodeIds: ['a', 'b'] });

    // Undo sends both dashboards' exact pre-move copies, at the revisions the move left.
    vi.mocked(api.undoTransfer).mockResolvedValue({
      sourceRevision: 7, targetRevision: 5,
      layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...home(), revision: 7 }, other(), { ...lab(), revision: 5 }] }
    });
    const ok = vi.spyOn(toast, 'success');
    t.action!.onClick();
    await waitFor(() => expect(api.undoTransfer).toHaveBeenCalledTimes(1));
    expect(api.undoTransfer).toHaveBeenCalledWith({
      source: { id: 'd1', revision: 6, dashboard: home() },
      target: { id: 'lab', revision: 4, dashboard: lab() }
    });
    await waitFor(() => expect(ok).toHaveBeenCalledWith('Moved the 2 tiles back from "Lab \u203a Main"'));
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

  it('the move\'s message loses its Undo when edit mode is left (Task 9.98): it could only be refused', async () => {
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 6, targetRevision: 4, layout: afterMove(['a', 'b'], 'lm') });
    expect(await transferSelection(['a', 'b'], 'move', 'lab', { tabId: 'lm' })).toBe(true);
    const said = () => toasts().find((t) => t.message.startsWith('Moved the 2 tiles to'));
    expect(said()?.action?.label).toBe('Undo');
    abandon();
    expect(said()).toBeTruthy();
    expect(said()?.action).toBeUndefined();
  });

  it('after a move the selection clears and keyboard focus goes to the nearest item that stayed', async () => {
    // A canvas with the items' tick boxes, as the editor draws them.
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
      tickNode('b');
      vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 6, targetRevision: 4, layout: afterMove(['a', 'b'], 'lt') });
      await chooseLab(['a', 'b'], 'Tools');
      await fireEvent.click(btn('Move'));
      await waitFor(() => expect(onClose).toHaveBeenCalled());
      expect(get(selectedNodes).size).toBe(0);
      await waitFor(() => expect(document.activeElement).toBe(canvas.querySelector('[data-node-id="f1"] [data-tick-box]')));
    } finally {
      canvas.remove();
    }
  });
});

describe('the move itself: the editor waits for it, and an unknown result is said as unknown', () => {
  const BUSY = 'Moving to "Lab › Main"…';

  it('while the move is on its way, every edit, undo, redo and an earlier move’s Undo are refused with that reason', async () => {
    // An earlier move, whose Undo is still offered.
    vi.mocked(api.transferNodes).mockResolvedValueOnce({ sourceRevision: 6, targetRevision: 4, layout: afterMove(['a'], 'lt') });
    expect(await transferSelection(['a'], 'move', 'lab', { tabId: 'lt' })).toBe(true);
    expect(get(crossMoveUndoable)).toBe(true);
    // The next move hangs until answered.
    let answer!: (v: Awaited<ReturnType<typeof api.transferNodes>>) => void;
    vi.mocked(api.transferNodes).mockReturnValueOnce(new Promise((r) => { answer = r; }));
    const pending = transferSelection(['b'], 'move', 'lab', { tabId: 'lm' });
    await Promise.resolve();
    expect(get(sessionBusy)).toBe(BUSY);
    const info = vi.spyOn(toast, 'info');
    const was = get(session)!;
    expect(apply('edit', (d) => updateNode(d, 'fa', { name: 'zz' } as Partial<TreeItem>))).toBe(false);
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
    h.tabs.forEach((t) => (t.items = t.items.filter((n) => n.id !== 'b')));
    h.revision = 7;
    two.dashboards[2].revision = 5;
    answer({ sourceRevision: 7, targetRevision: 5, layout: two });
    expect(await pending).toBe(true);
    expect(get(sessionBusy)).toBeNull();
    expect(get(session)!.baseRevision).toBe(7);
    expect(get(crossMoveUndoable)).toBe(true);
    expect(apply('edit', (d) => updateNode(d, 'fa', { name: 'zz' } as Partial<TreeItem>))).toBe(true);
  });

  it('no HTTP answer: it says HOPS can’t tell whether they moved (never "nothing was moved"), reloads, and offers no Undo', async () => {
    vi.mocked(api.transferNodes).mockRejectedValue(new TypeError('Failed to fetch'));
    vi.mocked(api.getConfig).mockClear();
    const err = vi.spyOn(toast, 'error');
    expect(await transferSelection(['a', 'b'], 'move', 'lab', { tabId: 'lm' })).toBe(false);
    expect(err).toHaveBeenCalledWith(
      "No clear answer came back from HOPS. HOPS couldn't tell whether the tiles and folders were moved, so the dashboards are being reloaded to show where they are now."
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
    const e = new Error('HOPS hit a problem. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts).');
    vi.mocked(api.transferNodes).mockRejectedValue(api.withHttpStatus(body ? api.withHopsAnswer(e) : e, status));
    vi.mocked(api.getConfig).mockClear();
    const err = vi.spyOn(toast, 'error');
    expect(await transferSelection(['a'], 'move', 'lab', { tabId: 'lm' })).toBe(false);
    expect(err).toHaveBeenCalledWith(expect.stringMatching(/^An error came from between this browser and HOPS, not from HOPS itself\. HOPS couldn't tell whether the tiles and folders were moved/));
    expect(err.mock.calls.some(([m]) => /nothing was moved/.test(String(m)))).toBe(false);
    expect(api.getConfig).toHaveBeenCalled();
  });

  it("HOPS's own refusal (a 500 with its error body, or a 4xx) is certain: nothing was moved", async () => {
    vi.mocked(api.transferNodes).mockRejectedValue(api.withHttpStatus(api.withHopsAnswer(new Error('disk full')), 500));
    const err = vi.spyOn(toast, 'error');
    expect(await transferSelection(['a'], 'move', 'lab', { tabId: 'lm' })).toBe(false);
    expect(err).toHaveBeenCalledWith("Couldn't move the tile to \"Lab\"; nothing was moved: disk full");
  });

  it('no answer within the time limit: the editor stops waiting, says so, reloads; a late answer is said, never applied', async () => {
    vi.useFakeTimers();
    try {
      let answer!: (v: Awaited<ReturnType<typeof api.transferNodes>>) => void;
      vi.mocked(api.transferNodes).mockReturnValue(new Promise((r) => { answer = r; }));
      vi.mocked(api.getConfig).mockClear();
      const err = vi.spyOn(toast, 'error');
      const pending = transferSelection(['a'], 'move', 'lab', { tabId: 'lm' });
      await Promise.resolve();
      expect(get(sessionBusy)).toBe(BUSY);
      expect(TRANSFER_TIMEOUT_MS).toBeLessThanOrEqual(30_000);
      await vi.advanceTimersByTimeAsync(TRANSFER_TIMEOUT_MS);
      expect(await pending).toBe(false);
      expect(get(sessionBusy)).toBeNull();
      expect(err).toHaveBeenCalledWith(expect.stringMatching(/^Moving is taking too long, so the editor has stopped waiting\. HOPS couldn't tell whether the tiles and folders were moved/));
      expect(api.getConfig).toHaveBeenCalled();
      // The late answer: said, the layout reloaded, the session never moved onto it.
      const info = vi.spyOn(toast, 'info');
      vi.mocked(api.getConfig).mockClear();
      answer({ sourceRevision: 6, targetRevision: 4, layout: afterMove(['a'], 'lm') });
      await vi.advanceTimersByTimeAsync(0);
      expect(info).toHaveBeenCalledWith('The tiles and folders were moved after all; the dashboards have been reloaded.');
      expect(api.getConfig).toHaveBeenCalled();
      expect(get(session)!.baseRevision).toBe(5);
      expect(get(session)!.crossMove).toBeUndefined();
    } finally {
      vi.useRealTimers();
    }
  });
});

describe('A35-2: the dialog stays open while its own move or copy is on its way', () => {
  const dialog = () => screen.getByRole('dialog', { name: 'Move or copy' });
  const closers: [string, () => Promise<unknown>][] = [
    ['Cancel', () => fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))],
    ['the ×', () => fireEvent.click(screen.getByRole('button', { name: 'Close' }))],
    ['Escape', () => fireEvent.keyDown(dialog(), { key: 'Escape' })]
  ];

  /** Every way to close it, while `what` waits for its answer: none closes it. */
  async function tryAll() {
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeDisabled();
    for (const [, close] of closers) await close();
    expect(onClose).not.toHaveBeenCalled();
  }

  it('Cancel, the × and Escape do nothing while a move is on its way; its end closes the dialog once', async () => {
    let answer!: (v: Awaited<ReturnType<typeof api.transferNodes>>) => void;
    vi.mocked(api.transferNodes).mockReturnValue(new Promise((r) => { answer = r; }));
    await chooseLab(['a'], 'Tools');
    await fireEvent.click(btn('Move'));
    await waitFor(() => expect(api.transferNodes).toHaveBeenCalledTimes(1));
    await tryAll();
    answer({ sourceRevision: 6, targetRevision: 4, layout: afterMove(['a'], 'lt') });
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
  });

  it('a move that failed lets go: the dialog can be closed again', async () => {
    vi.mocked(api.transferNodes).mockRejectedValue(api.withHttpStatus(new Error('boom'), 400));
    await chooseLab(['a'], 'Tools');
    await fireEvent.click(btn('Move'));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Cancel' })).toBeEnabled());
    expect(onClose).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('nor while the Save it offers is on its way', async () => {
    apply('edit', (d) => updateNode(d, 'b', { name: 'changed' } as Partial<TreeItem>));
    let answer!: (v: { revision: number }) => void;
    vi.mocked(api.saveDashboard).mockReturnValue(new Promise((r) => { answer = r; }));
    await chooseLab(['a'], 'Tools');
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalled());
    try {
      await tryAll();
    } finally {
      answer({ revision: 6 });
      await waitFor(() => expect(get(dirty)).toBe(false));
    }
    await waitFor(() => expect(screen.getByRole('button', { name: 'Cancel' })).toBeEnabled());
  });

  it("the move's end closes only its own dialog: one that has gone (the browser's Back) closes nothing", async () => {
    let answer!: (v: Awaited<ReturnType<typeof api.transferNodes>>) => void;
    vi.mocked(api.transferNodes).mockReturnValue(new Promise((r) => { answer = r; }));
    const { unmount } = await chooseLab(['a'], 'Tools');
    await fireEvent.click(btn('Move'));
    await waitFor(() => expect(api.transferNodes).toHaveBeenCalledTimes(1));
    unmount();
    answer({ sourceRevision: 6, targetRevision: 4, layout: afterMove(['a'], 'lt') });
    await waitFor(() => expect(toasts().some((t) => t.type === 'success')).toBe(true));
    expect(onClose).not.toHaveBeenCalled();
  });
});
