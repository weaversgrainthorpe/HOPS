import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen, fireEvent, cleanup } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), snapshot: vi.fn() }));
import { setPage as movePage } from '../../test/mocks/app/page.svelte';
const setPage = (params: Record<string, string>) =>
  movePage({ url: new URL('http://localhost/'), params, route: { id: '/' }, status: 200, error: null, data: {}, form: undefined });

vi.mock('#lib/utils/api.ts', async (orig) => ({ ...(await orig<typeof import('#lib/utils/api.ts')>()), getConfig: vi.fn(), getDashboard: vi.fn() }));
vi.mock('#lib/utils/url.ts', async (orig) => ({ ...(await orig<typeof import('#lib/utils/url.ts')>()), safeOpenUrl: vi.fn() }));
import { safeOpenUrl } from '#lib/utils/url.ts';
import { goto } from '$app/navigation';
import SearchModal from './SearchModal.svelte';
import Dashboard from './Dashboard.svelte';
import { config, otherDashboards, dashboardFetches, resetPartialLoadingForTests } from '#lib/stores/config.ts';
import * as api from '#lib/utils/api.ts';
import { isAuthenticated } from '#lib/stores/auth.ts';
import { editMode } from '#lib/stores/editMode.ts';
import { revealRequest } from '#lib/stores/reveal.ts';
import { folderViewFor, resetFolderViewsForTests } from '#lib/stores/folderView.ts';
import { openInPlaceFor, resetOpenInPlaceForTests } from '#lib/stores/openInPlace.ts';
import { toast } from '#lib/stores/toast.ts';
import { loadRecent } from '#lib/utils/recentTiles.ts';
import type { Config } from '#lib/types/index.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width: 1440 } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}

const tile = (id: string, name: string, extra: any = {}): any => ({
  kind: 'link', id, name, link: { url: 'http://deep.test/' + id, statusCheck: false }, icon: '', size: 'medium',
  placement: { x: 0, y: 0 }, ...extra
});
const folder = (id: string, name: string, open: boolean, children: any[]): any => ({
  kind: 'folder', id, name, size: 'medium', placement: { x: 0, y: 2, w: 8, h: 6 },
  // folder contents have no placements
  folder: { open, contentSize: 'medium', showTitle: true, stopsStatusChecks: false, items: children.map(({ placement: _p, ...c }) => c) }
});

// Tab "Second" > Outer (collapsed) > Mid (expanded) > Inner (collapsed) > "Deep Thing"
const layoutD1: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
  id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1,
  tabs: [
    { id: 't1', name: 'Main', stopsStatusChecks: false, items: [tile('top', 'Top Tile')] },
    { stopsStatusChecks: false,
      id: 't2', name: 'Second',
      items: [
        folder('outer', 'Outer', false, [
          folder('mid', 'Mid', true, [
            folder('inner', 'Inner', false, [tile('deep', 'Deep Thing')])
          ])
        ])
      ]
    }
  ]
};
const legacy = layoutD1; // the route's dashboard

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', FakeRO);
  vi.clearAllMocks();
  setPage({});
  localStorage.clear();
  resetFolderViewsForTests();
  resetOpenInPlaceForTests();
  revealRequest.set(null);
  editMode.set(false);
  config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [layoutD1] } as Config);
});
afterEach(() => {
  // Unmount first, so nothing re-renders after the stubs (ResizeObserver) are removed.
  cleanup();
  vi.unstubAllGlobals();
  revealRequest.set(null);
  config.set(null);
  isAuthenticated.set(false);
});

describe('SearchModal recursive search', () => {
  it('SearchModal: finds a tile 3 levels deep, shows its path, opens the folder chain in place on select', async () => {
    const { container } = render(Dashboard, { dashboard: legacy });
    await tick();
    expect(container.querySelector('.tab-canvas[data-tab-id="t1"]')).not.toBeNull();

    const onClose = vi.fn();
    render(SearchModal, { onClose });
    await tick();
    const input = screen.getByRole('textbox', { name: /search tiles/i });
    await fireEvent.input(input, { target: { value: 'deep' } });
    await tick();

    const result = screen.getByRole('button', { name: /Deep Thing/ });
    expect(result).toHaveTextContent('Second › Outer › Mid › Inner');

    // A plain click locates it (owner 2026-11-24): it never opens the address.
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    await fireEvent.click(result);
    expect(open).not.toHaveBeenCalled();
    open.mockRestore();
    expect(onClose).toHaveBeenCalled();
    // Switched to the tile's tab, opened the outermost folder and each folder inside it in place,
    // down to Inner (as if the user had done it) — nothing pops over.
    await vi.waitFor(() => expect(container.querySelector('.tab-canvas[data-tab-id="t2"]')).not.toBeNull());
    await vi.waitFor(() => expect(get(folderViewFor('d1'))).toEqual({ outer: true }));
    expect(get(openInPlaceFor('d1'))).toEqual({ outer: 'mid', mid: 'inner' });
    await vi.waitFor(() => expect(container.querySelector('.tab-canvas [data-node-id="deep"]')).not.toBeNull()); // in place
    // ...and focused the tile.
    await vi.waitFor(() => {
      const active = document.activeElement as HTMLElement | null;
      expect(active?.closest('[data-node-id="deep"]')).not.toBeNull();
    });
    // Navigation only when the tile is on another dashboard (the page here is "/").
    expect(goto).toHaveBeenCalledWith('/home');
  });

  it('result names and paths are text, never markup', async () => {
    const evil = '<img src=x onerror=alert(1)>';
    config.update((c) => ({
      ...c!,
      dashboards: [{ ...layoutD1, tabs: [{ id: 't1', name: evil, stopsStatusChecks: false, items: [tile('x', 'Evil ' + evil)] }] }]
    }));
    render(SearchModal, { onClose: () => {} });
    await tick();
    await fireEvent.input(screen.getByRole('textbox', { name: /search tiles/i }), { target: { value: 'evil' } });
    await tick();
    expect(document.querySelector('.search-results img')).toBeNull();
    expect(screen.getByRole('button', { name: /Evil/ })).toHaveTextContent(evil);
  });
});

describe('SearchModal scope', () => {
  const layoutD2: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'd2', name: 'Lab', path: '/lab', position: 0, revision: 1,
    tabs: [{ id: 'u1', name: 'Bench', stopsStatusChecks: false, items: [tile('other', 'Other Dash Tile')] }]
  };
  const twoDashboards = () =>
    config.update((c) => ({ ...c!, dashboards: [layoutD1, layoutD2] }));
  const type = async (v: string) => {
    await fireEvent.input(screen.getByRole('textbox', { name: /search/i }), { target: { value: v } });
    await tick();
  };

  it('on a dashboard page: only that dashboard is searched, at any depth', async () => {
    twoDashboards();
    setPage({ dashboard: 'home' });
    render(SearchModal, { onClose: () => {} });
    await tick();
    expect(screen.getByRole('heading', { name: 'Search this dashboard' })).toBeInTheDocument();
    await type('other dash');
    expect(screen.queryByRole('button', { name: /Other Dash Tile/ })).toBeNull();
    await type('deep');
    expect(screen.getByRole('button', { name: /Deep Thing/ })).toHaveTextContent('Second › Outer › Mid › Inner');
  });

  it('on a decoded multi-word dashboard path the scope still resolves', async () => {
    config.update((c) => ({
      ...c!, dashboards: [{ ...layoutD1, path: '/my dash' }, layoutD2]
    }));
    setPage({ dashboard: 'my dash' });
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('other dash');
    expect(screen.queryByRole('button', { name: /Other Dash Tile/ })).toBeNull();
    await type('top');
    expect(screen.getByRole('button', { name: /Top Tile/ })).toBeInTheDocument();
  });

  it('elsewhere: searches all dashboards and shows dashboard names', async () => {
    twoDashboards();
    render(SearchModal, { onClose: () => {} });
    await tick();
    expect(screen.getByRole('heading', { name: 'Search all dashboards' })).toBeInTheDocument();
    await type('t');
    expect(screen.getByRole('button', { name: /Other Dash Tile/ })).toHaveTextContent('Lab');
    expect(screen.getByRole('button', { name: /Top Tile/ })).toHaveTextContent('Home');
  });

  it('more than 50 matches: says how many it is showing of how many', async () => {
    const many = Array.from({ length: 73 }, (_, i) => tile(`m${i}`, `Many ${i}`));
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...layoutD1, tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: many }] }] } as Config);
    render(SearchModal, { onClose: vi.fn() });
    await tick();
    const input = screen.getByRole('textbox', { name: /search tiles/i });
    await fireEvent.input(input, { target: { value: 'many' } });
    await tick();
    expect(screen.getAllByRole('button', { name: /Many \d+/ })).toHaveLength(50);
    expect(screen.getByRole('status')).toHaveTextContent('Showing the first 50 of 73 matches');
    await fireEvent.input(input, { target: { value: 'many 7' } });
    await tick();
    expect(screen.queryByText(/Showing the first/)).toBeNull();
  });

  it('with no document loaded (failed load) the visible alert shows, not "no matches"', async () => {
    config.set(null);
    setPage({ dashboard: 'home' });
    render(SearchModal, { onClose: () => {} });
    await tick();
    expect(screen.getByRole('alert')).toHaveTextContent(/unavailable/i);
  });
});

describe('SearchModal closing', () => {
  it('the close button is the standard × every dialog has (shared CloseButton), named Close search; no Esc box', async () => {
    const onClose = vi.fn();
    render(SearchModal, { onClose });
    await tick();
    const close = screen.getByRole('button', { name: 'Close search' });
    // The same button as Modal's: its class, its × icon and its tip.
    expect(close).toHaveClass('close-btn');
    expect(close.getAttribute('title')).toBe('Close search (Esc)');
    expect(close.querySelector('kbd')).toBeNull();
    // At the head's right end, after the title (as in every dialog).
    expect(document.querySelector('.search-head')?.contains(close)).toBe(true);
    await fireEvent.click(close);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('Escape closes from a non-input element in the panel, once', async () => {
    const onClose = vi.fn();
    render(SearchModal, { onClose });
    await tick();
    await fireEvent.keyDown(screen.getByRole('button', { name: 'Close search' }), { key: 'Escape' });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('Escape with focus outside the panel closes it', async () => {
    const onClose = vi.fn();
    render(SearchModal, { onClose });
    await tick();
    await fireEvent.keyDown(document.body, { key: 'Escape' });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  // A29-6: as every other window (utils/focusTrap).
  it('Tab stays inside Search, and closing it puts the focus back where it was', async () => {
    const from = document.createElement('button');
    document.body.appendChild(from);
    from.focus();
    const { unmount } = render(SearchModal, { onClose: () => {} });
    const input = screen.getByRole('textbox', { name: /search/i });
    await vi.waitFor(() => expect(document.activeElement).toBe(input));
    await fireEvent.input(input, { target: { value: 'tile' } });
    await tick();
    const buttons = [...document.querySelectorAll<HTMLElement>('.search-panel button')];
    const last = document.querySelector<HTMLElement>('.search-results li:last-child button')!;
    last.focus();
    await fireEvent.keyDown(last, { key: 'Tab' });
    expect(document.activeElement).toBe(buttons[0]);
    await fireEvent.keyDown(buttons[0], { key: 'Tab', shiftKey: true });
    expect(document.activeElement).toBe(last);
    unmount();
    expect(document.activeElement).toBe(from);
    from.remove();
  });

  it('Escape does not close search under a dialog opened on top of it', async () => {
    const onClose = vi.fn();
    render(SearchModal, { onClose });
    const top = document.createElement('div');
    top.setAttribute('role', 'dialog');
    top.setAttribute('aria-modal', 'true');
    document.body.appendChild(top);
    await tick();
    await fireEvent.keyDown(document.body, { key: 'Escape' });
    expect(onClose).not.toHaveBeenCalled();
    top.remove();
  });
});

describe('SearchModal open vs show', () => {
  const type = async (v: string) => {
    await fireEvent.input(screen.getByRole('textbox', { name: /search/i }), { target: { value: v } });
    await tick();
  };
  const key = (init: KeyboardEventInit) => fireEvent.keyDown(screen.getByRole('textbox', { name: /search/i }), init);

  it('Enter opens the tile (plain url) without revealing; Escape closes', async () => {
    const onClose = vi.fn();
    render(SearchModal, { onClose });
    await tick();
    await type('deep');
    await key({ key: 'Enter' });
    expect(safeOpenUrl).toHaveBeenCalledWith('http://deep.test/deep', '_blank');
    expect(get(revealRequest)).toBeNull();
    expect(onClose).toHaveBeenCalled();
    onClose.mockClear();
    await key({ key: 'Escape' });
    expect(onClose).toHaveBeenCalled();
  });

  it('Enter on a remote script tile shows and clicks it on its dashboard (it runs there), never opening an address', async () => {
    config.set({
      format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
      dashboards: [{ ...layoutD1, tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [tile('s1', 'Backup script', { kind: 'script', link: undefined, script: { action: 'backup', computer: '', showOutput: true, whenClicked: 'run', signedInOnly: true } })] }] }]
    } as Config);
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('backup');
    await key({ key: 'Enter' });
    expect(safeOpenUrl).not.toHaveBeenCalled();
    expect(get(revealRequest)).toMatchObject({ tileId: 's1', kind: 'tile', activate: true });
  });

  // A29-1: the upgrade keeps a 2.x tile's address HOPS doesn't open, and a tile may have none: Enter says so, as a click does.
  it.each([
    ['rdp://pc.lan', "its address isn't a web, FTP, SSH or email address. Edit the tile and fix its address"],
    ['ssh://', "its address isn't a web, FTP, SSH or email address. Edit the tile and fix its address"],
    ['', 'it has no address yet. Edit the tile and add one']
  ])('Enter on a tile that can\'t open (address "%s") shows it with its own message, and it isn\'t counted as used', async (url, why) => {
    const said = vi.spyOn(toast, 'error');
    const doc = { ...layoutD1, tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [tile('old', 'Old PC', { link: { url, statusCheck: false } })] }] };
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [doc] } as Config);
    render(Dashboard, { dashboard: doc });
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('old');
    await key({ key: 'Enter' });
    await vi.waitFor(() => expect(said).toHaveBeenCalledWith(`"Old PC" didn't open: ${why}.`));
    expect(said).toHaveBeenCalledTimes(1);
    expect(safeOpenUrl).not.toHaveBeenCalled();
    expect(loadRecent('d1')).toEqual([]);
    said.mockRestore();
  });

  it('Enter and Escape that end a word being composed (Japanese, Chinese) open and close nothing', async () => {
    const onClose = vi.fn();
    render(SearchModal, { onClose });
    await tick();
    await type('deep');
    await key({ key: 'Enter', isComposing: true });
    await key({ key: 'Escape', isComposing: true });
    expect(safeOpenUrl).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('Shift+Enter shows it: tab, folder chain and tile in the reveal request', async () => {
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('deep');
    await key({ key: 'Enter', shiftKey: true });
    expect(safeOpenUrl).not.toHaveBeenCalled();
    expect(get(revealRequest)).toMatchObject({ tabId: 't2', folderIds: ['outer', 'mid', 'inner'], tileId: 'deep', kind: 'tile' });
  });

  it('a folder is a result; Enter shows (opens) it', async () => {
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('inner');
    expect(screen.getByRole('button', { name: /Inner/ })).toHaveTextContent('Second › Outer › Mid › Inner');
    await key({ key: 'Enter' });
    expect(safeOpenUrl).not.toHaveBeenCalled();
    expect(get(revealRequest)).toMatchObject({ kind: 'folder', folderIds: ['outer', 'mid', 'inner'], tileId: 'inner' });
  });

  // A29-3: type a name and press Enter opens the best match, wherever the highlight or the mouse was before.
  const highlighted = () => [...document.querySelectorAll('.search-results li')].findIndex((li) => li.classList.contains('selected'));
  it('typing on puts the highlight back on the best match', async () => {
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('t');
    await key({ key: 'ArrowDown' });
    expect(highlighted()).toBe(1);
    await type('e');
    expect(document.querySelectorAll('.search-results li').length).toBeGreaterThan(1);
    expect(highlighted()).toBe(0);
  });
  it('results drawn under a mouse that rests move no highlight; moving the mouse does', async () => {
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('t');
    const row = document.querySelectorAll('.search-results li')[1].querySelector('button')!;
    await fireEvent.mouseEnter(row);
    expect(highlighted()).toBe(0);
    await fireEvent.mouseMove(row);
    expect(highlighted()).toBe(1);
  });

  it('arrow keys move the selection', async () => {
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('t'); // Top Tile, Deep Thing, ...
    await key({ key: 'ArrowDown' });
    const selected = document.querySelector('.search-results li.selected');
    expect(selected).toBe(document.querySelectorAll('.search-results li')[1]);
  });
  // A29-4: the highlight is what Enter opens, so it is always in sight.
  it('an arrow key scrolls the highlighted result into view', async () => {
    const scrolled: { row: Element; to: unknown }[] = [];
    const before = Element.prototype.scrollIntoView;
    Element.prototype.scrollIntoView = function (this: Element, to?: unknown) { scrolled.push({ row: this, to }); };
    try {
      render(SearchModal, { onClose: () => {} });
      await tick();
      await type('t');
      const rows = document.querySelectorAll('.search-results li');
      await key({ key: 'ArrowDown' });
      await tick();
      expect(scrolled).toEqual([{ row: rows[1], to: { block: 'nearest' } }]);
      await key({ key: 'ArrowUp' });
      await key({ key: 'ArrowUp' }); // from the first to the last
      await tick();
      expect(scrolled.at(-1)).toEqual({ row: rows[rows.length - 1], to: { block: 'nearest' } });
    } finally {
      Element.prototype.scrollIntoView = before;
    }
  });
});

describe('SearchModal while the other dashboards are still arriving', () => {
  // The page holds the open dashboard (Home) in full and Lab only as an index entry.
  const labIndex = { id: 'd2', name: 'Lab', path: '/lab', position: 0, adminOnly: false, revision: 1, partial: true } as unknown as TreeDashboard;
  const labFull: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'd2', name: 'Lab', path: '/lab', position: 0, revision: 1,
    tabs: [{ id: 'u1', name: 'Bench', stopsStatusChecks: false, items: [tile('other', 'Other Dash Tile')] }]
  };
  const type = async (v: string) => {
    await fireEvent.input(screen.getByRole('textbox', { name: /search/i }), { target: { value: v } });
    await tick();
  };
  beforeEach(() => {
    resetPartialLoadingForTests();
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [layoutD1, labIndex] } as Config);
  });

  it('the search box only promises what is loaded, until everything is', async () => {
    otherDashboards.set('loading');
    render(SearchModal, { onClose: () => {} });
    await tick();
    const box = screen.getByRole('textbox', { name: /search/i });
    expect(screen.getByRole('heading')).toHaveTextContent('Search the loaded dashboards');
    expect(box).toHaveAccessibleName(expect.stringContaining('Search the loaded dashboards'));
    expect(box).toHaveAccessibleName(expect.stringContaining('Home'));
    expect(screen.getByText(/Not searched yet \(still loading\): "Lab"\./)).toBeInTheDocument();
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [layoutD1, labFull] } as Config);
    await tick();
    expect(screen.getByRole('heading')).toHaveTextContent('Search all dashboards');
    expect(screen.queryByText(/Not searched/)).toBeNull();
  });

  it('while loading: says so, searches the open dashboard meanwhile and labels the results as from it only', async () => {
    otherDashboards.set('loading');
    render(SearchModal, { onClose: () => {} });
    await tick();
    expect(screen.getByRole('status')).toHaveTextContent('Loading the other dashboards…');
    await type('t');
    expect(screen.getByRole('button', { name: /Top Tile/ })).toBeInTheDocument();
    expect(screen.getByText(/Showing matches from "Home" only/)).toBeInTheDocument();
    // Never the unlabelled all-dashboards list.
    expect(document.querySelector('.search-results')?.closest('.search-panel')?.textContent).toContain('"Home" only');
  });

  it('when the other dashboards could not be loaded: says so with Retry, and Retry recovers', async () => {
    otherDashboards.set({ error: 'HOPS hit an error' });
    vi.mocked(api.getConfig).mockResolvedValueOnce({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [layoutD1, labFull] } as Config);
    render(SearchModal, { onClose: () => {} });
    await tick();
    expect(screen.getByRole('alert')).toHaveTextContent("Couldn't load the other dashboards");
    await type('tile');
    expect(screen.getByRole('button', { name: /Top Tile/ })).toBeInTheDocument();
    expect(screen.getByText(/Showing matches from "Home" only/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Other Dash Tile/ })).toBeNull();

    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    await vi.waitFor(() => expect(get(otherDashboards)).toBe('ready'));
    await tick();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.queryByText(/only/)).toBeNull();
    expect(screen.getByRole('button', { name: /Other Dash Tile/ })).toHaveTextContent('Lab');
  });

  it('never promises "all dashboards" while it has only some: the hint names what is searched', async () => {
    for (const state of ['loading', { error: 'HOPS hit an error' }] as const) {
      otherDashboards.set(state);
      render(SearchModal, { onClose: () => {} });
      await tick();
      expect(screen.queryByText(/across all dashboards/)).toBeNull();
      expect(document.querySelector('.search-empty-hint')).toHaveTextContent('Start typing to search "Home".');
      cleanup();
    }
    // Nothing held in full (an unknown address): no hint, the status says it all.
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [labIndex] } as Config);
    render(SearchModal, { onClose: () => {} });
    await tick();
    expect(document.querySelector('.search-empty-hint')).toBeNull();
  });

  it('after the fetch of the dashboard being opened failed, scoped search says so, not "Loading…"', async () => {
    isAuthenticated.set(true); // the admin, who is told why (a visitor: visitorToldNoReason.test.ts)
    setPage({ dashboard: 'lab' });
    dashboardFetches.set({ d2: { error: 'HOPS hit an error' } });
    render(SearchModal, { onClose: () => {} });
    await tick();
    expect(screen.getByRole('alert')).toHaveTextContent("Couldn't load this dashboard: HOPS hit an error.");
    expect(screen.queryByText(/Loading this dashboard/)).toBeNull();
    // A failure never looks like "no matches" (audit E5): the shared error look, with Retry, not the grey line.
    expect(screen.getByRole('alert').closest('.search-no-results')).toBeNull();
    expect(screen.getByRole('alert').classList.contains('alert-error')).toBe(true);
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument();
  });

  it('on a dashboard page held only as an index entry, scoped search says it is loading, not "no matches"', async () => {
    setPage({ dashboard: 'lab' });
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('other');
    expect(screen.getByRole('status')).toHaveTextContent(/Loading this dashboard/);
    expect(screen.queryByText(/Nothing matches/)).toBeNull();
  });
});

describe('SearchModal title and scope switch', () => {
  const layoutD0: TreeDashboard = {
    id: 'd0', name: 'Garage', path: '/garage', position: 0, adminOnly: false, revision: 1, 
    tabs: [{ id: 'g1', name: 'Tools', stopsStatusChecks: false, items: [tile('gt', 'Tile Garage')] }]
  } as TreeDashboard;
  const layoutD2: TreeDashboard = {
    id: 'd2', name: 'Lab', path: '/lab', position: 2, adminOnly: false, revision: 1, 
    tabs: [{ id: 'u1', name: 'Bench', stopsStatusChecks: false, items: [tile('other', 'Other Dash Tile'), tile('lt', 'Tile Lab')] }]
  } as TreeDashboard;
  // Display order: Garage (0), Home (1), Lab (2). Home is the open dashboard.
  const threeDashboards = () =>
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [layoutD2, { ...layoutD1, position: 1 }, layoutD0] } as Config);
  const input = () => screen.getByRole('textbox', { name: /search/i });
  const type = async (v: string) => {
    await fireEvent.input(input(), { target: { value: v } });
    await tick();
  };
  const thisBtn = () => screen.getByRole('button', { name: 'This dashboard' });
  const allBtn = () => screen.getByRole('button', { name: 'All dashboards' });
  const names = () => [...document.querySelectorAll('.search-results .result-name')].map((e) => e.textContent);

  it('the title stays visible after typing, labels the box, and the placeholder is only a hint', async () => {
    setPage({ dashboard: 'home' });
    render(SearchModal, { onClose: () => {} });
    await tick();
    expect(input()).toHaveAttribute('placeholder', 'Name, address or description…');
    await type('deep');
    expect(screen.getByRole('heading', { name: 'Search this dashboard' })).toBeVisible();
    expect(input()).toHaveAccessibleName(expect.stringContaining('Search this dashboard'));
    expect(input()).toHaveAccessibleName(expect.stringMatching(/name, address or description/));
  });

  it('the switch shows only when opened on a dashboard', async () => {
    threeDashboards();
    render(SearchModal, { onClose: () => {} });
    await tick();
    expect(screen.queryByRole('group', { name: 'Where to search' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'This dashboard' })).toBeNull();
    cleanup();
    setPage({ dashboard: 'home' });
    render(SearchModal, { onClose: () => {} });
    await tick();
    expect(screen.getByRole('group', { name: 'Where to search' })).toBeInTheDocument();
  });

  it('defaults to This dashboard; the choice is remembered in this browser', async () => {
    threeDashboards();
    setPage({ dashboard: 'home' });
    render(SearchModal, { onClose: () => {} });
    await tick();
    expect(thisBtn()).toHaveAttribute('aria-pressed', 'true');
    expect(allBtn()).toHaveAttribute('aria-pressed', 'false');
    await fireEvent.click(allBtn());
    expect(localStorage.getItem('hops_search_scope')).toBe('all');
    cleanup();
    render(SearchModal, { onClose: () => {} });
    await tick();
    expect(allBtn()).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('heading', { name: 'Search all dashboards' })).toBeInTheDocument();
    await fireEvent.click(thisBtn());
    expect(localStorage.getItem('hops_search_scope')).toBe('this');
  });

  it('works when storage throws: starts on This dashboard and still switches', async () => {
    threeDashboards();
    setPage({ dashboard: 'home' });
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked'); });
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('blocked'); });
    try {
      render(SearchModal, { onClose: () => {} });
      await tick();
      expect(thisBtn()).toHaveAttribute('aria-pressed', 'true');
      await type('tile');
      await fireEvent.click(allBtn());
      await tick();
      expect(allBtn()).toHaveAttribute('aria-pressed', 'true');
      expect(screen.getByRole('button', { name: /^Tile Lab/ })).toBeInTheDocument();
    } finally {
      vi.restoreAllMocks();
    }
  });

  it('switching keeps the query and the focus, and re-runs it at once', async () => {
    threeDashboards();
    setPage({ dashboard: 'home' });
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('other dash');
    expect(screen.getByText('Nothing matches "other dash".')).toBeInTheDocument();
    // The shared no-match look (S4): Clear search empties the box.
    expect(screen.getByRole('button', { name: 'Clear search' })).toBeInTheDocument();
    allBtn().focus();
    await fireEvent.click(allBtn());
    await tick();
    expect(input()).toHaveValue('other dash');
    expect(document.activeElement).toBe(input());
    expect(screen.getByRole('button', { name: /Other Dash Tile/ })).toHaveTextContent('Lab ›');
    await fireEvent.click(thisBtn());
    await tick();
    expect(input()).toHaveValue('other dash');
    expect(screen.queryByRole('button', { name: /Other Dash Tile/ })).toBeNull();
  });

  it('All dashboards: best matches first, even from another dashboard; each result named', async () => {
    threeDashboards();
    setPage({ dashboard: 'home' });
    localStorage.setItem('hops_search_scope', 'all');
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('tile');
    // The prefix matches "Tile …" (Garage, Lab) beat Home's weaker "Top Tile"; among the
    // "contains" matches Home (this dashboard) leads, then Lab.
    expect(names()).toEqual(['Tile Garage', 'Tile Lab', 'Top Tile', 'Other Dash Tile']);
    expect(screen.getByRole('button', { name: /Top Tile/ })).toHaveTextContent('Home › Main');
    expect(screen.getByRole('button', { name: /Tile Garage/ })).toHaveTextContent('Garage › Tools');
    expect(screen.getByRole('button', { name: /^Tile Lab/ })).toHaveTextContent('Lab › Bench');
  });

  it('All dashboards: among equal matches, this dashboard first, then dashboard order', async () => {
    const same = (id: string, name: string, order: number, tileId: string): TreeDashboard => ({
      id, name, path: '/' + id, position: order, revision: 1, adminOnly: false,
      tabs: [{ id: id + 't', name: 'T', stopsStatusChecks: false, items: [tile(tileId, 'Printer')] }]
    }) as TreeDashboard;
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [same('zlab', 'Lab', 2, 'p3'), same('home', 'Home', 1, 'p2'), same('agarage', 'Garage', 0, 'p1')] } as Config);
    setPage({ dashboard: 'home' });
    localStorage.setItem('hops_search_scope', 'all');
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('printer');
    const metas = [...document.querySelectorAll('.search-results .result-meta')].map((e) => e.textContent?.split(' › ')[0].trim());
    expect(metas).toEqual(['Home', 'Garage', 'Lab']);
  });

  it('All dashboards: Enter opens and Shift+Enter locates a result on another dashboard', async () => {
    threeDashboards();
    setPage({ dashboard: 'home' });
    localStorage.setItem('hops_search_scope', 'all');
    const onClose = vi.fn();
    render(SearchModal, { onClose });
    await tick();
    await type('tile lab');
    await fireEvent.keyDown(input(), { key: 'Enter' });
    expect(safeOpenUrl).toHaveBeenCalledWith('http://deep.test/lt', '_blank');
    expect(onClose).toHaveBeenCalled();
    cleanup();
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('tile lab');
    await fireEvent.keyDown(input(), { key: 'Enter', shiftKey: true });
    expect(get(revealRequest)).toMatchObject({ tileId: 'lt', tabId: 'u1', kind: 'tile' });
  });

  it('finds tabs: tab icon, "Dashboard › Tab" in All, just the tab name on This dashboard', async () => {
    threeDashboards();
    setPage({ dashboard: 'home' });
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('second');
    const here = screen.getByRole('button', { name: /^Second/ });
    expect(here.querySelector('.result-meta')).toHaveTextContent(/^Second$/);
    expect(here.closest('li')).toHaveAttribute('data-kind', 'tab'); // drawn with the tab icon (mdi:tab)
    await fireEvent.click(allBtn());
    await type('bench');
    expect(screen.getByRole('button', { name: /^Bench/ }).querySelector('.result-meta')).toHaveTextContent('Lab › Bench');
  });

  it('Enter on a tab on another dashboard goes there with that tab; Shift+Enter also marks it', async () => {
    threeDashboards();
    setPage({ dashboard: 'home' });
    localStorage.setItem('hops_search_scope', 'all');
    const onClose = vi.fn();
    render(SearchModal, { onClose });
    await tick();
    await type('bench');
    await fireEvent.keyDown(input(), { key: 'Enter' });
    expect(get(revealRequest)).toMatchObject({ dashboardId: 'd2', tabId: 'u1', tileId: 'u1', kind: 'tab' });
    expect(get(revealRequest)?.mark).toBeUndefined();
    expect(goto).toHaveBeenCalledWith('/lab');
    expect(onClose).toHaveBeenCalled();
    expect(safeOpenUrl).not.toHaveBeenCalled();
    cleanup();
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('bench');
    await fireEvent.keyDown(input(), { key: 'Enter', shiftKey: true });
    expect(get(revealRequest)).toMatchObject({ tabId: 'u1', kind: 'tab', mark: 'copies' });
  });

  describe('type filter chips', () => {
    const chip = (name: RegExp) => screen.getByRole('button', { name });
    const chipAllBtn = () => chip(/^All( \d+ match(es)?)?$/);
    const tabs = () => chip(/^Tabs/);
    const folders = () => chip(/^Folders/);
    const tiles = () => chip(/^Tiles/);

    it('All / Tabs / Folders / Tiles, all on by default, with counts of the current matches as you type', async () => {
      setPage({ dashboard: 'home' });
      render(SearchModal, { onClose: () => {} });
      await tick();
      expect(screen.getByRole('group', { name: 'What to show' })).toBeInTheDocument();
      for (const c of [chipAllBtn(), tabs(), folders(), tiles()]) expect(c).toHaveAttribute('aria-pressed', 'true');
      expect(tabs()).toHaveAccessibleName('Tabs'); // no counts before typing
      await type('i');
      // Tabs: Main; folders: Inner, Mid; tiles: Top Tile, Deep Thing.
      expect(tabs()).toHaveAccessibleName('Tabs 1 match');
      expect(folders()).toHaveAccessibleName('Folders 2 matches');
      expect(tiles()).toHaveAccessibleName('Tiles 2 matches');
      expect(chipAllBtn()).toHaveAccessibleName('All 5 matches');
      await type('in');
      expect(tabs()).toHaveAccessibleName('Tabs 1 match');
      expect(folders()).toHaveAccessibleName('Folders 1 match');
      expect(tiles()).toHaveAccessibleName('Tiles 1 match');
    });

    it('each type ticks and unticks on its own; All turns all three on; the box keeps the focus', async () => {
      setPage({ dashboard: 'home' });
      render(SearchModal, { onClose: () => {} });
      await tick();
      await type('i');
      tabs().focus();
      await fireEvent.click(tabs());
      await tick();
      expect(document.activeElement).toBe(input());
      expect(tabs()).toHaveAttribute('aria-pressed', 'false');
      expect(chipAllBtn()).toHaveAttribute('aria-pressed', 'false');
      expect(names()).not.toContain('Main');
      expect(tabs()).toHaveAccessibleName('Tabs 1 match'); // still counted while off
      await fireEvent.click(folders());
      await tick();
      expect(names()).toEqual(['Top Tile', 'Deep Thing']);
      await fireEvent.click(chipAllBtn());
      await tick();
      for (const c of [chipAllBtn(), tabs(), folders(), tiles()]) expect(c).toHaveAttribute('aria-pressed', 'true');
      expect(names()).toContain('Main');
    });

    it('the last one on stays on: its tooltip and a note say why', async () => {
      setPage({ dashboard: 'home' });
      localStorage.setItem('hops_search_types', '["tile"]');
      render(SearchModal, { onClose: () => {} });
      await tick();
      expect(tiles()).toHaveAttribute('title', expect.stringMatching(/^Tiles stays on/));
      expect(tabs()).not.toHaveAttribute('title');
      await fireEvent.click(tiles());
      await tick();
      expect(tiles()).toHaveAttribute('aria-pressed', 'true');
      expect(screen.getByRole('status')).toHaveTextContent(/Tiles stays on: search needs at least one type/);
      expect(localStorage.getItem('hops_search_types')).toBe('["tile"]');
      await fireEvent.click(tabs());
      await tick();
      expect(screen.queryByText(/stays on/, { selector: '.kind-note' })).toBeNull();
    });

    it('the "stays on" note goes once you type; the box tells a screen reader what the chips hide', async () => {
      setPage({ dashboard: 'home' });
      localStorage.setItem('hops_search_types', '["tile"]');
      render(SearchModal, { onClose: () => {} });
      await tick();
      expect(document.getElementById('search-input-desc')?.textContent).toMatch(/; only tiles are shown\)$/);
      await fireEvent.click(tiles());
      await tick();
      expect(screen.getByText(/stays on/, { selector: '.kind-note' })).toBeTruthy();
      await type('i');
      expect(screen.queryByText(/stays on/, { selector: '.kind-note' })).toBeNull();
      await fireEvent.click(tabs());
      await tick();
      expect(document.getElementById('search-input-desc')?.textContent).toMatch(/; only tabs and tiles are shown\)$/);
      await fireEvent.click(chipAllBtn());
      await tick();
      expect(document.getElementById('search-input-desc')?.textContent).not.toMatch(/only/);
    });

    it('remembered in this browser; works when storage throws', async () => {
      setPage({ dashboard: 'home' });
      render(SearchModal, { onClose: () => {} });
      await tick();
      await fireEvent.click(folders());
      expect(localStorage.getItem('hops_search_types')).toBe('["tab","tile"]');
      cleanup();
      render(SearchModal, { onClose: () => {} });
      await tick();
      expect(folders()).toHaveAttribute('aria-pressed', 'false');
      cleanup();
      vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked'); });
      vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('blocked'); });
      try {
        render(SearchModal, { onClose: () => {} });
        await tick();
        expect(folders()).toHaveAttribute('aria-pressed', 'true');
        await fireEvent.click(folders());
        await tick();
        expect(folders()).toHaveAttribute('aria-pressed', 'false');
      } finally {
        vi.restoreAllMocks();
      }
    });

    it('no results under the types on: names the filter and what matches under the types off', async () => {
      setPage({ dashboard: 'home' });
      localStorage.setItem('hops_search_types', '["tile"]');
      render(SearchModal, { onClose: () => {} });
      await tick();
      await type('second');
      expect(document.querySelector('.search-no-match p')).toHaveTextContent('Nothing matches "second" in tiles. 1 tab matches (Tabs is off).');
      await type('nothing at all');
      expect(document.querySelector('.search-no-match p')).toHaveTextContent(/^Nothing matches "nothing at all" in tiles\.$/);
      // A type is off: Clear filters empties the box and turns every type back on.
      await fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
      await tick();
      expect(input()).toHaveValue('');
      expect(JSON.parse(localStorage.getItem('hops_search_types') ?? '[]')).toEqual(['tab', 'folder', 'tile']);
    });

    it('over 999 matches: every chip shows its count in the one number style, not just All', async () => {
      const many = Array.from({ length: 1500 }, (_, i) => tile(`m${i}`, `Many ${i}`));
      const folders1200 = Array.from({ length: 1200 }, (_, i) => folder(`f${i}`, `Many folder ${i}`, false, []));
      config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...layoutD1, tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [...many, ...folders1200] }] }] } as Config);
      setPage({ dashboard: 'home' });
      render(SearchModal, { onClose: () => {} });
      await tick();
      await type('many');
      const count = (k: string) => document.querySelector(`[data-chip="${k}"] .count`)?.textContent;
      expect(count('all')).toBe('2,700');
      expect(count('tile')).toBe('1,500');
      expect(count('folder')).toBe('1,200');
      expect(count('tab')).toBe('0');
      expect(tiles()).toHaveAccessibleName('Tiles 1,500 matches');
      expect(folders()).toHaveAccessibleName('Folders 1,200 matches');
    });
  });

  describe('partial load, All dashboards chosen on a dashboard', () => {
    const labIndex = { id: 'd2', name: 'Lab', path: '/lab', position: 0, adminOnly: false, revision: 1, partial: true } as unknown as TreeDashboard;
    beforeEach(() => {
      resetPartialLoadingForTests();
      config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [layoutD1, labIndex] } as Config);
      setPage({ dashboard: 'home' });
      localStorage.setItem('hops_search_scope', 'all');
    });

    it('while loading: never claims all dashboards, names what is searched and what is not yet', async () => {
      otherDashboards.set('loading');
      render(SearchModal, { onClose: () => {} });
      await tick();
      expect(screen.getByRole('heading')).toHaveTextContent('Search the loaded dashboards');
      expect(screen.queryByText(/all dashboards/i, { selector: 'h2' })).toBeNull();
      expect(screen.getByRole('status')).toHaveTextContent('Loading the other dashboards…');
      expect(screen.getByText(/Not searched yet \(still loading\): "Lab"\./)).toBeInTheDocument();
      expect(document.querySelector('.search-empty-hint')).toHaveTextContent('Start typing to search "Home".');
      await type('t');
      expect(screen.getByText(/Showing matches from "Home" only/)).toBeInTheDocument();
    });

    it('when the others failed to load: says so with Retry and names the dashboard that was not searched', async () => {
      isAuthenticated.set(true); // the admin, who is told why (a visitor: visitorToldNoReason.test.ts)
      otherDashboards.set({ error: 'HOPS hit an error' });
      render(SearchModal, { onClose: () => {} });
      await tick();
      expect(screen.getByRole('alert')).toHaveTextContent("Couldn't load the other dashboards: HOPS hit an error");
      expect(screen.getByText('Not searched (couldn\'t load): "Lab".')).toBeInTheDocument();
      expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument();
    });

    it('a dashboard whose own load failed: named with its own Retry, which loads it again', async () => {
      isAuthenticated.set(true); // the admin, who is told why (a visitor: visitorToldNoReason.test.ts)
      for (const others of ['ready', 'loading'] as const) {
        otherDashboards.set(others);
        dashboardFetches.set({ d2: { error: 'HOPS hit an error' } });
        vi.mocked(api.getDashboard).mockReturnValue(new Promise(() => {})); // stays on its way
        render(SearchModal, { onClose: () => {} });
        await tick();
        const line = screen.getByText(/Not searched \(couldn't load\): "Lab"\. HOPS hit an error/).closest('[role="status"]') as HTMLElement;
        expect(line).not.toBeNull();
        const retry = screen.getByRole('button', { name: 'Retry loading Lab' });
        expect(line).toContainElement(retry);
        expect(screen.getAllByRole('button', { name: /Retry/ })).toHaveLength(1);
        await fireEvent.click(retry);
        await tick();
        expect(api.getDashboard).toHaveBeenCalledWith('d2');
        expect(get(dashboardFetches).d2).toBe('loading');
        expect(screen.getByText(/Not searched yet \(still loading\): "Lab"\./)).toBeInTheDocument();
        expect(screen.queryByText(/couldn't load/)).toBeNull();
        cleanup();
        vi.mocked(api.getDashboard).mockReset();
        dashboardFetches.set({});
      }
    });

    it('the background load failed: one Retry (the status one), which loads the others again', async () => {
      otherDashboards.set({ error: 'HOPS hit an error' });
      vi.mocked(api.getConfig).mockReturnValue(new Promise(() => {}));
      render(SearchModal, { onClose: () => {} });
      await tick();
      expect(screen.getByText('Not searched (couldn\'t load): "Lab".')).toHaveAttribute('role', 'status');
      const retries = screen.getAllByRole('button', { name: /Retry/ });
      expect(retries).toHaveLength(1);
      await fireEvent.click(retries[0]);
      await tick();
      expect(api.getConfig).toHaveBeenCalled();
      expect(screen.getByText('Loading the other dashboards…')).toBeInTheDocument();
      expect(screen.getByText(/Not searched yet \(still loading\): "Lab"\./)).toBeInTheDocument();
      vi.mocked(api.getConfig).mockReset();
    });

    it('This dashboard is unaffected by the others still loading', async () => {
      otherDashboards.set('loading');
      localStorage.setItem('hops_search_scope', 'this');
      render(SearchModal, { onClose: () => {} });
      await tick();
      expect(screen.getByRole('heading')).toHaveTextContent('Search this dashboard');
      expect(screen.queryByText(/Not searched/)).toBeNull();
    });
  });
});

// Task 93 fix round 2: Search › All dashboards never lists an Admin only dashboard's tiles to a page that isn't
// signed in (a phone whose sign-out failed still holds the admin's view) or on a narrow screen (viewerVisible).
describe('SearchModal and Admin only dashboards', () => {
  const secret: TreeDashboard = { display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'lab', name: 'Lab', path: '/lab', position: 0, revision: 1, adminOnly: true,
    tabs: [{ id: 's1', name: 'Bench', stopsStatusChecks: false, items: [tile('nas', 'Secret NAS')] }]
  };
  const type = async (v: string) => {
    await fireEvent.input(screen.getByRole('textbox', { name: /search/i }), { target: { value: v } });
    await tick();
  };
  let real: typeof window.matchMedia;
  const narrow = (on: boolean) => {
    window.matchMedia = ((q: string) => ({
      matches: on && q === '(max-width: 480px)', media: q, onchange: null,
      addEventListener: () => {}, removeEventListener: () => {}, addListener: () => {}, removeListener: () => {}, dispatchEvent: () => false
    })) as unknown as typeof window.matchMedia;
  };
  beforeEach(() => {
    real = window.matchMedia;
    config.update((c) => ({ ...c!, dashboards: [layoutD1, secret] }));
  });
  afterEach(async () => {
    window.matchMedia = real;
    const { isAuthenticated } = await import('#lib/stores/auth.ts');
    isAuthenticated.set(false);
  });

  it('not signed in (the admin view still held): its tiles are not found', async () => {
    narrow(false);
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('secret');
    expect(screen.queryByRole('button', { name: /Secret NAS/ })).toBeNull();
    await type('top');
    expect(screen.getByRole('button', { name: /Top Tile/ })).toBeInTheDocument();
  });

  it('signed in on a narrow screen: not found either', async () => {
    narrow(true);
    const { isAuthenticated } = await import('#lib/stores/auth.ts');
    isAuthenticated.set(true);
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('secret');
    expect(screen.queryByRole('button', { name: /Secret NAS/ })).toBeNull();
  });

  it('signed in on a wider screen: found', async () => {
    narrow(false);
    const { isAuthenticated } = await import('#lib/stores/auth.ts');
    isAuthenticated.set(true);
    render(SearchModal, { onClose: () => {} });
    await tick();
    await type('secret');
    expect(screen.getByRole('button', { name: /Secret NAS/ })).toBeInTheDocument();
  });
});
