import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { READ_FORMAT } from '$lib/generated/wire';
import { render, screen, cleanup } from '@testing-library/svelte';
import { tick } from 'svelte';

// A dashboard whose address changes while it is open (the Edit dashboard dialog's Save, from edit
// mode or elsewhere): the page keeps showing it and the browser moves to the new address, built with
// dashboardHref. Nothing is left on an address that no longer exists.

const pageStore = vi.hoisted(() => ({ set: null as null | ((p: unknown) => void) }));
vi.mock('$app/stores', async () => {
  const { writable } = await import('svelte/store');
  const page = writable({ url: new URL('http://localhost/den'), params: { dashboard: 'den' }, route: { id: '/[dashboard]' } });
  pageStore.set = page.set as (p: unknown) => void;
  return { page, navigating: writable(null), updated: writable(false) };
});
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));

import { goto } from '$app/navigation';
import { config, configError, configLoading, resetPartialLoadingForTests, resolveDashboardRoute } from '$lib/stores/config';
import { get } from 'svelte/store';
import { editEntry } from '$lib/stores/editMode';
import Page from './+page.svelte';
import type { Config } from '$lib/types';

class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width: 1440 } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}

const docWith = (name: string, path: string, extra: Record<string, unknown>[] = []): Config => ({
  format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
  dashboards: [
    { id: 'd1', name, path, position: 0, revision: 2, adminOnly: false, tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [] }] },
    ...extra
  ]
}) as unknown as Config;
const goTo = (seg: string, search = '') =>
  pageStore.set!({ url: new URL(`http://localhost/${seg}${search}`), params: { dashboard: seg }, route: { id: '/[dashboard]' } });

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', FakeRO);
  vi.clearAllMocks();
  resetPartialLoadingForTests();
  config.set(null);
  configError.set(null);
  configLoading.set(false);
  editEntry.set(null);
});
afterEach(() => {
  cleanup();
  config.set(null);
  vi.unstubAllGlobals();
});

describe('dashboard page: its address changed while open', () => {
  it('keeps showing the dashboard and moves the browser to the new address (replacing the old one)', async () => {
    goTo('den', '?x=1');
    config.set(docWith('Den', '/den'));
    render(Page);
    await tick();
    expect(goto).not.toHaveBeenCalled();
    config.set(docWith('Media Room', '/media room'));
    await tick();
    expect(screen.queryByText('Dashboard not found')).toBeNull();
    expect(goto).toHaveBeenCalledWith('/media%20room?x=1', { replaceState: true, keepFocus: true, noScroll: true });
  });

  it('one use: once the browser is at the new address, the old one is "not found" again', async () => {
    vi.mocked(goto).mockImplementationOnce(async () => goTo('new'));
    goTo('den');
    config.set(docWith('Den', '/den'));
    render(Page);
    await tick();
    config.set(docWith('Den', '/new'));
    await vi.waitFor(() => expect(goto).toHaveBeenCalledTimes(1));
    await tick();
    expect(resolveDashboardRoute('den', get(config)!)).toBeUndefined();
    expect(resolveDashboardRoute('new', get(config)!)?.id).toBe('d1');
    goTo('den'); // typed in again later
    await tick();
    expect(screen.getByText('Dashboard not found')).toBeInTheDocument();
    expect(goto).toHaveBeenCalledTimes(1);
  });

  it('an address opened by id, or one that is still the dashboard\'s, goes nowhere', async () => {
    goTo('d1');
    config.set(docWith('Den', '/den'));
    render(Page);
    await tick();
    config.set(docWith('Den', '/elsewhere'));
    await tick();
    expect(goto).not.toHaveBeenCalled();
  });

  it('the old address taken by another dashboard opens that one, not the moved one', async () => {
    goTo('den');
    config.set(docWith('Den', '/den'));
    render(Page);
    await tick();
    config.set(docWith('Den', '/new', [{ id: 'd2', name: 'Newcomer', path: '/den', position: 1, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [] }]));
    await tick();
    expect(goto).not.toHaveBeenCalled();
  });

  it('an address no dashboard ever had is still "not found"', async () => {
    goTo('nowhere');
    config.set(docWith('Den', '/den'));
    render(Page);
    await tick();
    expect(screen.getByText('Dashboard not found')).toBeInTheDocument();
    expect(goto).not.toHaveBeenCalled();
  });
});
