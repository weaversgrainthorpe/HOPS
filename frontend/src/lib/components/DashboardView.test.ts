import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { allowOddConfigThisTest } from '../../test/configShapeCheck';
import { render, screen, fireEvent, within, cleanup, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';

import { setPage } from '../../test/mocks/app/page.svelte';
import { snapshots } from '../../test/mocks/app/navigation';

import Dashboard from './Dashboard.svelte';
import Navbar from './Navbar.svelte';
import { config, layoutStale } from '#lib/stores/config.ts';
import { editMode } from '#lib/stores/editMode.ts';
import { isAuthenticated } from '#lib/stores/auth.ts';
import { requestReveal, revealNavigation, revealRequest } from '#lib/stores/reveal.ts';
import { folderViewFor, folderNavFor, resetFolderViewsForTests } from '#lib/stores/folderView.ts';
import { inPlacePagesFor, openInPlaceFor, resetOpenInPlaceForTests } from '#lib/stores/openInPlace.ts';
import { toast } from '#lib/stores/toast.ts';
import type { Config } from '#lib/types/index.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';
import { begin, session, resetEditSessionForTests, apply } from '#lib/stores/editSession.ts';
import { selectedNodes, clearSelection } from '#lib/stores/nodeSelection.ts';
import { editorMenu, editorDialog } from '#lib/editor/editorUi.ts';
import { updateNode } from '#lib/editor/treeOps.ts';
import type { TreeItem } from '#lib/types/layout.ts';
import { noRequestsButSettingsRead } from './editor/editorTestKit';
import { setAnimationEnv, resetDropAnimationForTests, type AnimationsMode } from '#lib/editor/drag/dropAnimation.ts';
import { TAB_SLIDE_MS, TAB_SLIDE_PX } from '#lib/editor/drag/flourishes.ts';
import { setRecentOn } from '#lib/utils/recentTiles.ts';


class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width: 1440 } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}

const entry = (id: string, name: string) => ({ kind: 'link' as const, id, name, link: { url: 'http://x.test', openMode: 'newtab' as const, statusCheck: false }, icon: '', size: 'medium' as const });
const tile = (id: string, name: string, x = 0, y = 0): any => ({ ...entry(id, name), placement: { x, y } });
const folder = (id: string, name: string, children: any[], open = true): any => ({
  kind: 'folder', id, name, size: 'medium', placement: { x: 0, y: 4, w: 16, h: 12 },
  // folder contents have no placements
  folder: { open, contentSize: 'medium', showTitle: true, stopsStatusChecks: false, items: children.map(({ placement: _p, ...c }) => c) }
});

const layoutD1: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
  id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1,
  tabs: [
    { id: 't1', name: 'Main', stopsStatusChecks: false, items: [tile('m1', 'MainTile'), folder('box', 'Box', [tile('in1', 'Inside')], false)] },
    { id: 't2', name: 'Second', stopsStatusChecks: false, items: [tile('s1', 'SecondTile')] }
  ]
};
const legacy = layoutD1; // the dashboard the route hands Dashboard (v3, like every dashboard)
// The Showcase: once "view-only (v3)", now editable like any other (a grid tab like every tab).
const v3d: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
  id: 'v3d', name: 'Fancy', path: '/fancy', position: 0, revision: 4,
  header: { title: 'own', titleText: 'Fancy Header' },
  tabs: [{ id: 'vt', name: 'Only', stopsStatusChecks: false, items: [tile('f1', 'FancyTile')] }]
};

function cfg(dashes: TreeDashboard[] = [layoutD1, v3d]): Config {
  return { format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: dashes };
}

function enterEdit(id = 'd1') {
  isAuthenticated.set(true);
  begin(id);
  editMode.set(true);
}

beforeEach(() => {
  resetEditSessionForTests();
  clearSelection();
  vi.stubGlobal('ResizeObserver', FakeRO);
  localStorage.clear();
  resetFolderViewsForTests();
  resetOpenInPlaceForTests();
  editMode.set(false);
  isAuthenticated.set(false);
  config.set(cfg());
});
afterEach(() => {
  // Unmount first, so nothing re-renders after the stubs (ResizeObserver) are removed.
  cleanup();
  vi.unstubAllGlobals();
  editMode.set(false);
  isAuthenticated.set(false);
  config.set(null);
});



describe('the tabs and Recently used kept at the top (Task 64)', () => {
  const withSticky = (on: boolean | undefined): TreeDashboard => ({
    ...layoutD1,
    ...(on === undefined ? {} : { display: { ...layoutD1.display, stickyBars: on } })
  });
  async function show(on: boolean | undefined, height: number) {
    vi.stubGlobal('innerHeight', height);
    setRecentOn(true);
    const d = withSticky(on);
    config.set(cfg([d, v3d]));
    const { container } = render(Dashboard, { dashboard: d });
    await tick();
    const header = container.querySelector('.dashboard-header')!;
    const band = container.querySelector('.recent-band')!;
    return { container, header, band };
  }
  afterEach(() => setRecentOn(false));

  it('on, a tall screen: the tabs and Recently used both stick; the page knows the band', async () => {
    const { header, band } = await show(true, 1080);
    expect(header.classList.contains('sticky')).toBe(true);
    expect(header.hasAttribute('data-sticky-bar')).toBe(true);
    expect(band.classList.contains('sticky')).toBe(true);
    expect(band.hasAttribute('data-sticky-bar')).toBe(true);
    // Not stuck at the top of the page: nothing there changes.
    expect(header.classList.contains('stuck')).toBe(false);
    expect(band.classList.contains('stuck')).toBe(false);
  });

  it('on, under 700 px tall: only the tabs stick', async () => {
    const { header, band } = await show(true, 667);
    expect(header.classList.contains('sticky')).toBe(true);
    expect(band.classList.contains('sticky')).toBe(false);
    expect(band.hasAttribute('data-sticky-bar')).toBe(false);
  });

  it('off (or not yet known): neither sticks, as before, and the page is left alone', async () => {
    for (const on of [false, undefined]) {
      const { header, band } = await show(on, 1080);
      expect(header.classList.contains('sticky')).toBe(false);
      expect(band.classList.contains('sticky')).toBe(false);
      expect(document.documentElement.classList.contains('hops-stuck-bars')).toBe(false);
      cleanup();
    }
  });

  it('edit mode changes none of it (nothing moves)', async () => {
    const { container, header, band } = await show(true, 1080);
    enterEdit();
    await tick();
    expect(container.querySelector('.dashboard-header')).toBe(header);
    expect(header.classList.contains('sticky')).toBe(true);
    expect(band.classList.contains('sticky')).toBe(true);
  });
});

describe('Dashboard view/edit rendering', () => {
  it('view mode renders TabCanvas; entering edit mode renders the editing canvas (no TabPanel) with the toolbar', async () => {
    const { container } = render(Dashboard, { dashboard: legacy });
    await tick();
    expect(container.querySelector('.tab-canvas[data-tab-id="t1"]')).not.toBeNull();
    expect(screen.getByText('MainTile')).toBeInTheDocument();
    expect(container.querySelector('.tab-panel')).toBeNull();

    enterEdit();
    await tick();
    expect(container.querySelector('.tab-panel')).toBeNull();
    // The session's draft is what is rendered, editable.
    expect(container.querySelector('.tab-canvas.editing[data-tab-id="t1"]')).not.toBeNull();
    expect(get(session)?.draft.tabs.map((t) => t.id)).toEqual(['t1', 't2']);
    expect(screen.getByText('MainTile')).toBeInTheDocument();
    expect(screen.getByRole('toolbar', { name: 'Editing' })).toBeInTheDocument();
    expect(screen.queryByText('Unsaved changes')).toBeNull();
  });

  it('switching tabs shows that tab\'s canvas', async () => {
    const { container } = render(Dashboard, { dashboard: legacy });
    await tick();
    await fireEvent.click(screen.getByRole('tab', { name: 'Switch to Second tab' }));
    await tick();
    expect(container.querySelector('.tab-canvas[data-tab-id="t2"]')).not.toBeNull();
    expect(screen.getByText('SecondTile')).toBeInTheDocument();
  });

  it('a tab whose layout data is missing shows the error banner, not a blank canvas', async () => {
    const broken = { ...layoutD1, tabs: [{ id: 't1', name: 'Main' } as unknown as TreeDashboard['tabs'][number]] };
    allowOddConfigThisTest('a tab with no items list: the page shows the load error instead of a blank canvas');
    config.set(cfg([broken]));
    isAuthenticated.set(true); // the admin, who is told why (a visitor: visitorToldNoReason.test.ts)
    const { container } = render(Dashboard, { dashboard: broken });
    await tick();
    const banner = screen.getByRole('alert');
    // The shared load error: what failed, a reason (HOPS's, or that the layout is missing), Retry.
    expect(banner.textContent).toMatch(/Couldn't load this tab: \S/);
    expect(within(banner).getByRole('button', { name: 'Retry' })).toBeInTheDocument();
    expect(container.querySelector('.tab-panel')).toBeNull();
    expect(container.querySelector('.tab-canvas')).toBeNull();
  });

  it('a minimised folder opens in place: nothing pops over (no overlay)', async () => {
    const { container } = render(Dashboard, { dashboard: legacy });
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Box, folder with 1 tile' }));
    await tick();
    expect(container.querySelector('.tab-canvas [data-node-id="box"]')!.classList.contains('collapsed')).toBe(false);
    expect(within(container.querySelector('.tab-canvas') as HTMLElement).getByText('Inside')).toBeInTheDocument();
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    expect(get(folderViewFor('d1'))).toEqual({ box: true });
  });
});

const atRoute = (path: string, seg?: string) =>
  setPage({ url: new URL('http://localhost' + path), params: seg ? { dashboard: seg } : {}, route: { id: seg ? '/[dashboard]' : '/' }, status: 200, error: null, data: {}, form: undefined });

// Switching tabs: the new tab's content slides a short way in from the side of the change and fades in.
describe('switching tabs slides', () => {
  let anims: { el: Element; frames: Keyframe[]; opts: KeyframeAnimationOptions }[] = [];
  let reduced = false;
  let frames: FrameRequestCallback[] = [];
  const flush = () => {
    const f = frames;
    frames = [];
    f.forEach((cb) => cb(0));
  };
  function motion(mode: AnimationsMode = 'on') {
    config.set(cfg([{ ...layoutD1, display: { animatedFolderBackgrounds: false, animations: mode } } as TreeDashboard, v3d]));
    setAnimationEnv({
      reducedMotion: () => reduced,
      raf: (cb) => { frames.push(cb); return frames.length; },
      measure: () => ({ left: 0, top: 0, width: 800, height: 600 }),
      animate: (el, kf, opts) => {
        anims.push({ el, frames: kf, opts });
        return { onfinish: null, oncancel: null, cancel() {} } as unknown as Animation;
      }
    });
  }
  beforeEach(() => {
    resetDropAnimationForTests();
    anims = [];
    frames = [];
    reduced = false;
  });
  afterEach(() => resetDropAnimationForTests());
  const slides = () => anims.filter((a) => a.el.classList.contains('tab-canvas'));

  it('not on first load; a later tab comes in from the right, an earlier one from the left', async () => {
    motion();
    const { container } = render(Dashboard, { dashboard: { ...layoutD1, display: { animatedFolderBackgrounds: false, animations: 'on' } } as TreeDashboard });
    await tick();
    flush();
    expect(slides()).toEqual([]);
    await fireEvent.click(screen.getByRole('tab', { name: 'Switch to Second tab' }));
    await tick();
    flush();
    expect(slides()).toHaveLength(1);
    const next = slides()[0];
    expect(next.el).toBe(container.querySelector('.tab-canvas[data-tab-id="t2"]'));
    expect(next.opts.duration).toBe(TAB_SLIDE_MS);
    expect(next.frames[0]).toMatchObject({ transform: `translateX(${TAB_SLIDE_PX}.000px)`, opacity: 0 });
    expect(next.frames[1]).toMatchObject({ transform: 'translateX(0px)', opacity: 1 });
    anims = [];
    await fireEvent.click(screen.getByRole('tab', { name: 'Switch to Main tab' }));
    await tick();
    flush();
    expect(slides()).toHaveLength(1);
    expect(slides()[0].frames[0].transform).toBe(`translateX(-${TAB_SLIDE_PX}.000px)`);
    // The same tab again: nothing.
    anims = [];
    await fireEvent.click(screen.getByRole('tab', { name: 'Switch to Main tab' }));
    await tick();
    flush();
    expect(slides()).toEqual([]);
  });

  it('the content holds a transform only while it slides (no fill, no will-change; cancelled at its end)', async () => {
    motion();
    const cancelled: boolean[] = [];
    setAnimationEnv({
      reducedMotion: () => false,
      raf: (cb) => { frames.push(cb); return frames.length; },
      measure: () => ({ left: 0, top: 0, width: 800, height: 600 }),
      animate: (el, kf, opts) => {
        anims.push({ el, frames: kf, opts });
        const a = { onfinish: null as null | (() => void), oncancel: null as null | (() => void), cancel() { cancelled.push(true); } };
        queueMicrotask(() => a.onfinish?.());
        return a as unknown as Animation;
      }
    });
    const { container } = render(Dashboard, { dashboard: layoutD1 });
    await tick();
    await fireEvent.click(screen.getByRole('tab', { name: 'Switch to Second tab' }));
    await tick();
    flush();
    expect(slides()).toHaveLength(1);
    expect(slides()[0].opts.fill).toBeUndefined();
    await Promise.resolve();
    expect(cancelled).toEqual([true]);
    const content = container.querySelector<HTMLElement>('.tab-canvas[data-tab-id="t2"]')!;
    expect(content.style.transform).toBe('');
    expect(content.style.willChange).toBe('');
  });

  it('the arrow keys slide too', async () => {
    motion();
    render(Dashboard, { dashboard: layoutD1 });
    await tick();
    await fireEvent.keyDown(screen.getByRole('tab', { name: 'Switch to Main tab' }), { key: 'ArrowRight' });
    await tick();
    flush();
    expect(slides()).toHaveLength(1);
    expect(slides()[0].frames[0].transform).toBe(`translateX(${TAB_SLIDE_PX}.000px)`);
  });

  for (const [why, go] of [['reduced motion', () => { reduced = true; motion('on'); }], ['Animations Off', () => motion('off')]] as const) {
    it(`${why}: the tab just shows`, async () => {
      go();
      const { container } = render(Dashboard, { dashboard: layoutD1 });
      await tick();
      await fireEvent.click(screen.getByRole('tab', { name: 'Switch to Second tab' }));
      await tick();
      flush();
      expect(container.querySelector('.tab-canvas[data-tab-id="t2"]')).not.toBeNull();
      expect(anims).toEqual([]);
    });
  }
});

describe('the Showcase (free layout) is editable like every dashboard', () => {
  afterEach(() => atRoute('/'));

  it('the edit toggle is enabled with no view-only tooltip; it starts an edit session and the editor', async () => {
    isAuthenticated.set(true);
    atRoute('/fancy', 'fancy');
    const nav = render(Navbar);
    const { container } = render(Dashboard, { dashboard: v3d });
    await tick();
    expect(container.querySelector('.tab-canvas[data-tab-id="vt"]')).not.toBeNull();
    expect(screen.getByText('FancyTile')).toBeInTheDocument();
    expect(screen.queryByText(/view-only/i)).toBeNull();
    expect(nav.getByText('Fancy Header')).toBeInTheDocument();

    const toggle = nav.container.querySelector('.edit-toggle') as HTMLButtonElement;
    expect(toggle.disabled).toBe(false);
    expect(toggle.getAttribute('title') ?? '').not.toMatch(/view-only/i);
    expect(toggle.hasAttribute('aria-describedby')).toBe(false);
    await fireEvent.click(toggle);
    await tick();
    expect(get(editMode)).toBe(true);
    expect(get(session)?.dashboardId).toBe('v3d');
    expect(container.querySelector('.tab-canvas.editing[data-tab-id="vt"]')).not.toBeNull();
    expect(screen.getByRole('toolbar', { name: 'Editing' })).toBeInTheDocument();
    // Every editing control is in the one floating toolbar; the tab row and the page above the
    // canvas are as in view mode (no Dashboard row, no Add Tab in the tab row, no failed-background row).
    const bar = screen.getByRole('toolbar', { name: 'Editing' });
    expect(within(bar).getByRole('button', { name: /^Add tab/ })).toBeInTheDocument();
    expect(screen.queryByText('Add Tab')).toBeNull();
    // Each tab carries only the shared edit handle and (Task 18) the shared tick box.
    expect(container.querySelector('[data-dashboard-tabs] button:not([data-edit-handle]):not([data-tick-box])')).toBeNull();
    expect(container.querySelector('.header-actions, .bg-failed-row, .add-tab-btn, .editor-shell')).toBeNull();
    // One labelled "Dashboard" pencil replaces Background, Header and Settings.
    expect(within(bar).getByRole('button', { name: 'Edit dashboard' })).toHaveTextContent('Dashboard');
    for (const t of ['Configure Background', 'Configure Header', 'Dashboard settings']) expect(screen.queryByTitle(t)).toBeNull();
  });

  it('anonymous viewers get the dashboard and no editor chrome', async () => {
    render(Dashboard, { dashboard: v3d });
    await tick();
    expect(screen.getByText('FancyTile')).toBeInTheDocument();
    expect(screen.queryByText(/view-only/i)).toBeNull();
    expect(screen.queryByRole('button', { name: 'Edit dashboard' })).toBeNull();
  });
});

describe('another dashboard, drawn by the same component as the route draws it', () => {
  const three = (id: string, name: string): TreeDashboard => ({
    ...layoutD1, id, name, path: `/${id}`,
    tabs: [1, 2, 3].map((n) => ({ id: `${id}-t${n}`, name: `${name} ${n}`, stopsStatusChecks: false, items: [tile(`${id}-m${n}`, `${name} tile ${n}`)] }))
  });
  const home = three('home', 'Home');
  const net = three('net', 'Network');
  const shownTab = (c: HTMLElement) => c.querySelector('.tab-canvas')?.getAttribute('data-tab-id');
  const openThird = async (name: string) => {
    await fireEvent.click(screen.getByRole('tab', { name: `Switch to ${name} 3 tab` }));
    await tick();
  };
  beforeEach(() => config.set(cfg([home, net])));

  it('opens on its first tab, whichever tab the last dashboard was on (A28-1)', async () => {
    const { container, rerender } = render(Dashboard, { dashboard: home });
    await tick();
    await openThird('Home');
    expect(shownTab(container)).toBe('home-t3');
    await rerender({ dashboard: net });
    await tick();
    expect(shownTab(container)).toBe('net-t1');
    expect(screen.getByRole('tab', { name: 'Switch to Network 1 tab' }).getAttribute('aria-selected')).toBe('true');
  });

  it('Locate or search on it still shows the tab it asked for (A28-1)', async () => {
    const { container, rerender } = render(Dashboard, { dashboard: home });
    await tick();
    await openThird('Home');
    requestReveal({ dashboardId: 'net', tabId: 'net-t2', folderIds: [], tileId: 'net-m2' });
    await rerender({ dashboard: net });
    await waitFor(() => expect(shownTab(container)).toBe('net-t2'));
  });

  it("the browser's Back returns to the tab you came from; a reload still opens the first (A28-1)", async () => {
    const { container, rerender } = render(Dashboard, { dashboard: home });
    await tick();
    await openThird('Home');
    expect(snapshots.size).toBe(1);
    const [entry] = snapshots;
    const left = entry.capture();
    await rerender({ dashboard: net });
    await openThird('Network');
    // SvelteKit gives the page's kept value back once it has drawn the page Back went to.
    await rerender({ dashboard: home });
    entry.restore(left);
    await tick();
    expect(shownTab(container)).toBe('home-t3');

    // The value of an earlier load of the page (a reload) isn't used.
    await fireEvent.click(screen.getByRole('tab', { name: 'Switch to Home 1 tab' }));
    entry.restore({ ...(left as object), load: 1 });
    await tick();
    expect(shownTab(container)).toBe('home-t1');

    // Its tab has gone since: the first tab stays.
    entry.restore({ ...(left as object), tab: 'gone' });
    await tick();
    expect(shownTab(container)).toBe('home-t1');
  });
});

describe('the tab row and the page (A28-4)', () => {
  it('Space on a tab opens it and never scrolls the page as well', async () => {
    const { container } = render(Dashboard, { dashboard: legacy });
    await tick();
    const second = screen.getByRole('tab', { name: 'Switch to Second tab' });
    // fireEvent says false when the page stopped the key's own action (Space: scroll down a screen).
    expect(await fireEvent.keyDown(second, { key: ' ' })).toBe(false);
    await tick();
    expect(container.querySelector('.tab-canvas[data-tab-id="t2"]')).not.toBeNull();
  });
});

describe('route resolution and reveal lifetime', () => {
  it('a dashboard at a path that needs encoding is found for the edit toggle', async () => {
    const spaced: TreeDashboard = { ...v3d, id: 'sp', name: 'Spaced', path: '/my dash' };
    config.set(cfg([layoutD1, spaced]));
    isAuthenticated.set(true);
    atRoute('/my%20dash', 'my dash');
    const nav = render(Navbar);
    await tick();
    const toggle = nav.container.querySelector('.edit-toggle') as HTMLButtonElement;
    expect(toggle.disabled).toBe(false);
    await fireEvent.click(toggle);
    await tick();
    expect(get(session)?.dashboardId).toBe('sp');
    editMode.set(false);
    atRoute('/');
  });

  it('a reveal request cleared by navigating elsewhere does not fire on a later visit', async () => {
    requestReveal({ dashboardId: 'd1', tabId: 't2', folderIds: [], tileId: 's1' });
    revealNavigation('somewhere-else');
    expect(get(revealRequest)).toBeNull();
    const { container } = render(Dashboard, { dashboard: legacy });
    await tick();
    await new Promise((r) => setTimeout(r, 30));
    expect(container.querySelector('.tab-canvas[data-tab-id="t1"]')).not.toBeNull();
  });

  it('a stale reload keeps the active tab id and the folder open in place', async () => {
    const { container, rerender } = render(Dashboard, { dashboard: legacy });
    await tick();
    expect(container.querySelector('.tab-canvas[data-tab-id="t1"]')).not.toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: /^Box, folder/ }));
    expect(get(folderViewFor('d1'))).toEqual({ box: true });
    // A write response came back without a layout: stale, reload in flight.
    layoutStale.set(true);
    await tick();
    // The reload lands with the tabs reordered (the active tab moved index).
    // Fresh objects throughout, as a real reload delivers.
    const reordered: TreeDashboard = structuredClone({ ...legacy, revision: 2, tabs: [legacy.tabs[1], legacy.tabs[0]] });
    config.set(cfg([reordered, v3d]));
    layoutStale.set(false);
    await rerender({ dashboard: reordered });
    await tick();
    expect(container.querySelector('.tab-canvas[data-tab-id="t1"]')).not.toBeNull();
    expect(screen.getByRole('tab', { name: 'Switch to Main tab' }).getAttribute('aria-selected')).toBe('true');
    expect(container.querySelector('.tab-canvas [data-node-id="box"]')!.classList.contains('collapsed')).toBe(false);
    expect(screen.getByText('Inside')).toBeInTheDocument();
  });

  it('search reveal: opens the box, opens the folder inside it in place, flips each to the page holding the tile and focuses it', async () => {
    const kids = Array.from({ length: 100 }, (_, i) => entry(`k${i + 1}`, `Kid${i + 1}`));
    const sub = { kind: 'folder', id: 'sb', name: 'Sub', folder: { open: true, contentSize: 'medium', items: kids, showTitle: true, stopsStatusChecks: false }, size: 'medium' };
    const deep: TreeDashboard = {
      ...legacy,
      tabs: [legacy.tabs[0], { id: 't2', name: 'Second', stopsStatusChecks: false, items: [
        folder('box2', 'Box2', [entry('first', 'First'), sub], false)
      ] }]
    };
    config.set(cfg([deep, v3d]));
    const { container } = render(Dashboard, { dashboard: deep });
    await tick();
    requestReveal({ dashboardId: 'd1', tabId: 't2', folderIds: ['box2', 'sb'], tileId: 'k100' });
    // Sub opens in place inside Box2. It is bigger than Box2's page, so it is on the next page after
    // First, takes that whole page and pages its own items (batch D); Box2 is never drawn bigger. Each
    // flips to the page holding the tile.
    await waitFor(() => expect(container.querySelector('.tab-canvas [data-node-id="k100"]')).not.toBeNull());
    expect(get(folderViewFor('d1'))).toEqual({ box2: true });
    expect(get(openInPlaceFor('d1'))).toEqual({ box2: 'sb' });
    expect(get(folderNavFor('d1'))).toEqual({ page: { box2: 1 } }); // Sub is on Box2's second page
    expect(get(inPlacePagesFor('d1')).sb).toBeGreaterThan(0); // and k100 on one of Sub's later pages
    expect(container.querySelector('[data-open-in-place="sb"] [data-node-id="k100"]')).not.toBeNull();
    expect(container.querySelector('[data-open-in-place="sb"] [data-node-id="k1"]')).toBeNull(); // on Sub's first page
    await waitFor(() => expect(container.querySelector('[data-node-id="k100"]')!.contains(document.activeElement)).toBe(true));
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  });
});

describe('Dashboard edit mode (the editor shell)', () => {
  let fetchSpy: ReturnType<typeof vi.fn>;
  beforeEach(() => {
    fetchSpy = vi.fn(() => Promise.reject(new Error('no network in tests')));
    vi.stubGlobal('fetch', fetchSpy);
    editorMenu.set(null);
    editorDialog.set(null);
  });
  const draft = () => get(session)!.draft;
  const cellOf = (c: HTMLElement, id: string) => c.querySelector(`.tab-canvas [data-node-id="${id}"]`) as HTMLElement;

  it('a change shows "Unsaved changes"', async () => {
    render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    apply('Rename', (d) => updateNode(d, 'm1', { name: 'Renamed' } as Partial<TreeItem>));
    await tick();
    expect(screen.getByText('Unsaved changes')).toBeInTheDocument();
    expect(screen.getByText('Renamed')).toBeInTheDocument(); // the canvas shows the draft
  });

  it('a click selects one tile (and does not open it); Ctrl-click adds; Escape clears', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    const { container } = render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'MainTile' }));
    expect([...get(selectedNodes)]).toEqual(['m1']);
    expect(open).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button', { name: /^Box, folder/ }), { ctrlKey: true });
    expect([...get(selectedNodes)].sort()).toEqual(['box', 'm1']);
    await tick();
    expect(cellOf(container, 'm1').classList.contains('selected')).toBe(true);
    expect(cellOf(container, 'box').classList.contains('selected')).toBe(true);
    await fireEvent.keyDown(window, { key: 'Escape' });
    expect(get(selectedNodes).size).toBe(0);
    await tick();
    expect(cellOf(container, 'm1').classList.contains('selected')).toBe(false);
    open.mockRestore();
  });

  it('right-click on a tile opens its menu; on empty grid space, the container menu at that cell', async () => {
    const { container } = render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    await fireEvent.contextMenu(cellOf(container, 'm1'), { clientX: 30, clientY: 40 });
    expect(get(editorMenu)).toEqual({ x: 30, y: 40, target: { kind: 'node', id: 'm1' } });
    await tick();
    expect(screen.getByRole('menu')).toBeInTheDocument();
    editorMenu.set(null);
    const grid = container.querySelector('.tab-canvas [data-container-id="t1"]') as HTMLElement;
    grid.getBoundingClientRect = () => ({ left: 0, top: 0, right: 1440, bottom: 600, width: 1440, height: 600, x: 0, y: 0, toJSON() {} }) as DOMRect;
    await fireEvent.contextMenu(grid, { clientX: 20 * 30 + 10, clientY: 10 });
    const req = get(editorMenu)!;
    expect(req.target).toEqual({ kind: 'container', ref: { tabId: 't1' }, cell: { x: 20, y: 0 } });
  });

  // Task 9.97 (F1): the tab's grid is only as tall as its tiles, so below them, and on an empty tab, a right-click gave
  // the browser's own menu.
  const rectAt = (left: number, top: number, width: number, height: number) => () =>
    ({ left, top, right: left + width, bottom: top + height, width, height, x: left, y: top, toJSON() {} }) as DOMRect;
  async function editPanel(items?: TreeItem[]) {
    const dashboard = items ? { ...legacy, tabs: legacy.tabs.map((t) => (t.id === 't1' ? { ...t, items } : t)) } : legacy;
    config.set({ ...get(config)!, dashboards: [dashboard] } as any);
    const r = render(Dashboard, { dashboard });
    enterEdit();
    await tick();
    const panel = r.container.querySelector('.canvas-panel.editing') as HTMLElement;
    const grid = panel.querySelector('[data-container-id="t1"]') as HTMLElement;
    grid.getBoundingClientRect = rectAt(32, 100, 1440, items ? 0 : 120);
    return { ...r, panel, grid };
  }

  it("right-click below the tiles, or beside them, opens the tab's menu at that place", async () => {
    const { panel } = await editPanel();
    expect(await fireEvent.contextMenu(panel, { clientX: 32 + 20 * 30 + 10, clientY: 100 + 15 * 30 + 10 })).toBe(false); // not the browser's
    expect(get(editorMenu)).toEqual({ x: 642, y: 560, target: { kind: 'container', ref: { tabId: 't1' }, cell: { x: 20, y: 15 } } });
    await tick();
    expect(screen.getByRole('menuitem', { name: 'Add tile here' })).toBeInTheDocument();
    editorMenu.set(null);
    await fireEvent.contextMenu(panel.querySelector('.toolbar-spacer')!, { clientX: 5, clientY: 700 }); // the left edge
    expect(get(editorMenu)?.target).toEqual({ kind: 'container', ref: { tabId: 't1' }, cell: { x: 0, y: 20 } });
  });

  it("right-click on a tab with nothing on it yet opens the tab's menu, on its words too", async () => {
    const { panel } = await editPanel([]);
    await fireEvent.contextMenu(panel, { clientX: 332, clientY: 400 });
    expect(get(editorMenu)?.target).toEqual({ kind: 'container', ref: { tabId: 't1' }, cell: { x: 10, y: 10 } });
    editorMenu.set(null);
    await fireEvent.contextMenu(screen.getByTestId('empty-tab'), { clientX: 332, clientY: 130 });
    expect(get(editorMenu)?.target).toEqual({ kind: 'container', ref: { tabId: 't1' }, cell: { x: 10, y: 1 } });
  });

  it('press and hold below the tiles opens it on touch; on a tile the press stays the tile\'s own', async () => {
    const { panel, container } = await editPanel();
    const touch = (type: string, x: number, y: number) =>
      Object.assign(new MouseEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: y, button: 0 }), { pointerType: 'touch', pointerId: 7 });
    vi.useFakeTimers();
    try {
      panel.dispatchEvent(touch('pointerdown', 642, 560));
      vi.advanceTimersByTime(450);
      window.dispatchEvent(touch('pointerup', 642, 560));
      expect(get(editorMenu)?.target).toEqual({ kind: 'container', ref: { tabId: 't1' }, cell: { x: 20, y: 15 } });
      editorMenu.set(null);
      // A short tap opens nothing.
      panel.dispatchEvent(touch('pointerdown', 642, 560));
      vi.advanceTimersByTime(100);
      window.dispatchEvent(touch('pointerup', 642, 560));
      expect(get(editorMenu)).toBeNull();
      cellOf(container, 'm1').dispatchEvent(touch('pointerdown', 40, 110));
      vi.advanceTimersByTime(450);
      window.dispatchEvent(touch('pointerup', 40, 110));
      expect(get(editorMenu)?.target).toEqual({ kind: 'node', id: 'm1' });
    } finally {
      vi.useRealTimers();
    }
  });

  it("not outside edit mode, and not on the tab bar or the editing toolbar", async () => {
    const { container } = render(Dashboard, { dashboard: legacy });
    await tick();
    expect(await fireEvent.contextMenu(container.querySelector('.canvas-panel')!, { clientX: 300, clientY: 400 })).toBe(true);
    expect(get(editorMenu)).toBeNull();
    enterEdit();
    await tick();
    for (const sel of ['.dashboard-header', '.edit-toolbar']) {
      const el = container.querySelector(sel);
      expect(el, sel).not.toBeNull();
      await fireEvent.contextMenu(el!, { clientX: 300, clientY: 400 });
      expect(get(editorMenu), sel).toBeNull();
    }
  });

  it('the tab dialog edits the draft only (no request), and the tab bar shows the draft', async () => {
    render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    // The tab's shared edit handle opens the tab dialog.
    await fireEvent.click(screen.getByRole('button', { name: 'Edit Main tab' }));
    await tick();
    const name = screen.getByLabelText('Name *') as HTMLInputElement;
    await fireEvent.input(name, { target: { value: 'Front' } });
    await fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: /^Save/ }));
    expect(draft().tabs.find((t) => t.id === 't1')!.name).toBe('Front');
    await tick();
    expect(screen.getByRole('tab', { name: 'Switch to Front tab' })).toBeInTheDocument();
    noRequestsButSettingsRead(fetchSpy);
  });

  it('Add tab creates the tab in the draft and switches to it', async () => {
    const { container } = render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: /^Add tab/ }));
    await fireEvent.input(screen.getByLabelText('Name *'), { target: { value: 'Media' } });
    await fireEvent.click(screen.getByRole('button', { name: /^Create/ }));
    await tick();
    await tick();
    const added = draft().tabs[draft().tabs.length - 1];
    expect(added.name).toBe('Media');
    expect(screen.getByRole('tab', { name: 'Switch to Media tab' }).getAttribute('aria-selected')).toBe('true');
    expect(container.querySelector(`.tab-canvas[data-tab-id="${added.id}"]`)).not.toBeNull();
    noRequestsButSettingsRead(fetchSpy);
  });

  it('duplicating and deleting a tab from its menu edit the draft (delete asks first)', async () => {
    render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    await fireEvent.contextMenu(screen.getByRole('tab', { name: 'Switch to Main tab' }), { clientX: 10, clientY: 10 });
    await tick();
    await fireEvent.click(within(screen.getByRole('menu')).getByRole('menuitem', { name: 'Duplicate' }));
    await tick();
    await tick();
    expect(draft().tabs.map((t) => t.name)).toEqual(['Main', 'Second', 'Main (Copy)']);
    // The copy is shown, as the old duplicate button did.
    expect(screen.getByRole('tab', { name: 'Switch to Main (Copy) tab' }).getAttribute('aria-selected')).toBe('true');
    await fireEvent.contextMenu(screen.getByRole('tab', { name: 'Switch to Second tab' }), { clientX: 10, clientY: 10 });
    await tick();
    await fireEvent.click(within(screen.getByRole('menu')).getByRole('menuitem', { name: 'Delete' }));
    await tick();
    const { closeConfirmModal } = await import('#lib/stores/confirmModal.ts');
    closeConfirmModal(true);
    await new Promise((r) => setTimeout(r, 0));
    expect(draft().tabs.map((t) => t.name)).toEqual(['Main', 'Main (Copy)']);
    noRequestsButSettingsRead(fetchSpy);
  });

  it('Task 18: each tab has a tick box in edit mode; Ctrl-click ticks a tab without switching; ticking tabs clears ticked tiles', async () => {
    const { liveTabSelection, tickNode } = await import('#lib/stores/nodeSelection.ts');
    const { container } = render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    tickNode('m1');
    const box = screen.getByRole('checkbox', { name: 'Select Main tab' });
    expect(box.getAttribute('aria-checked')).toBe('false');
    await fireEvent.click(box);
    await tick();
    expect(get(liveTabSelection)).toEqual(['t1']);
    expect(get(selectedNodes).size).toBe(0); // one kind at a time
    expect(box.getAttribute('aria-checked')).toBe('true');
    expect(box.closest('.tab-container')!.classList.contains('ticked')).toBe(true);
    // Ctrl-click on Second ticks it and does not switch to it.
    await fireEvent.click(screen.getByRole('tab', { name: 'Switch to Second tab' }), { ctrlKey: true });
    await tick();
    expect(get(liveTabSelection)).toEqual(['t1', 't2']);
    expect(screen.getByRole('tab', { name: 'Switch to Main tab' }).getAttribute('aria-selected')).toBe('true');
    // Every tab's tick box shows while tabs are ticked; the bar names the kind.
    expect(container.querySelectorAll('.tab-container .tick-box.shown').length).toBe(2);
    expect(screen.getByRole('toolbar', { name: 'Ticked items' }).querySelector('[data-ticked-count]')!.textContent!.replace(/\s+/g, ' ')).toBe('2 ticked: 2 tabs');
    // A plain click switches tab and keeps the ticked tabs.
    await fireEvent.click(screen.getByRole('tab', { name: 'Switch to Second tab' }));
    await tick();
    expect(get(liveTabSelection)).toEqual(['t1', 't2']);
    // Escape clears them.
    await fireEvent.keyDown(window, { key: 'Escape' });
    await tick();
    expect(get(liveTabSelection)).toEqual([]);
  });

  it('Task 18: the tab dialog has Move or copy to…, which opens the one dialog for that tab', async () => {
    render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Edit Second tab' }));
    await tick();
    await fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: /Move or copy to…/ }));
    await tick();
    expect(get(editorDialog)).toEqual({ kind: 'movecopy', ids: [], tabIds: ['t2'] });
    await tick();
    expect(screen.getByRole('dialog', { name: 'Move or copy' })).toBeInTheDocument();
  });

  // Tab reorder by drag (the editor's drag engine) is covered in editor/TabReorder.test.ts.

  it('the Dashboard dialog does not come back by itself after edit mode ends with it open (idle timeout)', async () => {
    render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Edit dashboard' }));
    expect(screen.getByRole('dialog', { name: 'Edit dashboard: Home' })).toBeInTheDocument();
    editMode.set(false);
    resetEditSessionForTests();
    await tick();
    expect(screen.queryByRole('dialog', { name: 'Edit dashboard: Home' })).toBeNull();
    enterEdit();
    await tick();
    await tick();
    expect(screen.queryByRole('dialog', { name: 'Edit dashboard: Home' })).toBeNull();
  });

  it('the Dashboard dialog edits the draft only (header and background); its settings read is the only request', async () => {
    render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Edit dashboard' }));
    const dlg = screen.getByRole('dialog', { name: 'Edit dashboard: Home' });
    await fireEvent.input(within(dlg).getByLabelText(/Custom title/), { target: { value: 'Draft title' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect((draft().header as { titleText?: string }).titleText).toBe('Draft title'));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit dashboard: Home' })).toBeNull());
    noRequestsButSettingsRead(fetchSpy);
  });
});

describe('one editing flow: handle, double-click and menu for every item', () => {
  let fetchSpy: ReturnType<typeof vi.fn>;
  beforeEach(() => {
    fetchSpy = vi.fn(() => Promise.reject(new Error('no network in tests')));
    vi.stubGlobal('fetch', fetchSpy);
    editorMenu.set(null);
    editorDialog.set(null);
  });
  const cellOf = (c: HTMLElement, id: string) => c.querySelector(`.tab-canvas [data-node-id="${id}"]`) as HTMLElement;
  const expandedD: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1,
    tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [tile('m1', 'MainTile'), folder('grp', 'Group', [tile('g1', 'InGroup')])] }]
  };

  it('the old per-tab pencil / duplicate / delete buttons are gone', async () => {
    const { container } = render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    expect(container.querySelector('.tab-control-btn')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Duplicate Main tab' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Delete Main tab' })).toBeNull();
  });

  it('no handles outside edit mode', async () => {
    const { container } = render(Dashboard, { dashboard: legacy });
    await tick();
    expect(container.querySelector('[data-edit-handle]')).toBeNull();
  });

  it('tile: the handle and a double-click open its dialog; the handle click does not select it', async () => {
    const { container } = render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    await fireEvent.click(within(cellOf(container, 'm1')).getByRole('button', { name: 'Edit MainTile' }));
    expect(get(editorDialog)).toEqual({ kind: 'tile', id: 'm1' });
    expect(get(selectedNodes).has('m1')).toBe(false);
    editorDialog.set(null);
    await fireEvent.dblClick(cellOf(container, 'm1'));
    expect(get(editorDialog)).toEqual({ kind: 'tile', id: 'm1' });
  });

  it('expanded folder: the handle and a double-click open the folder dialog', async () => {
    config.set(cfg([expandedD])); // the edit session drafts the stored dashboard
    const { container } = render(Dashboard, { dashboard: expandedD });
    enterEdit();
    await tick();
    const f = cellOf(container, 'grp');
    await fireEvent.click(screen.getByRole('button', { name: 'Edit Group' }));
    expect(get(editorDialog)).toEqual({ kind: 'folder', id: 'grp'  });
    expect(get(selectedNodes).has('grp')).toBe(false);
    editorDialog.set(null);
    await fireEvent.dblClick(f);
    expect(get(editorDialog)).toEqual({ kind: 'folder', id: 'grp'  });
    // The inner tile's own handle edits the tile, not the folder.
    editorDialog.set(null);
    await fireEvent.click(screen.getByRole('button', { name: 'Edit InGroup' }));
    expect(get(editorDialog)).toEqual({ kind: 'tile', id: 'g1' });
  });

  it('collapsed folder in edit mode: double-click EDITS; the handle edits; "Open" in its menu opens it in place', async () => {
    const { container } = render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    const face = cellOf(container, 'box').querySelector('.folder-collapsed-tile') as HTMLElement;
    await fireEvent.dblClick(face);
    await tick();
    expect(get(editorDialog)).toEqual({ kind: 'folder', id: 'box'  });
    editorDialog.set(null);
    await fireEvent.click(screen.getByRole('button', { name: 'Edit Box' }));
    expect(get(editorDialog)).toEqual({ kind: 'folder', id: 'box'  });
    editorDialog.set(null);
    await fireEvent.contextMenu(cellOf(container, 'box'), { clientX: 5, clientY: 5 });
    await tick();
    const menu = screen.getByRole('menu');
    expect(within(menu).getByRole('menuitem', { name: 'Edit…' })).toBeInTheDocument();
    await fireEvent.click(within(menu).getByRole('menuitem', { name: 'Open' }));
    await tick();
    expect((get(session)!.draft.tabs[0].items[1] as any).folder.open).toBe(true);
    expect(cellOf(container, 'box').classList.contains('collapsed')).toBe(false);
  });

  it('edit mode search reveal: a saved-minimised folder opens like the menu\'s Open — an undoable draft change, never an error', async () => {
    const { container } = render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    toast.clear();
    expect(cellOf(container, 'box').classList.contains('collapsed')).toBe(true);
    requestReveal({ dashboardId: 'd1', tabId: 't1', folderIds: ['box'], tileId: 'in1' });
    await waitFor(() => expect(cellOf(container, 'in1')).not.toBeNull());
    expect((get(session)!.draft.tabs[0].items[1] as any).folder.open).toBe(true);
    expect(get(session)!.undo).toHaveLength(1);
    expect(get(session)!.lastLabel).toBe('Open folder');
    expect(get(toast).filter((t) => t.type === 'error')).toEqual([]);
    await waitFor(() => expect(cellOf(container, 'in1')!.contains(document.activeElement)).toBe(true));
    expect(get(folderViewFor('d1'))).toEqual({}); // a draft change, not this viewer's view
  });

  it('collapsed folder outside edit mode: a click opens it in place, and there is no handle', async () => {
    const { container } = render(Dashboard, { dashboard: legacy });
    await tick();
    const face = cellOf(container, 'box').querySelector('.folder-collapsed-tile') as HTMLElement;
    await fireEvent.click(face);
    await tick();
    expect(cellOf(container, 'box').classList.contains('collapsed')).toBe(false);
    expect(get(editorDialog)).toBeNull();
  });

  it('tab: the handle, a double-click and the menu\'s Edit all open the tab dialog', async () => {
    render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    const tabEl = screen.getByRole('tab', { name: 'Switch to Second tab' });
    // Handle.
    await fireEvent.click(screen.getByRole('button', { name: 'Edit Second tab' }));
    await tick();
    expect(get(editorDialog)).toEqual({ kind: 'tab', id: 't2' });
    expect((screen.getByLabelText('Name *') as HTMLInputElement).value).toBe('Second');
    await fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: /^Cancel/ }));
    await tick();
    expect(get(editorDialog)).toBeNull();
    expect(screen.queryByLabelText(/Name \*/)).toBeNull();
    // Double-click.
    await fireEvent.dblClick(tabEl);
    await tick();
    expect(get(editorDialog)).toEqual({ kind: 'tab', id: 't2' });
    expect((screen.getByLabelText('Name *') as HTMLInputElement).value).toBe('Second');
    editorDialog.set(null);
    await tick();
    // Right-click: the shared menu with Edit, Select, Select everything on <tab>, Select all tabs, then the tabs' actions.
    await fireEvent.contextMenu(tabEl, { clientX: 40, clientY: 12 });
    expect(get(editorMenu)).toEqual({ x: 40, y: 12, target: { kind: 'tab', id: 't2' } });
    await tick();
    const menu = screen.getByRole('menu', { name: 'Tab actions: Second' });
    expect(within(menu).getAllByRole('menuitem').map((b) => b.textContent?.trim())).toEqual(['Edit…', 'Tick', 'Select everything on Second', 'Select all tabs', 'Move or copy to…', 'Duplicate', 'Tab order…', 'Delete']);
    await fireEvent.click(within(menu).getByRole('menuitem', { name: 'Edit…' }));
    await tick();
    expect(get(editorDialog)).toEqual({ kind: 'tab', id: 't2' });
    expect((screen.getByLabelText('Name *') as HTMLInputElement).value).toBe('Second');
    noRequestsButSettingsRead(fetchSpy);
  });

  it('a tab dialog whose tab has gone (undo) closes, saying so', async () => {
    const { toast } = await import('#lib/stores/toast.ts');
    const err = vi.spyOn(toast, 'error');
    render(Dashboard, { dashboard: legacy });
    enterEdit();
    await tick();
    editorDialog.set({ kind: 'tab', id: 'nope' });
    await tick();
    await tick();
    expect(get(editorDialog)).toBeNull();
    expect(err).toHaveBeenCalledWith(expect.stringMatching(/no longer exists/));
  });
});

// Item 16 (fix round 1): a coloured tab's name follows the ONE text rule tiles and folders use.
describe('coloured tabs use the one text colour rule', () => {
  const coloured: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'ct', name: 'Colours', path: '/colours', position: 0, revision: 1,
    tabs: [
      { stopsStatusChecks: false, id: 'a', name: 'Amber', color: '#f59e0b', items: [] },
      { stopsStatusChecks: false, id: 'n', name: 'Navy', color: '#0f172a', items: [] },
      { stopsStatusChecks: false, id: 'l', name: 'Forced', color: '#3b82f6', textColor: 'light', items: [] },
      { id: 'p', name: 'Plain', stopsStatusChecks: false, items: [] }
    ]
  };
  const tabEl = (c: HTMLElement, id: string) => c.querySelector(`[data-tab-button="${id}"]`) as HTMLElement;
  it('#f59e0b gives black, a dark colour white, a stored Light is honoured; no colour keeps the theme', async () => {
    config.set(cfg([coloured]));
    const { container } = render(Dashboard, { dashboard: coloured });
    await tick();
    expect(tabEl(container, 'a').style.getPropertyValue('--tab-text')).toBe('#000000');
    expect(tabEl(container, 'n').style.getPropertyValue('--tab-text')).toBe('#ffffff');
    expect(tabEl(container, 'l').style.getPropertyValue('--tab-text')).toBe('#ffffff');
    expect(tabEl(container, 'p').style.getPropertyValue('--tab-text')).toBe('');
    expect(tabEl(container, 'p').classList.contains('custom-color')).toBe(false);
  });
  it('the CSS draws the name in --tab-text, with no brightness filter changing the colour as drawn', async () => {
    const { readFileSync } = await import('node:fs');
    const { resolve } = await import('node:path');
    const css = readFileSync(resolve(__dirname, 'Dashboard.svelte'), 'utf8');
    expect(css).toMatch(/\.tab\.custom-color,\s*\.tab\.custom-color:hover,\s*\.tab\.custom-color\.active\s*\{\s*color:\s*var\(--tab-text\)/);
    expect(css).not.toMatch(/\.tab\.custom-color[^{]*\{[^}]*filter:\s*brightness/);
  });
});

// Fix round 2 (N2, N3): a visible hover on both themes; an unreadable tab colour says why in visible
// text (not a tooltip only) and keeps the focus ring.
describe('coloured tabs: hover and unreadable colours', () => {
  const css = async () => {
    const { readFileSync } = await import('node:fs');
    const { resolve } = await import('node:path');
    return readFileSync(resolve(__dirname, 'Dashboard.svelte'), 'utf8');
  };
  it('hover draws the theme outline token (contrasts with the page on light and dark), never white', async () => {
    const c = await css();
    expect(c).toMatch(/\.tab\.custom-color:hover\s*\{\s*border-color:\s*var\(--tab-outline\)/);
    expect(c).not.toMatch(/\.tab\.custom-color:hover\s*\{[^}]*rgba\(255,\s*255,\s*255/);
  });
  it('the unreadable-colour marker is not an outline (the focus ring stays)', async () => {
    const c = await css();
    const rule = /\.tab\.colour-unreadable\s*\{([^}]*)\}/.exec(c)?.[1] ?? '';
    expect(rule).not.toMatch(/(^|[^-])outline\s*:/);
    expect(rule).toMatch(/box-shadow/);
  });
  it('in edit mode a visible note names the tab and says why; it is the tab\'s accessible description', async () => {
    const bad: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
      id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1,
      tabs: [{ ...layoutD1.tabs[0], color: 'bluish' }, layoutD1.tabs[1]]
    };
    config.set(cfg([bad, v3d]));
    enterEdit('d1');
    const { container } = render(Dashboard, { dashboard: bad });
    await tick();
    const note = screen.getByText(/"Main" tab: its colour can't be read, so the theme colour shows\. Pick a colour in Edit tab\./);
    expect(note.getAttribute('role')).toBe('status');
    const tab = container.querySelector('[data-tab-button="t1"]') as HTMLElement;
    expect(tab.classList.contains('colour-unreadable')).toBe(true);
    expect(tab.getAttribute('aria-describedby')).toBe(note.id);
    // Not in view mode, and not for a readable colour.
    expect(container.querySelector('[data-tab-button="t2"]')?.hasAttribute('aria-describedby')).toBe(false);
  });
});

// Task 9.28, A28-5: it sent the admin to Settings, where no tab can be added.
describe('a dashboard with no tabs says where to add one', () => {
  const TITLE = 'No tabs yet on this dashboard';
  const said = (container: HTMLElement) => [...container.querySelectorAll('.empty-dashboard p, .empty-dashboard a')].map((e) => e.textContent?.trim());
  const show = () => said(render(Dashboard, { dashboard: { ...layoutD1, tabs: [] } }).container);
  const HINT = 'Tabs let you organise tiles and folders by purpose (e.g. Media, Tools, Networking).';

  it('signed in: the clicks that add one, and no way to Settings', () => {
    isAuthenticated.set(true);
    expect(show()).toEqual([TITLE, HINT, 'To add one, click the pencil in the top bar, then Add your first tab.']);
  });

  it('a visitor is only told it has none', () => {
    expect(show()).toEqual([TITLE]);
  });
});
