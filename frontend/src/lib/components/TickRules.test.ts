import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen, fireEvent, within, cleanup } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';

// Task 130 part B (owner 2026-11-22, option (a)): only what you ticked shows a tick, so the number of ticks you can
// see always equals the count in the ticked row. Tiles and folders mix freely; tabs are their own level (ticking one
// kind unticks the other, and that is said); a ticked folder carries what is inside it, which shows no tick box of
// its own while it is ticked and can't be ticked on its own.

vi.mock('$app/stores', async () => {
  const { writable } = await import('svelte/store');
  const page = writable({ url: new URL('http://localhost/'), params: {}, route: { id: '/' }, status: 200, error: null, data: {}, form: undefined });
  return { page, navigating: writable(null), updated: writable(false) };
});

import Dashboard from './Dashboard.svelte';
import { config } from '$lib/stores/config';
import { editMode } from '$lib/stores/editMode';
import { isAuthenticated } from '$lib/stores/auth';
import { resetFolderViewsForTests } from '$lib/stores/folderView';
import { resetOpenInPlaceForTests } from '$lib/stores/openInPlace';
import { begin, resetEditSessionForTests } from '$lib/stores/editSession';
import {
  clearAllSelection, liveTabSelection, selectedNodes, selectOnly, tickNode, tickTab, toggleNode
} from '$lib/stores/nodeSelection';
import { toast } from '$lib/stores/toast';
import type { Config } from '$lib/types';
import type { TreeDashboard, TreeItem } from '$lib/types/layout';

class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width: 1440 } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}

const kid = (id: string, name: string): TreeItem =>
  ({ kind: 'link', id, name, link: { url: 'http://x.test', statusCheck: false }, icon: '', size: 'medium' }) as unknown as TreeItem;
const tile = (id: string, name: string, x: number, y: number): TreeItem =>
  ({ ...kid(id, name), placement: { x, y, w: 4, h: 4 } }) as unknown as TreeItem;

// Main: tiles Alpha, Bravo, folder Services (Kilo, Lima) open on the tab, folder Box (Inner folder (Deep)) open too.
const dash: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
  id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1,
  tabs: [
    { id: 't1', name: 'Main', stopsStatusChecks: false, items: [
      tile('a', 'Alpha', 0, 0), tile('b', 'Bravo', 4, 0),
      { kind: 'folder', id: 'svc', name: 'Services', folder: { open: true, contentSize: 'medium', items: [kid('k1', 'Kilo'), kid('k2', 'Lima')], showTitle: true, stopsStatusChecks: false }, size: 'medium',
        placement: { x: 0, y: 4, w: 16, h: 12 } } as unknown as TreeItem
    ] },
    { id: 't2', name: 'Second', stopsStatusChecks: false, items: [tile('s1', 'SecondTile', 0, 0)] }
  ]
};

beforeEach(() => {
  resetEditSessionForTests();
  clearAllSelection();
  vi.stubGlobal('ResizeObserver', FakeRO);
  localStorage.clear();
  resetFolderViewsForTests();
  resetOpenInPlaceForTests();
  config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] } as unknown as Config);
  toast.clear();
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  editMode.set(false);
  isAuthenticated.set(false);
  config.set(null);
});

async function editing() {
  const r = render(Dashboard, { dashboard: dash });
  isAuthenticated.set(true);
  begin('d1');
  editMode.set(true);
  await tick();
  await tick();
  return r;
}

/** Every tick mark you can see: a checked tick box on the canvas or the tab strip. */
const visibleTicks = (root: HTMLElement) => root.querySelectorAll('[data-tick-box][aria-checked="true"]').length;
/** An item's own tick box (null: it shows none). */
const ownBox = (root: HTMLElement, id: string) => {
  const host = root.querySelector<HTMLElement>(`.canvas-panel.editing [data-node-id="${id}"]`);
  return host ? [...host.querySelectorAll<HTMLElement>('[data-tick-box]')].find((b) => b.closest('[data-node-id]') === host) ?? null : null;
};
const row = () => screen.queryByRole('toolbar', { name: 'Ticked items' });
const countText = () => row()?.querySelector('[data-ticked-count]')?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const status = () => screen.getAllByRole('status').find((s) => s.classList.contains('sr-only') && s.closest('[aria-label="Editing"]'))!;
/** The total the count starts with: "3 ticked: 2 tiles and Services (and the 2 tiles in it)" → 3. */
const counted = (text: string) => Number(text.match(/^(\d+) ticked/)?.[1] ?? NaN);

describe('Task 130 part B: what "ticked" means', () => {
  it('a ticked folder: the items in it show no tick box of their own; untick it and their boxes come back, unticked', async () => {
    const { container } = await editing();
    expect(ownBox(container, 'k1')).not.toBeNull();
    tickNode('svc');
    await tick();
    expect(ownBox(container, 'svc')!.getAttribute('aria-checked')).toBe('true');
    expect(ownBox(container, 'k1')).toBeNull();
    expect(ownBox(container, 'k2')).toBeNull();
    expect(countText()).toBe('1 ticked: Services (and the 2 tiles in it)');
    expect(visibleTicks(container)).toBe(1);
    tickNode('svc');
    await tick();
    expect(ownBox(container, 'k1')!.getAttribute('aria-checked')).toBe('false');
    expect(ownBox(container, 'k2')!.getAttribute('aria-checked')).toBe('false');
  });

  it('ticking a folder that holds ticked items drops their own ticks and says they are now included with it', async () => {
    const { container } = await editing();
    tickNode('k1');
    tickNode('k2');
    tickNode('a');
    await tick();
    expect(countText()).toBe('3 ticked: 3 tiles');
    expect(visibleTicks(container)).toBe(3);
    tickNode('svc');
    await tick();
    await tick();
    expect([...get(selectedNodes)].sort()).toEqual(['a', 'svc']);
    expect(countText()).toBe('2 ticked: 1 tile and Services (and the 2 tiles in it)');
    expect(visibleTicks(container)).toBe(2);
    expect(status().textContent).toBe('2 ticked: 1 tile and Services (and the 2 tiles in it). 2 tiles are now included with "Services".');
  });

  it('an item inside a ticked folder cannot be ticked on its own (Ctrl/Cmd-click says why); nothing changes', async () => {
    const { container } = await editing();
    tickNode('svc');
    await tick();
    const info = vi.spyOn(toast, 'info');
    toggleNode('k1', true); // Ctrl/Cmd-click
    await tick();
    expect(info).toHaveBeenCalledWith('"Kilo" is already included with "Services": untick "Services" to tick it on its own.');
    expect([...get(selectedNodes)]).toEqual(['svc']);
    expect(visibleTicks(container)).toBe(1);
  });

  it('fix round 1 (review M1): a folder only clicked covers nothing; ticking inside it starts ticking with that item', async () => {
    const { container } = await editing();
    toggleNode('svc', false); // a plain click: no ticked row, no tick
    await tick();
    expect(row()).toBeNull();
    expect(ownBox(container, 'k1')).not.toBeNull();
    tickNode('k1');
    await tick();
    expect([...get(selectedNodes)]).toEqual(['k1']);
    expect(countText()).toBe('1 ticked: 1 tile');
    expect(visibleTicks(container)).toBe(1);
  });

  it('tabs are their own level: ticking a tab unticks the tiles and folders, and ticking a tile unticks the tabs; each is said', async () => {
    const { container } = await editing();
    tickNode('a');
    tickNode('svc');
    await tick();
    tickTab('t2');
    await tick();
    await tick();
    expect(get(selectedNodes).size).toBe(0);
    expect(get(liveTabSelection)).toEqual(['t2']);
    expect(countText()).toBe('1 ticked: 1 tab');
    expect(visibleTicks(container)).toBe(1);
    expect(status().textContent).toBe('1 ticked: 1 tab. Tiles and folders unticked.');
    tickNode('b');
    await tick();
    await tick();
    expect(get(liveTabSelection)).toEqual([]);
    expect(countText()).toBe('1 ticked: 1 tile');
    expect(status().textContent).toBe('1 ticked: 1 tile. Tabs unticked.');
    // A Select-all style replace (selectOnly) unticks tabs the same way, and says so.
    tickTab('t1');
    await tick();
    selectOnly(['a', 'b'], 'all');
    await tick();
    await tick();
    expect(get(liveTabSelection)).toEqual([]);
    expect(status().textContent).toBe('2 ticked: 2 tiles. Tabs unticked.');
  });

  it('the owner\'s rule: after any ticking sequence, the ticks you can see equal the number in the bar', async () => {
    const { container } = await editing();
    const steps: (() => void)[] = [
      () => tickNode('k1'),
      () => tickNode('a'),
      () => tickNode('svc'), // covers k1
      () => toggleNode('k2', true), // refused: inside Services
      () => tickNode('b'),
      () => tickNode('svc'), // unticked: k1 and k2 back, unticked
      () => tickNode('k2'),
      () => tickTab('t1'), // tabs: items unticked
      () => tickTab('t2'),
      () => tickNode('k1'), // items: tabs unticked
      () => selectOnly(['svc', 'k1', 'k2', 'a'], 'tick'), // a folder and its own items: only the folder stays
      () => tickNode('a')
    ];
    for (const step of steps) {
      step();
      await tick();
      await tick();
      const shown = visibleTicks(container);
      const words = countText();
      if (shown === 0) expect(row()).toBeNull();
      else expect(counted(words), `"${words}" with ${shown} ticks shown`).toBe(shown);
    }
    expect(countText()).toBe('1 ticked: Services (and the 2 tiles in it)');
    expect(within(row()!).getByRole('button', { name: 'Untick all (Esc)' })).toBeInTheDocument();
    await fireEvent.click(within(row()!).getByRole('button', { name: 'Untick all (Esc)' }));
    await tick();
    expect(visibleTicks(container)).toBe(0);
  });
});
