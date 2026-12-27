import { describe, it, expect, beforeEach, vi } from 'vitest';
import { READ_FORMAT } from '$lib/generated/wire';
import { get } from 'svelte/store';
import type { Config } from '$lib/types';
import type { TreeDashboard } from '$lib/types/layout';

// Viewer pages load only the open dashboard first (GET /api/config?dashboard=), then the rest in
// the background (GET /api/config). Nothing ever shows a partial set as complete, and answers at
// different revisions are never shown together.

const pageStore = vi.hoisted(() => ({ set: null as null | ((p: unknown) => void) }));
vi.mock('$app/stores', async () => {
  const { writable } = await import('svelte/store');
  const page = writable({ url: new URL('http://localhost/a'), params: { dashboard: 'a' }, route: { id: '/[dashboard]' } });
  pageStore.set = page.set as (p: unknown) => void;
  return { page, navigating: writable(null), updated: writable(false) };
});

vi.mock('$lib/utils/api', async () => {
  const actual = await vi.importActual<typeof import('$lib/utils/api')>('$lib/utils/api');
  return {
    ...actual,
    getConfig: vi.fn(),
    getConfigFor: vi.fn(),
    getDashboard: vi.fn(),
    saveDashboard: vi.fn(),
    updateSetting: vi.fn(),
    listSettings: vi.fn(),
    getDashboardSettings: vi.fn()
  };
});

vi.mock('$lib/utils/swCache', async () => ({
  ...(await vi.importActual<object>('$lib/utils/swCache')),
  dropKeptConfigReads: vi.fn(async () => {})
}));

import * as api from '$lib/utils/api';
import { noteKept, dropKeptConfigReads } from '$lib/utils/swCache';
import {
  config,
  configError,
  layoutStale,
  showingKept,
  keptFailure,
  keptAt,
  configReadRunning,
  retryLoadForPage,
  applySavedLayout,
  saveGlobalSetting,
  signedOutButtonsHidden,
  configLoading,
  noticesStale,
  loadConfig,
  otherDashboards,
  retryOtherDashboards,
  ensureFullConfig,
  hasPartialDashboards,
  fetchDashboard,
  dashboardFetches,
  DASHBOARD_MISMATCH,
  WHOLE_LOAD_TIMEOUT_MS,
  resetPartialLoadingForTests,
  saveDashboardDetails,
  layoutFormProblem,
  SIGNED_OUT_VIEW,
  STILL_SIGNED_OUT_VIEW
} from './config';
import { isAuthenticated } from './auth';
import { editMode, editEntry, enableEditMode } from './editMode';
import { session, begin, resetEditSessionForTests } from './editSession';
import { toast } from './toast';

const tab = (id: string) => ({ id: `t-${id}`, name: 'Main', stopsStatusChecks: false, items: [] });
function full(id: string, revision: number): TreeDashboard {
  return { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], id, name: id.toUpperCase(), path: `/${id}`, position: id.charCodeAt(0), revision, tabs: [tab(id)] } as TreeDashboard;
}
function index(id: string, revision: number): TreeDashboard {
  return { id, name: id.toUpperCase(), path: `/${id}`, position: id.charCodeAt(0), revision, partial: true } as unknown as TreeDashboard;
}
const doc = (...ds: TreeDashboard[]): Config => ({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: ds });
const idx = (configRevision: string, ...ds: TreeDashboard[]) => ({ config: doc(...ds), configRevision });

function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}
const flush = async () => {
  for (let i = 0; i < 10; i++) await Promise.resolve();
};

/** Every value the store takes: which revision each dashboard it holds in full is at. */
function watchShown() {
  const seen: Array<Record<string, number>> = [];
  const unsub = config.subscribe((c) => {
    if (!c) return;
    const shown: Record<string, number> = {};
    for (const d of c.dashboards) if (d.partial !== true) shown[d.id] = d.revision;
    seen.push(shown);
  });
  return { seen, unsub };
}

beforeEach(() => {
  vi.clearAllMocks();
  vi.spyOn(console, 'error').mockImplementation(() => {}); // the failures below are expected
  resetPartialLoadingForTests();
  resetEditSessionForTests();
  config.set(null);
  configError.set(null);
  layoutStale.set(false);
  editMode.set(false);
  editEntry.set(null);
  isAuthenticated.set(false);
  pageStore.set!({ url: new URL('http://localhost/a'), params: { dashboard: 'a' }, route: { id: '/[dashboard]' } });
});

describe('first load of a dashboard page', () => {
  it('first load uses index-plus-one then fetches the rest', async () => {
    const order: string[] = [];
    const rest = deferred<Config>();
    vi.mocked(api.getConfigFor).mockImplementation(async (key) => {
      order.push(`index:${key}`);
      return idx('r1', full('a', 3), index('b', 7));
    });
    vi.mocked(api.getConfig).mockImplementation(() => {
      order.push('rest');
      return rest.promise;
    });

    await loadConfig({ dashboard: 'a' });
    expect(order).toEqual(['index:a', 'rest']);
    // The open dashboard is whole; the other is an index entry, and that is said.
    expect(get(config)!.dashboards.find((d) => d.id === 'a')!.tabs).toHaveLength(1);
    expect(hasPartialDashboards(get(config))).toBe(true);
    expect(get(otherDashboards)).toBe('loading');

    rest.resolve(doc(full('a', 3), full('b', 7)));
    await flush();
    expect(get(otherDashboards)).toBe('ready');
    expect(hasPartialDashboards(get(config))).toBe(false);
    expect(get(config)!.dashboards.find((d) => d.id === 'b')!.tabs).toHaveLength(1);
  });

  it('with one dashboard there is nothing else to load: ready at once, one request', async () => {
    vi.mocked(api.getConfigFor).mockResolvedValue(idx('r1', full('a', 3)));
    await loadConfig({ dashboard: '' });
    expect(api.getConfigFor).toHaveBeenCalledWith('');
    expect(api.getConfig).not.toHaveBeenCalled();
    expect(get(otherDashboards)).toBe('ready');
  });

  it('rest fails → {error}, and retryOtherDashboards recovers', async () => {
    vi.mocked(api.getConfigFor).mockResolvedValue(idx('r1', full('a', 3), index('b', 7)));
    vi.mocked(api.getConfig).mockRejectedValueOnce(new Error('HOPS hit an error'));
    await loadConfig({ dashboard: 'a' });
    await flush();
    expect(get(otherDashboards)).toEqual({ error: 'HOPS hit an error' });
    // Still the index: never adopted as if it were everything.
    expect(hasPartialDashboards(get(config))).toBe(true);
    // The open dashboard keeps showing (the page itself is fine).
    expect(get(configError)).toBeNull();

    vi.mocked(api.getConfig).mockResolvedValueOnce(doc(full('a', 3), full('b', 7)));
    const retry = retryOtherDashboards();
    expect(get(otherDashboards)).toBe('loading');
    await retry;
    expect(get(otherDashboards)).toBe('ready');
    expect(hasPartialDashboards(get(config))).toBe(false);
  });

  it('a failed first load is the config error (with the page’s Retry), never an empty set', async () => {
    vi.mocked(api.getConfigFor).mockRejectedValue(new Error('offline'));
    await loadConfig({ dashboard: 'a' });
    expect(get(configError)).toBe('offline');
    expect(get(config)).toBeNull();
    expect(api.getConfig).not.toHaveBeenCalled();
  });

  it('an unknown dashboard: every entry is an index entry, the rest still loads', async () => {
    vi.mocked(api.getConfigFor).mockResolvedValue({ ...idx('r1', index('a', 3), index('b', 7)), missing: 'nope' });
    vi.mocked(api.getConfig).mockResolvedValue(doc(full('a', 3), full('b', 7)));
    await loadConfig({ dashboard: 'nope' });
    expect(get(configError)).toBeNull();
    await flush();
    expect(get(otherDashboards)).toBe('ready');
  });
});

describe('consistency', () => {
  it('newer revision in the rest → layoutStale + full reload, no mixed state', async () => {
    // State 1: a=3, b=7. Someone saves a and b: state 2: a=4, b=8.
    vi.mocked(api.getConfigFor)
      .mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)))
      .mockResolvedValueOnce(idx('r2', full('a', 4), index('b', 8)));
    const reload = deferred<Config>();
    vi.mocked(api.getConfig)
      .mockResolvedValueOnce(doc(full('a', 4), full('b', 8)))
      .mockImplementationOnce(() => reload.promise);
    const { seen, unsub } = watchShown();
    const stale: boolean[] = [];
    const unsubStale = layoutStale.subscribe((v) => stale.push(v));

    await loadConfig({ dashboard: 'a' });
    await flush();
    // The open dashboard changed under the viewer: the stale path ran, and the index was re-read.
    expect(stale).toContain(true);
    expect(api.getConfigFor).toHaveBeenCalledTimes(2);
    expect(api.getConfigFor).toHaveBeenLastCalledWith('a');
    expect(get(config)!.dashboards.find((d) => d.id === 'a')!.revision).toBe(4);
    expect(get(otherDashboards)).toBe('loading');

    reload.resolve(doc(full('a', 4), full('b', 8)));
    await flush();
    unsub();
    unsubStale();
    expect(get(otherDashboards)).toBe('ready');
    expect(get(layoutStale)).toBe(false);
    // Never a=3 shown next to b=8 (or a=4 next to b=7).
    for (const shown of seen) {
      expect(shown.a === 3 && shown.b === 8).toBe(false);
      expect(shown.a === 4 && shown.b === 7).toBe(false);
    }
    expect(seen.at(-1)).toEqual({ a: 4, b: 8 });
  });

  it('two different states in a row (kept copies offline): one reload, then the whole document alone, never a loop', async () => {
    vi.mocked(api.getConfigFor).mockResolvedValue(idx('r1', full('a', 3), index('b', 7)));
    vi.mocked(api.getConfig).mockResolvedValue(doc(full('a', 4), full('b', 8)));
    const { seen, unsub } = watchShown();
    await loadConfig({ dashboard: 'a' });
    await flush();
    unsub();
    expect(api.getConfigFor).toHaveBeenCalledTimes(2);
    expect(get(otherDashboards)).toBe('ready');
    expect(get(layoutStale)).toBe(false);
    for (const shown of seen) expect(shown.a === 3 && shown.b === 8).toBe(false);
    expect(seen.at(-1)).toEqual({ a: 4, b: 8 });
  });

  it('a newer revision only on another dashboard: the rest is adopted as is, no stale reload', async () => {
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)));
    vi.mocked(api.getConfig).mockResolvedValueOnce(doc(full('a', 3), full('b', 9), full('c', 1)));
    const stale: boolean[] = [];
    const unsubStale = layoutStale.subscribe((v) => stale.push(v));
    await loadConfig({ dashboard: 'a' });
    await flush();
    unsubStale();
    expect(stale).not.toContain(true);
    expect(api.getConfigFor).toHaveBeenCalledTimes(1);
    expect(get(config)!.dashboards.map((d) => [d.id, d.revision])).toEqual([
      ['a', 3],
      ['b', 9],
      ['c', 1]
    ]);
    expect(get(otherDashboards)).toBe('ready');
  });

  it('a dashboard opened before the rest arrives is fetched on its own and taken at the same state', async () => {
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)));
    vi.mocked(api.getConfig).mockImplementation(() => new Promise(() => {})); // the rest never arrives
    vi.mocked(api.getDashboard).mockResolvedValueOnce({ dashboard: full('b', 7), revision: 7, configRevision: 'r1' });
    await loadConfig({ dashboard: 'a' });
    await fetchDashboard('b');
    expect(api.getDashboard).toHaveBeenCalledWith('b');
    const b = get(config)!.dashboards.find((d) => d.id === 'b')!;
    expect(b.partial).toBeUndefined();
    expect(b.tabs).toHaveLength(1);
    expect(get(dashboardFetches)).toEqual({});
  });

  it('a dashboard fetched at another config revision is not taken: index + open reloaded instead', async () => {
    vi.mocked(api.getConfigFor)
      .mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)))
      .mockResolvedValueOnce(idx('r2', index('a', 4), full('b', 8)));
    vi.mocked(api.getConfig).mockImplementation(() => new Promise(() => {}));
    vi.mocked(api.getDashboard).mockResolvedValueOnce({ dashboard: full('b', 8), revision: 8, configRevision: 'r2' });
    await loadConfig({ dashboard: 'a' });
    pageStore.set!({ url: new URL('http://localhost/b'), params: { dashboard: 'b' }, route: { id: '/[dashboard]' } });
    const { seen, unsub } = watchShown();
    await fetchDashboard('b');
    await flush();
    unsub();
    expect(api.getConfigFor).toHaveBeenLastCalledWith('b');
    for (const shown of seen) expect(shown.a === 3 && shown.b === 8).toBe(false);
    expect(get(config)!.dashboards.find((d) => d.id === 'b')!.revision).toBe(8);
  });

  it('a one-dashboard read that keeps disagreeing with the index: one reload, then the visible error, and Retry starts fresh', async () => {
    // Kept copies offline: this copy of B is older than every index the page can get.
    vi.mocked(api.getConfigFor).mockResolvedValue(idx('r2', full('a', 3), index('b', 7)));
    vi.mocked(api.getConfig).mockImplementation(() => new Promise(() => {}));
    vi.mocked(api.getDashboard).mockResolvedValue({ dashboard: full('b', 6), revision: 6, configRevision: 'r1' });
    await loadConfig({ dashboard: 'a' });
    pageStore.set!({ url: new URL('http://localhost/b'), params: { dashboard: 'b' }, route: { id: '/[dashboard]' } });

    await fetchDashboard('b');
    await flush();
    expect(api.getConfigFor).toHaveBeenCalledTimes(2); // the one reload
    expect(get(dashboardFetches)).toEqual({});

    await fetchDashboard('b');
    await flush();
    expect(api.getConfigFor).toHaveBeenCalledTimes(2); // no second reload: the failure is shown
    expect(get(dashboardFetches)).toEqual({ b: { error: DASHBOARD_MISMATCH } });

    // The route's Retry: a fresh start, with its own one reload.
    await loadConfig({ background: true, dashboard: 'b' });
    expect(get(dashboardFetches)).toEqual({});
    await fetchDashboard('b');
    await flush();
    expect(api.getConfigFor).toHaveBeenCalledTimes(4);
    await fetchDashboard('b');
    await flush();
    expect(api.getConfigFor).toHaveBeenCalledTimes(4);
    expect(get(dashboardFetches)).toEqual({ b: { error: DASHBOARD_MISMATCH } });
  });

  it('a one-dashboard read that succeeds forgets its reload: a later change gets its own', async () => {
    vi.mocked(api.getConfig).mockImplementation(() => new Promise(() => {}));
    vi.mocked(api.getConfigFor).mockResolvedValue(idx('r2', full('a', 3), index('b', 7), index('c', 8)));
    await loadConfig({ dashboard: 'a' });
    // b disagrees once, its reload settles it, and the read then succeeds.
    vi.mocked(api.getDashboard).mockResolvedValueOnce({ dashboard: full('b', 6), revision: 6, configRevision: 'r1' });
    await fetchDashboard('b');
    await flush();
    vi.mocked(api.getDashboard).mockResolvedValueOnce({ dashboard: full('b', 7), revision: 7, configRevision: 'r2' });
    await fetchDashboard('b');
    await flush();
    expect(get(dashboardFetches)).toEqual({});
    // Another dashboard's mismatch reloads the index, so b is an index entry again.
    vi.mocked(api.getDashboard).mockResolvedValueOnce({ dashboard: full('c', 6), revision: 6, configRevision: 'r1' });
    await fetchDashboard('c');
    await flush();
    expect(api.getConfigFor).toHaveBeenCalledTimes(3);
    expect(hasPartialDashboards(get(config))).toBe(true);
    // b changes elsewhere later on: that is one more reload, not the "still disagrees" failure.
    vi.mocked(api.getDashboard).mockResolvedValueOnce({ dashboard: full('b', 6), revision: 6, configRevision: 'r1' });
    await fetchDashboard('b');
    await flush();
    expect(get(dashboardFetches)).toEqual({});
    expect(api.getConfigFor).toHaveBeenCalledTimes(4);
  });

  it('a reload that brings the dashboard in full counts as its read succeeding', async () => {
    vi.mocked(api.getConfig).mockImplementation(() => new Promise(() => {}));
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7), index('c', 8)));
    await loadConfig({ dashboard: 'a' });
    // b disagrees; its reload (the route is on b) answers with b in full.
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r2', index('a', 3), full('b', 7), index('c', 8)));
    vi.mocked(api.getDashboard).mockResolvedValueOnce({ dashboard: full('b', 6), revision: 6, configRevision: 'old' });
    await fetchDashboard('b');
    await flush();
    // c's own mismatch reloads, and b is an index entry again.
    vi.mocked(api.getConfigFor).mockResolvedValue(idx('r3', full('a', 3), index('b', 7), index('c', 9)));
    vi.mocked(api.getDashboard).mockResolvedValueOnce({ dashboard: full('c', 8), revision: 8, configRevision: 'old' });
    await fetchDashboard('c');
    await flush();
    vi.mocked(api.getDashboard).mockResolvedValueOnce({ dashboard: full('b', 6), revision: 6, configRevision: 'old' });
    await fetchDashboard('b');
    await flush();
    expect(get(dashboardFetches)).toEqual({});
    expect(api.getConfigFor).toHaveBeenCalledTimes(4);
  });

  it('a failed one-dashboard fetch is kept for the page to show, with Retry', async () => {
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)));
    vi.mocked(api.getConfig).mockImplementation(() => new Promise(() => {}));
    vi.mocked(api.getDashboard).mockRejectedValueOnce(new Error('HOPS hit an error'));
    await loadConfig({ dashboard: 'a' });
    await fetchDashboard('b');
    expect(get(dashboardFetches)).toEqual({ b: { error: 'HOPS hit an error' } });
    expect(get(config)!.dashboards.find((d) => d.id === 'b')!.partial).toBe(true);
  });
});

describe('consistency: paths the first RED run missed', () => {
  it('a one-dashboard read at the index state but another dashboard revision is not taken', async () => {
    vi.mocked(api.getConfigFor).mockResolvedValue(idx('r1', full('a', 3), index('b', 7)));
    vi.mocked(api.getConfig).mockImplementation(() => new Promise(() => {}));
    // Same configRevision as the index, but B at 6 where the index says 7.
    vi.mocked(api.getDashboard).mockResolvedValue({ dashboard: full('b', 6), revision: 6, configRevision: 'r1' });
    await loadConfig({ dashboard: 'a' });
    pageStore.set!({ url: new URL('http://localhost/b'), params: { dashboard: 'b' }, route: { id: '/[dashboard]' } });
    await fetchDashboard('b');
    await flush();
    expect(api.getConfigFor).toHaveBeenCalledTimes(2); // reloaded instead of taken
    expect(get(config)!.dashboards.find((d) => d.id === 'b')!.revision).not.toBe(6);
  });

  it('an index answer that arrives after a newer load started is dropped', async () => {
    const first = deferred<ReturnType<typeof idx>>();
    vi.mocked(api.getConfig).mockImplementation(() => new Promise(() => {}));
    vi.mocked(api.getConfigFor).mockImplementationOnce(() => first.promise);
    const older = loadConfig({ dashboard: 'a' });
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r2', index('a', 4), full('b', 8)));
    await loadConfig({ dashboard: 'b' });
    first.resolve(idx('r1', full('a', 3), index('b', 7)));
    await older;
    const b = get(config)!.dashboards.find((d) => d.id === 'b')!;
    expect(b.revision).toBe(8);
    expect(b.partial).toBeUndefined();
  });

  it('the rest of a superseded load is dropped: it neither replaces the store nor starts a reload', async () => {
    const rest1 = deferred<Config>();
    vi.mocked(api.getConfig).mockReturnValueOnce(rest1.promise).mockImplementation(() => new Promise(() => {}));
    vi.mocked(api.getConfigFor)
      .mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)))
      .mockResolvedValueOnce(idx('r2', full('a', 4), index('b', 8)));
    await loadConfig({ dashboard: 'a' });
    await loadConfig({ dashboard: 'a' }); // a newer load, its own rest still on its way
    rest1.resolve(doc(full('a', 3), full('b', 7)));
    await flush();
    expect(get(layoutStale)).toBe(false);
    expect(api.getConfigFor).toHaveBeenCalledTimes(2);
    expect(get(config)!.dashboards.find((d) => d.id === 'a')!.revision).toBe(4);
    expect(hasPartialDashboards(get(config))).toBe(true);
  });

  it('a quiet retry that fails over held dashboards shows no error card', async () => {
    config.set(doc(full('a', 3)));
    vi.mocked(api.getConfig).mockRejectedValue(new Error('the server went away'));
    await loadConfig({ quiet: true, background: true });
    expect(get(config)).not.toBeNull();
    expect(get(configError)).toBeNull();
    // A load that is not quiet says it.
    await loadConfig({ background: true });
    expect(get(configError)).toBe('the server went away');
  });
});

describe('a held whole document is never downgraded', () => {
  it('loadConfig({dashboard}) with the whole document held reads the whole document', async () => {
    config.set(doc(full('a', 3), full('b', 7)));
    vi.mocked(api.getConfig).mockResolvedValue(doc(full('a', 3), full('b', 7)));
    await loadConfig({ dashboard: 'a' });
    expect(api.getConfigFor).not.toHaveBeenCalled();
    expect(hasPartialDashboards(get(config))).toBe(false);
  });

  it('nor while an edit session exists, even after the config went away (a failed reload)', async () => {
    config.set(doc(full('a', 3), full('b', 7)));
    begin('a');
    expect(get(session)?.dashboardId).toBe('a');
    config.set(null);
    vi.mocked(api.getConfig).mockResolvedValue(doc(full('a', 3), full('b', 7)));
    await loadConfig({ dashboard: 'a' });
    expect(api.getConfigFor).not.toHaveBeenCalled();
  });

  it('a light answer landing after a whole document does not replace it', async () => {
    config.set(doc(full('a', 3), index('b', 7)));
    const light = deferred<ReturnType<typeof idx>>();
    vi.mocked(api.getConfigFor).mockImplementationOnce(() => light.promise);
    const load = loadConfig({ dashboard: 'a' });
    config.set(doc(full('a', 4), full('b', 7))); // a write's response
    light.resolve(idx('r1', full('a', 3), index('b', 7)));
    await load;
    expect(hasPartialDashboards(get(config))).toBe(false);
    expect(get(config)!.dashboards[0].revision).toBe(4);
  });

  it('begin refuses visibly while the store holds index entries, on the entry itself or another dashboard', () => {
    const err = vi.spyOn(toast, 'error');
    config.set(doc(full('a', 3), index('b', 7)));
    begin('b');
    expect(get(session)).toBeNull();
    begin('a');
    expect(get(session)).toBeNull();
    expect(err).toHaveBeenCalledTimes(2);
    expect(err).toHaveBeenCalledWith(expect.stringContaining("editing can't start"));
  });
});

describe('ensureFullConfig', () => {
  it('editor entry awaits ensureFullConfig', async () => {
    isAuthenticated.set(true);
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)));
    const rest = deferred<Config>();
    vi.mocked(api.getConfig).mockImplementationOnce(() => rest.promise);
    await loadConfig({ dashboard: 'a' });

    const entering = enableEditMode();
    await flush();
    // Not editing yet: the other dashboards are still loading.
    expect(get(session)).toBeNull();
    expect(get(editMode)).toBe(false);

    rest.resolve(doc(full('a', 3), full('b', 7)));
    expect(await entering).toBe(true);
    expect(hasPartialDashboards(get(config))).toBe(false);
    expect(get(session)?.dashboardId).toBe('a');
    expect(get(editMode)).toBe(true);
    // The rest was joined, not fetched twice.
    expect(api.getConfig).toHaveBeenCalledTimes(1);
  });

  it('editing does not start when the whole config cannot be loaded, and says why', async () => {
    isAuthenticated.set(true);
    const err = vi.spyOn(toast, 'error');
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)));
    vi.mocked(api.getConfig).mockRejectedValue(new Error('HOPS hit an error'));
    await loadConfig({ dashboard: 'a' });
    await flush();
    expect(await enableEditMode()).toBe(false);
    expect(get(editMode)).toBe(false);
    expect(get(session)).toBeNull();
    expect(err).toHaveBeenCalledWith(expect.stringContaining("Couldn't load all your dashboards"));
  });

  it('signed out while the whole config loads: editing does not start', async () => {
    isAuthenticated.set(true);
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)));
    const rest = deferred<Config>();
    vi.mocked(api.getConfig).mockImplementationOnce(() => rest.promise);
    await loadConfig({ dashboard: 'a' });
    const entering = enableEditMode();
    await flush();
    isAuthenticated.set(false);
    rest.resolve(doc(full('a', 3), full('b', 7)));
    expect(await entering).toBe(false);
    expect(get(session)).toBeNull();
  });

  it('after ensureFullConfig every reload loads the whole config', async () => {
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)));
    vi.mocked(api.getConfig).mockResolvedValue(doc(full('a', 3), full('b', 7)));
    await loadConfig({ dashboard: 'a' });
    await ensureFullConfig();
    vi.mocked(api.getConfigFor).mockClear();
    await loadConfig({ dashboard: 'a' });
    expect(api.getConfigFor).not.toHaveBeenCalled();
    expect(hasPartialDashboards(get(config))).toBe(false);
  });

  it('while waiting the pencil is busy and the wait is named; a failure stays shown, and Retry starts editing', async () => {
    isAuthenticated.set(true);
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)));
    const rest = deferred<Config>();
    vi.mocked(api.getConfig).mockImplementationOnce(() => rest.promise);
    await loadConfig({ dashboard: 'a' });

    const first = enableEditMode();
    await flush();
    expect(get(editEntry)).toEqual({ dashboardId: 'a', busy: true });
    expect(await enableEditMode()).toBe(false); // a second press while busy does nothing
    rest.reject(new Error('Loading took too long. Check the connection and try again.'));
    expect(await first).toBe(false);
    expect(get(editEntry)).toEqual({ dashboardId: 'a', busy: false });
    expect(get(otherDashboards)).toEqual({ error: 'Loading took too long. Check the connection and try again.' });

    vi.mocked(api.getConfig).mockResolvedValueOnce(doc(full('a', 3), full('b', 7)));
    expect(await enableEditMode()).toBe(true);
    expect(get(editEntry)).toBeNull();
    expect(get(session)?.dashboardId).toBe('a');
  });

  it('waiting for the rest is bounded: the reads carry the timeout', async () => {
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)));
    vi.mocked(api.getConfig).mockResolvedValue(doc(full('a', 3), full('b', 7)));
    await loadConfig({ dashboard: 'a' });
    await flush();
    expect(api.getConfig).toHaveBeenCalledWith({ timeoutMs: WHOLE_LOAD_TIMEOUT_MS });
  });

  it('moved to another dashboard while it loaded: editing silently does not start', async () => {
    isAuthenticated.set(true);
    const err = vi.spyOn(toast, 'error');
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)));
    const rest = deferred<Config>();
    vi.mocked(api.getConfig).mockImplementationOnce(() => rest.promise);
    await loadConfig({ dashboard: 'a' });
    const entering = enableEditMode();
    await flush();
    pageStore.set!({ url: new URL('http://localhost/b'), params: { dashboard: 'b' }, route: { id: '/[dashboard]' } });
    rest.resolve(doc(full('a', 3), full('b', 7)));
    expect(await entering).toBe(false);
    expect(get(session)).toBeNull();
    expect(get(editEntry)).toBeNull();
    expect(err).not.toHaveBeenCalled();
  });

  it('a rest that fails after a newer load took over is not reported', async () => {
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)));
    const rest = deferred<Config>();
    vi.mocked(api.getConfig).mockImplementationOnce(() => rest.promise);
    await loadConfig({ dashboard: 'a' });
    const waiting = ensureFullConfig();
    await flush();
    vi.mocked(api.getConfig).mockResolvedValueOnce(doc(full('a', 3), full('b', 7)));
    const newer = loadConfig();
    await newer;
    rest.reject(new Error('aborted'));
    await expect(waiting).resolves.toBeUndefined();
    expect(get(otherDashboards)).toBe('ready');
  });

  it('with nothing held it loads the whole config, and rejects visibly on failure', async () => {
    vi.mocked(api.getConfig).mockRejectedValueOnce(new Error('offline'));
    await expect(ensureFullConfig()).rejects.toThrow('offline');
    expect(get(configError)).toBe('offline');
  });
});

describe('showing a kept copy', () => {
  const getConfig = vi.mocked(api.getConfig);
  const getConfigFor = vi.mocked(api.getConfigFor);
  const getDashboard = vi.mocked(api.getDashboard);

  beforeEach(() => {
    resetPartialLoadingForTests();
    getConfig.mockReset();
    getConfigFor.mockReset();
    getDashboard.mockReset();
    config.set(null);
    showingKept.set(false);
  });

  const keptWhole = () => noteKept(doc(full('a', 1)));

  it('a kept answer is held as kept, even with the probe still saying online', async () => {
    getConfigFor.mockResolvedValue({ config: keptWhole(), configRevision: '' });
    await loadConfig({ dashboard: 'a' });
    expect(get(showingKept)).toBe(true);
  });

  it('a kept whole config in the background turns it on over a fresh index', async () => {
    getConfigFor.mockResolvedValue(idx('r1', full('a', 1), index('b', 1)));
    getConfig.mockResolvedValue(noteKept(doc(full('a', 1), full('b', 1))));
    await loadConfig({ dashboard: 'a' });
    await flush();
    expect(get(showingKept)).toBe(true);
  });

  it('a kept dashboard joining a fresh index turns it on', async () => {
    getConfigFor.mockResolvedValue(idx('r1', full('a', 1), index('b', 1)));
    getConfig.mockImplementation(() => new Promise(() => {}));
    await loadConfig({ dashboard: 'a' });
    expect(get(showingKept)).toBe(false);
    getDashboard.mockResolvedValue(noteKept({ dashboard: full('b', 1), revision: 1, configRevision: 'r1' }));
    await fetchDashboard('b');
    expect(get(showingKept)).toBe(true);
  });

  // A global display change (Animations, say) moves configRevision but not the dashboard's revision.
  // Offline the kept index and the kept one-dashboard copy can come from either side of it; a reload
  // brings back the same two cached copies, so it could never converge.
  it('a kept one-dashboard copy at the same dashboard revision but another configRevision is taken, marked, with no reload', async () => {
    getConfigFor.mockResolvedValue({ config: noteKept(doc(full('a', 1), index('b', 4))), configRevision: 'r1' });
    getConfig.mockImplementation(() => new Promise(() => {}));
    await loadConfig({ dashboard: 'a' });
    expect(getConfigFor).toHaveBeenCalledTimes(1);
    getDashboard.mockResolvedValue(noteKept({ dashboard: full('b', 4), revision: 4, configRevision: 'r0' }));
    await fetchDashboard('b');
    await flush();
    const b = get(config)!.dashboards.find((d) => d.id === 'b')!;
    expect(b.partial).toBeUndefined();
    expect(get(dashboardFetches)).toEqual({});
    expect(get(showingKept)).toBe(true);
    expect(get(keptFailure)).not.toBeNull();
    expect(getConfigFor).toHaveBeenCalledTimes(1); // no reload spent
  });

  it('a kept one-dashboard copy at another dashboard revision is still not taken', async () => {
    getConfigFor.mockResolvedValue({ config: noteKept(doc(full('a', 1), index('b', 4))), configRevision: 'r1' });
    getConfig.mockImplementation(() => new Promise(() => {}));
    await loadConfig({ dashboard: 'a' });
    getDashboard.mockResolvedValue(noteKept({ dashboard: full('b', 5), revision: 5, configRevision: 'r0' }));
    await fetchDashboard('b');
    await flush();
    expect(get(config)!.dashboards.find((d) => d.id === 'b')!.partial).toBe(true);
  });

  // R3: the banner says when the copy on show was taken.
  const at1 = '2026-12-15T04:20:00.000Z';
  const at2 = '2026-12-15T05:30:00.000Z';
  it('a kept copy brings the time it was taken; a read from the server clears it', async () => {
    getConfig.mockResolvedValue(noteKept(doc(full('a', 1)), at2));
    await loadConfig();
    expect(get(keptAt)).toBe('2026-12-15T05:30:00.000Z');
    getConfig.mockResolvedValue(doc(full('a', 2)));
    await loadConfig({ background: true });
    expect(get(showingKept)).toBe(false);
    expect(get(keptAt)).toBeNull();
  });

  it('a kept copy with no time known says none, even after one that had a time', async () => {
    getConfig.mockResolvedValue(noteKept(doc(full('a', 1)), at2));
    await loadConfig();
    getConfig.mockResolvedValue(keptWhole());
    await loadConfig({ background: true });
    expect(get(showingKept)).toBe(true);
    expect(get(keptAt)).toBeNull();
  });

  it('a kept dashboard joining a kept index: the older of the two times (the page is as old as its oldest part)', async () => {
    getConfigFor.mockResolvedValue({ config: noteKept(doc(full('a', 1), index('b', 4)), at2), configRevision: 'r1' });
    getConfig.mockImplementation(() => new Promise(() => {}));
    await loadConfig({ dashboard: 'a' });
    expect(get(keptAt)).toBe('2026-12-15T05:30:00.000Z');
    getDashboard.mockResolvedValue(noteKept({ dashboard: full('b', 4), revision: 4, configRevision: 'r1' }, at1));
    await fetchDashboard('b');
    await flush();
    expect(get(keptAt)).toBe('2026-12-15T04:20:00.000Z');
  });

  it('a kept dashboard joining a fresh index: its own time', async () => {
    getConfigFor.mockResolvedValue(idx('r1', full('a', 1), index('b', 1)));
    getConfig.mockImplementation(() => new Promise(() => {}));
    await loadConfig({ dashboard: 'a' });
    expect(get(keptAt)).toBeNull();
    getDashboard.mockResolvedValue(noteKept({ dashboard: full('b', 1), revision: 1, configRevision: 'r1' }, at1));
    await fetchDashboard('b');
    expect(get(keptAt)).toBe('2026-12-15T04:20:00.000Z');
  });

  it('stays on through a failed read, and only a read from the server ends it', async () => {
    getConfig.mockResolvedValue(keptWhole());
    await loadConfig();
    getConfig.mockRejectedValueOnce(new TypeError('Failed to fetch'));
    await loadConfig({ background: true });
    expect(get(showingKept)).toBe(true);
    expect(get(configError)).toBeTruthy();
    getConfig.mockResolvedValue(keptWhole());
    await loadConfig({ background: true });
    expect(get(showingKept)).toBe(true);
    getConfig.mockResolvedValue(doc(full('a', 2)));
    await loadConfig({ background: true });
    expect(get(showingKept)).toBe(false);
    expect(get(config)?.dashboards[0].revision).toBe(2);
  });

  describe('a quiet retry and a one-dashboard read', () => {
    beforeEach(async () => {
      getConfig.mockImplementation(() => new Promise(() => {}));
      getConfigFor.mockResolvedValueOnce(idx('r1', full('a', 1), index('b', 1)));
      await loadConfig({ dashboard: 'a' });
      resetRest();
    });
    // The background read of the rest is parked above: forget it, as if it had ended.
    const resetRest = () => retryLoadForPage();

    it('counts as a read running, so a retry waits for it', async () => {
      getConfigFor.mockImplementation(() => new Promise(() => {}));
      getDashboard.mockImplementation(() => new Promise(() => {}));
      void fetchDashboard('b');
      expect(get(dashboardFetches).b).toBe('loading');
      expect(configReadRunning()).toBe(true);
    });

    for (const [how, finish] of [
      ['answers', (d: ReturnType<typeof deferred<Awaited<ReturnType<typeof api.getDashboard>>>>) => d.resolve({ dashboard: full('b', 1), revision: 1, configRevision: 'r1' })],
      ['fails', (d: ReturnType<typeof deferred<Awaited<ReturnType<typeof api.getDashboard>>>>) => d.reject(new Error('nope'))]
    ] as const) {
      it(`superseded by one, a read that ${how} isn't left loading for ever`, async () => {
        const read = deferred<Awaited<ReturnType<typeof api.getDashboard>>>();
        getDashboard.mockReturnValueOnce(read.promise);
        const running = fetchDashboard('b');
        getConfigFor.mockResolvedValueOnce(idx('r1', full('a', 1), index('b', 1)));
        await retryLoadForPage();
        finish(read);
        await running;
        expect(get(dashboardFetches).b).toBeUndefined();
      });
    }
  });

  it('a quiet retry that fails ends the wait for the background load it replaced', async () => {
    getConfig.mockImplementation(() => new Promise(() => {}));
    getConfigFor.mockResolvedValueOnce(idx('r1', full('a', 1), index('b', 1)));
    await loadConfig({ dashboard: 'a' });
    expect(get(otherDashboards)).toBe('loading');
    getConfigFor.mockRejectedValueOnce(new Error('the server went away'));
    await retryLoadForPage();
    expect(get(otherDashboards)).toEqual({ error: 'the server went away' });
  });

  it('a background load with nothing left to complete is not left loading', async () => {
    const rest = deferred<Config>();
    getConfig.mockReturnValueOnce(rest.promise);
    getConfigFor.mockResolvedValueOnce(idx('r1', full('a', 1), index('b', 1)));
    await loadConfig({ dashboard: 'a' });
    config.set(null);
    rest.resolve(doc(full('a', 1), full('b', 1)));
    await new Promise((r) => setTimeout(r, 0));
    expect(get(otherDashboards)).toBe('ready');
  });

  it('a retry that fails over a kept copy keeps the page and says why, until a fresh read lands', async () => {
    getConfig.mockResolvedValue(keptWhole());
    await loadConfig();
    getConfig.mockRejectedValue(new Error('the database is locked'));
    await retryLoadForPage();
    expect(get(config)).not.toBeNull();
    expect(get(showingKept)).toBe(true);
    expect(get(keptFailure)).toBe('the database is locked');
    getConfig.mockResolvedValue(doc(full('a', 2)));
    await retryLoadForPage();
    expect(get(showingKept)).toBe(false);
    expect(get(keptFailure)).toBeNull();
  });

  it('a retry answered from the kept copy again is a failure to say too', async () => {
    getConfig.mockResolvedValue(keptWhole());
    await loadConfig();
    await retryLoadForPage();
    expect(get(showingKept)).toBe(true);
    expect(get(keptFailure)).toBe('the server did not answer with your dashboards');
  });

  it('a whole load always has a time limit: retries wait for a running load', async () => {
    getConfig.mockResolvedValue(doc(full('a', 1)));
    await loadConfig();
    expect(getConfig).toHaveBeenCalledWith({ timeoutMs: WHOLE_LOAD_TIMEOUT_MS });
  });

  it('a failed migration leaves nothing held, so no saved-copy banner over it', async () => {
    getConfig.mockResolvedValue(keptWhole());
    await loadConfig();
    getConfig.mockRejectedValue(new api.MigrationFailedError('corrupt'));
    await loadConfig();
    expect(get(config)).toBeNull();
    expect(get(showingKept)).toBe(false);
  });

  it("a write's answer is the server's document: it ends it", async () => {
    getConfig.mockResolvedValue(keptWhole());
    await loadConfig();
    applySavedLayout({ layout: { dashboards: [full('a', 2)] } } as never);
    expect(get(showingKept)).toBe(false);
  });
});

// "Show the edit and Settings buttons when signed out" comes from HOPS's answer only:
// the config held (a fresh read, or the kept copy when HOPS can't be reached, which carries the
// value as it carries everything else). Owner, 2026-12-15 ("show"): with nothing held (the first
// answer on its way, or a first read that failed) the buttons show, so no visitor waits with no
// way in; they hide only once a held answer says off. Nothing is kept in this browser's storage.
describe('the signed-out buttons', () => {
  const off = (): Config => ({ ...doc(full('a', 1)), signedOutButtons: false });
  const on = (): Config => ({ ...doc(full('a', 1)), signedOutButtons: true });
  const LEFTOVER = 'hops_signed_out_buttons_hidden';

  beforeEach(() => {
    config.set(null);
    configError.set(null);
    showingKept.set(false);
    noticesStale.set(null);
    configLoading.set(true);
  });

  it('show while no answer has come yet, and hide once the answer says off', async () => {
    expect(get(signedOutButtonsHidden)).toBe(false);
    const read = deferred<Config>();
    vi.mocked(api.getConfig).mockReturnValue(read.promise);
    const load = loadConfig();
    expect(get(signedOutButtonsHidden)).toBe(false);
    read.resolve(off());
    await load;
    expect(get(signedOutButtonsHidden)).toBe(true); // hidden only once a held answer says so
  });

  it('show when the answer says on, or says nothing (an older server)', async () => {
    vi.mocked(api.getConfig).mockResolvedValue(on());
    await loadConfig();
    expect(get(signedOutButtonsHidden)).toBe(false);
    vi.mocked(api.getConfig).mockResolvedValue(doc(full('a', 1)));
    await loadConfig();
    expect(get(signedOutButtonsHidden)).toBe(false);
  });

  it('hide when the answer says off', async () => {
    vi.mocked(api.getConfig).mockResolvedValue(off());
    await loadConfig();
    expect(get(signedOutButtonsHidden)).toBe(true);
  });

  it('a first read that fails with nothing held shows them: the visitor keeps a way in', async () => {
    vi.mocked(api.getConfig).mockRejectedValue(new Error('down'));
    await loadConfig();
    expect(get(config)).toBeNull();
    expect(get(configError)).not.toBeNull(); // the can't-load card says so
    expect(get(signedOutButtonsHidden)).toBe(false);
  });

  it('a later read that fails leaves the last answer standing', async () => {
    vi.mocked(api.getConfig).mockResolvedValue(off());
    await loadConfig();
    vi.mocked(api.getConfig).mockRejectedValue(new Error('down'));
    await loadConfig({ background: true });
    expect(get(config)).not.toBeNull();
    expect(get(signedOutButtonsHidden)).toBe(true);
  });

  it('the kept copy (HOPS not reached) carries the value, on or off', async () => {
    vi.mocked(api.getConfig).mockResolvedValue(noteKept(off()));
    await loadConfig();
    expect(get(showingKept)).toBe(true);
    expect(get(signedOutButtonsHidden)).toBe(true);
    vi.mocked(api.getConfig).mockResolvedValue(noteKept(on()));
    await loadConfig();
    expect(get(signedOutButtonsHidden)).toBe(false);
  });

  it('nothing about them is read from or written to this browser\'s storage', async () => {
    const getItem = vi.spyOn(Storage.prototype, 'getItem');
    const setItem = vi.spyOn(Storage.prototype, 'setItem');
    const removeItem = vi.spyOn(Storage.prototype, 'removeItem');
    try {
      localStorage.setItem(LEFTOVER, '1');
      setItem.mockClear();
      get(signedOutButtonsHidden);
      vi.mocked(api.getConfig).mockResolvedValue(off());
      await loadConfig();
      get(signedOutButtonsHidden);
      vi.mocked(api.getConfig).mockResolvedValue(on());
      await loadConfig();
      expect(get(signedOutButtonsHidden)).toBe(false); // a leftover "hidden" has no say
      const touched = [...getItem.mock.calls, ...setItem.mock.calls, ...removeItem.mock.calls].filter(([k]) => k === LEFTOVER);
      expect(touched).toEqual([]);
    } finally {
      getItem.mockRestore();
      setItem.mockRestore();
      removeItem.mockRestore();
      localStorage.removeItem(LEFTOVER);
    }
  });

  it("an older build's leftover copy is removed from the browser once, on load", async () => {
    localStorage.setItem(LEFTOVER, '1');
    localStorage.setItem('hops_theme_keep', 'x'); // anything else stays
    vi.resetModules();
    await import('./config');
    expect(localStorage.getItem(LEFTOVER)).toBeNull();
    expect(localStorage.getItem('hops_theme_keep')).toBe('x');
    localStorage.removeItem('hops_theme_keep');
  });

  it('a Settings save takes effect in this tab: the held value follows the re-read', async () => {
    vi.mocked(api.getConfig).mockResolvedValue(on());
    await loadConfig();
    vi.mocked(api.updateSetting).mockResolvedValue(undefined as never);
    vi.mocked(api.getConfig).mockResolvedValue(off());
    await saveGlobalSetting('display.signed_out_buttons', 'false');
    expect(get(signedOutButtonsHidden)).toBe(true);
  });

  it('a write keeps the value: its fresh layout carries it', async () => {
    vi.mocked(api.getConfig).mockResolvedValue(off());
    await loadConfig();
    applySavedLayout({ layout: off() });
    expect(get(signedOutButtonsHidden)).toBe(true);
  });
});

// The signed-out view (GET /api/config with no full sign-in) lacks a signed-in-only script tile's
// computer and script and every status check's rules: the editor must never save from it.
describe('the signed-out view', () => {
  const signedOut = (...ds: TreeDashboard[]): Config => ({ ...doc(...ds), signedOutView: true });

  it('enterEditMode reloads a signedOutView config before editing', async () => {
    config.set(signedOut(full('a', 3), full('b', 7)));
    isAuthenticated.set(true);
    vi.mocked(api.getConfig).mockClear();
    const whole = doc(full('a', 4), full('b', 7));
    vi.mocked(api.getConfig).mockResolvedValue(whole);

    expect(await enableEditMode()).toBe(true);
    expect(api.getConfig).toHaveBeenCalledTimes(1);
    expect(get(config)!.signedOutView).toBeUndefined();
    // The session begins on the reloaded document, not the signed-out one.
    expect(get(session)?.dashboardId).toBe('a');
    expect(get(config)!.dashboards.find((d) => d.id === 'a')!.revision).toBe(4);
    expect(get(editMode)).toBe(true);
  });

  it('editing does not start when the reload still sends the signed-out view, and says why', async () => {
    config.set(signedOut(full('a', 3)));
    isAuthenticated.set(true);
    const err = vi.spyOn(toast, 'error');
    vi.mocked(api.getConfig).mockResolvedValue(signedOut(full('a', 3)));
    expect(await enableEditMode()).toBe(false);
    expect(get(session)).toBeNull();
    expect(err).toHaveBeenCalledWith(expect.stringContaining('signed-out view'));
  });

  it('signing in reloads a signed-out config in the background', async () => {
    config.set(signedOut(full('a', 3)));
    vi.mocked(api.getConfig).mockClear();
    vi.mocked(api.getConfig).mockResolvedValue(doc(full('a', 3)));
    isAuthenticated.set(true);
    await flush();
    expect(api.getConfig).toHaveBeenCalledTimes(1);
    expect(get(config)!.signedOutView).toBeUndefined();
    // Nothing more on a later change that is not a sign-in.
    isAuthenticated.set(true);
    await flush();
    expect(api.getConfig).toHaveBeenCalledTimes(1);
  });

  it('signing in with a whole config held reads nothing', async () => {
    config.set(doc(full('a', 3)));
    vi.mocked(api.getConfig).mockClear();
    isAuthenticated.set(true);
    await flush();
    expect(api.getConfig).not.toHaveBeenCalled();
  });

  it('a signed-out copy of one dashboard marks the store as the signed-out view', async () => {
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)));
    vi.mocked(api.getConfig).mockImplementationOnce(() => new Promise(() => undefined));
    await loadConfig({ dashboard: 'a' });
    vi.mocked(api.getDashboard).mockResolvedValueOnce({ dashboard: full('b', 7), revision: 7, configRevision: 'r1', signedOutView: true });
    await fetchDashboard('b');
    expect(get(config)!.signedOutView).toBe(true);
  });
});

describe('the signed-out view never reaches a save', () => {
  const signedOut = (...ds: TreeDashboard[]): Config => ({ ...doc(...ds), signedOutView: true });

  it('layoutFormProblem refuses it', () => {
    expect(layoutFormProblem(signedOut(full('a', 3)))).toBe(SIGNED_OUT_VIEW);
    expect(layoutFormProblem(doc(full('a', 3)))).toBeNull();
  });

  it('saveDashboardDetails refuses it, says so, and sends nothing', async () => {
    config.set(signedOut(full('a', 3)));
    const err = vi.spyOn(toast, 'error');
    await expect(saveDashboardDetails('a', { name: 'New', path: '/a' })).rejects.toThrow(SIGNED_OUT_VIEW);
    expect(api.saveDashboard).not.toHaveBeenCalled();
    expect(err).toHaveBeenCalledWith(SIGNED_OUT_VIEW);
  });

  it('ensureFullConfig shows a refusal it cannot get past (otherDashboards, for Settings and Add to HOPS)', async () => {
    config.set(signedOut(full('a', 3)));
    vi.mocked(api.getConfig).mockResolvedValue(signedOut(full('a', 3)));
    await expect(ensureFullConfig()).rejects.toThrow(STILL_SIGNED_OUT_VIEW);
    expect(get(otherDashboards)).toEqual({ error: STILL_SIGNED_OUT_VIEW });
    // Asked again, it does not reload in a loop on its own: once per call.
    expect(api.getConfig).toHaveBeenCalledTimes(1);
  });

  it('a signed-out read that lands while loading is refused, never taken as whole', async () => {
    vi.mocked(api.getConfigFor).mockResolvedValueOnce(idx('r1', full('a', 3), index('b', 7)));
    const rest = deferred<Config>();
    vi.mocked(api.getConfig).mockImplementationOnce(() => rest.promise);
    await loadConfig({ dashboard: 'a' });
    const waiting = ensureFullConfig();
    rest.resolve(signedOut(full('a', 3), full('b', 7)));
    await expect(waiting).rejects.toThrow(STILL_SIGNED_OUT_VIEW);
  });

  // Finishing the first sign-in starts 2 reads of the dashboards at once (signing in's own, and the page's
  // ensureFullConfig). When the other one starts second, it takes over: ensureFullConfig waits for it, and never
  // shows "Couldn't load the other dashboards" for a read that is still on its way.
  it('ensureFullConfig waits for a newer read that took over, and shows no failure meanwhile', async () => {
    config.set(signedOut(full('a', 3)));
    const first = deferred<Config>();
    const second = deferred<Config>();
    vi.mocked(api.getConfig).mockImplementationOnce(() => first.promise).mockImplementationOnce(() => second.promise);
    const seen: unknown[] = [];
    const stop = otherDashboards.subscribe((s) => seen.push(s));
    const waiting = ensureFullConfig();
    const newer = loadConfig({ background: true });
    first.resolve(doc(full('a', 3))); // the read that was taken over answers first: its answer is dropped
    await flush();
    second.resolve(doc(full('a', 3)));
    await expect(waiting).resolves.toBeUndefined();
    await newer;
    stop();
    expect(seen.filter((s) => typeof s === 'object')).toEqual([]);
    expect(get(config)?.signedOutView).toBeUndefined();
    expect(get(otherDashboards)).toBe('ready');
  });
});

describe('signing out drops the admin config', () => {
  it('on sign-out the whole config is dropped and the signed-out view read in its place', async () => {
    isAuthenticated.set(true);
    config.set(doc(full('a', 3)));
    const reload = deferred<Config>();
    vi.mocked(api.getConfigFor).mockImplementationOnce(() => reload.promise.then((c) => ({ config: c, configRevision: '' })));
    isAuthenticated.set(false);
    // Gone at once, not after the reload: nothing of the admin's view stays on show.
    expect(get(config)).toBeNull();
    reload.resolve({ ...doc(full('a', 3)), signedOutView: true });
    await flush();
    expect(get(config)?.signedOutView).toBe(true);
  });

  it('when the session expires, the same', async () => {
    isAuthenticated.set(true);
    config.set(doc(full('a', 3)));
    vi.mocked(api.getConfigFor).mockResolvedValueOnce({ config: { ...doc(full('a', 3)), signedOutView: true }, configRevision: '' });
    api.noteSessionExpired();
    expect(get(config)).toBeNull();
    await flush();
    expect(get(config)?.signedOutView).toBe(true);
    expect(api.getConfigFor).toHaveBeenCalledTimes(1);
  });

  it("a read asked as the admin that lands after sign-out is dropped, never shown", async () => {
    isAuthenticated.set(true);
    config.set(doc(full('a', 3)));
    const adminRead = deferred<Config>();
    vi.mocked(api.getConfig).mockImplementationOnce(() => adminRead.promise);
    const running = loadConfig({ background: true });
    const signedOutRead = deferred<{ config: Config; configRevision: string }>();
    vi.mocked(api.getConfigFor).mockImplementationOnce(() => signedOutRead.promise);
    // Clearing the offline copies takes a while: the admin's answer arrives meanwhile.
    const clearing = deferred<void>();
    vi.mocked(dropKeptConfigReads).mockImplementationOnce(() => clearing.promise);
    const seen: Array<number | null> = [];
    const stop = config.subscribe((c) => seen.push(c ? c.dashboards[0].revision : null));
    isAuthenticated.set(false);
    adminRead.resolve(doc(full('a', 9)));
    await running;
    await flush();
    expect(get(config)).toBeNull();
    clearing.resolve();
    await flush();
    signedOutRead.resolve({ config: { ...doc(full('a', 3)), signedOutView: true }, configRevision: '' });
    await flush();
    stop();
    expect(get(config)?.signedOutView).toBe(true);
    // Never shown, not even for a moment.
    expect(seen).not.toContain(9);
  });

  it('a signed-out page holding the signed-out view reads nothing on sign-out', async () => {
    isAuthenticated.set(true);
    config.set({ ...doc(full('a', 3)), signedOutView: true });
    vi.mocked(api.getConfigFor).mockClear();
    isAuthenticated.set(false);
    await flush();
    expect(get(config)?.signedOutView).toBe(true);
    expect(api.getConfigFor).not.toHaveBeenCalled();
  });
});
