/**
 * The two gates above every tab, for the editing dialogs and the blocked-checks report: the
 * dashboard's own (GET /api/dashboards/{id}/settings) and the global setting (GET /api/settings),
 * both protected — the dialogs only open while editing. Fetched once per dashboard per page
 * session and refreshed after a dashboard-settings or global save. While it loads the dialogs say
 * "Checking…"; a failure is a visible error with Retry, never a guess.
 */
import { get, writable, type Readable, type Writable } from 'svelte/store';
import { getDashboardSettings, listSettings, MigrationFailedError } from '$lib/utils/api';
import { dashboardBase, type DashboardBase } from '$lib/editor/statusChecks';
import { logError } from '$lib/utils/errors';

export type BaseState =
  | { state: 'loading' }
  | { state: 'ok'; base: DashboardBase }
  | { state: 'error'; message: string };

const cache = new Map<string, Writable<BaseState>>();
const inflight = new Map<string, Promise<void>>();

async function fetchInto(id: string, store: Writable<BaseState>): Promise<void> {
  const running = inflight.get(id);
  if (running) return running;
  const p = (async () => {
    try {
      const [resp, list] = await Promise.all([getDashboardSettings(id), listSettings()]);
      const g = list?.settings?.find((x) => x.key === 'status.checks_enabled')?.value;
      if (g !== 'true' && g !== 'false') throw new Error('The server did not say whether status monitoring is enabled.');
      store.set({ state: 'ok', base: dashboardBase(id, resp.overrides?.statusChecksEnabled, g === 'true') });
    } catch (e) {
      logError('Dashboard status-check setting', e);
      const msg =
        e instanceof MigrationFailedError ? 'the configuration failed to migrate' :
        e instanceof Error && e.message ? e.message : 'the request failed';
      store.set({ state: 'error', message: msg });
    } finally {
      inflight.delete(id);
    }
  })();
  inflight.set(id, p);
  return p;
}

/** The dashboard level for `dashboardId` (fetched on first use). */
export function statusBaseFor(dashboardId: string): Readable<BaseState> {
  let s = cache.get(dashboardId);
  if (!s) {
    s = writable<BaseState>({ state: 'loading' });
    cache.set(dashboardId, s);
    void fetchInto(dashboardId, s);
  }
  return { subscribe: s.subscribe };
}

/**
 * statusBaseFor, but a failure held from an earlier fetch is fetched again now: a one-off failure
 * is never kept and said as if it were current until the page reloads.
 */
export function freshStatusBaseFor(dashboardId: string): Readable<BaseState> {
  const s = cache.get(dashboardId);
  if (s && get(s).state === 'error' && !inflight.has(dashboardId)) {
    s.set({ state: 'loading' });
    void fetchInto(dashboardId, s);
  }
  return statusBaseFor(dashboardId);
}

/**
 * `dashboardId`'s gates once known (fetched on first use; an earlier failure is fetched again): the
 * answer, an error, or 'timeout' when it hasn't come back within `timeoutMs`. Never a guess.
 */
export function settledStatusBase(dashboardId: string, timeoutMs = 3000): Promise<Exclude<BaseState, { state: 'loading' }> | 'timeout'> {
  freshStatusBaseFor(dashboardId);
  return new Promise((resolve) => {
    let unsub: (() => void) | undefined;
    let done = false;
    const finish = (v: Exclude<BaseState, { state: 'loading' }> | 'timeout') => {
      if (done) return;
      done = true;
      clearTimeout(timer);
      queueMicrotask(() => unsub?.());
      resolve(v);
    };
    const timer = setTimeout(() => finish('timeout'), timeoutMs);
    unsub = statusBaseFor(dashboardId).subscribe((st) => {
      if (st.state !== 'loading') finish(st);
    });
    if (done) unsub();
  });
}

/** Fetch again (Retry, or after the dashboard's settings were saved). No-op if never used. */
export function refreshStatusBase(dashboardId: string): Promise<void> {
  const s = cache.get(dashboardId);
  if (!s) return Promise.resolve();
  s.set({ state: 'loading' });
  // A fetch already running may have started before the save: wait for it, then read again
  // (set 'loading' again, since that earlier fetch has just set its own, older, answer).
  const store = s;
  return (inflight.get(dashboardId) ?? Promise.resolve()).then(() => {
    store.set({ state: 'loading' });
    return fetchInto(dashboardId, store);
  });
}

/** Re-read every base held (after a global Settings save: each holds the global gate). */
export function refreshAllStatusBases(): Promise<void> {
  return Promise.all([...cache.keys()].map((id) => refreshStatusBase(id))).then(() => undefined);
}

/** Forget everything (tests). */
export function resetStatusBaseCache(): void {
  cache.clear();
  inflight.clear();
}
