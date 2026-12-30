import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, cleanup, waitFor, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';


import Dashboard from './Dashboard.svelte';
import { config } from '#lib/stores/config.ts';
import { editMode } from '#lib/stores/editMode.ts';
import { isAuthenticated } from '#lib/stores/auth.ts';
import { requestReveal, revealRequest } from '#lib/stores/reveal.ts';
import { resetFolderViewsForTests } from '#lib/stores/folderView.ts';
import { resetOpenInPlaceForTests } from '#lib/stores/openInPlace.ts';
import { toast } from '#lib/stores/toast.ts';
import { begin, apply, resetEditSessionForTests } from '#lib/stores/editSession.ts';
import { liveTabSelection, clearAllSelection } from '#lib/stores/nodeSelection.ts';
import { fireEvent } from '@testing-library/svelte';
import type { TreeDashboard } from '#lib/types/layout.ts';

// Locate (search, Dead links, Duplicates, Check all links, Blocked status checks, helpers' and icons'
// where-used: all showOnDashboard) arriving at a dashboard with edit mode on, before this dashboard's
// edit session (its draft) is ready. The reveal waits for the draft, never searching an empty tab list.

class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width: 1440 } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}

const entry = (id: string, name: string) => ({ id, name, link: { url: 'http://x.test', openMode: 'newtab' as const, statusCheck: false }, icon: '', size: 'medium' as const });
const tile = (id: string, name: string, x = 0, y = 0): any => ({ kind: 'link', ...entry(id, name), placement: { x, y } });
const folder = (id: string, name: string, children: any[], open = true): any => ({
  kind: 'folder', id, name, folder: { open, contentSize: 'medium', items: children.map(({ placement: _p, ...c }) => c), showTitle: true, stopsStatusChecks: false }, size: 'medium', placement: { x: 0, y: 4, w: 16, h: 12 }
});

const d1: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
  id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1,
  tabs: [
    { id: 't1', name: 'Main', stopsStatusChecks: false, items: [tile('m1', 'MainTile')] },
    { id: 't2', name: 'Grid', stopsStatusChecks: false, items: [tile('s1', 'SecondTile'), folder('box', 'Box', [tile('in1', 'Inside')], false)] }
  ]
};
const d2: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
  id: 'd2', name: 'Other', path: '/other', position: 0, revision: 1,
  tabs: [{ id: 'o1', name: 'Only', stopsStatusChecks: false, items: [tile('o1t', 'OtherTile')] }]
};

const errors = () => get(toast).filter((t) => t.type === 'error').map((t) => t.message);
const cell = (c: HTMLElement, id: string) => c.querySelector(`.tab-canvas [data-node-id="${id}"]`) as HTMLElement | null;

beforeEach(() => {
  vi.useRealTimers();
  resetEditSessionForTests();
  vi.stubGlobal('ResizeObserver', FakeRO);
  vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new Error('no network in tests'))));
  localStorage.clear();
  resetFolderViewsForTests();
  resetOpenInPlaceForTests();
  editMode.set(false);
  isAuthenticated.set(true);
  config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [d1, d2] });
  toast.clear();
  revealRequest.set(null);
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  editMode.set(false);
  isAuthenticated.set(false);
  config.set(null);
  revealRequest.set(null);
});

describe('Locate in edit mode waits for this dashboard\'s draft', () => {
  it('arriving with edit mode on and no session yet: the draft comes a moment later and the tile is found', async () => {
    editMode.set(true); // edit mode on (e.g. left on in Settings), no session for this dashboard yet
    requestReveal({ dashboardId: 'd1', tabId: 't2', folderIds: ['box'], tileId: 'in1' });
    const { container } = render(Dashboard, { dashboard: d1 });
    await tick();
    // The tab bar shows the saved tabs meanwhile, never an empty bar.
    expect(screen.getByRole('tab', { name: 'Switch to Grid tab' })).toBeInTheDocument();
    await new Promise((r) => setTimeout(r, 50));
    expect(errors()).toEqual([]);
    begin('d1'); // followRoute begins the session
    await waitFor(() => expect(cell(container, 'in1')).not.toBeNull());
    expect(screen.getByRole('tab', { name: 'Switch to Grid tab' }).getAttribute('aria-selected')).toBe('true');
    await waitFor(() => expect(cell(container, 'in1')!.contains(document.activeElement)).toBe(true));
    expect(errors()).toEqual([]);
  });

  it('a session still on another dashboard: the reveal waits until it moves here', async () => {
    begin('d2');
    editMode.set(true);
    requestReveal({ dashboardId: 'd1', tabId: 't2', folderIds: [], tileId: 's1' });
    const { container } = render(Dashboard, { dashboard: d1 });
    await tick();
    await new Promise((r) => setTimeout(r, 50));
    expect(errors()).toEqual([]);
    resetEditSessionForTests();
    begin('d1');
    await waitFor(() => expect(cell(container, 's1')).not.toBeNull());
    expect(errors()).toEqual([]);
  });

  it('the draft never comes and edit mode turns off: it is shown from the saved tabs', async () => {
    editMode.set(true);
    requestReveal({ dashboardId: 'd1', tabId: 't2', folderIds: [], tileId: 's1' });
    const { container } = render(Dashboard, { dashboard: d1 });
    await tick();
    editMode.set(false); // followRoute: the session couldn't begin, edit mode turns off
    await waitFor(() => expect(cell(container, 's1')).not.toBeNull());
    expect(errors()).toEqual([]);
  });

  it('the draft never comes and edit mode stays on: it says why and what to do, never "no longer on this dashboard"', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    editMode.set(true);
    requestReveal({ dashboardId: 'd1', tabId: 't2', folderIds: [], tileId: 's1' });
    render(Dashboard, { dashboard: d1 });
    await tick();
    await vi.advanceTimersByTimeAsync(6000);
    const e = errors();
    expect(e).toHaveLength(1);
    expect(e[0]).not.toMatch(/no longer on this dashboard/);
    expect(e[0]).toMatch(/edit/i);
    expect(get(revealRequest)).toBeNull();
  });

  it('a tab that is truly gone still says so', async () => {
    begin('d1');
    editMode.set(true);
    render(Dashboard, { dashboard: d1 });
    await tick();
    requestReveal({ dashboardId: 'd1', tabId: 'gone', folderIds: [], tileId: 'x' });
    await waitFor(() => expect(errors()).toEqual(["Couldn't show that tile: its tab is no longer on this dashboard."]));
  });

  // A28-12: search and Locate look for folders too.
  it('a folder that can\'t be shown is called a folder, in every one of the messages', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const folderOn = (tabId: string) => ({ dashboardId: 'd1', tabId, folderIds: ['none'], tileId: 'none', kind: 'folder' as const });
    begin('d1');
    editMode.set(true);
    apply('Delete tab', (d) => ({ ...d, tabs: d.tabs.filter((t) => t.id !== 't2') }));
    const { unmount } = render(Dashboard, { dashboard: d1 });
    await tick();
    requestReveal(folderOn('gone'));
    await waitFor(() => expect(errors()).toEqual(["Couldn't show that folder: its tab is no longer on this dashboard."]));
    toast.clear();
    requestReveal(folderOn('t2'));
    await waitFor(() => expect(errors()).toEqual([
      "Couldn't show that folder: its tab is deleted in your unsaved changes. Use Undo or Discard in the edit toolbar to get it back."
    ]));
    toast.clear();
    requestReveal(folderOn('t1'));
    await waitFor(() => expect(errors()).toEqual([
      "Couldn't show that folder: it may have been moved or removed — reload and try again."
    ]), { timeout: 5000 });
    unmount();
    toast.clear();

    // Editing that never starts: to someone who came from search, "choose Locate again" means nothing.
    resetEditSessionForTests();
    editMode.set(true);
    requestReveal(folderOn('t1'));
    render(Dashboard, { dashboard: d1 });
    await tick();
    await vi.advanceTimersByTimeAsync(4000);
    expect(errors()).toEqual([
      "Couldn't show that folder: edit mode is on, but editing this dashboard hasn't started. " +
        'Turn edit mode off with the pencil in the top bar, then try again.'
    ]);
  });

  it('a tab deleted in the unsaved changes says so, and how to get it back', async () => {
    begin('d1');
    editMode.set(true);
    apply('Delete tab', (d) => ({ ...d, tabs: d.tabs.filter((t) => t.id !== 't2') }));
    render(Dashboard, { dashboard: d1 });
    await tick();
    requestReveal({ dashboardId: 'd1', tabId: 't2', folderIds: [], tileId: 's1' });
    await waitFor(() => expect(errors()).toHaveLength(1));
    expect(errors()[0]).toMatch(/unsaved changes/);
    expect(errors()[0]).toMatch(/Undo|Discard/);
  });
  it('a draft that comes late, just inside the wait, cancels the fallback: no message afterwards', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    editMode.set(true);
    requestReveal({ dashboardId: 'd1', tabId: 't2', folderIds: [], tileId: 's1' });
    const { container } = render(Dashboard, { dashboard: d1 });
    await tick();
    await vi.advanceTimersByTimeAsync(2900);
    begin('d1');
    await waitFor(() => expect(cell(container, 's1')).not.toBeNull());
    await vi.advanceTimersByTimeAsync(6000);
    expect(errors()).toEqual([]);
  });

  it('a second Locate during the wait gets its own full wait', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    editMode.set(true);
    requestReveal({ dashboardId: 'd1', tabId: 't2', folderIds: [], tileId: 's1' });
    render(Dashboard, { dashboard: d1 });
    await tick();
    await vi.advanceTimersByTimeAsync(2000);
    requestReveal({ dashboardId: 'd1', tabId: 't1', folderIds: [], tileId: 'm1' });
    await tick();
    await vi.advanceTimersByTimeAsync(2000); // 4 s after the first, 2 s after the second
    expect(errors()).toEqual([]);
    expect(get(revealRequest)?.tileId).toBe('m1');
    await vi.advanceTimersByTimeAsync(1500);
    expect(errors()).toHaveLength(1);
  });

  it('Ctrl-click on a tab before the draft is ready switches to it and ticks nothing', async () => {
    clearAllSelection();
    editMode.set(true);
    render(Dashboard, { dashboard: d1 });
    await tick();
    const grid = screen.getByRole('tab', { name: 'Switch to Grid tab' });
    await fireEvent.click(grid, { ctrlKey: true });
    expect(grid.getAttribute('aria-selected')).toBe('true');
    begin('d1');
    await tick();
    expect(get(liveTabSelection)).toEqual([]);
  });
});
