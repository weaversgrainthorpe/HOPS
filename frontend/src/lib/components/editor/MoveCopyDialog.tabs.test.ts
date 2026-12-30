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

import * as api from '#lib/utils/api.ts';
import MoveCopyDialog from './MoveCopyDialog.svelte';
import { apply, dirty, holdBusy, session, setOtherTabsEditing, undo } from '#lib/stores/editSession.ts';
import { describeTabDelete, deleteTabs, duplicateTabs, transferTabs } from '#lib/editor/tabActions.ts';
import { liveTabSelection, selectTabsOnly } from '#lib/stores/nodeSelection.ts';
import { TRANSFER_TIMEOUT_MS } from '#lib/editor/editorActions.ts';
import { updateNode } from '#lib/editor/treeOps.ts';
import { toast } from '#lib/stores/toast.ts';
import { MAX_TABS } from '#lib/editor/bounds.ts';
import { setLayout, resetEditor, startSession, draft, answerConfirm, home, other, tile, at } from './editorTestKit';
import type { TreeDashboard, TreeItem } from '#lib/types/layout.ts';

// Task 18: ticked tabs, Delete N tabs, Duplicate, and Move or copy for whole tabs (the one dialog).

function lab(tabs = 2): TreeDashboard {
  return {
    id: 'lab', name: 'Lab', path: '/lab', position: 0, revision: 3, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    tabs: Array.from({ length: tabs }, (_, i) => ({
      id: `l${i}`, name: `L${i}`, stopsStatusChecks: false, items: i === 0 ? [tile('l1', at(0, 0))] : []
    }))
  };
}

const onClose = vi.fn();
const messages = () => get(toast).map((t) => t.message);
const btn = (name: 'Move' | 'Copy') => screen.getByRole('button', { name: new RegExp(`^${name}$`) });
const row = (id: string) => document.getElementById(`mc-d:${id}`)!;

/** The layout the server returns after moving tab `tabId` from d1 to the end of lab's tabs. */
function afterTabMove(tabId: string) {
  const h = home();
  const moved = h.tabs.find((t) => t.id === tabId)!;
  h.tabs = h.tabs.filter((t) => t.id !== tabId);
  const l = lab();
  l.tabs.push(moved);
  return { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...h, revision: 6 }, other(), { ...l, revision: 4 }] };
}

beforeEach(() => {
  vi.restoreAllMocks();
  resetEditor();
  onClose.mockReset();
  vi.mocked(api.transferNodes).mockReset();
  vi.mocked(api.undoTransfer).mockReset();
  vi.mocked(api.saveDashboard).mockReset();
  setLayout([home(), other(), lab()]);
  startSession();
});

describe('Delete N tabs', () => {
  it('the confirm names the tabs and counts what is on them, at any depth', () => {
    const one = describeTabDelete(draft(), ['t1']);
    expect(one.title).toBe('Delete "Main"?');
    // Main: a, b, f1 [x], c1 [y] → 4 tiles and 2 folders.
    expect(one.message).toBe('It holds 4 tiles and 2 folders. You can undo this (Ctrl+Z) until you leave edit mode.');
    expect(one.confirmText).toBe('Delete');
    const two = describeTabDelete(draft(), ['t2', 't1']);
    expect(two.title).toBe('Delete these 2 tabs?');
    expect(two.message).toBe('"Main", "Two": 2 tabs, with 6 tiles and 2 folders. You can undo this (Ctrl+Z) until you leave edit mode.');
    expect(two.confirmText).toBe('Delete 2 tabs');
  });

  it('deleting every tab is refused with the reason (a dashboard needs at least one tab); nothing asked, nothing changed', async () => {
    const before = draft();
    expect(await deleteTabs(['t1', 't2'])).toBe(false);
    expect(messages().at(-1)).toBe('Not deleted: A dashboard needs at least one tab: these are all 2 of its tabs. Untick one to keep it.');
    expect(draft()).toBe(before);
  });

  it('a tab that is not there any more: said, nothing changed', async () => {
    const before = draft();
    expect(await deleteTabs(['zz'])).toBe(false);
    expect(messages().at(-1)).toBe('Those tabs no longer exist.');
    expect(draft()).toBe(before);
  });

  it('deletes after the confirm, as one undo step; Undo brings them back ticked', async () => {
    apply('add', (d) => ({ ...d, tabs: [...d.tabs, { id: 't3', name: 'Three', stopsStatusChecks: false, items: [] }] }));
    selectTabsOnly(['t1', 't3']);
    const done = deleteTabs(['t1', 't3']);
    await answerConfirm(true);
    expect(await done).toBe(true);
    expect(draft().tabs.map((t) => t.id)).toEqual(['t2']);
    expect(get(liveTabSelection)).toEqual([]);
    expect(messages().at(-1)).toBe('Deleted 2 tabs.');
    undo();
    expect(draft().tabs.map((t) => t.id)).toEqual(['t1', 't2', 't3']);
    expect(get(liveTabSelection)).toEqual(['t1', 't3']);
  });

  it('refused at once while the editor is busy', async () => {
    const release = holdBusy('Moving to "Lab"…')!;
    expect(await deleteTabs(['t1'])).toBe(false);
    release();
  });

  it('review M5: one ticked tab deleted comes back ticked on Undo; an unticked one comes back unticked', async () => {
    selectTabsOnly(['t2']);
    const done = deleteTabs(['t2']);
    await answerConfirm(true);
    expect(await done).toBe(true);
    expect(messages().at(-1)).toBe('Deleted the tab "Two".');
    undo();
    expect(get(liveTabSelection)).toEqual(['t2']);
    selectTabsOnly([]);
    const again = deleteTabs(['t2']);
    await answerConfirm(true);
    expect(await again).toBe(true);
    undo();
    expect(draft().tabs.map((t) => t.id)).toEqual(['t1', 't2']);
    expect(get(liveTabSelection)).toEqual([]);
  });

  it('review M4: an empty tab says so', () => {
    apply('add', (d) => ({ ...d, tabs: [...d.tabs, { id: 't3', name: 'Three', stopsStatusChecks: false, items: [] }] }));
    const r = describeTabDelete(draft(), ['t3']);
    expect(r.title).toBe('Delete "Three"?');
    expect(r.message).toBe('It is empty. You can undo this (Ctrl+Z) until you leave edit mode.');
  });
});

describe('Duplicate tabs', () => {
  it('one path for 1 and N: a copy of one tab says so with Undo, unticked tabs stay unticked', () => {
    const copies = duplicateTabs(['t2']);
    expect(draft().tabs.map((t) => t.name)).toEqual(['Main', 'Two', 'Two (Copy)']);
    expect(get(liveTabSelection)).toEqual([]);
    const said = get(toast).at(-1)!;
    expect(said.message).toBe('Duplicated the tab "Two": the copy is at the end of the tab strip.');
    expect(said.action?.label).toBe('Undo');
    expect(copies).toHaveLength(1);
  });

  it('copies each at the end of the tab strip, one undo step; the copies are ticked when tabs were', () => {
    selectTabsOnly(['t1', 't2']);
    const copies = duplicateTabs(['t2', 't1']);
    expect(copies).toHaveLength(2);
    expect(draft().tabs.map((t) => t.name)).toEqual(['Main', 'Two', 'Main (Copy)', 'Two (Copy)']);
    expect(get(liveTabSelection)).toEqual(copies);
    expect(messages().at(-1)).toBe('Duplicated 2 tabs: the copies are at the end of the tab strip.');
    undo();
    expect(draft().tabs.map((t) => t.name)).toEqual(['Main', 'Two']);
  });
});

describe('Move or copy for tabs (the one dialog, a dashboard as the destination)', () => {
  it('lists dashboards only (not their tabs); this dashboard takes Copy only', async () => {
    render(MoveCopyDialog, { ids: [], tabIds: ['t2'], onClose });
    expect(screen.getByText(/Move or copy this tab to another dashboard \(at the end of its tabs\), or copy it on this one\./)).toBeInTheDocument();
    expect(screen.queryAllByRole('treeitem').map((r) => r.getAttribute('aria-expanded'))).toEqual([null, null, null]);
    expect(document.querySelector('[id^="mc-t:"]')).toBeNull();
    await fireEvent.click(row('d1'));
    expect(row('d1').textContent).toContain('Already here (copy only)');
    expect(btn('Move')).toBeDisabled();
    expect(btn('Copy')).toBeEnabled();
    await fireEvent.click(btn('Copy'));
    expect(draft().tabs.map((t) => t.name)).toEqual(['Main', 'Two', 'Two (Copy)']);
    expect(onClose).toHaveBeenCalled();
    expect(api.transferNodes).not.toHaveBeenCalled();
    // Exactly Duplicate: the same message with Undo.
    expect(get(toast).at(-1)!.message).toBe('Duplicated the tab "Two": the copy is at the end of the tab strip.');
    expect(get(toast).at(-1)!.action?.label).toBe('Undo');
  });

  it('review M2: Copy to this dashboard of ticked tabs ticks the copies, as the bar\'s Duplicate does', async () => {
    selectTabsOnly(['t2']);
    render(MoveCopyDialog, { ids: [], tabIds: ['t2'], onClose });
    await fireEvent.click(row('d1'));
    await fireEvent.click(btn('Copy'));
    const copy = draft().tabs[2].id;
    expect(get(liveTabSelection)).toEqual([copy]);
  });

  it('while the draft has unsaved changes: "Save your changes first" with Save; then the move goes ahead', async () => {
    apply('edit', (d) => updateNode(d, 'b', { name: 'changed' } as Partial<TreeItem>));
    expect(get(dirty)).toBe(true);
    render(MoveCopyDialog, { ids: [], tabIds: ['t2'], onClose });
    await fireEvent.click(row('lab'));
    expect(screen.getByText(/Save your changes first:/)).toBeInTheDocument();
    expect(btn('Move')).toBeDisabled();
    expect(btn('Copy')).toBeDisabled();
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 6 });
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(btn('Move')).toBeEnabled());
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 7, targetRevision: 4, layout: afterTabMove('t2') });
    await fireEvent.click(btn('Move'));
    await waitFor(() => expect(api.transferNodes).toHaveBeenCalledTimes(1));
    expect(vi.mocked(api.transferNodes).mock.calls[0][0]).toMatchObject({
      mode: 'move', sourceId: 'd1', sourceRevision: 6, nodeIds: [], tabIds: ['t2'], targetId: 'lab', targetRevision: 3
    });
    await waitFor(() => expect(onClose).toHaveBeenCalled());
  });

  it('a move: says where the tabs went with Undo; the source loses them; Undo puts both back (kind "tabs") and ticks them again', async () => {
    selectTabsOnly(['t2']);
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 6, targetRevision: 4, layout: afterTabMove('t2') });
    expect(await transferTabs(['t2'], 'move', 'lab')).toBe(true);
    const ok = get(toast).find((t) => t.message.startsWith('Moved the tab'))!;
    expect(ok.message).toBe('Moved the tab "Two" to "Lab" (at the end of its tabs) and saved both dashboards.');
    expect(ok.action?.label).toBe('Undo');
    expect(draft().tabs.map((t) => t.id)).toEqual(['t1']);
    expect(get(liveTabSelection)).toEqual([]);
    // Undo: the server puts both back.
    vi.mocked(api.undoTransfer).mockResolvedValue({
      sourceRevision: 7, targetRevision: 5,
      layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...home(), revision: 7 }, other(), { ...lab(), revision: 5 }] }
    });
    ok.action!.onClick();
    await waitFor(() => expect(api.undoTransfer).toHaveBeenCalledTimes(1));
    const req = vi.mocked(api.undoTransfer).mock.calls[0][0];
    expect(req.kind).toBe('tabs');
    expect(req.source.id).toBe('d1');
    expect(req.source.dashboard.tabs.map((t) => t.id)).toEqual(['t1', 't2']);
    await waitFor(() => expect(draft().tabs.map((t) => t.id)).toEqual(['t1', 't2']));
    await waitFor(() => expect(messages()).toContain('Moved the tab "Two" back from "Lab"'));
    expect(get(liveTabSelection)).toEqual(['t2']);
  });

  it('a copy to another dashboard says where, with no Undo (as for items); copies get fresh ids on the server', async () => {
    vi.mocked(api.transferNodes).mockResolvedValue({ sourceRevision: 5, targetRevision: 4, layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [home(), other(), { ...lab(), revision: 4 }] } });
    expect(await transferTabs(['t1', 't2'], 'copy', 'lab')).toBe(true);
    expect(vi.mocked(api.transferNodes).mock.calls[0][0]).toMatchObject({ mode: 'copy', tabIds: ['t1', 't2'] });
    expect(messages()).toContain('Copied the 2 tabs to "Lab" (at the end of its tabs) and saved.');
  });

  it('moving every tab of this dashboard is refused (Move off, the reason shown); Copy still works', async () => {
    render(MoveCopyDialog, { ids: [], tabIds: ['t1', 't2'], onClose });
    // Said from the start, before a destination is chosen: Move is off and why (owner, 2026-11-15).
    expect(btn('Move')).toBeDisabled();
    expect(screen.getByTestId('move-all-tabs-off').textContent).toMatch(
      /Move isn't available: a dashboard needs at least one tab, and these are all 2 of its tabs\.\s+Untick one tab to move the rest, or use Copy\./
    );
    await fireEvent.click(row('lab'));
    expect(btn('Move')).toBeDisabled();
    expect(btn('Copy')).toBeEnabled();
    // The reason is said once (above), not repeated under the destinations.
    expect(screen.queryByText(/^Can't move here: A dashboard needs at least one tab/)).toBeNull();
    expect(screen.getByTestId('move-all-tabs-off')).toBeInTheDocument();
    expect(await transferTabs(['t1', 't2'], 'move', 'lab')).toBe(false);
    expect(messages().at(-1)).toMatch(/^Can't move the 2 tabs: A dashboard needs at least one tab.*Nothing was moved\.$/);
    expect(api.transferNodes).not.toHaveBeenCalled();
  });

  it('a dashboard at its tab limit: the reason before anything is sent, both buttons off', async () => {
    resetEditor();
    setLayout([home(), other(), lab(MAX_TABS)]);
    startSession();
    render(MoveCopyDialog, { ids: [], tabIds: ['t2'], onClose });
    await fireEvent.click(row('lab'));
    expect(btn('Move')).toBeDisabled();
    expect(btn('Copy')).toBeDisabled();
    expect(screen.getByText(`That would make ${MAX_TABS + 1} tabs on "Lab"; a dashboard holds at most ${MAX_TABS}. Choose another destination.`)).toBeInTheDocument();
    expect(await transferTabs(['t2'], 'copy', 'lab')).toBe(false);
    expect(api.transferNodes).not.toHaveBeenCalled();
  });

  it('its own dashboard at its tab limit: Copy is off, so why is said, never "choose Copy" (A35-5)', async () => {
    resetEditor();
    setLayout([{ ...lab(MAX_TABS), id: 'd1', name: 'Main' }, other()]);
    startSession();
    render(MoveCopyDialog, { ids: [], tabIds: [draft().tabs[0].id], onClose });
    await fireEvent.click(row('d1'));
    expect(btn('Move')).toBeDisabled();
    expect(btn('Copy')).toBeDisabled();
    expect(screen.queryByText(/choose Copy/)).toBeNull();
    expect(screen.getByText(/a dashboard holds at most .* Choose another destination\.$/)).toBeInTheDocument();
  });

  it('a dashboard being edited elsewhere takes nothing: its row says so, the reason shows, nothing is sent', async () => {
    setOtherTabsEditing(() => new Set(['lab']));
    try {
      render(MoveCopyDialog, { ids: [], tabIds: ['t2'], onClose });
      expect(row('lab').textContent).toContain('Being edited');
      await fireEvent.click(row('lab'));
      expect(screen.getByText(/^Not moved or copied: "Lab" is being edited in another tab or window of this browser/)).toBeInTheDocument();
      expect(btn('Move')).toBeDisabled();
      expect(await transferTabs(['t2'], 'move', 'lab')).toBe(false);
      expect(messages().at(-1)).toMatch(/^Not moved: "Lab" is being edited in another tab or window of this browser/);
      expect(api.transferNodes).not.toHaveBeenCalled();
    } finally {
      setOtherTabsEditing(null);
    }
  });

  it('refused at once while the editor is busy (nothing sent)', async () => {
    const release = holdBusy('Saving…')!;
    try {
      expect(await transferTabs(['t2'], 'move', 'lab')).toBe(false);
      expect(api.transferNodes).not.toHaveBeenCalled();
    } finally {
      release();
    }
  });

  it('review M6: the other dashboard being edited in another browser (its lease): one message, nothing moved, with Take over editing', async () => {
    const offered = vi.fn();
    api.setEditLeaseRefusedHandler(offered);
    try {
      const words = "\"Lab\" is being edited in another browser (Chrome on Windows, since 10:42). Save or discard there first.";
      vi.mocked(api.transferNodes).mockRejectedValue(
        api.withHttpStatus(new api.EditLeaseError(words, 'lab', 'Lab', 'Chrome on Windows', '10:42'), 409)
      );
      const before = draft();
      const err = vi.spyOn(toast, 'error');
      expect(await transferTabs(['t2'], 'move', 'lab')).toBe(false);
      expect(offered).toHaveBeenCalledTimes(1);
      const e = offered.mock.calls[0][0] as InstanceType<typeof api.EditLeaseError>;
      expect(e.message).toBe(`Couldn't move the tab "Two" to "Lab"; nothing was moved: ${words}`);
      expect(e.dashboardId).toBe('lab');
      expect(err).not.toHaveBeenCalled(); // said once, by the Take over message
      expect(draft()).toBe(before);
    } finally {
      api.setEditLeaseRefusedHandler(null);
    }
  });

  // A26-3: whole tabs were sent, so it is the tabs HOPS isn't sure about, never "the tiles and folders".
  describe('HOPS can\'t tell whether the tabs were moved or copied', () => {
    /** t2 alone, or t2 and t3. */
    const threeTabs = () => {
      const h = home();
      h.tabs.push({ id: 't3', name: 'Three', stopsStatusChecks: false, items: [] });
      resetEditor();
      setLayout([h, other(), lab()]);
      startSession();
    };

    it.each([
      ['one tab moved', ['t2'], 'move', 'the tab was moved, so the dashboards are being reloaded to show where it is now.'],
      ['2 tabs moved', ['t2', 't3'], 'move', 'the tabs were moved, so the dashboards are being reloaded to show where they are now.'],
      ['2 tabs copied', ['t2', 't3'], 'copy', 'the tabs were copied, so the dashboards are being reloaded to show where they are now.']
    ] as const)('no answer: %s', async (_what, ids, mode, said) => {
      threeTabs();
      vi.mocked(api.transferNodes).mockRejectedValue(new TypeError('Failed to fetch'));
      expect(await transferTabs([...ids], mode, 'lab')).toBe(false);
      expect(messages().at(-1)).toBe(`No clear answer came back from HOPS. HOPS couldn't tell whether ${said}`);
    });

    it.each([
      ['done after all', true, ['t2', 't3'], 'The tabs were moved after all; the dashboards have been reloaded.'],
      ['refused after all', false, ['t2', 't3'], 'The tabs were not moved after all.'],
      ['one tab, refused after all', false, ['t2'], 'The tab was not moved after all.']
    ] as const)('no answer in time, then a late one: %s', async (_what, done, ids, said) => {
      vi.useFakeTimers();
      try {
        threeTabs();
        let settle!: () => void;
        vi.mocked(api.transferNodes).mockReturnValue(new Promise((yes, no) => {
          settle = () => (done
            ? yes({ sourceRevision: 6, targetRevision: 4, layout: afterTabMove('t2') } as never)
            : no(api.withHttpStatus(new Error('refused'), 400)));
        }));
        const pending = transferTabs([...ids], 'move', 'lab');
        await vi.advanceTimersByTimeAsync(TRANSFER_TIMEOUT_MS);
        expect(await pending).toBe(false);
        const info = vi.spyOn(toast, 'info');
        settle();
        await vi.advanceTimersByTimeAsync(0);
        expect(info).toHaveBeenCalledWith(said);
      } finally {
        vi.useRealTimers();
      }
    });
  });

  it('a refusal from the server is said with its reason; the draft is unchanged', async () => {
    vi.mocked(api.transferNodes).mockRejectedValue(api.withHttpStatus(new Error('boom'), 400));
    const before = draft();
    expect(await transferTabs(['t2'], 'move', 'lab')).toBe(false);
    expect(messages().at(-1)).toBe('Couldn\'t move the tab "Two" to "Lab"; nothing was moved: boom');
    expect(draft()).toBe(before);
    expect(get(session)!.baseRevision).toBe(5);
  });
});
