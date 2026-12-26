import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { READ_FORMAT } from '$lib/generated/wire';
import { render, screen, cleanup, fireEvent, waitFor } from '@testing-library/svelte';

// Task 93: someone not signed in is never sent an Admin only dashboard, so an address with no dashboard
// for them says one thing for both "none here" and "admin only", with See the dashboards you can open,
// and Sign in on a wider screen (none on a narrow one). A signed-in admin's unknown address is as before.
// An admin who signs out on an Admin only dashboard goes to the first one a viewer may open.

const pageStore = vi.hoisted(() => ({ set: null as null | ((p: unknown) => void) }));
vi.mock('$app/stores', async () => {
  const { writable } = await import('svelte/store');
  const page = writable({ url: new URL('http://localhost/lab'), params: { dashboard: 'lab' }, route: { id: '/[dashboard]' } });
  pageStore.set = page.set as (p: unknown) => void;
  return { page, navigating: writable(null), updated: writable(false) };
});
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$lib/utils/api', async (orig) => ({
  ...(await orig<typeof import('$lib/utils/api')>()),
  getConfig: vi.fn(() => new Promise(() => {})),
  getConfigFor: vi.fn(() => new Promise(() => {})),
  getDashboard: vi.fn(() => new Promise(() => {}))
}));

import { goto } from '$app/navigation';
import { config, configLoading, configError } from '$lib/stores/config';
import { isAuthenticated, authChecked } from '$lib/stores/auth';
import Page from './+page.svelte';
import type { Config } from '$lib/types';
import type { TreeDashboard } from '$lib/types/layout';

const NOT_HERE = "There's no dashboard at this address, or it's for the admin only.";

class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width: 1440 } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}

const dash = (id: string, order: number, extra: Partial<TreeDashboard> = {}): TreeDashboard => ({
  id, name: id.toUpperCase(), path: `/${id}`, position: order, adminOnly: false, revision: 1,
  tabs: [{ id: `t-${id}`, name: 'Main', stopsStatusChecks: false, items: [] }], ...extra
}) as unknown as TreeDashboard;
const doc = (dashboards: TreeDashboard[], signedOut: boolean): Config =>
  ({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards, ...(signedOut ? { signedOutView: true } : {}) }) as unknown as Config;

let realMatchMedia: typeof window.matchMedia;
function narrow(on: boolean) {
  window.matchMedia = ((query: string) => ({
    matches: on && query === '(max-width: 480px)', media: query, onchange: null,
    addEventListener: () => {}, removeEventListener: () => {}, addListener: () => {}, removeListener: () => {},
    dispatchEvent: () => false
  })) as unknown as typeof window.matchMedia;
}

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', FakeRO);
  vi.mocked(goto).mockClear();
  realMatchMedia = window.matchMedia;
  narrow(false);
  configError.set(null);
  configLoading.set(false);
  pageStore.set!({ url: new URL('http://localhost/lab'), params: { dashboard: 'lab' }, route: { id: '/[dashboard]' } });
});
afterEach(() => {
  cleanup();
  isAuthenticated.set(false);
  authChecked.set(false);
  window.matchMedia = realMatchMedia;
  vi.unstubAllGlobals();
  config.set(null);
});

describe('an address with no dashboard for someone not signed in', () => {
  it('wider screen: the one sentence, See the dashboards you can open (to the first) and Sign in', async () => {
    config.set(doc([dash('kitchen', 1), dash('home', 0)], true));
    render(Page);
    expect(screen.getByText(NOT_HERE)).toBeTruthy();
    expect(screen.getByRole('main').contains(screen.getByText(NOT_HERE))).toBe(true);
    expect(screen.queryByText('Dashboard not found')).toBeNull();
    expect(screen.queryByText(/doesn't exist/)).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'See the dashboards you can open' }));
    expect(goto).toHaveBeenCalledWith('/home');
    await fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByRole('dialog', { name: /Sign in/ })).toBeTruthy();
  });

  it('narrow screen: the same sentence and See the dashboards you can open, no Sign in', () => {
    narrow(true);
    config.set(doc([dash('home', 0)], true));
    render(Page);
    expect(screen.getByText(NOT_HERE)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'See the dashboards you can open' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Sign in' })).toBeNull();
  });

  it('with no dashboard to open, See the dashboards you can open goes to "/" (which says why)', async () => {
    config.set({ ...doc([], true), allAdminOnly: true });
    render(Page);
    await fireEvent.click(screen.getByRole('button', { name: 'See the dashboards you can open' }));
    expect(goto).toHaveBeenCalledWith('/');
  });

  it('a signed-in admin at an unknown address still gets "Dashboard not found"', () => {
    config.set(doc([dash('home', 0)], false));
    render(Page);
    expect(screen.getByText('Dashboard not found')).toBeTruthy();
    expect(screen.queryByText(NOT_HERE)).toBeNull();
  });
});

describe('an admin signing out on an Admin only dashboard', () => {
  it('goes to the first dashboard a viewer may open, not the no-dashboard page', async () => {
    config.set(doc([dash('home', 0), dash('lab', 1, { adminOnly: true })], false));
    render(Page);
    expect(screen.queryByText(NOT_HERE)).toBeNull();
    // Signing out: the admin's config is dropped, then the signed-out view (without "lab") arrives.
    configLoading.set(true);
    config.set(null);
    config.set(doc([dash('home', 0)], true));
    configLoading.set(false);
    await waitFor(() => expect(goto).toHaveBeenCalledWith('/home', { replaceState: true }));
  });

  it('on a dashboard that is not Admin only, a vanished address is just the no-dashboard page (no jump)', async () => {
    config.set(doc([dash('home', 0), dash('lab', 1)], false));
    render(Page);
    config.set(doc([dash('home', 0)], true));
    await screen.findByText(NOT_HERE);
    expect(goto).not.toHaveBeenCalled();
  });
});

describe('fix round 1', () => {
  const goToSeg = (seg: string) =>
    pageStore.set!({ url: new URL(`http://localhost/${seg}`), params: { dashboard: seg }, route: { id: '/[dashboard]' } });

  it('an admin who went on to a mistyped address and then signs out is not moved', async () => {
    config.set(doc([dash('home', 0), dash('lab', 1, { adminOnly: true })], false));
    render(Page);
    goToSeg('labb');
    await screen.findByText('Dashboard not found');
    configLoading.set(true);
    config.set(null);
    config.set(doc([dash('home', 0)], true));
    configLoading.set(false);
    await screen.findByText(NOT_HERE);
    expect(goto).not.toHaveBeenCalled();
  });

  it('an Admin only dashboard still held while this browser is signed out (a failed logout) is not shown', async () => {
    authChecked.set(true);
    isAuthenticated.set(false);
    config.set(doc([dash('lab', 0, { adminOnly: true }), dash('home', 1)], false));
    render(Page);
    expect(screen.getByText(NOT_HERE)).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: 'See the dashboards you can open' }));
    expect(goto).toHaveBeenCalledWith('/home');
  });

  it('signed in, the Admin only dashboard shows', () => {
    authChecked.set(true);
    isAuthenticated.set(true);
    config.set(doc([dash('lab', 0, { adminOnly: true })], false));
    render(Page);
    expect(screen.queryByText(NOT_HERE)).toBeNull();
  });
});

describe('fix round 2', () => {
  it('signing out on a shown Admin only dashboard goes straight to the first visible one: no notice first', async () => {
    authChecked.set(true);
    isAuthenticated.set(true);
    config.set(doc([dash('lab', 0, { adminOnly: true }), dash('home', 1)], false));
    render(Page);
    expect(screen.queryByText(NOT_HERE)).toBeNull();
    // Signing out: the admin's view is dropped and the dashboards are read again (auth's forgetSignedInView).
    isAuthenticated.set(false);
    await Promise.resolve();
    expect(screen.queryByText(NOT_HERE)).toBeNull();
    expect(screen.queryByText('Dashboard not found')).toBeNull();
    // The signed-out view (no "lab") arrives: straight to the first visible dashboard, never the notice.
    config.set(doc([dash('home', 1)], true));
    configLoading.set(false);
    await waitFor(() => expect(goto).toHaveBeenCalledWith('/home', { replaceState: true }));
    expect(goto).toHaveBeenCalledTimes(1);
    expect(screen.queryByText(NOT_HERE)).toBeNull();
  });

  it('a signed-in admin on a narrow screen: an Admin only address shows the viewer page (no Sign in)', () => {
    narrow(true);
    authChecked.set(true);
    isAuthenticated.set(true);
    config.set(doc([dash('lab', 0, { adminOnly: true }), dash('home', 1)], false));
    render(Page);
    expect(screen.getByText(NOT_HERE)).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Sign in' })).toBeNull();
  });
});

describe('fix round 2: hidden while the admin view is still held', () => {
  it('the window turning narrow on a shown Admin only dashboard: straight to the first visible one', async () => {
    authChecked.set(true);
    isAuthenticated.set(true);
    config.set(doc([dash('lab', 0, { adminOnly: true }), dash('home', 1)], false));
    let real = window.matchMedia;
    const listeners = new Set<() => void>();
    let isNarrow = false;
    window.matchMedia = ((q: string) => ({
      get matches() { return isNarrow && q === '(max-width: 480px)'; }, media: q, onchange: null,
      addEventListener: (_: string, f: () => void) => listeners.add(f), removeEventListener: (_: string, f: () => void) => listeners.delete(f),
      addListener: () => {}, removeListener: () => {}, dispatchEvent: () => false
    })) as unknown as typeof window.matchMedia;
    try {
      render(Page);
      expect(screen.queryByText(NOT_HERE)).toBeNull();
      isNarrow = true;
      for (const f of [...listeners]) f();
      await waitFor(() => expect(goto).toHaveBeenCalledWith('/home', { replaceState: true }));
      expect(screen.queryByText(NOT_HERE)).toBeNull();
    } finally {
      window.matchMedia = real;
      real = undefined as never;
    }
  });
});
